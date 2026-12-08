package av1

// cdefScratch holds the flat column buffer and the per-tap scalars of the
// assembly CDEF path. One buffer belongs to one cdefFilter, which lives for a
// single frame, so a decode keeps its own copy and parallel decodes do not
// share it.
type cdefScratch struct {
	anchor  []int32
	rows    []int32
	weights []int32
	thresh  []int32
	adjs    []int32
	out     []int32
}

func newCdefScratch(n int) *cdefScratch {
	return &cdefScratch{
		anchor:  make([]int32, 8),
		rows:    make([]int32, n*8),
		weights: make([]int32, n),
		thresh:  make([]int32, n),
		adjs:    make([]int32, n),
		out:     make([]int32, 8),
	}
}
