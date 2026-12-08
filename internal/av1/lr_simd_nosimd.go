//go:build !goexperiment.simd

package av1

// lrWienerVerticalAcc reports that no vector implementation of the vertical
// loop restoration pass is built in, so the scalar path runs.
func lrWienerVerticalAcc([]uint16, int, []int32, int, int, int, int, [7]int32, int, int) bool {
	return false
}

// lrWienerHorizontalAcc reports that no vector implementation of the
// horizontal loop restoration pass is built in.
func lrWienerHorizontalAcc([]int32, *lrSource, int, int, int, int, [7]int32, int, int32, int32) bool {
	return false
}
