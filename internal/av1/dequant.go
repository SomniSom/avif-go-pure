// Dequantization, AV1 specification sections 7.12.2 and 7.12.3.
package av1

import "github.com/SeriousBug/avif-go-pure/internal/av1/tables"

// DcQ is dc_q( b ) from section 7.12.2.
func DcQ(b, bitDepth int) int32 {
	return tables.Dc_Qlookup[(bitDepth-8)>>1][clip3i32(0, 255, int32(b))]
}

// AcQ is ac_q( b ) from section 7.12.2.
func AcQ(b, bitDepth int) int32 {
	return tables.Ac_Qlookup[(bitDepth-8)>>1][clip3i32(0, 255, int32(b))]
}

// DequantParams carries the per-plane quantizer state that section 7.12.3
// reads out of the frame header and the segmentation data.
type DequantParams struct {
	// Qindex is get_qindex( 0, segment_id ), section 7.12.2.
	Qindex int
	// DeltaQDc is DeltaQYDc, DeltaQUDc or DeltaQVDc for the plane.
	DeltaQDc int
	// DeltaQAc is DeltaQUAc or DeltaQVAc, and is 0 for the luma plane.
	DeltaQAc int
	BitDepth int
	// Qm is Quantizer_Matrix[ SegQMLevel[ plane ][ segment_id ] ][ plane > 0 ],
	// or nil when the quantizer matrix path does not apply. Section 7.12.3
	// leaves the matrix out when using_qmatrix is 0 or the level is 15, and
	// the caller signals that by passing nil.
	Qm []uint8
}

// PlaneDequantParams builds the parameters for one plane. deltaQDc and
// deltaQAc are the DeltaQ*Dc and DeltaQ*Ac values for that plane, qmLevel is
// SegQMLevel[ plane ][ segment_id ], and usingQMatrix is the frame header
// flag. Section 7.12.2 and section 7.12.3 step 1b.
func PlaneDequantParams(plane int, qindex, deltaQDc, deltaQAc, bitDepth, qmLevel int, usingQMatrix bool) DequantParams {
	p := DequantParams{
		Qindex:   qindex,
		DeltaQDc: deltaQDc,
		DeltaQAc: deltaQAc,
		BitDepth: bitDepth,
	}
	if usingQMatrix && qmLevel < 15 && qmLevel >= 0 {
		idx := 0
		if plane > 0 {
			idx = 1
		}
		p.Qm = tables.Quantizer_Matrix[qmLevel][idx][:]
	}
	return p
}

// dqDenom is the dqDenom variable of section 7.12.3.
func dqDenom(txSz TxSize) int64 {
	switch txSz {
	case TX_32X32, TX_16X32, TX_32X16, TX_16X64, TX_64X16:
		return 2
	case TX_64X64, TX_32X64, TX_64X32:
		return 4
	default:
		return 1
	}
}

// Dequant performs steps 1a to 1f of the reconstruct process, section 7.12.3.
//
// coeffs holds the Quant array on entry as Quant[ i * tw + j ] at
// coeffs[ i*stride + j ], where tw is Min( 32, width ) and the populated
// region is th x tw with th equal to Min( 32, height ). The same elements
// receive Dequant[ i ][ j ] on return, which is the layout
// InverseTransform reads.
func Dequant(coeffs []int32, stride int, txSz TxSize, txType TxType, p DequantParams) error {
	if int(txSz) >= TX_SIZES_ALL || int(txType) >= TX_TYPES {
		return ErrBitstream
	}
	if p.BitDepth != 8 && p.BitDepth != 10 && p.BitDepth != 12 {
		return ErrUnsupported
	}
	log2W := Tx_Width_Log2[txSz]
	log2H := Tx_Height_Log2[txSz]
	tw := 1 << log2W
	if tw > 32 {
		tw = 32
	}
	th := 1 << log2H
	if th > 32 {
		th = 32
	}
	if stride < tw || len(coeffs) < (th-1)*stride+tw {
		return ErrBitstream
	}

	denom := dqDenom(txSz)
	dcQ := int64(DcQ(p.Qindex+p.DeltaQDc, p.BitDepth))
	acQ := int64(AcQ(p.Qindex+p.DeltaQAc, p.BitDepth))
	useQm := p.Qm != nil && txType < IDTX
	qmBase := int(tables.Qm_Offset[txSz])
	lo := -(int32(1) << (7 + p.BitDepth))
	hi := (int32(1) << (7 + p.BitDepth)) - 1

	for i := 0; i < th; i++ {
		for j := 0; j < tw; j++ {
			q := acQ
			if i == 0 && j == 0 {
				q = dcQ
			}
			q2 := q
			if useQm {
				m := int64(p.Qm[qmBase+i*tw+j])
				q2 = round2i64(q*m, 5)
			}
			dq := int64(coeffs[i*stride+j]) * q2
			sign := int64(1)
			if dq < 0 {
				sign = -1
				dq = -dq
			}
			dq2 := sign * (dq & 0xFFFFFF) / denom
			coeffs[i*stride+j] = clip3i32(lo, hi, int32(dq2))
		}
	}
	return nil
}
