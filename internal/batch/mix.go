package batch

import (
	"fmt"
	"strings"
)

// Class is what a constituent is. It decides which batching tolerance applies
// (IS 4926:2003 Annex E-1(a) groups cement with mineral admixtures, and
// aggregates with chemical admixtures and water) and which lines go into the
// water/cementitious ratio.
type Class string

const (
	ClassCement   Class = "cement"
	ClassMineral  Class = "mineral"  // fly ash, GGBS, silica fume
	ClassFine     Class = "fine"     // sand, M-sand
	ClassCoarse   Class = "coarse"   // 20 mm, 10 mm
	ClassWater    Class = "water"    //
	ClassChemical Class = "chemical" // plasticiser, retarder
)

// Classes in the order a mix design lists them.
var Classes = []Class{ClassCement, ClassMineral, ClassFine, ClassCoarse, ClassWater, ClassChemical}

func (c Class) valid() bool {
	for _, k := range Classes {
		if c == k {
			return true
		}
	}
	return false
}

// Cementitious is true for the lines that are the binder.
func (c Class) Cementitious() bool { return c == ClassCement || c == ClassMineral }

// Unit of a constituent. Cement, mineral admixture and aggregate are always
// weighed; water and chemical admixture may be metered by volume (IS 4926:2003
// cl. 9.1.3).
type Unit string

const (
	UnitKg Unit = "kg"
	UnitL  Unit = "L"
)

// Material is one line of a mix design: how much of one constituent goes into
// one cubic metre. PerM3 is in thousandths of the unit (grams or millilitres).
type Material struct {
	Name  string `json:"name"`
	Class Class  `json:"class"`
	Unit  Unit   `json:"unit"`
	PerM3 int64  `json:"perM3"`
}

// MixDesign is one approved revision of a mix. The tool records what the
// plant's engineer approved; it does not proportion a mix and it does not
// check one against IS 10262 or ACI 211.1.
type MixDesign struct {
	Code       string `json:"code"`     // the plant's own design code, e.g. "M25-PPC-A"
	Revision   int    `json:"revision"` // assigned by the book, from 1
	Grade      string `json:"grade"`    // as the purchaser specifies it: "M25", "fc' 28 MPa"
	Basis      string `json:"basis"`    // "IS 10262:2019", "ACI 211.1", trial-mix report
	CementType string `json:"cementType"`
	MaxAggMM   int    `json:"maxAggMM"` // nominal maximum size of aggregate

	TargetSlumpMM int `json:"targetSlumpMM"`
	SlumpTolMM    int `json:"slumpTolMM"` // the band the engineer accepts either side of the target

	// Limits the purchaser specified, if any; 0 means not specified.
	MaxWC           int64 `json:"maxWC"`           // thousandths
	MinCementitious int64 `json:"minCementitious"` // grams per m3

	AdmixtureType string     `json:"admixtureType"` // generic type to print on the ticket, or "none"
	Materials     []Material `json:"materials"`

	ApprovedBy string `json:"approvedBy"`
	ApprovedOn Date   `json:"approvedOn"`
	Reference  string `json:"reference"` // lab or trial-mix report number
	Change     string `json:"change"`    // what this revision changed; required from revision 2
}

// Key folds a code so "M25-PPC-A", "m25 ppc a" and "M25PPCA" are one design.
func Key(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 0x7f {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Cementitious is the binder content per m3 in grams.
func (m MixDesign) Cementitious() int64 {
	var sum int64
	for _, x := range m.Materials {
		if x.Class.Cementitious() {
			sum += x.PerM3
		}
	}
	return sum
}

// Water per m3 in grams. A litre of water is taken as a kilogram.
func (m MixDesign) Water() int64 {
	var sum int64
	for _, x := range m.Materials {
		if x.Class == ClassWater {
			sum += x.PerM3
		}
	}
	return sum
}

// WC is water divided by cementitious content, from the quantities entered,
// in thousandths, rounded half up. It is the batched water: free water as
// IS 10262 defines it also depends on aggregate absorption and moisture, which
// this tool does not hold.
func (m MixDesign) WC() int64 {
	c := m.Cementitious()
	if c == 0 {
		return 0
	}
	return mulDivRound(m.Water(), 1000, c)
}

// MassPerM3 is the sum of every line in kilograms-or-litres, in thousandths;
// a sanity figure for the engineer, not a verdict.
func (m MixDesign) MassPerM3() int64 {
	var sum int64
	for _, x := range m.Materials {
		sum += x.PerM3
	}
	return sum
}

func (m *MixDesign) validate() error {
	m.Code = strings.TrimSpace(m.Code)
	m.Grade = strings.TrimSpace(m.Grade)
	m.Basis = strings.TrimSpace(m.Basis)
	m.CementType = strings.TrimSpace(m.CementType)
	m.AdmixtureType = strings.TrimSpace(m.AdmixtureType)
	m.ApprovedBy = strings.TrimSpace(m.ApprovedBy)
	m.Reference = strings.TrimSpace(m.Reference)
	m.Change = strings.TrimSpace(m.Change)
	for _, f := range []struct{ name, v string }{
		{"design code", m.Code}, {"grade", m.Grade}, {"design basis", m.Basis},
		{"cement type", m.CementType}, {"approved by", m.ApprovedBy},
	} {
		if f.v == "" {
			return fmt.Errorf("the %s is required", f.name)
		}
	}
	if Key(m.Code) == "" {
		return fmt.Errorf("the design code needs at least one letter or digit")
	}
	for _, f := range []struct{ name, v string }{
		{"design code", m.Code}, {"grade", m.Grade}, {"design basis", m.Basis}, {"cement type", m.CementType},
		{"admixture type", m.AdmixtureType}, {"approved by", m.ApprovedBy}, {"reference", m.Reference}, {"change", m.Change},
	} {
		if err := checkText(f.name, f.v); err != nil {
			return err
		}
	}
	if m.ApprovedOn == "" {
		return fmt.Errorf("the approval date is required")
	}
	if m.MaxAggMM <= 0 || m.MaxAggMM > 150 {
		return fmt.Errorf("the nominal maximum aggregate size must be given in mm")
	}
	if m.TargetSlumpMM <= 0 || m.TargetSlumpMM > 300 {
		return fmt.Errorf("the target slump must be between 1 and 300 mm")
	}
	if m.SlumpTolMM < 0 || m.SlumpTolMM >= m.TargetSlumpMM {
		return fmt.Errorf("the slump tolerance must be at least 0 and smaller than the target slump")
	}
	if len(m.Materials) == 0 || len(m.Materials) > 20 {
		return fmt.Errorf("a mix design needs between 1 and 20 material lines")
	}
	var hasCement, hasWater, hasChemical bool
	seen := map[string]bool{}
	for i := range m.Materials {
		x := &m.Materials[i]
		x.Name = strings.TrimSpace(x.Name)
		line := fmt.Sprintf("material line %d", i+1)
		if x.Name == "" {
			return fmt.Errorf("%s has no name", line)
		}
		if err := checkText(line, x.Name); err != nil {
			return err
		}
		if seen[Key(x.Name)] {
			return fmt.Errorf("%q is listed twice; one line per material", x.Name)
		}
		seen[Key(x.Name)] = true
		if !x.Class.valid() {
			return fmt.Errorf("%s (%s) has no known class", line, x.Name)
		}
		if x.Unit != UnitKg && x.Unit != UnitL {
			return fmt.Errorf("%s (%s) must be in kg or L", line, x.Name)
		}
		if x.Unit == UnitL && x.Class != ClassWater && x.Class != ClassChemical {
			return fmt.Errorf("%s (%s): only water and chemical admixture may be measured by volume", line, x.Name)
		}
		if x.PerM3 <= 0 {
			// A zero line would make every batch target zero and every deviation meaningless.
			return fmt.Errorf("%s (%s) has no quantity; remove the line instead", line, x.Name)
		}
		if x.PerM3 > MaxPerM3 {
			return fmt.Errorf("%s (%s): %s %s in one m3 is more than a cubic metre of concrete holds; check the number", line, x.Name, FormatFixed(x.PerM3, 3), x.Unit)
		}
		hasCement = hasCement || x.Class == ClassCement
		hasWater = hasWater || x.Class == ClassWater
		hasChemical = hasChemical || x.Class == ClassChemical
	}
	if !hasCement || !hasWater {
		return fmt.Errorf("a mix design needs at least one cement line and one water line")
	}
	if hasChemical && (m.AdmixtureType == "" || strings.EqualFold(m.AdmixtureType, "none")) {
		return fmt.Errorf("the mix has a chemical admixture line: name its generic type, it is printed on every ticket (IS 4926:2003 cl. 4.5.4)")
	}
	if m.AdmixtureType == "" {
		m.AdmixtureType = "none"
	}
	if m.MaxWC > 2000 {
		return fmt.Errorf("a maximum water/cement ratio of %s is not a ratio; type it as a decimal, as in 0.45", FormatFixed(m.MaxWC, 3))
	}
	if m.MaxWC > 0 && m.Water()*1000 > m.MaxWC*m.Cementitious() {
		return fmt.Errorf("water/cementitious %s (%s kg water / %s kg cementitious) is above the maximum %s you entered for this mix",
			FormatFixed(mulDivRound(m.Water(), 10000, m.Cementitious()), 4), FormatFixed(m.Water(), 3), FormatFixed(m.Cementitious(), 3), FormatFixed(m.MaxWC, 3))
	}
	if m.MinCementitious > 0 && m.Cementitious() < m.MinCementitious {
		return fmt.Errorf("cementitious content %s kg/m3 is below the minimum %s kg/m3 you entered for this mix", FormatFixed(m.Cementitious(), 3), FormatFixed(m.MinCementitious, 3))
	}
	return nil
}

// checkText refuses control characters in typed text: they break the CSV
// export and the printed slip, and have no business in a batch record.
func checkText(field, value string) error {
	if len(value) > 300 {
		return fmt.Errorf("the %s is longer than 300 characters", field)
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("the %s contains a control character", field)
		}
	}
	return nil
}
