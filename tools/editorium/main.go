package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
)

const usage = `Usage:
  editorium extensions
  editorium run <prepare|build|test|lint|clean> [extension ...]
  editorium package <extension>
  editorium package-check <extension>
  editorium install <extension>
  editorium matrix <extension>
  editorium test-installed <extension>
  editorium proto <sync|generate|check> [extension]
  editorium release <extension> <version|major|minor|patch|preid>
  editorium conformance <plan|run|native|report> [options]
  editorium release-ci <operation> --tag <tag> [options]`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := execute(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func execute(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return usageError("")
	}

	root, err := repositoryRoot()
	if err != nil {
		return err
	}

	switch args[0] {
	case "extensions":
		if len(args) != 1 {
			return usageError("extensions accepts no arguments")
		}

		for _, name := range extensionNames() {
			fmt.Println(name)
		}

		return nil
	case "run":
		if len(args) < 2 {
			return usageError("run requires an operation")
		}

		return runExtensions(ctx, root, args[1], args[2:])
	case "package", "package-check", "install", "matrix", "test-installed":
		if len(args) != 2 {
			return usageError(fmt.Sprintf("%s requires exactly one extension", args[0]))
		}

		return runExplicitExtension(ctx, root, args[0], args[1])
	case "proto":
		return runProtoCommand(ctx, root, args[1:])
	case "release":
		if len(args) != 3 {
			return usageError("release requires exactly one extension and one version or increment")
		}

		return runRelease(ctx, root, args[1], args[2])
	case "conformance":
		return runConformanceCommand(ctx, root, args[1:])
	case "release-ci":
		return runReleaseCI(root, args[1:])
	case "ci-refresh-ferretd-checksums":
		if len(args) != 1 {
			return usageError("ci-refresh-ferretd-checksums accepts no arguments")
		}
		return refreshFerretdChecksums(ctx, root, nil)
	case "ci-prefetch-ferretd-archives":
		if len(args) != 1 {
			return usageError("ci-prefetch-ferretd-archives accepts no arguments")
		}
		for _, target := range ferretdTargets {
			if _, err := acquireFerretd(ctx, root, target, nil); err != nil {
				return fmt.Errorf("acquire ferretd archive for %s: %w", target.ID, err)
			}
		}
		return nil
	case "ci-qualification-runners":
		if len(args) != 1 {
			return usageError("ci-qualification-runners accepts no arguments")
		}
		return printQualificationRunners()
	case "ci-vscode-distribution":
		if len(args) != 3 {
			return usageError("ci-vscode-distribution requires an operation and a runner directory")
		}
		return runVSCodeDistribution(ctx, root, args[1], args[2])
	default:
		return usageError(fmt.Sprintf("unknown command %q", args[0]))
	}
}

func usageError(message string) error {
	parts := make([]string, 0, 3)

	if message != "" {
		parts = append(parts, message)
	}

	parts = append(parts, usage, "Available integrations:\n  "+availableIntegrations())

	return errors.New(strings.Join(parts, "\n"))
}

func repositoryRoot() (string, error) {
	current, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("get working directory: %w", err)
	}

	for directory := current; ; directory = filepath.Dir(directory) {
		if info, statErr := os.Stat(filepath.Join(directory, "ferretd.json")); statErr == nil && !info.IsDir() {
			if makeInfo, makeErr := os.Stat(filepath.Join(directory, "Makefile")); makeErr == nil && !makeInfo.IsDir() {
				return directory, nil
			}
		}

		parent := filepath.Dir(directory)
		if parent == directory {
			break
		}
	}

	return "", fmt.Errorf("cannot find Editorium repository root from %s", current)
}

func envBool(name string) (bool, error) {
	value := strings.TrimSpace(os.Getenv(name))
	switch value {
	case "", "0", "false", "FALSE", "no", "NO":
		return false, nil
	case "1", "true", "TRUE", "yes", "YES":
		return true, nil
	default:
		return false, fmt.Errorf("%s must be 1 or 0, got %q", name, value)
	}
}
