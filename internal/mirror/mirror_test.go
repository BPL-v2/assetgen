package mirror

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDiffAndApply(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, src, map[string]string{"same.json": "1", "changed.json": "new", "sub/added.svg": "a"})
	write(t, dst, map[string]string{"same.json": "1", "changed.json": "old", "gone/stale.svg": "x"})

	want := []Change{
		{"changed.json", Modified},
		{"gone/stale.svg", Removed},
		{"sub/added.svg", Added},
	}

	got, err := Diff(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Diff = %v, want %v", got, want)
	}

	if _, err := Apply(src, dst); err != nil {
		t.Fatal(err)
	}
	if got, _ := Diff(src, dst); len(got) != 0 {
		t.Fatalf("after Apply, Diff = %v, want none", got)
	}
	if _, err := os.Stat(filepath.Join(dst, "gone")); !os.IsNotExist(err) {
		t.Fatalf("empty dir of removed file should be deleted, stat err = %v", err)
	}
}

func TestDiffMissingDst(t *testing.T) {
	src := t.TempDir()
	write(t, src, map[string]string{"a": "1"})
	got, err := Diff(src, filepath.Join(t.TempDir(), "missing"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []Change{{"a", Added}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Diff = %v, want %v", got, want)
	}
}

func TestScopesLeaveOtherFilesAlone(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, src, map[string]string{"poe1/trees/a.svg": "new"})
	write(t, dst, map[string]string{
		"poe1/trees/a.svg":   "old",
		"poe1/trees/b.svg":   "stale",
		"poe1/items/x.json":  "not ours",
		"poe2/trees/c.svg":   "stale, scope missing in src",
		"app-logos/logo.svg": "not ours",
	})

	got, err := Apply(src, dst, "poe1/trees", "poe2/trees")
	if err != nil {
		t.Fatal(err)
	}
	want := []Change{
		{"poe1/trees/a.svg", Modified},
		{"poe1/trees/b.svg", Removed},
		{"poe2/trees/c.svg", Removed},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Apply = %v, want %v", got, want)
	}
	for _, keep := range []string{"poe1/items/x.json", "app-logos/logo.svg"} {
		if _, err := os.Stat(filepath.Join(dst, keep)); err != nil {
			t.Errorf("%s outside the scopes was touched: %v", keep, err)
		}
	}
}

func TestFileScope(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, src, map[string]string{"generated-types.go": "new"})
	write(t, dst, map[string]string{"generated-types.go": "old", "client.go": "hand-written"})

	got, err := Apply(src, dst, "generated-types.go")
	if err != nil {
		t.Fatal(err)
	}
	if want := []Change{{"generated-types.go", Modified}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Apply = %v, want %v", got, want)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "generated-types.go")); string(b) != "new" {
		t.Fatalf("generated file = %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "client.go")); string(b) != "hand-written" {
		t.Fatalf("file outside the scope changed: %q", b)
	}
}
