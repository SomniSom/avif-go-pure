package av1

import (
	"math/rand"
	"testing"
)

// frameWidthFromDenom applies 5.9.8: FrameWidth is derived from
// UpscaledWidth and SuperresDenom, not the other way round.
func frameWidthFromDenom(upscaledWidth, denom int) int {
	return (upscaledWidth*SUPERRES_NUM + (denom / 2)) / denom
}

func TestSuperresNoOpWhenDenominatorEqualsNumerator(t *testing.T) {
	const w, h = 61, 17
	rng := rand.New(rand.NewSource(3))
	src := lrFillPlane(w*h, func(int) uint16 { return uint16(rng.Intn(1024)) })
	dst := make([]uint16, w*h)
	g := SuperresGeometry{FrameWidth: w, UpscaledWidth: w, FrameHeight: h, MiCols: (w + 3) / 4, BitDepth: 10}
	SuperresUpscalePlane(dst, w, src, w, g, 0)
	for i := range dst {
		if dst[i] != src[i] {
			t.Fatalf("sample %d changed: got %d want %d", i, dst[i], src[i])
		}
	}
}

func TestSuperresConstantPlaneStaysConstant(t *testing.T) {
	for _, bitDepth := range []int{8, 10, 12} {
		maxVal := (1 << bitDepth) - 1
		for _, value := range []uint16{0, 1, uint16(maxVal / 3), uint16(maxVal)} {
			for denom := SUPERRES_DENOM_MIN; denom < SUPERRES_DENOM_MIN+SUPERRES_NUM; denom++ {
				const up, h = 97, 9
				fw := frameWidthFromDenom(up, denom)
				g := SuperresGeometry{
					FrameWidth: fw, UpscaledWidth: up, FrameHeight: h,
					MiCols: (fw + 3) / 4, BitDepth: bitDepth,
				}
				srcStride := ((fw + 3) / 4) * 4
				src := lrFillPlane(srcStride*h, func(int) uint16 { return value })
				dst := make([]uint16, up*h)
				SuperresUpscalePlane(dst, up, src, srcStride, g, 0)
				for i := range dst {
					if dst[i] != value {
						t.Fatalf("bd %d denom %d: dst[%d]=%d want %d", bitDepth, denom, i, dst[i], value)
					}
				}
			}
		}
	}
}

// Every legal denominator must produce exactly UpscaledWidth samples per row,
// for odd widths and both chroma subsamplings.
func TestSuperresGeometryProducesUpscaledWidth(t *testing.T) {
	const sentinel = 0xBEEF
	for _, up := range []int{16, 17, 63, 64, 65, 199, 640} {
		for denom := SUPERRES_DENOM_MIN; denom < SUPERRES_DENOM_MIN+SUPERRES_NUM; denom++ {
			fw := frameWidthFromDenom(up, denom)
			if fw >= up {
				continue
			}
			for _, sub := range [][2]int{{0, 0}, {1, 1}, {1, 0}} {
				const h = 8
				g := SuperresGeometry{
					FrameWidth: fw, UpscaledWidth: up, FrameHeight: h,
					MiCols: (fw + 3) / 4, SubX: sub[0], SubY: sub[1], BitDepth: 8,
				}
				for plane := 0; plane < 3; plane++ {
					downW, upW, planeH, _ := SuperresPlaneGeometry(g, plane)
					subX := 0
					if plane > 0 {
						subX = sub[0]
					}
					if want := pfRound2Int(up, subX); upW != want {
						t.Fatalf("up %d denom %d plane %d: upW=%d want %d", up, denom, plane, upW, want)
					}
					if upW <= downW {
						t.Fatalf("up %d denom %d plane %d: upW %d not greater than downW %d",
							up, denom, plane, upW, downW)
					}
					srcStride := ((downW + 3) / 4) * 4
					src := lrFillPlane(srcStride*planeH, func(i int) uint16 { return uint16(i % 256) })
					dstStride := upW + 4
					dst := make([]uint16, dstStride*planeH)
					for i := range dst {
						dst[i] = sentinel
					}
					SuperresUpscalePlane(dst, dstStride, src, srcStride, g, plane)
					for y := 0; y < planeH; y++ {
						for x := upW; x < dstStride; x++ {
							if dst[y*dstStride+x] != sentinel {
								t.Fatalf("wrote past UpscaledWidth at row %d col %d", y, x)
							}
						}
						if dst[y*dstStride+upW-1] == sentinel {
							t.Fatalf("last column %d of row %d not written", upW-1, y)
						}
					}
				}
			}
		}
	}
}

func TestSuperresOutputInRange(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	for _, bitDepth := range []int{8, 10, 12} {
		maxVal := uint16((1 << bitDepth) - 1)
		for trial := 0; trial < 60; trial++ {
			up := 8 + rng.Intn(200)
			denom := SUPERRES_DENOM_MIN + rng.Intn(SUPERRES_NUM)
			fw := frameWidthFromDenom(up, denom)
			if fw >= up || fw < 1 {
				continue
			}
			h := 1 + rng.Intn(32)
			g := SuperresGeometry{
				FrameWidth: fw, UpscaledWidth: up, FrameHeight: h,
				MiCols: (fw + 3) / 4, BitDepth: bitDepth,
			}
			srcStride := ((fw + 3) / 4) * 4
			src := lrFillPlane(srcStride*h, func(int) uint16 { return uint16(rng.Intn(int(maxVal) + 1)) })
			dst := make([]uint16, up*h)
			SuperresUpscalePlane(dst, up, src, srcStride, g, 0)
			for i, v := range dst {
				if v > maxVal {
					t.Fatalf("bd %d: dst[%d]=%d exceeds %d", bitDepth, i, v, maxVal)
				}
			}
		}
	}
}

func FuzzSuperresUpscalePlane(f *testing.F) {
	f.Add(uint32(0xdeadbeef), uint16(64), uint8(12), uint8(0))
	f.Add(uint32(1), uint16(1), uint8(9), uint8(3))
	f.Fuzz(func(t *testing.T, seed uint32, up uint16, denom, subs uint8) {
		w := int(up % 512)
		d := SUPERRES_DENOM_MIN + int(denom)%SUPERRES_NUM
		fw := frameWidthFromDenom(w, d)
		bitDepth := []int{8, 10, 12}[int(seed)%3]
		h := 1 + int(seed>>8)%40
		g := SuperresGeometry{
			FrameWidth: fw, UpscaledWidth: w, FrameHeight: h,
			MiCols: (fw + 3) / 4, SubX: int(subs & 1), SubY: int((subs >> 1) & 1),
			BitDepth: bitDepth,
		}
		rng := rand.New(rand.NewSource(int64(seed)))
		maxVal := (1 << bitDepth) - 1
		for plane := 0; plane < 3; plane++ {
			downW, upW, planeH, _ := SuperresPlaneGeometry(g, plane)
			if downW < 1 || upW < 1 || planeH < 1 {
				continue
			}
			srcStride := ((downW + 3) / 4) * 4
			src := lrFillPlane(srcStride*planeH, func(int) uint16 { return uint16(rng.Intn(maxVal + 1)) })
			dst := make([]uint16, upW*planeH)
			SuperresUpscalePlane(dst, upW, src, srcStride, g, plane)
			for i, v := range dst {
				if int(v) > maxVal {
					t.Fatalf("plane %d dst[%d]=%d exceeds %d", plane, i, v, maxVal)
				}
			}
		}
	})
}
