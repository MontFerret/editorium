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
	contents, _, err := fetchFerretdChecksums(ctx, version, client)
	if err != nil {
		return err
	}
	for _, target := range ferretdTargets {
		path := filepath.Join(root, ".dist", "ferretd", version, target.ID, checksumAsset)
		if err := writeFileAtomic(path, contents, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func fetchFerretdChecksums(ctx context.Context, version string, client httpDoer) ([]byte, map[string]string, error) {
	url, err := releaseAssetURL(version, checksumAsset)
	if err != nil {
		return nil, nil, err
	}

	var contents bytes.Buffer
	if err := downloadDependency(ctx, client, url, func(body io.Reader) error {
		contents.Reset()
		return copyLimited(&contents, body, 1024*1024, "ferretd checksum manifest")
	}); err != nil {
		return nil, nil, err
	}
	checksums, err := parseChecksums(contents.String())
	if err != nil {
		return nil, nil, err
	}
	for _, target := range ferretdTargets {
		if _, ok := checksums[target.Artifact]; !ok {
			return nil, nil, fmt.Errorf("%s does not contain %s for %s", checksumAsset, target.Artifact, target.ID)
		}
	}

	return contents.Bytes(), checksums, nil
}
