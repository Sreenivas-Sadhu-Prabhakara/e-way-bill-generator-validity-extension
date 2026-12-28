package ewb

import (
	"encoding/json"
	"strconv"
	"strings"
)

// This file is the only place the request layout lives.
//
// It is THIS TOOL'S WORKING LAYOUT of the body of the NIC e-way bill system's
// "generate e-way bill" API request. The field names follow the NIC API as
// documented by GSPs and used by the sibling Open MSME tool MSME-147; the
// official schema at docs.ewaybillgst.gov.in could not be opened when this
// was written. Check every field against the current NIC schema, or your
// GSP's, before you submit it. The tool never submits it: you, your GSP's
// client, or the portal does, with your credentials.

// GenItem is one line of itemList.
type GenItem struct {
	ProductName   string      `json:"productName"`
	HsnCode       json.Number `json:"hsnCode"`
	Quantity      json.Number `json:"quantity"`
	QtyUnit       string      `json:"qtyUnit"`
	CgstRate      json.Number `json:"cgstRate"`
	SgstRate      json.Number `json:"sgstRate"`
	IgstRate      json.Number `json:"igstRate"`
	CessRate      json.Number `json:"cessRate"`
	TaxableAmount json.Number `json:"taxableAmount"`
}

// GenRequest is the body of a generate request.
type GenRequest struct {
	SupplyType       string      `json:"supplyType"`
	SubSupplyType    string      `json:"subSupplyType"`
	SubSupplyDesc    string      `json:"subSupplyDesc"`
	DocType          string      `json:"docType"`
	DocNo            string      `json:"docNo"`
	DocDate          string      `json:"docDate"`
	FromGstin        string      `json:"fromGstin"`
	FromTrdName      string      `json:"fromTrdName"`
	FromAddr1        string      `json:"fromAddr1"`
	FromPlace        string      `json:"fromPlace"`
	FromPincode      json.Number `json:"fromPincode"`
	ActFromStateCode int         `json:"actFromStateCode"`
	FromStateCode    int         `json:"fromStateCode"`
	ToGstin          string      `json:"toGstin"`
	ToTrdName        string      `json:"toTrdName"`
	ToAddr1          string      `json:"toAddr1"`
	ToPlace          string      `json:"toPlace"`
	ToPincode        json.Number `json:"toPincode"`
	ActToStateCode   int         `json:"actToStateCode"`
	ToStateCode      int         `json:"toStateCode"`
	TransactionType  int         `json:"transactionType"`
	OtherValue       json.Number `json:"otherValue"`
	TotalValue       json.Number `json:"totalValue"`
	CgstValue        json.Number `json:"cgstValue"`
	SgstValue        json.Number `json:"sgstValue"`
	IgstValue        json.Number `json:"igstValue"`
	CessValue        json.Number `json:"cessValue"`
	TotInvValue      json.Number `json:"totInvValue"`
	TransporterID    string      `json:"transporterId"`
	TransporterName  string      `json:"transporterName"`
	TransDocNo       string      `json:"transDocNo"`
	TransMode        string      `json:"transMode"`
	TransDistance    string      `json:"transDistance"`
	TransDocDate     string      `json:"transDocDate"`
	VehicleNo        string      `json:"vehicleNo"`
	VehicleType      string      `json:"vehicleType"`
	ItemList         []GenItem   `json:"itemList"`
}

// portalDate turns YYYY-MM-DD into the DD/MM/YYYY the NIC system uses.
func portalDate(raw string) string {
	t, err := ParseDay(raw)
	if err != nil {
		return ""
	}
	return t.Format("02/01/2006")
}

func number(s, fallback string) json.Number {
	if s = strings.TrimSpace(s); s == "" {
		return json.Number(fallback)
	}
	return json.Number(s)
}

// BuildGenRequest shapes a consignment that Prepare found ready into a
// request body. It returns false when the result is not ready, so a body is
// never built from a consignment with errors.
func BuildGenRequest(c Consignment, r Result) (GenRequest, bool) {
	if !r.Ready {
		return GenRequest{}, false
	}
	t := r.Totals
	g := GenRequest{
		SupplyType: c.SupplyType, SubSupplyType: strconv.Itoa(c.SubSupplyType), SubSupplyDesc: strings.TrimSpace(c.SubSupplyDesc),
		DocType: c.DocType, DocNo: strings.TrimSpace(c.DocNo), DocDate: portalDate(c.DocDate),
		FromGstin: NormaliseID(c.From.GSTIN), FromTrdName: c.From.Name, FromAddr1: c.From.Addr, FromPlace: c.From.Place,
		FromPincode: number(c.From.PIN, "999999"), ActFromStateCode: r.FromState, FromStateCode: r.FromState,
		ToGstin: NormaliseID(c.To.GSTIN), ToTrdName: c.To.Name, ToAddr1: c.To.Addr, ToPlace: c.To.Place,
		ToPincode: number(c.To.PIN, "999999"), ActToStateCode: r.ToState, ToStateCode: r.ToState,
		TransactionType: 1, // regular: bill-to and ship-to are the same party
		OtherValue:      json.Number(t.Other.Plain()), TotalValue: json.Number(t.Taxable.Plain()),
		CgstValue: json.Number(t.CGST.Plain()), SgstValue: json.Number(t.SGST.Plain()), IgstValue: json.Number(t.IGST.Plain()),
		CessValue: json.Number(t.Cess.Plain()), TotInvValue: json.Number(t.Invoice.Plain()),
		TransporterID: NormaliseID(c.TransporterID), TransporterName: c.TransporterName,
		TransDocNo: c.TransDocNo, TransMode: Modes[c.Mode], TransDistance: strconv.Itoa(c.DistanceKm),
		TransDocDate: portalDate(c.TransDocDate), VehicleNo: NormaliseID(c.VehicleNo),
		ItemList: []GenItem{},
	}
	if g.TransMode == "1" && g.VehicleNo != "" {
		g.VehicleType = "R"
		if c.ODC {
			g.VehicleType = "O"
		}
	}
	for i, l := range r.Lines {
		it := GenItem{ProductName: l.Product, HsnCode: json.Number(l.HSN), Quantity: number(c.Items[i].Qty, "0"),
			QtyUnit: strings.ToUpper(strings.TrimSpace(c.Items[i].Unit)), CgstRate: "0", SgstRate: "0", IgstRate: "0",
			CessRate: json.Number(l.Cess.String()), TaxableAmount: json.Number(l.Taxable.Plain())}
		if r.Intra {
			half := json.Number((l.Rate / 2).String())
			it.CgstRate, it.SgstRate = half, half
		} else {
			it.IgstRate = json.Number(l.Rate.String())
		}
		g.ItemList = append(g.ItemList, it)
	}
	return g, true
}
