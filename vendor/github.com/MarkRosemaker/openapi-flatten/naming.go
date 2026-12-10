package flatten

import (
	"encoding/json/v2"
	"slices"
	"strings"

	"github.com/MarkRosemaker/openapi"
)

// typeName is the name an object says it has, the one value its "@type" property may take, as JSON-LD writes it:
// ProfilePage for "ProfilePage", and for "https://schema.org/ProfilePage" too. It is "" where s has a title, which
// names it already, says no such thing, or the name is taken.
func typeName(d *openapi.Document, s *openapi.Schema) string {
	if s.Title != "" {
		return ""
	}

	t, ok := s.Properties["@type"]
	if !ok {
		return ""
	}

	v := t.Const
	if len(v) == 0 && len(t.Enum) == 1 {
		v = t.Enum[0]
	}

	var val string
	if len(v) == 0 || json.Unmarshal(v, &val) != nil {
		return ""
	}

	if i := strings.LastIndexAny(val, "/#:"); i >= 0 {
		val = val[i+1:]
	}

	name := goName(val)
	if _, taken := d.Components.Schemas[name]; taken || !isGoName(name) {
		return ""
	}

	return name
}

// itemName is the name of an item of the list named name: its singular, as StatusPair of StatusPairs, where name is a
// plural and no schema has that name, or else name and Item.
func itemName(d *openapi.Document, name string) string {
	if one := singular(name); one != name {
		if _, taken := d.Components.Schemas[one]; !taken {
			return one
		}
	}

	return name + "Item"
}

// singular is the English singular of a name that is a plural, such as Order of Orders, Entry of Entries and Status of
// Statuses, or else name itself, as for Status, Address, Analysis and Data.
func singular(name string) string {
	lower := strings.ToLower(name)

	switch {
	case slices.ContainsFunc(uncountable, func(end string) bool { return strings.HasSuffix(lower, end) }):
		return name
	case slices.ContainsFunc(endsInIe, func(end string) bool { return strings.HasSuffix(lower, end) }):
		return name[:len(name)-1]
	case strings.HasSuffix(lower, "ies") && len(name) > 3:
		return name[:len(name)-3] + "y"
	case strings.HasSuffix(lower, "sses"), strings.HasSuffix(lower, "uses"), strings.HasSuffix(lower, "xes"),
		strings.HasSuffix(lower, "zes"), strings.HasSuffix(lower, "ches") && !strings.HasSuffix(lower, "aches"),
		strings.HasSuffix(lower, "shes"):
		return name[:len(name)-2]
	case strings.HasSuffix(lower, "ss"), strings.HasSuffix(lower, "us"), strings.HasSuffix(lower, "is"),
		!strings.HasSuffix(lower, "s"), len(name) < 2:
		return name
	default:
		return name[:len(name)-1]
	}
}

// endsInIe are the endings of a plural, lower-cased, whose singular ends in ie, not y, as Movie of Movies.
var endsInIe = []string{"calories", "cookies", "movies", "selfies", "zombies"}

// readVerbs are the first words of an operation ID that say the operation reads what the rest names.
var readVerbs = []string{"Get", "List", "Fetch", "Retrieve", "Read"}

// articles are the words between an operation ID's verb and what it reads that say nothing of it, as in
// retrieve-a-page-property.
var articles = []string{"A", "An", "The"}

// operationNoun is what an operation that reads something reads, after the ID's verb and any article, as User of
// getUser, Pets of listPets and PageProperty of retrieve-a-page-property, or "" where the ID starts with no such verb.
func operationNoun(opID string) string {
	name := goName(opID)
	for _, verb := range readVerbs {
		rest, ok := cutWord(name, verb)
		if !ok {
			continue
		}

		for _, article := range articles {
			// a word follows only where its capital is followed by a lower-case letter: GetAPIKeys reads no article
			if noun, ok := cutWord(rest, article); ok && len(noun) > 1 && 'a' <= noun[1] && noun[1] <= 'z' {
				return noun
			}
		}

		return rest
	}

	return ""
}

// cutWord is name without the word that starts it, where the rest is a word or more of its own.
func cutWord(name, word string) (string, bool) {
	rest, ok := strings.CutPrefix(name, word)

	return rest, ok && rest != "" && 'A' <= rest[0] && rest[0] <= 'Z'
}

// nounName is the name of s, what an operation that reads noun answers with: noun, or for a list its plural, as Users
// of User, where no schema has that name; else "".
func nounName(d *openapi.Document, noun string, s *openapi.Schema) string {
	name := noun
	if s.Type == openapi.TypeArray {
		name = listName(d, singular(noun))
	}

	if _, taken := d.Components.Schemas[name]; taken {
		return ""
	}

	return name
}
