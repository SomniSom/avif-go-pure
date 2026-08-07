package av1

import "github.com/SeriousBug/avif-go-pure/internal/av1/tables"

// Plane is a view of one reconstructed frame plane. Samples are uint16 at every
// bit depth so a single set of predictors covers 8, 10 and 12 bit; the output
// stage narrows back to 8 bit when the sequence calls for it.
type Plane struct {
	Pixels []uint16
	Stride int
	Width  int
	Height int
}

// Sample reads a reconstructed sample. Out of range coordinates return 0
// instead of panicking; section 7.11.2 never reads them when the availability
// flags are consistent with the frame geometry.
func (p *Plane) Sample(x, y int) int32 {
	if p == nil || x < 0 || y < 0 || x >= p.Width || y >= p.Height {
		return 0
	}
	i := y*p.Stride + x
	if i < 0 || i >= len(p.Pixels) {
		return 0
	}
	return int32(p.Pixels[i])
}

// SetSample writes a predicted sample, ignoring out of range coordinates.
func (p *Plane) SetSample(x, y int, v int32) {
	if p == nil || x < 0 || y < 0 || x >= p.Width || y >= p.Height {
		return
	}
	i := y*p.Stride + x
	if i < 0 || i >= len(p.Pixels) {
		return
	}
	p.Pixels[i] = uint16(v)
}

// The spec indexes AboveRow and LeftCol from -1, and from -2 once the edge has
// been upsampled, so the backing array carries a fixed offset. Upsampling
// doubles the w+h samples of an edge, hence the factor of two.
const (
	intraEdgeOffset = 4
	intraEdgeLen    = intraEdgeOffset + 2*(MAX_TX_SIZE+MAX_TX_SIZE) + 4

	// 7.11.2.12 states sz is never above 129; 7.11.2.11 needs numPx+3.
	intraEdgeWorkLen = 160
)

// IntraScratch holds the per-call working buffers so prediction allocates
// nothing. A single instance is reused for every transform block of a tile.
type IntraScratch struct {
	aboveBuf [intraEdgeLen]int32
	leftBuf  [intraEdgeLen]int32
	pred     [MAX_TX_SIZE * MAX_TX_SIZE]int32
	edge     [intraEdgeWorkLen]int32
	dup      [intraEdgeWorkLen]int32
}

// edgeArray gives the spec's negative indexing over a scratch buffer. Reads and
// writes outside the buffer are dropped rather than panicking.
type edgeArray struct {
	buf []int32
}

func (e edgeArray) get(i int) int32 {
	i += intraEdgeOffset
	if i < 0 || i >= len(e.buf) {
		return 0
	}
	return e.buf[i]
}

func (e edgeArray) set(i int, v int32) {
	i += intraEdgeOffset
	if i < 0 || i >= len(e.buf) {
		return
	}
	e.buf[i] = v
}

// IntraParams describes one call to predict_intra, section 7.11.2.1.
type IntraParams struct {
	Plane int
	// X and Y locate the top left sample of the transform block in the plane.
	X, Y int
	// Log2W and Log2H give the size of the region to predict.
	Log2W, Log2H int

	HaveLeft       bool
	HaveAbove      bool
	HaveAboveRight bool
	HaveBelowLeft  bool

	Mode PredictionMode
	// AngleDelta is AngleDeltaY for plane 0 and AngleDeltaUV otherwise.
	AngleDelta int

	UseFilterIntra  bool
	FilterIntraMode FilterIntraMode

	// FilterType is the output of the intra filter type process, 7.11.2.8. The
	// tile decoder computes it because it depends on neighbouring block modes.
	FilterType            int
	EnableIntraEdgeFilter bool

	// MaxX and MaxY are the largest valid coordinates for this plane,
	// ( ( MiCols * MI_SIZE ) >> subsampling_x ) - 1 and its row equivalent.
	MaxX, MaxY int

	BitDepth int
}

type intraCtx struct {
	above    edgeArray
	left     edgeArray
	s        *IntraScratch
	bitDepth int
	w, h     int
}

// PredictIntra implements the intra prediction process of section 7.11.2.1,
// writing the predicted transform block back into dst.
func PredictIntra(dst *Plane, p *IntraParams, s *IntraScratch) {
	if dst == nil || p == nil || s == nil {
		return
	}
	log2W := predClip3(0, 6, p.Log2W)
	log2H := predClip3(0, 6, p.Log2H)
	w := 1 << log2W
	h := 1 << log2H
	bitDepth := p.BitDepth
	if bitDepth < 8 || bitDepth > 12 {
		bitDepth = 8
	}
	base := int32(1) << (bitDepth - 1)

	c := intraCtx{
		above:    edgeArray{buf: s.aboveBuf[:]},
		left:     edgeArray{buf: s.leftBuf[:]},
		s:        s,
		bitDepth: bitDepth,
		w:        w,
		h:        h,
	}

	// AboveRow[ i ] for i = 0..w+h-1.
	switch {
	case !p.HaveAbove && p.HaveLeft:
		v := dst.Sample(p.X-1, p.Y)
		for i := 0; i < w+h; i++ {
			c.above.set(i, v)
		}
	case !p.HaveAbove && !p.HaveLeft:
		for i := 0; i < w+h; i++ {
			c.above.set(i, base-1)
		}
	default:
		aboveLimit := p.X + w - 1
		if p.HaveAboveRight {
			aboveLimit = p.X + 2*w - 1
		}
		aboveLimit = min(p.MaxX, aboveLimit)
		for i := 0; i < w+h; i++ {
			c.above.set(i, dst.Sample(min(aboveLimit, p.X+i), p.Y-1))
		}
	}

	// LeftCol[ i ] for i = 0..w+h-1.
	switch {
	case !p.HaveLeft && p.HaveAbove:
		v := dst.Sample(p.X, p.Y-1)
		for i := 0; i < w+h; i++ {
			c.left.set(i, v)
		}
	case !p.HaveLeft && !p.HaveAbove:
		for i := 0; i < w+h; i++ {
			c.left.set(i, base+1)
		}
	default:
		leftLimit := p.Y + h - 1
		if p.HaveBelowLeft {
			leftLimit = p.Y + 2*h - 1
		}
		leftLimit = min(p.MaxY, leftLimit)
		for i := 0; i < w+h; i++ {
			c.left.set(i, dst.Sample(p.X-1, min(leftLimit, p.Y+i)))
		}
	}

	// AboveRow[ -1 ], and LeftCol[ -1 ] which copies it.
	var corner int32
	switch {
	case p.HaveAbove && p.HaveLeft:
		corner = dst.Sample(p.X-1, p.Y-1)
	case p.HaveAbove:
		corner = dst.Sample(p.X, p.Y-1)
	case p.HaveLeft:
		corner = dst.Sample(p.X-1, p.Y)
	default:
		corner = base
	}
	c.above.set(-1, corner)
	c.left.set(-1, corner)

	pred := s.pred[:w*h]
	switch {
	case p.Plane == 0 && p.UseFilterIntra:
		c.recursiveIntra(pred, p.FilterIntraMode)
	case isDirectionalMode(p.Mode):
		c.directionalIntra(pred, p)
	case p.Mode == SMOOTH_PRED || p.Mode == SMOOTH_V_PRED || p.Mode == SMOOTH_H_PRED:
		c.smoothIntra(pred, p.Mode, log2W, log2H)
	case p.Mode == DC_PRED:
		c.dcIntra(pred, p.HaveLeft, p.HaveAbove, log2W, log2H)
	default:
		c.paethIntra(pred)
	}

	for i := 0; i < h; i++ {
		for j := 0; j < w; j++ {
			dst.SetSample(p.X+j, p.Y+i, pred[i*w+j])
		}
	}
}

// isDirectionalMode implements section 5.11.44.
func isDirectionalMode(mode PredictionMode) bool {
	return mode >= V_PRED && mode <= D67_PRED
}

// paethIntra implements the basic intra prediction process, section 7.11.2.2.
func (c *intraCtx) paethIntra(pred []int32) {
	topLeft := c.above.get(-1)
	for i := 0; i < c.h; i++ {
		leftCol := c.left.get(i)
		for j := 0; j < c.w; j++ {
			aboveRow := c.above.get(j)
			base := aboveRow + leftCol - topLeft
			pLeft := predAbs(base - leftCol)
			pTop := predAbs(base - aboveRow)
			pTopLeft := predAbs(base - topLeft)
			switch {
			case pLeft <= pTop && pLeft <= pTopLeft:
				pred[i*c.w+j] = leftCol
			case pTop <= pTopLeft:
				pred[i*c.w+j] = aboveRow
			default:
				pred[i*c.w+j] = topLeft
			}
		}
	}
}

// recursiveIntra implements the recursive intra prediction process, section
// 7.11.2.3.
func (c *intraCtx) recursiveIntra(pred []int32, mode FilterIntraMode) {
	if int(mode) >= len(tables.Intra_Filter_Taps) {
		return
	}
	taps := &tables.Intra_Filter_Taps[mode]
	w4 := c.w >> 2
	h2 := c.h >> 1
	var p [7]int32
	for i2 := 0; i2 < h2; i2++ {
		for j4 := 0; j4 < w4; j4++ {
			for i := 0; i < 7; i++ {
				if i < 5 {
					switch {
					case i2 == 0:
						p[i] = c.above.get((j4 << 2) + i - 1)
					case j4 == 0 && i == 0:
						p[i] = c.left.get((i2 << 1) - 1)
					default:
						p[i] = c.predAt(pred, (i2<<1)-1, (j4<<2)+i-1)
					}
				} else {
					if j4 == 0 {
						p[i] = c.left.get((i2 << 1) + i - 5)
					} else {
						p[i] = c.predAt(pred, (i2<<1)+i-5, (j4<<2)-1)
					}
				}
			}
			for i1 := 0; i1 < 2; i1++ {
				for j1 := 0; j1 < 4; j1++ {
					var pr int32
					row := &taps[(i1<<2)+j1]
					for i := 0; i < 7; i++ {
						pr += row[i] * p[i]
					}
					c.setPredAt(pred, (i2<<1)+i1, (j4<<2)+j1,
						predClip1(predRound2Signed(pr, INTRA_FILTER_SCALE_BITS), c.bitDepth))
				}
			}
		}
	}
}

func (c *intraCtx) predAt(pred []int32, i, j int) int32 {
	if i < 0 || j < 0 || i >= c.h || j >= c.w {
		return 0
	}
	return pred[i*c.w+j]
}

func (c *intraCtx) setPredAt(pred []int32, i, j int, v int32) {
	if i < 0 || j < 0 || i >= c.h || j >= c.w {
		return
	}
	pred[i*c.w+j] = v
}

// directionalIntra implements the directional intra prediction process,
// section 7.11.2.4.
func (c *intraCtx) directionalIntra(pred []int32, p *IntraParams) {
	w, h := c.w, c.h
	angleDelta := predClip3(-MAX_ANGLE_DELTA, MAX_ANGLE_DELTA, p.AngleDelta)
	pAngle := 0
	if int(p.Mode) < len(Mode_To_Angle) {
		pAngle = Mode_To_Angle[p.Mode] + angleDelta*ANGLE_STEP
	}

	upsampleAbove, upsampleLeft := 0, 0
	filterType := 0
	if p.EnableIntraEdgeFilter {
		if pAngle != 90 && pAngle != 180 {
			if pAngle > 90 && pAngle < 180 && (w+h) >= 24 {
				v := c.filterCorner()
				c.left.set(-1, v)
				c.above.set(-1, v)
			}
			if p.FilterType != 0 {
				filterType = 1
			}
			if p.HaveAbove {
				strength := intraEdgeFilterStrength(w, h, filterType, pAngle-90)
				numPx := min(w, p.MaxX-p.X+1)
				if pAngle < 90 {
					numPx += h
				}
				c.intraEdgeFilter(numPx+1, strength, 0)
			}
			if p.HaveLeft {
				strength := intraEdgeFilterStrength(w, h, filterType, pAngle-180)
				numPx := min(h, p.MaxY-p.Y+1)
				if pAngle > 180 {
					numPx += w
				}
				c.intraEdgeFilter(numPx+1, strength, 1)
			}
		}
		upsampleAbove = useIntraEdgeUpsample(w, h, filterType, pAngle-90)
		numPx := w
		if pAngle < 90 {
			numPx += h
		}
		if upsampleAbove == 1 {
			c.intraEdgeUpsample(numPx, 0)
		}
		upsampleLeft = useIntraEdgeUpsample(w, h, filterType, pAngle-180)
		numPx = h
		if pAngle > 180 {
			numPx += w
		}
		if upsampleLeft == 1 {
			c.intraEdgeUpsample(numPx, 1)
		}
	}

	var dx, dy int32
	switch {
	case pAngle < 90:
		dx = drIntraDerivative(pAngle)
	case pAngle > 90 && pAngle < 180:
		dx = drIntraDerivative(180 - pAngle)
	}
	switch {
	case pAngle > 90 && pAngle < 180:
		dy = drIntraDerivative(pAngle - 90)
	case pAngle > 180:
		dy = drIntraDerivative(270 - pAngle)
	}

	switch {
	case pAngle < 90:
		maxBaseX := (w + h - 1) << upsampleAbove
		for i := 0; i < h; i++ {
			idx := int32(i+1) * dx
			shift := ((idx << upsampleAbove) >> 1) & 0x1F
			for j := 0; j < w; j++ {
				b := int(idx>>(6-upsampleAbove)) + (j << upsampleAbove)
				if b < maxBaseX {
					pred[i*w+j] = predRound2(c.above.get(b)*(32-shift)+c.above.get(b+1)*shift, 5)
				} else {
					pred[i*w+j] = c.above.get(maxBaseX)
				}
			}
		}
	case pAngle > 90 && pAngle < 180:
		for i := 0; i < h; i++ {
			for j := 0; j < w; j++ {
				idx := int32(j<<6) - int32(i+1)*dx
				b := int(idx >> (6 - upsampleAbove))
				if b >= -(1 << upsampleAbove) {
					shift := ((idx << upsampleAbove) >> 1) & 0x1F
					pred[i*w+j] = predRound2(c.above.get(b)*(32-shift)+c.above.get(b+1)*shift, 5)
				} else {
					idx = int32(i<<6) - int32(j+1)*dy
					b = int(idx >> (6 - upsampleLeft))
					shift := ((idx << upsampleLeft) >> 1) & 0x1F
					pred[i*w+j] = predRound2(c.left.get(b)*(32-shift)+c.left.get(b+1)*shift, 5)
				}
			}
		}
	case pAngle > 180:
		for j := 0; j < w; j++ {
			idx := int32(j+1) * dy
			shift := ((idx << upsampleLeft) >> 1) & 0x1F
			for i := 0; i < h; i++ {
				b := int(idx>>(6-upsampleLeft)) + (i << upsampleLeft)
				pred[i*w+j] = predRound2(c.left.get(b)*(32-shift)+c.left.get(b+1)*shift, 5)
			}
		}
	case pAngle == 90:
		for i := 0; i < h; i++ {
			for j := 0; j < w; j++ {
				pred[i*w+j] = c.above.get(j)
			}
		}
	case pAngle == 180:
		for i := 0; i < h; i++ {
			v := c.left.get(i)
			for j := 0; j < w; j++ {
				pred[i*w+j] = v
			}
		}
	}
}

func drIntraDerivative(angle int) int32 {
	if angle < 0 || angle >= len(tables.Dr_Intra_Derivative) {
		return 0
	}
	return tables.Dr_Intra_Derivative[angle]
}

// dcIntra implements the DC intra prediction process, section 7.11.2.5.
func (c *intraCtx) dcIntra(pred []int32, haveLeft, haveAbove bool, log2W, log2H int) {
	w, h := c.w, c.h
	var v int32
	switch {
	case haveLeft && haveAbove:
		var sum int32
		for k := 0; k < h; k++ {
			sum += c.left.get(k)
		}
		for k := 0; k < w; k++ {
			sum += c.above.get(k)
		}
		sum += int32((w + h) >> 1)
		v = sum / int32(w+h)
	case haveLeft:
		var sum int32
		for k := 0; k < h; k++ {
			sum += c.left.get(k)
		}
		v = predClip1((sum+int32(h>>1))>>log2H, c.bitDepth)
	case haveAbove:
		var sum int32
		for k := 0; k < w; k++ {
			sum += c.above.get(k)
		}
		v = predClip1((sum+int32(w>>1))>>log2W, c.bitDepth)
	default:
		v = int32(1) << (c.bitDepth - 1)
	}
	for i := range pred {
		pred[i] = v
	}
}

// smWeights returns the Sm_Weights table selected by a log2 dimension, per the
// tables in section 7.11.2.6.
func smWeights(log2 int) []int32 {
	switch log2 {
	case 2:
		return tables.Sm_Weights_Tx_4x4[:]
	case 3:
		return tables.Sm_Weights_Tx_8x8[:]
	case 4:
		return tables.Sm_Weights_Tx_16x16[:]
	case 5:
		return tables.Sm_Weights_Tx_32x32[:]
	case 6:
		return tables.Sm_Weights_Tx_64x64[:]
	}
	return nil
}

func weightAt(t []int32, i int) int32 {
	if i < 0 || i >= len(t) {
		return 0
	}
	return t[i]
}

// smoothIntra implements the smooth intra prediction process, section 7.11.2.6.
func (c *intraCtx) smoothIntra(pred []int32, mode PredictionMode, log2W, log2H int) {
	w, h := c.w, c.h
	switch mode {
	case SMOOTH_PRED:
		smWeightsX := smWeights(log2W)
		smWeightsY := smWeights(log2H)
		belowPred := c.left.get(h - 1)
		rightPred := c.above.get(w - 1)
		for i := 0; i < h; i++ {
			wy := weightAt(smWeightsY, i)
			leftCol := c.left.get(i)
			for j := 0; j < w; j++ {
				wx := weightAt(smWeightsX, j)
				smoothPred := wy*c.above.get(j) +
					(256-wy)*belowPred +
					wx*leftCol +
					(256-wx)*rightPred
				pred[i*w+j] = predRound2(smoothPred, 9)
			}
		}
	case SMOOTH_V_PRED:
		sm := smWeights(log2H)
		belowPred := c.left.get(h - 1)
		for i := 0; i < h; i++ {
			wy := weightAt(sm, i)
			for j := 0; j < w; j++ {
				pred[i*w+j] = predRound2(wy*c.above.get(j)+(256-wy)*belowPred, 8)
			}
		}
	default:
		sm := smWeights(log2W)
		rightPred := c.above.get(w - 1)
		for i := 0; i < h; i++ {
			leftCol := c.left.get(i)
			for j := 0; j < w; j++ {
				wx := weightAt(sm, j)
				pred[i*w+j] = predRound2(wx*leftCol+(256-wx)*rightPred, 8)
			}
		}
	}
}

// filterCorner implements the filter corner process, section 7.11.2.7.
func (c *intraCtx) filterCorner() int32 {
	s := c.left.get(0)*5 + c.above.get(-1)*6 + c.above.get(0)*5
	return predRound2(s, 4)
}

// intraEdgeFilterStrength implements the intra edge filter strength selection
// process, section 7.11.2.9.
func intraEdgeFilterStrength(w, h, filterType, delta int) int {
	d := delta
	if d < 0 {
		d = -d
	}
	blkWh := w + h
	strength := 0
	if filterType == 0 {
		switch {
		case blkWh <= 8:
			if d >= 56 {
				strength = 1
			}
		case blkWh <= 12:
			if d >= 40 {
				strength = 1
			}
		case blkWh <= 16:
			if d >= 40 {
				strength = 1
			}
		case blkWh <= 24:
			if d >= 8 {
				strength = 1
			}
			if d >= 16 {
				strength = 2
			}
			if d >= 32 {
				strength = 3
			}
		case blkWh <= 32:
			strength = 1
			if d >= 4 {
				strength = 2
			}
			if d >= 32 {
				strength = 3
			}
		default:
			strength = 3
		}
	} else {
		switch {
		case blkWh <= 8:
			if d >= 40 {
				strength = 1
			}
			if d >= 64 {
				strength = 2
			}
		case blkWh <= 16:
			if d >= 20 {
				strength = 1
			}
			if d >= 48 {
				strength = 2
			}
		case blkWh <= 24:
			if d >= 4 {
				strength = 3
			}
		default:
			strength = 3
		}
	}
	return strength
}

// useIntraEdgeUpsample implements the intra edge upsample selection process,
// section 7.11.2.10.
func useIntraEdgeUpsample(w, h, filterType, delta int) int {
	d := delta
	if d < 0 {
		d = -d
	}
	blkWh := w + h
	if d <= 0 || d >= 40 {
		return 0
	}
	if filterType == 0 {
		if blkWh <= 16 {
			return 1
		}
		return 0
	}
	if blkWh <= 8 {
		return 1
	}
	return 0
}

// intraEdgeUpsample implements the intra edge upsample process, section
// 7.11.2.11.
func (c *intraCtx) intraEdgeUpsample(numPx, dir int) {
	if numPx <= 0 || numPx+3 > len(c.s.dup) {
		return
	}
	buf := c.above
	if dir == 1 {
		buf = c.left
	}
	dup := c.s.dup[:numPx+3]
	dup[0] = buf.get(-1)
	for i := -1; i < numPx; i++ {
		dup[i+2] = buf.get(i)
	}
	dup[numPx+2] = buf.get(numPx - 1)

	buf.set(-2, dup[0])
	for i := 0; i < numPx; i++ {
		s := -dup[i] + 9*dup[i+1] + 9*dup[i+2] - dup[i+3]
		s = predClip1(predRound2(s, 4), c.bitDepth)
		buf.set(2*i-1, s)
		buf.set(2*i, dup[i+2])
	}
}

// intraEdgeFilter implements the intra edge filter process, section 7.11.2.12.
func (c *intraCtx) intraEdgeFilter(sz, strength, left int) {
	if strength <= 0 || strength > len(tables.Intra_Edge_Kernel) || sz <= 0 {
		return
	}
	if sz > len(c.s.edge) {
		sz = len(c.s.edge)
	}
	buf := c.above
	if left == 1 {
		buf = c.left
	}
	edge := c.s.edge[:sz]
	for i := 0; i < sz; i++ {
		edge[i] = buf.get(i - 1)
	}
	kernel := &tables.Intra_Edge_Kernel[strength-1]
	for i := 1; i < sz; i++ {
		var s int32
		for j := 0; j < INTRA_EDGE_TAPS; j++ {
			k := predClip3(0, sz-1, i-2+j)
			s += kernel[j] * edge[k]
		}
		buf.set(i-1, (s+8)>>4)
	}
}

// CflParams describes one call to predict_chroma_from_luma, section 7.11.5.
type CflParams struct {
	// StartX and StartY locate the transform block in the chroma plane.
	StartX, StartY int
	TxSz           TxSize
	// Alpha is CflAlphaU for plane 1 and CflAlphaV for plane 2.
	Alpha int
	SubX  int
	SubY  int
	// MaxLumaW and MaxLumaH bound the reconstructed luma region, as set by the
	// residual syntax of section 5.11.34.
	MaxLumaW, MaxLumaH int
	BitDepth           int
}

// PredictChromaFromLuma implements the predict chroma from luma process,
// section 7.11.5. dst must already hold the DC prediction for the block.
func PredictChromaFromLuma(dst *Plane, luma *Plane, p *CflParams, s *IntraScratch) {
	if dst == nil || luma == nil || p == nil || s == nil {
		return
	}
	if int(p.TxSz) >= TX_SIZES_ALL {
		return
	}
	w := Tx_Width[p.TxSz]
	h := Tx_Height[p.TxSz]
	if w*h > len(s.pred) {
		return
	}
	bitDepth := p.BitDepth
	if bitDepth < 8 || bitDepth > 12 {
		bitDepth = 8
	}
	subX := predClip3(0, 1, p.SubX)
	subY := predClip3(0, 1, p.SubY)

	l := s.pred[:w*h]
	var lumaAvg int32
	for i := 0; i < h; i++ {
		lumaY := (p.StartY + i) << subY
		lumaY = min(lumaY, p.MaxLumaH-(1<<subY))
		for j := 0; j < w; j++ {
			lumaX := (p.StartX + j) << subX
			lumaX = min(lumaX, p.MaxLumaW-(1<<subX))
			var t int32
			for dy := 0; dy <= subY; dy++ {
				for dx := 0; dx <= subX; dx++ {
					t += luma.Sample(lumaX+dx, lumaY+dy)
				}
			}
			v := t << (3 - subX - subY)
			l[i*w+j] = v
			lumaAvg += v
		}
	}
	lumaAvg = predRound2(lumaAvg, Tx_Width_Log2[p.TxSz]+Tx_Height_Log2[p.TxSz])

	alpha := int32(p.Alpha)
	for i := 0; i < h; i++ {
		for j := 0; j < w; j++ {
			dc := dst.Sample(p.StartX+j, p.StartY+i)
			scaledLuma := predRound2Signed(alpha*(l[i*w+j]-lumaAvg), 6)
			dst.SetSample(p.StartX+j, p.StartY+i, predClip1(dc+scaledLuma, bitDepth))
		}
	}
}

// Section 4.7 mathematical functions. The names carry a prefix so they do not
// collide with the transform and loop filter processes in this package.

func predRound2(x int32, n int) int32 {
	if n <= 0 {
		return x
	}
	return (x + (1 << (n - 1))) >> n
}

func predRound2Signed(x int32, n int) int32 {
	if x >= 0 {
		return predRound2(x, n)
	}
	return -predRound2(-x, n)
}

func predClip3(low, high, v int) int {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}

func predClip1(x int32, bitDepth int) int32 {
	if x < 0 {
		return 0
	}
	maxVal := int32(1)<<bitDepth - 1
	if x > maxVal {
		return maxVal
	}
	return x
}

func predAbs(x int32) int32 {
	if x < 0 {
		return -x
	}
	return x
}
