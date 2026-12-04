package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/url"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/MontFerret/ferretd/client"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const resultLimit = 256 << 10

func failure(kind string, err error) terminal {
	return terminal{Outcome: "failed", Kind: kind, Text: boundedText(err.Error(), 4096)}
}

func cancelled(text string) terminal {
	return terminal{Outcome: "cancelled", Kind: "cancelled", Text: text}
}

func unconfirmed(d *daemon, err error) terminal {
	result := daemonFailure(d, errors.Join(errors.New("cancellation requested; daemon cancellation could not be confirmed"), err))
	result.CancellationPending = true
	return result
}

func daemonFailure(d *daemon, err error) terminal {
	transportLost := errors.Is(err, client.ErrDaemonUnavailable) ||
		errors.Is(err, client.ErrExecutionServiceClosed) || status.Code(err) == codes.Unavailable
	if d.process != nil {
		if transportLost {
			select {
			case <-d.process.done:
			case <-time.After(250 * time.Millisecond):
			}
		}
		select {
		case <-d.process.done:
			return failure("daemon-terminated", fmt.Errorf("ferretd terminated unexpectedly: %s: %w", d.process.details(), err))
		default:
		}
	}
	switch {
	case transportLost, errors.Is(err, client.ErrRuntimeUnavailable), errors.Is(err, client.ErrWorkspaceNotFound):
		return failure("connection", err)
	case errors.Is(err, client.ErrInvalidExecutionOptions), errors.Is(err, client.ErrInvalidExecutionParameters):
		return failure("configuration", err)
	default:
		return failure("execution", err)
	}
}

func executionResult(execution client.Execution) terminal {
	var result terminal
	switch execution.State {
	case client.ExecutionStateCompleted:
		result = terminal{Outcome: "completed", Kind: "success"}
	case client.ExecutionStateCancelled:
		result = cancelled("Execution cancellation confirmed by ferretd.")
	default:
		result = terminal{Outcome: "failed", Kind: "runtime", Text: "Ferret execution failed"}
		if execution.Failure != nil {
			result.Text = diagnosticText(execution.Failure.Message, execution.Failure.Diagnostics)
			if execution.Failure.Category == client.FailureCategoryCleanup {
				result.Kind = "cleanup"
				result.CleanupFailed = true
			}
		}
	}
	if execution.Output != nil && len(execution.Output.Data) > 0 {
		result.ContentType = execution.Output.ContentType
		result.ResultPresent = true
		result.Result, result.Truncated = renderValue(execution.Output.Data, result.ContentType)
	}
	return result
}

func renderValue(data []byte, contentType string) (text string, truncated bool) {
	if len(data) > resultLimit {
		return "", true
	}
	media, _, _ := mime.ParseMediaType(contentType)
	// Bound pretty-print expansion for deeply nested JSON before allocating it.
	isJSON := media == "application/json" || strings.HasSuffix(media, "+json")
	if isJSON && len(data) <= 8<<10 && bytes.Count(data, []byte{'{'})+bytes.Count(data, []byte{'['}) <= 32 {
		var pretty bytes.Buffer
		if json.Indent(&pretty, data, "", "  ") == nil {
			if pretty.Len() <= resultLimit && bytes.Count(pretty.Bytes(), []byte{'\n'}) < 2000 {
				return pretty.String(), false
			}
		}
	}
	text = boundedText(string(data), resultLimit)
	if lines := strings.SplitN(text, "\n", 2001); len(lines) > 2000 {
		return strings.Join(lines[:2000], "\n"), true
	}
	return text, len(text) < len(data)
}

func diagnosticText(message string, diagnostics []client.Diagnostic) string {
	var result strings.Builder
	result.WriteString(boundedText(message, 4096))
	for _, d := range diagnostics {
		if result.Len() >= 24<<10 {
			result.WriteString("\n[Diagnostics truncated]")
			break
		}
		path := d.URI
		if uri, err := url.Parse(d.URI); err == nil && uri.Scheme == "file" {
			path = uri.Path
			if goruntime.GOOS == "windows" {
				if uri.Host != "" {
					path = "//" + uri.Host + path
				} else {
					path = strings.TrimPrefix(path, "/")
				}
			}
			path = filepath.FromSlash(path)
		}
		fmt.Fprintf(&result, "\n%s:%d:%d %s", boundedText(path, 1024), d.Range.Start.Line+1,
			d.Range.Start.Character+1, boundedText(d.Message, 2048))
	}
	return result.String()
}

func boundedText(text string, limit int) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return '�'
		}
		return r
	}, text)
	if len(text) > limit {
		text = text[:limit]
		for !utf8.ValidString(text) && len(text) > limit-utf8.UTFMax {
			text = text[:len(text)-1]
		}
	}
	return text
}
