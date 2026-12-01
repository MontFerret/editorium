package conformance

import (
	"fmt"
	"strings"
	"testing"
)

func TestNumericLocalRequiresTypeAndValue(t *testing.T) {
	for _, tc := range []struct {
		kind, display string
		valid         bool
	}{
		{"Float", "41.5", true}, {"number", "41.50", true},
		{"String", "41.5", false}, {"", "41.5", false}, {"Float", "42", false},
	} {
		v := variable{"answer", tc.display, tc.kind}
		err := checkNumber([]variable{v}, "answer", 41.5)
		if tc.valid {
			if err != nil {
				t.Fatal(err)
			}
		} else if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%q (type %q)", v.Display, v.Type)) {
			t.Errorf("missing observed value/type for %+v: %v", v, err)
		}
	}
}
