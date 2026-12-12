package items

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestParityWithPython compares generated pixels with reference PNGs made by the original
// build_images.py. Opt-in: set ASSETGEN_PARITY_SRC (icon-generation/temp) and ASSETGEN_PARITY_REF.
func TestParityWithPython(t *testing.T) {
	srcDir, refDir := os.Getenv("ASSETGEN_PARITY_SRC"), os.Getenv("ASSETGEN_PARITY_REF")
	if srcDir == "" || refDir == "" {
		t.Skip("set ASSETGEN_PARITY_SRC and ASSETGEN_PARITY_REF")
	}
	refs, err := filepath.Glob(filepath.Join(refDir, "*.png"))
	if err != nil || len(refs) == 0 {
		t.Fatalf("no reference images in %s", refDir)
	}
	var images, mismatched, maxDiff, diffPixels, totalPixels int
	byKind := map[string]int{}
	for _, ref := range refs {
		// <game>__<stem>__flask.png | <game>__<stem>__gem_<color>_<disc>.png
		parts := strings.Split(strings.TrimSuffix(filepath.Base(ref), ".png"), "__")
		game, stem, kind := parts[0], parts[1], parts[2]
		data, err := os.ReadFile(filepath.Join(srcDir, game, stem+".webp"))
		if err != nil {
			t.Fatal(err)
		}
		src, err := decodeRGBA(data)
		if err != nil {
			t.Fatalf("%s: %v", stem, err)
		}
		var got *image.NRGBA
		if kind == "flask" {
			got = flaskImage(src, game)
		} else {
			f := strings.Split(strings.TrimPrefix(kind, "gem_"), "_")
			color, disc := f[0], strings.Join(f[1:], "_")
			if disc == "None" {
				disc = ""
			}
			var ok bool
			if got, ok = gemImage(src, color, disc); !ok {
				t.Fatalf("%s: unexpected skip", ref)
			}
		}
		want := readPNG(t, ref)
		images++
		if got.Bounds() != want.Bounds() {
			t.Fatalf("%s: bounds %v, want %v", ref, got.Bounds(), want.Bounds())
		}
		bad := false
		for i := 0; i < len(want.Pix); i += 4 {
			totalPixels++
			px := false
			for k := range 4 {
				d := int(got.Pix[i+k]) - int(want.Pix[i+k])
				if d < 0 {
					d = -d
				}
				if d > 0 {
					px, bad = true, true
					maxDiff = max(maxDiff, d)
				}
			}
			if px {
				diffPixels++
			}
		}
		if bad {
			mismatched++
			byKind[kind]++
			if os.Getenv("ASSETGEN_PARITY_VERBOSE") != "" && byKind[kind] <= 2 {
				for i := 0; i < len(want.Pix); i += 4 {
					if string(got.Pix[i:i+4]) != string(want.Pix[i:i+4]) {
						t.Logf("%s first diff at px %d: got %v want %v", filepath.Base(ref), i/4, got.Pix[i:i+4], want.Pix[i:i+4])
						break
					}
				}
			}
		}
	}
	summary := fmt.Sprintf("%d images, %d with differences; %d of %d pixels differ, max channel diff %d",
		images, mismatched, diffPixels, totalPixels, maxDiff)
	if mismatched > 0 {
		t.Errorf("%s; by kind: %v", summary, byKind)
	} else {
		t.Log(summary)
	}
}

func readPNG(t *testing.T, path string) *image.NRGBA {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if n, ok := img.(*image.NRGBA); ok {
		return n
	}
	t.Fatalf("%s: %T, want NRGBA", path, img)
	return nil
}
