package ewb

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func at(s string) time.Time {
	t, err := ParseIST(s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestValidityMidnightNotTwentyFourHours(t *testing.T) {
	s := DefaultParams().Snapshot()
	for km, days := range map[int]int{1: 1, 200: 1, 201: 2, 400: 2, 401: 3, 346: 2, 2400: 12} {
		if got := ValidityDays(km, false, s); got != days {
			t.Errorf("%d km = %d days, want %d", km, got, days)
		}
	}
	if got := ValidityDays(21, true, s); got != 2 {
		t.Errorf("21 km over-dimensional = %d days, want 2", got)
	}
	// Generated 23:50 on the 5th, 150 km: valid to the end of the 6th, not 23:50 on the 6th.
	if got := ValidUntil(at("2026-01-05 23:50"), 1); !got.Equal(at("2026-01-06 23:59:59")) {
		t.Errorf("got %s", FormatIST(got))
	}
	// The computer's own zone must not matter: the same instant in UTC.
	if got := ValidUntil(at("2026-01-05 23:50").UTC(), 1); !got.Equal(at("2026-01-06 23:59:59")) {
		t.Errorf("UTC input moved the day: %s", FormatIST(got))
	}
}

func newBook(t *testing.T, gen string, km int) (*Book, Bill) {
	t.Helper()
	b := New()
	bill, err := b.AddBill(BillInput{EWBNo: "3410 0123 4567", DocNo: "INV-1", FromPlace: "Bengaluru", ToPlace: "Chennai",
		DistanceKm: km, Mode: "road", VehicleNo: "KA01AB1234", GeneratedAt: gen}, at(gen))
	if err != nil {
		t.Fatal(err)
	}
	return b, bill
}

func TestBoardStatesThroughTheClock(t *testing.T) {
	b, bill := newBook(t, "2026-12-28 09:00", 346) // 2 days: to 30 Dec 23:59:59
	cases := []struct{ when, state string }{
		{"2026-12-30 10:00", "running"},
		{"2026-12-30 12:00", "remind"}, // window opens 15:59:59, reminder 4 h before
		{"2026-12-30 16:00", "window"},
		{"2026-12-31 01:00", "grace"},
		{"2026-12-31 08:00", "expired"},
	}
	for _, c := range cases {
		if s := b.StatusAt(bill, at(c.when)); s.State != c.state {
			t.Errorf("at %s: %s (%s), want %s", c.when, s.State, s.Headline, c.state)
		}
	}
	s := b.StatusAt(bill, at("2026-12-30 10:00"))
	if !s.Upto.Equal(at("2026-12-30 23:59:59")) || !s.Opens.Equal(at("2026-12-30 15:59:59")) || !s.Closes.Equal(at("2026-12-31 07:59:59")) {
		t.Errorf("clock: %s %s %s", FormatIST(s.Upto), FormatIST(s.Opens), FormatIST(s.Closes))
	}
	if !strings.Contains(b.StatusAt(bill, at("2026-12-31 01:00")).Headline, "EXPIRED") {
		t.Error("an expired bill in its grace hours must say EXPIRED")
	}
}

func TestEWBNumberIsTextOf12Or14Digits(t *testing.T) {
	for _, ok := range []string{"341001234567", "34100123456789", "3410 0123 4567", "012345678901"} {
		n, err := NormaliseEWBNo(ok)
		if err != nil || strings.Contains(n, " ") {
			t.Errorf("%q: %v", ok, err)
		}
	}
	if n, _ := NormaliseEWBNo("012345678901"); n != "012345678901" {
		t.Error("a leading zero was lost")
	}
	for _, bad := range []string{"34100123456", "3410012345678", "34100123456A", ""} {
		if _, err := NormaliseEWBNo(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestDuplicateBillRefusedUntilVoided(t *testing.T) {
	b, bill := newBook(t, "2026-12-28 09:00", 346)
	in := BillInput{EWBNo: "341001234567", DocNo: "INV-1", DistanceKm: 346, Mode: "road", VehicleNo: "KA01AB1234", GeneratedAt: "2026-12-28 09:00"}
	if _, err := b.AddBill(in, now); err == nil {
		t.Fatal("the same bill number was recorded twice")
	}
	if _, err := b.AddEvent(EventInput{Bill: bill.ID, Kind: KindVoid, Voids: bill.ID, Reason: "typed the wrong distance"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddBill(in, now); err != nil {
		t.Fatalf("after voiding, re-recording should work: %v", err)
	}
	if b.StatusAt(bill, now).State != "void" || len(b.Bills) != 2 {
		t.Error("the voided bill must stay in the book, marked void")
	}
}

func TestExtensionNeedsWindowAndPortalFigure(t *testing.T) {
	b, bill := newBook(t, "2026-12-28 09:00", 346)
	ext := EventInput{Bill: bill.ID, Kind: KindExtend, At: "2026-12-30 12:00", RemainingKm: 120, Reason: "Transhipment", NewUpto: "2026-12-31 23:59"}
	if _, err := b.AddEvent(ext, at("2026-12-30 12:00")); err == nil || !strings.Contains(err.Error(), "only from") {
		t.Fatalf("extension before the window opened: %v", err)
	}
	ext.At, ext.NewUpto = "2026-12-30 20:00", ""
	if _, err := b.AddEvent(ext, at("2026-12-30 20:00")); err == nil || !strings.Contains(err.Error(), "does not guess") {
		t.Fatalf("an extension without the portal's new validity: %v", err)
	}
	ext.NewUpto = "2026-12-31 23:59:59"
	if _, err := b.AddEvent(ext, at("2026-12-30 20:00")); err != nil {
		t.Fatal(err)
	}
	s := b.StatusAt(bill, at("2026-12-31 10:00"))
	if s.Extensions != 1 || !s.Upto.Equal(at("2026-12-31 23:59:59")) || s.State != "running" {
		t.Fatalf("after extension: %s %s", s.State, FormatIST(s.Upto))
	}
	// After the 8 hours past expiry, no extension.
	ext.At, ext.NewUpto = "2027-01-01 08:30", "2027-01-02 23:59:59"
	if _, err := b.AddEvent(ext, at("2027-01-01 08:30")); err == nil {
		t.Fatal("extension accepted after the window closed")
	}
}

func TestLateTypedExtensionReplaysInOrder(t *testing.T) {
	// Trap 16: the same events typed in a different order give the same board.
	mk := func(order []int) Status {
		b, bill := newBook(t, "2026-12-28 09:00", 346)
		evs := []EventInput{
			{Bill: bill.ID, Kind: KindPartB, At: "2026-12-29 08:00", VehicleNo: "KA02CD5678", Reason: "Transhipment"},
			{Bill: bill.ID, Kind: KindExtend, At: "2026-12-30 20:00", RemainingKm: 120, Reason: "Accident", NewUpto: "2026-12-31 23:59:59"},
		}
		for _, i := range order {
			if _, err := b.AddEvent(evs[i], at("2026-12-31 09:00")); err != nil {
				t.Fatal(err)
			}
		}
		return b.StatusAt(bill, at("2026-12-31 10:00"))
	}
	a, c := mk([]int{0, 1}), mk([]int{1, 0})
	if a.State != c.State || !a.Upto.Equal(c.Upto) || a.Vehicle != c.Vehicle || a.Vehicle != "KA02CD5678" || len(c.Problems) != 0 {
		t.Fatalf("order changed the result: %+v vs %+v", a, c)
	}
}

func TestVoidedExtensionRestoresOldClock(t *testing.T) {
	b, bill := newBook(t, "2026-12-28 09:00", 346)
	e, err := b.AddEvent(EventInput{Bill: bill.ID, Kind: KindExtend, At: "2026-12-30 20:00", RemainingKm: 10, Reason: "Accident", NewUpto: "2026-12-31 23:59:59"}, at("2026-12-30 20:00"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddEvent(EventInput{Bill: bill.ID, Kind: KindVoid, Voids: e.ID, Reason: "typed on the wrong bill"}, at("2026-12-30 21:00")); err != nil {
		t.Fatal(err)
	}
	s := b.StatusAt(bill, at("2026-12-31 01:00"))
	if s.State != "grace" || s.Extensions != 0 || len(s.Entries) != 2 || !s.Entries[0].Voided {
		t.Fatalf("%s ext=%d entries=%+v", s.State, s.Extensions, s.Entries)
	}
}

func TestCancelOnlyWithin24Hours(t *testing.T) {
	b, bill := newBook(t, "2026-12-28 09:00", 346)
	if _, err := b.AddEvent(EventInput{Bill: bill.ID, Kind: KindCancelled, At: "2026-12-29 09:30"}, at("2026-12-29 09:30")); err == nil {
		t.Fatal("cancelled after 24 hours")
	}
	if _, err := b.AddEvent(EventInput{Bill: bill.ID, Kind: KindCancelled, At: "2026-12-29 08:30"}, at("2026-12-29 09:30")); err != nil {
		t.Fatal(err)
	}
	if s := b.StatusAt(bill, at("2027-01-05 00:00")); s.State != "cancelled" {
		t.Fatalf("state %s", s.State)
	}
	if _, err := b.AddEvent(EventInput{Bill: bill.ID, Kind: KindDelivered}, at("2026-12-29 10:00")); err == nil {
		t.Fatal("an event after cancellation was accepted")
	}
}

func TestLifeCapStopsExtensions(t *testing.T) {
	b := New()
	gen := "2026-01-01 10:00"
	bill, err := b.AddBill(BillInput{EWBNo: "341001234567", DocNo: "X", DistanceKm: 4000, Mode: "road", VehicleNo: "KA01AB1234", GeneratedAt: gen}, at(gen))
	if err != nil {
		t.Fatal(err)
	}
	// Extend repeatedly up to the cap: 1 Jan 2026 + 360 days = 27 Dec 2026, end of day.
	upto := b.StatusAt(bill, at(gen)).Upto
	for i := 0; i < 40 && b.StatusAt(bill, upto).CanExtend; i++ {
		next := upto.Add(20 * 24 * time.Hour)
		if c := LifeCap(bill.GeneratedAt, bill.Rules); next.After(c) {
			next = c
		}
		when := upto.Add(-time.Hour)
		if _, err := b.AddEvent(EventInput{Bill: bill.ID, Kind: KindExtend, At: when.In(IST).Format("2006-01-02 15:04"), RemainingKm: 4000, Reason: "Trans", NewUpto: next.In(IST).Format("2006-01-02 15:04:05")}, when); err != nil {
			t.Fatal(err)
		}
		upto = next
	}
	s := b.StatusAt(bill, upto.Add(-time.Hour))
	if s.CanExtend || !s.Upto.Equal(at("2026-12-27 23:59:59")) || s.State != "final" {
		t.Fatalf("at cap: %s can=%v %s", FormatIST(s.Upto), s.CanExtend, s.State)
	}
	when := upto.Add(-time.Hour)
	_, err = b.AddEvent(EventInput{Bill: bill.ID, Kind: KindExtend, At: when.In(IST).Format("2006-01-02 15:04"), RemainingKm: 10, Reason: "x", NewUpto: "2026-12-29 23:59:59"}, when)
	if err == nil || !strings.Contains(err.Error(), "360-day") {
		t.Fatalf("extension past the cap: %v", err)
	}
	if s := b.StatusAt(bill, upto.Add(2*time.Hour)); s.State != "expired" {
		t.Fatalf("after cap expiry: %s", s.State)
	}
}

func TestPartAOnlyLapseAndStart(t *testing.T) {
	b := New()
	bill, err := b.AddBill(BillInput{EWBNo: "341001234567", DocNo: "X", DistanceKm: 150, Mode: "road", PartAOnly: true, GeneratedAt: "2026-12-01 10:00"}, at("2026-12-01 10:00"))
	if err != nil {
		t.Fatal(err)
	}
	if s := b.StatusAt(bill, at("2026-12-05 10:00")); s.State != "parta" || !s.Upto.IsZero() {
		t.Fatalf("%s", s.State)
	}
	if s := b.StatusAt(bill, at("2026-12-16 10:01")); s.State != "lapsed" {
		t.Fatalf("after 15 days: %s", s.State)
	}
	if _, err := b.AddEvent(EventInput{Bill: bill.ID, Kind: KindPartB, At: "2026-12-17 10:00", VehicleNo: "KA01AB1234"}, at("2026-12-17 10:00")); err == nil {
		t.Fatal("Part B accepted on a lapsed number")
	}
	if _, err := b.AddEvent(EventInput{Bill: bill.ID, Kind: KindPartB, At: "2026-12-10 22:00", VehicleNo: "KA01AB1234"}, at("2026-12-17 10:00")); err != nil {
		t.Fatal(err)
	}
	// Validity starts at Part B: 10 Dec 22:00, 1 day, to the end of 11 Dec.
	if s := b.StatusAt(bill, at("2026-12-11 09:00")); !s.Upto.Equal(at("2026-12-11 23:59:59")) || s.State != "running" {
		t.Fatalf("%s %s", s.State, FormatIST(s.Upto))
	}
}

func TestPortalMismatchUsesTheEarlier(t *testing.T) {
	b := New()
	bill, err := b.AddBill(BillInput{EWBNo: "341001234567", DocNo: "X", DistanceKm: 346, Mode: "road", VehicleNo: "KA01AB1234",
		GeneratedAt: "2026-12-28 09:00", PortalUpto: "2026-12-29 23:59:59"}, now)
	if err != nil {
		t.Fatal(err)
	}
	s := b.StatusAt(bill, now)
	if !s.Upto.Equal(at("2026-12-29 23:59:59")) || len(s.Problems) != 1 {
		t.Fatalf("%s %v", FormatIST(s.Upto), s.Problems)
	}
}

func TestSettingsChangeDoesNotMoveARecordedBill(t *testing.T) {
	// Trap 15: the clock figures are copied into the bill.
	b, bill := newBook(t, "2026-12-28 09:00", 346)
	before := b.StatusAt(bill, now).Upto
	p := b.Params
	p.KmPerDay = 100
	if err := b.SetParams(p); err != nil {
		t.Fatal(err)
	}
	if after := b.StatusAt(b.Bills[0], now).Upto; !after.Equal(before) {
		t.Fatalf("a settings change moved expiry from %s to %s", FormatIST(before), FormatIST(after))
	}
	if b.Confirmed() {
		t.Fatal("changed settings stayed confirmed")
	}
}

func TestEmptyBoardAndICS(t *testing.T) {
	b := New()
	if len(b.Board(now)) != 0 {
		t.Fatal("empty book")
	}
	b, _ = newBook(t, "2026-12-28 09:00", 346)
	ics := ICS(b.Board(now), now, 4)
	for _, want := range []string{"BEGIN:VCALENDAR", "DTSTART:20261230T102959Z", "DTEND:20261231T022959Z", "TRIGGER:-PT4H", "Extend e-way bill 341001234567"} {
		if !strings.Contains(ics, want) {
			t.Errorf("ICS lacks %s:\n%s", want, ics)
		}
	}
	if !strings.Contains(ics, "\r\n") {
		t.Error("ICS lines must end in CRLF")
	}
}

func TestBookRoundTripKeepsTimes(t *testing.T) {
	b, _ := newBook(t, "2026-12-28 09:00", 346)
	raw, _ := json.Marshal(b)
	var back Book
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	back.Normalise()
	if !back.StatusAt(back.Bills[0], now).Upto.Equal(b.StatusAt(b.Bills[0], now).Upto) || back.Bills[0].EWBNo != "341001234567" {
		t.Fatal("round trip changed the bill")
	}
}

// Review MSME-467: the portal prints "valid upto" to the minute (11:59 PM).
// Typed as 23:59 it is the same expiry as the rule's 23:59:59, not a mismatch.
func TestPortalUptoTypedToTheMinuteMatches(t *testing.T) {
	b := New()
	bill, err := b.AddBill(BillInput{EWBNo: "341001234567", DocNo: "X", DistanceKm: 346, Mode: "road", VehicleNo: "KA01AB1234",
		GeneratedAt: "2026-12-28 09:00", PortalUpto: "2026-12-30 23:59"}, now)
	if err != nil {
		t.Fatal(err)
	}
	s := b.StatusAt(bill, now)
	if len(s.Problems) != 0 || !s.Upto.Equal(at("2026-12-30 23:59:59")) {
		t.Fatalf("%s %v", FormatIST(s.Upto), s.Problems)
	}
}

// Review MSME-467: one mistyped distance made /api/state unreadable for
// every bill, and an append-only book cannot drop it.
func TestBillWithImpossibleDistanceIsRefused(t *testing.T) {
	b := New()
	_, err := b.AddBill(BillInput{EWBNo: "341001234567", DocNo: "X", DistanceKm: 999999999, Mode: "road", VehicleNo: "KA01AB1234",
		GeneratedAt: "2026-12-28 09:00"}, now)
	if err == nil {
		t.Fatal("a distance longer than any route in India was recorded")
	}
	if _, err := ParseIST("9999-12-31 23:59"); err == nil {
		t.Error("a year no e-way bill can carry was accepted")
	}
}

// Review MSME-467: a book whose bill lost its clock figures read a 590 km
// bill as valid for 590 days. Such a file is damaged and must be refused.
func TestInconsistentBookFailsCheck(t *testing.T) {
	b, _ := newBook(t, "2026-12-28 09:00", 590)
	if err := b.Check(); err != nil {
		t.Fatalf("a good book: %v", err)
	}
	b.Bills[0].Rules = Snapshot{}
	if err := b.Check(); err == nil {
		t.Fatal("a bill with no km-per-day figure passed")
	}
	b, _ = newBook(t, "2026-12-28 09:00", 590)
	b.Params.KmPerDay = -3
	if err := b.Check(); err == nil {
		t.Fatal("negative km per day in the settings passed")
	}
}
