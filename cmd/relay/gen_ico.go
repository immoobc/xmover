//go:build ignore

// Generates relay app.ico — pixel-art lemon, companion to xmover's orange.
// Run: go run gen_ico.go
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
)

func main() {
	sizes := []int{64, 48, 32, 16}
	type entry struct {
		png  []byte
		size int
	}
	var entries []entry
	for _, s := range sizes {
		var buf bytes.Buffer
		png.Encode(&buf, render(s))
		entries = append(entries, entry{buf.Bytes(), s})
	}

	var ico bytes.Buffer
	binary.Write(&ico, binary.LittleEndian, uint16(0))
	binary.Write(&ico, binary.LittleEndian, uint16(1))
	binary.Write(&ico, binary.LittleEndian, uint16(len(entries)))
	off := 6 + 16*len(entries)
	for _, e := range entries {
		sz := byte(e.size)
		if e.size >= 256 {
			sz = 0
		}
		ico.WriteByte(sz)
		ico.WriteByte(sz)
		ico.WriteByte(0)
		ico.WriteByte(0)
		binary.Write(&ico, binary.LittleEndian, uint16(1))
		binary.Write(&ico, binary.LittleEndian, uint16(32))
		binary.Write(&ico, binary.LittleEndian, uint32(len(e.png)))
		binary.Write(&ico, binary.LittleEndian, uint32(off))
		off += len(e.png)
	}
	for _, e := range entries {
		ico.Write(e.png)
	}
	os.WriteFile("app.ico", ico.Bytes(), 0644)
}

func render(S int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, S, S))

	bg := color.NRGBA{255, 248, 230, 255}        // 0 warm cream
	yellow := color.NRGBA{255, 230, 60, 255}     // 1 bright lemon yellow
	darkYellow := color.NRGBA{230, 200, 30, 255} // 2 shadow yellow
	highlight := color.NRGBA{255, 245, 150, 255} // 3 light highlight
	leaf := color.NRGBA{100, 200, 80, 255}       // 4 green leaf
	darkLeaf := color.NRGBA{60, 160, 50, 255}    // 5 leaf shadow
	stem := color.NRGBA{140, 100, 50, 255}       // 6 brown stem
	outline := color.NRGBA{200, 170, 10, 255}    // 7 golden outline

	for y := 0; y < S; y++ {
		for x := 0; x < S; x++ {
			img.SetNRGBA(x, y, bg)
		}
	}

	// 16x16 pixel art: a lemon (oval, slightly pointy ends)
	// 0=bg 1=yellow 2=darkYellow 3=highlight 4=leaf 5=darkLeaf 6=stem 7=outline
	grid := [16][16]int{
		{0, 0, 0, 0, 0, 0, 0, 0, 4, 4, 0, 0, 0, 0, 0, 0},
		{0, 0, 0, 0, 0, 0, 0, 4, 5, 4, 0, 0, 0, 0, 0, 0},
		{0, 0, 0, 0, 0, 0, 6, 6, 0, 0, 0, 0, 0, 0, 0, 0},
		{0, 0, 0, 0, 0, 7, 7, 7, 7, 0, 0, 0, 0, 0, 0, 0},
		{0, 0, 0, 0, 7, 3, 3, 1, 1, 7, 0, 0, 0, 0, 0, 0},
		{0, 0, 0, 7, 3, 3, 1, 1, 1, 1, 7, 0, 0, 0, 0, 0},
		{0, 0, 7, 3, 3, 1, 1, 1, 1, 1, 1, 7, 0, 0, 0, 0},
		{0, 0, 7, 3, 1, 1, 1, 1, 1, 1, 1, 2, 7, 0, 0, 0},
		{0, 0, 7, 1, 1, 1, 1, 1, 1, 1, 1, 2, 7, 0, 0, 0},
		{0, 0, 7, 1, 1, 1, 1, 1, 1, 1, 2, 2, 7, 0, 0, 0},
		{0, 0, 0, 7, 1, 1, 1, 1, 1, 2, 2, 7, 0, 0, 0, 0},
		{0, 0, 0, 0, 7, 1, 1, 1, 2, 2, 7, 0, 0, 0, 0, 0},
		{0, 0, 0, 0, 0, 7, 7, 2, 7, 7, 0, 0, 0, 0, 0, 0},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
	}

	cm := map[int]color.NRGBA{
		0: bg, 1: yellow, 2: darkYellow, 3: highlight,
		4: leaf, 5: darkLeaf, 6: stem, 7: outline,
	}

	px := S / 16
	if px < 1 {
		px = 1
	}
	for gy := 0; gy < 16; gy++ {
		for gx := 0; gx < 16; gx++ {
			c := cm[grid[gy][gx]]
			for dy := 0; dy < px; dy++ {
				for dx := 0; dx < px; dx++ {
					x, y := gx*px+dx, gy*px+dy
					if x < S && y < S {
						img.SetNRGBA(x, y, c)
					}
				}
			}
		}
	}
	return img
}
