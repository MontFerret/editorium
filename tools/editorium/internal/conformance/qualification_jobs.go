package conformance

import (
	"fmt"
	"strings"
)

// HostedJob is status metadata for the corresponding Actions run attempt.
type HostedJob struct {
	Name, Status, Conclusion string
	RunID                    int64 `json:"run_id"`
	RunAttempt               int   `json:"run_attempt"`
}

func hostedWorkerStatus(run, name string, jobs []HostedJob) (string, string) {
	var matches []HostedJob
	for _, job := range jobs {
		if job.Name == name || strings.HasSuffix(job.Name, " / "+name) {
			matches = append(matches, job)
		}
	}
	if len(matches) != 1 {
		return "blocked", fmt.Sprintf("expected one GitHub Actions job for %q, found %d", name, len(matches))
	}
	job := matches[0]
	attempt := fmt.Sprintf("%d-%d", job.RunID, job.RunAttempt)
	if job.RunID <= 0 || job.RunAttempt <= 0 || attempt != run {
		return "blocked", fmt.Sprintf("GitHub Actions job %q belongs to %s, expected %s", job.Name, attempt, run)
	}
	if job.Status == "completed" && job.Conclusion == "cancelled" {
		return "cancelled", "GitHub Actions cancelled " + job.Name
	}
	if job.Status != "completed" || job.Conclusion != "success" {
		return "blocked", fmt.Sprintf("GitHub Actions job %q has status %q and conclusion %q", job.Name, job.Status, job.Conclusion)
	}
	return "complete", ""
}
