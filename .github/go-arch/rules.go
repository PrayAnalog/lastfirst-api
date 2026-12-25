package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
)

const (
	maxMainLines    = 500
	maxPackageLines = 2000
)

var bannedNames = []string{
	"util", "utils", "common", "helper", "helpers", "misc", "shared", "base", "lib",
	"handler", "handlers", "controller", "controllers", "service", "services",
	"repository", "repositories", "model", "models", "entity", "entities", "dto", "dtos",
}

type goPackage struct {
	main    bool
	lines   int
	imports map[string]bool
}

func violations(module string, files map[string][]byte) (map[string]string, error) {
	packages := map[string]*goPackage{}
	for name, source := range files {
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), name, source, parser.ImportsOnly|parser.ParseComments)
		if err != nil {
			return nil, err
		}
		if ignored(parsed) {
			continue
		}
		dir := path.Dir(name)
		p := packages[dir]
		if p == nil {
			p = &goPackage{imports: map[string]bool{}}
			packages[dir] = p
		}
		p.main = p.main || parsed.Name.Name == "main"
		p.lines += bytes.Count(source, []byte("\n"))
		if !bytes.HasSuffix(source, []byte("\n")) {
			p.lines++
		}
		for _, spec := range parsed.Imports {
			imported, _ := strconv.Unquote(spec.Path.Value)
			p.imports[imported] = true
		}
	}

	app := false
	for _, p := range packages {
		app = app || p.main
	}

	found := map[string]string{}
	for dir, p := range packages {
		segments := strings.Split(dir, "/")
		for _, segment := range segments {
			if slices.Contains(bannedNames, segment) {
				found["name "+dir] = fmt.Sprintf("%s: %q names a technical role, not a feature. Name the package after what it provides.", dir, segment)
			}
		}

		for imported := range p.imports {
			if inside, ok := strings.CutPrefix(imported, module+"/"); ok && slices.ContainsFunc(strings.Split(inside, "/"), skipped) {
				found["hidden "+dir+" "+imported] = fmt.Sprintf("%s: %s is in a directory that these rules and ./... skip. Move it to internal/<feature>.", dir, imported)
			}
		}

		if p.main {
			if dir != "." && !(len(segments) == 2 && segments[0] == "cmd") {
				found["layout "+dir] = fmt.Sprintf("%s: package main belongs in the module root or cmd/<name>.", dir)
			}
			if p.lines > maxMainLines {
				found["size "+dir] = fmt.Sprintf("%s: package main has %d lines, the limit is %d. Move a feature to internal/<feature> and keep wiring in main.", dir, p.lines, maxMainLines)
			}
			continue
		}

		if p.lines > maxPackageLines {
			found["size "+dir] = fmt.Sprintf("%s: the package has %d lines, the limit is %d. Move a part to %s/internal/<part>, or to its own feature.", dir, p.lines, maxPackageLines, dir)
		}
		if segments[0] != "internal" {
			if app {
				found["layout "+dir] = fmt.Sprintf("%s: in an application, every package except main belongs in internal/<feature> or internal/platform/<name>.", dir)
			}
			continue
		}

		rest := segments[1:]
		platform := len(rest) > 0 && rest[0] == "platform"
		if platform {
			rest = rest[1:]
		}
		if !nested(rest) {
			found["nesting "+dir] = fmt.Sprintf("%s: a part of a feature belongs in <feature>/internal/<part>, so that the compiler hides it from other features.", dir)
		}
		if platform {
			for _, imported := range slices.Sorted(maps.Keys(p.imports)) {
				if strings.HasPrefix(imported, module+"/internal/") && !strings.HasPrefix(imported, module+"/internal/platform/") {
					found["direction "+dir+" "+imported] = fmt.Sprintf("%s: platform code must not import the feature %s. Declare an interface in platform, or move this code to the feature.", dir, imported)
				}
			}
		}
	}
	return found, nil
}

func ignored(file *ast.File) bool {
	var plusBuild []constraint.Expr
	for _, group := range file.Comments {
		if group.Pos() > file.Package {
			break
		}
		for _, comment := range group.List {
			goBuild := constraint.IsGoBuild(comment.Text)
			if !goBuild && (group == file.Doc || !constraint.IsPlusBuild(comment.Text)) {
				continue
			}
			expression, err := constraint.Parse(comment.Text)
			if err != nil {
				return false
			}
			if goBuild {
				return needsIgnore(expression)
			}
			plusBuild = append(plusBuild, expression)
		}
	}
	return needsIgnore(plusBuild...)
}

func needsIgnore(expressions ...constraint.Expr) bool {
	builds := func(enabled func(tag string) bool) bool {
		return !slices.ContainsFunc(expressions, func(expression constraint.Expr) bool { return !expression.Eval(enabled) })
	}
	return builds(func(string) bool { return true }) &&
		!builds(func(tag string) bool { return tag != "ignore" })
}

func nested(segments []string) bool {
	for i, segment := range segments {
		if (segment == "internal") != (i%2 == 1) {
			return false
		}
	}
	return len(segments)%2 == 1
}
