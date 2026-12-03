package tray

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"runtime"
)

var (
	colorOnline     = color.NRGBA{0x3b, 0xa5, 0x5d, 0xff}
	colorConnecting = color.NRGBA{0xe0, 0xa1, 0x2b, 0xff}
	colorOffline    = color.NRGBA{0x8a, 0x8f, 0x98, 0xff}
)

func iconBytes(dot color.NRGBA) []byte {
	const n = 32
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	tile := color.NRGBA{0x2b, 0x2d, 0x31, 0xff}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if insideRounded(float64(x)+0.5, float64(y)+0.5, 1, 1, n-1, n-1, 7) {
				img.SetNRGBA(x, y, tile)
			}
			dx, dy := float64(x)+0.5-16, float64(y)+0.5-16
			d := math.Sqrt(dx*dx + dy*dy)
			if d <= 8 {
				img.SetNRGBA(x, y, dot)
			} else if d <= 9 {
				a := uint8(255 * (9 - d))
				c := dot
				c.A = a
				img.SetNRGBA(x, y, blend(tile, c))
			}
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	if runtime.GOOS != "windows" {
		return buf.Bytes()
	}
	return pngToICO(buf.Bytes(), n)
}

func insideRounded(x, y, x0, y0, x1, y1, r float64) bool {
	if x < x0 || x > x1 || y < y0 || y > y1 {
		return false
	}
	cx := math.Max(x0+r, math.Min(x, x1-r))
	cy := math.Max(y0+r, math.Min(y, y1-r))
	return (x-cx)*(x-cx)+(y-cy)*(y-cy) <= r*r
}

func blend(bg, fg color.NRGBA) color.NRGBA {
	a := float64(fg.A) / 255
	mix := func(b, f uint8) uint8 { return uint8(float64(b)*(1-a) + float64(f)*a) }
	return color.NRGBA{mix(bg.R, fg.R), mix(bg.G, fg.G), mix(bg.B, fg.B), 0xff}
}

func pngToICO(p []byte, size int) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, [3]uint16{0, 1, 1})
	b.WriteByte(byte(size))
	b.WriteByte(byte(size))
	b.WriteByte(0)
	b.WriteByte(0)
	binary.Write(&b, binary.LittleEndian, uint16(1))
	binary.Write(&b, binary.LittleEndian, uint16(32))
	binary.Write(&b, binary.LittleEndian, uint32(len(p)))
	binary.Write(&b, binary.LittleEndian, uint32(6+16))
	b.Write(p)
	return b.Bytes()
}
