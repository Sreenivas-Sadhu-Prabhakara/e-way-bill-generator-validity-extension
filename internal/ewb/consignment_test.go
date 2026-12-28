package ewb

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// withCheck completes a 14-character GSTIN stem with its check character.
func withCheck(stem string) string {
	for _, c := range gstinChars {
		if g := stem + string(c); GSTINChecksumOK(g) {
			return g
		}
	}
	panic(stem)
}

var (
	gstKA  = withCheck("29ABCDE1234F1Z")
	gstKA2 = withCheck("29PQRST5678K1Z")
	gstTN  = withCheck("33ABCDE1234F1Z")
	now    = time.Date(2026, 12, 29, 10, 0, 0, 0, IST)
)

func TestKnownGSTIN(t *testing.T) {
	if !GSTINChecksumOK("27AAPFU0939F1ZV") {
		t.Fatal("a published example GSTIN fails the checksum")
	}
	if GSTINChecksumOK("27AAPFU0939F1ZW") {
		t.Fatal("a wrong check character passes")
	}
	if _, st, err := CheckGSTIN(" 27aapfu0939f1zv "); err != nil || st != 27 {
		t.Fatalf("normalised GSTIN: %v %v", st, err)
	}
}

func base(taxable, rate string) Consignment {
	return Consignment{SupplyType: "O", SubSupplyType: 1, DocType: "INV", DocNo: "INV/26-27/101", DocDate: "2026-12-28",
		From:  Party{GSTIN: gstKA, Name: "Seller", Place: "Bengaluru", PIN: "560058"},
		To:    Party{GSTIN: gstTN, Name: "Buyer", Place: "Chennai", PIN: "600032"},
		Items: []Item{{Product: "Steel utensils", HSN: "7323", Qty: "100", Unit: "nos", Taxable: taxable, Rate: rate}},
		Mode:  "road", DistanceKm: 346, VehicleNo: "KA 01 AB 1234"}
}

func prep(c Consignment, limits []StateLimit, ex []ExemptGoods) Result {
	return Prepare(c, DefaultParams(), limits, ex, now)
}

func TestValueLimitIsExceedingNotReaching(t *testing.T) {
	// 47,619.05 + 5% IGST 2,380.95 = exactly 50,000.00: not above the limit.
	r := prep(base("47,619.05", "5"), nil, nil)
	if !r.Ready || r.Totals.Value != 5000000 || r.Verdict.Code != "not-needed" {
		t.Fatalf("at the limit: %+v %+v", r.Errors, r.Verdict)
	}
	if !strings.Contains(strings.Join(r.Verdict.Also, " "), "exactly the limit") {
		t.Error("the exact-limit case is not explained")
	}
	r = prep(base("47619.06", "5"), nil, nil)
	if r.Totals.Value != 5000001 || r.Verdict.Code != "needed" || r.Totals.IGST != 238095 {
		t.Fatalf("a paisa over: %v %+v", r.Totals, r.Verdict)
	}
}

func TestMisgroupedAmountIsRefusedNotGuessed(t *testing.T) {
	r := prep(base("1,00,00", "18"), nil, nil)
	if r.Ready || r.Verdict != nil {
		t.Fatalf("1,00,00 must stop the check, got verdict %+v", r.Verdict)
	}
}

func TestIntraStateSplitAndStateLimit(t *testing.T) {
	c := base("60000", "18")
	c.To = Party{GSTIN: gstKA2, Name: "Buyer", Place: "Mysuru", PIN: "570001"}
	r := prep(c, nil, nil)
	if !r.Intra || r.Totals.CGST != 540000 || r.Totals.SGST != 540000 || r.Totals.IGST != 0 {
		t.Fatalf("split: %+v", r.Totals)
	}
	if r.Verdict.Code != "needed" || !strings.Contains(strings.Join(r.Verdict.Also, " "), "None is entered in Settings") {
		t.Fatalf("intra-State with no State limit must say so: %+v", r.Verdict)
	}
	lim := []StateLimit{{State: 29, LimitPaise: 100000_00, Source: "test entry, not a real notification"}}
	r = prep(c, lim, nil)
	if r.Limit != 100000_00 || r.Verdict.Code != "not-needed" || !strings.Contains(r.Verdict.Rule, "Karnataka") {
		t.Fatalf("State limit not used: %v %+v", r.Limit, r.Verdict)
	}
	// The State limit never applies to an inter-State movement.
	r = prep(base("60000", "18"), lim, nil)
	if r.Limit != 50000_00 || r.Verdict.Code != "needed" {
		t.Fatalf("inter-State used a State limit: %v", r.Limit)
	}
}

func TestJobWorkAndHandicraftAtAnyValue(t *testing.T) {
	c := base("1000", "5")
	c.JobWork = true
	if v := prep(c, nil, nil).Verdict; v.Code != "needed" || !strings.Contains(v.Text, "job worker") {
		t.Fatalf("job work: %+v", v)
	}
	c.JobWork, c.Handicraft = false, true
	if v := prep(c, nil, nil).Verdict; v.Code != "needed" {
		t.Fatalf("handicraft: %+v", v)
	}
}

func TestExemptListMatchingAndGaps(t *testing.T) {
	c := base("40000", "0")
	c.Items[0] = Item{Product: "Fresh vegetables", HSN: "0709 90", Taxable: "40000"}
	// Empty list: never "exempt", and the gap is named.
	r := prep(c, nil, nil)
	if r.Verdict.Code == "exempt" || !strings.Contains(strings.Join(r.Verdict.Also, " "), "exempt-goods list is empty") {
		t.Fatalf("empty list: %+v", r.Verdict)
	}
	ex := []ExemptGoods{{HSNPrefix: "0709", Description: "Vegetables, fresh", Source: "operator's test entry"}}
	r = prep(c, nil, ex)
	if r.Verdict.Code != "exempt" || r.Verdict.Rule != "Rule 138(14)(e)" {
		t.Fatalf("all-exempt: %+v", r.Verdict)
	}
	// Mixed invoice: the exempt line is left out of the value.
	c.Items = append(c.Items, Item{Product: "Steel utensils", HSN: "7323", Taxable: "45,000", Rate: "5"})
	r = prep(c, nil, ex)
	if r.Totals.Invoice != 8725000 || r.Totals.Excluded != 4000000 || r.Totals.Value != 4725000 || r.Verdict.Code != "not-needed" {
		t.Fatalf("mixed: %+v %+v", r.Totals, r.Verdict)
	}
	// De-oiled cake is never exempt, even if its HSN is on the list.
	c.Items = []Item{{Product: "De-oiled cake", HSN: "07099000", Taxable: "60000"}}
	r = prep(c, nil, ex)
	if r.Verdict.Code != "needed" || r.Lines[0].Exempt != nil {
		t.Fatalf("de-oiled cake: %+v", r.Verdict)
	}
	if err := CheckExemptGoods(ExemptGoods{HSNPrefix: "07", Source: "x list"}); err == nil {
		t.Error("a 2-digit prefix would match too much")
	}
	if err := CheckExemptGoods(ExemptGoods{HSNPrefix: "2306", Description: "deoiled cake", Source: "a source"}); err == nil {
		t.Error("de-oiled cake cannot go on the list")
	}
	if err := CheckExemptGoods(ExemptGoods{HSNPrefix: "0709", Description: "veg"}); err == nil {
		t.Error("an entry with no source is refused")
	}
}

func TestExemptLineCarryingGSTIsQuestioned(t *testing.T) {
	c := base("60000", "5")
	c.Items[0].HSN = "07099000"
	ex := []ExemptGoods{{HSNPrefix: "0709", Description: "veg", Source: "test entry"}}
	if r := prep(c, nil, ex); len(r.Warnings) == 0 || !strings.Contains(r.Warnings[0], "carries GST") {
		t.Fatalf("warnings: %v", r.Warnings)
	}
}

func TestNonMotorised(t *testing.T) {
	c := base("90000", "18")
	c.Mode, c.DistanceKm, c.VehicleNo = "nonmotorised", 0, ""
	r := prep(c, nil, nil)
	if !r.Ready || r.Verdict.Code != "exempt" || r.Verdict.Rule != "Rule 138(14)(b)" {
		t.Fatalf("%v %+v", r.Errors, r.Verdict)
	}
}

func TestDocumentAgeAndFutureDate(t *testing.T) {
	c := base("60000", "18")
	c.DocDate = "2026-07-02" // 180 days before 29 Dec 2026
	if r := prep(c, nil, nil); !r.Ready {
		t.Fatalf("180 days old is still accepted: %v", r.Errors)
	}
	c.DocDate = "2026-07-01" // 181 days
	if r := prep(c, nil, nil); r.Ready || !strings.Contains(strings.Join(r.Errors, " "), "181 days old") {
		t.Fatalf("181 days: %v", r.Errors)
	}
	c.DocDate = "2026-12-30"
	if r := prep(c, nil, nil); r.Ready {
		t.Fatal("a future document date was accepted")
	}
}

func TestBadInputsStopTheRequest(t *testing.T) {
	c := base("60000", "18")
	c.From.GSTIN = gstKA[:14] + "Q"
	if gstKA[14] == 'Q' {
		c.From.GSTIN = gstKA[:14] + "R"
	}
	c.To.PIN = "06003"
	c.DocType = "CHL"
	r := prep(c, nil, nil)
	if r.Ready || len(r.Errors) < 3 {
		t.Fatalf("errors: %v", r.Errors)
	}
	if _, ok := BuildGenRequest(c, r); ok {
		t.Fatal("a request was built from a consignment with errors")
	}
}

func TestPartAOnlyWarning(t *testing.T) {
	c := base("60000", "18")
	c.VehicleNo = ""
	r := prep(c, nil, nil)
	if !r.Ready || !r.PartAOnly || r.Days != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestValidityPreview(t *testing.T) {
	r := prep(base("60000", "18"), nil, nil)
	want := time.Date(2026, 12, 31, 23, 59, 59, 0, IST)
	if r.Days != 2 || !r.ValidUntil.Equal(want) {
		t.Fatalf("346 km from 29 Dec 10:00: %d days to %s", r.Days, FormatIST(r.ValidUntil))
	}
}

func TestRequestBody(t *testing.T) {
	c := base("47619.06", "5")
	r := prep(c, nil, nil)
	g, ok := BuildGenRequest(c, r)
	if !ok {
		t.Fatal(r.Errors)
	}
	raw, _ := json.Marshal(g)
	s := string(raw)
	for _, want := range []string{`"docDate":"28/12/2026"`, `"fromStateCode":29`, `"toStateCode":33`, `"igstValue":2380.95`,
		`"totInvValue":50000.01`, `"vehicleNo":"KA01AB1234"`, `"transMode":"1"`, `"transDistance":"346"`, `"igstRate":5`, `"cgstRate":0`, `"hsnCode":7323`} {
		if !strings.Contains(s, want) {
			t.Errorf("request lacks %s:\n%s", want, s)
		}
	}
}

// Review MSME-467: choosing the sub-supply type "Job work" is itself saying
// the goods go to a job worker; the proviso must apply without a second tick.
func TestJobWorkSubTypeNeedsABillAtAnyValue(t *testing.T) {
	c := base("20,000", "0")
	c.SubSupplyType, c.DocType = 4, "CHL"
	if v := prep(c, nil, nil).Verdict; v.Code != "needed" || !strings.Contains(v.Text, "job worker") {
		t.Fatalf("inter-State job work below the limit: %+v", v)
	}
	c.To = Party{GSTIN: gstKA2, Name: "Job worker", Place: "Mysuru", PIN: "570001"}
	if v := prep(c, nil, nil).Verdict; v.Code != "not-needed" {
		t.Fatalf("intra-State job work below the limit is judged by value: %+v", v)
	}
}

// Review MSME-467: a distance no route in India has must be refused, not
// turned into a validity date the interface cannot even show.
func TestDistanceBeyondIndiaIsRefused(t *testing.T) {
	c := base("60000", "18")
	c.DistanceKm = 999999999
	r := prep(c, nil, nil)
	if r.Ready || r.Days != 0 || !strings.Contains(strings.Join(r.Errors, " "), "km") {
		t.Fatalf("huge distance: ready=%v days=%d %v", r.Ready, r.Days, r.Errors)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatalf("the result cannot be sent to the page: %v", err)
	}
}
