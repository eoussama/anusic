package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// The OpenAPI document is generated from the code rather than written by
// hand: paths and operations come from the route table, and schemas come from
// the Go types of the responses through reflection. Struct fields are
// documented with tags:
//
//	json    the property name; omitempty makes the property optional
//	doc     the description
//	example an example value; comma-separated for slices
//	enum    the allowed values, comma-separated
//	format  the format, such as uri
//
// A field whose type has an Enum method documents the values it returns.

// SpecOptions configures the generated OpenAPI document.
type SpecOptions struct {
	// Release is the version of the service, used as info.version.
	Release string

	// Server is the base URL the API is reachable at. When empty, clients
	// resolve paths against the URL the document was loaded from.
	Server string
}

const specDescription = `Anusic serves anime opening, ending, and insert themes, with links to their videos and audio.

The catalog comes from [AnimeThemes](https://animethemes.moe), synced once a day. Videos and audio are hosted by AnimeThemes and subject to its [terms of service](https://animethemes.moe/about/terms-of-service).

Every route also answers with a trailing slash, such as ` + "`/api/v1/anime/`" + `. Responses of the ` + "`/api`" + ` routes, except for this document, are wrapped in the same envelope, with either ` + "`data`" + ` or ` + "`error`" + `.`

// OpenAPI generates the OpenAPI 3.1 document of the API.
func OpenAPI(opts SpecOptions) ([]byte, error) {
	sc := newSchemas()

	paths := object{}
	for _, r := range (&Server{}).routes() {
		op, err := r.op.build(sc)
		if err != nil {
			return nil, fmt.Errorf("documenting %s: %w", r.path, err)
		}
		paths = append(paths, member{r.path, object{{"get", op}}})
	}

	doc := object{
		{"openapi", "3.1.0"},
		{"info", object{
			{"title", Name},
			{"version", opts.Release},
			{"summary", "An API for anime opening and ending themes."},
			{"description", specDescription},
			{"license", object{{"name", "MIT"}, {"identifier", "MIT"}}},
			{"contact", object{{"name", Name + " on GitHub"}, {"url", Repository}}},
		}},
		{"externalDocs", object{
			{"description", "Source code and self-hosting guide"},
			{"url", Repository + "#readme"},
		}},
	}

	if opts.Server != "" {
		doc = append(doc, member{"servers", []any{object{{"url", opts.Server}}}})
	}

	doc = append(doc,
		member{"security", []any{}},
		member{"tags", []any{
			object{{"name", tagAnime}, {"description", "Anime and their themes."}},
			object{{"name", tagFranchises}, {"description", "Franchises, such as Gundam or Fate, and their anime."}},
			object{{"name", tagLyrics}, {"description", "Lyrics of the songs used by themes, from LRCLIB."}},
			object{{"name", tagService}, {"description", "Information about the running service."}},
		}},
		member{"paths", paths},
		member{"components", object{{"schemas", sc.components}}},
	)

	return json.MarshalIndent(doc, "", "  ")
}

// Operation tags.
const (
	tagAnime      = "Anime"
	tagFranchises = "Franchises"
	tagLyrics     = "Lyrics"
	tagService    = "Service"
)

// operation documents a route.
type operation struct {
	id          string
	tag         string
	summary     string
	description string
	params      []param
	responses   []response
}

// param documents a query or path parameter. The type of its example sets
// the type of the parameter.
type param struct {
	name        string
	in          string
	description string
	example     any
}

// response documents a response of a route.
type response struct {
	status      int
	description string
	headers     object
	schema      func(*schemas) object
}

// ok documents a successful response wrapping data of type T in the envelope.
func ok[T any](description string) response {
	return response{status: 200, description: description, schema: func(sc *schemas) object {
		return sc.envelope("data", reflect.TypeFor[T]())
	}}
}

// failure documents an error response wrapped in the envelope, for errors that
// share a status. It lists their names, and documents the Retry-After header
// when they set it.
func failure(description string, kinds ...errorKind) response {
	r := response{status: kinds[0].status, schema: func(sc *schemas) object {
		return sc.envelope("error", reflect.TypeFor[Error]())
	}}

	names := make([]string, 0, len(kinds))
	for _, k := range kinds {
		if k.status != r.status {
			panic(fmt.Sprintf("api: %s and %s are documented together but have different statuses", kinds[0].name, k.name))
		}
		if k.retryAfter {
			r.headers = retryAfterHeader
		}
		names = append(names, string(k.name))
	}

	r.description = description + " Error names: " + strings.Join(names, ", ") + "."
	return r
}

// retryAfterHeader documents the Retry-After header of errors that set it.
var retryAfterHeader = object{{"Retry-After", object{
	{"description", "Seconds to wait before trying again."},
	{"schema", object{{"type", "integer"}}},
}}}

// plain documents a successful response of type T, outside of the envelope.
func plain[T any](description string) response {
	return response{status: 200, description: description, schema: func(sc *schemas) object {
		return sc.of(reflect.TypeFor[T]())
	}}
}

// notReady documents the answer given until the first sync completes.
var notReady = failure("The first sync has not completed yet. Try again after the delay given by Retry-After.", errCatalogNotReady)

func (op operation) build(sc *schemas) (object, error) {
	o := object{
		{"operationId", op.id},
		{"tags", []string{op.tag}},
		{"summary", op.summary},
		{"description", op.description},
	}

	if len(op.params) > 0 {
		params := make([]any, 0, len(op.params))
		for _, p := range op.params {
			po := object{{"name", p.name}, {"in", p.in}}
			if p.in == "path" {
				po = append(po, member{"required", true})
			}
			po = append(po,
				member{"description", p.description},
				member{"schema", sc.of(reflect.TypeOf(p.example))},
				member{"example", p.example},
			)
			params = append(params, po)
		}
		o = append(o, member{"parameters", params})
	}

	responses := object{}
	for _, r := range op.responses {
		ro := object{{"description", r.description}}
		if r.headers != nil {
			ro = append(ro, member{"headers", r.headers})
		}
		ro = append(ro, member{"content", object{
			{"application/json", object{{"schema", r.schema(sc)}}},
		}})
		responses = append(responses, member{strconv.Itoa(r.status), ro})
	}

	return append(o, member{"responses", responses}), sc.err
}

// schemas builds JSON Schemas from Go types. Named structs become reusable
// components, listed in the order they are first met.
type schemas struct {
	components object
	types      map[string]reflect.Type
	err        error
}

func newSchemas() *schemas {
	return &schemas{components: object{}, types: map[string]reflect.Type{}}
}

var timeType = reflect.TypeFor[time.Time]()

// of returns the schema of a type.
func (sc *schemas) of(t reflect.Type) object {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	if t == timeType {
		return object{{"type", "string"}, {"format", "date-time"}}
	}

	switch t.Kind() {
	case reflect.String:
		return object{{"type", "string"}}
	case reflect.Bool:
		return object{{"type", "boolean"}}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return object{{"type", "integer"}}
	case reflect.Float32, reflect.Float64:
		return object{{"type", "number"}}
	case reflect.Slice, reflect.Array:
		return object{{"type", "array"}, {"items", sc.of(t.Elem())}}
	case reflect.Map:
		return object{{"type", "object"}, {"additionalProperties", sc.of(t.Elem())}}
	case reflect.Interface:
		return object{}
	case reflect.Struct:
		if t.Name() == "" {
			return sc.structSchema(t)
		}
		return sc.component(t)
	}

	sc.fail(fmt.Errorf("unsupported type %s", t))
	return object{}
}

// component registers a named struct and returns a reference to it.
func (sc *schemas) component(t reflect.Type) object {
	name := t.Name()
	ref := object{{"$ref", "#/components/schemas/" + name}}

	if known, ok := sc.types[name]; ok {
		if known != t {
			sc.fail(fmt.Errorf("types %s and %s share the schema name %s", known, t, name))
		}
		return ref
	}

	// Reserve the slot first, so the component is listed before the ones it
	// references and recursive types terminate.
	sc.types[name] = t
	i := len(sc.components)
	sc.components = append(sc.components, member{name, nil})

	// Building the schema can append more components and reallocate the
	// slice, so it must finish before the slot is indexed.
	schema := sc.structSchema(t)
	sc.components[i].value = schema

	return ref
}

// structSchema returns the schema of a struct. Embedded structs become allOf
// parts, mirroring how encoding/json promotes their fields.
func (sc *schemas) structSchema(t reflect.Type) object {
	var (
		embedded []any
		props    = object{}
		required []string
	)

	for i := range t.NumField() {
		f := t.Field(i)
		name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}

		if f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct {
			embedded = append(embedded, sc.of(f.Type))
			continue
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}

		props = append(props, member{name, sc.field(t, f)})
		if !strings.Contains(opts, "omitempty") && !strings.Contains(opts, "omitzero") {
			required = append(required, name)
		}
	}

	schema := object{{"type", "object"}}
	if len(required) > 0 {
		schema = append(schema, member{"required", required})
	}
	schema = append(schema, member{"properties", props})

	if len(embedded) == 0 {
		return schema
	}
	return object{{"allOf", append(embedded, schema)}}
}

// enumer is implemented by types whose values form a closed set.
type enumer interface {
	Enum() []any
}

// field returns the schema of a struct field, documented by its tags.
func (sc *schemas) field(owner reflect.Type, f reflect.StructField) object {
	schema := sc.of(f.Type)

	if doc := f.Tag.Get("doc"); doc != "" {
		schema = append(schema, member{"description", doc})
	}
	if format := f.Tag.Get("format"); format != "" {
		schema = append(schema, member{"format", format})
	}

	// A type listing its own values documents them, instead of a tag kept in
	// sync by hand.
	if e, ok := reflect.Zero(f.Type).Interface().(enumer); ok {
		schema = append(schema, member{"enum", e.Enum()})
	}

	if enum := f.Tag.Get("enum"); enum != "" {
		var values []any
		for part := range strings.SplitSeq(enum, ",") {
			v, err := parseValue(f.Type, strings.TrimSpace(part))
			if err != nil {
				sc.fail(fmt.Errorf("%s.%s: enum: %w", owner.Name(), f.Name, err))
				return schema
			}
			values = append(values, v)
		}
		schema = append(schema, member{"enum", values})
	}

	if example := f.Tag.Get("example"); example != "" {
		v, err := parseValue(f.Type, example)
		if err != nil {
			sc.fail(fmt.Errorf("%s.%s: example: %w", owner.Name(), f.Name, err))
			return schema
		}
		schema = append(schema, member{"examples", []any{v}})
	}

	return schema
}

// envelope returns the schema of the response envelope, carrying either its
// data or its error field with the given type. It is derived from the
// envelope type, so the documented field names cannot drift.
func (sc *schemas) envelope(carried string, t reflect.Type) object {
	env := reflect.TypeFor[envelope]()
	props := object{}
	var required []string

	for i := range env.NumField() {
		name, _, _ := strings.Cut(env.Field(i).Tag.Get("json"), ",")

		var schema object
		switch name {
		case "status":
			schema = object{{"type", "integer"}, {"description", "Same as the HTTP status code."}}
		case "hasError":
			schema = object{{"type", "boolean"}, {"const", carried == "error"}}
		case carried:
			schema = sc.of(t)
		default:
			continue
		}

		props = append(props, member{name, schema})
		required = append(required, name)
	}

	return object{{"type", "object"}, {"required", required}, {"properties", props}}
}

func (sc *schemas) fail(err error) {
	if sc.err == nil {
		sc.err = err
	}
}

// parseValue parses a tag value into a value of the given type. Slices are
// comma-separated.
func parseValue(t reflect.Type, raw string) (any, error) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	if t == timeType {
		return raw, nil
	}

	switch t.Kind() {
	case reflect.String:
		return raw, nil
	case reflect.Bool:
		return strconv.ParseBool(raw)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.Atoi(raw)
	case reflect.Float32, reflect.Float64:
		return strconv.ParseFloat(raw, 64)
	case reflect.Slice, reflect.Array:
		items := []any{}
		for part := range strings.SplitSeq(raw, ",") {
			v, err := parseValue(t.Elem(), strings.TrimSpace(part))
			if err != nil {
				return nil, err
			}
			items = append(items, v)
		}
		return items, nil
	}

	return nil, fmt.Errorf("cannot parse %q as %s", raw, t)
}

// object is a JSON object that keeps its keys in order, so the generated
// document reads in the same order as the code.
type object []member

type member struct {
	key   string
	value any
}

func (o object) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')

	for i, m := range o {
		if i > 0 {
			buf.WriteByte(',')
		}

		key, err := json.Marshal(m.key)
		if err != nil {
			return nil, err
		}
		value, err := json.Marshal(m.value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", m.key, err)
		}

		buf.Write(key)
		buf.WriteByte(':')
		buf.Write(value)
	}

	buf.WriteByte('}')
	return buf.Bytes(), nil
}
