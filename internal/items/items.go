// Package items generates item icons, basetype lists and gem data from RePoE
// (https://repoe-fork.github.io), ported from frontend/icon-generation/fetch_icons.py.
package items

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/BPL-v2/assetgen/internal/fetch"
	"github.com/BPL-v2/assetgen/internal/pyjson"
)

const repoe = "https://repoe-fork.github.io/"

type game struct {
	name string
	base string // RePoE base URL for the game's data and art
	gems string // skill gem index
}

var games = []game{
	{"poe1", repoe, repoe + "gems.min.json"},
	{"poe2", repoe + "poe2/", repoe + "poe2/skill_gems.min.json"},
}

// IconOwnedPaths are the paths under the output directory that GenerateIcons writes.
var IconOwnedPaths = func() []string {
	var p []string
	for _, g := range games {
		p = append(p, g.name+"/items/uniques", g.name+"/items/basetypes", g.name+"/items/basetypes.json")
	}
	return p
}()

type Options struct {
	Fetch   *fetch.Client
	Workers int
	Log     io.Writer
	// Current is the existing output directory. A plain icon already there is reused instead of
	// downloaded, as fetch_icons.py did (it skipped icons that existed), so only new icons and the
	// sources of generated ones are fetched. Icons there that RePoE no longer has are kept.
	Current string
}

type item struct {
	Name           string `json:"name"`
	Domain         string `json:"domain"`
	ItemClass      string `json:"item_class"`
	VisualIdentity struct {
		DDSFile string `json:"dds_file"`
	} `json:"visual_identity"`
}

// readItems decodes a RePoE item index, keeping its order (which decides name collisions).
func readItems(c *fetch.Client, url string) ([]item, error) {
	data, err := c.Fresh(url)
	if err != nil {
		return nil, err
	}
	fields, err := pyjson.Fields(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}
	items := make([]item, len(fields))
	for i, f := range fields {
		if err := json.Unmarshal(f.Value, &items[i]); err != nil {
			return nil, fmt.Errorf("%s: %s: %w", url, f.Key, err)
		}
	}
	return items, nil
}

// job is one output icon.
type job struct {
	kind  string // "copy", "flask" or "gem"
	url   string
	game  string
	color string // gem only
	disc  string // gem only
}

// GenerateIcons writes <game>/items/{uniques,basetypes}/<name>.webp and <game>/items/basetypes.json.
func GenerateIcons(dir string, opts Options) error {
	logw := opts.Log
	if logw == nil {
		logw = io.Discard
	}
	plan := map[string]job{} // output path -> job
	for _, g := range games {
		var gemsByBase map[string][]gemVariant
		if g.name == "poe1" { // only PoE1 gem icons are recoloured per variant
			var err error
			if gemsByBase, _, err = readGems(opts.Fetch, g); err != nil {
				return err
			}
		}
		bases, err := readItems(opts.Fetch, g.base+"/base_items.min.json")
		if err != nil {
			return err
		}
		uniques, err := readItems(opts.Fetch, g.base+"/uniques.min.json")
		if err != nil {
			return err
		}
		if err := writeBasetypes(filepath.Join(dir, g.name, "items", "basetypes.json"), bases); err != nil {
			return err
		}
		for _, u := range uniques {
			if !isExcluded(u.Name) {
				planItem(plan, u, g, path.Join(g.name, "items", "uniques"), nil)
			}
		}
		for _, b := range bases {
			if !isExcluded(b.Name) {
				planItem(plan, b, g, path.Join(g.name, "items", "basetypes"), gemsByBase)
			}
		}
	}
	if err := runPlan(dir, plan, opts, logw); err != nil {
		return err
	}
	return keepRemoved(dir, opts.Current, logw)
}

// keepRemoved carries forward icons that are in the current output but no longer generated: items
// GGG removed or renamed. fetch_icons.py never deleted icons, and pages for past events still
// show them.
func keepRemoved(dir, current string, logw io.Writer) error {
	if current == "" {
		return nil
	}
	kept := 0
	for _, g := range games {
		for _, sub := range []string{"uniques", "basetypes"} {
			rel := filepath.Join(g.name, "items", sub)
			entries, err := os.ReadDir(filepath.Join(current, rel))
			if os.IsNotExist(err) {
				continue
			} else if err != nil {
				return err
			}
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				dst := filepath.Join(dir, rel, e.Name())
				if _, err := os.Stat(dst); err == nil {
					continue
				}
				data, err := os.ReadFile(filepath.Join(current, rel, e.Name()))
				if err != nil {
					return err
				}
				if err := writeFile(dst, data); err != nil {
					return err
				}
				kept++
			}
		}
	}
	fmt.Fprintf(logw, "icons: kept %d no longer in RePoE\n", kept)
	return nil
}

// planItem decides what save_image in fetch_icons.py would write for it. The Python ran items in
// parallel, so when several items map to one icon file (e.g. a unique flask and its alternate-art
// variant) the winner was random. Here the first item in RePoE's index order wins, which is the
// original art.
func planItem(plan map[string]job, it item, g game, outDir string, gemsByBase map[string][]gemVariant) {
	name := it.Name
	url := g.base + pyQuote(strings.Replace(it.VisualIdentity.DDSFile, ".dds", "", 1)) + ".webp"
	if anomalousUniques[name] {
		parts := strings.Split(it.VisualIdentity.DDSFile, "/")
		name = strings.ReplaceAll(parts[len(parts)-1], ".dds", "")
	} else if gems, ok := gemsByBase[name]; ok && strings.Contains(it.ItemClass, "Gem") {
		// Only the gem item itself: fetch_icons.py matched by name alone, so weapons sharing a gem's
		// name (the "Energy Blade" swords) raced it for the icon in random thread order.
		for _, gem := range gems {
			disc := gem.discriminator
			if strings.Contains(gem.displayName, "Trarthus") {
				disc = "alt_z"
			}
			claim(plan, path.Join(outDir, encodeName(gem.displayName)+".webp"), job{"gem", url, g.name, gem.color, disc})
		}
		return
	}
	out := path.Join(outDir, encodeName(name)+".webp")
	if (it.Domain == "flask" && !strings.Contains(name, "Charm")) || it.ItemClass == "Flask" {
		claim(plan, out, job{kind: "flask", url: url, game: g.name})
		return
	}
	claim(plan, out, job{kind: "copy", url: url, game: g.name})
}

// claim assigns out to j unless an earlier item already has it.
func claim(plan map[string]job, out string, j job) {
	if _, taken := plan[out]; !taken {
		plan[out] = j
	}
}

// Uniques whose icon is named after their art file, not the item.
var anomalousUniques = map[string]bool{
	"Sekhema's Resolve": true, "Grand Spectrum": true, "Impresence": true, "Combat Focus": true,
	"Precursor's Emblem": true, "Doryani's Delusion": true, "The Beachhead": true,
}

func isExcluded(name string) bool {
	return strings.Contains(name, "[DNT") || strings.Contains(name, "DO NOT USE") || strings.Contains(name, "UNUSED")
}

// encodeName is fetch_icons.py's encode(): the icon file name for an item name.
func encodeName(s string) string {
	s = strings.ReplaceAll(s, " ", "_")
	for _, c := range []string{"%", ",", "'", `"`, ":"} {
		s = strings.ReplaceAll(s, c, "")
	}
	return s
}

// pyQuote is urllib.parse.quote(s) (safe="/").
func pyQuote(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("_.-~/", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// writeBasetypes writes every real basetype name, longest first (Python's stable sort by length).
func writeBasetypes(file string, bases []item) error {
	var names []string
	for _, b := range bases {
		if b.Domain != "undefined" && !strings.Contains(b.Name, "DO NOT USE") && !strings.Contains(b.Name, "UNUSED") {
			names = append(names, b.Name)
		}
	}
	sort.SliceStable(names, func(i, j int) bool {
		return utf8.RuneCountInString(names[i]) > utf8.RuneCountInString(names[j])
	})
	data, err := pyjson.Marshal(names, pyjson.Options{EnsureASCII: true, Compact: true})
	if err != nil {
		return err
	}
	return writeFile(file, data)
}

func writeFile(file string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, data, 0o644)
}

// runPlan downloads (or reads from the cache) and writes every planned icon. A missing upstream
// icon (404) or one the Python generator couldn't process is skipped, as it was there; any other
// download failure aborts, so an outage can never make sync delete committed icons.
func runPlan(dir string, plan map[string]job, opts Options, logw io.Writer) error {
	outs := make([]string, 0, len(plan))
	for out := range plan {
		outs = append(outs, out)
	}
	sort.Strings(outs)
	fmt.Fprintf(logw, "%d icons\n", len(outs))

	var (
		next, done, missing, skipped atomic.Int64
		wg                           sync.WaitGroup
		mu                           sync.Mutex
		firstErr                     error
	)
	for range max(opts.Workers, 1) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1)) - 1
				if i >= len(outs) {
					return
				}
				mu.Lock()
				failed := firstErr != nil
				mu.Unlock()
				if failed {
					return
				}
				out := outs[i]
				err := runJob(dir, opts.Current, out, plan[out], opts.Fetch)
				switch {
				case errors.Is(err, fetch.ErrNotFound):
					missing.Add(1)
				case errors.Is(err, errSkip):
					skipped.Add(1)
				case err != nil:
					mu.Lock()
					if firstErr == nil {
						firstErr = fmt.Errorf("%s: %w", out, err)
					}
					mu.Unlock()
				}
				if n := done.Add(1); n%2000 == 0 {
					fmt.Fprintf(logw, "  %d/%d\n", n, len(outs))
				}
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	fmt.Fprintf(logw, "icons: %d written, %d missing upstream, %d skipped (unprocessable source)\n",
		int64(len(outs))-missing.Load()-skipped.Load(), missing.Load(), skipped.Load())
	return nil
}

var errSkip = errors.New("skipped")

func runJob(dir, current, rel string, j job, c *fetch.Client) error {
	out := filepath.Join(dir, filepath.FromSlash(rel))
	if j.kind == "copy" && current != "" {
		if data, err := os.ReadFile(filepath.Join(current, filepath.FromSlash(rel))); err == nil {
			return writeFile(out, data)
		}
	}
	data, err := c.Immutable(j.url)
	if err != nil {
		return err
	}
	if j.kind == "copy" {
		return writeFile(out, data)
	}
	src, err := decodeRGBA(data)
	if err != nil {
		return errSkip // Pillow couldn't composite it either
	}
	var img = flaskImage(src, j.game)
	if j.kind == "gem" {
		var ok bool
		if img, ok = gemImage(src, j.color, j.disc); !ok {
			return errSkip
		}
	}
	enc, err := encodeWebP(img)
	if err != nil {
		return err
	}
	return writeFile(out, enc)
}
