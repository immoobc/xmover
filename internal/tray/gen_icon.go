//go:build ignore

// Generates icon.go — a 64x64 ICO-format pixel-art tray icon for X-Mover.
// Bright pixel-art orange fruit on warm background.
// Run: go run gen_icon.go
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
)

func main() {
	const S = 64
	img := image.NewNRGBA(image.Rect(0, 0, S, S))

	// Warm, bright palette
	bg := color.NRGBA{255, 248, 230, 255}        // 0 warm cream background
	orange := color.NRGBA{255, 160, 40, 255}     // 1 main orange
	darkOrange := color.NRGBA{230, 120, 20, 255} // 2 orange shadow
	highlight := color.NRGBA{255, 210, 100, 255} // 3 orange highlight
	leaf := color.NRGBA{100, 200, 80, 255}       // 4 bright green leaf
	darkLeaf := color.NRGBA{60, 160, 50, 255}    // 5 leaf shadow
	stem := color.NRGBA{140, 100, 50, 255}       // 6 brown stem
	outline := color.NRGBA{180, 90, 10, 255}     // 7 warm brown outline
	cheek := color.NRGBA{255, 120, 80, 100}      // 8 blush cheek (semi-transparent)

	// Fill background
	for y := 0; y < S; y++ {
		for x := 0; x < S; x++ {
			img.SetNRGBA(x, y, bg)
		}
	}

	px := 4 // pixel size (64/4 = 16x16 logical grid)

	// 16x16 pixel art: a cute round orange with leaf and stem
	// 0=bg, 1=orange, 2=darkOrange, 3=highlight, 4=leaf, 5=darkLeaf,
	// 6=stem, 7=outline, 8=cheek
	grid := [16][16]int{
		//0  1  2  3  4  5  6  7  8  9 10 11 12 13 14 15
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 4, 4, 0, 0, 0, 0, 0}, // row 0
		{0, 0, 0, 0, 0, 0, 0, 6, 4, 4, 5, 4, 0, 0, 0, 0}, // row 1: leaf + stem
		{0, 0, 0, 0, 0, 0, 0, 6, 0, 4, 5, 0, 0, 0, 0, 0}, // row 2: stem
		{0, 0, 0, 0, 0, 7, 7, 7, 7, 7, 7, 0, 0, 0, 0, 0}, // row 3: top outline
		{0, 0, 0, 0, 7, 3, 3, 1, 1, 1, 1, 7, 0, 0, 0, 0}, // row 4
		{0, 0, 0, 7, 3, 3, 1, 1, 1, 1, 1, 1, 7, 0, 0, 0}, // row 5
		{0, 0, 0, 7, 3, 1, 1, 1, 1, 1, 1, 1, 7, 0, 0, 0}, // row 6
		{0, 0, 0, 7, 1, 1, 1, 1, 1, 1, 1, 2, 7, 0, 0, 0}, // row 7
		{0, 0, 0, 7, 1, 1, 1, 1, 1, 1, 1, 2, 7, 0, 0, 0}, // row 8
		{0, 0, 0, 7, 1, 8, 1, 1, 1, 1, 8, 2, 7, 0, 0, 0}, // row 9: cheeks
		{0, 0, 0, 7, 1, 1, 1, 1, 1, 1, 2, 2, 7, 0, 0, 0}, // row 10
		{0, 0, 0, 0, 7, 1, 1, 1, 1, 2, 2, 7, 0, 0, 0, 0}, // row 11
		{0, 0, 0, 0, 0, 7, 7, 2, 2, 7, 7, 0, 0, 0, 0, 0}, // row 12: bottom
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, // row 13
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, // row 14
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, // row 15
	}

	colorMap := map[int]color.NRGBA{
		0: bg, 1: orange, 2: darkOrange, 3: highlight, 4: leaf,
		5: darkLeaf, 6: stem, 7: outline, 8: cheek,
	}

	for gy := 0; gy < 16; gy++ {
		for gx := 0; gx < 16; gx++ {
			c := colorMap[grid[gy][gx]]
			for dy := 0; dy < px; dy++ {
				for dx := 0; dx < px; dx++ {
					img.SetNRGBA(gx*px+dx, gy*px+dy, c)
				}
			}
		}
	}

	// Encode as PNG
	var pngBuf bytes.Buffer
	png.Encode(&pngBuf, img)
	pngData := pngBuf.Bytes()

	// Build ICO file
	var ico bytes.Buffer
	binary.Write(&ico, binary.LittleEndian, uint16(0))
	binary.Write(&ico, binary.LittleEndian, uint16(1))
	binary.Write(&ico, binary.LittleEndian, uint16(1))
	ico.WriteByte(byte(S))
	ico.WriteByte(byte(S))
	ico.WriteByte(0)
	ico.WriteByte(0)
	binary.Write(&ico, binary.LittleEndian, uint16(1))
	binary.Write(&ico, binary.LittleEndian, uint16(32))
	binary.Write(&ico, binary.LittleEndian, uint32(len(pngData)))
	binary.Write(&ico, binary.LittleEndian, uint32(22))
	ico.Write(pngData)

	icoData := ico.Bytes()

	f, _ := os.Create("icon.go")
	defer f.Close()
	fmt.Fprintln(f, "package tray")
	fmt.Fprintln(f, "")
	fmt.Fprintln(f, "// iconData is a 64x64 ICO icon — X-Mover pixel-art orange fruit.")
	fmt.Fprintf(f, "var iconData = []byte{")
	for i, b := range icoData {
		if i%16 == 0 {
			fmt.Fprintf(f, "\n\t")
		}
		fmt.Fprintf(f, "0x%02x, ", b)
	}
	fmt.Fprintln(f, "\n}")
}
