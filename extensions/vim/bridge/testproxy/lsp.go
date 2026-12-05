package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/textproto"
	"os"
	"strconv"
	"strings"
	"time"
)

type languagePacket struct {
	ID     int
	Method string
	Params struct {
		TextDocument struct {
			URI     string
			Text    string
			Version int
		}
		ContentChanges []struct{ Text string }
	}
}

// An editor-facing fixture for controlled response ordering. Live language
// behavior is tested against the packaged daemon in the native and shared suites.
func languageFixture(input io.Reader, output io.Writer) error {
	reader := bufio.NewReader(input)
	headers := textproto.NewReader(reader)
	send := func(message map[string]any) error {
		message["jsonrpc"] = "2.0"
		body, err := json.Marshal(message)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(output, "Content-Length: %d\r\n\r\n%s", len(body), body)
		return err
	}
	report := func(uri string, version int, stale bool) error {
		items := []any{}
		if stale {
			items = append(items, map[string]any{
				"range":    map[string]any{"start": map[string]int{"line": 0, "character": 0}, "end": map[string]int{"line": 0, "character": 1}},
				"severity": 1,
				"message":  "stale fixture diagnostic",
			})
		}
		return send(map[string]any{"method": "textDocument/publishDiagnostics", "params": map[string]any{
			"uri": uri, "version": version, "diagnostics": items,
		}})
	}
	reply := func(id int, result any) error {
		return send(map[string]any{"id": id, "result": result})
	}
	mark := func(name string) error {
		return os.WriteFile(name, nil, 0o600)
	}
	publishHeld := func(uri string, held map[string]int) error {
		if version, ok := held[uri]; ok {
			delete(held, uri)
			if err := report(uri, version, true); err != nil {
				return err
			}
			return mark("stale-publication-sent")
		}
		return nil
	}
	held := make(map[string]int)
	requests := make(map[string]int)
	for {
		header, err := headers.ReadMIMEHeader()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		size, err := strconv.Atoi(header.Get("Content-Length"))
		if err != nil || size < 0 || size > 1<<20 {
			return fmt.Errorf("invalid fixture message length %q", header.Get("Content-Length"))
		}
		body := make([]byte, size)
		if _, err := io.ReadFull(reader, body); err != nil {
			return err
		}
		var packet languagePacket
		if err := json.Unmarshal(body, &packet); err != nil {
			return err
		}
		doc := packet.Params.TextDocument
		switch packet.Method {
		case "initialize":
			err = reply(packet.ID, map[string]any{"capabilities": map[string]any{
				"textDocumentSync": map[string]any{"openClose": true, "change": 1},
				"hoverProvider":    true,
			}})
		case "textDocument/didOpen":
			err = report(doc.URI, doc.Version, false)
		case "textDocument/didChange":
			if len(packet.Params.ContentChanges) != 1 {
				return fmt.Errorf("fixture expected a full document change")
			}
			if strings.Contains(packet.Params.ContentChanges[0].Text, "hold") {
				held[doc.URI] = doc.Version
				err = os.WriteFile("publication-held", []byte(packet.Params.ContentChanges[0].Text), 0o600)
			} else if err = report(doc.URI, doc.Version, false); err == nil {
				err = publishHeld(doc.URI, held)
			}
		case "textDocument/hover":
			requests[doc.URI] = packet.ID
			err = mark("hover-held")
		case "editoriumTest/replyWhileBlocked":
			deadline := time.Now().Add(5 * time.Second)
			for {
				if _, err := os.Stat("editor-blocked"); err == nil {
					break
				} else if !os.IsNotExist(err) || time.Now().After(deadline) {
					return fmt.Errorf("waiting for blocked editor: %w", err)
				}
				time.Sleep(10 * time.Millisecond)
			}
			if err = publishHeld(doc.URI, held); err == nil {
				err = reply(requests[doc.URI], map[string]any{"contents": "queued hover"})
				delete(requests, doc.URI)
			}
		case "editoriumTest/releaseDiagnostic":
			err = publishHeld(doc.URI, held)
		case "editoriumTest/budgetBarrier":
			err = mark("budget-barrier")
		case "textDocument/didClose":
			if err = publishHeld(doc.URI, held); err == nil {
				if id, ok := requests[doc.URI]; ok {
					delete(requests, doc.URI)
					err = reply(id, map[string]any{"contents": map[string]string{"kind": "plaintext", "value": "stale fixture hover"}})
					if err == nil {
						err = mark("stale-hover-sent")
					}
				}
			}
			if err == nil {
				err = send(map[string]any{"method": "textDocument/publishDiagnostics", "params": map[string]any{
					"uri": doc.URI, "diagnostics": []any{},
				}})
			}
		case "shutdown":
			err = reply(packet.ID, nil)
		case "exit":
			return nil
		}
		if err != nil {
			return err
		}
	}
}
