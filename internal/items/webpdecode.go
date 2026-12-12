package items

// Decoding that reproduces Pillow's: Pillow decodes every WebP through libwebp's WebPAnimDecoder
// into non-premultiplied RGBA. For lossy images that means libwebp's "fancy" chroma upsampling and
// its fixed-point YUV->RGB conversion, which differ from Go's image/color conversion. We take
// libwebp's own YUV and alpha planes (gen2brain/webp decodes still images to YUVA) and port the
// upsampler (libwebp v1.6.0 src/dsp/upsampling.c, src/dsp/yuv.h, src/dec/io_dec.c EmitFancyRGB).
// Lossless images are decoded exactly by golang.org/x/image/webp.

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"

	"github.com/gen2brain/webp"
	xwebp "golang.org/x/image/webp"
)

// webpIsLossless reports whether the image's bitstream is VP8L.
func webpIsLossless(data []byte) bool {
	for p := 12; p+8 <= len(data); {
		id := string(data[p : p+4])
		size := int(binary.LittleEndian.Uint32(data[p+4 : p+8]))
		switch id {
		case "VP8L":
			return true
		case "VP8 ":
			return false
		}
		p += 8 + size + size&1 // chunks are padded to even sizes
	}
	return false
}

func decodeWebP(data []byte) (*image.NRGBA, error) {
	if webpIsLossless(data) {
		img, err := xwebp.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		n, ok := img.(*image.NRGBA)
		if !ok {
			return nil, fmt.Errorf("lossless webp decoded as %T", img)
		}
		return n, nil
	}
	img, err := webp.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	yuva, ok := img.(*image.NYCbCrA)
	if !ok || yuva.SubsampleRatio != image.YCbCrSubsampleRatio420 {
		return nil, fmt.Errorf("lossy webp decoded as %T, want 4:2:0 *image.NYCbCrA", img)
	}
	return fancyRGBA(yuva), nil
}

// fancyRGBA converts like libwebp's EmitFancyRGB + EmitAlphaRGB for MODE_RGBA, over the whole image.
func fancyRGBA(m *image.NYCbCrA) *image.NRGBA {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	y := func(r int) []byte { return m.Y[r*m.YStride:] }
	u := func(r int) []byte { return m.Cb[r*m.CStride:] }
	v := func(r int) []byte { return m.Cr[r*m.CStride:] }
	dst := func(r int) []byte { return out.Pix[r*out.Stride:] }

	// The first row mirrors the chroma at the boundary.
	upsampleLinePair(y(0), nil, u(0), v(0), u(0), v(0), dst(0), nil, w)
	// Then pairs of rows (r, r+1) between chroma rows (r-1)/2 and (r+1)/2.
	for r := 1; r+1 < h; r += 2 {
		upsampleLinePair(y(r), y(r+1), u((r-1)/2), v((r-1)/2), u((r+1)/2), v((r+1)/2), dst(r), dst(r+1), w)
	}
	// An even-height image has one row left.
	if h%2 == 0 {
		last, c := h-1, (h-1)/2
		upsampleLinePair(y(last), nil, u(c), v(c), u(c), v(c), dst(last), nil, w)
	}
	for r := range h {
		a, d := m.A[r*m.AStride:], dst(r)
		for x := range w {
			d[4*x+3] = a[x]
		}
	}
	return out
}

// upsampleLinePair is libwebp's UPSAMPLE_FUNC(UpsampleRgbaLinePair_C, VP8YuvToRgba, 4).
func upsampleLinePair(topY, bottomY, topU, topV, curU, curV, topDst, bottomDst []byte, n int) {
	loadUV := func(u, v byte) uint32 { return uint32(u) | uint32(v)<<16 }
	put := func(yv byte, uv uint32, dst []byte) {
		yuvToRGB(int(yv), int(uv&0xff), int(uv>>16), dst)
	}
	lastPixelPair := (n - 1) >> 1
	tlUV := loadUV(topU[0], topV[0])
	lUV := loadUV(curU[0], curV[0])
	put(topY[0], (3*tlUV+lUV+0x00020002)>>2, topDst)
	if bottomY != nil {
		put(bottomY[0], (3*lUV+tlUV+0x00020002)>>2, bottomDst)
	}
	for x := 1; x <= lastPixelPair; x++ {
		tUV := loadUV(topU[x], topV[x])
		uv := loadUV(curU[x], curV[x])
		avg := tlUV + tUV + lUV + uv + 0x00080008
		diag12 := (avg + 2*(tUV+lUV)) >> 3
		diag03 := (avg + 2*(tlUV+uv)) >> 3
		put(topY[2*x-1], (diag12+tlUV)>>1, topDst[(2*x-1)*4:])
		put(topY[2*x], (diag03+tUV)>>1, topDst[2*x*4:])
		if bottomY != nil {
			put(bottomY[2*x-1], (diag03+lUV)>>1, bottomDst[(2*x-1)*4:])
			put(bottomY[2*x], (diag12+uv)>>1, bottomDst[2*x*4:])
		}
		tlUV, lUV = tUV, uv
	}
	if n&1 == 0 {
		put(topY[n-1], (3*tlUV+lUV+0x00020002)>>2, topDst[(n-1)*4:])
		if bottomY != nil {
			put(bottomY[n-1], (3*lUV+tlUV+0x00020002)>>2, bottomDst[(n-1)*4:])
		}
	}
}

// yuvToRGB is libwebp's VP8YuvToRgb (14-bit fixed point, src/dsp/yuv.h).
func yuvToRGB(y, u, v int, dst []byte) {
	multHi := func(v, coeff int) int { return (v * coeff) >> 8 }
	clip8 := func(v int) byte {
		const fix2, mask2 = 6, (256 << 6) - 1
		if v&^mask2 == 0 {
			return byte(v >> fix2)
		}
		if v < 0 {
			return 0
		}
		return 255
	}
	dst[0] = clip8(multHi(y, 19077) + multHi(v, 26149) - 14234)
	dst[1] = clip8(multHi(y, 19077) - multHi(u, 6419) - multHi(v, 13320) + 8708)
	dst[2] = clip8(multHi(y, 19077) + multHi(u, 33050) - 17685)
}
