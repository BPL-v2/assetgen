package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func load(t *testing.T, content string) (*Manifest, string, error) {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, DefaultFile)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Load(p)
	return m, dir, err
}

func TestLoadResolvesOutRelativeToManifest(t *testing.T) {
	m, dir, err := load(t, "version: v1.2.3\ntargets:\n  trees:\n    out: public/assets\n")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := m.Targets["trees"].Out, filepath.Join(dir, "public/assets"); got != want {
		t.Fatalf("Out = %q, want %q", got, want)
	}
	if m.Version != "v1.2.3" {
		t.Fatalf("Version = %q", m.Version)
	}
}

func TestLoadErrors(t *testing.T) {
	for name, content := range map[string]string{
		"no targets":    "targets: {}\n",
		"missing out":   "targets:\n  trees: {}\n",
		"unknown field": "targets:\n  trees:\n    out: x\n  bogus: 1\nextra: y\n",
	} {
		if _, _, err := load(t, content); err == nil {
			t.Errorf("%s: expected error", name)
		} else if !strings.Contains(err.Error(), DefaultFile) {
			t.Errorf("%s: error %q should name the file", name, err)
		}
	}
}

func TestLoadCollectsOptions(t *testing.T) {
	m, _, err := load(t, "targets:\n  poe-client:\n    out: client\n    spec: https://x/y.json\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Targets["poe-client"].Options["spec"]; got != "https://x/y.json" {
		t.Fatalf("spec option = %q", got)
	}
}
