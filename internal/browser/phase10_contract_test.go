package browser_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestProductionCodeHasNoRodDependencies(t *testing.T) {
	forbiddenImports := []string{
		"github.com/go-rod/rod",
		"github.com/ysmood/gson",
		"github.com/ysmood/leakless",
	}
	directories := []string{
		filepath.Join("..", "..", "internal", "browser"),
		filepath.Join("..", "..", "internal", "cli"),
		filepath.Join("..", "..", "internal", "tools"),
	}
	for _, directory := range directories {
		entries, err := os.ReadDir(directory)
		if err != nil {
			t.Fatalf("read directory %s: %v", directory, err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") ||
				strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			path := filepath.Join(directory, entry.Name())
			file, parseErr := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if parseErr != nil {
				t.Fatalf("parse %s: %v", path, parseErr)
			}
			for _, imported := range file.Imports {
				value, unquoteErr := strconv.Unquote(imported.Path.Value)
				if unquoteErr != nil {
					t.Fatalf("decode import %s: %v", imported.Path.Value, unquoteErr)
				}
				for _, forbidden := range forbiddenImports {
					if value == forbidden || strings.HasPrefix(value, forbidden+"/") {
						t.Errorf("%s imports removed dependency %q", path, value)
					}
				}
			}
		}
	}
}

func TestProductionCodeHasNoRodTransportFiles(t *testing.T) {
	root := filepath.Join("..", "..", "internal", "browser")
	rodFiles, err := filepath.Glob(filepath.Join(root, "rod_*.go"))
	if err != nil {
		t.Fatalf("glob rod files: %v", err)
	}
	rodFiles = slices.DeleteFunc(rodFiles, func(path string) bool {
		return strings.HasSuffix(path, "_test.go")
	})
	if len(rodFiles) != 0 {
		t.Fatalf("Rod transport production files remain: %v", rodFiles)
	}
	for _, name := range []string{"persistent_rod.go"} {
		if _, statErr := os.Stat(filepath.Join(root, name)); statErr == nil {
			t.Fatalf("Rod transport production file remains: %s", name)
		}
	}
}

func TestGoModHasNoRodDependencies(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	for _, forbidden := range []string{
		"github.com/go-rod/rod",
		"github.com/ysmood/gson",
		"github.com/ysmood/leakless",
	} {
		if strings.Contains(string(data), forbidden) {
			t.Errorf("go.mod still requires %s", forbidden)
		}
	}
}
