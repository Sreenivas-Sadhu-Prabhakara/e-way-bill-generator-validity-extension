package ewb

import (
	"fmt"
	"strings"
	"time"
)

func icsTime(t time.Time) string { return t.UTC().Format("20060102T150405Z") }

func icsText(s string) string {
	return strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\n", `\n`).Replace(s)
}

// ICS is a calendar file of the reminders for every bill still running at
// now, for the user to import into the calendar on their own phone. It is a
// snapshot: after recording an extension it must be downloaded again, and
// the file says so.
func ICS(board []Status, now time.Time, leadHours int) string {
	var b strings.Builder
	w := func(lines ...string) {
		for _, l := range lines {
			b.WriteString(l + "\r\n")
		}
	}
	w("BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//Open MSME//e-way bill validity tracker//EN", "CALSCALE:GREGORIAN")
	for _, s := range board {
		var start, end time.Time
		var title, desc string
		switch s.State {
		case "parta":
			start, end = s.PartBBy.Add(-24*time.Hour), s.PartBBy
			title = "E-way bill " + s.Bill.EWBNo + ": enter Part B (vehicle)"
			desc = "Part A-only number lapses at " + FormatIST(s.PartBBy) + "."
		case "running", "remind", "window", "grace":
			if !s.CanExtend {
				start, end = s.Opens, s.Upto
				title = "E-way bill " + s.Bill.EWBNo + " expires, cannot be extended"
				desc = "Valid until " + FormatIST(s.Upto) + ". Deliver before then or generate a new bill."
				break
			}
			start, end = s.Opens, s.Closes
			title = "Extend e-way bill " + s.Bill.EWBNo + " (window)"
			desc = fmt.Sprintf("Valid until %s. The portal accepts an extension from %s to %s. Goods must not move after %s without one.", FormatIST(s.Upto), FormatIST(s.Opens), FormatIST(s.Closes), FormatIST(s.Upto))
		case "final":
			start, end = s.Opens, s.Upto
			title = "E-way bill " + s.Bill.EWBNo + " expires, cannot be extended"
			desc = "Valid until " + FormatIST(s.Upto) + ". Deliver before then or generate a new bill."
		default:
			continue
		}
		if end.Before(now) {
			continue
		}
		desc += fmt.Sprintf(" %s to %s, document %s. Snapshot taken %s: download again after recording any extension.", s.Bill.FromPlace, s.Bill.ToPlace, s.Bill.DocNo, FormatIST(now))
		w("BEGIN:VEVENT",
			"UID:"+s.Bill.ID+"-"+icsTime(s.Upto)+"@ewb-validity.local",
			"DTSTAMP:"+icsTime(now),
			"DTSTART:"+icsTime(start),
			"DTEND:"+icsTime(end),
			"SUMMARY:"+icsText(title),
			"DESCRIPTION:"+icsText(desc),
			"BEGIN:VALARM", "ACTION:DISPLAY", "DESCRIPTION:"+icsText(title), "TRIGGER:PT0M", "END:VALARM")
		if leadHours > 0 {
			w("BEGIN:VALARM", "ACTION:DISPLAY", "DESCRIPTION:"+icsText(title), fmt.Sprintf("TRIGGER:-PT%dH", leadHours), "END:VALARM")
		}
		w("END:VEVENT")
	}
	w("END:VCALENDAR")
	return b.String()
}
