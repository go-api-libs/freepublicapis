package ir

import (
	"errors"
	"fmt"
	"strings"

	"github.com/MarkRosemaker/openapi"
)

// mediaTypeForm is the media type of a body sent as a form of parts, each member a part of its own.
const mediaTypeForm = "multipart/form-data"

// formMembers are the members of a multipart/form-data body of schema s, a part each: a file where the member is
// binary, else its value as text, as a query parameter's is.
func formMembers(s *openapi.Schema) (Params, error) {
	d := deref(s)
	if len(d.Properties) == 0 {
		return nil, errors.New("a form must be an object of properties, each a part")
	}

	required := make(map[string]bool, len(d.Required))
	for _, r := range d.Required {
		required[r] = true
	}

	form := make(Params, 0, len(d.Properties))

	for name, prop := range d.Properties.ByIndex() {
		f, err := getField(name, prop, required)
		if err != nil {
			return nil, fmt.Errorf("property %q: %w", name, err)
		}

		member := Param{JSONName: name, FieldName: f.Name, VarName: "body." + f.Name, Required: f.Required}

		switch v := deref(prop); {
		case v.Type == openapi.TypeString && v.Format == openapi.FormatBinary:
			member.File, member.Type = true, "io.Reader"
		case v.Type == openapi.TypeArray || v.Type == openapi.TypeObject:
			return nil, fmt.Errorf("property %q: a part of a form must be a single value or a file, not an %s", name, v.Type)
		default:
			member.Pointer = strings.HasPrefix(f.Type, "*")
			if err := member.setType(paramSchema(prop)); err != nil {
				return nil, fmt.Errorf("property %q: %w", name, err)
			}
		}

		form = append(form, member)
	}

	return form, nil
}

// readFormFiles makes each file of a form body an io.Reader in the body's struct, read as the body is sent, and left
// out of the struct's JSON, which cannot hold it.
func readFormFiles(ops []Operation, schemas []Schema) {
	for _, op := range ops {
		if op.RequestBody == nil {
			continue
		}

		for _, m := range op.RequestBody.Form {
			if !m.File {
				continue
			}

			for i := range schemas {
				if schemas[i].Name != op.RequestBody.TypeName {
					continue
				}

				for j := range schemas[i].Fields {
					if f := &schemas[i].Fields[j]; f.Name == m.FieldName {
						f.Type, f.JSONTag = m.Type, `json:"-"`
					}
				}
			}
		}
	}
}

// HasFormFiles reports whether a form body of any operation has a file, which the client writes with writeFormFile.
func (doc Document) HasFormFiles() bool {
	for _, op := range doc.Operations {
		if op.RequestBody == nil {
			continue
		}

		for _, m := range op.RequestBody.Form {
			if m.File {
				return true
			}
		}
	}

	return false
}

// FormFiles is the function send.Form finds the files of op's form body with, to read them again where a request is
// sent again: nil where the form has no file.
func (op Operation) FormFiles() string {
	var refs []string

	for _, m := range op.RequestBody.Form {
		if m.File {
			refs = append(refs, "&"+m.VarName)
		}
	}

	if len(refs) == 0 {
		return "nil"
	}

	return fmt.Sprintf("func(body *%s) []*io.Reader {\nreturn []*io.Reader{%s}\n}", op.RequestBody.TypeName, strings.Join(refs, ", "))
}

// HasForms reports whether any operation sends a form body.
func (doc Document) HasForms() bool {
	for _, op := range doc.Operations {
		if op.RequestBody != nil && op.RequestBody.Form != nil {
			return true
		}
	}

	return false
}

// WriteForm is the client's function that writes op's form body to a multipart writer, each member set a part, and
// closes it.
func (op Operation) WriteForm() string {
	var b strings.Builder

	fmt.Fprintf(&b, "// write%[1]sForm writes body, the form %[1]s sends, to form, each member set a part, and closes it.\n"+
		"func write%[1]sForm(form *multipart.Writer, body %[2]s) error {\n", op.Name, op.RequestBody.TypeName)

	for _, m := range op.RequestBody.Form {
		write := fmt.Sprintf("form.WriteField(%q, %s)", m.JSONName, m.FormatExpr())
		if m.File {
			write = fmt.Sprintf("writeFormFile(form, %q, %s)", m.JSONName, m.VarName)
		}

		b.WriteString(guard(m, fmt.Sprintf("if err := %s; err != nil {\nreturn err\n}\n", write)) + "\n")
	}

	b.WriteString("return form.Close()\n}")

	return b.String()
}

// ReadForm is the server's function that reads op's form body from a request; a member that does not parse is an
// error, and a file is closed once the request has been answered.
func (op Operation) ReadForm() string {
	const fail = "return %s"

	var b strings.Builder

	fmt.Fprintf(&b, "// read%[1]sForm reads the form %[1]s is sent from req into body.\n"+
		"func read%[1]sForm(req *http.Request, body *%[2]s) error {\n"+
		"if err := req.ParseMultipartForm(formMemory); err != nil {\nreturn err\n}\n\n", op.Name, op.RequestBody.TypeName)

	for _, m := range op.RequestBody.Form {
		if m.File {
			fmt.Fprintf(&b, "if f, _, err := req.FormFile(%q); err == nil {\n%s = f\n\n"+
				"context.AfterFunc(req.Context(), func() { _ = f.Close() })\n"+
				"} else if !errors.Is(err, http.ErrMissingFile) {\nreturn err\n}\n\n", m.JSONName, m.VarName)

			continue
		}

		fmt.Fprintf(&b, "if s := req.PostFormValue(%q); s != \"\" {\n%s}\n\n", m.JSONName, m.parseStmts(m.JSONName, "s", m.set(), fail))
	}

	b.WriteString("return nil\n}")

	return b.String()
}
