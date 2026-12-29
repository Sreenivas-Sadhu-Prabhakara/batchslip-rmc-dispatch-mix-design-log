package batch

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Format marks a data file as this tool's book. A file without it — "{}", a
// file from another tool — is refused rather than opened as an empty book.
const Format = "batchslip-book-v1"

// DefaultWarning is the safety statement IS 4926:2003 Annex G-1(t) asks every
// ticket to carry. The wording is this tool's; the plant may replace it.
const DefaultWarning = "Wet concrete and cement can burn skin and eyes. Wear gloves, boots and eye protection, and wash off any concrete on the skin with clean water at once."

// Settings are the plant's own details. They are not history: what a slip
// printed is sealed into the slip itself.
type Settings struct {
	Plant   string     `json:"plant"`  // name or number of the depot, printed on the ticket
	Market  string     `json:"market"` // "IN" or "PH"
	Prefix  string     `json:"prefix"` // slip number prefix, e.g. "BS-"
	Warning string     `json:"warning"`
	Tol     Tolerances `json:"tol"`
}

// Book is the whole data file: settings and the append-only log.
type Book struct {
	Format   string   `json:"format"`
	Settings Settings `json:"settings"`
	Entries  []Entry  `json:"entries"`
}

// New starts an empty book.
func New() *Book {
	return &Book{Format: Format, Settings: Settings{Market: "IN", Prefix: "BS-", Warning: DefaultWarning}, Entries: []Entry{}}
}

// Check is run on every book read from disk. The hash chain may be broken —
// that is shown, not refused, because an auditor needs to see the book — but
// a book whose entries do not make sense as a sequence cannot be replayed and
// is refused.
func (b *Book) Check() error {
	if b.Format != Format {
		return fmt.Errorf("this is not a BatchSlip book (format %q)", b.Format)
	}
	if b.Entries == nil {
		b.Entries = []Entry{}
	}
	_, err := b.index()
	return err
}

// FutureSkew is how far ahead of the computer's clock a time of loading may
// be typed: the batching panel's clock and this one rarely agree to the minute.
const FutureSkew = 15 * time.Minute

type mixIndex struct {
	revisions []int // Seq of each revision, in order
	retired   *Entry
}

type slipIndex struct {
	versions []int // Seq of the slip and each correction, in order
	voided   *Entry
}

type index struct {
	mixes    map[string]*mixIndex
	mixOrder []string
	slips    []*slipIndex // by serial - 1
}

func (b *Book) entry(seq int) *Entry {
	if seq < 1 || seq > len(b.Entries) {
		return nil
	}
	return &b.Entries[seq-1]
}

// index replays the log into the current state. It is the only place that
// decides which revision of a slip counts, so every total in the tool comes
// from the same replay and none is stored.
func (b *Book) index() (*index, error) {
	ix := &index{mixes: map[string]*mixIndex{}}
	for i := range b.Entries {
		e := &b.Entries[i]
		bad := func(f string, a ...any) error {
			return fmt.Errorf("entry %d: %s", i+1, fmt.Sprintf(f, a...))
		}
		switch e.Kind {
		case KindMix:
			if e.Mix == nil {
				return nil, bad("a mix entry with no design")
			}
			k := Key(e.Mix.Code)
			m := ix.mixes[k]
			if m == nil {
				if e.Mix.Revision != 1 || e.Ref != 0 {
					return nil, bad("revision %d of a design that does not exist", e.Mix.Revision)
				}
				m = &mixIndex{}
				ix.mixes[k] = m
				ix.mixOrder = append(ix.mixOrder, k)
			} else if e.Mix.Revision != len(m.revisions)+1 || e.Ref != m.revisions[len(m.revisions)-1] || m.retired != nil {
				return nil, bad("revision %d of %s is out of sequence", e.Mix.Revision, e.Mix.Code)
			}
			m.revisions = append(m.revisions, e.Seq)
		case KindRetire:
			if e.Retire == nil || ix.mixes[Key(e.Retire.Code)] == nil || ix.mixes[Key(e.Retire.Code)].retired != nil {
				return nil, bad("a retirement of an unknown or already retired design")
			}
			ix.mixes[Key(e.Retire.Code)].retired = e
		case KindSlip:
			if e.Slip == nil || e.Slip.Serial != len(ix.slips)+1 {
				return nil, bad("a slip out of sequence")
			}
			ix.slips = append(ix.slips, &slipIndex{versions: []int{e.Seq}})
		case KindCorrection, KindVoid:
			target := b.entry(e.Ref)
			if target == nil || target.Seq >= e.Seq || target.Slip == nil {
				return nil, bad("a %s that names no earlier slip", e.Kind)
			}
			s := ix.slips[target.Slip.Serial-1]
			if s.voided != nil || s.versions[len(s.versions)-1] != e.Ref {
				return nil, bad("a %s of a version of slip %s that was no longer current", e.Kind, target.Slip.Number)
			}
			if e.Kind == KindVoid {
				s.voided = e
				continue
			}
			if e.Slip == nil || e.Slip.Serial != target.Slip.Serial {
				return nil, bad("a correction that does not carry the same slip number")
			}
			s.versions = append(s.versions, e.Seq)
		default:
			return nil, bad("unknown kind %q", e.Kind)
		}
	}
	return ix, nil
}

func (b *Book) append(e Entry, now time.Time) Entry {
	e.V = EntryV1
	e.Seq = len(b.Entries) + 1
	e.RecordedAt = now.Format(time.RFC3339)
	e.PrevHash = GenesisHash
	if n := len(b.Entries); n > 0 {
		e.PrevHash = b.Entries[n-1].Hash
	}
	e.Hash, _ = ComputeHash(e.PrevHash, e) // EntryV1 is always known
	b.Entries = append(b.Entries, e)
	return e
}

func clean(s string) string { return strings.Join(strings.Fields(s), " ") }

// AddMix records a new design (reviseOf empty) or a new revision of the design
// named by reviseOf. Revisions never change an earlier revision; slips already
// issued keep the revision they were batched with.
func (b *Book) AddMix(m MixDesign, reviseOf string, now time.Time) (Entry, error) {
	ix, err := b.index()
	if err != nil {
		return Entry{}, err
	}
	if err := m.validate(); err != nil {
		return Entry{}, err
	}
	if _, err := ParseDate(string(m.ApprovedOn)); err != nil {
		return Entry{}, err
	}
	if m.ApprovedOn > Date(now.Format("2006-01-02")) {
		return Entry{}, fmt.Errorf("the approval date %s is in the future", m.ApprovedOn)
	}
	e := Entry{Kind: KindMix, By: m.ApprovedBy}
	if strings.TrimSpace(reviseOf) == "" {
		if ix.mixes[Key(m.Code)] != nil {
			return Entry{}, fmt.Errorf("a design %q already exists (codes are matched ignoring case, spaces and punctuation); revise it instead", m.Code)
		}
		m.Revision = 1
		m.Change = ""
	} else {
		cur := ix.mixes[Key(reviseOf)]
		if cur == nil {
			return Entry{}, fmt.Errorf("there is no design %q to revise", reviseOf)
		}
		if cur.retired != nil {
			return Entry{}, fmt.Errorf("design %q is retired; give the new mix a new code", reviseOf)
		}
		last := b.entry(cur.revisions[len(cur.revisions)-1]).Mix
		if m.ApprovedOn < last.ApprovedOn {
			return Entry{}, fmt.Errorf("revision %d was approved on %s; a later revision cannot be approved before it", last.Revision, last.ApprovedOn)
		}
		if m.Change == "" {
			return Entry{}, fmt.Errorf("say what this revision changes")
		}
		m.Code = last.Code
		m.Revision = last.Revision + 1
		e.Ref = cur.revisions[len(cur.revisions)-1]
		e.Reason = m.Change
	}
	e.Mix = &m
	return b.append(e, now), nil
}

// RetireMix withdraws a design from a date on.
func (b *Book) RetireMix(code string, from Date, reason, by string, now time.Time) (Entry, error) {
	ix, err := b.index()
	if err != nil {
		return Entry{}, err
	}
	cur := ix.mixes[Key(code)]
	if cur == nil {
		return Entry{}, fmt.Errorf("there is no design %q", code)
	}
	if cur.retired != nil {
		return Entry{}, fmt.Errorf("design %q is already retired", code)
	}
	if _, err := ParseDate(string(from)); err != nil {
		return Entry{}, err
	}
	reason, by = clean(reason), clean(by)
	if reason == "" || by == "" {
		return Entry{}, fmt.Errorf("a retirement needs a reason and a name")
	}
	if err := checkText("reason", reason); err != nil {
		return Entry{}, err
	}
	if err := checkText("name", by); err != nil {
		return Entry{}, err
	}
	first := b.entry(cur.revisions[0]).Mix
	// A load already issued on or after the date would be left pointing at a withdrawn design.
	for _, s := range ix.slips {
		if s.voided != nil {
			continue
		}
		latest := b.entry(s.versions[len(s.versions)-1]).Slip
		if Key(latest.Mix.Code) == Key(code) && latest.BatchedAt.Day() >= from {
			return Entry{}, fmt.Errorf("slip %s was batched with %s on %s; retire it from a later date, or correct that slip first", latest.Number, first.Code, latest.BatchedAt.Day())
		}
	}
	return b.append(Entry{Kind: KindRetire, By: by, Reason: reason, Retire: &Retire{Code: first.Code, From: from}}, now), nil
}

// MixInForce is the revision of a design that governs a load batched on day:
// the highest revision approved on or before that day. A design retired on or
// before the day governs nothing. This is what stops a slip typed in late
// from being sealed with a revision approved after the concrete was batched.
func (b *Book) MixInForce(code string, day Date) (Entry, error) {
	ix, err := b.index()
	if err != nil {
		return Entry{}, err
	}
	return b.mixInForce(ix, code, day)
}

func (b *Book) mixInForce(ix *index, code string, day Date) (Entry, error) {
	cur := ix.mixes[Key(code)]
	if cur == nil {
		return Entry{}, fmt.Errorf("there is no mix design %q", code)
	}
	if cur.retired != nil && cur.retired.Retire.From <= day {
		return Entry{}, fmt.Errorf("design %q was retired from %s", cur.retired.Retire.Code, cur.retired.Retire.From)
	}
	for i := len(cur.revisions) - 1; i >= 0; i-- {
		e := b.entry(cur.revisions[i])
		if e.Mix.ApprovedOn <= day {
			return *e, nil
		}
	}
	first := b.entry(cur.revisions[0]).Mix
	return Entry{}, fmt.Errorf("no revision of %s was approved on or before %s (revision 1 was approved on %s)", first.Code, day, first.ApprovedOn)
}

// SlipInput is what the operator types for a load.
type SlipInput struct {
	MixCode   string   `json:"mixCode"`
	Customer  string   `json:"customer"`
	Site      string   `json:"site"`
	Vehicle   string   `json:"vehicle"`
	Driver    string   `json:"driver"`
	Operator  string   `json:"operator"`
	BatchedAt Clock    `json:"batchedAt"` // empty: now, taken at the moment of saving
	Litres    int64    `json:"litres"`
	SlumpMM   int      `json:"slumpMM"`
	Actuals   []Actual `json:"actuals"`
	Remark    string   `json:"remark"`

	// NewCustomer confirms that a name close to an existing customer's is
	// really someone else. Without it such a name is refused, because a
	// customer typed two ways is a customer whose total reads short.
	NewCustomer bool `json:"newCustomer"`

	// ExpectMixSeq, when set, is the revision the form showed the batched
	// quantities against. If the time of loading resolves to another revision
	// the load is refused, so quantities typed against one revision's lines
	// are never sealed against another's.
	ExpectMixSeq int `json:"expectMixSeq"`
}

// LookAlikeError lists existing customers a new name might be.
type LookAlikeError struct {
	Name    string
	Similar []string
}

func (e *LookAlikeError) Error() string {
	return fmt.Sprintf("%q is not on any slip yet but looks like %s; pick the existing name, or confirm this is a different customer", e.Name, strings.Join(quoteAll(e.Similar), ", "))
}

func quoteAll(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = fmt.Sprintf("%q", s)
	}
	return out
}

func (b *Book) checkCustomer(name string, ok bool) error {
	k := Key(clean(name))
	existing := b.Customers()
	var similar []string
	for _, n := range existing {
		if Key(n) == k {
			return nil
		}
		if LookAlike(k, Key(n)) {
			similar = append(similar, n)
		}
	}
	if len(similar) > 0 && !ok {
		return &LookAlikeError{Name: clean(name), Similar: similar}
	}
	return nil
}

func (b *Book) buildSlip(ix *index, in SlipInput, now time.Time) (Slip, Entry, error) {
	if in.BatchedAt == "" {
		in.BatchedAt = ClockOf(now)
	}
	at, err := ParseClock(string(in.BatchedAt))
	if err != nil {
		return Slip{}, Entry{}, err
	}
	nowClock := ClockOf(now)
	if at.time().After(nowClock.time().Add(FutureSkew)) {
		return Slip{}, Entry{}, fmt.Errorf("the time of loading %s is later than now (%s); check the date", strings.Replace(string(at), "T", " ", 1), strings.Replace(string(nowClock), "T", " ", 1))
	}
	mixEntry, err := b.mixInForce(ix, in.MixCode, at.Day())
	if err != nil {
		return Slip{}, Entry{}, err
	}
	mix := *mixEntry.Mix
	if in.ExpectMixSeq != 0 && in.ExpectMixSeq != mixEntry.Seq {
		return Slip{}, Entry{}, fmt.Errorf("a load batched at %s takes revision %d of %s, not the one the form showed; check the batched quantities against its lines", strings.Replace(string(at), "T", " ", 1), mix.Revision, mix.Code)
	}
	if len(in.Actuals) > len(mix.Materials) {
		return Slip{}, Entry{}, fmt.Errorf("%d batched quantities were given for a mix of %d lines", len(in.Actuals), len(mix.Materials))
	}
	actuals := make([]Actual, len(mix.Materials))
	copy(actuals, in.Actuals)
	for i, a := range actuals {
		if a.Recorded && a.Value < 0 {
			return Slip{}, Entry{}, fmt.Errorf("the batched quantity of %s is negative", mix.Materials[i].Name)
		}
		if a.Recorded && a.Value > MaxBatched {
			return Slip{}, Entry{}, fmt.Errorf("the batched quantity of %s, %s %s, is more than any load holds; check the number",
				mix.Materials[i].Name, FormatFixed(a.Value, 3), mix.Materials[i].Unit)
		}
		if !a.Recorded {
			actuals[i].Value = 0
		}
	}
	s := Slip{
		Customer: in.Customer, Site: in.Site, Vehicle: in.Vehicle, Driver: in.Driver, Operator: in.Operator,
		BatchedAt: at, Litres: in.Litres, SlumpMM: in.SlumpMM, MixSeq: mixEntry.Seq, Mix: mix, Actuals: actuals, Remark: in.Remark,
	}
	if err := s.clean(); err != nil {
		return Slip{}, Entry{}, err
	}
	if err := b.checkCustomer(s.Customer, in.NewCustomer); err != nil {
		return Slip{}, Entry{}, err
	}
	return s, mixEntry, nil
}

// IssueSlip gives the next number to a load and seals into it the mix
// revision in force on its day and the plant's tolerances as they stand now.
func (b *Book) IssueSlip(in SlipInput, now time.Time) (Entry, error) {
	ix, err := b.index()
	if err != nil {
		return Entry{}, err
	}
	if strings.TrimSpace(b.Settings.Plant) == "" {
		return Entry{}, fmt.Errorf("set the plant's name or number under Settings first; it is printed on every ticket")
	}
	s, _, err := b.buildSlip(ix, in, now)
	if err != nil {
		return Entry{}, err
	}
	s.Serial = len(ix.slips) + 1
	s.Number = fmt.Sprintf("%s%06d", b.Settings.Prefix, s.Serial)
	s.Depot = b.Settings.Plant
	s.Market = b.Settings.Market
	s.Warning = b.Settings.Warning
	s.Tol = b.Settings.Tol
	return b.append(Entry{Kind: KindSlip, By: s.Operator, Slip: &s}, now), nil
}

func (b *Book) current(ix *index, serial, basedOn int) (*slipIndex, *Slip, error) {
	if serial < 1 || serial > len(ix.slips) {
		return nil, nil, fmt.Errorf("there is no slip with serial %d", serial)
	}
	si := ix.slips[serial-1]
	latest := b.entry(si.versions[len(si.versions)-1])
	if si.voided != nil {
		return nil, nil, fmt.Errorf("slip %s is void", latest.Slip.Number)
	}
	if basedOn != latest.Seq {
		// Two people correcting the same slip from stale screens must not both win.
		return nil, nil, fmt.Errorf("slip %s has changed since you opened it; reload and look again", latest.Slip.Number)
	}
	return si, latest.Slip, nil
}

// CorrectSlip supersedes the current version of a slip with a corrected copy.
// The number, the depot, the safety statement and the sealed tolerances stay
// as first issued; the mix is resolved again for the (possibly corrected) day.
func (b *Book) CorrectSlip(serial, basedOn int, in SlipInput, reason, by string, now time.Time) (Entry, error) {
	ix, err := b.index()
	if err != nil {
		return Entry{}, err
	}
	_, old, err := b.current(ix, serial, basedOn)
	if err != nil {
		return Entry{}, err
	}
	reason, by = clean(reason), clean(by)
	if reason == "" || by == "" {
		return Entry{}, fmt.Errorf("a correction needs the reason and the name of whoever makes it")
	}
	if err := checkText("reason", reason); err != nil {
		return Entry{}, err
	}
	if err := checkText("name", by); err != nil {
		return Entry{}, err
	}
	if in.BatchedAt == "" {
		in.BatchedAt = old.BatchedAt // a correction never silently moves a load to today
	}
	s, _, err := b.buildSlip(ix, in, now)
	if err != nil {
		return Entry{}, err
	}
	s.Serial, s.Number, s.Depot, s.Market, s.Warning, s.Tol = old.Serial, old.Number, old.Depot, old.Market, old.Warning, old.Tol
	was, _ := json.Marshal(old)
	is, _ := json.Marshal(s)
	if string(was) == string(is) {
		return Entry{}, fmt.Errorf("nothing on slip %s was changed", old.Number)
	}
	return b.append(Entry{Kind: KindCorrection, By: by, Ref: basedOn, Reason: reason, Slip: &s}, now), nil
}

// VoidSlip withdraws a slip. The number is not reused and the slip still
// appears, marked void, in every listing.
func (b *Book) VoidSlip(serial, basedOn int, reason, by string, now time.Time) (Entry, error) {
	ix, err := b.index()
	if err != nil {
		return Entry{}, err
	}
	if _, _, err := b.current(ix, serial, basedOn); err != nil {
		return Entry{}, err
	}
	reason, by = clean(reason), clean(by)
	if reason == "" || by == "" {
		return Entry{}, fmt.Errorf("a void needs the reason and the name of whoever makes it")
	}
	if err := checkText("reason", reason); err != nil {
		return Entry{}, err
	}
	if err := checkText("name", by); err != nil {
		return Entry{}, err
	}
	return b.append(Entry{Kind: KindVoid, By: by, Ref: basedOn, Reason: reason}, now), nil
}

// MixView is one design with all its revisions, newest last.
type MixView struct {
	Code      string   `json:"code"`
	Revisions []MixRev `json:"revisions"`
	Retired   *Retire  `json:"retired,omitempty"`
	RetiredBy string   `json:"retiredBy,omitempty"`
	Reason    string   `json:"reason,omitempty"`
}

// MixRev is one revision with its derived figures.
type MixRev struct {
	Seq          int       `json:"seq"`
	RecordedAt   string    `json:"recordedAt"`
	Mix          MixDesign `json:"mix"`
	WC           int64     `json:"wc"`
	Cementitious int64     `json:"cementitious"`
	MassPerM3    int64     `json:"massPerM3"`
	Loads        int       `json:"loads"` // current, non-void slips sealed with this revision
}

// Mixes lists every design in the order first approved.
func (b *Book) Mixes() []MixView {
	ix, err := b.index()
	if err != nil {
		return nil
	}
	loads := map[int]int{}
	for _, s := range ix.slips {
		if s.voided == nil {
			loads[b.entry(s.versions[len(s.versions)-1]).Slip.MixSeq]++
		}
	}
	out := []MixView{}
	for _, k := range ix.mixOrder {
		m := ix.mixes[k]
		v := MixView{Code: b.entry(m.revisions[0]).Mix.Code, Revisions: []MixRev{}}
		for _, seq := range m.revisions {
			e := b.entry(seq)
			v.Revisions = append(v.Revisions, MixRev{Seq: seq, RecordedAt: e.RecordedAt, Mix: *e.Mix, WC: e.Mix.WC(),
				Cementitious: e.Mix.Cementitious(), MassPerM3: e.Mix.MassPerM3(), Loads: loads[seq]})
		}
		if m.retired != nil {
			v.Retired, v.RetiredBy, v.Reason = m.retired.Retire, m.retired.By, m.retired.Reason
		}
		out = append(out, v)
	}
	return out
}

// Version is one entry in a slip's history.
type Version struct {
	Seq        int    `json:"seq"`
	Kind       Kind   `json:"kind"`
	RecordedAt string `json:"recordedAt"`
	By         string `json:"by"`
	Reason     string `json:"reason,omitempty"`
}

// SlipView is a slip as it now stands, with its history and its checks.
type SlipView struct {
	Seq        int         `json:"seq"` // the current version; corrections and voids must name it
	Slip       Slip        `json:"slip"`
	Void       bool        `json:"void"`
	VoidReason string      `json:"voidReason,omitempty"`
	History    []Version   `json:"history"`
	IssuedAt   string      `json:"issuedAt"`
	Lines      []LineCheck `json:"lines"`
	SlumpOK    bool        `json:"slumpOK"`
	Flags      []string    `json:"flags"`
}

// Slips replays the log into every slip as it now stands, by serial.
func (b *Book) Slips() []SlipView {
	ix, err := b.index()
	if err != nil {
		return nil
	}
	out := make([]SlipView, 0, len(ix.slips))
	for _, si := range ix.slips {
		cur := b.entry(si.versions[len(si.versions)-1])
		first := b.entry(si.versions[0])
		v := SlipView{Seq: cur.Seq, Slip: *cur.Slip, IssuedAt: first.RecordedAt, History: []Version{}, Flags: []string{}}
		for _, seq := range si.versions {
			e := b.entry(seq)
			v.History = append(v.History, Version{Seq: seq, Kind: e.Kind, RecordedAt: e.RecordedAt, By: e.By, Reason: e.Reason})
		}
		if si.voided != nil {
			v.Void, v.VoidReason = true, si.voided.Reason
			v.History = append(v.History, Version{Seq: si.voided.Seq, Kind: KindVoid, RecordedAt: si.voided.RecordedAt, By: si.voided.By, Reason: si.voided.Reason})
		}
		v.Lines = v.Slip.Lines()
		v.SlumpOK = v.Slip.SlumpInRange()
		v.Flags = flags(v, first.RecordedAt)
		out = append(out, v)
	}
	return out
}

func flags(v SlipView, issuedAt string) []string {
	out := []string{}
	if v.Void {
		out = append(out, "void: "+v.VoidReason)
	}
	if n := countKind(v.History, KindCorrection); n > 0 {
		out = append(out, fmt.Sprintf("corrected %d time(s)", n))
	}
	if !v.SlumpOK {
		out = append(out, fmt.Sprintf("slump %d mm is outside the design's %d ± %d mm", v.Slip.SlumpMM, v.Slip.Mix.TargetSlumpMM, v.Slip.Mix.SlumpTolMM))
	}
	var outside, missing, unjudged int
	for _, l := range v.Lines {
		switch l.Status {
		case "outside":
			outside++
		case "not recorded":
			missing++
		case "not judged":
			unjudged++
		}
	}
	if outside > 0 {
		out = append(out, fmt.Sprintf("%d line(s) outside batching tolerance", outside))
	}
	if missing > 0 {
		out = append(out, fmt.Sprintf("%d batched quantity(ies) not recorded", missing))
	}
	if unjudged > 0 {
		out = append(out, "batching not judged: tolerances were not confirmed")
	}
	if rec, err := time.Parse(time.RFC3339, issuedAt); err == nil {
		at, _ := time.ParseInLocation("2006-01-02T15:04", string(v.Slip.BatchedAt), rec.Location())
		if lag := rec.Sub(at); lag > 24*time.Hour {
			out = append(out, fmt.Sprintf("entered %d hour(s) after the time of loading", int(lag.Hours())))
		}
	}
	return out
}

func countKind(h []Version, k Kind) int {
	n := 0
	for _, v := range h {
		if v.Kind == k {
			n++
		}
	}
	return n
}

// Customers lists every customer name already used, folded, for the form's
// suggestions, so the operator picks rather than retypes.
func (b *Book) Customers() []string {
	seen := map[string]string{}
	for _, v := range b.Slips() {
		if _, ok := seen[Key(v.Slip.Customer)]; !ok {
			seen[Key(v.Slip.Customer)] = v.Slip.Customer
		}
	}
	out := make([]string, 0, len(seen))
	for _, n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
