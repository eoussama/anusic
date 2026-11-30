package api

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/eoussama/anusic/src/internal/catalog"
)

// These tests keep docs/openapi.json, the published API reference, in sync
// with the code: routes, status codes, and field names must all match.

const specPath = "../../../docs/openapi.json"

type spec struct {
	OpenAPI string                          `json:"openapi"`
	Paths   map[string]map[string]operation `json:"paths"`

	Components struct {
		Schemas map[string]schema `json:"schemas"`
	} `json:"components"`
}

type operation struct {
	Parameters []struct {
		Name    string `json:"name"`
		In      string `json:"in"`
		Example any    `json:"example"`
	} `json:"parameters"`
	Responses map[string]json.RawMessage `json:"responses"`
}

type schema struct {
	Ref        string                     `json:"$ref"`
	Properties map[string]json.RawMessage `json:"properties"`
	AllOf      []schema                   `json:"allOf"`
}

func loadSpec(t *testing.T) *spec {
	t.Helper()

	raw, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}

	var s spec
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("%s is not valid JSON: %v", specPath, err)
	}
	if !strings.HasPrefix(s.OpenAPI, "3.1.") {
		t.Fatalf("openapi = %q, want 3.1.x", s.OpenAPI)
	}
	return &s
}

// properties returns the sorted property names of a schema, following $ref
// and allOf.
func (s *spec) properties(t *testing.T, sc schema) []string {
	t.Helper()

	if sc.Ref != "" {
		name := strings.TrimPrefix(sc.Ref, "#/components/schemas/")
		ref, ok := s.Components.Schemas[name]
		if !ok {
			t.Fatalf("unknown schema %s", sc.Ref)
		}
		return s.properties(t, ref)
	}

	names := slices.Collect(maps.Keys(sc.Properties))
	for _, part := range sc.AllOf {
		names = append(names, s.properties(t, part)...)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func (s *spec) schema(t *testing.T, name string) []string {
	t.Helper()

	sc, ok := s.Components.Schemas[name]
	if !ok {
		t.Fatalf("schema %s is not documented", name)
	}
	return s.properties(t, sc)
}

// jsonFields returns the sorted JSON field names of a struct.
func jsonFields(v any) []string {
	typ := reflect.TypeOf(v)

	var names []string
	for i := range typ.NumField() {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// jsonKeys returns the sorted keys of a JSON object.
func jsonKeys(t *testing.T, raw []byte) []string {
	t.Helper()

	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatalf("not a JSON object: %s", raw)
	}
	return slices.Sorted(maps.Keys(obj))
}

// target fills the path parameters of a spec path with their examples.
func (op operation) target(path string) string {
	for _, p := range op.Parameters {
		if p.In == "path" {
			path = strings.ReplaceAll(path, "{"+p.Name+"}", fmt.Sprint(p.Example))
		}
	}
	return path
}

func TestSpecDocumentsEveryRoute(t *testing.T) {
	s := loadSpec(t)

	var served []string
	for _, r := range (&Server{}).routes() {
		served = append(served, r.path)
	}
	slices.Sort(served)

	documented := slices.Sorted(maps.Keys(s.Paths))
	if !slices.Equal(documented, served) {
		t.Fatalf("documented paths %q differ from served paths %q", documented, served)
	}

	for path, item := range s.Paths {
		if methods := slices.Sorted(maps.Keys(item)); !slices.Equal(methods, []string{"get"}) {
			t.Errorf("%s documents %q, but every route only answers GET", path, methods)
		}
	}
}

func TestSpecDocumentsEveryStatus(t *testing.T) {
	s := loadSpec(t)

	check := func(h http.Handler, path, target string) {
		t.Helper()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))

		status := fmt.Sprint(rec.Code)
		if _, ok := s.Paths[path]["get"].Responses[status]; !ok {
			t.Errorf("GET %s answered %s, which %s does not document", target, status, path)
		}
	}

	for path, item := range s.Paths {
		target := item["get"].target(path)
		check(newHandler(testStore()), path, target)
		check(newHandler(&catalog.Store{}), path, target)
	}

	check(newHandler(testStore()), "/api/v1/anime/{id}", "/api/v1/anime/999999")
}

func TestSpecSchemasMatchModels(t *testing.T) {
	s := loadSpec(t)

	anime := jsonFields(catalog.Anime{})
	summary := slices.DeleteFunc(slices.Clone(anime), func(f string) bool { return f == "collections" })

	for name, want := range map[string][]string{
		"Anime":        anime,
		"AnimeSummary": summary,
		"Collection":   jsonFields(catalog.Collection{}),
		"Theme":        jsonFields(catalog.Theme{}),
		"Source":       jsonFields(catalog.Source{}),
	} {
		if got := s.schema(t, name); !slices.Equal(got, want) {
			t.Errorf("schema %s documents %q, but the API returns %q", name, got, want)
		}
	}
}

func TestSpecSchemasMatchResponses(t *testing.T) {
	s := loadSpec(t)
	h := newHandler(testStore())

	get := func(target string) []byte {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		return rec.Body.Bytes()
	}

	data := func(body []byte, field string) []byte {
		var env map[string]json.RawMessage
		if err := json.Unmarshal(body, &env); err != nil {
			t.Fatal(err)
		}
		return env[field]
	}

	tests := []struct {
		name   string
		schema string
		body   []byte
	}{
		{"/healthz", "Health", get("/healthz")},
		{"/api", "InfoEnvelope", get("/api")},
		{"/api data", "Info", data(get("/api"), "data")},
		{"/api/v1", "V1InfoEnvelope", get("/api/v1")},
		{"/api/v1 data", "V1Info", data(get("/api/v1"), "data")},
		{"/api/v1/anime", "AnimeListEnvelope", get("/api/v1/anime")},
		{"/api/v1/anime/1", "AnimeEnvelope", get("/api/v1/anime/1")},
		{"/api/v1/anime/999999", "ErrorEnvelope", get("/api/v1/anime/999999")},
		{"/api/v1/anime/999999 error", "Error", data(get("/api/v1/anime/999999"), "error")},
	}

	for _, tt := range tests {
		if got, want := jsonKeys(t, tt.body), s.schema(t, tt.schema); !slices.Equal(got, want) {
			t.Errorf("%s returns %q, but schema %s documents %q", tt.name, got, tt.schema, want)
		}
	}
}
