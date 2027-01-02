package ir

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/MarkRosemaker/openapi"
)

// Pagination is how an operation's list is paged through by cursor: the client sends the cursor of the page it wants,
// none for the first, and the list says the cursor of the next, and whether there is one; or by link: the response
// gives the URL of the next page in a Link header. The client gets an iterator of the pages and one of their items.
type Pagination struct {
	// Link is set for a list paged through by link, which has no cursor.
	Link bool `json:"link,omitzero"`
	// CursorType is the Go type of the cursor, which the list's NextField holds.
	CursorType string `json:"cursorType,omitzero"`
	// Prepare is the Go statements that put the cursor, as cursor, into the request, copying what the caller passed
	// rather than changing it; Args is the arguments the operation is then called with, after its context.
	Prepare string `json:"prepare,omitzero"`
	Args    string `json:"args,omitzero"`
	// NextField and MoreField are the fields of the list holding the cursor of the next page and whether there is
	// one; without the latter, there is one if the cursor is not zero.
	NextField string `json:"nextField,omitzero"`
	MoreField string `json:"moreField,omitzero"`
	// NextPointer and MorePointer are set where the field may be null, and so is a pointer.
	NextPointer bool `json:"nextPointer,omitzero"`
	MorePointer bool `json:"morePointer,omitzero"`
	// ItemsField is the field of the list holding its items, each of ItemType; empty where the list is a slice itself.
	ItemsField string `json:"itemsField,omitzero"`
	ItemType   string `json:"itemType,omitzero"`
}

// The names a list's members and the cursor a request sends are found by, where x-pagination names none.
var (
	cursorNames = []string{"start_cursor", "cursor", "page_token", "pageToken"}
	nextNames   = []string{"next_cursor", "nextCursor", "next_page_token", "nextPageToken"}
	moreNames   = []string{"has_more", "hasMore", "has_next_page"}
	itemsNames  = []string{"results", "data", "items"}
)

// paginationExt is what an operation's x-pagination says: the JSON names of the cursor the request sends and of the
// list's members, any of which may be left to be found, that it is paged through by link, or that the operation is
// not paged through, as false.
type paginationExt struct {
	set, off, link            bool
	Cursor, Next, More, Items string
}

// readPaginationExt reads the x-pagination of an operation's extensions.
func readPaginationExt(ext jsontext.Value) (paginationExt, error) {
	if len(ext) == 0 {
		return paginationExt{}, nil
	}

	var all map[string]jsontext.Value
	if err := json.Unmarshal(ext, &all); err != nil {
		return paginationExt{}, err
	}

	raw, ok := all["x-pagination"]
	if !ok {
		return paginationExt{}, nil
	}

	if string(raw) == "false" {
		return paginationExt{set: true, off: true}, nil
	}

	var p struct {
		Cursor string `json:"cursor"`
		Next   string `json:"next"`
		More   string `json:"more"`
		Items  string `json:"items"`
		Link   bool   `json:"link"`
	}
	if err := json.Unmarshal(raw, &p, json.RejectUnknownMembers(true)); err != nil {
		return paginationExt{}, fmt.Errorf("x-pagination: %w", err)
	}

	if p.Link && (p.Cursor != "" || p.Next != "" || p.More != "") {
		return paginationExt{}, errors.New("x-pagination: a list paged through by link has no cursor, next or more")
	}

	return paginationExt{set: true, link: p.Link, Cursor: p.Cursor, Next: p.Next, More: p.More, Items: p.Items}, nil
}

// paginate gives each operation whose list is paged through its Pagination: what its x-pagination names, or else
// what is found, by the names lists and cursors commonly have or by the Link header its response declares. One
// x-pagination names but does not fit fails.
func paginate(ops []Operation, schemas []Schema, auth Auth) error {
	byName := make(map[string]*Schema, len(schemas))
	for i := range schemas {
		byName[schemas[i].Name] = &schemas[i]
	}

	taken := map[string]bool{}
	for _, op := range ops {
		taken[op.Name] = true
	}

	for i := range ops {
		op := &ops[i]
		if op.pagination.off {
			continue
		}

		p, err := pagination(op, byName)
		if op.pagination.link || err != nil && op.linkHeader {
			if p, err = linkPagination(op, byName); auth.sendsInQuery(op) {
				err = errors.New("its credential is sent in the query, which a link to another page may hold too")
			}
		}

		if err == nil && (taken[op.Name+"Pages"] || taken[op.Name+"All"]) {
			err = fmt.Errorf("%sPages or %sAll is the name of an operation", op.Name, op.Name)
		}

		switch {
		case err == nil:
			op.Pagination = p
		case op.pagination.set:
			return fmt.Errorf("%s: x-pagination: %w", op.Name, err)
		}
	}

	return nil
}

// linkPagination is how op's list is paged through by link, or why it cannot be.
func linkPagination(op *Operation, byName map[string]*Schema) (*Pagination, error) {
	if op.SuccessReturn == nil || op.RawBytesSuccess || op.StreamSuccess || op.Answer() != nil {
		return nil, errors.New("it answers with no list")
	}

	if op.Method != http.MethodGet {
		return nil, fmt.Errorf("a link is followed with GET, not %s", op.Method)
	}

	if itemType, ok := itemTypeOf(byName, op.SuccessReturn.String()); ok {
		return &Pagination{Link: true, ItemType: itemType}, nil
	}

	list := byName[op.SuccessReturn.Name]
	if list == nil || list.Kind != SchemaKindStruct {
		return nil, errors.New("it answers with no list, nor an object holding one")
	}

	items := fieldOf(list, op.pagination.Items, itemsNames)
	if items == nil && op.pagination.Items == "" {
		items = onlyList(list, byName)
	}

	if items != nil {
		if itemType, ok := itemTypeOf(byName, items.Type); ok {
			return &Pagination{Link: true, ItemsField: items.Name, ItemType: itemType}, nil
		}
	}

	return nil, fmt.Errorf("%s has no list of items, or several", list.Name)
}

// itemTypeOf is the type of the items of goType, if it is a slice or a named one.
func itemTypeOf(byName map[string]*Schema, goType string) (string, bool) {
	if s := byName[goType]; s != nil && s.Kind == SchemaKindAlias {
		goType = s.Type // a named list, as type Templates []Template
	}

	return strings.CutPrefix(goType, "[]")
}

// onlyList is the field of s that holds a list, if it is the only one.
func onlyList(s *Schema, byName map[string]*Schema) *Field {
	var only *Field

	for i := range s.Fields {
		if _, ok := itemTypeOf(byName, s.Fields[i].Type); !ok {
			continue
		}

		if only != nil {
			return nil
		}

		only = &s.Fields[i]
	}

	return only
}

// declaresLink reports whether a success response of rs declares a Link header.
func declaresLink(rs openapi.OperationResponses) bool {
	for code, r := range rs {
		if !code.IsSuccess() || r.Value == nil {
			continue
		}

		for name := range r.Value.Headers {
			if strings.EqualFold(name, "Link") {
				return true
			}
		}
	}

	return false
}

// PagesByLink reports whether a list of any operation is paged through by link.
func (doc Document) PagesByLink() bool {
	return slices.ContainsFunc(doc.Operations, Operation.PagesByLink)
}

// PagesByLink reports whether the operation's list is paged through by link.
func (op Operation) PagesByLink() bool { return op.Pagination != nil && op.Pagination.Link }

// PageMethod is the client's method that fetches a page of a list paged through by link.
func (op Operation) PageMethod() string { return strings.ToLower(op.Name[:1]) + op.Name[1:] + "Page" }

// sendsInQuery reports whether the client sends a credential of op in the query, which a link may hold too: following
// it would send the credential twice, or one the link gave.
func (a Auth) sendsInQuery(op *Operation) bool {
	return op.Auth == AuthAPIKey && slices.ContainsFunc(append([]APIKey{a.APIKey}, a.Others...), func(k APIKey) bool { return k.In == "query" })
}

// pagination is how op's list is paged through, or why it cannot be.
func pagination(op *Operation, byName map[string]*Schema) (*Pagination, error) {
	ext := op.pagination

	if op.SuccessReturn == nil || op.RawBytesSuccess || op.StreamSuccess {
		return nil, errors.New("it answers with no list")
	}

	list := byName[op.SuccessReturn.Name]
	if list == nil || list.Kind != SchemaKindStruct {
		return nil, errors.New("it answers with no object")
	}

	items := fieldOf(list, ext.Items, itemsNames)
	if items == nil {
		return nil, fmt.Errorf("%s has no list of items", list.Name)
	}

	itemType, ok := itemTypeOf(byName, items.Type)
	if !ok {
		return nil, fmt.Errorf("%s has no list of items", list.Name)
	}

	next := fieldOf(list, ext.Next, nextNames)
	if next == nil {
		return nil, fmt.Errorf("%s has no cursor of the next page", list.Name)
	}

	cursorType, nullable := strings.CutPrefix(next.Type, "*")

	more := fieldOf(list, ext.More, moreNames)
	if more != nil && strings.TrimPrefix(more.Type, "*") != "bool" {
		return nil, fmt.Errorf("%s.%s is no bool", list.Name, more.Name)
	}

	p := &Pagination{
		CursorType: cursorType, NextField: next.Name, NextPointer: nullable,
		ItemsField: items.Name, ItemType: itemType,
	}
	if more != nil {
		p.MoreField, p.MorePointer = more.Name, strings.HasPrefix(more.Type, "*")
	}

	// the cursor is a query parameter or a member of the body
	cursorNames := cursorNames
	if ext.Cursor != "" {
		cursorNames = []string{ext.Cursor}
	}

	set := func(holder, field, typ string) error {
		switch typ {
		case cursorType, aliasOf(byName, cursorType):
			p.Prepare = holder + "." + field + " = cursor"
		case "*" + cursorType, "*" + aliasOf(byName, cursorType):
			// the zero cursor asks for the first page, which a request without one does
			p.Prepare = "if cursor != " + p.Zero() + " {\n" + holder + "." + field + " = &cursor\n}"
		case "api.Nullable[" + cursorType + "]":
			p.Prepare = "if cursor != " + p.Zero() + " {\n" + holder + "." + field + " = api.NotNull(cursor)\n}"
		default:
			return fmt.Errorf("the cursor it takes is a %s, the one its list gives a %s", typ, cursorType)
		}

		return nil
	}

	args := op.CallArgs()
	p.Args = args

	if i := slices.IndexFunc(op.QueryParams, func(q Param) bool { return slices.Contains(cursorNames, q.JSONName) }); i >= 0 {
		q := op.QueryParams[i]

		if op.ParamsInStruct().Required() {
			return p, set("params", q.FieldName, q.FieldType())
		}

		if err := set("p", q.FieldName, q.FieldType()); err != nil {
			return nil, err
		}

		p.Prepare = "var p " + op.ParamStructName + "\nif params != nil {\np = *params\n}\n" + p.Prepare
		p.Args = strings.Replace(args, ", params", ", &p", 1)

		return p, nil
	}

	if op.RequestBody != nil {
		body := byName[strings.TrimPrefix(op.RequestBody.TypeName, "*")]
		if f := fieldOf(body, ext.Cursor, cursorNames); body != nil && f != nil {
			if op.RequestBody.Required {
				return p, set("body", f.Name, f.Type)
			}

			if err := set("b", f.Name, f.Type); err != nil {
				return nil, err
			}

			p.Prepare = "var b " + op.RequestBody.TypeName + "\nif body != nil {\nb = *body\n}\n" + p.Prepare
			p.Args = strings.Replace(args, ", body", ", &b", 1)

			return p, nil
		}
	}

	return nil, errors.New("it takes no cursor")
}

// fieldOf is the field of s whose JSON name is name, or, where name is empty, the first of names; nil for none.
func fieldOf(s *Schema, name string, names []string) *Field {
	if s == nil {
		return nil
	}

	if name != "" {
		names = []string{name}
	}

	for _, n := range names {
		if i := slices.IndexFunc(s.Fields, func(f Field) bool { return f.JSONName == n }); i >= 0 {
			return &s.Fields[i]
		}
	}

	return nil
}

// aliasOf is the type the schema named name is an alias of, or "" if it is none.
func aliasOf(byName map[string]*Schema, name string) string {
	if s := byName[name]; s != nil && s.IsTypeAlias {
		return s.Type
	}

	return ""
}

// Zero is the zero value of the cursor, which a list without a MoreField ends with.
func (p Pagination) Zero() string {
	if p.CursorType == "string" {
		return `""`
	}

	return "*new(" + p.CursorType + ")"
}

// Next is the Go statements that return the cursor of the page after l, and whether there is one.
func (p Pagination) Next() string {
	next := "l." + p.NextField
	if p.NextPointer {
		next = "*" + next
	}

	more := next + " != " + p.Zero()
	if p.MoreField != "" {
		more = "l." + p.MoreField
	}

	if p.MorePointer {
		more += " != nil && *" + more
	}

	stmts := "return " + next + ", " + more
	if p.NextPointer {
		stmts = "if l." + p.NextField + " == nil {\nreturn " + p.Zero() + ", false\n}\n\n" + stmts
	}

	return stmts
}

// ArgsDecl is the parameters of the operation's method after its context, as declared.
func (op Operation) ArgsDecl() string {
	var b strings.Builder

	for _, p := range op.PathParams {
		b.WriteString(", " + p.GoName + " " + p.Type)
	}

	if op.ParamsInStruct() != nil {
		b.WriteString(", params ")

		if !op.ParamsInStruct().Required() {
			b.WriteString("*")
		}

		b.WriteString(op.ParamStructName)
	}

	if op.RequestBody != nil {
		if op.RequestBody.ChooseType() {
			b.WriteString(", " + op.RequestBody.TypeArg + " string")
		}

		b.WriteString(", body ")

		if !op.RequestBody.Required && !op.RequestBody.Raw {
			b.WriteString("*")
		}

		b.WriteString(op.RequestBody.TypeName)
	}

	return b.String()
}

// CallArgs is the arguments the operation's method is called with after its context, as ArgsDecl names them.
func (op Operation) CallArgs() string {
	var b strings.Builder

	for _, p := range op.PathParams {
		b.WriteString(", " + p.GoName)
	}

	if op.ParamsInStruct() != nil {
		b.WriteString(", params")
	}

	if op.RequestBody != nil {
		if op.RequestBody.ChooseType() {
			b.WriteString(", " + op.RequestBody.TypeArg)
		}

		b.WriteString(", body")
	}

	return b.String()
}

// ArgTypes is the types of the parameters of the operation's method after its context, as ArgsDecl declares them.
func (op Operation) ArgTypes() string {
	var b strings.Builder

	for decl := range strings.SplitSeq(strings.TrimPrefix(op.ArgsDecl(), ", "), ", ") {
		if _, tp, ok := strings.Cut(decl, " "); ok {
			b.WriteString(", " + tp)
		}
	}

	return b.String()
}
