package conformance

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	inventoryRow        = regexp.MustCompile("^\\| `([a-z][a-z.-]+)` — ")
	inventoryDefinition = regexp.MustCompile("(?m)^\\[([^]\\n]+)\\]: ([^ \\n]+)")
	inventoryReference  = regexp.MustCompile("\\[([^]\\n]+)\\]\\[([^]\\n]+)\\]")
)

// AttachNativeEvidence reads the references from the authoritative audit table.
func AttachNativeEvidence(root string, report *Report) error {
	data, err := os.ReadFile(filepath.Join(root, inventory))
	if err != nil {
		return err
	}
	references := make(map[string]string)
	for _, match := range inventoryDefinition.FindAllStringSubmatch(string(data), -1) {
		target := match[2]
		if !strings.HasPrefix(target, "https://") && !strings.HasPrefix(target, "#") {
			target = "https://github.com/MontFerret/editorium/blob/" + report.Plan.Revision + "/" + path.Join(path.Dir(inventory), target)
		}
		references[match[1]] = target
	}
	rows := make(map[string]map[string]string)
	var editors []string
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(line, "| Contract and expected observation |") {
			columns := strings.Split(line, "|")
			editors = nil
			for _, column := range columns[2 : len(columns)-2] {
				editors = append(editors, strings.ReplaceAll(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(column)), " evidence"), " ", ""))
			}
			continue
		}
		match := inventoryRow.FindStringSubmatch(line)
		if len(match) == 0 {
			continue
		}
		columns := strings.Split(line, "|")
		if len(editors) == 0 || len(columns) != len(editors)+4 || rows[match[1]] != nil {
			return fmt.Errorf("ambiguous inventory row %s", match[1])
		}
		row := make(map[string]string)
		for i, editor := range editors {
			row[editor] = inventoryReference.ReplaceAllStringFunc(strings.TrimSpace(columns[i+2]), func(reference string) string {
				parts := inventoryReference.FindStringSubmatch(reference)
				if target, ok := references[parts[2]]; ok {
					return "[" + parts[1] + "](" + target + ")"
				}
				return parts[1]
			})
		}
		rows[match[1]] = row
	}
	for i := range report.Coverage {
		id := report.Coverage[i].ID
		if rows[id] == nil {
			return fmt.Errorf("behavior %s is missing from the architecture inventory", id)
		}
		report.Coverage[i].NativeEvidence = rows[id]
		delete(rows, id)
	}
	if len(rows) > 0 {
		return fmt.Errorf("architecture inventory contains %d contracts missing from the Go policy", len(rows))
	}
	return nil
}
