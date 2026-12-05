package dsp

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// NFR-03 / RNF-03: Verify internal/domain and internal/dsp have zero external
// dependencies and do not import infrastructure, serialization, CLI, or codec packages.
func TestCorePackagesFollowRNF03DependencyRules(t *testing.T) {
	const domainImport = "github.com/Roddorr2/audio-dsp-engine.git/internal/domain"

	forbiddenPrefixes := []string{
		"encoding/",
		"net/",
		"os",
		"flag",
		"io",
		"database/",
	}

	checks := []struct {
		dir            string
		allowedProject map[string]bool
	}{
		{dir: filepath.Join("..", "domain"), allowedProject: map[string]bool{}},
		{dir: ".", allowedProject: map[string]bool{domainImport: true}},
	}

	fset := token.NewFileSet()
	for _, check := range checks {
		entries, err := os.ReadDir(check.dir)
		if err != nil {
			t.Fatalf("read dir %s: %v", check.dir, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			fullPath := filepath.Join(check.dir, name)
			file, err := parser.ParseFile(fset, fullPath, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", fullPath, err)
			}
			for _, imp := range file.Imports {
				path := strings.Trim(imp.Path.Value, `"`)
				if check.allowedProject[path] {
					continue
				}
				if strings.Contains(path, ".") {
					t.Errorf("RNF-03 violation in %s: external/non-stdlib import %q", fullPath, path)
				}
				for _, prefix := range forbiddenPrefixes {
					if path == prefix || strings.HasPrefix(path, prefix) {
						t.Errorf("RNF-03 violation in %s: disallowed infrastructure/serialization import %q", fullPath, path)
					}
				}
			}
		}
	}
}
