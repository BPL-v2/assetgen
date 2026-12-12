// Package uniquedata generates unique item metadata from poewiki.net and Path of Building, ported
// from frontend/icon-generation/fetch_wiki_data.py, fetch_unique_tiers.py and fetch_foulborn_data.py.
package uniquedata

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BPL-v2/assetgen/internal/fetch"
	"github.com/BPL-v2/assetgen/internal/pyjson"
)

// Output files, relative to the output directory.
const (
	UniquesFile  = "poe1/items/uniques.json"
	TiersFile    = "poe1/items/unique_tiers.json"
	FoulbornFile = "poe1/items/foulborn_uniques.json"
)

var OwnedPaths = []string{UniquesFile, TiersFile, FoulbornFile}

type Options struct {
	Fetch *fetch.Client
	Log   io.Writer
}

func Generate(dir string, opts Options) error {
	logw := opts.Log
	if logw == nil {
		logw = io.Discard
	}
	uniques, err := fetchUniques(opts.Fetch)
	if err != nil {
		return fmt.Errorf("wiki uniques: %w", err)
	}
	if err := writeJSON(dir, UniquesFile, uniques, pyjson.Options{EnsureASCII: true, Compact: true, SortKeys: true}); err != nil {
		return err
	}
	fmt.Fprintf(logw, "uniques: %d\n", len(uniques))

	tiers, err := fetchUniqueTiers(opts.Fetch)
	if err != nil {
		return fmt.Errorf("unique tiers: %w", err)
	}
	if err := writeJSON(dir, TiersFile, tiers, pyjson.Options{Compact: true}); err != nil {
		return err
	}
	fmt.Fprintf(logw, "unique tiers: %d\n", tiers.Len())

	foulborn, skipped, err := fetchFoulborn(opts.Fetch, uniques)
	if err != nil {
		return fmt.Errorf("foulborn uniques: %w", err)
	}
	if err := writeJSON(dir, FoulbornFile, foulborn, pyjson.Options{EnsureASCII: true, Compact: true}); err != nil {
		return err
	}
	fmt.Fprintf(logw, "foulborn uniques: %d (%d skipped, base unique not found)\n", len(foulborn), skipped)
	return nil
}

func writeJSON(dir, file string, v any, o pyjson.Options) error {
	data, err := pyjson.Marshal(v, o)
	if err != nil {
		return err
	}
	p := filepath.Join(dir, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}

const wikiAPI = "https://www.poewiki.net/w/api.php?action=cargoquery"

// cargoQuery pages through a cargo query, 500 rows at a time. where and joinOn must already be
// URL-encoded, as in the Python (which concatenated them into the URL verbatim).
func cargoQuery(c *fetch.Client, tables, fields []string, where, joinOn string) ([]map[string]any, error) {
	var rows []map[string]any
	for offset := 0; ; offset += 500 {
		url := wikiAPI + "&tables=" + strings.Join(tables, ",") + "&fields=" + strings.Join(fields, ",")
		if where != "" {
			url += "&where=" + where
		}
		if joinOn != "" {
			url += "&join_on=" + joinOn
		}
		url += fmt.Sprintf("&limit=500&offset=%d&format=json", offset)
		data, err := c.Fresh(url)
		if err != nil {
			return nil, err
		}
		var resp struct {
			CargoQuery []struct {
				Title map[string]any `json:"title"`
			} `json:"cargoquery"`
		}
		if err := json.Unmarshal(data, &resp); err != nil {
			return nil, fmt.Errorf("%s: %w", url, err)
		}
		for _, r := range resp.CargoQuery {
			rows = append(rows, mapRow(r.Title))
		}
		if len(resp.CargoQuery) < 500 {
			return rows, nil
		}
	}
}

// mapRow is map_item/parameter_mapping for the fields the generator uses.
func mapRow(row map[string]any) map[string]any {
	out := make(map[string]any, len(row))
	for k, v := range row {
		key := strings.ReplaceAll(k, " ", "_")
		s, isStr := v.(string)
		switch key {
		case "is_drop_restricted", "drop_enabled":
			out[key] = s == "1"
		default:
			if isStr {
				out[key] = html.UnescapeString(s)
			} else {
				out[key] = v
			}
		}
	}
	return out
}

// fetchUniques is fetch_unique_items: droppable non-map uniques with their base item.
func fetchUniques(c *fetch.Client) (map[string]any, error) {
	rows, err := cargoQuery(c, []string{"items"},
		[]string{"name", "class_id", "base_item", "is_drop_restricted", "tags", "drop_text", "drop_enabled",
			"drop_monsters", "drop_areas", "explicit_stat_text", "acquisition_tags", "inventory_icon"},
		"rarity=%22Unique%22", "")
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, r := range rows {
		if r["drop_enabled"] != true || r["class_id"] == "Map" {
			continue
		}
		name, _ := r["name"].(string)
		out[name] = map[string]any{"base_item": r["base_item"], "is_drop_restricted": r["is_drop_restricted"]}
	}
	return out, nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
