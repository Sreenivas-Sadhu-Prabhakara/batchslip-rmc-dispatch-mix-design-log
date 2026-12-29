package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/batchslip-rmc-dispatch-mix-design-log/internal/batch"
)

var fixedNow = time.Date(2026, 12, 2, 10, 0, 0, 0, time.FixedZone("IST", 19800))

func newTestServer(t *testing.T) (*Server, *Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "book.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>t</title>")}}
	return NewServer(store, ui, func() time.Time { return fixedNow }), store, path
}

func do(t *testing.T, srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, target, &buf)
	req.Host = "127.0.0.1:20724"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func mixBody() map[string]any {
	return map[string]any{
		"code": "M25-A", "grade": "M25", "basis": "IS 10262:2019", "cementType": "OPC 53", "maxAggMM": "20",
		"targetSlumpMM": "100", "slumpTolMM": "25", "maxWC": "0.450", "minCementitious": "", "admixtureType": "PCE",
		"approvedBy": "QC", "approvedOn": "2026-12-01", "reference": "", "change": "",
		"materials": []map[string]string{
			{"name": "OPC 53", "class": "cement", "unit": "kg", "perM3": "380"},
			{"name": "Sand", "class": "fine", "unit": "kg", "perM3": "760"},
			{"name": "20 mm", "class": "coarse", "unit": "kg", "perM3": "1,150"},
			{"name": "Water", "class": "water", "unit": "L", "perM3": "170"},
			{"name": "PCE", "class": "chemical", "unit": "kg", "perM3": "3.8"},
			{"name": "", "class": "coarse", "unit": "kg", "perM3": ""},
		},
	}
}

func slipBody(customer, m3 string) map[string]any {
	return map[string]any{"mixCode": "M25-A", "customer": customer, "site": "Plot 7", "vehicle": "KA01AB1234", "driver": "",
		"operator": "Op", "batchedAt": "2026-12-02T09:30", "m3": m3, "slumpMM": "100", "actuals": []string{"2,280", "", "", "", ""}, "remark": "", "newCustomer": false}
}

func setUp(t *testing.T, srv *Server) {
	t.Helper()
	if r := do(t, srv, "PUT", "/api/settings", map[string]any{"plant": "Plant 1", "market": "IN", "prefix": "BS-", "warning": "",
		"tolCementitious": "", "tolOther": "", "tolSource": "", "confirmBy": ""}); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	if r := do(t, srv, "POST", "/api/mix", mixBody()); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
}

func TestIssueSlipEndToEnd(t *testing.T) {
	srv, _, path := newTestServer(t)
	setUp(t, srv)
	r := do(t, srv, "POST", "/api/slip", slipBody("ABC Builders", "6"))
	if r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	var e batch.Entry
	json.Unmarshal(r.Body.Bytes(), &e)
	if e.Slip.Number != "BS-000001" || e.Slip.Litres != 6000 || !e.Slip.Actuals[0].Recorded || e.Slip.Actuals[0].Value != 2_280_000 || e.Slip.Actuals[1].Recorded {
		t.Errorf("slip %+v", e.Slip)
	}
	day := do(t, srv, "GET", "/api/day?date=2026-12-02", nil)
	var d batch.DayReport
	json.Unmarshal(day.Body.Bytes(), &d)
	if d.Litres != 6000 || d.Materials[0].Target != 2_280_000 {
		t.Errorf("day %+v", d)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode %v, %v", info.Mode(), err)
	}
	// A restart reads back the same book.
	again, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	again.Read(func(b *batch.Book) {
		if len(b.Slips()) != 1 || !batch.Verify(b.Entries).OK {
			t.Error("the book did not survive a restart")
		}
	})
}

func TestNumbersAreReadStrictly(t *testing.T) {
	srv, store, _ := newTestServer(t)
	setUp(t, srv)
	for _, m3 := range []string{"6,5", "1,00,00", "6.0001", "-6"} {
		r := do(t, srv, "POST", "/api/slip", slipBody("ABC Builders", m3))
		if r.Code != 400 || !strings.Contains(r.Body.String(), "m3") {
			t.Errorf("%q: %d %s", m3, r.Code, r.Body.String())
		}
	}
	store.Read(func(b *batch.Book) {
		if len(b.Slips()) != 0 {
			t.Error("a refused slip was saved")
		}
	})
}

func TestLookAlikeCustomerIsAConflictWithNames(t *testing.T) {
	srv, _, _ := newTestServer(t)
	setUp(t, srv)
	do(t, srv, "POST", "/api/slip", slipBody("ABC Builders", "6"))
	r := do(t, srv, "POST", "/api/slip", slipBody("ABC Bulders", "6"))
	if r.Code != http.StatusConflict || !strings.Contains(r.Body.String(), `"similar":["ABC Builders"]`) {
		t.Errorf("%d %s", r.Code, r.Body.String())
	}
	body := slipBody("ABC Bulders", "6")
	body["newCustomer"] = true
	if r := do(t, srv, "POST", "/api/slip", body); r.Code != 200 {
		t.Errorf("a confirmed new customer was refused: %s", r.Body.String())
	}
}

func TestToleranceConfirmationIsExplicit(t *testing.T) {
	srv, store, _ := newTestServer(t)
	setUp(t, srv)
	put := func(cem, other, confirm string) int {
		return do(t, srv, "PUT", "/api/settings", map[string]any{"plant": "Plant 1", "market": "IN", "prefix": "BS-", "warning": "",
			"tolCementitious": cem, "tolOther": other, "tolSource": "IS 4926:2003", "confirmBy": confirm}).Code
	}
	put("2", "3", "")
	store.Read(func(b *batch.Book) {
		if b.Settings.Tol.Confirmed() {
			t.Error("figures typed without a name became confirmed")
		}
	})
	put("2", "3", "QC Engineer")
	put("2", "3", "") // saving again unchanged keeps the confirmation
	store.Read(func(b *batch.Book) {
		if !b.Settings.Tol.Confirmed() || b.Settings.Tol.ConfirmedOn != "2026-12-02" {
			t.Errorf("tol %+v", b.Settings.Tol)
		}
	})
	put("2.5", "3", "") // changed without a name: unconfirmed again
	store.Read(func(b *batch.Book) {
		if b.Settings.Tol.Confirmed() {
			t.Error("a changed figure kept an old confirmation")
		}
	})
	if c := put("2,5", "3", ""); c != 400 {
		t.Errorf("a decimal comma in a tolerance gave %d", c)
	}
	if c := put("", "3", "QC"); c != 400 {
		t.Errorf("confirming a missing figure gave %d", c)
	}
}

func TestCrossSiteRequestsAreRefused(t *testing.T) {
	srv, _, _ := newTestServer(t)
	req := httptest.NewRequest("POST", "/api/slip", strings.NewReader(`{}`))
	req.Host = "127.0.0.1:20724"
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("a text/plain post gave %d", rec.Code)
	}
	req = httptest.NewRequest("GET", "/api/state", nil)
	req.Host = "evil.example:20724"
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("a foreign host name gave %d", rec.Code)
	}
}

func TestExportsAndVerify(t *testing.T) {
	srv, _, _ := newTestServer(t)
	setUp(t, srv)
	do(t, srv, "POST", "/api/slip", slipBody("ABC Builders", "6"))
	r := do(t, srv, "GET", "/api/slips.csv?from=2026-12-01&to=2026-12-31", nil)
	if r.Code != 200 || !strings.Contains(r.Header().Get("Content-Disposition"), "batch-record-2026-12-01-to-2026-12-31.csv") || strings.Count(r.Body.String(), "BS-000001") != 5 {
		t.Errorf("%d %s %s", r.Code, r.Header(), r.Body.String())
	}
	if r := do(t, srv, "GET", "/api/slips.csv?from=2026-12-31&to=2026-12-01", nil); r.Code != 400 {
		t.Errorf("a backwards range gave %d", r.Code)
	}
	var v batch.Verification
	json.Unmarshal(do(t, srv, "GET", "/api/verify", nil).Body.Bytes(), &v)
	if !v.OK || v.Entries != 2 {
		t.Errorf("%+v", v)
	}
}

// IS 4926:2003 Annex G-1(p): the ticket names the mineral admixtures too, not
// only the chemical one. The ticket is drawn in app.js, so this reads it there.
func TestTicketDeclaresMineralAdmixtures(t *testing.T) {
	raw, err := os.ReadFile("web/assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	start := strings.Index(src, "function openTicket(")
	end := strings.Index(src[start:], "$(\"ticket\").innerHTML")
	if start < 0 || end < 0 {
		t.Fatal("openTicket not found")
	}
	body := src[start : start+end+2000]
	for _, want := range []string{`x.class === "mineral"`, `"Mineral admixture", minerals`, `"Chemical admixture (generic)", m.admixtureType`} {
		if !strings.Contains(body, want) {
			t.Errorf("the ticket does not carry %s", want)
		}
	}
}
