package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
)

var (
	iconOn  = [2]color.RGBA{{0x12, 0x1c, 0x2b, 255}, {0x5f, 0xd3, 0x8a, 255}} // the ground, the bridge
	iconOff = [2]color.RGBA{{0x12, 0x1c, 0x2b, 255}, {0x8f, 0xa3, 0xb8, 255}}
	iconTX  = [2]color.RGBA{{0xc0, 0x2a, 0x20, 255}, {0xff, 0xff, 0xff, 255}}
)

func iconPNG(size int, c [2]color.RGBA) []byte {
	var b bytes.Buffer
	png.Encode(&b, icon(size, c))
	return b.Bytes()
}

// icon draws a suspension bridge on a tile, size by size.
func icon(size int, c [2]color.RGBA) *image.NRGBA {
	const fine = 6
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	thick := max(.045, .75/float64(size)) // half a line, at least a pixel and a half
	for y := range size {
		for x := range size {
			tile, line := 0, 0
			for i := range fine * fine {
				px, py := (float64(x)+(float64(i%fine)+.5)/fine)/float64(size), (float64(y)+(float64(i/fine)+.5)/fine)/float64(size)
				const round = .2
				dx, dy := max(round-px, px-1+round, 0), max(round-py, py-1+round, 0)
				if math.Hypot(dx, dy) > round {
					continue
				}
				tile++
				mid := px - .5
				cable := .58 - .34*math.Pow(mid/.22, 2) // between the towers
				if math.Abs(mid) > .22 {
					cable = .24 + .42*(math.Abs(mid)-.22)/.2
				}
				deck, tower := math.Abs(py-.68) < thick, math.Abs(math.Abs(mid)-.22) < thick && py > .22 && py < .84
				if math.Abs(mid) < .42 && (deck || tower || math.Abs(py-cable) < thick*1.3) {
					line++
				}
			}
			if tile == 0 {
				continue
			}
			mix := func(a, b uint8) uint8 { return uint8((int(a)*(tile-line) + int(b)*line) / tile) }
			img.SetNRGBA(x, y, color.NRGBA{mix(c[0].R, c[1].R), mix(c[0].G, c[1].G), mix(c[0].B, c[1].B), uint8(255 * tile / (fine * fine))})
		}
	}
	return img
}

// iconFile is a Windows .ico with the usual sizes, the small ones as bitmaps: not every program takes them as PNG.
func iconFile() []byte {
	sizes := []int{16, 24, 32, 48, 256}
	var head, body bytes.Buffer
	binary.Write(&head, binary.LittleEndian, []uint16{0, 1, uint16(len(sizes))})
	for _, n := range sizes {
		p := iconPNG(n, iconOn)
		if n < 256 {
			p = iconDIB(icon(n, iconOn))
		}
		head.Write([]byte{byte(n), byte(n), 0, 0}) // 256 is written as 0
		binary.Write(&head, binary.LittleEndian, []uint16{1, 32})
		binary.Write(&head, binary.LittleEndian, []uint32{uint32(len(p)), uint32(6 + 16*len(sizes) + body.Len())})
		body.Write(p)
	}
	return append(head.Bytes(), body.Bytes()...)
}

// iconDIB is a bitmap as an .ico has them: twice as high, for a mask that isn't used, and from the bottom up.
func iconDIB(img *image.NRGBA) []byte {
	n := img.Bounds().Dx()
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, []uint32{40, uint32(n), uint32(2 * n), 32<<16 | 1, 0, 0, 0, 0, 0, 0})
	for y := n - 1; y >= 0; y-- {
		for x := range n {
			c := img.NRGBAAt(x, y)
			b.Write([]byte{c.B, c.G, c.R, c.A})
		}
	}
	b.Write(make([]byte, (n+31)/32*4*n))
	return b.Bytes()
}
