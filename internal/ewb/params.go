package ewb

import (
	"errors"
	"fmt"
	"time"
)

// IST is India Standard Time. An e-way bill's day ends at midnight in India,
// so every date here is worked in IST whatever the computer's own zone is.
var IST = time.FixedZone("IST", 5*3600+1800)

// Params are every figure the rules here depend on. All of them live in this
// one file, all are shown in Settings with their source, and all can be
// changed there, because the notified rule wins over this file.
type Params struct {
	LimitPaise        Paise `json:"limitPaise"`
	KmPerDay          int   `json:"kmPerDay"`
	ODCKmPerDay       int   `json:"odcKmPerDay"`
	ExtendBeforeHours int   `json:"extendBeforeHours"`
	ExtendAfterHours  int   `json:"extendAfterHours"`
	CancelHours       int   `json:"cancelHours"`
	PartADays         int   `json:"partADays"`
	MaxDocAgeDays     int   `json:"maxDocAgeDays"`
	MaxLifeDays       int   `json:"maxLifeDays"`
	RemindLeadHours   int   `json:"remindLeadHours"`
}

// DefaultParams are the figures the tool starts with. Each one is listed in
// Sources with where it was read and when.
func DefaultParams() Params {
	return Params{
		LimitPaise:        50000_00,
		KmPerDay:          200,
		ODCKmPerDay:       20,
		ExtendBeforeHours: 8,
		ExtendAfterHours:  8,
		CancelHours:       24,
		PartADays:         15,
		MaxDocAgeDays:     180,
		MaxLifeDays:       360,
		RemindLeadHours:   4,
	}
}

// Source says where a default came from.
type Source struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Rule  string `json:"rule"`
	From  string `json:"from"`
	URL   string `json:"url"`
	// Own is true for a convention of this tool, not a figure in any rule.
	Own bool `json:"own"`
}

const cbicRule138 = "https://taxinformation.cbic.gov.in/content/html/tax_repository/gst/rules/cgst_rules/active/chapter16/rule138_v1.00.html"

// Sources lists each parameter's source. The rule text at the CBIC link was
// read on 29 December 2026; the portal limits come from the law check of
// 22 December 2026, which a second agent confirmed.
var Sources = []Source{
	{"limitPaise", "Consignment value above which a bill is needed (Rs)", "CGST Rule 138(1): value 'exceeding fifty thousand rupees', including tax and cess, excluding exempt goods on a mixed invoice", "2018-04-01", cbicRule138, false},
	{"kmPerDay", "Km per day of validity, normal cargo", "Rule 138(10) table: one day up to 200 km, one more for every 200 km or part", "2021-01-01", cbicRule138, false},
	{"odcKmPerDay", "Km per day, over-dimensional cargo or a shipment with a ship leg", "Rule 138(10) table: one day per 20 km or part", "2021-01-01", cbicRule138, false},
	{"extendBeforeHours", "Extension window opens, hours before expiry", "E-way bill portal practice (the rule itself only says 'within eight hours from the time of its expiry')", "2019-06-28", "https://calcguru.in/eway-bill-validity-extension-detention-section-129/", false},
	{"extendAfterHours", "Extension window closes, hours after expiry", "Rule 138(10), third proviso: 'within eight hours from the time of its expiry'", "2019-06-28", cbicRule138, false},
	{"cancelHours", "Cancellation allowed within, hours of generation", "Rule 138(9): 'within twenty four hours of generation'", "2018-04-01", cbicRule138, false},
	{"partADays", "Days to add Part B to a Part A-only number", "Rule 138(9), second proviso: the number is 'valid for a period of fifteen days for updation of Part B'", "2018-04-01", cbicRule138, false},
	{"maxDocAgeDays", "Oldest invoice or challan the portal accepts, days", "E-way bill portal limit, announced for 2025 (not in the rule text)", "2025-01-01", "https://busy.in/business-updates/e-way-bill-changes-2026-gstn-puts-august-updates-on-hold/", false},
	{"maxLifeDays", "Longest life of a bill with extensions, days from generation", "E-way bill portal limit, announced for 2025 (not in the rule text)", "2025-01-01", "https://busy.in/business-updates/e-way-bill-changes-2026-gstn-puts-august-updates-on-hold/", false},
	{"remindLeadHours", "Remind this many hours before the extension window opens", "This tool's own default, not a rule", "", "", true},
}

// Validate refuses a parameter set the arithmetic cannot use.
func (p Params) Validate() error {
	switch {
	case p.LimitPaise < 0:
		return errors.New("the value limit cannot be negative")
	case p.KmPerDay < 1 || p.KmPerDay > 5000 || p.ODCKmPerDay < 1 || p.ODCKmPerDay > 5000:
		return errors.New("km per day must be 1 to 5000")
	case p.ExtendBeforeHours < 0 || p.ExtendBeforeHours > 72 || p.ExtendAfterHours < 0 || p.ExtendAfterHours > 72:
		return errors.New("the extension window must be 0 to 72 hours either side of expiry")
	case p.CancelHours < 0 || p.CancelHours > 240:
		return errors.New("the cancellation period must be 0 to 240 hours")
	case p.PartADays < 1 || p.PartADays > 365:
		return errors.New("the Part B period must be 1 to 365 days")
	case p.MaxDocAgeDays < 0 || p.MaxLifeDays < 0:
		return errors.New("a day limit cannot be negative; use 0 for no limit")
	case p.RemindLeadHours < 0 || p.RemindLeadHours > 240:
		return errors.New("the reminder lead must be 0 to 240 hours")
	}
	return nil
}

// Snapshot is the part of Params that decides a recorded bill's clock. It is
// copied into the bill when it is recorded, so a later change in Settings
// cannot quietly move the expiry of a bill already on the road.
type Snapshot struct {
	KmPerDay          int `json:"kmPerDay"`
	ODCKmPerDay       int `json:"odcKmPerDay"`
	ExtendBeforeHours int `json:"extendBeforeHours"`
	ExtendAfterHours  int `json:"extendAfterHours"`
	CancelHours       int `json:"cancelHours"`
	PartADays         int `json:"partADays"`
	MaxLifeDays       int `json:"maxLifeDays"`
}

// Snapshot copies the clock figures.
func (p Params) Snapshot() Snapshot {
	return Snapshot{p.KmPerDay, p.ODCKmPerDay, p.ExtendBeforeHours, p.ExtendAfterHours, p.CancelHours, p.PartADays, p.MaxLifeDays}
}

// StateLimit is a State's own value limit for movement inside that State.
// States can set a different limit for movement inside the State under their
// own GST rules (law check of 22 December 2026). The tool has none built in,
// because none was checked.
type StateLimit struct {
	State      int    `json:"state"`
	LimitPaise Paise  `json:"limitPaise"`
	Source     string `json:"source"`
}

// CheckStateLimit refuses a State limit with no source or an unknown State.
func CheckStateLimit(l StateLimit) error {
	if _, ok := States[l.State]; !ok || l.State == 99 || l.State == 97 {
		return fmt.Errorf("%02d is not a State or Union territory code", l.State)
	}
	if l.LimitPaise < 0 {
		return errors.New("a limit cannot be negative")
	}
	if len([]rune(l.Source)) < 4 {
		return fmt.Errorf("say where the limit for %s comes from (notification number and date)", States[l.State])
	}
	return nil
}
