package main

import (
	"crypto/sha256"
	"fmt"
	"os"

	avif "github.com/SomniSom/avif-go-pure"
)

// avifhash prints the SHA-256 of every decoded pixel channel, so an
// optimisation can be proven to leave the picture untouched.
func main() {
	for _, p := range os.Args[1:] {
		data, err := os.ReadFile(p)
		if err != nil {
			fmt.Println(err)
			continue
		}
		img, err := avif.DecodeBytes(data)
		if err != nil {
			fmt.Printf("%s: %v\n", p, err)
			continue
		}
		img, ok := img, true
		_ = ok
		h := sha256.New()
		b := img.Bounds()
		buf := make([]byte, 0, b.Dx()*4)
		for y := b.Min.Y; y < b.Max.Y; y++ {
			buf = buf[:0]
			for x := b.Min.X; x < b.Max.X; x++ {
				r, g, bl, a := img.At(x, y).RGBA()
				buf = append(buf, byte(r>>8), byte(g>>8), byte(bl>>8), byte(a>>8))
			}
			h.Write(buf)
		}
		fmt.Printf("%s %dx%d %x\n", p, b.Dx(), b.Dy(), h.Sum(nil)[:8])
	}
}
