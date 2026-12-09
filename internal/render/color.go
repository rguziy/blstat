// Package render prints Status values as a colored table, a detail view,
// JSON, or check lines.
package render

import "os"

// ANSI styles.
const (
	reset  = "\033[0m"
	bold   = "\033[1m"
	dim    = "\033[2m"
	red    = "\033[31m"
	green  = "\033[32m"
	yellow = "\033[33m"
	blue   = "\033[34m"
	cyan   = "\033[36m"
	gray   = "\033[90m"
)

// Painter applies colors when enabled.
type Painter struct{ On bool }

func (p Painter) c(style, s string) string {
	if !p.On || style == "" || s == "" {
		return s
	}
	return style + s + reset
}

// AutoColor decides whether stdout should get colors: a terminal, NO_COLOR
// unset, and (on Windows) VT processing available.
func AutoColor() bool {
	if _, ok := os.LookupEnv("NO_COLOR"); ok {
		return false
	}
	if os.Getenv("TERM") == "dumb" {
		return false
	}
	fi, err := os.Stdout.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	return enableVT()
}
