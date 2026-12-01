package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	dependencyDownloadAttempts = 3
	dependencyDownloadTimeout  = 3 * time.Minute
	maximumRetryAfter          = 10 * time.Second
)

var errExpiredReleaseRedirect = errors.New("GitHub release asset redirect expired")

func downloadDependency(ctx context.Context, client httpDoer, url string, receive func(io.Reader) error) error {
	if client == nil {
		client = http.DefaultClient
	}

	refreshReleaseRedirect := false
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		delay := time.Second << attempt
		retry, err := downloadDependencyAttempt(ctx, client, url, receive, &delay, refreshReleaseRedirect)
		if err == nil {
			return nil
		}
		if !retry || attempt == dependencyDownloadAttempts-1 {
			return fmt.Errorf("cannot download %s: %w", url, err)
		}
		refreshReleaseRedirect = refreshReleaseRedirect || errors.Is(err, errExpiredReleaseRedirect)

		fmt.Fprintf(os.Stderr, "Retrying download from %s after attempt %d: %v\n", url, attempt+1, err)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func downloadDependencyAttempt(ctx context.Context, client httpDoer, url string, receive func(io.Reader) error, delay *time.Duration, refreshReleaseRedirect bool) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, dependencyDownloadTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false, err
	}
	if refreshReleaseRedirect {
		// A cached redirect can outlive the signed GitHub asset URL it points to.
		query := request.URL.Query()
		query.Set("editorium_retry", strconv.FormatInt(time.Now().UnixNano(), 10))
		request.URL.RawQuery = query.Encode()
		request.Header.Set("Cache-Control", "no-cache")
	}

	response, err := client.Do(request)
	if err != nil {
		return transientDownloadError(err), err
	}
	defer response.Body.Close()

	if status := response.StatusCode; status < 200 || status >= 300 {
		if expiredGitHubReleaseRedirect(request, response) {
			return true, fmt.Errorf("HTTP %d: %w", status, errExpiredReleaseRedirect)
		}
		retry := status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500 && status < 600
		if retry {
			*delay = downloadRetryDelay(response.Header.Get("Retry-After"), *delay, time.Now())
		}
		return retry, fmt.Errorf("HTTP %s", response.Status)
	}

	err = receive(response.Body)
	return transientDownloadError(err), err
}

func expiredGitHubReleaseRedirect(request *http.Request, response *http.Response) bool {
	if response.StatusCode != 618 ||
		request.URL.Hostname() != "github.com" || !strings.Contains(request.URL.Path, "/releases/download/") ||
		response.Request == nil || response.Request.URL.Hostname() != "release-assets.githubusercontent.com" {
		return false
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 4096))
	return err == nil && strings.Contains(string(body), "jwt:expired")
}

func transientDownloadError(err error) bool {
	var networkError net.Error
	return errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.EPIPE) ||
		errors.As(err, &networkError) && networkError.Timeout()
}

func downloadRetryDelay(header string, fallback time.Duration, now time.Time) time.Duration {
	if seconds, err := strconv.ParseInt(header, 10, 64); err == nil && seconds >= 0 {
		return time.Duration(min(seconds, int64(maximumRetryAfter/time.Second))) * time.Second
	}
	if date, err := http.ParseTime(header); err == nil {
		return max(0, min(date.Sub(now), maximumRetryAfter))
	}
	return fallback
}

func downloadFile(ctx context.Context, client httpDoer, url, destination string) error {
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}

	return downloadDependency(ctx, client, url, func(body io.Reader) error {
		temporary, err := os.CreateTemp(filepath.Dir(destination), filepath.Base(destination)+".partial-")
		if err != nil {
			return err
		}

		temporaryPath := temporary.Name()
		defer os.Remove(temporaryPath)

		_, copyErr := io.Copy(temporary, body)
		closeErr := temporary.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}

		return replaceFile(temporaryPath, destination)
	})
}
