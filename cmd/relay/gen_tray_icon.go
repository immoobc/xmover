//go:build ignore

// Generates relay_icon.go — embeds the lemon ICO for the relay tray icon.
// Run: go run gen_tray_icon.go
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
	img := render(S)
	var pngBuf bytes.Buffer
	png.Encode(&pngBuf, img)
	pngData := pngBuf.Bytes()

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

	f, _ := os.Create("relay_icon.go")
	defer f.Close()
	fmt.Fprintln(f, "package main")
	fmt.Fprintln(f, "")
	fmt.Fprintln(f, "// relayIconData is a 64x64 ICO icon — relay lemon pixel art.")
	fmt.Fprintf(f, "var relayIconData = []byte{")
	for i, b := range icoData {
		if i%16 == 0 {
			fmt.Fprintf(f, "\n\t")
		}
		fmt.Fprintf(f, "0x%02x, ", b)
	}
	fmt.Fprintln(f, "\n}")
}

func render(S int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, S, S))
	bg := color.NRGBA{255, 248, 230, 255}
	yellow := color.NRGBA{255, 230, 60, 255}
	darkYellow := color.NRGBA{230, 200, 30, 255}
	highlight := color.NRGBA{255, 245, 150, 255}
	leaf := color.NRGBA{100, 200, 80, 255}
	darkLeaf := color.NRGBA{60, 160, 50, 255}
	stem := color.NRGBA{140, 100, 50, 255}
	outline := color.NRGBA{200, 170, 10, 255}

	for y := 0; y < S; y++ {
		for x := 0; x < S; x++ {
			img.SetNRGBA(x, y, bg)
		}
	}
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
	for gy := 0; gy < 16; gy++ {
		for gx := 0; gx < 16; gx++ {
			c := cm[grid[gy][gx]]
			for dy := 0; dy < px; dy++ {
				for dx := 0; dx < px; dx++ {
					img.SetNRGBA(gx*px+dx, gy*px+dy, c)
				}
			}
		}
	}
	return img
}
