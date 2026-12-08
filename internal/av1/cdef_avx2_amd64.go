//go:build amd64 && !purego

package av1

import "golang.org/x/sys/cpu"

// cdefRowAVX2 filters one row of eight samples with AVX2 state. The scratch
// carries the twelve neighbour vectors, one 256-bit register each.
func cdefRowAVX2(anchor *int32, rows *int32, weights *int32, thresh *int32, adjs *int32, n int, out *int32)

func cdefAVX2Available() bool { return cpu.X86.HasAVX2 }

// cdefFilterPlaneAVX2 runs the assembly kernel over one interior block.
func cdefFilterPlaneAVX2(f *cdefFilter, job cdefVecJob) bool {
	if job.w != 8 || !cdefAVX2Available() {
		return false
	}
	src := &f.src[job.plane]
	dst := &f.dst[job.plane]
	pix, stride := src.Pixels, src.Stride

	var dys, dxs [12]int
	n := 0
	for k := 0; k < 2; k++ {
		for sign := -1; sign <= 1; sign += 2 {
			for which := 0; which < 3; which++ {
				dd := job.dir
				weight := Cdef_Pri_Taps[job.taps][k]
				thr := job.priStr
				if which == 1 {
					dd = (job.dir - 2) & 7
					weight = Cdef_Sec_Taps[job.taps][k]
					thr = job.secStr
				} else if which == 2 {
					dd = (job.dir + 2) & 7
					weight = Cdef_Sec_Taps[job.taps][k]
					thr = job.secStr
				}
				dys[n] = sign * Cdef_Directions[dd][k][0]
				dxs[n] = sign * Cdef_Directions[dd][k][1]
				_ = weight
				_ = thr
				n++
			}
		}
	}

	minX, maxX := job.x0, job.x0+7
	minY, maxY := job.y0, job.y0+job.h-1
	for t := 0; t < n; t++ {
		if dxs[t] < 0 {
			if v := job.x0 + dxs[t]; v < minX {
				minX = v
			}
		} else if v := job.x0 + 7 + dxs[t]; v > maxX {
			maxX = v
		}
		if dys[t] < 0 {
			if v := job.y0 + dys[t]; v < minY {
				minY = v
			}
		} else if v := job.y0 + job.h - 1 + dys[t]; v > maxY {
			maxY = v
		}
	}
	if minX < 0 || minY < 0 || maxX >= src.Width || maxY >= src.Height || maxX >= dst.Width || maxY >= dst.Height {
		return false
	}
	if (minX<<job.subX)>>MI_SIZE_LOG2 < 0 || (maxX<<job.subX)>>MI_SIZE_LOG2 >= f.mi.MiCols {
		return false
	}
	if (minY<<job.subY)>>MI_SIZE_LOG2 < 0 || (maxY<<job.subY)>>MI_SIZE_LOG2 >= f.mi.MiRows {
		return false
	}

	s := f.vec
	if s == nil || cap(s.rows) < n*8 {
		s = newCdefScratch(n)
		f.vec = s
	}
	for k := 0; k < 2; k++ {
		for si := 0; si < 2; si++ {
			for which := 0; which < 3; which++ {
				// Same nesting as the offsets loop: k, then the two signs,
				// then which. Getting this wrong pairs a tap with another
				// tap's weight and the result drifts by one sample.
				t := k*6 + si*3 + which
				weight := Cdef_Pri_Taps[job.taps][k]
				thr := job.priStr
				if which != 0 {
					weight = Cdef_Sec_Taps[job.taps][k]
					thr = job.secStr
				}
				s.weights[t] = int32(weight)
				s.thresh[t] = int32(thr)
				adj := 0
				if thr > 0 {
					adj = job.damping - filtFloorLog2(thr)
					if adj < 0 {
						adj = 0
					}
				}
				s.adjs[t] = int32(adj)
			}
		}
	}

	for i := 0; i < job.h; i++ {
		row := job.y0 + i
		for j := 0; j < 8; j++ {
			s.anchor[j] = int32(pix[row*stride+job.x0+j])
		}
		for t := 0; t < n; t++ {
			r := row + dys[t]
			c := job.x0 + dxs[t]
			for j := 0; j < 8; j++ {
				s.rows[t*8+j] = int32(pix[r*stride+c+j])
			}
		}
		cdefRowAVX2(&s.anchor[0], &s.rows[0], &s.weights[0], &s.thresh[0], &s.adjs[0], n, &s.out[0])
		base := row*stride + job.x0
		for j := 0; j < 8; j++ {
			dst.Pixels[base+j] = uint16(s.out[j])
		}
	}
	return true
}
