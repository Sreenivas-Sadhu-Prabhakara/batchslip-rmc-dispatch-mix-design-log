package batch

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func chainOf(t *testing.T) *Book {
	t.Helper()
	b := newBook(t)
	e := issue(t, b, load("ABC Builders", 6000, "2026-12-02T08:00"), at(2, 8, 5))
	issue(t, b, load("XYZ Infra", 7000, "2026-12-02T09:00"), at(2, 9, 5))
	if _, err := b.CorrectSlip(1, e.Seq, load("ABC Builders", 5500, ""), "short", "Sup", at(2, 10, 0)); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestChainVerifiesWhenUntouched(t *testing.T) {
	b := chainOf(t)
	v := Verify(b.Entries)
	if !v.OK || v.Entries != 4 || v.Head != b.Entries[3].Hash {
		t.Fatalf("%+v", v)
	}
}

// Trap 5: mutate the serialised file, as someone with a text editor would,
// and the verify operation must name the entry.
func TestChainNamesTheEditedEntry(t *testing.T) {
	b := chainOf(t)
	raw, _ := json.Marshal(b)
	edited := bytes.Replace(raw, []byte(`"litres":7000`), []byte(`"litres":6000`), 1)
	if bytes.Equal(raw, edited) {
		t.Fatal("the test did not edit anything")
	}
	var back Book
	if err := json.Unmarshal(edited, &back); err != nil {
		t.Fatal(err)
	}
	v := Verify(back.Entries)
	if v.OK || v.BrokenAt != 3 || !strings.Contains(v.Problem, "changed") {
		t.Errorf("edit to entry 3 reported as %+v", v)
	}

	// An edit to the sealed mix inside a slip is caught the same way.
	edited = bytes.Replace(raw, []byte(`"perM3":300000`), []byte(`"perM3":280000`), 2)
	json.Unmarshal(edited, &back)
	if v := Verify(back.Entries); v.OK || v.BrokenAt != 1 {
		t.Errorf("edit to the mix: %+v", v)
	}

	removed := chainOf(t)
	removed.Entries = append(removed.Entries[:1], removed.Entries[2:]...)
	if v := Verify(removed.Entries); v.OK || v.BrokenAt != 2 {
		t.Errorf("a removed entry: %+v", v)
	}
}

func TestUnknownFormIsBroken(t *testing.T) {
	b := chainOf(t)
	b.Entries[1].V = "batchslip-entry-v9"
	if v := Verify(b.Entries); v.OK || v.BrokenAt != 2 {
		t.Errorf("%+v", v)
	}
}

// TestCanonicalV1IsPinned fails if the hashed form of an entry changes, for
// example because a field was added to Slip without omitempty. Every book
// already written would then verify as broken. Bump the version tag instead.
func TestCanonicalV1IsPinned(t *testing.T) {
	e := Entry{V: EntryV1, Seq: 1, Kind: KindRetire, RecordedAt: "2026-12-02T08:00:00+05:30", By: "QC", Reason: "r",
		Retire: &Retire{Code: "M25", From: "2026-12-03"}}
	body, _ := canonicalV1(e)
	want := `{"v":"batchslip-entry-v1","seq":1,"kind":"retire","recordedAt":"2026-12-02T08:00:00+05:30","by":"QC","reason":"r","retire":{"code":"M25","from":"2026-12-03"},"prevHash":"","hash":""}`
	if string(body) != want {
		t.Errorf("canonical form moved:\n got %s\nwant %s", body, want)
	}

	// The slip's own field set, as hashed. Adding a field here is a change of form.
	s, _ := json.Marshal(Slip{})
	wantSlip := `{"number":"","serial":0,"depot":"","market":"","warning":"","customer":"","site":"","vehicle":"","driver":"","operator":"","batchedAt":"","litres":0,"slumpMM":0,"mixSeq":0,"mix":{"code":"","revision":0,"grade":"","basis":"","cementType":"","maxAggMM":0,"targetSlumpMM":0,"slumpTolMM":0,"maxWC":0,"minCementitious":0,"admixtureType":"","materials":null,"approvedBy":"","approvedOn":"","reference":"","change":""},"actuals":null,"tol":{"cementitiousBP":0,"otherBP":0,"source":"","confirmedBy":"","confirmedOn":""},"remark":""}`
	if string(s) != wantSlip {
		t.Errorf("slip form moved:\n got %s\nwant %s", s, wantSlip)
	}
}

func TestCheckRefusesWhatCannotBeReplayed(t *testing.T) {
	if err := (&Book{Format: "something-else"}).Check(); err == nil {
		t.Error("a file without the format mark was opened")
	}
	b := chainOf(t)
	b.Entries[3].Ref = 99
	if err := b.Check(); err == nil {
		t.Error("a correction naming no slip was replayed")
	}
}
