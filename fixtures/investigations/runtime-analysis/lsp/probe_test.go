// This opt-in probe records behavior of the binary supplied by FERRETD.
package lsp_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/textproto"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

type object = map[string]any

type frame struct {
	ID     int
	Method string
	Params json.RawMessage
	Result json.RawMessage
	Error  json.RawMessage
}

type expectedDiagnostic struct {
	code       string
	start, end int
	message    string
}

type probe struct {
	t   *testing.T
	in  io.WriteCloser
	out *bufio.Reader
	id  int
}

func (p *probe) send(message object) {
	p.t.Helper()
	message["jsonrpc"] = "2.0"
	body, err := json.Marshal(message)
	if err != nil {
		p.t.Fatal(err)
	}
	if _, err := fmt.Fprintf(p.in, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
		p.t.Fatal(err)
	}
}

func (p *probe) read() frame {
	p.t.Helper()
	header, err := textproto.NewReader(p.out).ReadMIMEHeader()
	if err != nil {
		p.t.Fatal(err)
	}
	size, err := strconv.Atoi(header.Get("Content-Length"))
	if err != nil || size <= 0 || size > 8<<20 {
		p.t.Fatalf("invalid Content-Length %q", header.Get("Content-Length"))
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(p.out, body); err != nil {
		p.t.Fatal(err)
	}
	var msg frame
	if err := json.Unmarshal(body, &msg); err != nil {
		p.t.Fatal(err)
	}
	if msg.Error != nil {
		p.t.Fatalf("RPC error for request %d: %s", msg.ID, msg.Error)
	}
	return msg
}

func (p *probe) request(method string, params object) json.RawMessage {
	p.t.Helper()
	p.id++
	p.send(object{"id": p.id, "method": method, "params": params})
	response := p.read()
	if response.ID != p.id || response.Result == nil {
		p.t.Fatalf("unexpected response for %s: %+v", method, response)
	}
	return response.Result
}

func TestPinnedLanguageObservations(t *testing.T) {
	binary := os.Getenv("FERRETD")
	if binary == "" {
		t.Fatal("set FERRETD to the binary to investigate")
	}
	root := t.TempDir()
	file := filepath.Join(root, "query.fql")
	const saved = "RETURN 42\n"
	if err := os.WriteFile(file, []byte(saved), 0600); err != nil {
		t.Fatal(err)
	}
	fileURI := func(path string) string {
		path = filepath.ToSlash(path)
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		return (&url.URL{Scheme: "file", Path: path}).String()
	}
	uri := fileURI(file)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "lsp")
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = in.Close()
		if cmd.ProcessState == nil {
			cancel()
			_ = cmd.Wait()
		}
	}()
	p := probe{t: t, in: in, out: bufio.NewReader(out)}
	caps := p.request("initialize", object{"rootUri": fileURI(root), "capabilities": object{}})
	t.Logf("initialize: %s", caps)
	var initialized struct {
		Capabilities struct {
			TextDocumentSync struct {
				OpenClose bool
				Change    int
			}
			CompletionProvider    *object
			SignatureHelpProvider *object
			HoverProvider         bool
			Workspace             struct{ WorkspaceFolders struct{ Supported bool } }
		}
	}
	if err := json.Unmarshal(caps, &initialized); err != nil {
		t.Fatal(err)
	}
	capabilities := initialized.Capabilities
	if !capabilities.TextDocumentSync.OpenClose || capabilities.TextDocumentSync.Change != 1 ||
		capabilities.CompletionProvider == nil || capabilities.SignatureHelpProvider == nil ||
		!capabilities.HoverProvider || !capabilities.Workspace.WorkspaceFolders.Supported {
		t.Fatalf("expected full document sync, language features and workspace folders: %s", caps)
	}
	p.send(object{"method": "initialized", "params": object{}})
	for i, sample := range []struct {
		text                         string
		hover, signature, completion int
		diagnostic                   *expectedDiagnostic
	}{
		{"RETURN math::abs(-1)", 15, 17, 0, nil},
		{"RETURN math::ab", 0, 0, 15, &expectedDiagnostic{"SyntaxError", 15, 15, "math::ab"}},
		{"RETURN DEMO::IDENTITY(73)", 17, 22, 0, nil},
		{"RETURN DEMO::IDE", 0, 0, 16, &expectedDiagnostic{"SyntaxError", 16, 16, "DEMO::IDE"}},
		{"RETURN DEMO::MISSING(73)", 17, 21, 0, nil},
		{"RETURN DEMO::IDENTITY(1, 2)", 17, 22, 0, nil},
		{`return ["🙂", )]`, 0, 0, 0, &expectedDiagnostic{"SyntaxError", 14, 15, "Unexpected closing delimiter ')'"}},
		{`RETURN "é" + missing`, 0, 0, 0, &expectedDiagnostic{"NameError", 13, 20, "Variable 'missing' is not defined"}},
		{"RETURN 42", 0, 0, 0, nil},
	} {
		doc := object{"uri": uri, "version": i + 1}
		if i == 0 {
			doc["text"], doc["languageId"] = sample.text, "ferret"
			p.send(object{"method": "textDocument/didOpen", "params": object{"textDocument": doc}})
		} else {
			p.send(object{"method": "textDocument/didChange", "params": object{"textDocument": doc, "contentChanges": []object{{"text": sample.text}}}})
		}
		response := p.read()
		var publication struct {
			URI         string
			Version     int
			Diagnostics json.RawMessage
		}
		if err := json.Unmarshal(response.Params, &publication); err != nil {
			t.Fatal(err)
		}
		if response.Method != "textDocument/publishDiagnostics" || publication.URI != uri || publication.Version != i+1 || !bytes.HasPrefix(publication.Diagnostics, []byte("[")) {
			t.Fatalf("unexpected publication: %+v", response)
		}
		t.Logf("v%d %q diagnostics=%s", i+1, sample.text, publication.Diagnostics)
		checkDiagnostics(t, publication.Diagnostics, sample.diagnostic)
		for _, op := range []struct {
			method string
			column int
		}{{"hover", sample.hover}, {"signatureHelp", sample.signature}, {"completion", sample.completion}} {
			if op.column == 0 {
				continue
			}
			position := object{"line": 0, "character": op.column}
			result := p.request("textDocument/"+op.method, object{"textDocument": object{"uri": uri}, "position": position})
			checkFeature(t, i+1, sample.text, op.method, op.column, result)
		}
	}
	p.request("shutdown", nil)
	p.send(object{"method": "exit"})
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if disk, err := os.ReadFile(file); err != nil || string(disk) != saved {
		t.Fatalf("saved file after analysis = %q, %v", disk, err)
	}
	t.Log("process exited successfully; saved file bytes unchanged")
}

func checkDiagnostics(t *testing.T, raw json.RawMessage, want *expectedDiagnostic) {
	t.Helper()
	var diagnostics []struct {
		Code, Source, Message string
		Severity              int
		Range                 struct{ Start, End map[string]int }
	}
	if err := json.Unmarshal(raw, &diagnostics); err != nil {
		t.Fatal(err)
	}
	if want == nil {
		if diagnostics == nil || len(diagnostics) != 0 {
			t.Errorf("expected empty diagnostics, got %s", raw)
		}
		return
	}
	if len(diagnostics) != 1 {
		t.Fatalf("expected one %s diagnostic, got %s", want.code, raw)
	}
	got := diagnostics[0]
	if got.Code != want.code || got.Severity != 1 || got.Source != "ferret" || !strings.Contains(got.Message, want.message) {
		t.Errorf("expected Ferret error %s containing %q, got %s", want.code, want.message, raw)
	}
	if !maps.Equal(got.Range.Start, map[string]int{"line": 0, "character": want.start}) ||
		!maps.Equal(got.Range.End, map[string]int{"line": 0, "character": want.end}) {
		t.Errorf("expected UTF-16 range [0:%d,0:%d), got %s", want.start, want.end, raw)
	}
}

func checkFeature(t *testing.T, version int, source, method string, column int, result json.RawMessage) {
	t.Helper()
	standard := strings.HasPrefix(source, "RETURN math::")
	if method == "completion" {
		var items []struct{ Label string }
		if err := json.Unmarshal(result, &items); err != nil || items == nil {
			t.Fatalf("invalid completion result: %s, %v", result, err)
		}
		var labels []string
		for _, item := range items {
			labels = append(labels, item.Label)
		}
		t.Logf("v%d completion at %d, %d candidates: %q", version, column, len(labels), labels)
		if standard && (len(labels) != 39 || !slices.Contains(labels, "math::abs")) || !standard && len(labels) != 0 {
			t.Errorf("unexpected completion for %q", source)
		}
		return
	}
	t.Logf("v%d %s at %d result=%s", version, method, column, result)
	if method == "hover" {
		var hover struct{ Contents struct{ Kind, Value string } }
		if err := json.Unmarshal(result, &hover); err != nil || hover.Contents.Kind != "markdown" {
			t.Fatalf("invalid Markdown hover: %s, %v", result, err)
		}
		if standard {
			for _, want := range []string{"math::abs(number: Int | Float)", "absolute value", "Type: `any`"} {
				if !strings.Contains(hover.Contents.Value, want) {
					t.Errorf("missing %q in standard-library hover", want)
				}
			}
		} else if hover.Contents.Value != "Type: `any`" {
			t.Error("expected a type-only custom-function hover")
		}
		return
	}
	if standard {
		var help struct {
			Signatures []struct {
				Label         string
				Documentation struct{ Value string }
			}
		}
		if err := json.Unmarshal(result, &help); err != nil || len(help.Signatures) != 1 {
			t.Fatalf("invalid standard-library signature help: %s, %v", result, err)
		}
		signature := help.Signatures[0]
		if signature.Label != "math::abs(number: Int | Float)" || !strings.Contains(signature.Documentation.Value, "absolute value") {
			t.Errorf("missing label or documentation in standard-library signature: %s", result)
		}
	} else if string(result) != "null" {
		t.Error("expected null custom-function signature")
	}
}
