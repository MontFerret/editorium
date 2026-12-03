package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

func readQualificationJobs(path string) ([]conformance.HostedJob, error) {
	if path == "" {
		return nil, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var jobs []conformance.HostedJob
	input := json.NewDecoder(file)
	for {
		var job conformance.HostedJob
		err := input.Decode(&job)
		if errors.Is(err, io.EOF) {
			return jobs, nil
		}
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
}
