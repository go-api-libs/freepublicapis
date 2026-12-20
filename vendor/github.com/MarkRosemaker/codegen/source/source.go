// Package source makes generated Go source what a person would have written: its imports written from the packages it
// uses, and the whole formatted with gofumpt.
//
// The imports come from a table the generator keeps of every package its code may use, by the name the code uses it
// by, not from guesses about what is installed, as goimports makes them: the same templates give the same file on
// every machine.
package source

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"

	gofumpt "mvdan.cc/gofumpt/format"
)

// Options say how [Format] formats a file.
type Options struct {
	// Imports is every package the code may use, by the name it uses it by, as "http" for "net/http" and "json" for
	// "encoding/json/v2". See [Imports].
	Imports map[string]string
	// LangVersion is the Go version the code is written for, as "go1.25", and ModulePath the module it belongs to,
	// which gofumpt takes into account.
	LangVersion, ModulePath string
}

// Format gives src, the Go source of the file name, the import section it needs (see [Imports]), and formats it with
// gofumpt.
func Format(name string, src []byte, opts Options) ([]byte, error) {
	src, err := Imports(name, src, opts.Imports)
	if err != nil {
		return nil, fmt.Errorf("imports: %w", err)
	}

	return gofumpt.Source(src, gofumpt.Options{LangVersion: opts.LangVersion, ModulePath: opts.ModulePath})
}

// Imports gives src, the Go source of the file name, the import section it needs: each package of paths it uses, and
// no other, the standard library's first, then the rest, each group sorted by path. Whatever imports src has are
// replaced: what a file uses is read off its code, so a template needs no import section of its own.
//
// A package is used where its name is the left side of a selector, such as http in http.StatusOK, and the name is
// declared nowhere in the file, so that a variable of the same name does not count. A name paths does not hold is
// left to the compiler.
func Imports(name string, src []byte, paths map[string]string) ([]byte, error) {
	fset := token.NewFileSet()

	f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
	if err != nil {
		return nil, err
	}

	used := map[string]bool{}

	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			// an identifier the parser could not resolve in the file: a package, or something of the universe scope
			if id, ok := sel.X.(*ast.Ident); ok && id.Obj == nil && paths[id.Name] != "" {
				used[id.Name] = true
			}
		}

		return true
	})

	var std, other []string

	for name := range used {
		path := paths[name]
		if first, _, _ := strings.Cut(path, "/"); strings.Contains(first, ".") {
			other = append(other, path)
		} else {
			std = append(std, path)
		}
	}

	slices.Sort(std)
	slices.Sort(other)

	var block bytes.Buffer
	if len(std)+len(other) > 0 {
		block.WriteString("\n\nimport (\n")

		for _, path := range std {
			fmt.Fprintf(&block, "\t%q\n", path)
		}

		if len(std) > 0 && len(other) > 0 {
			block.WriteString("\n")
		}

		for _, path := range other {
			fmt.Fprintf(&block, "\t%q\n", path)
		}

		block.WriteString(")")
	}

	// the source without its imports, and the new ones right after the package clause
	at := fset.Position(f.Name.End()).Offset
	out := slices.Clone(src[:at])
	out = append(out, block.Bytes()...)

	for _, decl := range f.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.IMPORT {
			continue
		}

		out = append(out, src[at:fset.Position(gen.Pos()).Offset]...)

		// and the blank lines after it, which the space before the next declaration already holds
		at = fset.Position(gen.End()).Offset
		for at < len(src) && (src[at] == '\n' || src[at] == ' ' || src[at] == '\t') {
			at++
		}
	}

	return append(out, src[at:]...), nil
}
