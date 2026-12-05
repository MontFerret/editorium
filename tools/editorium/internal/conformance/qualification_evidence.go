package conformance

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"
)

type languageReplay interface {
	observe(string, observation) error
	complete() error
}

// The shared attempt lists the common logs in EvidenceFiles and identifies named Wire
// traces through Runtime.Applications or Debugger.Fixtures.Applications.
func validatePassingEvidence(files fs.FS, scenario Case, r result) error {
	required := []string{"editor.log", "bridge.log"}
	if scenario.wire && scenario.debugger == nil {
		required = append(required, "wire.log")
	}
	for _, name := range required {
		if !slices.Contains(r.EvidenceFiles, name) {
			return fmt.Errorf("missing required evidence reference %s", name)
		}
		if err := checkEvidenceFile(files, name, name != "editor.log"); err != nil {
			return err
		}
	}

	if err := validateLaunchEvidence(files, scenario, r); err != nil {
		return err
	}
	var fixtures *runtimeEvidence
	switch {
	case scenario.runtime != nil:
		fixtures = r.Runtime
		if fixtures == nil || len(fixtures.Catalogs) == 0 {
			return fmt.Errorf("missing runtime catalog evidence")
		}
	case scenario.debugger != nil:
		fixtures = &r.Debugger.Fixtures
	}
	if fixtures != nil {
		return validateApplicationEvidence(files, scenario, fixtures.Applications, r.Cleanup)
	}
	return nil
}

func checkEvidenceFile(files fs.FS, name string, nonempty bool) error {
	stat, err := fs.Stat(files, name)
	if err != nil || !stat.Mode().IsRegular() || nonempty && stat.Size() == 0 {
		return fmt.Errorf("missing or invalid evidence file %s", name)
	}
	return nil
}

func validateLaunchEvidence(files fs.FS, scenario Case, r result) error {
	log, err := files.Open("bridge.log")
	if err != nil {
		return err
	}
	defer log.Close()
	var runs []string
	var sessions []launch
	var method string
	var id uint64
	var shutdown bool
	observed := make(map[string]bool)
	documents := make(map[string]observation)
	var replay languageReplay
	switch scenario.ID {
	case "language.file-recognition":
		replay = &recognitionReplay{}
	case "language.completion":
		replay = &completionReplay{}
	case "language.diagnostics":
		replay = newDiagnosticReplay(r.Editor)
	}
	scanner := bufio.NewScanner(log)
	// Incoming frames can occupy one MiB, plus the human-readable trace prefix.
	scanner.Buffer(make([]byte, 4096), 1024*1024+16)
	for scanner.Scan() {
		line := scanner.Text()
		if call, ok := strings.CutPrefix(line, "> "); ok {
			if method != "" {
				return fmt.Errorf("bridge.log lacks reply to %s", method)
			}
			number, operation, _ := strings.Cut(call, " ")
			switch operation {
			case "launch":
				if scenario.runtime == nil {
					continue
				}
			case "execution.start", "debug.launch", "shutdown":
			default:
				if scenario.language == nil || !slices.Contains(scenario.operations, operation) {
					continue
				}
			}
			id, err = strconv.ParseUint(number, 10, 64)
			if err != nil || id == 0 {
				return fmt.Errorf("invalid bridge call %q", call)
			}
			method = operation
			continue
		}
		data, reply := strings.CutPrefix(line, "< ")
		if method == "" || !reply {
			continue
		}
		var msg message
		if err := json.Unmarshal([]byte(data), &msg); err != nil {
			return fmt.Errorf("invalid bridge reply: %w", err)
		}
		if msg.ID != id {
			continue // Session events can arrive before the response.
		}
		if msg.Error != "" {
			return fmt.Errorf("failed bridge call %s: %s", method, msg.Error)
		}
		if scenario.language != nil && method != "shutdown" {
			if err := validateLanguageReply(method, msg.Result, documents, replay); err != nil {
				return fmt.Errorf("%s: %w", method, err)
			}
		}
		observed[method] = true
		switch method {
		case "execution.start":
			var run struct{ ID string }
			if err := json.Unmarshal(msg.Result, &run); err != nil || run.ID == "" {
				return fmt.Errorf("missing execution ID in bridge reply")
			}
			runs = append(runs, run.ID)
		case "launch", "debug.launch":
			var response struct {
				launch
				Outcome string
			}
			if err := json.Unmarshal(msg.Result, &response); err != nil {
				return fmt.Errorf("invalid debugger launch reply: %w", err)
			}
			if method == "launch" && (response.Outcome == "failed" || response.Outcome == "rejected") {
				break // Runtime admission probes intentionally reject some launches.
			}
			if response.Session == "" || response.PID <= 0 {
				return fmt.Errorf("missing debugger session identity in bridge reply")
			}
			sessions = append(sessions, response.launch)
		case "shutdown":
			if replay != nil {
				if err := replay.complete(); err != nil {
					return err
				}
			}
			shutdown = true
		}
		method = ""
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read bridge.log: %w", err)
	}
	if !shutdown || method != "" {
		return fmt.Errorf("bridge.log lacks completed driver shutdown")
	}
	if scenario.language != nil {
		for _, op := range scenario.operations {
			if !observed[op] {
				return fmt.Errorf("bridge.log lacks completed %s observation", op)
			}
		}
	}
	if len(runs) != len(r.Executions) || len(runs) == 0 && slices.Contains(scenario.operations, "execution.start") {
		return fmt.Errorf("execution evidence has %d records for %d starts", len(r.Executions), len(runs))
	}
	for i, run := range r.Executions {
		if run == nil || run.ID != runs[i] || run.Terminal == nil || run.Terminal.Outcome == "" {
			return fmt.Errorf("incomplete execution record for %s", runs[i])
		}
	}
	switch {
	case scenario.debugger != nil:
		if r.Debugger == nil || len(sessions) == 0 || len(r.Debugger.Sessions) != len(sessions) {
			return fmt.Errorf("missing debugger sessions for %d launches", len(sessions))
		}
		for i, session := range r.Debugger.Sessions {
			if session == nil || session.Launch != sessions[i] || session.End == nil || !validAdapterExit(session.Launch.PID, session.AdapterExit) {
				return fmt.Errorf("incomplete debugger session %s", sessions[i].Session)
			}
		}
	case scenario.runtime != nil:
		if r.Runtime == nil || len(r.Runtime.Debug) != len(sessions) {
			return fmt.Errorf("missing runtime debugger sessions for %d launches", len(sessions))
		}
		for i, session := range r.Runtime.Debug {
			if session.Launch != sessions[i] || session.Exited != session.Launch.PID {
				return fmt.Errorf("incomplete runtime debugger session %s", sessions[i].Session)
			}
		}
	}
	return nil
}

func validateApplicationEvidence(files fs.FS, scenario Case, apps []*runtimeApplicationEvidence, cleanup map[string]string) error {
	endpoints := make(map[string]string)
	resources := make(map[string]bool)
	for _, app := range apps {
		if app == nil || app.Name == "" || strings.ContainsAny(app.Name, "/\\") || app.PID <= 0 || app.Endpoint == "" || len(app.Events) == 0 {
			return fmt.Errorf("incomplete Wire application record")
		}
		trace := "wire-" + app.Name + ".log"
		if endpoints[app.Name] != "" {
			return fmt.Errorf("duplicate Wire application %s", app.Name)
		}
		if err := checkApplicationTrace(files, trace, app.Endpoint); err != nil {
			return err
		}
		resource := fmt.Sprintf("Wire application %s (%d)", app.Name, app.PID)
		if cleanup[resource] != "closed" {
			return fmt.Errorf("missing cleanup for %s", resource)
		}
		endpoints[app.Name], resources[resource] = app.Endpoint, true
	}
	required := scenario.applications
	if scenario.ID == "debugger.suspended-host-loss" && endpoints["A"] != "" && endpoints["A"] == endpoints["B"] {
		// debugHostLoss keeps B bound while starting a distinct endpoint.
		required = append(slices.Clone(required), "replacement")
	}
	for _, name := range required {
		if endpoints[name] == "" {
			return fmt.Errorf("missing required Wire application %s", name)
		}
	}
	for resource := range cleanup {
		if strings.HasPrefix(resource, "Wire application ") && !resources[resource] {
			return fmt.Errorf("missing application record for %s", resource)
		}
	}
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, "wire-") && strings.HasSuffix(name, ".log") && endpoints[strings.TrimSuffix(strings.TrimPrefix(name, "wire-"), ".log")] == "" {
			return fmt.Errorf("missing application record for %s", name)
		}
	}
	return nil
}

func checkApplicationTrace(files fs.FS, name, endpoint string) error {
	if err := checkEvidenceFile(files, name, true); err != nil {
		return err
	}
	file, err := files.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	// stderr can also write diagnostics to the fixture trace.
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var event wireEvent
		if json.Unmarshal(scanner.Bytes(), &event) == nil && event.Event == "ready" {
			if event.Endpoint == endpoint {
				return nil
			}
			break
		}
	}
	return fmt.Errorf("%s lacks Wire readiness at %s", name, endpoint)
}

func validateLanguageReply(method string, data json.RawMessage, documents map[string]observation, replay languageReplay) error {
	if strings.HasPrefix(method, "server.") {
		var server struct {
			PID     *int
			Failure string
		}
		if err := json.Unmarshal(data, &server); err != nil {
			return err
		}
		if server.PID == nil || *server.PID < 0 || method == "server.disrupt" && server.Failure == "" {
			return fmt.Errorf("missing server observation")
		}
		if replay != nil {
			return replay.observe(method, observation{PID: *server.PID, Failure: server.Failure})
		}
		return nil
	}
	var document observation
	if err := json.Unmarshal(data, &document); err != nil {
		return err
	}
	if document.URI == "" || document.Handle == "" || document.Path == "" || document.Revision == "" {
		return fmt.Errorf("missing document identity")
	}
	opening := method == "document.open" || method == "document.create"
	if !opening {
		previous, ok := documents[document.Handle]
		if !ok || previous.URI != document.URI || previous.Path != document.Path {
			return fmt.Errorf("document handle does not identify an open document")
		}
		if err := checkDocumentRevision(method, previous.Revision, document.Revision); err != nil {
			return err
		}
	}
	if method == "document.close" {
		delete(documents, document.Handle)
	} else {
		documents[document.Handle] = document
	}
	switch method {
	case "document.open", "document.create":
		if document.Language == "" {
			return fmt.Errorf("missing document language")
		}
	case "diagnostics":
		if document.Diagnostics == nil {
			return fmt.Errorf("missing diagnostic publication")
		}
	case "completion":
		if document.Candidates == nil {
			return fmt.Errorf("missing completion candidates")
		}
	case "definition":
		if document.Target == nil || document.Target.Path == "" || document.Target.Position == nil {
			return fmt.Errorf("missing definition target")
		}
	case "hover":
		if document.Hover == "" {
			return fmt.Errorf("missing hover text")
		}
	case "signature":
		if len(document.Signatures) == 0 {
			return fmt.Errorf("missing call signatures")
		}
	case "symbols":
		if len(document.Symbols) == 0 || document.Target == nil || document.Target.Path == "" || document.Target.Position == nil {
			return fmt.Errorf("missing outline symbols or navigation target")
		}
	case "highlighting":
		if len(document.Categories) == 0 {
			return fmt.Errorf("missing semantic categories")
		}
	}
	if replay != nil {
		return replay.observe(method, document)
	}
	return nil
}
