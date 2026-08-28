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
	if !useColor {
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

func okLine(s string) string   { return green("ok  ") + s }
func noopLine(s string) string { return dim("--  ") + s }
func errLine(s string) string  { return red("err ") + s }

// width counts display cells, not bytes, so box glyphs line up.
func width(s string) int { return utf8.RuneCountInString(s) }

// ljust pads s on the right to w columns.
func ljust(s string, w int) string {
	if n := w - width(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

// centerPads splits the slack around a string the way Python's str.center does,
// so the table keeps the layout the original tool produced.
func centerPads(s string, w int) (left, right int) {
	marg := w - width(s)
	if marg <= 0 {
		return 0, 0
	}
	left = marg/2 + (marg & w & 1)
	return left, marg - left
}

func center(s string, w int) string {
	l, r := centerPads(s, w)
	return strings.Repeat(" ", l) + s + strings.Repeat(" ", r)
}

// centerAs centers colored using the visible width of plain.
func centerAs(plain, colored string, w int) string {
	l, r := centerPads(plain, w)
	return strings.Repeat(" ", l) + colored + strings.Repeat(" ", r)
}
