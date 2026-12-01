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
	"syscall"
	"time"
)

const (
	dependencyDownloadAttempts = 3
	dependencyDownloadTimeout  = 3 * time.Minute
	maximumRetryAfter          = 10 * time.Second
)

func downloadDependency(ctx context.Context, client httpDoer, url string, receive func(io.Reader) error) error {
	if client == nil {
		client = http.DefaultClient
	}

	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		delay := time.Second << attempt
		retry, err := downloadDependencyAttempt(ctx, client, url, receive, &delay)
		if err == nil {
			return nil
		}
		if !retry || attempt == dependencyDownloadAttempts-1 {
			return fmt.Errorf("cannot download %s: %w", url, err)
		}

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

func downloadDependencyAttempt(ctx context.Context, client httpDoer, url string, receive func(io.Reader) error, delay *time.Duration) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, dependencyDownloadTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false, err
	}

	response, err := client.Do(request)
	if err != nil {
		return transientDownloadError(err), err
	}
	defer response.Body.Close()

	if status := response.StatusCode; status < 200 || status >= 300 {
		retry := status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500 && status < 600
		if retry {
			*delay = downloadRetryDelay(response.Header.Get("Retry-After"), *delay, time.Now())
		}
		return retry, fmt.Errorf("HTTP %s", response.Status)
	}

	err = receive(response.Body)
	return transientDownloadError(err), err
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
