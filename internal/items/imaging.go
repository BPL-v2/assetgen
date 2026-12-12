package items

// Image processing ported from frontend/icon-generation/build_images.py (Pillow + numpy +
// matplotlib). Every step reproduces that code's arithmetic, including its quirks, so the pixels
// come out identical: Pillow's integer alpha_composite, matplotlib's HSV conversion and numpy's
// float64 maths with truncating uint8 conversion.

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"math"

	"github.com/gen2brain/webp"
)

//go:embed sparklebackground.png
var sparklePNG []byte

// errNoAlpha marks source images that Pillow opens as RGB. alpha_composite rejects those, so the
// Python generator skipped them; so do we.
var errNoAlpha = errors.New("image has no alpha channel")

// decodeRGBA decodes a WebP to the pixels Pillow gets (see webpdecode.go).
func decodeRGBA(data []byte) (*image.NRGBA, error) {
	if !webpHasAlpha(data) {
		return nil, errNoAlpha
	}
	return decodeWebP(data)
}

// webpHasAlpha mirrors libwebp's WebPGetFeatures().has_alpha, which decides Pillow's RGB/RGBA mode.
func webpHasAlpha(data []byte) bool {
	if len(data) < 21 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return false
	}
	chunk, payload := string(data[12:16]), data[20:]
	switch chunk {
	case "VP8X":
		return payload[0]&0x10 != 0
	case "VP8L":
		if len(payload) < 5 {
			return false
		}
		return (binary.LittleEndian.Uint32(payload[1:5])>>28)&1 == 1
	}
	return false
}

// encodeWebP matches Pillow's Image.save(".webp") defaults: lossy, quality 80, method 4 (alpha
// quality 100 is libwebp's default either way).
func encodeWebP(img image.Image) ([]byte, error) {
	var b bytes.Buffer
	err := webp.Encode(&b, img, webp.Options{Quality: 80, Method: 4})
	return b.Bytes(), err
}

// crop is Pillow's Image.crop: pixels outside the source come out as transparent black.
func crop(src *image.NRGBA, x0, y0, x1, y1 int) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, x1-x0, y1-y0))
	draw.Draw(out, out.Bounds(), src, image.Pt(x0, y0), draw.Src)
	return out
}

// alphaComposite is Pillow's Image.alpha_composite(dst, src) (libImaging/AlphaComposite.c):
// src over dst in 8-bit integer maths with 7 extra bits of precision and rounded divisions.
func alphaComposite(dst, src *image.NRGBA) *image.NRGBA {
	const precisionBits = 7
	shiftForDiv255 := func(a uint32) uint32 { return ((a >> 8) + a) >> 8 }

	out := image.NewNRGBA(dst.Bounds())
	for i := 0; i < len(dst.Pix); i += 4 {
		d, s, o := dst.Pix[i:i+4], src.Pix[i:i+4], out.Pix[i:i+4]
		if s[3] == 0 {
			copy(o, d)
			continue
		}
		sa, da := uint32(s[3]), uint32(d[3])
		blend := da * (255 - sa)
		outa255 := sa*255 + blend
		coef1 := sa * 255 * 255 * (1 << precisionBits) / outa255
		coef2 := 255*(1<<precisionBits) - coef1
		for c := range 3 {
			tmp := uint32(s[c])*coef1 + uint32(d[c])*coef2
			o[c] = uint8(shiftForDiv255(tmp+(0x80<<precisionBits)) >> precisionBits)
		}
		o[3] = uint8(shiftForDiv255(outa255 + 0x80))
	}
	return out
}

// flaskImage stacks the flask sprite's three layers: bottom, then middle, then top.
func flaskImage(src *image.NRGBA, game string) *image.NRGBA {
	w, h := 78, 156
	if game != "poe1" {
		w, h = 105, 212
	}
	top := crop(src, 0, 0, w, h)
	middle := crop(src, w, 0, 2*w, h)
	bottom := crop(src, 2*w, 0, 3*w, h)
	return alphaComposite(alphaComposite(bottom, middle), top)
}

// gemImage recolours the gem base for transfigured variants and puts the adornment on top.
// ok is false when the Python generator would have failed on this gem (an unknown shade).
func gemImage(src *image.NRGBA, color, discriminator string) (img *image.NRGBA, ok bool) {
	adorn := crop(src, 0, 0, 78, 78)
	base := crop(src, 2*78, 0, 3*78, 78)
	shifted, ok := shiftBase(base, color, discriminator)
	if !ok {
		return nil, false
	}
	if discriminator == "alt_z" {
		sparkles, err := png.Decode(bytes.NewReader(sparklePNG))
		if err != nil {
			panic(err) // embedded asset
		}
		shifted = alphaComposite(sparkles.(*image.NRGBA), shifted)
	}
	return alphaComposite(shifted, adorn), true
}

var colorToAttribute = map[string]string{"g": "dex", "b": "int", "r": "str"}

type shade struct{ hue, sat, val, lum float64 }

// shadeLUT holds the game's gem shader constants, little-endian float32s as in build_images.py.
var shadeLUT = map[[2]string]shade{
	{"str", "alt_x"}: shadeFromHex("60E550BD6F1283BD4E62903E08AC1C3F"),
	{"str", "alt_y"}: shadeFromHex("60E550BEB6F37D3E3333B3BEBA494C3F"),
	{"dex", "alt_x"}: shadeFromHex("9A9919BEF4FD54BDD1225B3EF0A7463F"),
	{"dex", "alt_y"}: shadeFromHex("B81E853E0AD7A33D190416BF23DB393F"),
	{"int", "alt_x"}: shadeFromHex("AE47E1BDAE4761BE0AD723BD0000803F"),
	{"int", "alt_y"}: shadeFromHex("8FC2753D0AD7233D0AD7A3BD0000803F"),
}

func shadeFromHex(h string) shade {
	var b [16]byte
	for i := range b {
		var v byte
		for _, c := range h[2*i : 2*i+2] {
			v <<= 4
			switch {
			case c >= '0' && c <= '9':
				v |= byte(c - '0')
			default:
				v |= byte(c-'A') + 10
			}
		}
		b[i] = v
	}
	f := func(i int) float64 { return float64(math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))) }
	return shade{f(0), f(1), f(2), f(3)}
}

func shiftBase(base *image.NRGBA, color, discriminator string) (*image.NRGBA, bool) {
	attr, known := colorToAttribute[color]
	if discriminator == "" || discriminator == "alt_z" || !known {
		return base, true
	}
	c, ok := shadeLUT[[2]string{attr, discriminator}]
	if !ok {
		return nil, false // KeyError in Python: the gem was skipped
	}

	out := image.NewNRGBA(base.Bounds())
	for i := 0; i < len(base.Pix); i += 4 {
		var lin [4]float64
		for k := range 4 {
			lin[k] = srgbToLinearLUT[base.Pix[i+k]]
		}
		r, g, b := lin[0], lin[1], lin[2]

		// 0.2999 (sic) as in the original.
		lumInfluence := pow(r*0.2999+g*0.587+b*0.114, 0.02)

		h, s, v := rgbToHSV(r, g, b)
		_, frac := math.Modf(h + c.hue) // Go returns (int, frac), numpy (frac, int)
		h2 := math.Max(frac, 0.024)
		s2 := clip01(s + c.sat)
		v2 := clip01(v + c.val)
		mr, mg, mb := hsvToRGB(h2, s2, v2)

		f := lerp(lumInfluence, 0., c.lum)
		final := [3]float64{lerp(mr, r, f), lerp(mg, g, f), lerp(mb, b, f)}
		for k := range 3 {
			out.Pix[i+k] = linearToSRGBByte(final[k])
		}
		out.Pix[i+3] = alphaRoundTrip[base.Pix[i+3]]
	}
	return out, true
}

func lerp(a, b, f float64) float64 { return a*(1.-f) + b*f }

func clip01(x float64) float64 { return math.Min(math.Max(x, 0.0), 1.0) }

func srgbToLinear(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return pow((v+0.055)/1.055, 2.4)
}

// srgbToLinearLUT and alphaRoundTrip cover the only inputs those steps ever see: uint8 values.
var srgbToLinearLUT, alphaRoundTrip = func() (lin [256]float64, alpha [256]uint8) {
	for k := range 256 {
		lin[k] = srgbToLinear(float64(k) / 255.0)
		alpha[k] = uint8(linearToSRGB(lin[k]) * 255.)
	}
	return lin, alpha
}()

// linearToSRGBByte is uint8(linearToSRGB(v) * 255.) (np.uint8 truncates). math.Pow can be an ulp
// off, which only matters when the scaled value lies right at an integer; only then is the
// correctly rounded (slower) pow used.
func linearToSRGBByte(v float64) uint8 {
	if v > 0.0031308 {
		x := (1.055*math.Pow(v, 1.0/2.4) - 0.055) * 255.
		if _, frac := math.Modf(x); frac > 1e-9 && frac < 1-1e-9 {
			return uint8(x)
		}
	}
	return uint8(linearToSRGB(v) * 255.)
}

func linearToSRGB(v float64) float64 {
	if v <= 0.0031308 {
		return v * 12.92
	}
	return 1.055*pow(v, 1.0/2.4) - 0.055
}

// rgbToHSV is matplotlib.colors.rgb_to_hsv for one pixel. Later hue cases override earlier ones on
// ties, as the vectorised assignments do there.
func rgbToHSV(r, g, b float64) (h, s, v float64) {
	mx := math.Max(r, math.Max(g, b))
	mn := math.Min(r, math.Min(g, b))
	delta := mx - mn
	if mx > 0 {
		s = delta / mx
	}
	if delta > 0 {
		if r == mx {
			h = (g - b) / delta
		}
		if g == mx {
			h = 2. + (b-r)/delta
		}
		if b == mx {
			h = 4. + (r-g)/delta
		}
	}
	h = pyMod(h/6.0, 1.0)
	return h, s, mx
}

// pyMod is numpy's float remainder: the result takes the divisor's sign.
func pyMod(a, b float64) float64 {
	m := math.Mod(a, b)
	if m != 0 && (b < 0) != (m < 0) {
		m += b
	}
	return m
}

// hsvToRGB is matplotlib.colors.hsv_to_rgb for one pixel.
func hsvToRGB(h, s, v float64) (r, g, b float64) {
	i := int(h * 6.0)
	f := (h * 6.0) - float64(i)
	p := v * (1.0 - s)
	q := v * (1.0 - s*f)
	t := v * (1.0 - s*(1.0-f))
	switch {
	case i%6 == 0:
		r, g, b = v, t, p
	case i == 1:
		r, g, b = q, v, p
	case i == 2:
		r, g, b = p, v, t
	case i == 3:
		r, g, b = p, q, v
	case i == 4:
		r, g, b = t, p, v
	case i == 5:
		r, g, b = v, p, q
	}
	if s == 0 {
		r, g, b = v, v, v
	}
	return r, g, b
}
