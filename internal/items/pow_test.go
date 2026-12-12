package items

import (
	"bufio"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestPowKnownValues(t *testing.T) {
	for _, c := range []struct{ x, y, want float64 }{
		{0, 0.02, 0}, {1, 2.4, 1}, {0.25, 0.5, 0.5}, {2, 10, 1024}, {0.5, 3, 0.125},
	} {
		if got := pow(c.x, c.y); got != c.want {
			t.Errorf("pow(%v, %v) = %v, want %v", c.x, c.y, got, c.want)
		}
	}
}

// TestPowMatchesLibm compares with glibc pow results (x y pow(x,y) as hex floats, one per line).
// Opt-in: set ASSETGEN_POW_REF.
func TestPowMatchesLibm(t *testing.T) {
	path := os.Getenv("ASSETGEN_POW_REF")
	if path == "" {
		t.Skip("set ASSETGEN_POW_REF")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	var n, bad, goBad int
	for sc.Scan() {
		p := strings.Fields(sc.Text())
		x, _ := strconv.ParseFloat(p[0], 64)
		y, _ := strconv.ParseFloat(p[1], 64)
		want, _ := strconv.ParseFloat(p[2], 64)
		n++
		if got := pow(x, y); got != want {
			bad++
			if bad <= 3 {
				t.Logf("pow(%v, %v) = %v, want %v", x, y, got, want)
			}
		}
		if math.Pow(x, y) != want {
			goBad++
		}
	}
	t.Logf("%d values: %d differ from libm (math.Pow: %d differ)", n, bad, goBad)
	if bad > 0 {
		t.Fail()
	}
}
