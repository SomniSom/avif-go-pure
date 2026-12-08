//go:build !amd64 || purego

package av1

func cdefAVX2Available() bool { return false }

func cdefFilterPlaneAVX2(f *cdefFilter, job cdefVecJob) bool { return false }
