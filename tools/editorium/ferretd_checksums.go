package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path/filepath"
)

// Release qualification refreshes the official manifest after restoring archives.
func refreshFerretdChecksums(ctx context.Context, root string, client httpDoer) error {
	version, err := readFerretdVersion(root)
	if err != nil {
		return err
	}
	url, err := releaseAssetURL(version, checksumAsset)
	if err != nil {
		return err
	}

	var contents bytes.Buffer
	if err := downloadDependency(ctx, client, url, func(body io.Reader) error {
		contents.Reset()
		return copyLimited(&contents, body, 1024*1024, "ferretd checksum manifest")
	}); err != nil {
		return err
	}
	checksums, err := parseChecksums(contents.String())
	if err != nil {
		return err
	}
	for _, target := range ferretdTargets {
		if _, ok := checksums[target.Artifact]; !ok {
			return fmt.Errorf("%s does not contain %s for %s", checksumAsset, target.Artifact, target.ID)
		}
	}
	for _, target := range ferretdTargets {
		path := filepath.Join(root, ".dist", "ferretd", version, target.ID, checksumAsset)
		if err := writeFileAtomic(path, contents.Bytes(), 0o644); err != nil {
			return err
		}
	}
	return nil
}
