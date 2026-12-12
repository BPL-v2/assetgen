package items

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestEncodeParityWithPillow encodes reference PNGs and compares with Pillow's .webp of the same
// pixels. Opt-in: ASSETGEN_PARITY_REF (PNGs) and ASSETGEN_PARITY_ENC (Pillow webps).
func TestEncodeParityWithPillow(t *testing.T) {
	refDir, encDir := os.Getenv("ASSETGEN_PARITY_REF"), os.Getenv("ASSETGEN_PARITY_ENC")
	if refDir == "" || encDir == "" {
		t.Skip("set ASSETGEN_PARITY_REF and ASSETGEN_PARITY_ENC")
	}
	files, _ := filepath.Glob(filepath.Join(encDir, "*.webp"))
	same := 0
	for _, f := range files {
		want, _ := os.ReadFile(f)
		img := readPNG(t, filepath.Join(refDir, strings.TrimSuffix(filepath.Base(f), ".webp")+".png"))
		got, err := encodeWebP(img)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(got, want) {
			same++
		} else if len(files)-same <= 3 {
			t.Logf("%s: %d bytes, Pillow %d", filepath.Base(f), len(got), len(want))
		}
	}
	t.Logf("%d of %d byte-identical to Pillow", same, len(files))
	if same != len(files) {
		t.Fail()
	}
}
