package batch

import (
	"fmt"
	"strings"
	"time"
)

// Date is a calendar date, YYYY-MM-DD.
type Date string

// ParseDate checks and normalises a date.
func ParseDate(raw string) (Date, error) {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("%q is not a date in YYYY-MM-DD form", raw)
	}
	return Date(t.Format("2006-01-02")), nil
}

// Clock is a plant-local wall-clock time, YYYY-MM-DDTHH:MM, as it reads on the
// batching panel. It carries no zone on purpose: the plant's day is the day on
// its own clock, and that is the day a load belongs to in the daily record.
type Clock string

// ParseClock checks and normalises a plant-local time.
func ParseClock(raw string) (Clock, error) {
	t, err := time.Parse("2006-01-02T15:04", strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("%q is not a date and time in YYYY-MM-DDTHH:MM form", raw)
	}
	return Clock(t.Format("2006-01-02T15:04")), nil
}

// Day is the date part of a plant-local time.
func (c Clock) Day() Date { return Date(string(c)[:10]) }

// ClockOf reads the plant-local wall clock off a time.
func ClockOf(t time.Time) Clock { return Clock(t.Format("2006-01-02T15:04")) }

func (c Clock) time() time.Time {
	t, _ := time.Parse("2006-01-02T15:04", string(c))
	return t
}

// Tolerances is the batching accuracy the plant judges each load against, in
// basis points (200 = 2 %). A copy is sealed into every slip, so relaxing a
// tolerance later cannot make a past load read clean.
//
// The values are the operator's to set. IS 4926:2003 Annex E-1(a), as first
// printed, gives 2 % for cement and mineral admixtures and 3 % for aggregate,
// chemical admixture and water; the standard carries one amendment this tool's
// author has not seen, and a Philippine plant works to its own specification.
// Until somebody confirms the figures, no load is judged against them.
type Tolerances struct {
	CementitiousBP int64  `json:"cementitiousBP"`
	OtherBP        int64  `json:"otherBP"`
	Source         string `json:"source"`
	ConfirmedBy    string `json:"confirmedBy"`
	ConfirmedOn    Date   `json:"confirmedOn"`
}

// Confirmed is true only when both figures are set and somebody has put their
// name to them.
func (t Tolerances) Confirmed() bool {
	return t.CementitiousBP > 0 && t.OtherBP > 0 && t.ConfirmedBy != "" && t.ConfirmedOn != ""
}

func (t Tolerances) forClass(c Class) int64 {
	if c.Cementitious() {
		return t.CementitiousBP
	}
	return t.OtherBP
}

// Actual is what the batching panel says went into the load for one material
// line, in thousandths of that line's unit. Recorded false means nobody typed
// it in; it is never read as nought.
type Actual struct {
	Recorded bool  `json:"recorded"`
	Value    int64 `json:"value"`
}

// Slip is one load: the dispatch ticket that goes with the truck and the batch
// record the plant keeps (IS 4926:2003 cl. 9.4 with Annex G, and cl. 10.2.1.4).
type Slip struct {
	Number  string `json:"number"`  // printed serial, e.g. "BS-000042"; fixed when first issued
	Serial  int    `json:"serial"`  // 1, 2, 3 ... gap-free
	Depot   string `json:"depot"`   // plant name or number, as it was when issued
	Market  string `json:"market"`  // "IN" or "PH"
	Warning string `json:"warning"` // the safety statement printed on the ticket

	Customer string `json:"customer"`
	Site     string `json:"site"`
	Vehicle  string `json:"vehicle"`
	Driver   string `json:"driver"`
	Operator string `json:"operator"` // plant operator who signs the ticket

	BatchedAt Clock `json:"batchedAt"` // time of loading as asserted by the operator
	Litres    int64 `json:"litres"`    // concrete loaded, thousandths of a m3
	SlumpMM   int   `json:"slumpMM"`   // estimated slump at the plant

	MixSeq  int        `json:"mixSeq"` // the log entry of the mix revision batched
	Mix     MixDesign  `json:"mix"`    // a sealed copy of that revision
	Actuals []Actual   `json:"actuals"`
	Tol     Tolerances `json:"tol"` // a sealed copy of the tolerances in force
	Remark  string     `json:"remark"`
}

// MaxLitres guards against a typo turning one truck into a day's production.
const MaxLitres = 100_000

// MaxPerM3 (10,000 kg or L in one m3, about four times what a cubic metre of
// concrete weighs) and MaxBatched (that much in the largest load) refuse a
// typo before it can overflow the arithmetic and read "within".
const (
	MaxPerM3   = 10_000_000
	MaxBatched = MaxPerM3 * MaxLitres / 1000
)

// LineCheck is one material line of a load, set against its target.
type LineCheck struct {
	Name   string `json:"name"`
	Class  Class  `json:"class"`
	Unit   Unit   `json:"unit"`
	Target int64  `json:"target"` // per-m3 quantity x m3 loaded, thousandths, half up (for display and totals)
	Actual Actual `json:"actual"`
	DevBP  int64  `json:"devBP"` // (actual - exact target) / exact target, basis points, half away from zero
	TolBP  int64  `json:"tolBP"`
	Status string `json:"status"` // "within", "outside", "not judged", "not recorded"
	Why    string `json:"why"`
}

// Lines sets each recorded actual against the target for this load. A line is
// judged only when the actual was recorded and the sealed tolerances were
// confirmed; otherwise it says which of the two is missing. The comparison is
// exact and made against the target before rounding, in millionths of the
// unit: |actual x 1000 - perM3 x litres| x 10000 <= tolerance x perM3 x litres.
// Judging the rounded target instead let a small partial load pass at 3.03 %
// and divided by zero when the target rounded to nothing.
func (s Slip) Lines() []LineCheck {
	out := make([]LineCheck, 0, len(s.Mix.Materials))
	for i, m := range s.Mix.Materials {
		exact := m.PerM3 * s.Litres // > 0: both are refused at 0, and both are capped so this cannot overflow
		lc := LineCheck{Name: m.Name, Class: m.Class, Unit: m.Unit, Target: mulDivRound(m.PerM3, s.Litres, 1000)}
		if i < len(s.Actuals) {
			lc.Actual = s.Actuals[i]
		}
		lc.TolBP = s.Tol.forClass(m.Class)
		switch {
		case !lc.Actual.Recorded:
			lc.Status, lc.Why = "not recorded", "the batched quantity was not entered"
		default:
			diff := lc.Actual.Value*1000 - exact
			lc.DevBP = signedRound(diff*10000, exact)
			abs := diff
			if abs < 0 {
				abs = -abs
			}
			switch {
			case !s.Tol.Confirmed():
				lc.Status, lc.Why = "not judged", "batching tolerances were not confirmed when this slip was issued"
			case abs*10000 <= lc.TolBP*exact:
				lc.Status = "within"
			default:
				lc.Status, lc.Why = "outside", fmt.Sprintf("off by more than %s %%", FormatFixed(lc.TolBP, 2))
			}
		}
		out = append(out, lc)
	}
	return out
}

// signedRound is n/d rounded half away from zero, d > 0.
func signedRound(n, d int64) int64 {
	if n < 0 {
		return -((-n*2 + d) / (2 * d))
	}
	return (n*2 + d) / (2 * d)
}

// SlumpInRange says whether the estimated slump is inside the design's band.
func (s Slip) SlumpInRange() bool {
	d := s.SlumpMM - s.Mix.TargetSlumpMM
	if d < 0 {
		d = -d
	}
	return d <= s.Mix.SlumpTolMM
}

func (s *Slip) clean() error {
	for _, f := range []*string{&s.Customer, &s.Site, &s.Vehicle, &s.Driver, &s.Operator, &s.Remark} {
		*f = strings.Join(strings.Fields(*f), " ")
	}
	for _, f := range []struct{ name, v string }{
		{"customer", s.Customer}, {"site", s.Site}, {"vehicle number", s.Vehicle}, {"plant operator", s.Operator},
	} {
		if f.v == "" {
			return fmt.Errorf("the %s is required on the ticket", f.name)
		}
	}
	for _, f := range []struct{ name, v string }{
		{"customer", s.Customer}, {"site", s.Site}, {"vehicle number", s.Vehicle}, {"driver", s.Driver},
		{"plant operator", s.Operator}, {"remark", s.Remark},
	} {
		if err := checkText(f.name, f.v); err != nil {
			return err
		}
	}
	if s.Litres <= 0 {
		return fmt.Errorf("the quantity loaded must be more than 0 m3")
	}
	if s.Litres > MaxLitres {
		return fmt.Errorf("%s m3 on one ticket is more than any truck carries; check the quantity", FormatFixed(s.Litres, 3))
	}
	if s.SlumpMM < 0 || s.SlumpMM > 300 {
		return fmt.Errorf("the estimated slump must be between 0 and 300 mm")
	}
	return nil
}

// VehicleKey folds "MH 12 AB 1234", "mh12-ab-1234" and "MH12AB1234" together.
func VehicleKey(v string) string { return Key(v) }
