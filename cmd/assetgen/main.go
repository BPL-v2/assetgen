// Command assetgen generates the static assets that BPL repos consume (skill trees, item data, ...).
//
//	assetgen <target> --out DIR    generate one target into DIR
//	assetgen sync  [target...]     generate the targets in ./assets.yaml into their out dirs
//	assetgen check [target...]     like sync, but only report differences; exits 1 if any
//	assetgen list                  list available targets
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BPL-v2/assetgen/internal/manifest"
	"github.com/BPL-v2/assetgen/internal/mirror"
	"github.com/BPL-v2/assetgen/internal/target"
)

// errDrift makes check exit with 1 without printing an extra error line.
var errDrift = errors.New("generated assets are out of date")

func main() {
	if err := run(os.Args[1:]); err != nil {
		if !errors.Is(err, errDrift) {
			fmt.Fprintln(os.Stderr, "assetgen:", err)
		}
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `usage:
  assetgen <target> --out DIR [flags]   generate one target into DIR
  assetgen sync  [flags] [target...]    generate the targets listed in assets.yaml into their out dirs
  assetgen check [flags] [target...]    report out-of-date targets from assets.yaml; exit 1 if any
  assetgen list                         list available targets

Run "assetgen <command> -h" for flags.
`)
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		usage()
		return nil
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "list":
		for _, t := range target.All() {
			fmt.Printf("%-14s %s\n", t.Name, t.Description)
		}
		return nil
	case "sync", "check":
		return runManifest(cmd, rest)
	}
	t, ok := target.Get(cmd)
	if !ok {
		usage()
		return fmt.Errorf("unknown command or target %q", cmd)
	}
	return runTarget(t, rest)
}

type commonFlags struct {
	cache   string
	offline bool
	workers int
}

func addCommon(fs *flag.FlagSet) *commonFlags {
	c := &commonFlags{}
	fs.StringVar(&c.cache, "cache", defaultCacheDir(), "directory for downloaded upstream data (env ASSETGEN_CACHE)")
	fs.BoolVar(&c.offline, "offline", false, "do not download anything; generate from the cache only")
	fs.IntVar(&c.workers, "workers", 8, "parallel downloads")
	return c
}

func (c *commonFlags) env() target.Env {
	return target.Env{CacheDir: c.cache, Offline: c.offline, Workers: c.workers, Log: os.Stderr}
}

func defaultCacheDir() string {
	if d := os.Getenv("ASSETGEN_CACHE"); d != "" {
		return d
	}
	if d, err := os.UserCacheDir(); err == nil {
		return filepath.Join(d, "assetgen")
	}
	return ".assetgen-cache"
}

func runTarget(t target.Target, args []string) error {
	fs := flag.NewFlagSet(t.Name, flag.ExitOnError)
	out := fs.String("out", "", "output directory (required); stale files in the target's owned paths are deleted")
	c := addCommon(fs)
	optFlags := map[string]*string{}
	for _, o := range t.Options {
		optFlags[o.Name] = fs.String(o.Name, o.Default, o.Usage)
	}
	fs.Parse(args)
	if *out == "" || fs.NArg() > 0 {
		fs.Usage()
		return errors.New("--out is required")
	}
	set := map[string]string{}
	for name, v := range optFlags {
		set[name] = *v
	}
	_, err := generate(t, c.env(), *out, set, true)
	return err
}

func runManifest(cmd string, args []string) error {
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	config := fs.String("config", manifest.DefaultFile, "manifest file")
	c := addCommon(fs)
	fs.Parse(args)

	m, err := manifest.Load(*config)
	if err != nil {
		return err
	}
	names := fs.Args()
	if len(names) == 0 {
		names = m.Names()
	}

	apply := cmd == "sync"
	drift := false
	for _, name := range names {
		cfg, ok := m.Targets[name]
		if !ok {
			return fmt.Errorf("target %q is not in %s", name, *config)
		}
		t, ok := target.Get(name)
		if !ok {
			return fmt.Errorf("%s lists unknown target %q (this assetgen knows: %s)", *config, name, knownTargets())
		}
		changes, err := generate(t, c.env(), cfg.Out, cfg.Options, apply)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if len(changes) > 0 {
			drift = true
		}
	}
	if !apply && drift {
		fmt.Fprintln(os.Stderr, "run `assetgen sync` to update")
		return errDrift
	}
	return nil
}

// generate runs t into a temp dir, then mirrors it into out (apply) or only compares. It prints a
// summary and returns the changes.
func generate(t target.Target, env target.Env, out string, set map[string]string, apply bool) ([]mirror.Change, error) {
	opts, err := t.ResolveOptions(set)
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "assetgen-"+t.Name+"-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	fmt.Fprintf(env.Log, "== %s -> %s (owns %s)\n", t.Name, out, strings.Join(t.Scopes(), ", "))
	if err := t.Generate(env, tmp, opts); err != nil {
		return nil, err
	}
	var changes []mirror.Change
	if apply {
		changes, err = mirror.Apply(tmp, out, t.Scopes()...)
	} else {
		changes, err = mirror.Diff(tmp, out, t.Scopes()...)
	}
	if err != nil {
		return nil, err
	}
	report(t.Name, changes, apply)
	return changes, nil
}

func report(name string, changes []mirror.Change, applied bool) {
	if len(changes) == 0 {
		fmt.Printf("%s: up to date\n", name)
		return
	}
	verb := "out of date"
	if applied {
		verb = "updated"
	}
	fmt.Printf("%s: %s (%d files)\n", name, verb, len(changes))
	const maxShown = 50
	for i, c := range changes {
		if i == maxShown {
			fmt.Printf("  ... and %d more\n", len(changes)-maxShown)
			break
		}
		fmt.Printf("  %-8s %s\n", c.Kind, c.Path)
	}
}

func knownTargets() string {
	var names []string
	for _, t := range target.All() {
		names = append(names, t.Name)
	}
	return strings.Join(names, ", ")
}
