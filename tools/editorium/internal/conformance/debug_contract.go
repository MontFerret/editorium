package conformance

import (
	"fmt"
	"path/filepath"
)

type debugFrame struct {
	Handle, Name string
	Position     location
}

type debugBinding struct {
	Requested, Resolved location
	Verified            bool
}

type debugSelection struct {
	Frame    string
	Position location
}

type debugRow struct {
	Handle, Name, Kind string
	Display, Type      *string
	Expandable         bool
	Native             bool
	Named, Indexed     *int
}

type debugPageRequest struct {
	Filter       string
	Start, Count int
}

type debugPage struct {
	View     *debugView
	Rows     []debugRow
	Next     string
	Error    string
	Requests []debugPageRequest
}

type debugView struct {
	Name  string
	Count *int
}

type debugExit struct {
	PID    int
	Code   *int
	Signal string
	Forced bool
}

type debugEnd struct {
	StopRequested, ShutdownRequested bool
	TransportFailure                 string
	Outcome, Diagnostic              string
	ExitCode                         *int
}

type debugInspection struct {
	ID, Frame, Node         string
	FirstName, FirstDisplay string
	Generation, Sequence    int
	Rows                    int
}

type debugRecord struct {
	Launch      launch
	WireBinding uint64
	Stops       []stop
	Bindings    []debugBinding
	End         *debugEnd
	AdapterExit debugExit
}

type debugEvidence struct {
	Sessions      []*debugRecord
	Fixtures      runtimeEvidence
	ReleasedReads *int64
	Reads         []debugRead
}

type debugRead struct {
	Phase         string
	Before, After int64
	Pages         []debugPageRequest
}

func locationMatches(position location, path string, line int) bool {
	return filepath.Clean(position.Path) == path && position.Line != nil && *position.Line == line
}

func debugDisplay(row debugRow) string {
	if row.Display == nil {
		return "<unavailable>"
	}
	return fmt.Sprintf("%q", *row.Display)
}

func debugOutcome(end debugEnd, exit debugExit) string {
	if end.TransportFailure != "" || exit.Forced || exit.Signal != "" || exit.Code == nil || *exit.Code != 0 {
		return "failed"
	}
	if end.StopRequested {
		if end.Diagnostic != "" || !end.ShutdownRequested {
			return "failed"
		}
		if end.ExitCode == nil || *end.ExitCode == 130 {
			return "cancelled"
		}
		return "failed"
	}
	if end.ExitCode != nil && *end.ExitCode == 0 {
		return "completed"
	}
	return "failed"
}

func validAdapterExit(launched int, exit debugExit) bool {
	return launched > 0 && exit.PID == launched && exit.Code != nil && exit.Signal == "" && !exit.Forced
}

func matchesInspection(observed, start debugInspection) bool {
	return observed.ID != "" && observed.ID == start.ID && observed.Generation == start.Generation &&
		observed.Frame == start.Frame && observed.Node == start.Node && observed.Sequence > 0 && observed.Rows > 0
}
