// Package archtest checks the shape of the code base, not its behaviour.
package archtest

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const module = "github.com/edva-code/TrafiK/"

// allowed says which of our own packages each package may import directly
// (the table in design-vault "Interfaces" § Dependency direction).
// Imports must point down the stack; the standard library is always allowed.
var allowed = map[string][]string{
	"cmd/trafikd":  {"api", "engine"},
	"cmd/readdemo": {},
	"api":          {"engine", "query", "codec", "util"},
	"query":        {"codec", "util"},
	"engine":       {"catalog", "index", "storage", "wal", "codec", "util"},
	"catalog":      {"storage", "codec", "util"},
	"index":        {"storage", "codec", "util"},
	"storage":      {"wal", "codec", "util"},
	"wal":          {"util"},
	"codec":        {"util"},
	"util":         {},
	"archtest":     {},
}

// group gives the name a package has in the table above:
//
//	internal/storage             -> storage
//	internal/storage/storagetest -> storage  (sub-packages count as their parent)
//	cmd/trafikd                  -> cmd/trafikd
func group(path string) string {
	parts := strings.Split(path, "/")
	if len(parts) < 2 {
		return path
	}
	if parts[0] == "internal" {
		return parts[1]
	}
	return parts[0] + "/" + parts[1]
}

func TestDependencyDirection(t *testing.T) {
	// Ask Go for every package in the module and its direct imports,
	// one line each: "<package> <import> <import> ...".
	out, err := exec.Command("go", "list", "-f",
		"{{.ImportPath}}{{range .Imports}} {{.}}{{end}}", module+"...").CombinedOutput()
	if err != nil {
		t.Fatalf("go list failed: %v\n%s", err, out)
	}

	for line := range strings.Lines(string(out)) {
		fields := strings.Fields(line)
		pkg := strings.TrimPrefix(fields[0], module)
		if pkg == strings.TrimSuffix(module, "/") {
			continue // the root package (hello.go)
		}

		from := group(pkg)
		may, known := allowed[from]
		if !known {
			t.Errorf("%s is missing from the table; add it to allowed", pkg)
			continue
		}

		for _, imp := range fields[1:] {
			if !strings.HasPrefix(imp, module) {
				continue // standard library: always fine
			}
			to := group(strings.TrimPrefix(imp, module))
			if to != from && !slices.Contains(may, to) {
				t.Errorf("%s imports %s, but %s may only import %v", pkg, imp, from, may)
			}
		}
	}
}
