package jsonutil

import "encoding/json/jsontext"

// position is where in the JSON a [jsontext.Encoder] or [jsontext.Decoder] is.
type position interface {
	StackPointer() jsontext.Pointer
	StackIndex(level int) (jsontext.Kind, int64)
}

func nameSet(names []string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, name := range names {
		set[name] = true
	}

	return set
}

// memberName is the name of the object member p is in, past the indices of any arrays it holds.
func memberName(p position) string {
	var name string

	level := 0
	for tok := range p.StackPointer().Tokens() {
		level++
		if kind, _ := p.StackIndex(level); kind == jsontext.KindBeginObject {
			name = tok
		}
	}

	return name
}
