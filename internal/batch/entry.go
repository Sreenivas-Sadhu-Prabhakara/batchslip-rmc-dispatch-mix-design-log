package batch

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// Kind is what an entry in the book records. There is no edit and no delete:
// a wrong slip is answered by a correction or a void that names it, and the
// original stays legible.
type Kind string

const (
	KindMix        Kind = "mix"        // a mix design approved, or a new revision of one
	KindRetire     Kind = "retire"     // a design withdrawn from a date on
	KindSlip       Kind = "slip"       // a dispatch slip issued
	KindCorrection Kind = "correction" // a slip superseded by a corrected copy
	KindVoid       Kind = "void"       // a slip withdrawn; its number stays used
)

// Retire withdraws a design: no load batched on or after From may use it.
type Retire struct {
	Code string `json:"code"`
	From Date   `json:"from"`
}

// EntryV1 is the canonical-form tag. Every entry carries the tag it was hashed
// under, so a field added to the book later cannot make old entries verify as
// broken: they keep hashing under the form they were written in.
const EntryV1 = "batchslip-entry-v1"

// GenesisHash stands in for the previous hash of the first entry.
const GenesisHash = "batchslip/book/genesis/v1"

// Entry is one line of the book. Everything but PrevHash and Hash goes into
// the hash, including the sealed copies of the mix design and the tolerances
// inside a slip.
type Entry struct {
	V          string     `json:"v"`
	Seq        int        `json:"seq"`        // position in the book, from 1, gap-free
	Kind       Kind       `json:"kind"`       //
	RecordedAt string     `json:"recordedAt"` // when the entry was written, RFC 3339, set by the tool
	By         string     `json:"by"`         // who wrote it
	Ref        int        `json:"ref,omitempty"`
	Reason     string     `json:"reason,omitempty"`
	Mix        *MixDesign `json:"mix,omitempty"`
	Retire     *Retire    `json:"retire,omitempty"`
	Slip       *Slip      `json:"slip,omitempty"`
	PrevHash   string     `json:"prevHash"`
	Hash       string     `json:"hash"`
}

// canonicalV1 is the hashed form under EntryV1: the entry's own JSON with the
// two hash fields blanked. Go marshals struct fields in declaration order, so
// the bytes are fixed by the types. A field added to MixDesign, Slip or Entry
// later must either be omitempty and absent from old entries or come with a
// new version tag; TestCanonicalV1IsPinned fails loudly if this form moves.
func canonicalV1(e Entry) ([]byte, error) {
	e.PrevHash, e.Hash = "", ""
	return json.Marshal(e)
}

// ComputeHash returns SHA-256 over the previous hash and the canonical form.
func ComputeHash(prev string, e Entry) (string, error) {
	var body []byte
	var err error
	switch e.V {
	case EntryV1:
		body, err = canonicalV1(e)
	default:
		return "", fmt.Errorf("entry %d has an unknown form %q", e.Seq, e.V)
	}
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(append([]byte(prev+"\x1e"), body...))
	return hex.EncodeToString(sum[:]), nil
}

// Verification is the result of re-walking the chain.
type Verification struct {
	OK       bool   `json:"ok"`
	Entries  int    `json:"entries"`
	BrokenAt int    `json:"brokenAt,omitempty"` // Seq of the first entry that does not verify
	Problem  string `json:"problem,omitempty"`
	Head     string `json:"head"` // hash of the last entry; write it down to anchor the book
}

// Verify re-computes every hash from the first entry on and names the first
// entry where the book stops agreeing with itself. It shows an edit made to
// the data file by hand. It cannot show an edit by someone who also
// recomputed every later hash; a head hash written down or printed elsewhere
// is what catches that.
func Verify(entries []Entry) Verification {
	v := Verification{OK: true, Entries: len(entries), Head: GenesisHash}
	prev := GenesisHash
	for i, e := range entries {
		fail := func(problem string) Verification {
			return Verification{Entries: len(entries), BrokenAt: i + 1, Problem: problem, Head: v.Head}
		}
		if e.Seq != i+1 {
			return fail(fmt.Sprintf("entry %d carries number %d: an entry was removed, added or moved", i+1, e.Seq))
		}
		if e.PrevHash != prev {
			return fail(fmt.Sprintf("entry %d does not follow from the entry before it", i+1))
		}
		h, err := ComputeHash(prev, e)
		if err != nil {
			return fail(err.Error())
		}
		if h != e.Hash {
			return fail(fmt.Sprintf("entry %d was changed after it was written", i+1))
		}
		prev = e.Hash
		v.Head = e.Hash
	}
	return v
}
