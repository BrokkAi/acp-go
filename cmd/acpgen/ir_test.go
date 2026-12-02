package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestUntaggedUnionSupportsInlineObjectVariants covers the request-scoped
// MCP-over-ACP response shape: an untagged union whose branches are inline
// objects distinguished by required carrier keys ("result" versus "error").
func TestUntaggedUnionSupportsInlineObjectVariants(t *testing.T) {
	object := json.RawMessage(`"object"`)
	root := &rootSchema{Defs: map[string]*rawSchema{
		"Boom": {
			Type:       object,
			Required:   []string{"code"},
			Properties: map[string]*rawSchema{"code": {Type: json.RawMessage(`"integer"`)}},
		},
	}}
	def := &rawSchema{AnyOf: []*rawSchema{
		{
			Title:      "Result",
			Type:       object,
			Required:   []string{"result"},
			Properties: map[string]*rawSchema{"result": {}},
		},
		{
			Title:    "Error",
			Type:     object,
			Required: []string{"error"},
			Properties: map[string]*rawSchema{
				"error": {AllOf: []*rawSchema{{Ref: "#/$defs/Boom"}}},
			},
		},
	}}

	td, err := classify("Reply", def, root, false)
	if err != nil {
		t.Fatal(err)
	}
	if td.Kind != kindUntaggedUnion {
		t.Fatalf("kind = %d, want untagged union", td.Kind)
	}
	if len(td.Variants) != 2 {
		t.Fatalf("variants = %d, want 2", len(td.Variants))
	}
	result, failure := td.Variants[0], td.Variants[1]
	if result.GoName != "Result" || result.Payload != "" || len(result.Inline) != 1 || !result.Inline[0].Required {
		t.Fatalf("result variant = %+v", result)
	}
	if failure.GoName != "Error" || failure.Payload != "" || len(failure.Inline) != 1 {
		t.Fatalf("error variant = %+v", failure)
	}
	if failure.Inline[0].GoType != "Boom" {
		t.Fatalf("error payload type = %q, want Boom", failure.Inline[0].GoType)
	}
	if probe := untaggedProbe(&ir{}, result); probe != `hasKeys(raws, "result")` {
		t.Fatalf("result probe = %s", probe)
	}
	if probe := untaggedProbe(&ir{}, failure); probe != `hasKeys(raws, "error")` {
		t.Fatalf("error probe = %s", probe)
	}

	boom, err := classify("Boom", root.Defs["Boom"], root, false)
	if err != nil {
		t.Fatal(err)
	}
	src := string(emitTypes(&ir{ByName: map[string]*typeDef{"Reply": td, "Boom": boom}, Defs: []*typeDef{boom, td}}, "test", "testpkg"))
	for _, want := range []string{
		"type ReplyResult struct",
		"type ReplyError struct",
		`!object || hasKeys(raws, "result")`,
		`!object || hasKeys(raws, "error")`,
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("generated source missing %q:\n%s", want, src)
		}
	}
}

// TestUntaggedUnionLiftsSharedProperties covers the elicitation mode shape:
// mode-specific properties declared beside an untagged anyOf of scope refs
// must become common fields, not be dropped.
func TestUntaggedUnionLiftsSharedProperties(t *testing.T) {
	// Rust flattens the scope before the mode's own fields.
	flattenAfter["UrlMode"] = ""
	defer delete(flattenAfter, "UrlMode")
	object := json.RawMessage(`"object"`)
	scope := func(key string) *rawSchema {
		return &rawSchema{
			Type:       object,
			Required:   []string{key},
			Properties: map[string]*rawSchema{key: {Type: json.RawMessage(`"string"`)}},
		}
	}
	root := &rootSchema{Defs: map[string]*rawSchema{
		"SessionScope": scope("sessionId"),
		"RequestScope": scope("requestId"),
	}}
	def := &rawSchema{
		Type:     object,
		Required: []string{"url"},
		Properties: map[string]*rawSchema{
			"url":  {Type: json.RawMessage(`"string"`)},
			"note": {Type: json.RawMessage(`"string"`)},
		},
		AnyOf: []*rawSchema{
			{Title: "Session", AllOf: []*rawSchema{{Ref: "#/$defs/SessionScope"}}},
			{Title: "Request", AllOf: []*rawSchema{{Ref: "#/$defs/RequestScope"}}},
		},
	}

	td, err := classify("UrlMode", def, root, false)
	if err != nil {
		t.Fatal(err)
	}
	if td.Kind != kindUntaggedUnion || len(td.Variants) != 2 {
		t.Fatalf("classified as %+v", td)
	}
	if len(td.Fields) != 2 || td.Fields[0].JSONName != "note" || td.Fields[0].Required ||
		td.Fields[1].JSONName != "url" || !td.Fields[1].Required {
		t.Fatalf("shared fields = %+v", td.Fields)
	}

	defs := []*typeDef{td}
	byName := map[string]*typeDef{"UrlMode": td}
	for _, name := range []string{"SessionScope", "RequestScope"} {
		scopeDef, err := classify(name, root.Defs[name], root, false)
		if err != nil {
			t.Fatal(err)
		}
		defs = append(defs, scopeDef)
		byName[name] = scopeDef
	}
	src := string(emitTypes(&ir{ByName: byName, Defs: defs}, "test", "testpkg"))
	for _, want := range []string{
		"`json:\"url\"`",
		"`json:\"note,omitempty\"`",
		"func (v *UrlMode) appendMembers(b []byte) ([]byte, error) {",
		"if raw, ok := raws.get(\"url\"); ok {",
		"return missingField(\"url\")",
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("generated source missing %q:\n%s", want, src)
		}
	}
}

// TestUnionRejectsUnmodeledSharedProperties keeps the generator from silently
// dropping properties declared beside a union shape that cannot carry them.
func TestUnionRejectsUnmodeledSharedProperties(t *testing.T) {
	def := &rawSchema{
		Properties: map[string]*rawSchema{"extra": {Type: json.RawMessage(`"string"`)}},
		OneOf: []*rawSchema{
			{Type: json.RawMessage(`"string"`), Const: json.RawMessage(`"a"`)},
			{Type: json.RawMessage(`"string"`), Const: json.RawMessage(`"b"`)},
		},
	}
	_, err := classify("Letter", def, &rootSchema{}, false)
	if err == nil || !strings.Contains(err.Error(), `"extra"`) {
		t.Fatalf("classify error = %v, want unmodeled property error", err)
	}
}

// TestStringLengthBoundsNeedTheRustCheck covers lengthCheckedStrings: a
// listed def gets its Rust length check, and a string def whose schema bounds
// its length fails generation unless it is listed with the same bounds, since
// the schema also bounds strings Rust never checks.
func TestStringLengthBoundsNeedTheRustCheck(t *testing.T) {
	str := json.RawMessage(`"string"`)
	bound := func(n int) *int { return &n }

	td, err := classify("IdempotencyKey", &rawSchema{Type: str, MinLength: bound(1), MaxLength: bound(255)}, &rootSchema{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if td.Kind != kindNewtype || td.Length == nil || td.Length.Min != 1 || td.Length.Max != 255 {
		t.Fatalf("IdempotencyKey = %+v, want a newtype with its length check", td)
	}
	if td, err := classify("SessionId", &rawSchema{Type: str}, &rootSchema{}, true); err != nil || td.Length != nil {
		t.Fatalf("SessionId = %+v, %v; want a plain newtype", td, err)
	}

	for _, tc := range []struct {
		name string
		def  *rawSchema
		want string
	}{
		{"Unlisted", &rawSchema{Type: str, MinLength: bound(1)}, "add the Rust check to lengthCheckedStrings"},
		{"IdempotencyKey", &rawSchema{Type: str, MinLength: bound(1), MaxLength: bound(64)}, "differ from lengthCheckedStrings"},
		{"IdempotencyKey", &rawSchema{Type: str}, "has no length bounds"},
	} {
		if _, err := classify(tc.name, tc.def, &rootSchema{}, true); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("classify(%s) error = %v, want %q", tc.name, err, tc.want)
		}
	}
}

// TestMapFieldsNeedTheirRustMapType covers v1MapFields: every v2 map is an
// IndexMap and becomes a jsonvalue.IndexMap, which keeps the order of the
// wire; a v1 map keeps the Rust type the table names; and a v1 map field
// that is not listed fails generation, since the schema cannot tell a
// BTreeMap from an IndexMap.
func TestMapFieldsNeedTheirRustMapType(t *testing.T) {
	headers := func() *rawSchema {
		return &rawSchema{
			Type: json.RawMessage(`"object"`),
			Properties: map[string]*rawSchema{"headers": {
				Type:       json.RawMessage(`"object"`),
				Additional: json.RawMessage(`{"type": "string"}`),
			}},
		}
	}
	for _, tc := range []struct {
		name     string
		protocol int
		goType   string
		kind     string
		wantErr  string
	}{
		{"SetProviderRequest", 2, "jsonvalue.IndexMap[string]", "IndexMap", ""},
		{"SetProviderRequest", 1, "jsonvalue.IndexMap[string]", "IndexMap", ""},
		{"Unlisted", 2, "jsonvalue.IndexMap[string]", "IndexMap", ""},
		{"Unlisted", 1, "", "", "add its Rust map type to v1MapFields"},
	} {
		td, err := classify(tc.name, headers(), &rootSchema{}, tc.protocol >= 2)
		if err != nil {
			t.Fatal(err)
		}
		err = applyMapKinds(td, tc.protocol)
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("%s v%d: error = %v, want %q", tc.name, tc.protocol, err, tc.wantErr)
			}
			continue
		}
		if err != nil || td.Fields[0].GoType != tc.goType || td.Fields[0].MapKind != tc.kind {
			t.Errorf("%s v%d: field = %+v, %v; want %s (%s)", tc.name, tc.protocol, td.Fields[0], err, tc.goType, tc.kind)
		}
	}

	// A v1 map Rust keeps in a BTreeMap stays a Go map, written sorted.
	properties := &rawSchema{
		Type: json.RawMessage(`"object"`),
		Properties: map[string]*rawSchema{"properties": {
			Type:       json.RawMessage(`"object"`),
			Additional: json.RawMessage(`{"type": "string"}`),
		}},
	}
	td, err := classify("ElicitationSchema", properties, &rootSchema{}, false)
	if err == nil {
		err = applyMapKinds(td, 1)
	}
	if err != nil || td.Fields[0].GoType != "map[string]string" || td.Fields[0].MapKind != "BTreeMap" {
		t.Fatalf("ElicitationSchema.properties = %+v, %v; want a sorted map", td.Fields[0], err)
	}
}

// TestBoundedListsNeedTheRustCheck covers minItemsFields: the schema bounds
// lists Rust reads empty all the same, so a list with minItems fails
// generation unless the table says whether Rust enforces it, and only an
// enforced one is checked by the decoder.
func TestBoundedListsNeedTheRustCheck(t *testing.T) {
	one := 1
	list := func(prop string) *rawSchema {
		return &rawSchema{
			Type:     json.RawMessage(`"object"`),
			Required: []string{prop},
			Properties: map[string]*rawSchema{prop: {
				Type:     json.RawMessage(`"array"`),
				Items:    &rawSchema{Type: json.RawMessage(`"string"`)},
				MinItems: &one,
			}},
		}
	}
	for _, tc := range []struct {
		name, prop string
		minItems   string
		wantErr    string
	}{
		{"RequestPermissionRequest", "options", "at least one permission option", ""},
		{"PromptRequest", "prompt", "", ""},
		{"Unlisted", "items", "", "add whether Rust enforces it to minItemsFields"},
	} {
		def := list(tc.prop)
		td, err := classify(tc.name, def, &rootSchema{}, true)
		if err != nil {
			t.Fatal(err)
		}
		err = applyMinItems(td, def)
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("%s: error = %v, want %q", tc.name, err, tc.wantErr)
			}
			continue
		}
		if err != nil || td.Fields[0].MinItems != tc.minItems {
			t.Errorf("%s.%s: MinItems = %q, %v; want %q", tc.name, tc.prop, td.Fields[0].MinItems, err, tc.minItems)
		}
	}

	// An enforced bound on a list the decoders read leniently is not modeled.
	lenient := list("options")
	lenient.Properties["options"].SkipInvalidItems = true
	td, err := classify("RequestPermissionRequest", lenient, &rootSchema{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := applyMinItems(td, lenient); err == nil || !strings.Contains(err.Error(), "not a plain required list") {
		t.Fatalf("lenient list error = %v", err)
	}
}

// TestOpenVariantsNeedTheirRustMapType covers the open-variant tables: the
// Other type of every v2 union keeps its other fields in wire order, a v1
// union must be listed as sorted (a BTreeMap) or ordered (an IndexMap), and
// one that is listed nowhere fails generation.
func TestOpenVariantsNeedTheirRustMapType(t *testing.T) {
	open := func(name string) *typeDef {
		return &typeDef{Name: name, Kind: kindTaggedUnion, TagJSON: "type", Variants: []variant{{GoName: "Other", Open: true}}}
	}
	for _, tc := range []struct {
		name     string
		protocol int
		sorted   bool
		wantErr  string
	}{
		{"MultiSelectItemsLike", 2, false, ""},
		{"ElicitationPropertySchema", 1, true, ""},
		{"StateUpdate", 1, false, ""},
		{"Unlisted", 1, false, "v1SortedOpenVariants or v1OrderedOpenVariants"},
	} {
		td := open(tc.name)
		err := applyUnionRules(td, tc.protocol)
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("%s v%d: error = %v, want %q", tc.name, tc.protocol, err, tc.wantErr)
			}
			continue
		}
		if err != nil || td.SortedOpen != tc.sorted {
			t.Errorf("%s v%d: SortedOpen = %t, %v; want %t", tc.name, tc.protocol, td.SortedOpen, err, tc.sorted)
		}
	}
}
