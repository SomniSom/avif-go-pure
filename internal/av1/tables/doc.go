// Package tables holds the large constant tables of the AV1 bitstream
// specification (AOMedia AV1 Bitstream & Decoding Process Specification,
// sections 7.12.2, 7.13, 7.17.3, 9.1-9.5) as Go data.
//
// Identifiers keep the exact spelling used by the specification
// (Default_Scan_4x4, Dc_Qlookup, Quantizer_Matrix) rather than Go naming
// conventions. Every use site in the decoder is a transcription of spec
// pseudo-code, and keeping the names identical makes those transcriptions
// checkable against the spec by eye.
//
// The arrays are generated from the specification text checked in under
// docs/spec/av1 and are verified against it by the package tests.
//
// # CDF convention
//
// A Default_*_Cdf table for a symbol with N alternatives stores N+1 values per
// innermost row. Entries 0..N-1 are the cumulative distribution scaled to
// 1<<15, stored directly and strictly increasing, so entry N-1 is exactly
// 32768. Section 8.2.6 reads a symbol's probability as (1<<15) - cdf[i], so
// implementations often store the complement instead; these arrays are the
// plain cumulative form printed in section 9.4, transcribed verbatim.
//
// The final entry, always 0 in the defaults, is not part of the distribution.
// It counts how many times the symbol has been decoded, saturating at 32, and
// drives the CDF adaptation rate (section 8.2.6). It is preserved so a decoder
// can copy a row and adapt it in place.
//
// # Known defect in the specification text
//
// The printed Split_Tx_Size literal is missing the comma between its 13th and
// 14th entries (TX_32X32 TX_4X8). Both the generator and the tests read that
// run as two entries, which gives the table its declared length of
// TX_SIZES_ALL.
//
// This package must not import anything outside the standard library, and must
// not import its parent: internal/av1 depends on it.
package tables
