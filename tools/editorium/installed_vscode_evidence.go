package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type installedVSIXEvidence struct {
	Artifact, SHA256, Revision, Target, Outcome string
}

func recordInstalledVSIX(ctx context.Context, root, target, packagePath, evidencePath string, test func() error) error {
	digest, err := sha256File(packagePath)
	if err != nil {
		return err
	}
	revision, err := gitOutput(ctx, root, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	record := installedVSIXEvidence{Artifact: filepath.Base(packagePath), SHA256: digest, Revision: revision, Target: target, Outcome: "failed"}
	testErr := test()
	after, err := sha256File(packagePath)
	if err == nil && after != digest {
		err = fmt.Errorf("installed VSIX changed during acceptance")
	}
	if testErr == nil && err == nil {
		record.Outcome = "passed"
	}
	data, encodeErr := json.MarshalIndent(record, "", "  ")
	if encodeErr != nil {
		return errors.Join(testErr, err, encodeErr)
	}
	return errors.Join(testErr, err, writeFileAtomic(evidencePath, data, 0600))
}

func checkInstalledReleaseVSIX(root, directory, evidencePath, version string) error {
	if !filepath.IsAbs(directory) {
		directory = filepath.Join(root, directory)
	}
	if !filepath.IsAbs(evidencePath) {
		evidencePath = filepath.Join(root, evidencePath)
	}
	data, err := os.ReadFile(evidencePath)
	if err != nil {
		return err
	}
	var record installedVSIXEvidence
	if err := json.Unmarshal(data, &record); err != nil {
		return err
	}
	const target = "linux-x64"
	name := vsixFilename(version, vscodeTarget{ID: target})
	revision, err := gitOutput(context.Background(), root, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	digest, err := sha256File(filepath.Join(directory, name))
	if err != nil {
		return err
	}
	if record.Target != target || record.Artifact != name || record.Revision != revision || record.SHA256 != digest || record.Outcome != "passed" {
		return fmt.Errorf("installed acceptance does not verify this release VSIX")
	}
	return nil
}
