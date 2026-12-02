package conformance

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"time"
)

var errMissingDriverOperation = errors.New("required driver operation missing")

func acceptDriver(conn net.Conn, secret, editor string, trace io.Writer, required []string) (*bridge, string, error) {
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	if !scanner.Scan() {
		return nil, "", fmt.Errorf("driver disconnected before handshake: %v", scanner.Err())
	}
	var hello greeting
	if e := json.Unmarshal(scanner.Bytes(), &hello); e != nil {
		return nil, "", e
	}
	if hello.Token != secret || hello.Protocol != 1 || hello.Editor != editor || hello.Version == "" {
		return nil, "", fmt.Errorf("invalid driver handshake for %s", editor)
	}

	conn.SetReadDeadline(time.Time{})
	b := newBridge(conn, scanner, trace)

	for _, op := range required {
		if !slices.Contains(hello.Operations, op) {
			return nil, hello.Version, errors.Join(fmt.Errorf("%w: %s", errMissingDriverOperation, op), b.shutdown())
		}
	}
	return b, hello.Version, nil
}
