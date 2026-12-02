package conformance

import (
	"encoding/json"
)

const CaseID = "debugger.wire.breakpoint-inspection"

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
	Root                   *string
	Page                   *debugPageRequest
	Reads                  *int64
}
