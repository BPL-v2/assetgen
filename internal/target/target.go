// Package target is the registry of everything assetgen can generate.
package target

import (
	"io"
	"sort"

	"github.com/BPL-v2/assetgen/internal/trees"
)

// Env is shared by all targets of a run.
type Env struct {
	// CacheDir holds downloaded upstream data between runs. Each target uses its own subdirectory.
	CacheDir string
	// Offline skips all network access and generates from the cache only.
	Offline bool
	// Workers bounds parallel downloads.
	Workers int
	Log     io.Writer
}

// Target generates a set of files into an empty directory. The caller then mirrors that directory
// into the target's configured output, so a target owns its output directory completely: files
// there that the target no longer produces are deleted by sync.
type Target struct {
	Name        string
	Description string
	Generate    func(env Env, dir string) error
}

var registry = map[string]Target{}

func register(t Target) { registry[t.Name] = t }

// Get returns the target with the given name.
func Get(name string) (Target, bool) {
	t, ok := registry[name]
	return t, ok
}

// All returns every target, sorted by name.
func All() []Target {
	out := make([]Target, 0, len(registry))
	for _, t := range registry {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func init() {
	register(Target{
		Name:        "trees",
		Description: "passive/atlas tree SVGs and compact JSON (PoE1 + PoE2) from GGG's tree exports",
		Generate: func(env Env, dir string) error {
			return trees.Generate(trees.Options{
				CacheDir: env.CacheDir + "/trees",
				OutDir:   dir,
				Download: !env.Offline,
				Workers:  env.Workers,
				Log:      env.Log,
			})
		},
	})
}
