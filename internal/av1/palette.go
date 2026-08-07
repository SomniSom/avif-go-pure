package av1

// ColorMap is the ColorMapY or ColorMapUV array of section 5.11.49, addressed
// in 4x4 sample units relative to the top left of the block.
type ColorMap struct {
	Entries []uint8
	Stride  int
}

func (m *ColorMap) at(row, col int) int {
	if m == nil || row < 0 || col < 0 || col >= m.Stride {
		return -1
	}
	i := row*m.Stride + col
	if i < 0 || i >= len(m.Entries) {
		return -1
	}
	return int(m.Entries[i])
}

// PredictPalette implements the palette prediction process, section 7.11.4.
//
// startX and startY locate the transform block in the plane, while x and y give
// its position within the block in 4x4 units. palette is palette_colors_y,
// palette_colors_u or palette_colors_v depending on the plane.
func PredictPalette(dst *Plane, startX, startY, x, y int, txSz TxSize, palette []uint16, m *ColorMap) {
	if dst == nil || m == nil {
		return
	}
	if int(txSz) >= TX_SIZES_ALL {
		return
	}
	w := Tx_Width[txSz]
	h := Tx_Height[txSz]
	for i := 0; i < h; i++ {
		for j := 0; j < w; j++ {
			c := m.at(y*4+i, x*4+j)
			if c < 0 || c >= len(palette) {
				continue
			}
			dst.SetSample(startX+j, startY+i, int32(palette[c]))
		}
	}
}
