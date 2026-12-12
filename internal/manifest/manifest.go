// Package manifest reads a consumer repo's assets.yaml.
package manifest

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"gopkg.in/yaml.v3"
)

// DefaultFile is the manifest name looked up in the working directory.
const DefaultFile = "assets.yaml"

// Manifest lists the targets a repo consumes and where their output goes.
//
//	version: v0.2.0
//	targets:
//	  trees:
//	    out: public/assets
//	  poe-client:
//	    out: client
//	    spec: https://example.com/openapi.json   # a target option
type Manifest struct {
	// Version pins the assetgen release (image tag) the repo's sync workflow and script use.
	// assetgen itself does not read it.
	Version string                  `yaml:"version"`
	Targets map[string]TargetConfig `yaml:"targets"`
}

type TargetConfig struct {
	// Out is the output directory, relative to the manifest. The target only writes its owned paths.
	Out string `yaml:"out"`
	// Options holds every other key: target-specific settings, validated by the target.
	Options map[string]string `yaml:",inline"`
}

// Load reads the manifest at path and resolves every Out relative to the manifest's directory.
func Load(path string) (*Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m Manifest
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(m.Targets) == 0 {
		return nil, fmt.Errorf("%s: no targets", path)
	}
	base := filepath.Dir(path)
	for name, t := range m.Targets {
		if t.Out == "" {
			return nil, fmt.Errorf("%s: target %q has no out", path, name)
		}
		if !filepath.IsAbs(t.Out) {
			t.Out = filepath.Join(base, t.Out)
		}
		m.Targets[name] = t
	}
	return &m, nil
}

// Names returns the target names, sorted.
func (m *Manifest) Names() []string {
	names := make([]string, 0, len(m.Targets))
	for n := range m.Targets {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
