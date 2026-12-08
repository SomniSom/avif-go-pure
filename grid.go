package avif

import (
	"encoding/binary"

	"github.com/SomniSom/avif-go-pure/internal/av1"
	"github.com/SomniSom/avif-go-pure/internal/isobmff"
)

// A grid image splits one picture into tiles that are coded as separate AV1
// items and stitched by a dimg reference. Apple writes iPhone photos this way,
// and so does libavif's --grid option; without this file every such file would
// be refused even though each tile decodes fine.

// decodePrimary decodes the picture of item, following the dimg tiles when the
// item is a grid.
func decodePrimary(file *isobmff.File, item *isobmff.Item) (*av1.Image, error) {
	if item.Type != isobmff.TypeGrid {
		return decodeItem(item)
	}
	return decodeGrid(file, item)
}

// gridLayout is the payload of a grid item: the tile counts and the size the
// stitched picture is cropped to.
type gridLayout struct {
	rows, cols    int
	width, height int
}

// parseGridLayout reads the grid item payload. The output size is 32 bit when
// the flags' low bit is set, 16 bit otherwise; a zero size means the tiles add
// up exactly.
func parseGridLayout(b []byte) (gridLayout, error) {
	var g gridLayout
	if len(b) < 4 {
		return g, ErrBitstream
	}
	flags := b[1]
	g.rows = int(b[2]) + 1
	g.cols = int(b[3]) + 1
	off := 4
	if flags&1 != 0 {
		if len(b) < off+8 {
			return g, ErrBitstream
		}
		g.width = int(binary.BigEndian.Uint32(b[off:]))
		g.height = int(binary.BigEndian.Uint32(b[off+4:]))
		return g, nil
	}
	if len(b) < off+4 {
		return g, ErrBitstream
	}
	g.width = int(binary.BigEndian.Uint16(b[off:]))
	g.height = int(binary.BigEndian.Uint16(b[off+2:]))
	return g, nil
}

// decodeGrid decodes every tile of a grid item and stitches them in raster
// order, the order the dimg reference lists them in.
func decodeGrid(file *isobmff.File, item *isobmff.Item) (*av1.Image, error) {
	layout, err := parseGridLayout(item.Data)
	if err != nil {
		return nil, err
	}
	var ids []uint32
	for _, ref := range file.References {
		if ref.Type == isobmff.RefDimg && ref.From == item.ID {
			ids = ref.To
			break
		}
	}
	if len(ids) != layout.rows*layout.cols {
		return nil, ErrBitstream
	}
	tiles := make([]*av1.Image, 0, len(ids))
	for _, id := range ids {
		tile := findItem(file, id)
		if tile == nil {
			return nil, ErrBitstream
		}
		img, err := decodeItem(tile)
		if err != nil {
			return nil, err
		}
		tiles = append(tiles, img)
	}
	if layout.width <= 0 || layout.height <= 0 {
		layout.width = layout.cols * tiles[0].Width
		layout.height = layout.rows * tiles[0].Height
	}
	return composeGrid(tiles, layout)
}

func findItem(file *isobmff.File, id uint32) *isobmff.Item {
	for i := range file.Items {
		if file.Items[i].ID == id {
			return &file.Items[i]
		}
	}
	return nil
}

// composeGrid copies the planes of every tile into one image and crops it to
// the layout size. Tiles must agree on subsampling and bit depth, which their
// common encoder guarantees; a mismatch is a broken file, not a fallback.
func composeGrid(tiles []*av1.Image, layout gridLayout) (*av1.Image, error) {
	first := tiles[0]
	for _, t := range tiles {
		if t.NumPlanes != first.NumPlanes || t.SubX != first.SubX || t.SubY != first.SubY || t.BitDepth != first.BitDepth {
			return nil, ErrBitstream
		}
	}
	dst := &av1.Image{
		Width:        layout.width,
		Height:       layout.height,
		BitDepth:     first.BitDepth,
		SubX:         first.SubX,
		SubY:         first.SubY,
		NumPlanes:    first.NumPlanes,
		FullRange:    first.FullRange,
		MatrixCoeffs: first.MatrixCoeffs,
	}
	dst.Planes = make([]av1.Plane, first.NumPlanes)
	for p := range dst.Planes {
		sx, sy := 1, 1
		if p > 0 {
			sx, sy = 1<<first.SubX, 1<<first.SubY
		}
		w := (layout.width + sx - 1) / sx
		h := (layout.height + sy - 1) / sy
		dst.Planes[p] = av1.Plane{Pixels: make([]uint16, w*h), Stride: w, Width: w, Height: h}
	}
	for r := 0; r < layout.rows; r++ {
		for c := 0; c < layout.cols; c++ {
			t := tiles[r*layout.cols+c]
			for p := 0; p < first.NumPlanes; p++ {
				dp := &dst.Planes[p]
				sp := t.Planes[p]
				x, y := 0, 0
				if p > 0 {
					x, y = c, r
				} else {
					x, y = c, r
				}
				_ = x
				_ = y
				dx := dpX(t.Planes, p, c)
				dy := dpY(t.Planes, p, r)
				n := sp.Width
				if dx+n > dp.Width {
					n = dp.Width - dx
				}
				if n <= 0 {
					continue
				}
				nh := sp.Height
				if dy+nh > dp.Height {
					nh = dp.Height - dy
				}
				for yy := 0; yy < nh; yy++ {
					copy(dp.Pixels[(dy+yy)*dp.Stride+dx:], sp.Pixels[yy*sp.Stride:yy*sp.Stride+n])
				}
			}
		}
	}
	return dst, nil
}

// dpX is the destination x of column c in plane p: tile widths in that plane
// differ from the luma width once chroma is subsampled.
func dpX(planes []av1.Plane, p, c int) int { return c * planes[p].Width }

func dpY(planes []av1.Plane, p, r int) int { return r * planes[p].Height }
