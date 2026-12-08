package av1

import (
	"math/rand"
	"testing"
)

// The assembly kernel must reproduce the scalar CDEF arithmetic exactly.
func TestCdefAVX2MatchesScalar(t *testing.T) {
	if !cdefAVX2Available() {
		t.Skip("no AVX2 on this CPU")
	}
	rng := rand.New(rand.NewSource(23))
	for _, depth := range []int{8, 10} {
		f := newCdefFixture(32, 32, depth, 0, 0, 1)
		randomizeFilterPlane(rng, &f.src[0], depth)
		flt := f.filter()
		stride := f.dst[0].Stride
		for r := 4; r < 28; r++ {
			for c := 4; c < 28; c++ {
				dir := rng.Intn(8)
				job := cdefVecJob{
					plane: 0, x0: c * MI_SIZE, y0: r * MI_SIZE, w: 8, h: 8,
					subX: 0, subY: 0, taps: (15 >> (depth - 8)) & 1,
					priStr: 15, secStr: 4, damping: 3, dir: dir,
				}
				snapshot := append([]uint16(nil), f.dst[0].Pixels...)
				cdefFilterPlaneScalar(flt, job)
				want := blockSamples(f.dst[0].Pixels, stride, job.x0, job.y0, 8, 8)
				copy(f.dst[0].Pixels, snapshot)
				if !cdefFilterPlaneAVX2(flt, job) {
					t.Fatalf("depth %d block %d,%d: AVX2 refused an interior block", depth, r, c)
				}
				got := blockSamples(f.dst[0].Pixels, stride, job.x0, job.y0, 8, 8)
				for i := range want {
					if got[i] != want[i] {
						t.Fatalf("depth %d block %d,%d dir %d: sample %d asm %d, scalar %d",
							depth, r, c, dir, i, got[i], want[i])
					}
				}
			}
		}
	}
}

func blockSamples(pix []uint16, stride, x0, y0, w, h int) []uint16 {
	out := make([]uint16, 0, w*h)
	for y := 0; y < h; y++ {
		out = append(out, pix[(y0+y)*stride+x0:(y0+y)*stride+x0+w]...)
	}
	return out
}
