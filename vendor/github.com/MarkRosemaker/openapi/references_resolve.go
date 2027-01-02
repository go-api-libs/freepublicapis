package openapi

import (
	"fmt"
	"strings"
)

type ref []string

func (r ref) String() string {
	tokens := make([]string, len(r))
	for i, token := range r {
		tokens[i] = escapeToken.Replace(token)
	}

	return strings.Join(tokens, "/")
}

// collectResolveRefs expands references in a document that was just unmarshaled.
func (l *loader) collectResolveRefs(doc *Document) error {
	l.is30 = strings.HasPrefix(doc.OpenAPI, "3.0.")

	// collect everything a reference may point to
	l.collectDocument(doc, []string{"#"})

	if l.needs31 {
		doc.OpenAPI = "3.1.0"
	}

	// resolve all the references
	if err := l.resolveDocument(doc); err != nil {
		return err
	}

	return nil
}

// resolveRef resolves a reference to a value or resolves the value itself.
func resolveRef[T any, O referencable[T]](
	r *refOrValue[T, O], values map[string]*T, resolveValue func(*T) error,
) error {
	if r.Ref != nil && r.Value == nil {
		if val, ok := values[pointer(r.Ref.Identifier)]; ok {
			r.Value = val
			return nil
		}

		return fmt.Errorf("couldn't resolve %q", r.Ref.Identifier)
	}

	if resolveValue == nil {
		return nil
	}

	return resolveValue(r.Value)
}
