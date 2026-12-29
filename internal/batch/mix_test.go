package batch

import (
	"strings"
	"testing"
)

func TestDerivedFiguresAreExact(t *testing.T) {
	m := m25("2026-12-01")
	if err := m.validate(); err != nil {
		t.Fatal(err)
	}
	// 170 / (300 + 80) = 0.44736... -> 0.447
	if got := m.WC(); got != 447 {
		t.Errorf("w/c = %d", got)
	}
	if got := m.Cementitious(); got != 380_000 {
		t.Errorf("cementitious = %d", got)
	}
	if got := m.MassPerM3(); got != 2_463_800 {
		t.Errorf("mass = %d", got)
	}
}

func TestMixRefusesItsOwnLimitsBroken(t *testing.T) {
	m := m25("2026-12-01")
	m.MaxWC = 445 // 0.447 is above it
	if err := m.validate(); err == nil || !strings.Contains(err.Error(), "0.447") {
		t.Errorf("w/c above the stated maximum was accepted: %v", err)
	}
	m = m25("2026-12-01")
	m.MaxWC = 447 // 170/380 = 0.44736: displays as 0.447 but is above it
	if err := m.validate(); err == nil {
		t.Error("0.44736 passed a 0.447 limit because of display rounding")
	}
	m = m25("2026-12-01")
	m.MaxWC = 450
	if err := m.validate(); err != nil {
		t.Errorf("0.447 against 0.450 refused: %v", err)
	}
	m = m25("2026-12-01")
	m.MinCementitious = 400_000
	if err := m.validate(); err == nil {
		t.Error("380 kg/m3 passed a 400 kg/m3 minimum")
	}
}

func TestMixRefusesBadLines(t *testing.T) {
	for name, mutate := range map[string]func(*MixDesign){
		"zero line":          func(m *MixDesign) { m.Materials[2].PerM3 = 0 },
		"cement by volume":   func(m *MixDesign) { m.Materials[0].Unit = UnitL },
		"no water":           func(m *MixDesign) { m.Materials = m.Materials[:5] },
		"duplicate":          func(m *MixDesign) { m.Materials[4].Name = "20MM" },
		"unknown class":      func(m *MixDesign) { m.Materials[2].Class = "sand" },
		"admixture unnamed":  func(m *MixDesign) { m.AdmixtureType = "none" },
		"tolerance >= slump": func(m *MixDesign) { m.SlumpTolMM = 100 },
		"control character":  func(m *MixDesign) { m.Grade = "M25\x1f" },
		"line over 10 t/m3":  func(m *MixDesign) { m.Materials[0].PerM3 = MaxPerM3 + 1 },
		"w/c typed as 45":    func(m *MixDesign) { m.MaxWC = 45_000 },
	} {
		m := m25("2026-12-01")
		mutate(&m)
		if err := m.validate(); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
