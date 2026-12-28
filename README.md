# E-way Bill Generator & Validity/Extension Tracker

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)**: free, open-source software for micro and small businesses in India and the Philippines.

Explainer: https://sreenivas-sadhu-prabhakara.github.io/e-way-bill-generator-validity-extension/

## What it does

One Go binary with a local web interface:

- **Prepare a bill.** It checks one consignment: GSTIN check character and State code, PIN, HSN, document type and date. It works out IGST or CGST+SGST per line, rounded half up to the paisa, and the Rule 138(1) consignment value, and says whether an e-way bill is needed, always naming the rule. A ready consignment gets the body of the NIC "generate e-way bill" request.
- **Record the bill** the portal generated: the number (kept as text, 12 or 14 digits), the generation time, and the portal's "valid upto". Bills and events (Part B, extension, delivered, cancelled) are append-only. A mistake is voided with a reason and stays visible.
- **Validity board.** For every bill it shows expiry (midnight IST), the extension window, the 24-hour cancellation limit, the 15-day Part A limit and the 360-day life limit. It sorts by urgency and says what to do. Reminders come on screen, refreshed every minute, and as an `.ics` calendar file to import on your phone.

## Who it's for

Small traders, manufacturers and transporters in India who make e-way bills one at a time. For a sheet of invoices at once, use the sibling [E-Way Bill Bulk Generator & Expiry Guard](https://sreenivas-sadhu-prabhakara.github.io/e-way-bill-bulk-generator-expiry/) (MSME-147).

## The rules it implements

Every figure lives in `internal/ewb/params.go`. Each is shown with its source in **Settings & rules** and is editable there. The tool gives **no request body until the operator confirms the figures**, and changing any figure withdraws that confirmation. The clock figures are copied into each bill when it is recorded, so a later settings change cannot move the expiry of a bill already on the road.

| Rule | What the tool does | Default | Source (read on) |
|---|---|---|---|
| CGST Rule 138(1) and Explanation | Needed when the consignment value, with tax and cess and without exempt lines on a mixed invoice, is *above* the limit | Rs 50,000 | [CBIC rule text](https://taxinformation.cbic.gov.in/content/html/tax_repository/gst/rules/cgst_rules/active/chapter16/rule138_v1.00.html) (29 Dec 2026) |
| Rule 138(1) provisos | Inter-State job work, and inter-State handicraft by a person exempt from registration, need a bill at any value | — | law check of 22 Dec 2026 (confirmed by a second agent) |
| State GST rules | A State's own limit for movement inside it, entered by the operator with its source; none built in | none | law check of 22 Dec 2026 |
| Rule 138(10) table | 1 day per 200 km or part; 1 day per 20 km for over-dimensional cargo or a ship leg | 200 / 20 km | CBIC rule text (29 Dec 2026) |
| Rule 138(10), Explanation 1 | A day ends at midnight of the following day, in IST, whatever the computer's time zone | fixed | CBIC rule text (29 Dec 2026) |
| Rule 138(10), third proviso + portal | Extension window from 8 h before to 8 h after expiry. The rule says "within eight hours from the time of its expiry"; the 8 h before is portal practice | 8 h / 8 h | CBIC rule text; [calcguru](https://calcguru.in/eway-bill-validity-extension-detention-section-129/) (law check 22 Dec 2026) |
| Rule 138(9) | Cancellation within 24 h of generation; a Part A-only number is valid 15 days for adding Part B | 24 h / 15 days | CBIC rule text (29 Dec 2026) |
| Portal limits from 2025 | Refuses documents older than 180 days; no extension past 360 days from generation | 180 / 360 days | [busy.in](https://busy.in/business-updates/e-way-bill-changes-2026-gstn-puts-august-updates-on-hold/) (law check 22 Dec 2026) |
| Rule 138(14)(b) | Non-motorised conveyance: no bill | — | CBIC rule text (29 Dec 2026) |
| Rule 138(14)(e) | Goods matching the operator's own exempt-goods list (HSN prefix, with source) need no bill; de-oiled cake never matches. The list ships **empty**. The CBIC text still names Notification 2/2017-CT(Rate); 10/2025 reportedly replaced it, which is not officially confirmed here | empty | CBIC rule text; law check of 22 Dec 2026 (marked "unclear") |
| Ship-to GSTIN (GSTN advisory, June 2026) | Optional field only; the compulsory change is reported on hold | optional | law check of 22 Dec 2026 |
| E-way bill number length | 12 or 14 digits accepted on any date, stored as text | 12 / 14 | [taxgst.in](https://taxgst.in/e-way-bill-number-change-january-2027/) (one agent only) |
| NIC master codes | Sub-supply types, allowed document types, transport modes 1 to 4 | — | [gstzen.in table](https://gstzen.in/a/supply-type-document-type-mapping-with-master-codes-for-eway-bill.html) (29 Dec 2026, third-party) |
| Reminder lead | Remind 4 h before the extension window opens | 4 h | this tool's own default |

## Install and run

Go 1.25+, standard library only.

```sh
go build -o ewb .
./ewb                                   # http://127.0.0.1:8080/
./ewb -addr 127.0.0.1:8467 -data ~/ewb-data.json
go test ./...
```

Layout: `main.go` (flags), `server.go` (JSON API + embedded `web/`), `store.go` (one JSON file, atomic write; an empty, cut-off or unreadable file is refused, never opened as empty), `internal/ewb/` (all rules, pure and tested), `docs/` (Pages explainer).

**Who can read your data:** the data file (`-data`) holds GSTINs, bill numbers, places and vehicle numbers. It is written with owner-only permissions (0600), so only your own user account (and an administrator) can read it. The server listens on loopback only. It refuses writes that are not JSON or that come from another site in the same browser. Nothing is sent anywhere.

## Scope and accuracy

- **No NIC connection.** The catalog entry asked for generation "via the NIC API". Direct API access needs GSP or API registration, whitelisted IPs and credentials, and Open MSME tools make no outbound calls. So the tool prepares the request body, and you, your GSP's client or the portal generate the bill. Nothing is shown as generated until you type in the number the portal returned.
- **The request layout is this tool's working layout** (`internal/ewb/payload.go`, the only place it lives). It follows the field names GSPs document for the NIC "generate" API. The official schema at docs.ewaybillgst.gov.in refused the connection (HTTP 403), so it was not checked. Check every field before submitting.
- **Extensions:** the tool records an extension only with the portal's new "valid upto". It shows a rough by-the-rule figure for comparison but never uses it. If the portal's figure on a new bill differs from the tool's own arithmetic, the earlier of the two drives the reminders and the bill is flagged.
- **Validity starts at generation with Part B** (Rule 138(10), Explanation 1). For a Part A-only number the tool starts the clock when you record Part B. That is how the portal is understood to work; it is not stated in the rule.
- **Not handled:** bill-to/ship-to transaction types, specific (per-unit) cess, the metro rail mode added on 1 November 2026 (its code was not found), the Rule 138(3) 50 km Part B relaxation, Rule 138(14) clauses other than (b) and (e), consolidated bills, multi-vehicle movement, rejection by the recipient, penalties. Distances are as you type them; there is no map. A distance over 5,000 km is refused as a typo (this tool's sanity bound, not a rule: no route inside India is that long).
- **Reminders** appear only while the page is open, or in your phone's calendar if you import the `.ics` file. That file is a snapshot: download it again after recording an extension.
- Not legal advice. The notified rule wins over any default here.

## Licence

MIT, see [LICENSE](LICENSE).
