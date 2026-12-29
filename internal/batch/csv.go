package batch

import (
	"encoding/csv"
	"io"
	"strconv"
	"strings"
)

// cell keeps a typed name from running as a formula when the export is opened
// in a spreadsheet.
func cell(s string) string {
	if s != "" && strings.ContainsAny(s[:1], "=+-@\t\r") {
		return "'" + s
	}
	return s
}

// WriteSlipsCSV writes the batch record of every slip batched in [from, to],
// one row per material line, void slips included and marked. Quantities are
// plain decimals with a point and no grouping, in the unit named beside them.
func WriteSlipsCSV(w io.Writer, b *Book, from, to Date) error {
	out := csv.NewWriter(w)
	header := []string{
		"slip", "status", "time_of_loading", "customer", "site", "vehicle", "driver", "operator",
		"design", "revision", "grade", "m3", "slump_mm", "design_slump_mm", "slump_tol_mm",
		"material", "class", "unit", "target", "batched", "deviation_pct", "tolerance_pct", "batching",
		"tolerances_confirmed_by", "issued_at", "last_entry", "flags",
	}
	if err := out.Write(header); err != nil {
		return err
	}
	for _, v := range b.Slips() {
		if !inRange(v.Slip.BatchedAt.Day(), from, to) {
			continue
		}
		status := "current"
		if v.Void {
			status = "void"
		}
		for _, l := range v.Lines {
			batched, dev := "", ""
			if l.Actual.Recorded {
				batched, dev = FormatFixed(l.Actual.Value, 3), FormatFixed(l.DevBP, 2)
			}
			s := v.Slip
			row := []string{
				s.Number, status, strings.Replace(string(s.BatchedAt), "T", " ", 1), cell(s.Customer), cell(s.Site), cell(s.Vehicle), cell(s.Driver), cell(s.Operator),
				cell(s.Mix.Code), strconv.Itoa(s.Mix.Revision), cell(s.Mix.Grade), FormatFixed(s.Litres, 3),
				strconv.Itoa(s.SlumpMM), strconv.Itoa(s.Mix.TargetSlumpMM), strconv.Itoa(s.Mix.SlumpTolMM),
				cell(l.Name), string(l.Class), string(l.Unit), FormatFixed(l.Target, 3), batched, dev, FormatFixed(l.TolBP, 2), l.Status,
				cell(s.Tol.ConfirmedBy), v.IssuedAt, strconv.Itoa(v.Seq), cell(strings.Join(v.Flags, "; ")),
			}
			if err := out.Write(row); err != nil {
				return err
			}
		}
	}
	out.Flush()
	return out.Error()
}

// WriteLogCSV writes every entry of the book with its hashes, so an auditor
// holding the file and this export can see each entry and where it sits in
// the chain.
func WriteLogCSV(w io.Writer, b *Book) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{"seq", "kind", "recorded_at", "by", "refers_to", "reason", "what", "prev_hash", "hash"}); err != nil {
		return err
	}
	for _, e := range b.Entries {
		what := ""
		switch {
		case e.Mix != nil:
			what = e.Mix.Code + " rev " + strconv.Itoa(e.Mix.Revision) + " " + e.Mix.Grade + " approved " + string(e.Mix.ApprovedOn)
		case e.Retire != nil:
			what = e.Retire.Code + " retired from " + string(e.Retire.From)
		case e.Slip != nil:
			what = e.Slip.Number + " " + FormatFixed(e.Slip.Litres, 3) + " m3 " + e.Slip.Mix.Grade + " to " + e.Slip.Customer
		}
		ref := ""
		if e.Ref > 0 {
			ref = strconv.Itoa(e.Ref)
		}
		row := []string{strconv.Itoa(e.Seq), string(e.Kind), e.RecordedAt, cell(e.By), ref, cell(e.Reason), cell(what), e.PrevHash, e.Hash}
		if err := out.Write(row); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}
