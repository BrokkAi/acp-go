package jsonvalue

import (
	"encoding/json"
	"reflect"
	"testing"
)

// An IndexMap keeps the order of the wire through a decode and an encode, a
// repeated key at its first position with its last value, as Rust's IndexMap
// read from a serde_json::Value does.
func TestIndexMapKeepsWireOrder(t *testing.T) {
	var m IndexMap[int]
	if err := json.Unmarshal([]byte(`{"zeta": 1, "alpha": 2, "zeta": 3, "mid": 4}`), &m); err != nil {
		t.Fatal(err)
	}
	if got, want := m.Keys(), []string{"zeta", "alpha", "mid"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("keys = %v, want %v", got, want)
	}
	if v, ok := m.Get("zeta"); !ok || v != 3 {
		t.Fatalf("zeta = %v, %v; want the last value", v, ok)
	}
	encoded, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"zeta":3,"alpha":2,"mid":4}`; string(encoded) != want {
		t.Fatalf("encoded %s, want %s", encoded, want)
	}
}

// Set and Delete are IndexMap::insert and shift_remove: an existing key keeps
// its place, a new key is appended, and removing a key leaves the others in
// order.
func TestIndexMapSetAndDeleteKeepOrder(t *testing.T) {
	var m IndexMap[string]
	m.Set("zeta", "z")
	m.Set("alpha", "a")
	m.Set("mid", "m")
	m.Set("zeta", "z2")
	if got, want := m.Keys(), []string{"zeta", "alpha", "mid"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("keys = %v, want %v", got, want)
	}
	if !m.Delete("zeta") || m.Delete("zeta") {
		t.Fatal("Delete reports whether the key was present")
	}
	if got, want := m.Keys(), []string{"alpha", "mid"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("keys after delete = %v, want %v", got, want)
	}
	// A key repeated by hand means its first position with its last value.
	repeated := IndexMap[string]{{Key: "b", Value: "1"}, {Key: "a", Value: "2"}, {Key: "b", Value: "3"}}
	if got, want := repeated.Merged(), (IndexMap[string]{{Key: "b", Value: "3"}, {Key: "a", Value: "2"}}); !reflect.DeepEqual(got, want) {
		t.Fatalf("merged = %v, want %v", got, want)
	}
	repeated.Set("b", "4")
	if got, want := repeated, (IndexMap[string]{{Key: "b", Value: "4"}, {Key: "a", Value: "2"}}); !reflect.DeepEqual(got, want) {
		t.Fatalf("after Set = %v, want %v", got, want)
	}
}

// nil is no map and the empty map is an empty object; only an object decodes.
func TestIndexMapNullAndNonObjects(t *testing.T) {
	for input, want := range map[string]string{"null": "null", "{}": "{}"} {
		var m IndexMap[int]
		if err := json.Unmarshal([]byte(input), &m); err != nil {
			t.Fatalf("%s: %v", input, err)
		}
		if encoded, _ := json.Marshal(m); string(encoded) != want {
			t.Fatalf("%s encoded as %s", input, encoded)
		}
	}
	for _, input := range []string{`[]`, `1`, `"s"`, `true`} {
		var m IndexMap[int]
		if err := json.Unmarshal([]byte(input), &m); err == nil {
			t.Fatalf("%s decoded as an IndexMap", input)
		}
	}
}
