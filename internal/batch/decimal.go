// Package batch is the plant's book: approved mix designs, the numbered
// dispatch slip issued for every truck, and the roll-ups an auditor or a
// customer asks for. Everything is pure logic over an append-only log; the
// web server and the data file live in package main.
package batch

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Every quantity in the book is a whole number of thousandths:
//
//	concrete volume  litres (thousandths of a cubic metre)
//	mass             grams  (thousandths of a kilogram)
//	liquid volume    millilitres
//	ratios           thousandths (0.450 is held as 450)
//
// No binary float ever touches a quantity, so a day's production adds up to
// the litre and a batch weight to the gram.
const Scale = 3

var (
	digitsOnly  = regexp.MustCompile(`^[0-9]+$`)
	intlGroups  = regexp.MustCompile(`^[0-9]{1,3}(,[0-9]{3})+$`)
	indianGroup = regexp.MustCompile(`^[0-9]{1,2}(,[0-9]{2})*,[0-9]{3}$`)
)

// ParseFixed reads a non-negative decimal typed by a person and returns it in
// units of 10^-scale. A comma is accepted only as a well-formed thousands
// separator, in Indian (1,00,000) or international (100,000) grouping; any
// other comma is refused with a message that repeats what was typed, because
// "1,5" silently read as 15 is exactly the mistake this tool must not make.
func ParseFixed(raw string, scale int) (int64, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, fmt.Errorf("no number was given")
	}
	whole, frac, hasPoint := strings.Cut(text, ".")
	if hasPoint && frac == "" {
		return 0, fmt.Errorf("%q ends in a decimal point", raw)
	}
	if strings.Contains(frac, ",") || strings.Contains(frac, ".") {
		return 0, fmt.Errorf("%q has a comma or a second point after the decimal point", raw)
	}
	if whole == "" {
		whole = "0"
	}
	if strings.Contains(whole, ",") {
		if !intlGroups.MatchString(whole) && !indianGroup.MatchString(whole) {
			return 0, fmt.Errorf("%q: a comma is read only as a thousands separator (1,000 or 1,00,000); for a decimal use a point, as in 1.5", raw)
		}
		whole = strings.ReplaceAll(whole, ",", "")
	}
	if !digitsOnly.MatchString(whole) || (frac != "" && !digitsOnly.MatchString(frac)) {
		return 0, fmt.Errorf("%q is not a number; use digits and at most one decimal point", raw)
	}
	if len(frac) > scale {
		return 0, fmt.Errorf("%q has more than %d decimal places", raw, scale)
	}
	whole = strings.TrimLeft(whole, "0")
	if len(whole) > 12 {
		return 0, fmt.Errorf("%q is too large", raw)
	}
	frac += strings.Repeat("0", scale-len(frac))
	value, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a number", raw)
	}
	return value, nil
}

// FormatFixed writes a value held in units of 10^-scale with exactly scale
// decimals and no grouping, so whatever the tool writes into a form reads
// back through ParseFixed unchanged.
func FormatFixed(v int64, scale int) string {
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	if scale == 0 {
		return sign + strconv.FormatInt(v, 10)
	}
	text := strconv.FormatInt(v, 10)
	if len(text) <= scale {
		text = strings.Repeat("0", scale-len(text)+1) + text
	}
	return sign + text[:len(text)-scale] + "." + text[len(text)-scale:]
}

// ParseInt reads a whole number (a slump in millimetres, an aggregate size).
// Thousands separators are not expected in any of these and are refused.
func ParseInt(raw string) (int, error) {
	text := strings.TrimSpace(raw)
	if !digitsOnly.MatchString(text) || len(text) > 6 {
		return 0, fmt.Errorf("%q is not a whole number", raw)
	}
	v, _ := strconv.Atoi(text)
	return v, nil
}

// mulDivRound returns a*b/d rounded half up, for non-negative a, b and a
// positive d. Used for batch targets: (kg per m3) x (m3) to the gram.
func mulDivRound(a, b, d int64) int64 {
	return (a*b*2 + d) / (2 * d)
}
