//go:build ignore

// Generates app.ico from the same pixel art used for the tray icon.
// Run: go run gen_ico_file.go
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
	type icoEntry struct {
		pngData []byte
		size    int
	}
	var entries []icoEntry

	for _, S := range sizes {
		img := renderIcon(S)
		var buf bytes.Buffer
		png.Encode(&buf, img)
		entries = append(entries, icoEntry{pngData: buf.Bytes(), size: S})
	}

	// Build multi-size ICO
	var ico bytes.Buffer
	binary.Write(&ico, binary.LittleEndian, uint16(0))            // reserved
	binary.Write(&ico, binary.LittleEndian, uint16(1))            // type: icon
	binary.Write(&ico, binary.LittleEndian, uint16(len(entries))) // count

	// Calculate data offset: header(6) + entries(16 each)
	dataOffset := 6 + 16*len(entries)
	for _, e := range entries {
		sz := byte(e.size)
		if e.size >= 256 {
			sz = 0
		}
		ico.WriteByte(sz)                                               // width
		ico.WriteByte(sz)                                               // height
		ico.WriteByte(0)                                                // color palette
		ico.WriteByte(0)                                                // reserved
		binary.Write(&ico, binary.LittleEndian, uint16(1))              // color planes
		binary.Write(&ico, binary.LittleEndian, uint16(32))             // bits per pixel
		binary.Write(&ico, binary.LittleEndian, uint32(len(e.pngData))) // data size
		binary.Write(&ico, binary.LittleEndian, uint32(dataOffset))     // data offset
		dataOffset += len(e.pngData)
	}
	for _, e := range entries {
		ico.Write(e.pngData)
	}

	os.WriteFile("app.ico", ico.Bytes(), 0644)
}

func renderIcon(S int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, S, S))

	bg := color.NRGBA{255, 248, 230, 255}
	orange := color.NRGBA{255, 160, 40, 255}
	darkOrange := color.NRGBA{230, 120, 20, 255}
	highlight := color.NRGBA{255, 210, 100, 255}
	leaf := color.NRGBA{100, 200, 80, 255}
	darkLeaf := color.NRGBA{60, 160, 50, 255}
	stem := color.NRGBA{140, 100, 50, 255}
	outline := color.NRGBA{180, 90, 10, 255}
	cheek := color.NRGBA{255, 120, 80, 100}

	for y := 0; y < S; y++ {
		for x := 0; x < S; x++ {
			img.SetNRGBA(x, y, bg)
		}
	}

	grid := [16][16]int{
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 4, 4, 0, 0, 0, 0, 0},
		{0, 0, 0, 0, 0, 0, 0, 6, 4, 4, 5, 4, 0, 0, 0, 0},
		{0, 0, 0, 0, 0, 0, 0, 6, 0, 4, 5, 0, 0, 0, 0, 0},
		{0, 0, 0, 0, 0, 7, 7, 7, 7, 7, 7, 0, 0, 0, 0, 0},
		{0, 0, 0, 0, 7, 3, 3, 1, 1, 1, 1, 7, 0, 0, 0, 0},
		{0, 0, 0, 7, 3, 3, 1, 1, 1, 1, 1, 1, 7, 0, 0, 0},
		{0, 0, 0, 7, 3, 1, 1, 1, 1, 1, 1, 1, 7, 0, 0, 0},
		{0, 0, 0, 7, 1, 1, 1, 1, 1, 1, 1, 2, 7, 0, 0, 0},
		{0, 0, 0, 7, 1, 1, 1, 1, 1, 1, 1, 2, 7, 0, 0, 0},
		{0, 0, 0, 7, 1, 8, 1, 1, 1, 1, 8, 2, 7, 0, 0, 0},
		{0, 0, 0, 7, 1, 1, 1, 1, 1, 1, 2, 2, 7, 0, 0, 0},
		{0, 0, 0, 0, 7, 1, 1, 1, 1, 2, 2, 7, 0, 0, 0, 0},
		{0, 0, 0, 0, 0, 7, 7, 2, 2, 7, 7, 0, 0, 0, 0, 0},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
	}

	colorMap := map[int]color.NRGBA{
		0: bg, 1: orange, 2: darkOrange, 3: highlight, 4: leaf,
		5: darkLeaf, 6: stem, 7: outline, 8: cheek,
	}

	px := S / 16
	if px < 1 {
		px = 1
	}
	for gy := 0; gy < 16; gy++ {
		for gx := 0; gx < 16; gx++ {
			c := colorMap[grid[gy][gx]]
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
