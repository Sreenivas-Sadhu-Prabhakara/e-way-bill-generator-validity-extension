package ewb

import (
	"fmt"
	"sort"
	"time"
)

// Entry is an event as shown with its bill, voided ones included.
type Entry struct {
	Event
	Voided bool `json:"voided"`
}

// Status is a bill's position at one moment, replayed from the bill and its
// events. Nothing here is stored: it is worked out afresh every time, so a
// late-typed event lands in its right place.
type Status struct {
	Bill       Bill      `json:"bill"`
	State      string    `json:"state"`
	Headline   string    `json:"headline"`
	Rank       int       `json:"rank"`
	Voided     bool      `json:"voided"`
	Vehicle    string    `json:"vehicle"`
	Days       int       `json:"days"`
	Started    time.Time `json:"started"`
	Computed   time.Time `json:"computed"`
	Upto       time.Time `json:"upto"`
	UptoSource string    `json:"uptoSource"`
	Opens      time.Time `json:"opens"`
	Closes     time.Time `json:"closes"`
	RemindAt   time.Time `json:"remindAt"`
	Cap        time.Time `json:"cap"`
	CanExtend  bool      `json:"canExtend"`
	PartBBy    time.Time `json:"partBBy"`
	CancelBy   time.Time `json:"cancelBy"`
	Closed     string    `json:"closed"`
	ClosedAt   time.Time `json:"closedAt"`
	Extensions int       `json:"extensions"`
	Problems   []string  `json:"problems"`
	Entries    []Entry   `json:"entries"`
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// StatusAt replays a bill's events up to asOf and says where it stands.
func (b *Book) StatusAt(bill Bill, asOf time.Time) Status {
	r := bill.Rules
	s := Status{Bill: bill, Vehicle: bill.VehicleNo, Problems: []string{}, Entries: []Entry{},
		Days:     ValidityDays(bill.DistanceKm, bill.ODC, r),
		PartBBy:  bill.GeneratedAt.Add(time.Duration(r.PartADays) * 24 * time.Hour),
		CancelBy: bill.GeneratedAt.Add(time.Duration(r.CancelHours) * time.Hour),
		Cap:      LifeCap(bill.GeneratedAt, r),
		Voided:   b.voided(bill.ID),
	}
	start := func(at, portal time.Time) {
		s.Started = at
		s.Computed = ValidUntil(at, s.Days)
		s.Upto, s.UptoSource = s.Computed, "worked out by the tool from the distance"
		if !portal.IsZero() {
			// The portal prints valid upto to the minute (11:59 PM), the rule's end is 23:59:59.
			if portal.Truncate(time.Minute).Equal(s.Computed.Truncate(time.Minute)) {
				s.UptoSource = "portal, matches the tool"
			} else {
				s.Problems = append(s.Problems, fmt.Sprintf("The portal's valid upto (%s) differs from the rule worked out here (%s). The earlier one is used for reminders: check which is right on the portal.", FormatIST(portal), FormatIST(s.Computed)))
				s.Upto = earlier(portal, s.Computed)
				s.UptoSource = "the earlier of the portal's figure and the tool's"
			}
		}
	}
	if !bill.PartAOnly {
		start(bill.GeneratedAt, bill.PortalUpto)
	}

	var evs []Event
	for _, e := range b.Events {
		if e.Bill != bill.ID {
			continue
		}
		v := b.voided(e.ID)
		s.Entries = append(s.Entries, Entry{e, v})
		if !v && e.Kind != KindVoid && !e.At.After(asOf) {
			evs = append(evs, e)
		}
	}
	sort.SliceStable(evs, func(i, j int) bool {
		if !evs[i].At.Equal(evs[j].At) {
			return evs[i].At.Before(evs[j].At)
		}
		return evs[i].RecordedAt.Before(evs[j].RecordedAt)
	})
	for _, e := range evs {
		if s.Closed != "" {
			s.Problems = append(s.Problems, fmt.Sprintf("%s at %s comes after the bill was %s at %s: void whichever is wrong.", e.Kind, FormatIST(e.At), s.Closed, FormatIST(s.ClosedAt)))
			continue
		}
		switch e.Kind {
		case KindPartB:
			s.Vehicle = e.VehicleNo
			if s.Started.IsZero() {
				start(e.At, e.NewUpto)
			}
		case KindExtend:
			if s.Started.IsZero() {
				s.Problems = append(s.Problems, fmt.Sprintf("An extension at %s is recorded before any Part B: void it or record Part B.", FormatIST(e.At)))
				continue
			}
			opens := s.Upto.Add(-time.Duration(r.ExtendBeforeHours) * time.Hour)
			closes := s.Upto.Add(time.Duration(r.ExtendAfterHours) * time.Hour)
			if e.At.Before(opens) || e.At.After(closes) {
				s.Problems = append(s.Problems, fmt.Sprintf("The extension at %s falls outside the window (%s to %s) of the validity then in force. An entry typed late may have moved it: check the portal.", FormatIST(e.At), FormatIST(opens), FormatIST(closes)))
			}
			s.Upto, s.UptoSource = e.NewUpto, fmt.Sprintf("portal, after extension %d", s.Extensions+1)
			s.Extensions++
		case KindDelivered, KindCancelled:
			s.Closed, s.ClosedAt = e.Kind, e.At
		}
	}

	if !s.Started.IsZero() {
		s.Opens = s.Upto.Add(-time.Duration(r.ExtendBeforeHours) * time.Hour)
		s.Closes = s.Upto.Add(time.Duration(r.ExtendAfterHours) * time.Hour)
		s.RemindAt = s.Opens.Add(-time.Duration(b.Params.RemindLeadHours) * time.Hour)
		s.CanExtend = s.Cap.IsZero() || s.Upto.Before(s.Cap)
	}
	s.classify(asOf)
	return s
}

func (s *Status) classify(now time.Time) {
	set := func(state string, rank int, f string, a ...any) {
		s.State, s.Rank, s.Headline = state, rank, fmt.Sprintf(f, a...)
	}
	switch {
	case s.Voided:
		set("void", 9, "Entered in error (voided). Not tracked.")
	case s.Closed == KindCancelled:
		set("cancelled", 8, "Cancelled on the portal at %s.", FormatIST(s.ClosedAt))
	case s.Closed == KindDelivered:
		set("delivered", 7, "Delivered at %s. No more reminders.", FormatIST(s.ClosedAt))
	case s.Started.IsZero() && now.After(s.PartBBy):
		set("lapsed", 1, "Part A only, and the %d days to add Part B ran out at %s. Generate a new bill.", s.Bill.Rules.PartADays, FormatIST(s.PartBBy))
	case s.Started.IsZero():
		set("parta", 3, "Part A only: goods may not move yet. Enter the vehicle (Part B) by %s; validity starts then.", FormatIST(s.PartBBy))
	case now.After(s.Upto) && s.CanExtend && !now.After(s.Closes):
		set("grace", 0, "EXPIRED at %s. Goods must not move on it. It can still be extended until %s.", FormatIST(s.Upto), FormatIST(s.Closes))
	case now.After(s.Upto):
		why := "the extension window closed at " + FormatIST(s.Closes)
		if !s.CanExtend {
			why = fmt.Sprintf("it reached its %d-day limit", s.Bill.Rules.MaxLifeDays)
		}
		set("expired", 1, "EXPIRED at %s and can no longer be extended: %s. If the goods are still on the road, generate a new bill. If they arrived, record Delivered.", FormatIST(s.Upto), why)
	case !s.CanExtend && !now.Before(s.RemindAt):
		set("final", 2, "Valid until %s and cannot be extended (%d-day limit, %s). Deliver before then or generate a new bill.", FormatIST(s.Upto), s.Bill.Rules.MaxLifeDays, FormatIST(s.Cap))
	case !now.Before(s.Opens):
		set("window", 2, "Extension window OPEN now, until %s. Valid until %s.", FormatIST(s.Closes), FormatIST(s.Upto))
	case !now.Before(s.RemindAt):
		set("remind", 3, "Extension window opens at %s. Extend then, or deliver before %s.", FormatIST(s.Opens), FormatIST(s.Upto))
	default:
		set("running", 5, "Valid until %s. Extension window opens %s.", FormatIST(s.Upto), FormatIST(s.Opens))
	}
}

// Board is every bill's status at now, most urgent first.
func (b *Book) Board(now time.Time) []Status {
	out := make([]Status, 0, len(b.Bills))
	for _, bill := range b.Bills {
		out = append(out, b.StatusAt(bill, now))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Rank != out[j].Rank {
			return out[i].Rank < out[j].Rank
		}
		return out[i].Upto.Before(out[j].Upto)
	})
	return out
}
