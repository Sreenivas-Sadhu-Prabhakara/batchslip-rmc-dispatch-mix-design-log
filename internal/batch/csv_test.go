package batch

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
)

func TestSlipsCSVOneRowPerLineAndNoFormulas(t *testing.T) {
	b := newBook(t)
	in := load("=HYPERLINK(\"x\")", 6000, "2026-12-02T08:00")
	in.NewCustomer = true
	in.Actuals = []Actual{{true, 1_812_000}}
	e := issue(t, b, in, at(2, 8, 5))
	b.VoidSlip(1, e.Seq, "rejected", "Op", at(2, 9, 0))
	var buf bytes.Buffer
	if err := WriteSlipsCSV(&buf, b, "2026-12-01", "2026-12-31"); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1+7 {
		t.Fatalf("%d rows", len(rows))
	}
	r := rows[1]
	if r[1] != "void" || !strings.HasPrefix(r[3], "'=") || r[11] != "6.000" || r[18] != "1800.000" || r[19] != "1812.000" || r[20] != "0.67" || r[22] != "not judged" {
		t.Errorf("row %q", r)
	}
	if rows[2][19] != "" || rows[2][22] != "not recorded" {
		t.Errorf("a missing actual exported as %q / %q", rows[2][19], rows[2][22])
	}
	buf.Reset()
	WriteSlipsCSV(&buf, b, "2026-12-03", "2026-12-31")
	if strings.Count(buf.String(), "\n") != 1 {
		t.Error("the date range was ignored")
	}
}

func TestLogCSVCarriesTheHashes(t *testing.T) {
	b := chainOf(t)
	var buf bytes.Buffer
	if err := WriteLogCSV(&buf, b); err != nil {
		t.Fatal(err)
	}
	rows, _ := csv.NewReader(&buf).ReadAll()
	if len(rows) != 5 || rows[4][8] != b.Entries[3].Hash || rows[4][4] != "2" {
		t.Errorf("rows %q", rows)
	}
}
