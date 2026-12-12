package uniquedata

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"

	"github.com/BPL-v2/assetgen/internal/fetch"
	"github.com/BPL-v2/assetgen/internal/pyjson"
)

const tiersPage = "https://www.poewiki.net/wiki/Guide:Analysis_of_unique_item_tiers"

// fetchUniqueTiers is fetch_unique_tiers.py: the latest tier of each unique from the wiki guide's
// tables (those whose first header is "Unique"). Uniques without an integer tier are left out.
func fetchUniqueTiers(c *fetch.Client) (*pyjson.Object, error) {
	page, err := c.Fresh(tiersPage)
	if err != nil {
		return nil, err
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(page))
	if err != nil {
		return nil, err
	}
	tables := doc.Find("table.sortable")
	if tables.Length() == 0 {
		tables = doc.Find("table")
	}

	// A Python dict: a repeated name keeps its first position and takes the last tier.
	results := pyjson.NewObject()
	tables.Each(func(_ int, table *goquery.Selection) {
		headers := table.Find("thead").First().Find("th")
		if table.Find("thead").Length() == 0 {
			headers = table.Find("tr").First().Find("th")
		}
		if headers.Length() == 0 || stripText(headers.First()) != "Unique" {
			return
		}
		tbody := table.Find("tbody").First()
		if tbody.Length() == 0 {
			return
		}
		tbody.Find("tr").Each(func(_ int, row *goquery.Selection) {
			cells := row.Find("td")
			n := cells.Length()
			if n < 2 {
				return
			}
			name := itemName(cells.First())
			tier := parseTier(cells.Eq(n - 1))
			if n >= 3 {
				// The second-to-last cell is the tier column when the last is notes.
				if tier = parseTier(cells.Eq(n - 2)); tier == nil {
					tier = parseTier(cells.Eq(n - 1))
				}
			}
			if name != "" {
				results.Set(name, tier)
			}
		})
	})

	out := pyjson.NewObject()
	for _, k := range results.Keys() {
		if v, _ := results.Get(k); v != nil {
			out.Set(k, v)
		}
	}
	return out, nil
}

// itemName is the first link's text, or the cell's text (BeautifulSoup get_text(strip=True)).
func itemName(cell *goquery.Selection) string {
	if a := cell.Find("a").First(); a.Length() > 0 {
		return stripText(a)
	}
	return stripText(cell)
}

// stripText is get_text(strip=True): every text node stripped, empty ones dropped, concatenated.
func stripText(s *goquery.Selection) string {
	var b strings.Builder
	for _, n := range s.Nodes {
		var walk func(*html.Node)
		walk = func(n *html.Node) {
			if n.Type == html.TextNode {
				b.WriteString(strings.TrimFunc(n.Data, unicode.IsSpace))
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
		}
		walk(n)
	}
	return b.String()
}

var supRe = regexp.MustCompile(`<sup>.*?</sup>`)

// parseTier is parse_tier_value on the cell's inner HTML: superscripts removed, then an integer.
func parseTier(cell *goquery.Selection) any {
	h, err := cell.Html()
	if err != nil {
		return nil
	}
	// BeautifulSoup kept characters like U+00A0 raw (and Python's strip() removes them); the Go
	// renderer writes entities, so unescape before trimming.
	h = strings.TrimFunc(html.UnescapeString(supRe.ReplaceAllString(h, "")), unicode.IsSpace)
	if h == "" || h == "—" {
		return nil
	}
	v, err := pyInt(h)
	if err != nil {
		return nil
	}
	return v
}

// pyInt parses like Python's int(str) for the inputs that occur: optional sign, digits, underscores
// between digits.
func pyInt(s string) (int, error) {
	if strings.HasPrefix(s, "_") || strings.HasSuffix(s, "_") || strings.Contains(s, "__") {
		return 0, strconv.ErrSyntax
	}
	return strconv.Atoi(strings.ReplaceAll(strings.TrimPrefix(s, "+"), "_", ""))
}
