package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/build"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io"
	"strconv"
	"strings"
	"unicode"
)

type row struct{ name, status, reason string }

func safe(s string) string {
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return strconv.Quote(s)
		}
	}
	return s
}

// Override just the input reader, so MatchFile sees the same bytes as
// the parser. The demo and live analysis use the same path.
func match(ctx build.Context, name string, src []byte) (bool, error) {
	ctx.OpenFile = func(string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(src)), nil }
	return ctx.MatchFile(".", name)
}

func filenameMatch(ctx build.Context, name string) bool {
	ok, _ := match(ctx, name, []byte("package probe\n"))
	return ok
}

// Give the architecture hint only after verifying that switching just
// the architecture would admit the file under go/build's own rules.
func filenameReason(ctx build.Context, name string) string {
	for _, arch := range strings.Fields(targets[ctx.GOOS]) {
		alt := ctx
		alt.GOARCH = arch
		if filenameMatch(alt, name) {
			return fmt.Sprintf("filename selects %s, target is %s", arch, ctx.GOARCH)
		}
	}
	return fmt.Sprintf("filename excludes %s/%s", ctx.GOOS, ctx.GOARCH)
}

func buildLine(f *ast.File) string {
	if f == nil {
		return ""
	}
	for _, group := range f.Comments {
		if group.Pos() >= f.Package {
			break
		}
		for _, comment := range group.List {
			if constraint.IsGoBuild(comment.Text) {
				return comment.Text
			}
		}
	}
	return ""
}

// Evaluate atomic tags through go/build too. This covers implicit tags
// such as unix without reimplementing their platform lists.
func tagReason(ctx build.Context, expr constraint.Expr) string {
	var failed []string
	var visit func(constraint.Expr)
	visit = func(x constraint.Expr) {
		switch n := x.(type) {
		case *constraint.AndExpr:
			visit(n.X)
			visit(n.Y)
		default:
			ok := n.Eval(func(tag string) bool {
				present, _ := match(ctx, "probe.go", []byte("//go:build "+tag+"\n\npackage probe\n"))
				return present
			})
			if !ok {
				failed = append(failed, n.String())
			}
		}
	}
	visit(expr)
	if len(failed) == 0 {
		return "reason unknown: //go:build " + expr.String()
	}
	return "unsatisfied: " + strings.Join(failed, ", ")
}

func featureConstraint(expr constraint.Expr) bool {
	switch n := expr.(type) {
	case *constraint.AndExpr:
		return featureConstraint(n.X) || featureConstraint(n.Y)
	case *constraint.OrExpr:
		return featureConstraint(n.X) || featureConstraint(n.Y)
	case *constraint.NotExpr:
		return featureConstraint(n.X)
	case *constraint.TagExpr:
		arch, _, dot := strings.Cut(n.Tag, ".")
		if !dot {
			return false
		}
		for _, arches := range targets {
			for _, a := range strings.Fields(arches) {
				if arch == a {
					return true
				}
			}
		}
	}
	return false
}

func inspect(ctx build.Context, name string, src []byte) row {
	result := func(status, reason string) row { return row{name, status, reason} }
	if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
		return result("ignored", "name starts with . or _")
	}
	if strings.HasSuffix(name, "_test.go") {
		return result("test only", "excluded from regular builds")
	}
	if !filenameMatch(ctx, name) {
		return result("excluded", filenameReason(ctx, name))
	}
	ok, err := match(ctx, name, src)
	if err != nil {
		return result("invalid", err.Error())
	}
	f, parseErr := parser.ParseFile(token.NewFileSet(), name, src, parser.ImportsOnly|parser.ParseComments)
	line := buildLine(f)
	if line != "" {
		expr, err := constraint.Parse(line)
		if err != nil {
			return result("invalid", err.Error())
		}
		if featureConstraint(expr) {
			return result("unknown", "CPU-level constraint: "+line)
		}
		if !ok {
			return result("excluded", tagReason(ctx, expr))
		}
	}
	if !ok {
		return result("excluded", "reason unknown: "+legacyConstraint(f))
	}
	if parseErr != nil {
		return result("invalid", parseErr.Error())
	}
	for _, spec := range f.Imports {
		path, _ := strconv.Unquote(spec.Path.Value)
		if path == "C" {
			if !ctx.CgoEnabled {
				return result("excluded", `import "C" requires cgo`)
			}
			return result("selected", `import "C" with cgo enabled`)
		}
	}
	return result("selected", "matches target and tags")
}

func legacyConstraint(f *ast.File) string {
	if f != nil {
		for _, group := range f.Comments {
			if group.Pos() >= f.Package {
				break
			}
			for _, comment := range group.List {
				if constraint.IsPlusBuild(comment.Text) {
					return comment.Text
				}
			}
		}
	}
	return "go/build skipped the file"
}
