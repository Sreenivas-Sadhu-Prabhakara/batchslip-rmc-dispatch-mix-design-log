package batch

import (
	"strings"
	"testing"
)

func TestParseFixedAcceptsWellFormedGrouping(t *testing.T) {
	cases := map[string]int64{
		"7":            7000,
		"7.5":          7500,
		".5":           500,
		"0.125":        125,
		"1,000":        1_000_000,
		"1,250.5":      1_250_500,
		"100,000":      100_000_000,
		"1,00,000":     100_000_000, // Indian grouping
		"12,34,567.25": 1_234_567_250,
		" 360 ":        360_000,
	}
	for in, want := range cases {
		got, err := ParseFixed(in, 3)
		if err != nil || got != want {
			t.Errorf("ParseFixed(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
}

func TestParseFixedRefusesAmbiguousCommas(t *testing.T) {
	for _, in := range []string{"1,5", "80,50", "1,00,00", "1,0000", ",500", "7,5.0", "7.5,0", "1.000,5", "7.", "-1", "1e3", "seven", "", "7.0001", "1..2"} {
		if v, err := ParseFixed(in, 3); err == nil {
			t.Errorf("ParseFixed(%q) = %d, want an error", in, v)
		} else if in != "" && !strings.Contains(err.Error(), in) {
			t.Errorf("ParseFixed(%q): message %q does not repeat what was typed", in, err)
		}
	}
}

func TestFormatFixedRoundTrips(t *testing.T) {
	for _, v := range []int64{0, 1, 999, 1000, 7500, 360_000, 1_234_567_250} {
		text := FormatFixed(v, 3)
		back, err := ParseFixed(text, 3)
		if err != nil || back != v {
			t.Errorf("%d -> %q -> %d, %v", v, text, back, err)
		}
	}
	if got := FormatFixed(5, 3); got != "0.005" {
		t.Errorf("FormatFixed(5,3) = %q", got)
	}
	if got := FormatFixed(-201, 2); got != "-2.01" {
		t.Errorf("FormatFixed(-201,2) = %q", got)
	}
}

func TestParseIntRefusesGrouping(t *testing.T) {
	if _, err := ParseInt("1,00"); err == nil {
		t.Error("ParseInt accepted a comma")
	}
	if v, err := ParseInt(" 100 "); err != nil || v != 100 {
		t.Errorf("ParseInt(100) = %d, %v", v, err)
	}
}

func TestMulDivRoundHalfUp(t *testing.T) {
	// 4.8 kg/m3 of admixture x 0.5 m3 = 2.4 kg exactly; 1 g/m3 x 0.5 m3 = 0.5 g rounds up to 1 g.
	if got := mulDivRound(4800, 500, 1000); got != 2400 {
		t.Errorf("got %d", got)
	}
	if got := mulDivRound(1, 500, 1000); got != 1 {
		t.Errorf("half did not round up: %d", got)
	}
	if got := mulDivRound(1, 499, 1000); got != 0 {
		t.Errorf("below half rounded up: %d", got)
	}
}
