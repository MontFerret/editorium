package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestLanguageExpectationsRejectWrongResults(t *testing.T) {
	actual := span{point{0, 14}, point{0, 15}}
	wrong := span{point{0, 13}, point{0, 14}}
	values := []diagnostic{{Severity: "error", Range: &actual}}
	candidates := []string{"other"}
	for _, test := range []struct {
		name   string
		err    error
		reason string
	}{
		{"incorrect diagnostic", checkDiagnostics(&values, &wrong, nil), "missing error"},
		{"missing publication", checkDiagnostics(nil, nil, nil), "publication"},
		{"obsolete diagnostic", checkDiagnostics(&values, &actual, &actual), "obsolete"},
		{"missing completion", checkCandidate(&candidates, "cobaltLocal"), "missing completion"},
		{"formatting drift", checkFormatted("return 1\n\n", "return 1\n"), "formatted text"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.err == nil || !strings.Contains(test.err.Error(), test.reason) {
				t.Fatal(test.err)
			}
		})
	}
}
func TestLanguageObservationRejectsStaleRevision(t *testing.T) {
	b, driver := testBridge(t)
	d := observation{Handle: "open-1", URI: "file:///a.fql", Path: "/a.fql", Revision: "3"}
	go func() {
		var request message
		if json.NewDecoder(driver).Decode(&request) != nil {
			return
		}
		stale := d
		stale.Revision = "2"
		json.NewEncoder(driver).Encode(map[string]any{"id": request.ID, "result": stale})
	}()
	var phase string
	s := languageSession{ctx: t.Context(), bridge: b, phase: &phase}
	s.diagnose(d, nil, nil)
	if s.err == nil || !strings.Contains(s.err.Error(), "stale diagnostics") || phase != "diagnostics" {
		t.Fatal(phase, s.err)
	}
}
func TestLanguageOperationDeadline(t *testing.T) {
	b, driver := testBridge(t)
	go func() { var request message; json.NewDecoder(driver).Decode(&request) }()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	var phase string
	s := languageSession{ctx: ctx, bridge: b, phase: &phase}
	s.call("completion", nil)
	if !errors.Is(s.err, context.DeadlineExceeded) || phase != "completion" {
		t.Fatal(phase, s.err)
	}
}

func TestLanguageCatalogCoversRequiredContracts(t *testing.T) {
	covered := map[string]bool{}
	for _, scenario := range Select("language") {
		if scenario.language == nil || len(scenario.files) == 0 || len(scenario.operations) < 2 {
			t.Fatalf("incomplete case %s", scenario.ID)
		}
		for _, id := range scenario.contracts {
			covered[id] = true
		}
	}
	for _, contract := range []string{"file-recognition", "diagnostics", "document-sync", "completion", "hover", "definition", "format", "highlighting", "lifecycle"} {
		if !covered["language."+contract] {
			t.Errorf("missing language contract %s", contract)
		}
	}
}
