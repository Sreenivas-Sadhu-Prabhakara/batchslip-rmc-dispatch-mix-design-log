package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/batchslip-rmc-dispatch-mix-design-log/internal/batch"
)

// Trap 23: a damaged file must never open as an empty book.
func TestDamagedFilesAreRefused(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"empty":     "",
		"cut off":   `{"format":"batchslip-book-v1","settings":{},"entries":[{"v":"batchslip-en`,
		"not ours":  `{}`,
		"other app": `{"permits":[]}`,
	} {
		path := filepath.Join(dir, strings.ReplaceAll(name, " ", "-")+".json")
		os.WriteFile(path, []byte(content), 0o600)
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s file opened", name)
		} else if !strings.Contains(err.Error(), path) {
			t.Errorf("%s: the message does not name the file: %v", name, err)
		}
	}
}

func TestAMissingFileStartsEmptyAndWritesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.json")
	s, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("opening created the file")
	}
	s.Read(func(b *batch.Book) {
		if b.Format != batch.Format || len(b.Entries) != 0 {
			t.Errorf("%+v", b)
		}
	})
}

func TestAFailedWriteChangesNeitherMemoryNorDisk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.json")
	s, _ := OpenStore(path)
	s.Write(func(b *batch.Book) error { b.Settings.Plant = "Plant 1"; return nil })
	before, _ := os.ReadFile(path)
	err := s.Write(func(b *batch.Book) error { b.Settings.Plant = "changed"; return errors.New("refused") })
	if err == nil {
		t.Fatal("the error was lost")
	}
	after, _ := os.ReadFile(path)
	s.Read(func(b *batch.Book) {
		if b.Settings.Plant != "Plant 1" || string(before) != string(after) {
			t.Error("a refused change leaked")
		}
	})
}

func TestABrokenChainStillOpensAndSaysSo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.json")
	s, _ := OpenStore(path)
	// Build a one-entry book, then edit it by hand.
	b := batch.New()
	b.Settings.Plant = "P"
	m := batch.MixDesign{Code: "M20", Grade: "M20", Basis: "b", CementType: "c", MaxAggMM: 20, TargetSlumpMM: 75, SlumpTolMM: 25,
		ApprovedBy: "QC", ApprovedOn: "2026-12-01", Materials: []batch.Material{{Name: "C", Class: batch.ClassCement, Unit: batch.UnitKg, PerM3: 300_000}, {Name: "W", Class: batch.ClassWater, Unit: batch.UnitL, PerM3: 180_000}}}
	if _, err := b.AddMix(m, "", fixedNow); err != nil {
		t.Fatal(err)
	}
	s.Write(func(x *batch.Book) error { *x = *b; return nil })
	raw, _ := os.ReadFile(path)
	os.WriteFile(path, []byte(strings.Replace(string(raw), `"perM3": 300000`, `"perM3": 280000`, 1)), 0o600)
	again, err := OpenStore(path)
	if err != nil {
		t.Fatalf("a hand-edited book was refused rather than shown: %v", err)
	}
	if v := again.Verify(); v.OK || v.BrokenAt != 1 {
		t.Errorf("%+v", v)
	}
}
