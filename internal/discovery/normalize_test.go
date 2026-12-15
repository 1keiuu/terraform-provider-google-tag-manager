package discovery

import (
	"bytes"
	"testing"
)

func TestNormalizeIsIndependentOfKeyOrder(t *testing.T) {
	t.Parallel()
	a, err := Normalize([]byte(`{"b":{"y":1,"x":[2,1]},"a":"<&>","n":12345678901234567890.0}`))
	if err != nil {
		t.Fatal(err)
	}
	b, err := Normalize([]byte(`{"n":12345678901234567890.0, "a":"<&>", "b":{"x":[2,1],"y":1}}`))
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"a\": \"<&>\",\n  \"b\": {\n    \"x\": [\n      2,\n      1\n    ],\n    \"y\": 1\n  },\n  \"n\": 12345678901234567890.0\n}\n"
	if string(a) != want {
		t.Errorf("Normalize = %q, want %q", a, want)
	}
	if !bytes.Equal(a, b) {
		t.Errorf("Normalize depends on key order:\n%s\n%s", a, b)
	}
}

func TestNormalizeRejectsTrailingData(t *testing.T) {
	t.Parallel()
	if _, err := Normalize([]byte(`{} {}`)); err == nil {
		t.Error("Normalize accepted trailing data")
	}
}

// The embedded documents must be stored normalized, so that refreshing them
// produces a diff only when the API changes.
func TestEmbeddedDocumentsAreNormalized(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"v1.json", "v2.json"} {
		content, err := documents.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		normalized, err := Normalize(content)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !bytes.Equal(content, normalized) {
			t.Errorf("%s is not normalized; run make update-discovery", name)
		}
	}
}
