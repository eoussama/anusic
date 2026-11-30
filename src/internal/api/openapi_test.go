package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eoussama/anusic/src/internal/catalog"
)

// specDoc is a decoded OpenAPI document.
type specDoc map[string]any

func generate(t *testing.T, opts SpecOptions) specDoc {
	t.Helper()

	raw, err := OpenAPI(opts)
	if err != nil {
		t.Fatal(err)
	}

	var doc specDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("the document is not valid JSON: %v", err)
	}
	return doc
}

// get walks the document along the given keys.
func (d specDoc) get(keys ...string) any {
	var node any = map[string]any(d)
	for _, k := range keys {
		m, ok := node.(map[string]any)
		if !ok {
			return nil
		}
		node = m[k]
	}
	return node
}

func TestOpenAPIDocument(t *testing.T) {
	doc := generate(t, SpecOptions{Release: "1.2.3", Servers: []string{"http://localhost:8000"}})

	if doc["openapi"] != "3.1.0" {
		t.Errorf("openapi = %v, want 3.1.0", doc["openapi"])
	}
	if v := doc.get("info", "version"); v != "1.2.3" {
		t.Errorf("info.version = %v, want 1.2.3", v)
	}
	if servers, _ := doc["servers"].([]any); len(servers) != 1 || servers[0].(map[string]any)["url"] != "http://localhost:8000" {
		t.Errorf("servers = %v, want http://localhost:8000", doc["servers"])
	}

	// Without servers, clients resolve paths against the document's own URL.
	if _, ok := generate(t, SpecOptions{})["servers"]; ok {
		t.Error("servers are listed although none were given")
	}
}

func TestOpenAPIDocumentsEveryRoute(t *testing.T) {
	doc := generate(t, SpecOptions{})
	paths, _ := doc["paths"].(map[string]any)

	var served []string
	for _, r := range (&Server{}).routes() {
		served = append(served, r.path)
	}

	if documented := slices.Sorted(maps.Keys(paths)); !slices.Equal(documented, slices.Sorted(slices.Values(served))) {
		t.Fatalf("documented paths %q differ from served paths %q", documented, served)
	}

	ids := map[string]string{}
	for path, item := range paths {
		methods := slices.Sorted(maps.Keys(item.(map[string]any)))
		if !slices.Equal(methods, []string{"get"}) {
			t.Errorf("%s documents %q, but every route only answers GET", path, methods)
		}

		id, _ := doc.get("paths", path, "get", "operationId").(string)
		if other, dup := ids[id]; dup || id == "" {
			t.Errorf("%s and %s share the operation ID %q", path, other, id)
		}
		ids[id] = path
	}
}

// TestOpenAPIDescribesEveryResponse sends a request to every route, with and
// without a catalog, and checks that the status is documented and the body
// matches its documented schema.
func TestOpenAPIDescribesEveryResponse(t *testing.T) {
	doc := generate(t, SpecOptions{})

	// Each route is requested with the examples of its parameters, which the
	// test store must be able to answer, plus a few failing requests.
	type request struct {
		path, target string
		example      bool
	}
	var requests []request
	for _, r := range (&Server{}).routes() {
		target := r.path
		for _, p := range r.op.params {
			if p.in == "path" {
				target = strings.ReplaceAll(target, "{"+p.name+"}", fmt.Sprint(p.example))
			}
		}
		requests = append(requests, request{r.path, target, true})
	}
	requests = append(requests,
		request{"/api/v1/anime/{id}", "/api/v1/anime/999999", false},
		request{"/api/v1/anime", "/api/v1/anime?name=titan&year=2013", false},
		request{"/api/v1/franchises/{slug}", "/api/v1/franchises/unknown", false},
		request{"/api/v1/franchises", "/api/v1/franchises?name=titan", false},
		request{"/api/v1/songs/{id}/lyrics", "/api/v1/songs/578/lyrics", false},
		request{"/api/v1/songs/{id}/lyrics", "/api/v1/songs/999999/lyrics", false},
		request{"/api/v1/songs/{id}/lyrics", "/api/v1/songs/5281/lyrics", false},
	)

	for name, store := range map[string]*catalog.Store{"ready": testStore(), "not ready": {}} {
		h := newHandler(store)

		for _, req := range requests {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, req.target, nil))

			where := fmt.Sprintf("%s: GET %s (%d)", name, req.target, rec.Code)
			if name == "ready" && req.example && rec.Code != http.StatusOK {
				t.Errorf("%s: the documented example must succeed", where)
			}
			schema, ok := doc.get("paths", req.path, "get", "responses", strconv.Itoa(rec.Code), "content", "application/json", "schema").(map[string]any)
			if !ok {
				t.Errorf("%s: the status is not documented", where)
				continue
			}

			var body any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Errorf("%s: invalid JSON: %v", where, err)
				continue
			}
			doc.check(t, where, schema, body)
		}
	}
}

// check validates a decoded JSON value against a schema of the document.
func (d specDoc) check(t *testing.T, where string, schema map[string]any, value any) {
	t.Helper()

	schema = d.resolve(t, schema)
	typ, typed := schema["type"].(string)
	if !typed {
		return
	}

	if enum, ok := schema["enum"].([]any); ok && !slices.Contains(enum, value) {
		t.Errorf("%s: %v is not one of %v", where, value, enum)
	}
	if c, ok := schema["const"]; ok && c != value {
		t.Errorf("%s: %v, want %v", where, value, c)
	}

	switch v := value.(type) {
	case map[string]any:
		if typ != "object" {
			t.Errorf("%s: got an object, want %s", where, typ)
			return
		}
		props, _ := schema["properties"].(map[string]any)
		if props == nil {
			return
		}
		for key, item := range v {
			prop, ok := props[key].(map[string]any)
			if !ok {
				t.Errorf("%s: field %q is not documented", where, key)
				continue
			}
			d.check(t, where+"."+key, prop, item)
		}
		required, _ := schema["required"].([]any)
		for _, key := range required {
			if _, ok := v[key.(string)]; !ok {
				t.Errorf("%s: required field %q is missing", where, key)
			}
		}

	case []any:
		if typ != "array" {
			t.Errorf("%s: got an array, want %s", where, typ)
			return
		}
		items, _ := schema["items"].(map[string]any)
		for i, item := range v {
			d.check(t, fmt.Sprintf("%s[%d]", where, i), items, item)
		}

	case string:
		if typ != "string" {
			t.Errorf("%s: got a string, want %s", where, typ)
		}

	case bool:
		if typ != "boolean" {
			t.Errorf("%s: got a boolean, want %s", where, typ)
		}

	case float64:
		if typ != "number" && (typ != "integer" || v != math.Trunc(v)) {
			t.Errorf("%s: got %v, want %s", where, v, typ)
		}

	default:
		t.Errorf("%s: got %v, want %s", where, value, typ)
	}
}

// resolve follows a $ref and merges allOf parts into a single schema.
func (d specDoc) resolve(t *testing.T, schema map[string]any) map[string]any {
	t.Helper()

	if ref, ok := schema["$ref"].(string); ok {
		name := strings.TrimPrefix(ref, "#/components/schemas/")
		target, ok := d.get("components", "schemas", name).(map[string]any)
		if !ok {
			t.Fatalf("unknown schema %s", ref)
		}
		return d.resolve(t, target)
	}

	parts, ok := schema["allOf"].([]any)
	if !ok {
		return schema
	}

	merged := map[string]any{"type": "object", "properties": map[string]any{}, "required": []any{}}
	for _, part := range parts {
		p := d.resolve(t, part.(map[string]any))
		if props, ok := p["properties"].(map[string]any); ok {
			maps.Copy(merged["properties"].(map[string]any), props)
		}
		if required, ok := p["required"].([]any); ok {
			merged["required"] = append(merged["required"].([]any), required...)
		}
	}
	return merged
}

func TestServesOpenAPI(t *testing.T) {
	rec := httptest.NewRecorder()
	newHandler(testStore()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/openapi.json", nil))

	want, err := OpenAPI(SpecOptions{Release: "test"})
	if err != nil {
		t.Fatal(err)
	}

	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" || !bytes.Equal(rec.Body.Bytes(), want) {
		t.Errorf("GET /api/openapi.json = %d %s, want the generated document", rec.Code, rec.Header().Get("Content-Type"))
	}
}

type DocBase struct {
	ID int `json:"id" doc:"Identifier." example:"7"`
}

type DocItem struct {
	DocBase
	Name    string     `json:"name" enum:"a,b"`
	Tags    []string   `json:"tags,omitempty" example:"x, y"`
	When    *time.Time `json:"when,omitempty"`
	Link    string     `json:"link" format:"uri"`
	Child   *DocBase   `json:"child,omitempty" doc:"Nested."`
	Ignored string     `json:"-"`
	hidden  string
}

func TestSchemasFromTypes(t *testing.T) {
	sc := newSchemas()
	ref := sc.of(reflect.TypeFor[DocItem]())
	if sc.err != nil {
		t.Fatal(sc.err)
	}

	if got := string(must(json.Marshal(ref))); got != `{"$ref":"#/components/schemas/DocItem"}` {
		t.Errorf("ref = %s", got)
	}

	want := `{
		"DocItem": {
			"allOf": [
				{"$ref": "#/components/schemas/DocBase"},
				{
					"type": "object",
					"required": ["name", "link"],
					"properties": {
						"name": {"type": "string", "enum": ["a", "b"]},
						"tags": {"type": "array", "items": {"type": "string"}, "examples": [["x", "y"]]},
						"when": {"type": "string", "format": "date-time"},
						"link": {"type": "string", "format": "uri"},
						"child": {"$ref": "#/components/schemas/DocBase", "description": "Nested."}
					}
				}
			]
		},
		"DocBase": {
			"type": "object",
			"required": ["id"],
			"properties": {
				"id": {"type": "integer", "description": "Identifier.", "examples": [7]}
			}
		}
	}`

	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(want)); err != nil {
		t.Fatal(err)
	}
	if got := string(must(json.Marshal(sc.components))); got != compact.String() {
		t.Errorf("components =\n%s\nwant\n%s", got, compact.String())
	}
}

func TestSchemasRejectBadTags(t *testing.T) {
	for name, typ := range map[string]reflect.Type{
		"invalid example": reflect.TypeFor[struct {
			N int `json:"n" example:"many"`
		}](),
		"invalid enum": reflect.TypeFor[struct {
			B bool `json:"b" enum:"yes"`
		}](),
		"unsupported type": reflect.TypeFor[struct {
			C chan int `json:"c"`
		}](),
	} {
		sc := newSchemas()
		sc.of(typ)
		if sc.err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
