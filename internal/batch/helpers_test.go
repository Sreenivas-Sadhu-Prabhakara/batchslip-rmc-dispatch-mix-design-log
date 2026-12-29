package batch

import (
	"testing"
	"time"
)

var ist = time.FixedZone("IST", 19800)

// at is a plant-local moment in December 2026.
func at(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, ist) }

// m25 is a made-up M25 design, per m3: cement 300 kg, fly ash 80 kg, sand
// 760 kg, 20 mm 700 kg, 10 mm 450 kg, water 170 L, plasticiser 3.8 kg.
func m25(approved Date) MixDesign {
	return MixDesign{
		Code: "M25-PPC-A", Grade: "M25", Basis: "IS 10262:2019", CementType: "OPC 53",
		MaxAggMM: 20, TargetSlumpMM: 100, SlumpTolMM: 25, AdmixtureType: "PCE superplasticiser",
		Materials: []Material{
			{Name: "OPC 53", Class: ClassCement, Unit: UnitKg, PerM3: 300_000},
			{Name: "Fly ash", Class: ClassMineral, Unit: UnitKg, PerM3: 80_000},
			{Name: "M-sand", Class: ClassFine, Unit: UnitKg, PerM3: 760_000},
			{Name: "20 mm", Class: ClassCoarse, Unit: UnitKg, PerM3: 700_000},
			{Name: "10 mm", Class: ClassCoarse, Unit: UnitKg, PerM3: 450_000},
			{Name: "Water", Class: ClassWater, Unit: UnitL, PerM3: 170_000},
			{Name: "PCE", Class: ClassChemical, Unit: UnitKg, PerM3: 3_800},
		},
		ApprovedBy: "QC engineer", ApprovedOn: approved, Reference: "TM-01",
	}
}

func newBook(t *testing.T) *Book {
	t.Helper()
	b := New()
	b.Settings.Plant = "Test plant 1"
	if _, err := b.AddMix(m25("2026-12-01"), "", at(1, 10, 0)); err != nil {
		t.Fatal(err)
	}
	return b
}

func load(customer string, litres int64, when Clock) SlipInput {
	return SlipInput{MixCode: "M25-PPC-A", Customer: customer, Site: "Plot 7", Vehicle: "KA 01 AB 1234",
		Operator: "Op", BatchedAt: when, Litres: litres, SlumpMM: 100}
}

func issue(t *testing.T, b *Book, in SlipInput, now time.Time) Entry {
	t.Helper()
	e, err := b.IssueSlip(in, now)
	if err != nil {
		t.Fatal(err)
	}
	return e
}
