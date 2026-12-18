package ir

import "strings"

// FakeCall is an operation the generated test of a fake calls, and the arguments it calls it with after its context.
type FakeCall struct {
	Operation
	Args string
	// Answerable is whether a fake can answer the call with success, and AnswerValue the value it answers with where
	// there is one: a success the server encodes as JSON, or none.
	Answerable  bool
	AnswerValue string
}

// FakeCalls are the operations a client can call against a fake that implements none of them, each with arguments
// the server reads as a call: a sample of each path parameter, so that the path routes, no optional parameters and a
// body it decodes. An operation with a required parameter besides its path is left out, as the server refuses the call
// without one before the fake is asked.
func (doc Document) FakeCalls() []FakeCall {
	var calls []FakeCall

	for _, op := range doc.Operations {
		params := op.ParamsInStruct()
		if len(params) > 0 && params.Required() {
			continue
		}

		var args []string

		ok := true

		for _, p := range op.PathParams {
			lit, found := doc.sampleLiteral(p.Type)
			if !found {
				ok = false
				break
			}

			args = append(args, lit)
		}

		if !ok {
			continue
		}

		if len(params) > 0 {
			args = append(args, "nil")
		}

		if op.RequestBody != nil {
			if !op.RequestBody.Required {
				args = append(args, "nil")
			} else {
				// a body the server decodes as it was sent: a union in it set to an alternative it tells apart
				lit, found := doc.valueLiteral(op.RequestBody.TypeName, map[string]bool{})
				if !found {
					continue
				}

				if lit == "" {
					lit = doc.MinimalLiteral(op.RequestBody.TypeName)
				}

				args = append(args, lit)
			}
		}

		call := FakeCall{Operation: op}
		call.AnswerValue, call.Answerable = doc.fakeAnswer(op)
		if len(args) > 0 {
			call.Args = ", " + strings.Join(args, ", ")
		}

		calls = append(calls, call)
	}

	return calls
}

// fakeAnswer is the value a fake answers op with: one of its success, which the server encodes and the client
// decodes, or "" where it has none. ok is false where the success is not JSON, or no value of it can be built.
func (doc Document) fakeAnswer(op Operation) (string, bool) {
	if op.Answer() != nil || op.StreamSuccess || op.RawBytesSuccess || op.XMLSuccess || op.JSONLDSuccess() ||
		len(op.HTMLSuccess()) > 0 {
		return "", false
	}

	t := op.SuccessReturn
	if t == nil {
		return "", true
	}

	switch {
	case t.IsSlice || t.IsArrayOfSize > 0:
		return t.Nilable() + "{}", true
	case t.IsNilable:
		return "nil", true
	}

	lit, ok := doc.valueLiteral(t.Name, map[string]bool{})
	if !ok {
		return "", false
	}

	if lit == "" {
		if sample, ok := doc.sampleLiteral(t.Name); ok {
			return "new(" + sample + ")", true
		}

		return "new(" + t.Name + ")", true
	}

	return "new(" + lit + ")", true
}
