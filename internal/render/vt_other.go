//go:build !windows

package render

func enableVT() bool { return true }
