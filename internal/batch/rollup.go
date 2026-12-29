package batch

import (
	"sort"
	"strings"
)

// MixTotal is one mix supplied on a day (IS 4926:2003 cl. 10.1.5: which mixes
// were supplied).
type MixTotal struct {
	Code     string `json:"code"`
	Revision int    `json:"revision"`
	Grade    string `json:"grade"`
	Litres   int64  `json:"litres"`
	Loads    int    `json:"loads"`
}

// MaterialTotal is one material used on a day: the sum of the targets and the
// sum of what the panel recorded, with the loads that recorded nothing counted
// so a short actual total is never mistaken for a saving.
type MaterialTotal struct {
	Name         string `json:"name"`
	Class        Class  `json:"class"`
	Unit         Unit   `json:"unit"`
	Target       int64  `json:"target"`
	Actual       int64  `json:"actual"`       // over the loads that recorded it
	TargetOfThem int64  `json:"targetOfThem"` // the targets of those same loads
	Recorded     int    `json:"recorded"`     // loads that recorded it
	Missing      int    `json:"missing"`      // loads that did not
}

// Spelling is one way a name was typed, and how many loads used it.
type Spelling struct {
	Name  string `json:"name"`
	Loads int    `json:"loads"`
}

// GradeTotal is concrete of one grade.
type GradeTotal struct {
	Grade  string `json:"grade"`
	Litres int64  `json:"litres"`
	Loads  int    `json:"loads"`
}

// CustomerTotal is concrete delivered to one customer. Names that differ only
// in case, spaces or punctuation are one customer; every spelling is listed,
// and names that are merely close are named in LookAlikes beside the total
// they might belong to.
type CustomerTotal struct {
	Key        string       `json:"key"`
	Name       string       `json:"name"` // the spelling used most
	Spellings  []Spelling   `json:"spellings"`
	Litres     int64        `json:"litres"`
	Loads      int          `json:"loads"`
	Grades     []GradeTotal `json:"grades"`
	Slips      []string     `json:"slips"`
	LookAlikes []string     `json:"lookAlikes"`
}

// DayReport is the daily production record for one plant-local date.
type DayReport struct {
	Date      Date            `json:"date"`
	Litres    int64           `json:"litres"`
	Loads     int             `json:"loads"`
	Slips     []SlipView      `json:"slips"`
	Void      []SlipView      `json:"void"`
	Mixes     []MixTotal      `json:"mixes"`
	Customers []CustomerTotal `json:"customers"`
	Materials []MaterialTotal `json:"materials"`
	Flagged   int             `json:"flagged"` // loads with a slump or batching flag
}

func inRange(d, from, to Date) bool { return d >= from && d <= to }

func live(views []SlipView, from, to Date) (cur, void []SlipView) {
	cur, void = []SlipView{}, []SlipView{}
	for _, v := range views {
		if !inRange(v.Slip.BatchedAt.Day(), from, to) {
			continue
		}
		if v.Void {
			void = append(void, v)
		} else {
			cur = append(cur, v)
		}
	}
	return cur, void
}

// Day builds the daily production record. A load belongs to the day of its
// time of loading as it now stands, so a correction recorded a week later
// moves or changes the load in the day it happened, not the day it was typed.
func (b *Book) Day(d Date) DayReport {
	r := DayReport{Date: d}
	r.Slips, r.Void = live(b.Slips(), d, d)
	mixes := map[int]*MixTotal{}
	var mixOrder []int
	mats := map[string]*MaterialTotal{}
	var matOrder []string
	for _, v := range r.Slips {
		r.Litres += v.Slip.Litres
		r.Loads++
		m := mixes[v.Slip.MixSeq]
		if m == nil {
			m = &MixTotal{Code: v.Slip.Mix.Code, Revision: v.Slip.Mix.Revision, Grade: v.Slip.Mix.Grade}
			mixes[v.Slip.MixSeq] = m
			mixOrder = append(mixOrder, v.Slip.MixSeq)
		}
		m.Litres += v.Slip.Litres
		m.Loads++
		flagged := !v.SlumpOK
		for _, l := range v.Lines {
			k := Key(l.Name) + "|" + string(l.Unit)
			t := mats[k]
			if t == nil {
				t = &MaterialTotal{Name: l.Name, Class: l.Class, Unit: l.Unit}
				mats[k] = t
				matOrder = append(matOrder, k)
			}
			t.Target += l.Target
			if l.Actual.Recorded {
				t.Actual += l.Actual.Value
				t.TargetOfThem += l.Target
				t.Recorded++
			} else {
				t.Missing++
			}
			flagged = flagged || l.Status == "outside"
		}
		if flagged {
			r.Flagged++
		}
	}
	for _, s := range mixOrder {
		r.Mixes = append(r.Mixes, *mixes[s])
	}
	for _, k := range matOrder {
		r.Materials = append(r.Materials, *mats[k])
	}
	if r.Mixes == nil {
		r.Mixes = []MixTotal{}
	}
	if r.Materials == nil {
		r.Materials = []MaterialTotal{}
	}
	r.Customers = customerTotals(r.Slips)
	return r
}

// CustomerReport is concrete delivered per customer over a date range.
type CustomerReport struct {
	From      Date            `json:"from"`
	To        Date            `json:"to"`
	Litres    int64           `json:"litres"`
	Loads     int             `json:"loads"`
	VoidLoads int             `json:"voidLoads"`
	Customers []CustomerTotal `json:"customers"`
}

// CustomerWise totals every current, non-void load batched in [from, to].
func (b *Book) CustomerWise(from, to Date) CustomerReport {
	cur, void := live(b.Slips(), from, to)
	r := CustomerReport{From: from, To: to, VoidLoads: len(void), Customers: customerTotals(cur)}
	for _, v := range cur {
		r.Litres += v.Slip.Litres
		r.Loads++
	}
	return r
}

func customerTotals(views []SlipView) []CustomerTotal {
	by := map[string]*CustomerTotal{}
	spell := map[string]map[string]int{}
	grades := map[string]map[string]*GradeTotal{}
	var order []string
	for _, v := range views {
		k := Key(v.Slip.Customer)
		c := by[k]
		if c == nil {
			c = &CustomerTotal{Key: k}
			by[k] = c
			spell[k] = map[string]int{}
			grades[k] = map[string]*GradeTotal{}
			order = append(order, k)
		}
		c.Litres += v.Slip.Litres
		c.Loads++
		c.Slips = append(c.Slips, v.Slip.Number)
		spell[k][v.Slip.Customer]++
		gk := Key(v.Slip.Mix.Grade)
		g := grades[k][gk]
		if g == nil {
			g = &GradeTotal{Grade: v.Slip.Mix.Grade}
			grades[k][gk] = g
		}
		g.Litres += v.Slip.Litres
		g.Loads++
	}
	out := make([]CustomerTotal, 0, len(order))
	for _, k := range order {
		c := by[k]
		for name, n := range spell[k] {
			c.Spellings = append(c.Spellings, Spelling{Name: name, Loads: n})
		}
		sort.Slice(c.Spellings, func(i, j int) bool {
			if c.Spellings[i].Loads != c.Spellings[j].Loads {
				return c.Spellings[i].Loads > c.Spellings[j].Loads
			}
			return c.Spellings[i].Name < c.Spellings[j].Name
		})
		c.Name = c.Spellings[0].Name
		for _, g := range grades[k] {
			c.Grades = append(c.Grades, *g)
		}
		sort.Slice(c.Grades, func(i, j int) bool { return c.Grades[i].Grade < c.Grades[j].Grade })
		c.LookAlikes = []string{}
		out = append(out, *c)
	}
	for i := range out {
		for j := range out {
			if i != j && LookAlike(out[i].Key, out[j].Key) {
				out[i].LookAlikes = append(out[i].LookAlikes, out[j].Name)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// LookAlike says whether two folded names are close enough that they may be
// one customer typed two ways: one starts with the other ("abcbuilders" and
// "abcbuilderspvtltd"), or they are at most two letters apart. It only ever
// warns; it never merges.
func LookAlike(a, b string) bool {
	if a == b || len(a) < 4 || len(b) < 4 {
		return false
	}
	if strings.HasPrefix(a, b) || strings.HasPrefix(b, a) {
		return true
	}
	return editDistance(a, b) <= 2
}

func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}
