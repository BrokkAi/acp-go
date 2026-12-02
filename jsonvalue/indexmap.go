package jsonvalue

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"

	"github.com/BrokkAi/acp-go/internal/serdewire"
)

// IndexMap is a JSON object whose values have one type, with its members in
// order, as the Rust schema crate's IndexMap<String, V> holds one (schema
// crate 1.20 and later): decoding keeps the order of the wire, and encoding
// writes the members in the order they are held. nil is no map; IndexMap[V]{}
// is the empty object.
//
// The generated schema packages hold the maps Rust holds as an IndexMap this
// way: an elicitation form's properties and its accepted content in draft v2,
// the headers of an unstable provider, and the other fields of a custom stop
// reason.
//
// An IndexMap built in Go may repeat a key; it then means what the same
// members mean on the wire: the key at its first position with its last
// value, as Get reads it and encoding writes it. Decoding never repeats a
// key.
//
// An IndexMap is a slice, so copies share their entries. Clone one with
// slices.Clone before changing a copy that other code still reads.
type IndexMap[V any] []Entry[V]

// Entry is one member of an IndexMap.
type Entry[V any] struct {
	Key   string
	Value V
}

// Get returns the value of the member named key, the last one if the key
// repeats.
func (m IndexMap[V]) Get(key string) (V, bool) {
	for i := len(m) - 1; i >= 0; i-- {
		if m[i].Key == key {
			return m[i].Value, true
		}
	}
	var zero V
	return zero, false
}

// Set sets the member named key as IndexMap::insert does: an existing member
// keeps its position and takes value, and a new one is appended. A repeated
// key is left once, at its first position.
func (m *IndexMap[V]) Set(key string, value V) {
	for i, entry := range *m {
		if entry.Key == key {
			(*m)[i].Value = value
			tail := slices.DeleteFunc((*m)[i+1:], func(e Entry[V]) bool { return e.Key == key })
			*m = (*m)[:i+1+len(tail)]
			return
		}
	}
	if *m == nil {
		*m = IndexMap[V]{}
	}
	*m = append(*m, Entry[V]{Key: key, Value: value})
}

// Delete removes the member named key and keeps the order of the others, as
// IndexMap::shift_remove does. It reports whether key was present.
func (m *IndexMap[V]) Delete(key string) bool {
	n := len(*m)
	*m = slices.DeleteFunc(*m, func(e Entry[V]) bool { return e.Key == key })
	return len(*m) != n
}

// Keys returns the keys in order, each once.
func (m IndexMap[V]) Keys() []string {
	m = m.Merged()
	keys := make([]string, len(m))
	for i, entry := range m {
		keys[i] = entry.Key
	}
	return keys
}

// Merged returns the members as the wire reads them: each key once, at its
// first position, with its last value. It returns m itself when no key
// repeats, as in every decoded IndexMap.
func (m IndexMap[V]) Merged() IndexMap[V] {
	repeats := false
	if len(m) <= 16 {
	scan:
		for i := 1; i < len(m); i++ {
			for j := 0; j < i; j++ {
				if m[i].Key == m[j].Key {
					repeats = true
					break scan
				}
			}
		}
		if !repeats {
			return m
		}
	}
	index := make(map[string]int, len(m))
	out := make(IndexMap[V], 0, len(m))
	for _, entry := range m {
		if i, ok := index[entry.Key]; ok {
			out[i].Value = entry.Value
			repeats = true
			continue
		}
		index[entry.Key] = len(out)
		out = append(out, entry)
	}
	if !repeats {
		return m
	}
	return out
}

// MarshalJSON writes m as a JSON object with its members in order, each value
// as encoding/json writes it. nil writes null. The generated schema types
// write their own maps, with the values encoded as the Rust schema crate
// encodes them.
func (m IndexMap[V]) MarshalJSON() ([]byte, error) {
	if m == nil {
		return []byte("null"), nil
	}
	b := []byte{'{'}
	for i, entry := range m.Merged() {
		if i > 0 {
			b = append(b, ',')
		}
		b = serdewire.AppendString(b, entry.Key)
		b = append(b, ':')
		value, err := json.Marshal(entry.Value)
		if err != nil {
			return nil, err
		}
		b = append(b, value...)
	}
	return append(b, '}'), nil
}

// UnmarshalJSON reads a JSON object with its members in wire order, a
// repeated key once at its first position with its last value, each value as
// encoding/json reads it. null reads as nil, and any other value fails. The
// generated schema types read their own maps, with serde's errors.
func (m *IndexMap[V]) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if tok == nil {
		*m = nil
		return nil
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return errors.New("jsonvalue: an IndexMap decodes from a JSON object")
	}
	out := IndexMap[V]{}
	index := map[string]int{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := tok.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return err
		}
		var value V
		if err := json.Unmarshal(raw, &value); err != nil {
			return err
		}
		if i, ok := index[key]; ok {
			out[i].Value = value
			continue
		}
		index[key] = len(out)
		out = append(out, Entry[V]{Key: key, Value: value})
	}
	*m = out
	return nil
}
