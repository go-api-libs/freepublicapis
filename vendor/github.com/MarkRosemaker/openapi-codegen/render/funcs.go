package render

import (
	"slices"
	"strings"
	"text/template"
	"unicode"

	"github.com/MarkRosemaker/codegen/comment"
	"github.com/ettle/strcase"
)

// templateFuncs returns the function map available to all templates.
func templateFuncs() template.FuncMap {
	return template.FuncMap{
		"lower":      strings.ToLower,
		"upper":      strings.ToUpper,
		"trimSpace":  strings.TrimSpace,
		"hasPrefix":  strings.HasPrefix,
		"hasSuffix":  strings.HasSuffix,
		"contains":   strings.Contains,
		"replace":    strings.ReplaceAll,
		"join":       strings.Join,
		"isExported": isExported,
		"isKeyword":  isGoKeyword,
		"deref":      deref,
		"add":        func(a, b int) int { return a + b },
		"sub":        func(a, b int) int { return a - b },
		"last":       func(i, n int) bool { return i == n-1 },
		"list":       func(v ...any) []any { return v },
		"titleCase": func(s string) string {
			if s == "" {
				return s
			}

			r := []rune(strings.ToLower(s))
			r[0] = unicode.ToUpper(r[0])

			return string(r)
		},
		"camelCase":   strcase.ToGoCamel,
		"toGoComment": comment.Go,
	}
}

// isExported reports whether the identifier starts with an uppercase letter.
func isExported(s string) bool {
	r := []rune(s)
	return len(r) > 0 && unicode.IsUpper(r[0])
}

// isGoKeyword reports whether s is a reserved Go keyword.
func isGoKeyword(s string) bool {
	keywords := []string{
		"break", "case", "chan", "const", "continue",
		"default", "defer", "else", "fallthrough", "for",
		"func", "go", "goto", "if", "import",
		"interface", "map", "package", "range", "return",
		"select", "struct", "switch", "type", "var",
	}

	return slices.Contains(keywords, s)
}

// deref returns the pointer base type, e.g. "*Foo" → "Foo".
func deref(s string) string {
	return strings.TrimPrefix(s, "*")
}
