package conformance

import "fmt"

type completionSample struct {
	text, label, method string
	cursor              point
}

var completionSamples = []completionSample{
	{"re", "return", "completion", point{0, 2}},
	{"return ab", "abs", "completion", point{0, 9}},
	{"return math::ab", "math::abs", "completion", point{0, 15}},
	{"let cobaltLocal = 8\nreturn [\"🙂\", coba]", "cobaltLocal", "completion", point{1, 18}},
	{"retu", "return", "completion.accept", point{0, 4}},
}

func (s completionSample) check(out observation) error {
	if s.method == "completion" {
		return checkCandidate(out.Candidates, s.label)
	}
	if out.Text != s.label {
		return fmt.Errorf("completion inserted %q, want %q", out.Text, s.label)
	}
	return nil
}
