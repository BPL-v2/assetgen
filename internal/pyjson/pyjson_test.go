package pyjson

import "testing"

func TestMarshalMatchesPython(t *testing.T) {
	obj := NewObject().Set("b", 1).Set("a", []any{"Maelström", true, nil}).Set("b", 2)
	for _, c := range []struct {
		opts Options
		want string // from Python's json.dumps with the same arguments
	}{
		{Options{EnsureASCII: true, Compact: true}, `{"b":2,"a":["Maelstr\u00f6m",true,null]}`},
		{Options{Compact: true}, `{"b":2,"a":["Maelström",true,null]}`},
		{Options{EnsureASCII: true, Compact: true, SortKeys: true}, `{"a":["Maelstr\u00f6m",true,null],"b":2}`},
		{Options{EnsureASCII: true}, `{"b": 2, "a": ["Maelstr\u00f6m", true, null]}`},
		{Options{EnsureASCII: true, Indent: 2}, "{\n  \"b\": 2,\n  \"a\": [\n    \"Maelstr\\u00f6m\",\n    true,\n    null\n  ]\n}"},
	} {
		got, err := Marshal(obj, c.opts)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != c.want {
			t.Errorf("%+v:\n got %s\nwant %s", c.opts, got, c.want)
		}
	}
}

func TestEscapes(t *testing.T) {
	got, _ := Marshal("\"\\\n\t\x01\u007f😀<&>", Options{EnsureASCII: true})
	if want := `"\"\\\n\t\u0001\u007f\ud83d\ude00<&>"`; string(got) != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestFieldsKeepsOrder(t *testing.T) {
	fields, err := Fields([]byte(`{"z": 1, "a": {"x": 2}, "z": 3}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(fields) != 2 || fields[0].Key != "z" || string(fields[0].Value) != "3" || fields[1].Key != "a" {
		t.Fatalf("fields = %+v", fields)
	}
}
