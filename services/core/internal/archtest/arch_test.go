package archtest

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core"

func isStdlib(p string) bool {
	first := strings.SplitN(p, "/", 2)[0]
	return !strings.Contains(first, ".")
}

func TestDomainAndPortsImportOnlyStdlibOrDomain(t *testing.T) {
	for _, dir := range []string{"../domain", "../ports"} {
		err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			f, perr := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if perr != nil {
				t.Errorf("%s: %v", path, perr)
				return nil
			}
			for _, im := range f.Imports {
				p, _ := strconv.Unquote(im.Path.Value)
				if isStdlib(p) || p == module+"/internal/domain" {
					continue
				}
				t.Errorf("%s imports forbidden package %q", path, p)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestDomainImportsNothingFromModule(t *testing.T) {
	err := filepath.WalkDir("../domain", func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d != nil && !d.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			f, perr := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if perr != nil {
				return perr
			}
			for _, im := range f.Imports {
				if strings.Contains(im.Path.Value, module) {
					t.Errorf("%s: domain must not import module packages: %s", path, im.Path.Value)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
