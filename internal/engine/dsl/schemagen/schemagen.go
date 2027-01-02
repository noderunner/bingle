// Package schemagen writes the JSON Schema of a game definition from the Go
// types of package dsl, with each field's doc comment as its description, so
// an editor can complete and check a definition as it is typed (in YAML too,
// through a `# yaml-language-server: $schema=...` comment).
//
// The schema is generated, never edited: `go run ./scripts/genschema`
// rewrites docs/game-definition.schema.json, and a test fails when the file
// is out of date.
package schemagen

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/noderunner/bingle/internal/engine/dsl"
)

// ID is the schema's $id.
const ID = "https://github.com/noderunner/bingle/docs/game-definition.schema.json"

// required are the top-level fields every complete definition has (a
// variant's patch is checked against the same types without them).
var required = []string{"id", "name", "board", "seats", "pieces", "turn_order", "win_condition"}

// Generate returns the schema of a game definition, reading doc comments
// from the Go source of package dsl in dslDir.
func Generate(dslDir string) ([]byte, error) {
	return GenerateFor(reflect.TypeFor[dsl.GameDefinition](), dslDir, ID, "Bingle game definition",
		"A game definition of the bingle engine, in YAML or JSON. Generated from internal/engine/dsl: do not edit.", required)
}

// GenerateFor returns the schema of another hand-written document whose
// top-level type is t, with doc comments read from the Go source in srcDir
// (the package that declares t and the types it uses).
func GenerateFor(t reflect.Type, srcDir, id, title, description string, required []string) ([]byte, error) {
	docs, err := readDocs(srcDir)
	if err != nil {
		return nil, err
	}
	g := newGen(func(t reflect.Type) typeDocs { return docs[t.Name()] })
	root := g.schema(t)
	out := map[string]any{
		"$schema":     "https://json-schema.org/draft/2020-12/schema",
		"$id":         id,
		"title":       title,
		"description": description,
		"$ref":        root["$ref"],
		"required":    required,
		"$defs":       g.defs,
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// typeDocs holds the doc comments of one struct type and of its fields.
type typeDocs struct {
	doc    string
	fields map[string]string
}

// readDocs collects the doc comments of every struct type in dir.
func readDocs(dir string) (map[string]typeDocs, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	out := map[string]typeDocs{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		file, err := parser.ParseFile(fset, f, src, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		for _, d := range file.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				ts := spec.(*ast.TypeSpec)
				td := typeDocs{doc: text(ts.Doc, gd.Doc), fields: map[string]string{}}
				if st, ok := ts.Type.(*ast.StructType); ok {
					for _, fl := range st.Fields.List {
						for _, n := range fl.Names {
							td.fields[n.Name] = text(fl.Doc, fl.Comment)
						}
					}
				}
				out[ts.Name.Name] = td
			}
		}
	}
	return out, nil
}

// text is the first non-empty comment group, flattened to one line.
func text(groups ...*ast.CommentGroup) string {
	for _, g := range groups {
		if g == nil {
			continue
		}
		if s := strings.Join(strings.Fields(g.Text()), " "); s != "" {
			return s
		}
	}
	return ""
}

type gen struct {
	docs  func(t reflect.Type) typeDocs
	defs  map[string]any
	names map[reflect.Type]string // the $defs name of each struct type written

	// open is set for the API's messages (Messages): an object lets unknown
	// fields through, as a client must ignore them, and its fields without
	// omitempty or omitzero are required, null allowed where Go may send it. request is
	// set while a request body is described: its fields are then required
	// only if listed in Messages.Request.
	open     bool
	request  bool
	special  map[reflect.Type]map[string]any
	required map[reflect.Type][]string
	rename   map[reflect.Type]string
}

func newGen(docs func(t reflect.Type) typeDocs) *gen {
	return &gen{docs: docs, defs: map[string]any{}, names: map[reflect.Type]string{}}
}

var (
	rawMessage  = reflect.TypeFor[json.RawMessage]()
	quantity    = reflect.TypeFor[dsl.Quantity]()
	counts      = reflect.TypeFor[dsl.Counts]()
	within      = reflect.TypeFor[dsl.Within]()
	variantType = reflect.TypeFor[dsl.VariantDef]()
)

// schema is the schema of a value of type t.
func (g *gen) schema(t reflect.Type) map[string]any {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if s, ok := g.special[t]; ok {
		return clone(s)
	}
	switch t {
	case quantity:
		return map[string]any{"type": []string{"integer", "string"}}
	case counts:
		return map[string]any{"oneOf": []any{map[string]any{"type": "integer"}, map[string]any{"type": "array", "items": map[string]any{"type": "integer"}}}}
	case within:
		return map[string]any{"oneOf": []any{map[string]any{"enum": []string{dsl.WithinGame, dsl.WithinGames}}, map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 2, "maxItems": 2}}}
	case rawMessage:
		return map[string]any{}
	}
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Interface:
		return map[string]any{}
	case reflect.Slice, reflect.Array:
		return map[string]any{"type": "array", "items": g.schema(t.Elem())}
	case reflect.Map:
		return map[string]any{"type": "object", "additionalProperties": g.schema(t.Elem())}
	case reflect.Struct:
		if g.open && (t.Implements(marshaler) || reflect.PointerTo(t).Implements(unmarshaler)) {
			panic(fmt.Sprintf("schemagen: %s has its own JSON form: give it a special schema", t))
		}
		return g.object(t)
	}
	panic(fmt.Sprintf("schemagen: no schema for %s", t))
}

var (
	marshaler   = reflect.TypeFor[json.Marshaler]()
	unmarshaler = reflect.TypeFor[json.Unmarshaler]()
)

// clone copies a special schema, so that a description added to one use of
// it does not reach the others.
func clone(s map[string]any) map[string]any {
	out := make(map[string]any, len(s))
	for k, v := range s {
		out[k] = v
	}
	return out
}

// object is a reference to the definition of struct type t, written once.
func (g *gen) object(t reflect.Type) map[string]any {
	if name, done := g.names[t]; done {
		return map[string]any{"$ref": "#/$defs/" + name}
	}
	name := g.defName(t)
	g.names[t] = name
	def := map[string]any{"type": "object"}
	if !g.open {
		def["additionalProperties"] = false
	}
	g.defs[name] = def // before the fields, for types that contain themselves
	if d := g.docs(t).doc; d != "" {
		def["description"] = d
	}
	props := map[string]any{}
	var required []string
	g.fields(t, props, &required)
	def["properties"] = props
	if g.open && g.request {
		required = g.required[t]
	}
	if g.open && len(required) > 0 {
		def["required"] = required
	}
	return map[string]any{"$ref": "#/$defs/" + name}
}

// defName is the name of t's definition: its Go name (capitalised, for a
// type the package keeps to itself), prefixed with its package's when another
// package's type took the name first.
func (g *gen) defName(t reflect.Type) string {
	name := t.Name()
	if !g.open {
		return name
	}
	if n, ok := g.rename[t]; ok {
		return n
	}
	name = strings.ToUpper(name[:1]) + name[1:]
	if _, taken := g.defs[name]; taken {
		pkg := t.PkgPath()[strings.LastIndex(t.PkgPath(), "/")+1:]
		name = strings.ToUpper(pkg[:1]) + pkg[1:] + name
	}
	return name
}

// fields adds the properties of struct t, promoting embedded structs' fields,
// and adds to required the names of those always sent.
func (g *gen) fields(t reflect.Type, props map[string]any, required *[]string) {
	for i := range t.NumField() {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" || (!f.IsExported() && !f.Anonymous) {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		// omitzero sends an empty list, and leaves out one that is nil: a null is never sent.
		optional := strings.Contains(","+opts+",", ",omitempty,") || strings.Contains(","+opts+",", ",omitzero,")
		if f.Anonymous && name == "" {
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				g.fields(ft, props, required)
				continue
			}
		}
		if name == "" {
			name = f.Name
		}
		var s map[string]any
		if t == variantType && name == "patch" {
			s = map[string]any{"$ref": "#/$defs/GameDefinition"}
		} else {
			s = g.schema(f.Type)
		}
		if g.open && !optional {
			*required = append(*required, name)
			if nullable(f.Type) && g.special[f.Type] == nil {
				s = orNull(s)
			}
		}
		if d := g.docs(t).fields[f.Name]; d != "" {
			if _, isRef := s["$ref"]; isRef {
				s = map[string]any{"allOf": []any{s}, "description": d}
			} else {
				s["description"] = d
			}
		}
		props[name] = s
	}
}

// nullable says Go may send a value of type t as null: a nil pointer, slice
// or map.
func nullable(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface:
		return t != rawMessage
	}
	return false
}

// orNull lets s be null too.
func orNull(s map[string]any) map[string]any {
	if typ, ok := s["type"].(string); ok {
		s["type"] = []string{typ, "null"}
		return s
	}
	if len(s) == 0 {
		return s
	}
	return map[string]any{"anyOf": []any{s, map[string]any{"type": "null"}}}
}
