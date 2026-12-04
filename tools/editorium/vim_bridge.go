package main

import (
	"context"
	"debug/buildinfo"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	rtdebug "runtime/debug"
	"slices"
)

var vimRuntimeTargets = []string{"linux-x64", "darwin-arm64", "win32-x64"}

func vimBridgeRoot(root string) string { return filepath.Join(vimRoot(root), "bridge") }

func vimBridgeName(target ferretdTarget) string {
	if !target.Unix {
		return "ferret-vim-bridge.exe"
	}
	return "ferret-vim-bridge"
}

func vimDevelopmentBridge(root string) string {
	target, _ := detectHostFerretdTarget(runtime.GOOS, runtime.GOARCH)
	return filepath.Join(vimDist(root), "dev", vimBridgeName(target))
}

func vimGo(ctx context.Context, root string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = vimBridgeRoot(root)
	cmd.Env = append(cmd.Environ(), "GOWORK=off")
	return cmd
}

func buildVimBridge(ctx context.Context, root string, target ferretdTarget, destination string) error {
	version, err := readFerretdVersion(root)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	cmd := vimGo(ctx, root, "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
		"-ldflags=-s -w -buildid= -X main.bundledVersion="+version, "-o", destination, ".")
	cmd.Env = append(cmd.Env, "GOOS="+target.GoOS, "GOARCH="+target.GoArch, "CGO_ENABLED=0")
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build Vim bridge for %s: %w\n%s", target.ID, err, output)
	}
	info, err := buildinfo.ReadFile(destination)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(info.Deps, func(dep *rtdebug.Module) bool {
		return dep.Path == "github.com/MontFerret/ferretd" && dep.Version == "v"+version && dep.Replace == nil
	}) {
		return fmt.Errorf("Vim bridge must use the official ferretd Go client at v%s", version)
	}
	return nil
}

func prepareVimBridge(ctx context.Context, root string) error {
	target, err := detectHostFerretdTarget(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return err
	}
	return buildVimBridge(ctx, root, target, vimDevelopmentBridge(root))
}

func vimCatalogProxy(root string) string {
	name := "ferret-vim-catalog-proxy"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(vimDist(root), "dev", name)
}

func prepareVimConformance(ctx context.Context, root string) error {
	if err := prepareVimBridge(ctx, root); err != nil {
		return err
	}
	return buildVimCatalogProxy(ctx, root)
}

func buildVimCatalogProxy(ctx context.Context, root string) error {
	cmd := vimGo(ctx, root, "build", "-mod=readonly", "-o", vimCatalogProxy(root), "./testproxy")
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build Vim catalog fault fixture: %w\n%s", err, output)
	}
	return nil
}

func testVimBridge(ctx context.Context, root string, lint bool, environment ...string) error {
	args := []string{"test", "-mod=readonly", "-count=1", "./..."}
	if lint {
		args = []string{"vet", "-mod=readonly", "./..."}
	}
	cmd := vimGo(ctx, root, args...)
	cmd.Env = append(cmd.Env, "EDITORIUM_VIM_RUNTIME=", "EDITORIUM_VIM_DAEMON=", "EDITORIUM_VIM_BUILT=")
	cmd.Env = append(cmd.Env, environment...)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("Vim bridge %s: %w\n%s", args[0], err, output)
	}
	fmt.Printf("Vim bridge %s passed\n", args[0])
	return nil
}

func readVimVersion(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(vimRoot(root), "version.json"))
	if err != nil {
		return "", err
	}
	var metadata struct{ Version string }
	if err := json.Unmarshal(data, &metadata); err != nil {
		return "", err
	}
	if !validVersion(metadata.Version) {
		return "", fmt.Errorf("invalid Vim plugin version %q", metadata.Version)
	}
	return metadata.Version, nil
}
