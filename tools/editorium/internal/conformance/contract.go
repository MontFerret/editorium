package conformance

import (
	"encoding/json"
	"strings"
)

const CaseID = "debugger.wire.breakpoint-inspection"

func Matches(filter string) bool {
	return filter == "" || CaseID == filter || strings.HasPrefix(CaseID, filter+".")
}

var operations = []string{"open", "configure", "discover", "select", "breakpoint", "launch", "locals", "stop", "shutdown"}

type message struct {
	ID                    uint64
	Event, Session, Error string
	Result, Data          json.RawMessage
}
type greeting struct {
	Token, Editor, Version string
	Protocol               int
	Operations             []string
}
type entry struct{ Name, Provider string }
type location struct {
	Path         string
	Line, Column *int
}
type stop struct {
	Reason, Frame string
	Generation    int
	Position      location
	Verified      bool
}
type variable struct{ Name, Display, Type string }
type launch struct {
	Session, Runtime string
	PID              int
}
type wireEvent struct {
	Event, Token, Endpoint string
	ID                     uint64
}
