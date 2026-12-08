#include "textflag.h"

// func cdefRowAVX2(anchor, rows, weights, thresh, adjs *int32, n int, out *int32)
TEXT ·cdefRowAVX2(SB), NOSPLIT, $0-56
	MOVQ anchor+0(FP), SI
	MOVQ rows+8(FP), DI
	MOVQ weights+16(FP), R8
	MOVQ thresh+24(FP), R9
	MOVQ adjs+32(FP), R10
	MOVQ n+40(FP), R11
	MOVQ out+48(FP), DX

	VMOVDQU (SI), Y0            // anchor
	VPXOR   Y1, Y1, Y1          // zero
	VMOVDQA Y0, Y2              // max
	VMOVDQA Y0, Y3              // min
	VMOVDQA Y1, Y4              // sum

	XORQ CX, CX
loop:
	CMPQ CX, R11
	JGE  done

	VMOVDQU (DI), Y6                       // v
	VPSUBD  Y0, Y6, Y7                     // d = v - anchor
	VPABSD  Y7, Y8                         // |d|
	VPBROADCASTD (R10)(CX*4), Y9           // adj
	VPSRAVD Y9, Y8, Y10                    // |d| >> adj
	VPBROADCASTD (R9)(CX*4), Y11           // threshold
	VPSUBD  Y10, Y11, Y12                  // threshold - (|d| >> adj)
	VPMAXSD Y1, Y12, Y12                   // clamp negative to zero
	VPMINSD Y12, Y8, Y13                   // mag = min(|d|, lim)
	VPCMPGTD Y7, Y1, Y14                   // mask = 0 > d
	VPXOR   Y14, Y13, Y15
	VPSUBD  Y14, Y15, Y15                  // apply sign
	VPBROADCASTD (R8)(CX*4), Y5            // weight
	VPMULLD Y5, Y15, Y15
	VPADDD  Y15, Y4, Y4                    // sum += weight*constrain

	VPMAXSD Y6, Y2, Y2                     // max
	VPMINSD Y6, Y3, Y3                     // min

	ADDQ $32, DI
	INCQ CX
	JMP  loop

done:
	MOVL $8, AX
	MOVL AX, X5
	VPBROADCASTD X5, Y5
	// The sign test has to see sum before the rounding bias is added,
	// otherwise sum == -8 reads as 0 and adj is not subtracted.
	VPCMPGTD Y4, Y1, Y14                   // mask: sum < 0 (dst = Y1 > Y4 => 0 > sum)
	VPADDD  Y5, Y4, Y4                     // sum += 8
	MOVL $1, AX
	MOVL AX, X6
	VPBROADCASTD X6, Y6
	VPAND   Y6, Y14, Y14
	VPSUBD  Y14, Y4, Y4                    // sum -= adj
	VPSRAD  $4, Y4, Y4                     // >> 4
	VPADDD  Y4, Y0, Y4                     // + anchor
	VPMAXSD Y3, Y4, Y4
	VPMINSD Y2, Y4, Y4                     // clamp to [min,max]
	VMOVDQU Y4, (DX)
	RET
