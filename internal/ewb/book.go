package ewb

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Book is everything the tool stores: settings, the operator's own lists,
// and the bill book. Bills and events are append-only: there is no edit and
// no delete. A mistake is put right by a "void" event that names what it
// voids and why; the voided entry stays visible.
type Book struct {
	Params      Params        `json:"params"`
	ConfirmedAt time.Time     `json:"confirmedAt"`
	StateLimits []StateLimit  `json:"stateLimits"`
	Exempt      []ExemptGoods `json:"exempt"`
	Bills       []Bill        `json:"bills"`
	Events      []Event       `json:"events"`
	Seq         int           `json:"seq"`
}

// Bill is one e-way bill as the portal generated it. Its clock figures are
// copied in (Rules) when it is recorded.
type Bill struct {
	ID          string    `json:"id"`
	EWBNo       string    `json:"ewbNo"`
	DocNo       string    `json:"docNo"`
	DocDate     string    `json:"docDate"`
	FromPlace   string    `json:"fromPlace"`
	ToPlace     string    `json:"toPlace"`
	DistanceKm  int       `json:"distanceKm"`
	Mode        string    `json:"mode"`
	ODC         bool      `json:"odc"`
	VehicleNo   string    `json:"vehicleNo"`
	PartAOnly   bool      `json:"partAOnly"`
	GeneratedAt time.Time `json:"generatedAt"` // as the portal printed it
	PortalUpto  time.Time `json:"portalUpto"`  // "valid upto" as printed, optional
	RecordedAt  time.Time `json:"recordedAt"`  // when it was typed into this tool
	Rules       Snapshot  `json:"rules"`
}

// Event kinds.
const (
	KindPartB     = "partb"
	KindExtend    = "extend"
	KindDelivered = "delivered"
	KindCancelled = "cancelled"
	KindVoid      = "void"
)

// Event is something that happened to a bill. At is when it happened, as
// the user says; RecordedAt is when it was typed in. They are separate on
// purpose: an extension done on the portal at 23:00 may be typed in the
// next morning.
type Event struct {
	ID          string    `json:"id"`
	Bill        string    `json:"bill"`
	Kind        string    `json:"kind"`
	At          time.Time `json:"at"`
	RecordedAt  time.Time `json:"recordedAt"`
	VehicleNo   string    `json:"vehicleNo,omitempty"`
	RemainingKm int       `json:"remainingKm,omitempty"`
	NewUpto     time.Time `json:"newUpto"`
	Reason      string    `json:"reason,omitempty"`
	Voids       string    `json:"voids,omitempty"`
}

// New is an empty book with the default settings.
func New() *Book {
	b := &Book{Params: DefaultParams()}
	b.Normalise()
	return b
}

// Normalise fills what an older or hand-made file may lack.
func (b *Book) Normalise() {
	if b.Params.KmPerDay == 0 {
		b.Params = DefaultParams()
	}
	if b.StateLimits == nil {
		b.StateLimits = []StateLimit{}
	}
	if b.Exempt == nil {
		b.Exempt = []ExemptGoods{}
	}
	if b.Bills == nil {
		b.Bills = []Bill{}
	}
	if b.Events == nil {
		b.Events = []Event{}
	}
}

// Check refuses a book that no version of this tool would write: settings
// the arithmetic cannot use, or a bill without its clock figures or with an
// impossible distance. Such a file is damaged, and opening it would show
// made-up expiry times.
func (b *Book) Check() error {
	if err := b.Params.Validate(); err != nil {
		return fmt.Errorf("settings: %v", err)
	}
	for _, x := range b.Bills {
		if x.Rules.KmPerDay < 1 || x.Rules.ODCKmPerDay < 1 || x.DistanceKm < 1 || x.DistanceKm > MaxKm || x.GeneratedAt.IsZero() {
			return fmt.Errorf("bill %s (%s) has no usable distance, generation time or clock figures", x.ID, x.EWBNo)
		}
	}
	return nil
}

// Confirmed reports whether the operator has confirmed the current settings
// against the rules in force. Until then a prepared request is a draft.
func (b *Book) Confirmed() bool { return !b.ConfirmedAt.IsZero() }

// SetParams replaces the settings and withdraws the confirmation, because
// confirming one set of figures says nothing about another.
func (b *Book) SetParams(p Params) error {
	if err := p.Validate(); err != nil {
		return err
	}
	if p != b.Params {
		b.ConfirmedAt = time.Time{}
	}
	b.Params = p
	return nil
}

func (b *Book) next(prefix string) string {
	b.Seq++
	return prefix + strconv.Itoa(b.Seq)
}

func (b *Book) bill(id string) (*Bill, bool) {
	for i := range b.Bills {
		if b.Bills[i].ID == id {
			return &b.Bills[i], true
		}
	}
	return nil, false
}

// voided reports whether an id (bill or event) has been voided.
func (b *Book) voided(id string) bool {
	for _, e := range b.Events {
		if e.Kind == KindVoid && e.Voids == id {
			return true
		}
	}
	return false
}

// BillInput is a bill as typed in after the portal generated it.
type BillInput struct {
	EWBNo       string `json:"ewbNo"`
	DocNo       string `json:"docNo"`
	DocDate     string `json:"docDate"`
	FromPlace   string `json:"fromPlace"`
	ToPlace     string `json:"toPlace"`
	DistanceKm  int    `json:"distanceKm"`
	Mode        string `json:"mode"`
	ODC         bool   `json:"odc"`
	VehicleNo   string `json:"vehicleNo"`
	PartAOnly   bool   `json:"partAOnly"`
	GeneratedAt string `json:"generatedAt"`
	PortalUpto  string `json:"portalUpto"`
}

// AddBill records a generated bill. now is the recording time.
func (b *Book) AddBill(in BillInput, now time.Time) (Bill, error) {
	no, err := NormaliseEWBNo(in.EWBNo)
	if err != nil {
		return Bill{}, err
	}
	for _, x := range b.Bills {
		if x.EWBNo == no && !b.voided(x.ID) {
			return Bill{}, fmt.Errorf("e-way bill %s is already in the book (%s); void that entry first if it was wrong", no, x.ID)
		}
	}
	gen, err := ParseIST(in.GeneratedAt)
	if err != nil {
		return Bill{}, fmt.Errorf("generated at: %v", err)
	}
	if gen.After(now.Add(time.Minute)) {
		return Bill{}, fmt.Errorf("generated at %s is in the future: type the time the portal printed", FormatIST(gen))
	}
	if m, ok := Modes[in.Mode]; !ok || m == "" {
		return Bill{}, errors.New("choose road, rail, air or ship")
	}
	if in.DistanceKm < 1 {
		return Bill{}, errors.New("type the distance on the bill in whole km")
	}
	if in.DistanceKm > MaxKm {
		return Bill{}, fmt.Errorf("%d km is longer than any route inside India: check the distance printed on the bill", in.DistanceKm)
	}
	if strings.TrimSpace(in.DocNo) == "" {
		return Bill{}, errors.New("type the invoice or challan number, so the bill can be found again")
	}
	bill := Bill{EWBNo: no, DocNo: strings.TrimSpace(in.DocNo), DocDate: strings.TrimSpace(in.DocDate),
		FromPlace: strings.TrimSpace(in.FromPlace), ToPlace: strings.TrimSpace(in.ToPlace),
		DistanceKm: in.DistanceKm, Mode: in.Mode, ODC: in.ODC, VehicleNo: NormaliseID(in.VehicleNo),
		PartAOnly: in.PartAOnly, GeneratedAt: gen, RecordedAt: now, Rules: b.Params.Snapshot()}
	if bill.DocDate != "" {
		if _, err := ParseDay(bill.DocDate); err != nil {
			return Bill{}, fmt.Errorf("document date: %v", err)
		}
	}
	if !bill.PartAOnly && bill.Mode == "road" && bill.VehicleNo == "" {
		return Bill{}, errors.New("a road bill with Part B has a vehicle number: type it, or tick 'Part A only'")
	}
	if strings.TrimSpace(in.PortalUpto) != "" {
		if bill.PartAOnly {
			return Bill{}, errors.New("a Part A-only number has no 'valid upto' yet: leave it blank and record Part B when the vehicle is entered")
		}
		u, err := ParseIST(in.PortalUpto)
		if err != nil {
			return Bill{}, fmt.Errorf("valid upto: %v", err)
		}
		if !u.After(gen) {
			return Bill{}, errors.New("valid upto must be after the generation time")
		}
		bill.PortalUpto = u
	}
	bill.ID = b.next("B")
	b.Bills = append(b.Bills, bill)
	return bill, nil
}

// EventInput is an event as typed in.
type EventInput struct {
	Bill        string `json:"bill"`
	Kind        string `json:"kind"`
	At          string `json:"at"` // blank means now
	VehicleNo   string `json:"vehicleNo"`
	RemainingKm int    `json:"remainingKm"`
	NewUpto     string `json:"newUpto"`
	Reason      string `json:"reason"`
	Voids       string `json:"voids"`
}

// AddEvent records an event, checked against the bill as it stood at the
// event's own time.
func (b *Book) AddEvent(in EventInput, now time.Time) (Event, error) {
	bill, ok := b.bill(in.Bill)
	if !ok {
		return Event{}, fmt.Errorf("no bill %q in the book", in.Bill)
	}
	if b.voided(bill.ID) {
		return Event{}, fmt.Errorf("bill %s was voided as entered in error; nothing more can be recorded on it", bill.EWBNo)
	}
	at := now
	if strings.TrimSpace(in.At) != "" {
		t, err := ParseIST(in.At)
		if err != nil {
			return Event{}, err
		}
		at = t
	}
	if at.After(now.Add(time.Minute)) {
		return Event{}, fmt.Errorf("%s is in the future: record an event once it has happened", FormatIST(at))
	}
	if at.Before(bill.GeneratedAt) {
		return Event{}, fmt.Errorf("%s is before the bill was generated (%s)", FormatIST(at), FormatIST(bill.GeneratedAt))
	}
	e := Event{Bill: bill.ID, Kind: in.Kind, At: at, RecordedAt: now, Reason: strings.TrimSpace(in.Reason)}

	if in.Kind == KindVoid {
		target := strings.TrimSpace(in.Voids)
		found := target == bill.ID
		for _, x := range b.Events {
			if x.ID == target && x.Bill == bill.ID {
				if x.Kind == KindVoid {
					return Event{}, errors.New("a void cannot itself be voided: record the entry again instead")
				}
				found = true
			}
		}
		if !found {
			return Event{}, fmt.Errorf("%q is not this bill or one of its entries", target)
		}
		if b.voided(target) {
			return Event{}, fmt.Errorf("%s is already voided", target)
		}
		if len([]rune(e.Reason)) < 4 {
			return Event{}, errors.New("say why it is being voided")
		}
		e.Voids, e.At = target, now
		e.ID = b.next("E")
		b.Events = append(b.Events, e)
		return e, nil
	}

	st := b.StatusAt(*bill, at)
	if st.Closed != "" {
		return Event{}, fmt.Errorf("the bill was already %s at %s", st.Closed, FormatIST(at))
	}
	switch in.Kind {
	case KindPartB:
		e.VehicleNo = NormaliseID(in.VehicleNo)
		if e.VehicleNo == "" {
			return Event{}, errors.New("type the vehicle number entered in Part B")
		}
		if st.Started.IsZero() && at.After(st.PartBBy) {
			return Event{}, fmt.Errorf("the Part A number lapsed at %s (%d days, Rule 138(9)); generate a new bill", FormatIST(st.PartBBy), bill.Rules.PartADays)
		}
		if !st.Started.IsZero() && !at.Before(st.Upto) {
			return Event{}, fmt.Errorf("the bill had expired at %s: extend it before changing the vehicle", FormatIST(st.Upto))
		}
		if strings.TrimSpace(in.NewUpto) != "" {
			if !st.Started.IsZero() {
				return Event{}, errors.New("a vehicle change does not change validity: leave 'valid upto' blank")
			}
			u, err := ParseIST(in.NewUpto)
			if err != nil || !u.After(at) {
				return Event{}, errors.New("valid upto must be a date and time after Part B was entered")
			}
			e.NewUpto = u
		}
	case KindExtend:
		if st.Started.IsZero() {
			return Event{}, errors.New("a Part A-only number has no validity to extend: record Part B first")
		}
		if at.Before(st.Opens) || at.After(st.Closes) {
			return Event{}, fmt.Errorf("the portal accepts an extension only from %s to %s for this bill", FormatIST(st.Opens), FormatIST(st.Closes))
		}
		if !st.CanExtend {
			return Event{}, fmt.Errorf("this bill has reached its %d-day limit (%s) and cannot be extended", bill.Rules.MaxLifeDays, FormatIST(st.Cap))
		}
		if in.RemainingKm < 1 {
			return Event{}, errors.New("type the remaining distance given on the portal, in whole km")
		}
		if e.Reason == "" {
			return Event{}, errors.New("give the reason chosen on the portal (for example transhipment, accident, natural calamity)")
		}
		u, err := ParseIST(in.NewUpto)
		if err != nil {
			return Event{}, errors.New("type the new 'valid upto' the portal shows after the extension: the tool does not guess it")
		}
		if !u.After(st.Upto) || !u.After(at) {
			return Event{}, fmt.Errorf("the new validity %s is not later than the old one (%s)", FormatIST(u), FormatIST(st.Upto))
		}
		if !st.Cap.IsZero() && u.After(st.Cap) {
			return Event{}, fmt.Errorf("%s is past the %d-day limit (%s): check what the portal showed", FormatIST(u), bill.Rules.MaxLifeDays, FormatIST(st.Cap))
		}
		e.RemainingKm, e.NewUpto = in.RemainingKm, u
	case KindCancelled:
		limit := bill.GeneratedAt.Add(time.Duration(bill.Rules.CancelHours) * time.Hour)
		if at.After(limit) {
			return Event{}, fmt.Errorf("a bill can be cancelled only within %d hours of generation, by %s (Rule 138(9))", bill.Rules.CancelHours, FormatIST(limit))
		}
	case KindDelivered:
	default:
		return Event{}, fmt.Errorf("unknown event %q", in.Kind)
	}
	e.ID = b.next("E")
	b.Events = append(b.Events, e)
	return e, nil
}
