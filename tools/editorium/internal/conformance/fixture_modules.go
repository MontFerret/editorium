package conformance

import (
	"debug/buildinfo"
	"fmt"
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
