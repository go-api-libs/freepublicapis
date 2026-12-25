// Package name makes Go identifiers of the names a generator's input uses: a specification's schemas, members and
// parameters, or anything else that names what the generated code declares.
//
// [Field] and [EnumConst] return a name a Go program can declare; the others are the steps they take. A character no
// Go name can hold only separates words (S-3 is S3, $ref is Ref), as a dot between letters does (bundle.progress is
// BundleProgress) where one next to a digit is spelled out (1.25 is OneDot25). Leading digits are spelled out (4K is
// FourK), and a name with nothing left is made of its code points (* is U002A). In a field, the plural of an
// initialism is written as Go does (background_job_ids is BackgroundJobIDs).
package name

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ettle/strcase"
)

// Pascal is s in PascalCase, as [strcase.ToGoPascal] writes it, but with the plural of an initialism written as Go
// does: background_job_ids is BackgroundJobIDs, not BackgroundJobIds, and ListAPIs and ETFs stay as they are.
//
// It does not make s an identifier: see [Words], [SpellLeadingDigits] and [Ident] for that.
func Pascal(s string) string {
	// a plural already in capitals is kept as it is, and what lies around it converted
	if loc := reCapitalPlural.FindStringIndex(s); loc != nil {
		end := loc[1]
		if end > loc[0] && end <= len(s) && s[end-1] != 's' {
			end-- // the capital or separator after the s begins the rest
		}

		before := ""
		if loc[0] > 0 {
			before = Pascal(s[:loc[0]])
		}

		return before + s[loc[0]:end] + Pascal(s[end:])
	}

	name := strcase.ToGoPascal(s)

	// a match takes the capital after it, so two plurals in a row take two passes
	for prev := ""; prev != name; {
		prev, name = name, rePluralInitialism.ReplaceAllStringFunc(name, func(m string) string {
			g := rePluralInitialism.FindStringSubmatch(m)
			return pluralInitialisms[g[1]] + g[2]
		})
	}

	return name
}

// rePluralInitialism matches the plural of an initialism strcase writes as a word, as Ids in BackgroundJobIds.
var rePluralInitialism = regexp.MustCompile(`(Ids|Urls|Uris|Apis)([A-Z0-9]|$)`)

// pluralInitialisms are the plurals Go writes in capitals but the s, as BackgroundJobIDs.
var pluralInitialisms = map[string]string{"Ids": "IDs", "Urls": "URLs", "Uris": "URIs", "Apis": "APIs"}

// reCapitalPlural matches the plural of an initialism already written as Go does, as APIs in ListAPIs or ETFs, which
// strcase would split before its last capital, into ListApIs and EtFs.
var reCapitalPlural = regexp.MustCompile(`[A-Z]{2,}s([A-Z0-9_\-. ]|$)`)

// Words is s with any character a Go name cannot hold made a space, which only separates words, e.g. the comma in
// "Modify, only changes" or the brackets in query[email]. "-" and "_" stay, as strcase separates words at them too.
func Words(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
			return r
		}

		return ' '
	}, s)
}

// SpellLeadingDigits is s with each digit its first word begins with spelled out as a word of its own, so that a name
// made of it can begin with them: "4K" is "Four K", "1080p" is "One Zero Eight Zero p".
func SpellLeadingDigits(s string) string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return s
	}

	first := []rune(words[0])
	if !unicode.IsDigit(first[0]) {
		return s
	}

	var parts []string

	i := 0
	for i < len(first) && unicode.IsDigit(first[i]) {
		parts = append(parts, digitWord(first[i]))
		i++
	}

	parts = append(parts, string(first[i:]))
	words[0] = strings.Join(parts, " ")

	return strings.Join(words, " ")
}

var digitWords = [10]string{"Zero", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine"}

// digitWord is the word of the digit r, or r itself for a digit of another script.
func digitWord(r rune) string {
	if d := int(r - '0'); d >= 0 && d < len(digitWords) {
		return digitWords[d]
	}

	return string(r)
}

// IsIdent reports whether s holds only what a Go name can: letters, digits and underscores.
func IsIdent(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' })
}

// Ident is made, a name made from original, without any character a Go name cannot hold. Where nothing is left, it is
// a name of its own: Empty for an empty original, else original's code points, e.g. U002A for "*".
func Ident(made, original string) string {
	if made = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			return r
		}

		return -1
	}, made); made != "" {
		return made
	}

	if original == "" {
		return "Empty"
	}

	var b strings.Builder
	for _, r := range original {
		fmt.Fprintf(&b, "U%04X", r)
	}

	return b.String()
}

// Number makes each of names, in turn, one no other before it has, by numbering a repeat: AB, then AB2.
func Number(names []*string) {
	taken := make(map[string]bool, len(names))

	for _, name := range names {
		base := *name
		for i := 2; taken[*name]; i++ {
			*name = base + strconv.Itoa(i)
		}

		taken[*name] = true
	}
}

// Field is the exported Go field of a JSON member named jsonName. It begins with X where it would not begin with a
// capital, and is Err for "Error", which a struct cannot hold beside the error interface's method of that name.
func Field(jsonName string) string {
	// special case
	if strings.ToLower(jsonName) == "pdf" {
		return "PDF"
	}

	if suffix, ok := strings.CutPrefix(jsonName, "_"); ok {
		jsonName = "Underscore " + suffix
	}

	sanitized := SpellLeadingDigits(Words(fieldReplacer.Replace(dots(jsonName))))
	name := Ident(Pascal(sanitized), jsonName)

	if first, _ := utf8.DecodeRuneInString(name); !unicode.IsUpper(first) {
		name = "X" + name // exported, or encoding leaves it out
	}

	if name == "Error" {
		return "Err"
	}

	return name
}

// fieldReplacer spells out what a member's name says with a character no Go name can hold, before PascalCasing.
var fieldReplacer = strings.NewReplacer(
	"+", " Plus ",
	"/", " ",
	"(", "",
	")", "",
	"C#", "CSharp",
	"F#", "FSharp",
)

// dots is s with each dot between two letters made a space, which only separates words, as in bundle.progress or
// vb.net, and every other one spelled out as Dot, where it says something, as in 1.25 or ex-10.a.
func dots(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}

	r := []rune(s)

	var b strings.Builder
	for i, c := range r {
		switch {
		case c != '.':
			b.WriteRune(c)
		case i > 0 && i < len(r)-1 && unicode.IsLetter(r[i-1]) && unicode.IsLetter(r[i+1]):
			b.WriteByte(' ')
		default:
			b.WriteString(" Dot ")
		}
	}

	return b.String()
}

// EnumConst is the Go constant of an enum's value, named after its type typeName: MyEnum and "foo_bar" make
// MyEnumFooBar. A short value in capitals stays as it is, as MyEnum and "PDF" make MyEnumPDF.
func EnumConst(typeName, value string) string {
	sanitized := SpellLeadingDigits(Words(enumReplacer.Replace(dots(value))))

	if sanitized != "" && len(sanitized) <= 3 && sanitized == strings.ToUpper(sanitized) && IsIdent(sanitized) {
		return typeName + sanitized
	}

	return typeName + Ident(strcase.ToGoPascal(sanitized), value)
}

// enumReplacer spells out what an enum's value says with a character no Go name can hold, before PascalCasing.
var enumReplacer = strings.NewReplacer(
	"#", " Sharp ",
	"/", " ",
	"+", " Plus ",
	"(", "",
	")", "",
	":", "",
	"'", "",
	"’", "",
)
