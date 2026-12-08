//go:build amd64 && !purego

package av1

import (
	"math/rand"
	"testing"
)

// The assembly kernel is checked against the scalar formula lane by lane on
// random inputs: this is the test that caught the inverted sign mask and the
// rounded-sum mistake, and it covers every tap count from 1 to 12.
func TestCdefKernelMatchesFormula(t *testing.T) {
	if !cdefAVX2Available() {
		t.Skip("no AVX2 on this CPU")
	}
	rng := rand.New(rand.NewSource(7))
	for iter := 0; iter < 20000; iter++ {
		n := 1 + rng.Intn(12)
		anchor := make([]int32, 8)
		rows := make([]int32, n*8)
		w := make([]int32, n)
		th := make([]int32, n)
		adj := make([]int32, n)
		for i := range anchor {
			anchor[i] = int32(rng.Intn(1024))
		}
		for i := range rows {
			rows[i] = int32(rng.Intn(1024))
		}
		for i := 0; i < n; i++ {
			w[i] = int32(rng.Intn(6))
			th[i] = int32(rng.Intn(20))
			adj[i] = int32(rng.Intn(4))
		}
		out := make([]int32, 8)
		cdefRowAVX2(&anchor[0], &rows[0], &w[0], &th[0], &adj[0], n, &out[0])
		for lane := 0; lane < 8; lane++ {
			a := anchor[lane]
			sum := int32(0)
			mx, mn := a, a
			for tp := 0; tp < n; tp++ {
				v := rows[tp*8+lane]
				d := v - a
				ad := d
				if ad < 0 {
					ad = -ad
				}
				lim := th[tp] - (ad >> adj[tp])
				if lim < 0 {
					lim = 0
				}
				if ad > lim {
					ad = lim
				}
				if d < 0 {
					ad = -ad
				}
				sum += w[tp] * ad
				if v > mx {
					mx = v
				}
				if v < mn {
					mn = v
				}
			}
			sv := sum + 8
			if sum < 0 {
				sv--
			}
			res := a + (sv >> 4)
			if res > mx {
				res = mx
			}
			if res < mn {
				res = mn
			}
			if out[lane] != res {
				t.Fatalf("iter %d n %d lane %d: asm=%d formula=%d sum=%d", iter, n, lane, out[lane], res, sum)
			}
		}
	}
}
