package main

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// The daemon transports numbers as protobuf doubles. Vim Numbers arrive as
// integer literals and Vim Floats already have floating-point semantics.
func normalizeBindings(value any, path string) (any, error) {
	switch v := value.(type) {
	case json.Number:
		f, err := v.Float64()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if !strings.ContainsAny(v.String(), ".eE") {
			integer, ok := new(big.Int).SetString(v.String(), 10)
			if !ok {
				return nil, fmt.Errorf("%s: invalid integer", path)
			}
			if _, accuracy := integer.Float64(); accuracy != big.Exact {
				return nil, fmt.Errorf("%s: integer %s cannot be represented exactly by the daemon", path, v)
			}
		}
		return f, nil
	case map[string]any:
		for key, item := range v {
			converted, err := normalizeBindings(item, path+"["+strconv.Quote(key)+"]")
			if err != nil {
				return nil, err
			}
			v[key] = converted
		}
	case []any:
		for i, item := range v {
			converted, err := normalizeBindings(item, fmt.Sprintf("%s[%d]", path, i))
			if err != nil {
				return nil, err
			}
			v[i] = converted
		}
	}
	return value, nil
}
