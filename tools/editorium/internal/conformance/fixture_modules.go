package conformance

import (
	"context"
	"debug/buildinfo"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

func verifyModules(daemon, fixture string) error {
	modules := func(path string) (map[string]string, error) {
		info, err := buildinfo.ReadFile(path)
		if err != nil {
			return nil, err
		}
		versions := map[string]string{}
		for _, d := range info.Deps {
			if d.Replace == nil {
				versions[d.Path] = d.Version
			}
		}
		return versions, nil
	}
	d, err := modules(daemon)
	if err != nil {
		return err
	}
	f, err := modules(fixture)
	if err != nil {
		return err
	}
	for _, m := range []string{"github.com/MontFerret/api", "github.com/MontFerret/ferret/v2", "github.com/MontFerret/wire"} {
		if d[m] == "" || d[m] != f[m] {
			return fmt.Errorf("fixture module %s = %q, daemon = %q", m, f[m], d[m])
		}
	}
	return nil
}

func BuildWireFixture(ctx context.Context, root, output, daemon string) (string, error) {
	name := "wire-host"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(output, name)
	build := exec.CommandContext(ctx, "go", "build", "-mod=readonly", "-o", binary, ".")
	build.Dir = filepath.Join(root, "fixtures", "wire-host")
	build.Env = append(os.Environ(), "GOWORK=off")
	if data, err := build.CombinedOutput(); err != nil {
		return "", fmt.Errorf("build Wire fixture: %w: %s", err, data)
	}
	if err := verifyModules(daemon, binary); err != nil {
		return "", err
	}
	return binary, nil
}
