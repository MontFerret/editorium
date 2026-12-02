package conformance

import "strings"

// HostedJob is status metadata for the corresponding Actions run attempt.
type HostedJob struct {
	Name, Status, Conclusion string
}

func missingWorker(run string, worker Worker, jobs []HostedJob) WorkerRecord {
	record := WorkerRecord{Run: run, Worker: worker.ID, Status: "missing", Detail: "Worker completion record did not arrive"}
	if worker.JobName == "" {
		return record
	}
	for _, job := range jobs {
		if job.Name != worker.JobName && !strings.HasSuffix(job.Name, " / "+worker.JobName) {
			continue
		}
		switch job.Conclusion {
		case "cancelled":
			record.Status, record.Detail = "cancelled", "GitHub Actions cancelled the worker"
		case "skipped":
			record.Detail = "GitHub Actions skipped the worker"
		default:
			record.Detail = "Worker evidence missing (GitHub Actions job: " + job.Status + " " + job.Conclusion + ")"
		}
		return record
	}
	return record
}
