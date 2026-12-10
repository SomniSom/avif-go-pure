// Reconstruction: the residual, transform block and transform tree syntax of
// sections 5.11.34 to 5.11.38, together with the prediction and reconstruction
// processes of 7.11 and 7.12.3 that they drive.
package av1

import "fmt"

// getPlaneResidualSize implements get_plane_residual_size, section 5.11.38.
func (t *tileDecoder) getPlaneResidualSize(subsize BlockSize, plane int) BlockSize {
	if int(subsize) >= BLOCK_SIZES {
		return BLOCK_INVALID
	}
	subX, subY := t.fs.planeSubsampling(plane)
	return Subsampled_Size[subsize][subX][subY]
}

// getTxSize implements get_tx_size, section 5.11.37.
func (t *tileDecoder) getTxSize(plane int, txSz TxSize) TxSize {
	if plane == 0 {
		return txSz
	}
	planeSz := t.getPlaneResidualSize(t.miSize, plane)
	if int(planeSz) >= BLOCK_SIZES {
		return TX_4X4
	}
	uvTx := Max_Tx_Size_Rect[planeSz]
	if Tx_Width[uvTx] == 64 || Tx_Height[uvTx] == 64 {
		if Tx_Width[uvTx] == 16 {
			return TX_16X32
		}
		if Tx_Height[uvTx] == 16 {
			return TX_32X16
		}
		return TX_32X32
	}
	return uvTx
}

// residual implements residual, section 5.11.34. An intra frame never takes the
// transform_tree branch, which is reserved for inter luma.
func (t *tileDecoder) residual() error {
	widthChunks := maxInt(1, Block_Width[t.miSize]>>6)
	heightChunks := maxInt(1, Block_Height[t.miSize]>>6)

	miSizeChunk := t.miSize
	if widthChunks > 1 || heightChunks > 1 {
		miSizeChunk = BLOCK_64X64
	}

	planes := 1
	if t.hasChroma {
		planes = 3
	}
	if planes > t.fs.numPlanes {
		planes = t.fs.numPlanes
	}

	for chunkY := 0; chunkY < heightChunks; chunkY++ {
		for chunkX := 0; chunkX < widthChunks; chunkX++ {
			for plane := 0; plane < planes; plane++ {
				txSz := TX_4X4
				if !t.lossless {
					txSz = t.getTxSize(plane, t.txSize)
				}
				if int(txSz) >= TX_SIZES_ALL {
					return fmt.Errorf("%w: transform size", ErrBitstream)
				}
				stepX := Tx_Width[txSz] >> 2
				stepY := Tx_Height[txSz] >> 2
				planeSz := t.getPlaneResidualSize(miSizeChunk, plane)
				if int(planeSz) >= BLOCK_SIZES {
					return fmt.Errorf("%w: plane residual size", ErrBitstream)
				}
				num4x4W := Num_4x4_Blocks_Wide[planeSz]
				num4x4H := Num_4x4_Blocks_High[planeSz]
				subX, subY := t.fs.planeSubsampling(plane)
				baseXBlock := (t.miCol >> subX) * MI_SIZE
				baseYBlock := (t.miRow >> subY) * MI_SIZE
				// An inter block, and therefore an intra block copy block,
				// carries a transform tree in luma: every leaf gets its own
				// transform size instead of one size for the whole plane.
				if t.isInter && !t.lossless && plane == 0 && t.fs.interTxSizes != nil {
					maxTxSz := Max_Tx_Size_Rect[miSizeChunk]
					txW4 := Tx_Width[maxTxSz] / MI_SIZE
					txH4 := Tx_Height[maxTxSz] / MI_SIZE
					for row := t.miRow + (chunkY << 4); row < t.miRow+(chunkY<<4)+num4x4H; row += txH4 {
						for col := t.miCol + (chunkX << 4); col < t.miCol+(chunkX<<4)+num4x4W; col += txW4 {
							if err := t.transformTree(baseXBlock, baseYBlock, row, col, maxTxSz); err != nil {
								return err
							}
						}
					}
					continue
				}
				for y := 0; y < num4x4H; y += stepY {
					for x := 0; x < num4x4W; x += stepX {
						err := t.transformBlock(plane, baseXBlock, baseYBlock, txSz,
							x+((chunkX<<4)>>subX),
							y+((chunkY<<4)>>subY))
						if err != nil {
							return err
						}
					}
				}
			}
		}
	}
	return nil
}

// transformTree reconstructs the leaves of an intra block copy block's transform
// tree in the same order read_var_tx_size coded them. A leaf that already holds
// the current size ends the branch; anything smaller means this node was split
// into Split_Tx_Size parts. The walk mirrors the read exactly, because the
// residual of an inter block is coded per leaf.
func (t *tileDecoder) transformTree(baseX, baseY, row, col int, txSz TxSize) error {
	if row >= t.fs.miRows || col >= t.fs.miCols {
		return nil
	}
	w4 := Tx_Width[txSz] / MI_SIZE
	h4 := Tx_Height[txSz] / MI_SIZE
	if t.fs.interTxSizes[t.fs.miIndex(row, col)] == txSz || txSz == TX_4X4 {
		return t.transformBlock(0, baseX, baseY, txSz, col-t.miCol, row-t.miRow)
	}
	sub := Split_Tx_Size[txSz]
	stepW := Tx_Width[sub] / MI_SIZE
	stepH := Tx_Height[sub] / MI_SIZE
	for i := 0; i < h4; i += stepH {
		for j := 0; j < w4; j += stepW {
			if err := t.transformTree(baseX, baseY, row+i, col+j, sub); err != nil {
				return err
			}
		}
	}
	return nil
}

// transformBlock implements transform_block, section 5.11.35.
func (t *tileDecoder) transformBlock(plane, baseX, baseY int, txSz TxSize, x, y int) error {
	startX := baseX + 4*x
	startY := baseY + 4*y
	subX, subY := t.fs.planeSubsampling(plane)
	row := (startY << subY) >> MI_SIZE_LOG2
	col := (startX << subX) >> MI_SIZE_LOG2
	sbMask := 15
	if t.fs.seq.Use128x128Superblock {
		sbMask = 31
	}
	subBlockMiRow := row & sbMask
	subBlockMiCol := col & sbMask
	stepX := Tx_Width[txSz] >> MI_SIZE_LOG2
	stepY := Tx_Height[txSz] >> MI_SIZE_LOG2
	maxX := (t.fs.miCols * MI_SIZE) >> subX
	maxY := (t.fs.miRows * MI_SIZE) >> subY
	if startX >= maxX || startY >= maxY {
		return nil
	}

	dst := &t.fs.curr[plane]
	if t.useIntrabc {
		// Intra block copy: the block is a literal copy of an already decoded
		// area, and the residual still applies on top of it.
		row, col, fracX, fracY, ok := PlaneMvFrac(t.intrabcMv, subX, subY)
		if !ok {
			return fmt.Errorf("%w: intra block copy vector off the %d/%d grid", ErrBitstream, subX, subY)
		}
		bw := Tx_Width[txSz]
		bh := Tx_Height[txSz]
		sx := startX + int(col)
		sy := startY + int(row)
		// A luma vector always lands on whole samples; a chroma one can fall
		// halfway between two of them, and the prediction then interpolates
		// bilinearly instead of copying.
		var copyErr error
		if fracX != 0 || fracY != 0 {
			copyErr = copyIntrabcBilinear(dst, sx, sy, startX, startY, bw, bh, fracX, fracY,
				(1<<uint(t.fs.bitDepth))-1)
		} else {
			copyErr = copyIntrabcBlock(dst, sx, sy, startX, startY, bw, bh)
		}
		if copyErr != nil {
			return fmt.Errorf("%w (%d,%d -> %d,%d %dx%d)", copyErr, sx, sy, startX, startY, bw, bh)
		}
		if plane == 0 {
			t.maxLumaW = startX + stepX*4
			t.maxLumaH = startY + stepY*4
		}
		if !t.skip {
			if err := t.coeffsAndReconstruct(plane, startX, startY, txSz); err != nil {
				return err
			}
		}
		for i := 0; i < stepY; i++ {
			for j := 0; j < stepX; j++ {
				t.setLoopfilterTxSize(plane, (subBlockMiRow>>subY)+i, (subBlockMiCol>>subX)+j, txSz)
				t.blockDecoded.set(plane, (subBlockMiRow>>subY)+i, (subBlockMiCol>>subX)+j, true)
			}
		}
		return nil
	}

	// An intra frame never sets is_inter, so transform_block always takes the
	// prediction branch of 5.11.35 and never the inter path.
	usePalette := (plane == 0 && t.paletteSizeY > 0) || (plane != 0 && t.paletteSizeUV > 0)
	if usePalette {
		palette := t.paletteColorsY[:t.paletteSizeY]
		m := &t.colorMapY
		switch plane {
		case 1:
			palette = t.paletteColorsU[:t.paletteSizeUV]
			m = &t.colorMapUV
		case 2:
			palette = t.paletteColorsV[:t.paletteSizeUV]
			m = &t.colorMapUV
		}
		PredictPalette(dst, startX, startY, x, y, txSz, palette, m)
	} else {
		isCfl := plane > 0 && t.uvMode == UV_CFL_PRED
		mode := t.yMode
		if plane != 0 {
			mode = t.uvMode
			if isCfl {
				mode = DC_PRED
			}
		}
		angleDelta := t.angleDeltaY
		if plane != 0 {
			angleDelta = t.angleDeltaU
		}
		haveLeft := t.availL
		haveAbove := t.availU
		if plane != 0 {
			haveLeft = t.availLChroma
			haveAbove = t.availUChroma
		}
		p := IntraParams{
			Plane:                 plane,
			X:                     startX,
			Y:                     startY,
			Log2W:                 Tx_Width_Log2[txSz],
			Log2H:                 Tx_Height_Log2[txSz],
			HaveLeft:              haveLeft || x > 0,
			HaveAbove:             haveAbove || y > 0,
			HaveAboveRight:        t.blockDecoded.get(plane, (subBlockMiRow>>subY)-1, (subBlockMiCol>>subX)+stepX),
			HaveBelowLeft:         t.blockDecoded.get(plane, (subBlockMiRow>>subY)+stepY, (subBlockMiCol>>subX)-1),
			Mode:                  mode,
			AngleDelta:            angleDelta,
			UseFilterIntra:        plane == 0 && t.useFilterIntra,
			FilterIntraMode:       t.filterIntraMode,
			FilterType:            t.getFilterType(plane),
			EnableIntraEdgeFilter: t.fs.seq.EnableIntraEdgeFilter,
			MaxX:                  maxX - 1,
			MaxY:                  maxY - 1,
			BitDepth:              t.fs.bitDepth,
		}
		PredictIntra(dst, &p, &t.is)
		if isCfl {
			alpha := t.cflAlphaU
			if plane == 2 {
				alpha = t.cflAlphaV
			}
			cp := CflParams{
				StartX:   startX,
				StartY:   startY,
				TxSz:     txSz,
				Alpha:    alpha,
				SubX:     t.fs.subX,
				SubY:     t.fs.subY,
				MaxLumaW: t.maxLumaW,
				MaxLumaH: t.maxLumaH,
				BitDepth: t.fs.bitDepth,
			}
			PredictChromaFromLuma(dst, &t.fs.curr[0], &cp, &t.is)
		}
	}
	if plane == 0 {
		t.maxLumaW = startX + stepX*4
		t.maxLumaH = startY + stepY*4
	}

	if !t.skip {
		if err := t.coeffsAndReconstruct(plane, startX, startY, txSz); err != nil {
			return err
		}
	}

	for i := 0; i < stepY; i++ {
		for j := 0; j < stepX; j++ {
			t.setLoopfilterTxSize(plane, (row>>subY)+i, (col>>subX)+j, txSz)
			t.blockDecoded.set(plane, (subBlockMiRow>>subY)+i, (subBlockMiCol>>subX)+j, true)
		}
	}
	return nil
}

func (t *tileDecoder) setLoopfilterTxSize(plane, row, col int, txSz TxSize) {
	if plane < 0 || plane >= MAX_PLANES {
		return
	}
	stride := t.fs.lfTxStride[plane]
	if stride <= 0 || row < 0 || col < 0 || col >= stride || row >= t.fs.lfTxRows[plane] {
		return
	}
	i := row*stride + col
	if i >= 0 && i < len(t.fs.lfTxSizes[plane]) {
		t.fs.lfTxSizes[plane][i] = txSz
	}
}

// getQIndex implements get_qindex, section 7.12.2.
func (t *tileDecoder) getQIndex(ignoreDeltaQ bool) int {
	fh := t.fs.fh
	if t.segFeatureActive(SEG_LVL_ALT_Q) {
		data := int(fh.FeatureData[t.segmentID][SEG_LVL_ALT_Q])
		qindex := int(fh.BaseQIdx) + data
		if !ignoreDeltaQ && fh.DeltaQPresent {
			qindex = t.currentQIndex + data
		}
		return clip3(0, 255, qindex)
	}
	if !ignoreDeltaQ && fh.DeltaQPresent {
		return t.currentQIndex
	}
	return int(fh.BaseQIdx)
}

// coeffsAndReconstruct reads one transform block's coefficients (5.11.39) and,
// when they are not all zero, runs the reconstruct process of section 7.12.3.
func (t *tileDecoder) coeffsAndReconstruct(plane, startX, startY int, txSz TxSize) error {
	fh := t.fs.fh
	b := CoeffBlock{
		Plane:           plane,
		X4:              startX >> 2,
		Y4:              startY >> 2,
		MiRow:           t.miRow,
		MiCol:           t.miCol,
		TxSz:            txSz,
		BlockSize:       t.miSize,
		SubX:            t.fs.subX,
		SubY:            t.fs.subY,
		IsInter:         t.isInter,
		Lossless:        t.lossless,
		ReducedTxSet:    fh.ReducedTxSet,
		YMode:           t.yMode,
		UVMode:          t.uvMode,
		UseFilterIntra:  t.useFilterIntra,
		FilterIntraMode: int(t.filterIntraMode),
		SegQIndex:       t.getQIndex(true),
	}
	if t.isInter && plane > 0 && t.fs.txTypes != nil {
		// compute_tx_type of a chroma block reuses the luma transform type of
		// the same block, so the luma leaves must record theirs first.
		b.TxTypeAt = t.fs.txTypeAt
	}
	quant := t.residualBuf[:]
	eob, _, txType, err := ReadCoeffs(t.r, t.cdf, t.cs, &b, quant, residualStride)
	if err == nil && plane == 0 && t.fs.txTypes != nil {
		w4 := Tx_Width[txSz] >> MI_SIZE_LOG2
		h4 := Tx_Height[txSz] >> MI_SIZE_LOG2
		for i := 0; i < h4; i++ {
			for j := 0; j < w4; j++ {
				// The leaf's own position, not the block's: a transform tree
				// writes one entry per leaf, and using the block origin here
				// lets the last leaf overwrite the type of the first.
				rr, cc := b.Y4+i, b.X4+j
				if t.fs.miInside(rr, cc) {
					t.fs.txTypes[t.fs.miIndex(rr, cc)] = txType
				}
			}
		}
	}
	if err != nil {
		return err
	}
	if eob <= 0 {
		return nil
	}
	return t.reconstruct(plane, startX, startY, txSz, txType)
}

// reconstruct implements the reconstruct process of section 7.12.3.
func (t *tileDecoder) reconstruct(plane, x, y int, txSz TxSize, txType TxType) error {
	fh := t.fs.fh
	deltaQDc, deltaQAc := 0, 0
	switch plane {
	case 0:
		deltaQDc = fh.DeltaQYDc
	case 1:
		deltaQDc, deltaQAc = fh.DeltaQUDc, fh.DeltaQUAc
	default:
		deltaQDc, deltaQAc = fh.DeltaQVDc, fh.DeltaQVAc
	}
	qmLevel := 15
	if plane < 3 && t.segmentID >= 0 && t.segmentID < MAX_SEGMENTS {
		qmLevel = int(fh.SegQMLevel[plane][t.segmentID])
	}
	dp := PlaneDequantParams(plane, t.getQIndex(false), deltaQDc, deltaQAc,
		t.fs.bitDepth, qmLevel, fh.UsingQmatrix)

	quant := t.residualBuf[:]
	if err := Dequant(quant, residualStride, txSz, txType, dp); err != nil {
		return err
	}
	if err := InverseTransform(quant, residualStride, txSz, txType, t.fs.bitDepth, t.lossless); err != nil {
		return err
	}

	flipUD, flipLR := TxTypeFlips(txType)
	w := Tx_Width[txSz]
	h := Tx_Height[txSz]
	dst := &t.fs.curr[plane]
	for i := 0; i < h; i++ {
		for j := 0; j < w; j++ {
			xx := j
			if flipLR {
				xx = w - j - 1
			}
			yy := i
			if flipUD {
				yy = h - i - 1
			}
			v := dst.Sample(x+xx, y+yy) + quant[i*residualStride+j]
			dst.SetSample(x+xx, y+yy, predClip1(v, t.fs.bitDepth))
		}
	}
	return nil
}

// getFilterType implements the intra filter type process, section 7.11.2.8.
func (t *tileDecoder) getFilterType(plane int) int {
	aboveSmooth := false
	leftSmooth := false

	avail := t.availU
	if plane != 0 {
		avail = t.availUChroma
	}
	if avail {
		r := t.miRow - 1
		c := t.miCol
		if plane > 0 {
			if t.fs.subX == 1 && (t.miCol&1) == 0 {
				c++
			}
			if t.fs.subY == 1 && (t.miRow&1) != 0 {
				r--
			}
		}
		aboveSmooth = t.isSmooth(r, c, plane)
	}

	avail = t.availL
	if plane != 0 {
		avail = t.availLChroma
	}
	if avail {
		r := t.miRow
		c := t.miCol - 1
		if plane > 0 {
			if t.fs.subX == 1 && (t.miCol&1) != 0 {
				c--
			}
			if t.fs.subY == 1 && (t.miRow&1) == 0 {
				r++
			}
		}
		leftSmooth = t.isSmooth(r, c, plane)
	}

	if aboveSmooth || leftSmooth {
		return 1
	}
	return 0
}

// isSmooth is the function of the same name in section 7.11.2.8.
func (t *tileDecoder) isSmooth(row, col, plane int) bool {
	var mode PredictionMode
	if plane == 0 {
		mode = t.fs.yModeAt(row, col)
	} else {
		if !t.fs.miInside(row, col) {
			return false
		}
		if t.fs.refFrame0[t.fs.miIndex(row, col)] > refIntraFrame {
			return false
		}
		mode = t.fs.uvModeAt(row, col)
	}
	return mode == SMOOTH_PRED || mode == SMOOTH_V_PRED || mode == SMOOTH_H_PRED
}
