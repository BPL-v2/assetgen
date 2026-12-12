// Package target is the registry of everything assetgen can generate.
package target

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/BPL-v2/assetgen/internal/fetch"
	"github.com/BPL-v2/assetgen/internal/items"
	"github.com/BPL-v2/assetgen/internal/poeclient"
	"github.com/BPL-v2/assetgen/internal/trees"
	"github.com/BPL-v2/assetgen/internal/uniquedata"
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
	// Current is the target's output directory as it is now (read-only; may not exist). Targets may
	// reuse files from it that they would otherwise download unchanged.
	Current string
}

// Target generates a set of files into an empty directory. The caller then mirrors the target's
// owned paths of that directory into the configured output. A target owns those paths completely:
// files there that it no longer produces are deleted by sync. The rest of the output directory is
// never touched, so several targets can share one (e.g. public/assets).
type Target struct {
	Name        string
	Description string
	// Owns lists the slash-separated subdirectories or files of the output that the target writes.
	// Empty means the whole output directory.
	Owns []string
	// Options are the settings a target accepts, from assets.yaml or as CLI flags.
	Options  []Option
	Generate func(env Env, dir string, opts map[string]string) error
}

// Option is one setting of a target. Generate always receives every option, defaults filled in.
type Option struct {
	Name    string
	Default string
	Usage   string
}

// ResolveOptions validates set against the target's options and fills in defaults.
func (t Target) ResolveOptions(set map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(t.Options))
	for _, o := range t.Options {
		out[o.Name] = o.Default
	}
	for k, v := range set {
		if _, ok := out[k]; !ok {
			var names []string
			for _, o := range t.Options {
				names = append(names, o.Name)
			}
			if len(names) == 0 {
				return nil, fmt.Errorf("target %s takes no options, got %q", t.Name, k)
			}
			return nil, fmt.Errorf("target %s has no option %q (options: %s)", t.Name, k, strings.Join(names, ", "))
		}
		out[k] = v
	}
	return out, nil
}

// Scopes returns the owned subdirectories, or [""] for the whole output directory.
func (t Target) Scopes() []string {
	if len(t.Owns) == 0 {
		return []string{""}
	}
	return t.Owns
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
		Owns:        trees.OwnedPaths,
		Generate: func(env Env, dir string, _ map[string]string) error {
			return trees.Generate(trees.Options{
				CacheDir: env.CacheDir + "/trees",
				OutDir:   dir,
				Download: !env.Offline,
				Workers:  env.Workers,
				Log:      env.Log,
			})
		},
	})
	register(Target{
		Name:        "poe-client",
		Description: "Go models for GGG's PoE API from the poe-openapi spec (oapi-codegen)",
		Owns:        []string{poeclient.File},
		Options: []Option{
			{Name: "spec", Default: poeclient.DefaultSpec, Usage: "OpenAPI spec URL or file"},
			{Name: "package", Default: "client", Usage: "Go package name"},
		},
		Generate: func(env Env, dir string, opts map[string]string) error {
			return poeclient.Generate(dir, poeclient.Options{
				Spec:     opts["spec"],
				Package:  opts["package"],
				CacheDir: env.CacheDir + "/poe-client",
				Offline:  env.Offline,
				Log:      env.Log,
			})
		},
	})

	register(Target{
		Name:        "items",
		Description: "item icons (uniques, basetypes, recoloured gems, stacked flasks) and basetypes.json from RePoE",
		Owns:        items.IconOwnedPaths,
		Generate: func(env Env, dir string, _ map[string]string) error {
			return items.GenerateIcons(dir, items.Options{
				Fetch:   env.http(),
				Workers: env.Workers,
				Log:     env.Log,
				Current: env.Current,
			})
		},
	})
	register(Target{
		Name:        "gems",
		Description: "gems.ts: colour, support and transfigured flags of every gem (PoE1 + PoE2) from RePoE",
		Owns:        []string{items.GemsFile},
		Generate: func(env Env, dir string, _ map[string]string) error {
			return items.GenerateGems(dir, items.Options{Fetch: env.http(), Log: env.Log})
		},
	})
	register(Target{
		Name:        "unique-data",
		Description: "PoE1 unique metadata: droppable uniques and tiers (poewiki), Foulborn mods (Path of Building)",
		Owns:        uniquedata.OwnedPaths,
		Generate: func(env Env, dir string, _ map[string]string) error {
			return uniquedata.Generate(dir, uniquedata.Options{Fetch: env.http(), Log: env.Log})
		},
	})
	register(Target{
		Name:        "alt-ascendancies",
		Description: "alt-ascendancies.ts: bloodline names from the current PoE1 passive tree",
		Owns:        []string{uniquedata.AscendanciesFile},
		Generate: func(env Env, dir string, _ map[string]string) error {
			return uniquedata.GenerateAltAscendancies(dir, env.http())
		},
	})
}

// http returns the shared download cache for targets that fetch plain URLs.
func (e Env) http() *fetch.Client { return fetch.New(e.CacheDir+"/http", e.Offline) }
