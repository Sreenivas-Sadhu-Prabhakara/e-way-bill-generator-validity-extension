package ewb

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Party is the consignor or consignee as typed.
type Party struct {
	GSTIN string `json:"gstin"`
	Name  string `json:"name"`
	Addr  string `json:"addr"`
	Place string `json:"place"`
	PIN   string `json:"pin"`
	// State is needed only for an unregistered person (URP); a GSTIN carries
	// its own State code.
	State int `json:"state"`
}

// Item is one invoice line as typed. Amounts are text so the parse rules in
// money.go see exactly what was typed.
type Item struct {
	Product  string `json:"product"`
	HSN      string `json:"hsn"`
	Qty      string `json:"qty"`
	Unit     string `json:"unit"`
	Taxable  string `json:"taxable"`
	Rate     string `json:"rate"`
	CessRate string `json:"cessRate"`
}

// Consignment is one movement to prepare a bill for.
type Consignment struct {
	SupplyType    string `json:"supplyType"` // O outward, I inward
	SubSupplyType int    `json:"subSupplyType"`
	SubSupplyDesc string `json:"subSupplyDesc"`
	DocType       string `json:"docType"`
	DocNo         string `json:"docNo"`
	DocDate       string `json:"docDate"`
	From          Party  `json:"from"`
	To            Party  `json:"to"`
	// ShipToGSTIN is optional. The June 2026 advisory that would make it
	// compulsory is on hold (law check, 22 December 2026).
	ShipToGSTIN     string `json:"shipToGstin"`
	Items           []Item `json:"items"`
	Other           string `json:"other"`
	Mode            string `json:"mode"` // road, rail, air, ship, nonmotorised
	DistanceKm      int    `json:"distanceKm"`
	ODC             bool   `json:"odc"` // over-dimensional cargo, or a ship leg
	VehicleNo       string `json:"vehicleNo"`
	TransporterID   string `json:"transporterId"`
	TransporterName string `json:"transporterName"`
	TransDocNo      string `json:"transDocNo"`
	TransDocDate    string `json:"transDocDate"`
	// Movements that need a bill at any value when inter-State
	// (Rule 138(1) provisos, law check of 22 December 2026).
	JobWork    bool `json:"jobWork"`
	Handicraft bool `json:"handicraft"`
}

// ExemptGoods is one entry of the operator's own exempt-goods list, for
// Rule 138(14)(e). The tool ships it empty: it does not seed tariff data from
// memory. Each entry must say where it was read.
type ExemptGoods struct {
	HSNPrefix   string `json:"hsnPrefix"`
	Description string `json:"description"`
	Source      string `json:"source"`
}

// CheckExemptGoods refuses an entry that cannot be matched or traced.
func CheckExemptGoods(e ExemptGoods) error {
	k := MatchKey(e.HSNPrefix)
	if !digitsRE.MatchString(k) || len(k) < 4 || len(k) > 8 {
		return fmt.Errorf("HSN %q: type 4 to 8 digits (a shorter code would match too much)", e.HSNPrefix)
	}
	if strings.Contains(MatchKey(e.Description), "DEOILED") {
		return fmt.Errorf("de-oiled cake is excluded from Rule 138(14)(e) and cannot go on this list")
	}
	if len([]rune(strings.TrimSpace(e.Source))) < 4 {
		return fmt.Errorf("HSN %s: say where this entry comes from (notification, serial number, date)", k)
	}
	return nil
}

// Modes are the transport modes the tool knows, with their NIC codes.
// Metro rail (added to Rule 138 on 1 November 2026) has no code here: its
// code was not found, so it is not offered.
var Modes = map[string]string{"road": "1", "rail": "2", "air": "3", "ship": "4", "nonmotorised": ""}

// SubTypes lists, per supply type, the sub-supply types and the document
// types each allows (NIC master codes, as tabulated at
// https://gstzen.in/a/supply-type-document-type-mapping-with-master-codes-for-eway-bill.html).
var SubTypes = map[string]map[int][]string{
	"O": {1: {"INV", "BIL"}, 3: {"INV", "BIL"}, 4: {"CHL"}, 9: {"INV", "BIL", "CHL"}, 11: {"CHL", "OTH"}, 5: {"CHL"}, 12: {"CHL"}, 10: {"CHL"}, 8: {"CHL", "OTH"}},
	"I": {1: {"INV", "BIL"}, 2: {"BOE"}, 9: {"BOE", "INV", "BIL", "CHL"}, 6: {"CHL"}, 7: {"CHL"}, 12: {"CHL"}, 5: {"CHL"}, 8: {"CHL", "OTH"}},
}

// SubTypeNames are the NIC names of the sub-supply types.
var SubTypeNames = map[int]string{1: "Supply", 2: "Import", 3: "Export", 4: "Job work", 5: "For own use", 6: "Job work returns",
	7: "Sales return", 8: "Others", 9: "SKD/CKD/Lots", 10: "Line sales", 11: "Recipient not known", 12: "Exhibition or fairs"}

// Line is one item worked out.
type Line struct {
	Product string `json:"product"`
	HSN     string `json:"hsn"`
	Taxable Paise  `json:"taxable"`
	Rate    Rate   `json:"rate"`
	Cess    Rate   `json:"cessRate"`
	CGST    Paise  `json:"cgst"`
	SGST    Paise  `json:"sgst"`
	IGST    Paise  `json:"igst"`
	CessAmt Paise  `json:"cess"`
	Total   Paise  `json:"total"`
	// Exempt is the list entry this line matched, if any.
	Exempt  *ExemptGoods `json:"exempt,omitempty"`
	DeOiled bool         `json:"deOiled"`
}

// Totals are the invoice and consignment figures.
type Totals struct {
	Taxable  Paise `json:"taxable"`
	CGST     Paise `json:"cgst"`
	SGST     Paise `json:"sgst"`
	IGST     Paise `json:"igst"`
	Cess     Paise `json:"cess"`
	Other    Paise `json:"other"`
	Invoice  Paise `json:"invoice"`
	Excluded Paise `json:"excluded"` // exempt lines left out of the value
	Value    Paise `json:"value"`    // consignment value for Rule 138(1)
}

// Verdict is whether a bill is needed, always with the rule it came from.
type Verdict struct {
	Code string   `json:"code"` // needed, not-needed, exempt
	Text string   `json:"text"`
	Rule string   `json:"rule"`
	Also []string `json:"also"`
}

// Result is everything Prepare works out.
type Result struct {
	Errors     []string  `json:"errors"`
	Warnings   []string  `json:"warnings"`
	Lines      []Line    `json:"lines"`
	Totals     Totals    `json:"totals"`
	Intra      bool      `json:"intra"`
	FromState  int       `json:"fromState"`
	ToState    int       `json:"toState"`
	Limit      Paise     `json:"limit"`
	LimitFrom  string    `json:"limitFrom"`
	Verdict    *Verdict  `json:"verdict"`
	PartAOnly  bool      `json:"partAOnly"`
	Days       int       `json:"days"`
	ValidUntil time.Time `json:"validUntil"`
	Ready      bool      `json:"ready"`
}

func (r *Result) errf(f string, a ...any)  { r.Errors = append(r.Errors, fmt.Sprintf(f, a...)) }
func (r *Result) warnf(f string, a ...any) { r.Warnings = append(r.Warnings, fmt.Sprintf(f, a...)) }

func (r *Result) party(role string, p Party) (gstin string, state int) {
	g, st, err := CheckGSTIN(p.GSTIN)
	if err != nil {
		r.errf("%s: %v", role, err)
		return g, 0
	}
	if g == URP {
		if _, ok := States[p.State]; !ok {
			r.errf("%s is unregistered (URP): choose the State the goods leave from or go to", role)
		}
		st = p.State
	}
	if strings.TrimSpace(p.Name) == "" {
		r.errf("%s: type the trade name", role)
	}
	if strings.TrimSpace(p.Place) == "" {
		r.errf("%s: type the place (town or city)", role)
	}
	if st == 99 {
		if strings.TrimSpace(p.PIN) != "999999" && strings.TrimSpace(p.PIN) != "" {
			r.warnf("%s is outside India: the portal is usually given PIN 999999 for it, check", role)
		}
	} else if !ValidPIN(p.PIN) {
		r.errf("%s: PIN %q is not a six-digit Indian PIN code", role, p.PIN)
	}
	return g, st
}

// Prepare checks a consignment, works out its value and whether Rule 138
// needs a bill for it, and previews the validity it would get if generated
// at now. It never decides more than the rule it names.
func Prepare(c Consignment, p Params, limits []StateLimit, exempt []ExemptGoods, now time.Time) Result {
	r := Result{Errors: []string{}, Warnings: []string{}, Lines: []Line{}}
	snap := p.Snapshot()

	subs, ok := SubTypes[c.SupplyType]
	if !ok {
		r.errf("choose outward or inward supply")
	} else if docs, ok := subs[c.SubSupplyType]; !ok {
		r.errf("sub-supply type %d does not exist for this supply type", c.SubSupplyType)
	} else if !slices.Contains(docs, c.DocType) {
		r.errf("document type %q is not allowed for this sub-supply type (allowed: %s)", c.DocType, strings.Join(docs, ", "))
	}
	if c.SubSupplyType == 8 && strings.TrimSpace(c.SubSupplyDesc) == "" {
		r.errf("sub-supply 'Others' needs a description")
	}
	if !docNoRE.MatchString(strings.TrimSpace(c.DocNo)) {
		r.errf("document number %q: up to 16 letters, digits, / or - (portal limit)", c.DocNo)
	}
	if d, err := ParseDay(c.DocDate); err != nil {
		r.errf("document date: %v", err)
	} else if age := DaysBetween(d, now); age < 0 {
		r.errf("the document is dated %s, after today: the portal refuses a future document date", c.DocDate)
	} else if p.MaxDocAgeDays > 0 && age > p.MaxDocAgeDays {
		r.errf("the document is %d days old; the portal refuses documents older than %d days. Raise a fresh document", age, p.MaxDocAgeDays)
	}

	_, r.FromState = r.party("Consignor (from)", c.From)
	_, r.ToState = r.party("Consignee (to)", c.To)
	r.Intra = r.FromState != 0 && r.FromState == r.ToState
	if strings.TrimSpace(c.ShipToGSTIN) != "" {
		if g, _, err := CheckGSTIN(c.ShipToGSTIN); err != nil || g == URP {
			r.errf("Ship-to GSTIN: leave it blank or type a valid GSTIN (%v)", err)
		}
	}
	if t := NormaliseID(c.TransporterID); t != "" && !GSTINChecksumOK(t) {
		r.warnf("transporter ID %q fails the GSTIN/TRANSIN check character: check it", c.TransporterID)
	}

	if len(c.Items) == 0 {
		r.errf("add at least one item")
	}
	valueOK := true
	for i, it := range c.Items {
		n := i + 1
		ln := Line{Product: strings.TrimSpace(it.Product), HSN: MatchKey(it.HSN)}
		if ln.Product == "" {
			r.errf("item %d: type what the goods are", n)
		}
		if !hsnRE.MatchString(ln.HSN) {
			r.errf("item %d: HSN %q must be 4, 6 or 8 digits", n, it.HSN)
		}
		if q := strings.TrimSpace(it.Qty); q == "" {
			r.warnf("item %d: no quantity typed; the request will carry 0", n)
		} else if !qtyRE.MatchString(q) {
			r.errf("item %d: quantity %q must be a number with at most 3 decimals and no commas", n, it.Qty)
		}
		var err error
		if ln.Taxable, err = ParseRupees(it.Taxable); err != nil {
			r.errf("item %d taxable value: %v", n, err)
			valueOK = false
		}
		if ln.Rate, err = ParseRate(it.Rate); err != nil {
			r.errf("item %d: %v", n, err)
			valueOK = false
		}
		if ln.Cess, err = ParseRate(it.CessRate); err != nil {
			r.errf("item %d cess: %v", n, err)
			valueOK = false
		}
		if r.Intra {
			ln.CGST, ln.SGST = Tax(ln.Taxable, ln.Rate/2), Tax(ln.Taxable, ln.Rate/2)
		} else {
			ln.IGST = Tax(ln.Taxable, ln.Rate)
		}
		ln.CessAmt = Tax(ln.Taxable, ln.Cess)
		ln.Total = ln.Taxable + ln.CGST + ln.SGST + ln.IGST + ln.CessAmt
		ln.DeOiled = strings.Contains(MatchKey(it.Product), "DEOILED")
		if !ln.DeOiled {
			for j := range exempt {
				if k := MatchKey(exempt[j].HSNPrefix); k != "" && strings.HasPrefix(ln.HSN, k) {
					e := exempt[j]
					ln.Exempt = &e
					break
				}
			}
		}
		if ln.Exempt != nil && (ln.Rate > 0 || ln.Cess > 0) {
			r.warnf("item %d (HSN %s) matches your exempt-goods entry %s but carries GST of %s%%: one of the two is wrong", n, ln.HSN, ln.Exempt.HSNPrefix, ln.Rate)
		}
		r.Lines = append(r.Lines, ln)
		t := &r.Totals
		t.Taxable += ln.Taxable
		t.CGST += ln.CGST
		t.SGST += ln.SGST
		t.IGST += ln.IGST
		t.Cess += ln.CessAmt
		t.Invoice += ln.Total
		if ln.Exempt != nil {
			t.Excluded += ln.Total
		}
	}
	if strings.TrimSpace(c.Other) != "" {
		o, err := ParseRupees(c.Other)
		if err != nil {
			r.errf("other charges: %v", err)
			valueOK = false
		}
		r.Totals.Other = o
		r.Totals.Invoice += o
	}
	r.Totals.Value = r.Totals.Invoice - r.Totals.Excluded

	code, modeOK := Modes[c.Mode]
	if !modeOK {
		r.errf("choose how the goods travel")
	}
	if c.Mode != "nonmotorised" {
		if c.DistanceKm < 1 {
			r.errf("type the distance in whole km (at least 1)")
		} else if c.DistanceKm > MaxKm {
			r.errf("%d km is longer than any route inside India (Rule 138(10) counts distance within the country): check the figure", c.DistanceKm)
		}
		if code == "1" && NormaliseID(c.VehicleNo) == "" {
			r.PartAOnly = true
			r.warnf("no vehicle number: this makes a Part A-only number. Goods may not move until Part B is filled in, within %d days (Rule 138(9))", p.PartADays)
		}
	}

	r.Limit, r.LimitFrom = p.LimitPaise, "Rule 138(1)"
	if r.Intra {
		for _, l := range limits {
			if l.State == r.FromState {
				r.Limit, r.LimitFrom = l.LimitPaise, "your entry for "+States[l.State]+" ("+l.Source+")"
			}
		}
	}
	if valueOK && len(c.Items) > 0 && modeOK {
		r.Verdict = verdict(c, r, exempt)
	}
	if !r.PartAOnly && c.DistanceKm > 0 && c.DistanceKm <= MaxKm && c.Mode != "nonmotorised" {
		r.Days = ValidityDays(c.DistanceKm, c.ODC, snap)
		r.ValidUntil = ValidUntil(now, r.Days)
	}
	r.Ready = len(r.Errors) == 0
	return r
}

func verdict(c Consignment, r Result, exempt []ExemptGoods) *Verdict {
	v := &Verdict{Also: []string{}}
	allExempt := true
	for _, l := range r.Lines {
		allExempt = allExempt && l.Exempt != nil
	}
	switch {
	case c.Mode == "nonmotorised":
		v.Code, v.Rule = "exempt", "Rule 138(14)(b)"
		v.Text = "No e-way bill is needed: the goods move by non-motorised conveyance. Carry the invoice, bill of supply or delivery challan."
		return v
	case allExempt:
		v.Code, v.Rule = "exempt", "Rule 138(14)(e)"
		v.Text = "No e-way bill is needed: every line matches your own exempt-goods list (goods in the GST exemption schedule, other than de-oiled cake). Carry the bill of supply or delivery challan. The match is only as good as your list."
		return v
	// Sub-supply type 4 "Job work" is itself a movement to a job worker.
	case !r.Intra && (c.JobWork || (c.SupplyType == "O" && c.SubSupplyType == 4) || c.Handicraft):
		v.Code, v.Rule = "needed", "Rule 138(1), provisos"
		what := "an inter-State movement to a job worker"
		if c.Handicraft {
			what = "an inter-State movement of handicraft goods by a person exempt from registration"
		}
		v.Text = "An e-way bill is needed at any value: this is " + what + "."
	case r.Totals.Value > r.Limit:
		v.Code, v.Rule = "needed", r.LimitFrom
		v.Text = fmt.Sprintf("An e-way bill is needed: the consignment value Rs %s is above the limit of Rs %s.", r.Totals.Value, r.Limit)
	default:
		v.Code, v.Rule = "not-needed", r.LimitFrom
		v.Text = fmt.Sprintf("Not needed by value: Rs %s is not above the limit of Rs %s. You may still generate one.", r.Totals.Value, r.Limit)
		if r.Totals.Value == r.Limit {
			v.Also = append(v.Also, "The value is exactly the limit. The rule says 'exceeding', so this is not over it; a paisa more would be.")
		}
		if !r.Intra && (r.FromState == 0 || r.ToState == 0) {
			v.Also = append(v.Also, "A State could not be read, so the tool could not tell inter-State from intra-State.")
		}
	}
	if r.Totals.Excluded > 0 {
		v.Also = append(v.Also, fmt.Sprintf("Rs %s of exempt lines is left out of the value (Rule 138(1), Explanation: a mixed invoice excludes exempt supply).", r.Totals.Excluded))
	}
	if r.Intra && r.LimitFrom == "Rule 138(1)" {
		v.Also = append(v.Also, fmt.Sprintf("Movement inside %s: a State can set its own limit for this. None is entered in Settings, so the Rule 138(1) figure was used. Check your State's rule.", States[r.FromState]))
	}
	if len(exempt) == 0 {
		v.Also = append(v.Also, "Your exempt-goods list is empty, so no line was treated as exempt under Rule 138(14)(e).")
	}
	for _, l := range r.Lines {
		if l.DeOiled {
			v.Also = append(v.Also, l.Product+": de-oiled cake is never exempt under Rule 138(14)(e).")
		}
	}
	return v
}
