package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/e-way-bill-generator-validity-extension/internal/ewb"
)

var fixed = time.Date(2026, 12, 29, 10, 0, 0, 0, ewb.IST)

func newTestServer(t *testing.T, path string) *Server {
	t.Helper()
	st, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := fs.Sub(webFiles, "web")
	return NewServer(st, ui, func() time.Time { return fixed })
}

func call(t *testing.T, s *Server, method, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

const consignment = `{"supplyType":"O","subSupplyType":1,"docType":"INV","docNo":"INV-7","docDate":"2026-12-28",
 "from":{"gstin":"27AAPFU0939F1ZV","name":"A","place":"Pune","pin":"411001"},
 "to":{"gstin":"URP","name":"B","place":"Indore","pin":"452001","state":23},
 "items":[{"product":"Pumps","hsn":"8413","qty":"2","unit":"NOS","taxable":"1,00,000","rate":"18"}],
 "mode":"road","distanceKm":590,"vehicleNo":"MH12AB1234"}`

func TestPrepareGivesNoRequestUntilConfirmed(t *testing.T) {
	s := newTestServer(t, filepath.Join(t.TempDir(), "d.json"))
	code, out := call(t, s, "POST", "/api/prepare", consignment)
	if code != 200 || out["request"] != nil || !strings.Contains(out["draft"].(string), "not been confirmed") {
		t.Fatalf("%d %v", code, out)
	}
	res := out["result"].(map[string]any)
	if res["ready"] != true || res["verdict"].(map[string]any)["code"] != "needed" {
		t.Fatalf("%v", res)
	}
	if code, _ := call(t, s, "POST", "/api/confirm", `{"checked":true}`); code != 200 {
		t.Fatal(code)
	}
	_, out = call(t, s, "POST", "/api/prepare", consignment)
	req, ok := out["request"].(map[string]any)
	if !ok || req["totInvValue"] != 118000.0 || req["toStateCode"] != 23.0 {
		t.Fatalf("request: %v", out)
	}
	// Changing a figure withdraws the confirmation.
	p := ewb.DefaultParams()
	p.RemindLeadHours = 6
	raw, _ := json.Marshal(p)
	if code, _ := call(t, s, "PUT", "/api/params", string(raw)); code != 200 {
		t.Fatal(code)
	}
	if _, out = call(t, s, "POST", "/api/prepare", consignment); out["request"] != nil {
		t.Fatal("a request was given after the settings changed")
	}
}

func TestBillSurvivesRestartAndBoardShowsIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.json")
	s := newTestServer(t, path)
	code, out := call(t, s, "POST", "/api/bills", `{"ewbNo":"341001234567","docNo":"INV-7","fromPlace":"Pune","toPlace":"Indore","distanceKm":590,"mode":"road","vehicleNo":"MH12AB1234","generatedAt":"2026-12-28T09:00"}`)
	if code != 201 {
		t.Fatalf("%d %v", code, out)
	}
	s2 := newTestServer(t, path)
	_, st := call(t, s2, "GET", "/api/state", "")
	board := st["board"].([]any)
	if len(board) != 1 || board[0].(map[string]any)["state"] != "running" {
		t.Fatalf("%v", board)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode %v", info.Mode().Perm())
	}
	req := httptest.NewRequest("GET", "/api/reminders.ics", nil)
	rec := httptest.NewRecorder()
	s2.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "Extend e-way bill 341001234567") || !strings.Contains(rec.Header().Get("Content-Disposition"), "e-way-bill-reminders.ics") {
		t.Fatalf("ics: %s", rec.Body.String())
	}
}

func TestRefusedWritesLeaveNothingBehind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.json")
	s := newTestServer(t, path)
	code, out := call(t, s, "POST", "/api/bills", `{"ewbNo":"3410012345","docNo":"X","distanceKm":5,"mode":"road","vehicleNo":"MH12AB1234","generatedAt":"2026-12-28T09:00"}`)
	if code != 422 || !strings.Contains(out["error"].(string), "10 digits") {
		t.Fatalf("%d %v", code, out)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("a refused write created the data file")
	}
	if code, _ := call(t, s, "PUT", "/api/exempt", `[{"hsnPrefix":"0709","description":"veg"}]`); code != 422 {
		t.Fatalf("an exempt entry without a source was accepted: %d", code)
	}
	if code, _ := call(t, s, "PUT", "/api/state-limits", `[{"state":29,"limitPaise":10000000,"source":"KA notification (test)"},{"state":29,"limitPaise":1,"source":"again"}]`); code != 422 {
		t.Fatalf("a State entered twice was accepted: %d", code)
	}
}

func TestCrossSiteAndFormWritesRefused(t *testing.T) {
	s := newTestServer(t, filepath.Join(t.TempDir(), "d.json"))
	req := httptest.NewRequest("POST", "/api/confirm", strings.NewReader(`{"checked":true}`))
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("text/plain write: %d", rec.Code)
	}
	req = httptest.NewRequest("POST", "/api/confirm", strings.NewReader(`{"checked":true}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-site write: %d", rec.Code)
	}
}

func TestDamagedFileIsRefused(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"empty": "", "cut": `{"params":{"kmPerDay":200`, "null": "null"} {
		p := filepath.Join(dir, name+".json")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(p); err == nil {
			t.Errorf("%s file opened as a book", name)
		}
	}
}

func TestUIIsEmbedded(t *testing.T) {
	s := newTestServer(t, filepath.Join(t.TempDir(), "d.json"))
	req := httptest.NewRequest("GET", "/", nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Content-Security-Policy") {
		t.Fatalf("%d", rec.Code)
	}
}

// Review MSME-467: a file a person or another program edited into
// nonsense is refused at start-up, not opened with made-up validity.
func TestInconsistentFileIsRefused(t *testing.T) {
	p := filepath.Join(t.TempDir(), "d.json")
	body := `{"bills":[{"id":"B1","ewbNo":"123412341234","distanceKm":590,"mode":"road","generatedAt":"2026-12-28T09:00:00+05:30","rules":{}}]}`
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(p); err == nil || !strings.Contains(err.Error(), "B1") {
		t.Fatalf("inconsistent file: %v", err)
	}
}

// Review MSME-467: a reply that cannot be encoded must be an error, never
// an empty 200 that the page reads as success.
func TestUnencodableReplyIsAnError(t *testing.T) {
	rec := httptest.NewRecorder()
	writeJSON(rec, http.StatusOK, map[string]any{"t": time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)})
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "error") {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
}
