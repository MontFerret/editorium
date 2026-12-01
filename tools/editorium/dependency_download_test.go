package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func TestDownloadDependencyRetriesOnlyTransientHTTPFailures(t *testing.T) {
	tests := []struct {
		name     string
		statuses []int
		wantErr  string
	}{
		{"rate limit and server recovery", []int{429, 503, 200}, ""},
		{"exhausted", []int{429, 500, 503}, "HTTP Service Unavailable"},
		{"not found", []int{404}, "HTTP Not Found"},
		{"not authorized", []int{403}, "HTTP Forbidden"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			attempts := 0
			client := doerFunc(func(request *http.Request) (*http.Response, error) {
				t.Helper()
				if attempts >= len(test.statuses) {
					t.Fatalf("unexpected attempt %d", attempts+1)
				}
				if _, ok := request.Context().Deadline(); !ok {
					t.Fatal("download attempt has no deadline")
				}
				response := testResponse(test.statuses[attempts], []byte("downloaded"))
				attempts++
				response.Header = http.Header{"Retry-After": {"0"}}
				return response, nil
			})

			var contents []byte
			err := downloadDependency(t.Context(), client, "https://example.test/archive", func(body io.Reader) error {
				var readErr error
				contents, readErr = io.ReadAll(body)
				return readErr
			})
			if attempts != len(test.statuses) {
				t.Fatalf("attempts = %d, want %d", attempts, len(test.statuses))
			}
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Fatalf("error = %v, want %s", err, test.wantErr)
				}
				return
			}
			if err != nil || string(contents) != "downloaded" {
				t.Fatalf("download = %q, %v", contents, err)
			}
		})
	}
}

func TestDownloadDependencyCancellationStopsBackoff(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	attempts := 0
	client := doerFunc(func(*http.Request) (*http.Response, error) {
		attempts++
		cancel()
		response := testResponse(429, nil)
		response.Header = http.Header{"Retry-After": {"900"}}
		return response, nil
	})
	err := downloadDependency(ctx, client, "https://example.test/archive", func(io.Reader) error {
		t.Fatal("unexpected response body")
		return nil
	})
	if !errors.Is(err, context.Canceled) || attempts != 1 {
		t.Fatalf("download error = %v, attempts = %d", err, attempts)
	}
}

func TestDownloadFileDiscardsPartialBodyBeforeRetry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "archive")
	writeTestFile(t, path, []byte("previous"), 0o644)
	attempts := 0
	client := doerFunc(func(*http.Request) (*http.Response, error) {
		attempts++
		contents, err := os.ReadFile(path)
		if err != nil || string(contents) != "previous" {
			t.Fatalf("destination before attempt %d = %q, %v", attempts, contents, err)
		}
		switch attempts {
		case 1:
			response := testResponse(200, nil)
			response.Body = io.NopCloser(io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(io.ErrUnexpectedEOF)))
			return response, nil
		case 2:
			return nil, os.ErrDeadlineExceeded
		default:
			return testResponse(200, []byte("complete")), nil
		}
	})
	if err := downloadFile(t.Context(), client, "https://example.test/archive", path); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(path)
	if err != nil || string(contents) != "complete" || attempts != 3 {
		t.Fatalf("completed file = %q, %v, attempts = %d", contents, err, attempts)
	}
	if files, err := os.ReadDir(filepath.Dir(path)); err != nil || len(files) != 1 {
		t.Fatalf("files after download = %v, %v", files, err)
	}
}

func TestDownloadRetryAfterIsBounded(t *testing.T) {
	now := time.Unix(0, 0).UTC()
	for header, want := range map[string]time.Duration{
		"0":   0,
		"900": 10 * time.Second,
		"":    time.Second,
		now.Add(4 * time.Second).Format(http.TimeFormat): 4 * time.Second,
	} {
		if got := downloadRetryDelay(header, time.Second, now); got != want {
			t.Errorf("Retry-After %q = %s, want %s", header, got, want)
		}
	}
}
