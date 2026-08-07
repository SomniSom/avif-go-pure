package av1

import "testing"

func TestDerivedTableEntries(t *testing.T) {
	tests := []struct {
		name string
		got  int
		want int
	}{
		{"Block_Width[BLOCK_16X8]", Block_Width[BLOCK_16X8], 16},
		{"Block_Height[BLOCK_16X8]", Block_Height[BLOCK_16X8], 8},
		{"Block_Width[BLOCK_128X128]", Block_Width[BLOCK_128X128], 128},
		{"Block_Height[BLOCK_64X16]", Block_Height[BLOCK_64X16], 16},
		{"Num_4x4_Blocks_Wide[BLOCK_32X8]", Num_4x4_Blocks_Wide[BLOCK_32X8], 8},
		{"Num_4x4_Blocks_High[BLOCK_32X8]", Num_4x4_Blocks_High[BLOCK_32X8], 2},
		{"Mi_Width_Log2[BLOCK_128X128]", Mi_Width_Log2[BLOCK_128X128], 5},
		{"Mi_Height_Log2[BLOCK_16X4]", Mi_Height_Log2[BLOCK_16X4], 0},
		{"Max_Tx_Depth[BLOCK_4X4]", Max_Tx_Depth[BLOCK_4X4], 0},
		{"Max_Tx_Depth[BLOCK_64X16]", Max_Tx_Depth[BLOCK_64X16], 4},
		{"Tx_Width[TX_16X64]", Tx_Width[TX_16X64], 16},
		{"Tx_Height[TX_16X64]", Tx_Height[TX_16X64], 64},
		{"Tx_Width_Log2[TX_32X8]", Tx_Width_Log2[TX_32X8], 5},
		{"Tx_Height_Log2[TX_32X8]", Tx_Height_Log2[TX_32X8], 3},
		{"Mode_To_Angle[D203_PRED]", Mode_To_Angle[D203_PRED], 203},
		{"Mode_To_Angle[SMOOTH_PRED]", Mode_To_Angle[SMOOTH_PRED], 0},
		{"Palette_Color_Hash_Multipliers[2]", Palette_Color_Hash_Multipliers[2], 2},
		{"Sig_Ref_Diff_Offset[TX_CLASS_VERT][4][0]", Sig_Ref_Diff_Offset[TX_CLASS_VERT][4][0], 4},
		{"Wiener_Taps_Mid[1]", Wiener_Taps_Mid[1], -7},
		{"Sgr_Params[9][1]", Sgr_Params[9][1], 68},
		{"Cdef_Uv_Dir[0][1][7]", Cdef_Uv_Dir[0][1][7], 0},
		{"Cdef_Directions[7][1][1]", Cdef_Directions[7][1][1], -1},
	}
	for _, tc := range tests {
		if tc.got != tc.want {
			t.Errorf("%s = %d, want %d", tc.name, tc.got, tc.want)
		}
	}

	sizeTests := []struct {
		name string
		got  BlockSize
		want BlockSize
	}{
		{"Partition_Subsize[PARTITION_HORZ][BLOCK_16X16]", Partition_Subsize[PARTITION_HORZ][BLOCK_16X16], BLOCK_16X8},
		{"Partition_Subsize[PARTITION_VERT][BLOCK_128X128]", Partition_Subsize[PARTITION_VERT][BLOCK_128X128], BLOCK_64X128},
		{"Partition_Subsize[PARTITION_HORZ_4][BLOCK_32X32]", Partition_Subsize[PARTITION_HORZ_4][BLOCK_32X32], BLOCK_32X8},
		{"Partition_Subsize[PARTITION_VERT_4][BLOCK_64X64]", Partition_Subsize[PARTITION_VERT_4][BLOCK_64X64], BLOCK_16X64},
		{"Partition_Subsize[PARTITION_SPLIT][BLOCK_4X4]", Partition_Subsize[PARTITION_SPLIT][BLOCK_4X4], BLOCK_INVALID},
		{"Subsampled_Size[BLOCK_8X8][1][1]", Subsampled_Size[BLOCK_8X8][1][1], BLOCK_4X4},
		{"Subsampled_Size[BLOCK_16X16][1][0]", Subsampled_Size[BLOCK_16X16][1][0], BLOCK_8X16},
		{"Subsampled_Size[BLOCK_8X32][1][0]", Subsampled_Size[BLOCK_8X32][1][0], BLOCK_INVALID},
	}
	for _, tc := range sizeTests {
		if tc.got != tc.want {
			t.Errorf("%s = %d, want %d", tc.name, tc.got, tc.want)
		}
	}

	txTests := []struct {
		name string
		got  TxSize
		want TxSize
	}{
		{"Max_Tx_Size_Rect[BLOCK_64X128]", Max_Tx_Size_Rect[BLOCK_64X128], TX_64X64},
		{"Max_Tx_Size_Rect[BLOCK_16X64]", Max_Tx_Size_Rect[BLOCK_16X64], TX_16X64},
		{"Split_Tx_Size[TX_64X16]", Split_Tx_Size[TX_64X16], TX_32X16},
		{"Split_Tx_Size[TX_8X8]", Split_Tx_Size[TX_8X8], TX_4X4},
		{"Tx_Size_Sqr[TX_64X16]", Tx_Size_Sqr[TX_64X16], TX_16X16},
		{"Tx_Size_Sqr_Up[TX_64X16]", Tx_Size_Sqr_Up[TX_64X16], TX_64X64},
	}
	for _, tc := range txTests {
		if tc.got != tc.want {
			t.Errorf("%s = %d, want %d", tc.name, tc.got, tc.want)
		}
	}
}

func TestBlockTablesFullyPopulated(t *testing.T) {
	for b := BlockSize(0); b < BLOCK_SIZES; b++ {
		if Num_4x4_Blocks_Wide[b] < 1 || Num_4x4_Blocks_High[b] < 1 {
			t.Errorf("Num_4x4_Blocks_*[%d] = %d x %d, want positive",
				b, Num_4x4_Blocks_Wide[b], Num_4x4_Blocks_High[b])
		}
		if Block_Width[b] != MI_SIZE*Num_4x4_Blocks_Wide[b] {
			t.Errorf("Block_Width[%d] = %d, want %d", b, Block_Width[b], MI_SIZE*Num_4x4_Blocks_Wide[b])
		}
		if Block_Height[b] != MI_SIZE*Num_4x4_Blocks_High[b] {
			t.Errorf("Block_Height[%d] = %d, want %d", b, Block_Height[b], MI_SIZE*Num_4x4_Blocks_High[b])
		}
		if 1<<Mi_Width_Log2[b] != Num_4x4_Blocks_Wide[b] {
			t.Errorf("Mi_Width_Log2[%d] = %d, inconsistent with Num_4x4_Blocks_Wide %d",
				b, Mi_Width_Log2[b], Num_4x4_Blocks_Wide[b])
		}
		if 1<<Mi_Height_Log2[b] != Num_4x4_Blocks_High[b] {
			t.Errorf("Mi_Height_Log2[%d] = %d, inconsistent with Num_4x4_Blocks_High %d",
				b, Mi_Height_Log2[b], Num_4x4_Blocks_High[b])
		}
		if Max_Tx_Depth[b] < 0 || Max_Tx_Depth[b] > 4 {
			t.Errorf("Max_Tx_Depth[%d] = %d, out of range", b, Max_Tx_Depth[b])
		}

		tx := Max_Tx_Size_Rect[b]
		if tx >= TX_SIZES_ALL {
			t.Fatalf("Max_Tx_Size_Rect[%d] = %d, out of range", b, tx)
		}
		if got, want := Tx_Width[tx], min(Block_Width[b], MAX_TX_SIZE); got != want {
			t.Errorf("Tx_Width[Max_Tx_Size_Rect[%d]] = %d, want %d", b, got, want)
		}
		if got, want := Tx_Height[tx], min(Block_Height[b], MAX_TX_SIZE); got != want {
			t.Errorf("Tx_Height[Max_Tx_Size_Rect[%d]] = %d, want %d", b, got, want)
		}

		if Subsampled_Size[b][0][0] != b {
			t.Errorf("Subsampled_Size[%d][0][0] = %d, want %d", b, Subsampled_Size[b][0][0], b)
		}
		for sx := 0; sx < 2; sx++ {
			for sy := 0; sy < 2; sy++ {
				if Subsampled_Size[b][sx][sy] > BLOCK_INVALID {
					t.Errorf("Subsampled_Size[%d][%d][%d] = %d, out of range", b, sx, sy, Subsampled_Size[b][sx][sy])
				}
			}
		}
	}

	for _, b := range []BlockSize{BLOCK_4X4, BLOCK_8X8, BLOCK_16X16, BLOCK_32X32, BLOCK_64X64, BLOCK_128X128} {
		if Partition_Subsize[PARTITION_NONE][b] != b {
			t.Errorf("Partition_Subsize[PARTITION_NONE][%d] = %d, want %d", b, Partition_Subsize[PARTITION_NONE][b], b)
		}
	}
	for p := PartitionType(0); p < PARTITION_TYPES; p++ {
		for b := BlockSize(0); b < BLOCK_SIZES; b++ {
			if Partition_Subsize[p][b] > BLOCK_INVALID {
				t.Errorf("Partition_Subsize[%d][%d] = %d, out of range", p, b, Partition_Subsize[p][b])
			}
		}
	}
}

func TestTxTablesFullyPopulated(t *testing.T) {
	for tx := TxSize(0); tx < TX_SIZES_ALL; tx++ {
		if Tx_Width[tx] < 4 || Tx_Height[tx] < 4 {
			t.Errorf("Tx_Width/Height[%d] = %d x %d, want at least 4x4", tx, Tx_Width[tx], Tx_Height[tx])
		}
		if 1<<Tx_Width_Log2[tx] != Tx_Width[tx] {
			t.Errorf("Tx_Width_Log2[%d] = %d, inconsistent with Tx_Width %d", tx, Tx_Width_Log2[tx], Tx_Width[tx])
		}
		if 1<<Tx_Height_Log2[tx] != Tx_Height[tx] {
			t.Errorf("Tx_Height_Log2[%d] = %d, inconsistent with Tx_Height %d", tx, Tx_Height_Log2[tx], Tx_Height[tx])
		}
		if Split_Tx_Size[tx] >= TX_SIZES_ALL {
			t.Errorf("Split_Tx_Size[%d] = %d, out of range", tx, Split_Tx_Size[tx])
		}
		sqr, sqrUp := Tx_Size_Sqr[tx], Tx_Size_Sqr_Up[tx]
		if sqr >= TX_SIZES || sqrUp >= TX_SIZES {
			t.Fatalf("Tx_Size_Sqr[%d]=%d Tx_Size_Sqr_Up[%d]=%d, want square sizes", tx, sqr, tx, sqrUp)
		}
		if got, want := Tx_Width[sqr], min(Tx_Width[tx], Tx_Height[tx]); got != want {
			t.Errorf("Tx_Size_Sqr[%d] side = %d, want %d", tx, got, want)
		}
		if got, want := Tx_Width[sqrUp], max(Tx_Width[tx], Tx_Height[tx]); got != want {
			t.Errorf("Tx_Size_Sqr_Up[%d] side = %d, want %d", tx, got, want)
		}
	}
}

func TestSmallTablesFullyPopulated(t *testing.T) {
	for i, m := range Palette_Color_Hash_Multipliers {
		if m == 0 {
			t.Errorf("Palette_Color_Hash_Multipliers[%d] is zero", i)
		}
	}
	for c, offsets := range Sig_Ref_Diff_Offset {
		for i, o := range offsets {
			if o[0] == 0 && o[1] == 0 {
				t.Errorf("Sig_Ref_Diff_Offset[%d][%d] is {0, 0}", c, i)
			}
		}
	}
	for i := range Wiener_Taps_Mid {
		if Wiener_Taps_Min[i] > Wiener_Taps_Mid[i] || Wiener_Taps_Mid[i] > Wiener_Taps_Max[i] {
			t.Errorf("Wiener tap %d: mid %d outside [%d, %d]", i, Wiener_Taps_Mid[i], Wiener_Taps_Min[i], Wiener_Taps_Max[i])
		}
		if Wiener_Taps_K[i] == 0 {
			t.Errorf("Wiener_Taps_K[%d] is zero", i)
		}
	}
	for i, p := range Sgr_Params {
		if p[0] == 0 && p[1] == 0 && p[2] == 0 && p[3] == 0 {
			t.Errorf("Sgr_Params[%d] is all zero", i)
		}
	}
	for i, taps := range Cdef_Pri_Taps {
		if taps[0] == 0 || taps[1] == 0 {
			t.Errorf("Cdef_Pri_Taps[%d] = %v contains zero", i, taps)
		}
	}
	for i, taps := range Cdef_Sec_Taps {
		if taps[0] == 0 || taps[1] == 0 {
			t.Errorf("Cdef_Sec_Taps[%d] = %v contains zero", i, taps)
		}
	}
	for dir, taps := range Cdef_Directions {
		if taps[0] == taps[1] {
			t.Errorf("Cdef_Directions[%d] has duplicate taps %v", dir, taps)
		}
	}
	for sx := range Cdef_Uv_Dir {
		for sy := range Cdef_Uv_Dir[sx] {
			for d, v := range Cdef_Uv_Dir[sx][sy] {
				if v < 0 || v >= 8 {
					t.Errorf("Cdef_Uv_Dir[%d][%d][%d] = %d, out of range", sx, sy, d, v)
				}
			}
		}
	}
}
