package main

import (
	"os"
	"strings"
	"unicode/utf8"
)

// useColor is set once at startup and cleared by --no-color.
var useColor = detectColor()

func detectColor() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	fi, err := os.Stdout.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func colorize(code, s string) string {
	if !useColor || s == "" {
		return s
	}
	return "\033[" + code + "m" + s + "\033[0m"
}

func bold(s string) string   { return colorize("1", s) }
func dim(s string) string    { return colorize("2", s) }
func red(s string) string    { return colorize("31", s) }
func green(s string) string  { return colorize("32", s) }
func yellow(s string) string { return colorize("33", s) }
func blue(s string) string   { return colorize("34", s) }
func cyan(s string) string   { return colorize("36", s) }

func okLine(s string) string { return green("ok  ") + s }

// width counts display cells, not bytes, so columns line up.
func width(s string) int { return utf8.RuneCountInString(s) }

// ljust pads s on the right to w columns.
func ljust(s string, w int) string {
	if n := w - width(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

// clipRight keeps the head of a string: branch names are identified by their
// prefix (ENG-1234-…), so the tail is what goes.
func clipRight(s string, w int) string {
	if w <= 0 || width(s) <= w {
		return s
	}
	r := []rune(s)
	return string(r[:w-1]) + "…"
}

// clipLeft keeps the tail: paths are identified by their last components.
func clipLeft(s string, w int) string {
	if w <= 0 || width(s) <= w {
		return s
	}
	r := []rune(s)
	return "…" + string(r[len(r)-(w-1):])
}
