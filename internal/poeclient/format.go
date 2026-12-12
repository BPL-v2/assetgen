package poeclient

import (
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/tools/go/ast/astutil"
)

// formatGo does what oapi-codegen's goimports pass does for generated code: drop the imports its
// template declares but the code doesn't use, then gofmt. goimports needs the `go` command, which
// the assetgen image doesn't ship; this needs nothing but the parser.
func formatGo(code string) (string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", code, parser.ParseComments)
	if err != nil {
		return "", err
	}

	used := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok {
				used[id.Name] = true
			}
		}
		return true
	})

	type imp struct{ name, path string }
	var unused []imp
	for _, spec := range f.Imports {
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return "", err
		}
		name := ""
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name == "_" || name == "." {
			continue
		}
		ref := name
		if ref == "" {
			ref = packageName(p)
		}
		if !used[ref] {
			unused = append(unused, imp{name, p})
		}
	}
	for _, u := range unused {
		astutil.DeleteNamedImport(fset, f, u.name, u.path)
	}

	var b strings.Builder
	if err := format.Node(&b, fset, f); err != nil {
		return "", err
	}
	// format.Node leaves the import block as edited; format.Source normalises it like gofmt would.
	out, err := format.Source([]byte(b.String()))
	return string(out), err
}

var majorVersion = regexp.MustCompile(`^v[0-9]+$`)

// packageName guesses an import's package name from its path the way goimports does without
// loading it: the last element, skipping a major-version suffix ("go.yaml.in/yaml/v3" -> "yaml")
// and dropping ".vN" and "go-" decorations ("gopkg.in/yaml.v3" -> "yaml").
func packageName(importPath string) string {
	elems := strings.Split(importPath, "/")
	name := elems[len(elems)-1]
	if majorVersion.MatchString(name) && len(elems) > 1 {
		name = elems[len(elems)-2]
	}
	if i := strings.Index(name, ".v"); i > 0 {
		name = name[:i]
	}
	name = strings.TrimPrefix(name, "go-")
	return strings.ReplaceAll(path.Base(name), "-", "_")
}
