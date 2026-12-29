package batch

import (
	"errors"
	"strings"
	"testing"
)

func TestSlipNumbersAreGapFreeAndVoidKeepsItsNumber(t *testing.T) {
	b := newBook(t)
	b.Settings.Prefix = "BS-"
	e1 := issue(t, b, load("ABC Builders", 6000, "2026-12-02T08:00"), at(2, 8, 5))
	e2 := issue(t, b, load("ABC Builders", 6000, "2026-12-02T09:00"), at(2, 9, 5))
	if e1.Slip.Number != "BS-000001" || e2.Slip.Number != "BS-000002" {
		t.Fatalf("numbers %s %s", e1.Slip.Number, e2.Slip.Number)
	}
	if _, err := b.VoidSlip(1, e1.Seq, "rejected at site: slump 40 mm", "Op", at(2, 11, 0)); err != nil {
		t.Fatal(err)
	}
	e3 := issue(t, b, load("ABC Builders", 6000, "2026-12-02T12:00"), at(2, 12, 5))
	if e3.Slip.Number != "BS-000003" {
		t.Fatalf("a void freed its number: next is %s", e3.Slip.Number)
	}
	views := b.Slips()
	if len(views) != 3 || !views[0].Void || views[1].Void {
		t.Fatalf("views %+v", views)
	}
	day := b.Day("2026-12-02")
	if day.Litres != 12000 || day.Loads != 2 || len(day.Void) != 1 {
		t.Errorf("a void load was counted: %d L in %d loads, %d void", day.Litres, day.Loads, len(day.Void))
	}
	if _, err := b.CorrectSlip(1, e1.Seq, load("ABC Builders", 5000, ""), "x", "Op", at(2, 13, 0)); err == nil {
		t.Error("a void slip was corrected")
	}
}

func TestRevisionDoesNotRewriteIssuedSlips(t *testing.T) {
	b := newBook(t)
	issue(t, b, load("ABC Builders", 6000, "2026-12-03T08:00"), at(3, 8, 5))

	rev := m25("2026-12-05")
	rev.Materials[0].PerM3 = 320_000
	rev.Change = "cement up 20 kg after 7-day results"
	if _, err := b.AddMix(rev, "m25 ppc a", at(5, 9, 0)); err != nil {
		t.Fatal(err)
	}
	old := b.Slips()[0]
	if old.Slip.Mix.Revision != 1 || old.Slip.Mix.Materials[0].PerM3 != 300_000 {
		t.Fatalf("the issued slip now reads revision %d, %d g cement", old.Slip.Mix.Revision, old.Slip.Mix.Materials[0].PerM3)
	}
	if old.Lines[0].Target != 1_800_000 { // 300 kg x 6 m3
		t.Errorf("target %d", old.Lines[0].Target)
	}

	// A paper slip from 4 December typed on the 6th is sealed with revision 1, not 2.
	late := issue(t, b, load("ABC Builders", 6000, "2026-12-04T15:00"), at(6, 10, 0))
	if late.Slip.Mix.Revision != 1 {
		t.Errorf("a load batched before revision 2 was approved was sealed with revision %d", late.Slip.Mix.Revision)
	}
	now := issue(t, b, load("ABC Builders", 6000, ""), at(6, 10, 5))
	if now.Slip.Mix.Revision != 2 || now.Slip.BatchedAt != "2026-12-06T10:05" {
		t.Errorf("a load today got revision %d at %s", now.Slip.Mix.Revision, now.Slip.BatchedAt)
	}
	if !strings.Contains(strings.Join(b.Slips()[1].Flags, ";"), "entered 43 hour(s) after") {
		t.Errorf("a late entry was not flagged: %v", b.Slips()[1].Flags)
	}
	if _, err := b.IssueSlip(load("ABC Builders", 6000, "2026-11-30T15:00"), at(6, 10, 0)); err == nil {
		t.Error("a load batched before the design was approved was accepted")
	}
	if _, err := b.AddMix(m25("2026-12-04"), "M25-PPC-A", at(6, 11, 0)); err == nil {
		t.Error("a revision dated before the previous one was accepted")
	}
}

func TestRetiredDesignCannotBeBatched(t *testing.T) {
	b := newBook(t)
	issue(t, b, load("ABC Builders", 6000, "2026-12-03T08:00"), at(3, 8, 5))
	if _, err := b.RetireMix("M25-PPC-A", "2026-12-03", "replaced", "QC", at(4, 8, 0)); err == nil {
		t.Error("retired from a date that already has a load with it")
	}
	if _, err := b.RetireMix("M25-PPC-A", "2026-12-04", "replaced", "QC", at(4, 8, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := b.IssueSlip(load("ABC Builders", 6000, "2026-12-04T09:00"), at(4, 9, 5)); err == nil {
		t.Error("a retired design was batched")
	}
	if _, err := b.IssueSlip(load("ABC Builders", 6000, "2026-12-03T17:00"), at(4, 9, 5)); err != nil {
		t.Errorf("a load from before the retirement was refused: %v", err)
	}
}

// Trap 16: a correction recorded late must give the totals the corrected
// slip would have given had it been right first time.
func TestLateCorrectionGivesSameTotalsAsInOrder(t *testing.T) {
	late := newBook(t)
	e1 := issue(t, late, load("ABC Builders", 6000, "2026-12-02T08:00"), at(2, 8, 5))
	issue(t, late, load("XYZ Infra", 7000, "2026-12-03T08:00"), at(3, 8, 5))
	issue(t, late, load("ABC Builders", 6500, "2026-12-03T09:00"), at(3, 9, 5))
	fix := load("ABC Builders", 5500, "2026-12-03T07:30") // wrong quantity and wrong day
	if _, err := late.CorrectSlip(1, e1.Seq, fix, "ticket said 5.5 m3, loaded on the 3rd", "Supervisor", at(9, 10, 0)); err != nil {
		t.Fatal(err)
	}

	right := newBook(t)
	issue(t, right, fix, at(3, 7, 35))
	issue(t, right, load("XYZ Infra", 7000, "2026-12-03T08:00"), at(3, 8, 5))
	issue(t, right, load("ABC Builders", 6500, "2026-12-03T09:00"), at(3, 9, 5))

	for _, d := range []Date{"2026-12-02", "2026-12-03"} {
		a, b := late.Day(d), right.Day(d)
		if a.Litres != b.Litres || a.Loads != b.Loads {
			t.Errorf("%s: late correction %d L / %d loads, in order %d L / %d loads", d, a.Litres, a.Loads, b.Litres, b.Loads)
		}
		for i := range a.Materials {
			if a.Materials[i].Target != b.Materials[i].Target {
				t.Errorf("%s %s: %d vs %d", d, a.Materials[i].Name, a.Materials[i].Target, b.Materials[i].Target)
			}
		}
	}
	if got := late.Day("2026-12-03").Litres; got != 19000 {
		t.Errorf("3 December = %d L, want 19000", got)
	}
	ca, cb := late.CustomerWise("2026-12-01", "2026-12-31"), right.CustomerWise("2026-12-01", "2026-12-31")
	if ca.Litres != cb.Litres || ca.Customers[0].Litres != cb.Customers[0].Litres || ca.Customers[0].Litres != 12000 {
		t.Errorf("customer totals differ: %+v vs %+v", ca.Customers, cb.Customers)
	}
}

func TestCorrectionMustNameTheCurrentVersion(t *testing.T) {
	b := newBook(t)
	e1 := issue(t, b, load("ABC Builders", 6000, "2026-12-02T08:00"), at(2, 8, 5))
	c1, err := b.CorrectSlip(1, e1.Seq, load("ABC Builders", 5000, ""), "short load", "Sup", at(2, 9, 0))
	if err != nil {
		t.Fatal(err)
	}
	if c1.Slip.BatchedAt != "2026-12-02T08:00" {
		t.Errorf("a correction with no time moved the load to %s", c1.Slip.BatchedAt)
	}
	if _, err := b.CorrectSlip(1, e1.Seq, load("ABC Builders", 4000, ""), "stale", "Sup", at(2, 9, 5)); err == nil {
		t.Error("a correction from a stale screen was accepted")
	}
	if _, err := b.CorrectSlip(1, c1.Seq, load("ABC Builders", 5000, ""), "same", "Sup", at(2, 9, 5)); err == nil {
		t.Error("a correction that changes nothing was accepted")
	}
	if _, err := b.CorrectSlip(1, c1.Seq, load("ABC Builders", 4000, ""), "", "Sup", at(2, 9, 5)); err == nil {
		t.Error("a correction with no reason was accepted")
	}
	v := b.Slips()[0]
	if v.Slip.Litres != 5000 || len(v.History) != 2 || v.Slip.Number != e1.Slip.Number {
		t.Errorf("view %+v", v)
	}
}

func TestTolerancesAreSealedAndNeverReassure(t *testing.T) {
	b := newBook(t)
	in := load("ABC Builders", 6000, "2026-12-02T08:00")
	// Cement target 1800 kg: 1836 kg is exactly +2.00 %, 1836.001 kg is just over.
	in.Actuals = []Actual{{true, 1_836_000}, {true, 480_000}, {}, {true, 4_200_000}, {true, 2_700_000}, {true, 1_020_000}, {true, 22_800}}

	unconfirmed := issue(t, b, in, at(2, 8, 5))
	for _, l := range b.Slips()[0].Lines {
		if l.Status == "within" || l.Status == "outside" {
			t.Fatalf("%s judged %s with tolerances nobody confirmed", l.Name, l.Status)
		}
	}
	if b.Slips()[0].Lines[2].Status != "not recorded" {
		t.Errorf("a missing actual reads %q", b.Slips()[0].Lines[2].Status)
	}

	b.Settings.Tol = Tolerances{CementitiousBP: 200, OtherBP: 300, Source: "IS 4926:2003 Annex E-1(a)", ConfirmedBy: "QC", ConfirmedOn: "2026-12-02"}
	confirmed := issue(t, b, in, at(2, 8, 10))
	lines := b.Slips()[1].Lines
	if lines[0].Status != "within" || lines[0].DevBP != 200 {
		t.Errorf("exactly +2.00 %% read %q (%d bp)", lines[0].Status, lines[0].DevBP)
	}
	in.Actuals[0].Value = 1_836_001
	issue(t, b, in, at(2, 8, 15))
	if s := b.Slips()[2].Lines[0].Status; s != "outside" {
		t.Errorf("1 g over 2 %% read %q", s)
	}

	// Relaxing the setting afterwards changes nothing already issued.
	b.Settings.Tol.CementitiousBP = 1000
	if s := b.Slips()[2].Lines[0].Status; s != "outside" {
		t.Errorf("relaxing the tolerance rewrote a past load: %q", s)
	}
	if b.Slips()[0].Slip.Tol.Confirmed() || !b.Slips()[1].Slip.Tol.Confirmed() {
		t.Error("sealed tolerances moved")
	}
	// A correction keeps the tolerances the slip was issued under.
	in.Actuals[0].Value = 1_800_000
	c, err := b.CorrectSlip(1, unconfirmed.Seq, in, "panel printout re-read", "QC", at(2, 9, 0))
	if err != nil {
		t.Fatal(err)
	}
	if c.Slip.Tol.Confirmed() {
		t.Error("a correction picked up tolerances confirmed after the slip was issued")
	}
	_ = confirmed
}

func TestSlumpOutsideTheDesignBandIsFlagged(t *testing.T) {
	b := newBook(t)
	in := load("ABC Builders", 6000, "2026-12-02T08:00")
	in.SlumpMM = 125 // 100 + 25: on the edge, inside
	issue(t, b, in, at(2, 8, 5))
	in.SlumpMM = 126
	issue(t, b, in, at(2, 8, 10))
	v := b.Slips()
	if !v[0].SlumpOK || v[1].SlumpOK {
		t.Errorf("slump band: %v %v", v[0].SlumpOK, v[1].SlumpOK)
	}
	if b.Day("2026-12-02").Flagged != 1 {
		t.Errorf("flagged = %d", b.Day("2026-12-02").Flagged)
	}
}

func TestLoadsAreRefusedWhenTheyCannotBeRight(t *testing.T) {
	b := newBook(t)
	for name, in := range map[string]SlipInput{
		"future":      load("ABC Builders", 6000, "2026-12-02T09:00"),
		"zero":        load("ABC Builders", 0, ""),
		"huge":        load("ABC Builders", MaxLitres+1, ""),
		"no customer": load("  ", 6000, ""),
		"no mix":      {MixCode: "M30", Customer: "A", Site: "S", Vehicle: "V", Operator: "O", Litres: 6000},
		"bad time":    load("ABC Builders", 6000, "02/12/2026 08:00"),
	} {
		if _, err := b.IssueSlip(in, at(2, 8, 30)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := b.IssueSlip(load("ABC Builders", 6000, "2026-12-02T08:44"), at(2, 8, 30)); err != nil {
		t.Errorf("a panel clock 14 minutes fast was refused: %v", err)
	}
	empty := New()
	empty.AddMix(m25("2026-12-01"), "", at(1, 10, 0))
	if _, err := empty.IssueSlip(load("A", 6000, ""), at(2, 8, 0)); err == nil {
		t.Error("a slip was issued with no plant name to print")
	}
}

func TestCustomerTypedTwoWays(t *testing.T) {
	b := newBook(t)
	issue(t, b, load("ABC Builders", 6000, "2026-12-02T08:00"), at(2, 8, 5))
	issue(t, b, load("A.B.C. builders", 7000, "2026-12-02T09:00"), at(2, 9, 5))
	_, err := b.IssueSlip(load("ABC Bulders", 5000, "2026-12-02T10:00"), at(2, 10, 5))
	var la *LookAlikeError
	if !errors.As(err, &la) || len(la.Similar) != 1 {
		t.Fatalf("a near-miss spelling was accepted: %v", err)
	}
	in := load("ABC Bulders", 5000, "2026-12-02T10:00")
	in.NewCustomer = true
	issue(t, b, in, at(2, 10, 5))

	r := b.CustomerWise("2026-12-02", "2026-12-02")
	if len(r.Customers) != 2 {
		t.Fatalf("customers %+v", r.Customers)
	}
	abc := r.Customers[0]
	if abc.Litres != 13000 || len(abc.Spellings) != 2 || abc.Loads != 2 {
		t.Errorf("case and punctuation split a customer: %+v", abc)
	}
	if len(abc.LookAlikes) != 1 || abc.LookAlikes[0] != "ABC Bulders" {
		t.Errorf("the look-alike is not named beside the total: %v", abc.LookAlikes)
	}
}

func TestDayMaterialsCountLoadsThatRecordedNothing(t *testing.T) {
	b := newBook(t)
	in := load("ABC Builders", 6000, "2026-12-02T08:00")
	in.Actuals = []Actual{{true, 1_810_000}}
	issue(t, b, in, at(2, 8, 5))
	issue(t, b, load("ABC Builders", 7500, "2026-12-02T09:00"), at(2, 9, 5))
	d := b.Day("2026-12-02")
	c := d.Materials[0]
	// target: 300 kg x 6 m3 + 300 kg x 7.5 m3 = 4050 kg; actual only from the first load.
	if c.Target != 4_050_000 || c.Actual != 1_810_000 || c.TargetOfThem != 1_800_000 || c.Recorded != 1 || c.Missing != 1 {
		t.Errorf("cement %+v", c)
	}
	if d.Litres != 13500 || len(d.Mixes) != 1 || d.Mixes[0].Litres != 13500 {
		t.Errorf("day %+v", d)
	}
	if e := b.Day("2026-12-05"); e.Loads != 0 || len(e.Slips) != 0 || len(e.Materials) != 0 {
		t.Errorf("an empty day %+v", e)
	}
}

func TestFormShowingAnotherRevisionIsRefused(t *testing.T) {
	b := newBook(t)
	rev := m25("2026-12-05")
	rev.Change = "more cement"
	rev.Materials[0].PerM3 = 320_000
	r2, err := b.AddMix(rev, "M25-PPC-A", at(5, 9, 0))
	if err != nil {
		t.Fatal(err)
	}
	in := load("ABC Builders", 6000, "2026-12-04T15:00")
	in.ExpectMixSeq = r2.Seq
	if _, err := b.IssueSlip(in, at(6, 9, 0)); err == nil || !strings.Contains(err.Error(), "revision 1") {
		t.Errorf("quantities typed against revision 2 were sealed against revision 1: %v", err)
	}
	in.ExpectMixSeq = 1
	if _, err := b.IssueSlip(in, at(6, 9, 0)); err != nil {
		t.Error(err)
	}
}

func TestSmallLoadsAreJudgedAgainstTheExactTarget(t *testing.T) {
	b := newBook(t)
	b.Settings.Tol = Tolerances{CementitiousBP: 200, OtherBP: 300, Source: "IS 4926:2003 Annex E-1(a)", ConfirmedBy: "QC", ConfirmedOn: "2026-12-02"}
	rev := m25("2026-12-02")
	rev.Materials[6].PerM3 = 3_333 // PCE 3.333 kg/m3
	rev.Change = "PCE dose"
	if _, err := b.AddMix(rev, "M25-PPC-A", at(2, 7, 0)); err != nil {
		t.Fatal(err)
	}
	// 0.5 m3: PCE target 1.6665 kg, shown as 1.667. 1.717 kg is +3.03 %: outside, though only +3.00 % of the rounded figure.
	in := load("ABC Builders", 500, "2026-12-02T08:00")
	in.Actuals = []Actual{6: {true, 1_717}}
	issue(t, b, in, at(2, 8, 5))
	in.Actuals = []Actual{6: {true, 1_716}} // +2.97 %
	issue(t, b, in, at(2, 8, 6))
	v := b.Slips()
	if l := v[0].Lines[6]; l.Target != 1_667 || l.Status != "outside" || l.DevBP != 303 {
		t.Errorf("1.717 kg against 1.6665 kg: target %d, %s, %d bp", l.Target, l.Status, l.DevBP)
	}
	if l := v[1].Lines[6]; l.Status != "within" || l.DevBP != 297 {
		t.Errorf("1.716 kg against 1.6665 kg: %s, %d bp", l.Status, l.DevBP)
	}

	// A target that rounds to nothing (0.4 kg/m3 x 0.001 m3 = 0.4 g) is still judged, and does not break the book.
	rev = m25("2026-12-02")
	rev.Code, rev.Materials[6].PerM3 = "TRIAL", 400
	if _, err := b.AddMix(rev, "", at(2, 7, 30)); err != nil {
		t.Fatal(err)
	}
	tiny := load("Lab", 1, "2026-12-02T08:10")
	tiny.MixCode, tiny.NewCustomer, tiny.Actuals = "TRIAL", true, []Actual{6: {true, 1}}
	issue(t, b, tiny, at(2, 8, 15))
	l := b.Slips()[2].Lines[6]
	if l.Target != 0 || l.Status != "outside" || l.DevBP != 15_000 {
		t.Errorf("1 g against 0.4 g: target %d, %s, %d bp", l.Target, l.Status, l.DevBP)
	}
	if d := b.Day("2026-12-02"); d.Loads != 3 {
		t.Errorf("the day lost loads: %d", d.Loads)
	}
}

func TestHugeQuantitiesAreRefusedNotWrapped(t *testing.T) {
	b := newBook(t)
	b.Settings.Tol = Tolerances{CementitiousBP: 200, OtherBP: 300, Source: "x", ConfirmedBy: "QC", ConfirmedOn: "2026-12-02"}
	in := load("ABC Builders", 6000, "2026-12-02T08:00")
	in.Actuals = []Actual{{true, 930_000_000_000_000}} // 930 billion kg: overflowed to "within"
	if _, err := b.IssueSlip(in, at(2, 8, 5)); err == nil {
		t.Error("930,000,000,000 kg of cement was accepted")
	}
	// The largest quantity accepted, on the largest load, is still judged the right way.
	in = load("ABC Builders", MaxLitres, "2026-12-02T08:00")
	in.Actuals = []Actual{{true, MaxBatched}}
	issue(t, b, in, at(2, 8, 5))
	if l := b.Slips()[0].Lines[0]; l.Status != "outside" || l.DevBP <= 0 {
		t.Errorf("1,000,000 kg against 30,000 kg read %s, %d bp", l.Status, l.DevBP)
	}
}
