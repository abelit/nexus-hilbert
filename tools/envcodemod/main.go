// Command envcodemod rewrites legacy ONGRID_ environment reads to the
// envcompat resolver.
//
// Usage:
//
//	go run ./tools/envcodemod [dir...]
package main

import (
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	getenvRE       = regexp.MustCompile(`os\.Getenv\("ONGRID_([A-Z0-9_]+)"\)`)
	lookupRE       = regexp.MustCompile(`os\.LookupEnv\("ONGRID_([A-Z0-9_]+)"\)`)
	importBlockRE  = regexp.MustCompile(`(?ms)^import \(\n(.*?)^\)`)
	singleImportRE = regexp.MustCompile(`(?m)^import\s+(?:[._A-Za-z0-9]+\s+)?"([^"]+)"`)
	osImportLineRE = regexp.MustCompile(`(?m)^\s*(?:[._A-Za-z0-9]+\s+)?"os"\s*$`)
	pkgLineRE      = regexp.MustCompile(`(?m)^package\s+\w+\s*$`)
)

func main() {
	module, err := modulePath("go.mod")
	if err != nil {
		fatal(err)
	}
	cleanImports := false
	roots := make([]string, 0, len(os.Args)-1)
	for _, arg := range os.Args[1:] {
		if arg == "-clean-imports" {
			cleanImports = true
			continue
		}
		roots = append(roots, arg)
	}
	if len(roots) == 0 {
		roots = []string{"."}
	}
	for _, root := range roots {
		if err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				switch entry.Name() {
				case ".git", "vendor", "node_modules", ".superpowers", ".claude":
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") {
				return nil
			}
			slashed := filepath.ToSlash(path)
			if strings.Contains(slashed, "internal/pkg/envcompat/") ||
				strings.Contains(slashed, "tools/envcodemod/") ||
				strings.Contains(slashed, "tools/legacy-spike/") {
				return nil
			}
			var changed bool
			if cleanImports {
				changed, err = CleanUnusedOSImport(path)
			} else {
				changed, err = RewriteFile(path, module)
			}
			if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			if changed {
				fmt.Println(path)
			}
			return nil
		}); err != nil {
			fatal(err)
		}
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "envcodemod:", err)
	os.Exit(1)
}

func modulePath(goMod string) (string, error) {
	raw, err := os.ReadFile(goMod)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "module" {
			return fields[1], nil
		}
	}
	return "", fmt.Errorf("module path not found in %s", goMod)
}

// RewriteFile rewrites legacy ONGRID reads in path. module is the Go module
// path used to import internal/pkg/envcompat.
func RewriteFile(path, module string) (bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	src := string(raw)
	if !getenvRE.MatchString(src) && !lookupRE.MatchString(src) {
		return false, nil
	}

	out := getenvRE.ReplaceAllString(src, `envcompat.Get("$1")`)
	out = lookupRE.ReplaceAllString(out, `envcompat.LookupValue("$1")`)

	used, err := usesOSIdent([]byte(out))
	if err != nil {
		return false, fmt.Errorf("parse: %w", err)
	}
	if !used {
		out = osImportLineRE.ReplaceAllString(out, "")
	}
	out = addImport(out, module+"/internal/pkg/envcompat")

	formatted, err := format.Source([]byte(out))
	if err != nil {
		return false, fmt.Errorf("format: %w", err)
	}
	if err := os.WriteFile(path, formatted, 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// CleanUnusedOSImport removes a now-unused "os" import. It inspects the AST,
// so os.Getenv mentions in comments and strings do not count as usage.
func CleanUnusedOSImport(path string) (bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, raw, parser.ParseComments)
	if err != nil {
		return false, err
	}
	hasOSImport := false
	for _, imp := range file.Imports {
		if imp.Path.Value == `"os"` {
			hasOSImport = true
			break
		}
	}
	if !hasOSImport {
		return false, nil
	}
	used, err := usesOSIdent(raw)
	if err != nil {
		return false, err
	}
	if used {
		return false, nil
	}
	out := osImportLineRE.ReplaceAllString(string(raw), "")
	formatted, err := format.Source([]byte(out))
	if err != nil {
		return false, fmt.Errorf("format: %w", err)
	}
	if err := os.WriteFile(path, formatted, 0o644); err != nil {
		return false, err
	}
	return true, nil
}

func usesOSIdent(src []byte) (bool, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, parser.ParseComments)
	if err != nil {
		return false, err
	}
	used := false
	ast.Inspect(file, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		ident, ok := selector.X.(*ast.Ident)
		if ok && ident.Name == "os" {
			used = true
			return false
		}
		return true
	})
	return used, nil
}

func addImport(src, importPath string) string {
	quoted := strconv.Quote(importPath)
	if strings.Contains(src, quoted) {
		return src
	}
	if loc := importBlockRE.FindStringSubmatchIndex(src); loc != nil {
		closeIdx := loc[1] - 1
		return src[:closeIdx] + "\t" + quoted + "\n" + src[closeIdx:]
	}
	if loc := singleImportRE.FindStringSubmatchIndex(src); loc != nil {
		path := src[loc[2]:loc[3]]
		replacement := "import (\n\t" + strconv.Quote(path) + "\n\t" + quoted + "\n)"
		return src[:loc[0]] + replacement + src[loc[1]:]
	}
	if loc := pkgLineRE.FindStringIndex(src); loc != nil {
		return src[:loc[1]] + "\n\nimport " + quoted + src[loc[1]:]
	}
	return src
}
