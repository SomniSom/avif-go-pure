package main

import (
	"fmt"
	"os"

	"github.com/SomniSom/avif-go-pure/internal/isobmff"
)

func main() {
	for _, p := range os.Args[1:] {
		raw, err := os.ReadFile(p)
		if err != nil {
			fmt.Println(err)
			continue
		}
		f, err := isobmff.Parse(raw)
		if err != nil {
			fmt.Printf("%s: parse %v\n", p, err)
			continue
		}
		fmt.Printf("%s: primary=%d\n", p, f.PrimaryID)
		for _, it := range f.Items {
			fmt.Printf("  item %d type=%q %dx%d depth=%d data=%d\n", it.ID, it.Type.String(), it.Width, it.Height, it.BitDepth, len(it.Data))
		}
		for _, ref := range f.References {
			fmt.Printf("  ref %q from=%d to=%v\n", ref.Type.String(), ref.From, ref.To)
		}
	}
}
