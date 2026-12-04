package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hisab/internal/db"
	"hisab/internal/tax"
)

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ── purchase bills: a supplier's GST invoice (bullion, ready jewellery), recorded as-is ──

type purchaseLineIn struct {
	Description   string  `json:"description"`
	HSN           string  `json:"hsn"`
	Purity        *string `json:"purity"`
	GrossWeightMg int64   `json:"gross_weight_mg"`
	NetWeightMg   int64   `json:"net_weight_mg"`
	RatePaise     int64   `json:"rate_paise"`
	TaxablePaise  int64   `json:"taxable_paise"` // 0 = net weight × rate
	GSTRate       int64   `json:"gst_rate"`
}

type purchaseBody struct {
	PartyID        string           `json:"party_id"`
	SupplierBillNo string           `json:"supplier_bill_no"`
	BillDate       string           `json:"bill_date"`
	Lines          []purchaseLineIn `json:"lines"`
	RoundOffPaise  int64            `json:"round_off_paise"`
	Settlement     string           `json:"settlement"`
	PaidMode       *string          `json:"paid_mode"`
	Note           *string          `json:"note"`
}

type purchaseOut struct {
	SupplyType    string  `json:"supply_type"`
	Registered    bool    `json:"registered"`
	LineTaxable   []int64 `json:"line_taxable_paise"`
	NetWeightMg   int64   `json:"net_weight_mg"`
	TaxablePaise  int64   `json:"taxable_paise"`
	CGSTPaise     int64   `json:"cgst_paise"`
	SGSTPaise     int64   `json:"sgst_paise"`
	IGSTPaise     int64   `json:"igst_paise"`
	RoundOffPaise int64   `json:"round_off_paise"`
	TotalPaise    int64   `json:"total_paise"`
}

// preparePurchase validates lines and the supplier, then totals the bill with the tax engine.
func (s *Server) preparePurchase(ctx context.Context, q *db.Queries, b *db.Business, in *purchaseBody) (db.Party, purchaseOut, error) {
	f := map[string]string{}
	var out purchaseOut
	var tl []tax.PurchaseLine
	for i := range in.Lines {
		l, k := &in.Lines[i], fmt.Sprintf("lines[%d].", i)
		if l.Description = strings.TrimSpace(l.Description); l.Description == "" {
			l.Description = "Gold bullion"
		}
		l.HSN, l.Purity = strings.TrimSpace(l.HSN), clean(l.Purity)
		if l.HSN != "" && !hsnRe.MatchString(l.HSN) {
			f[k+"hsn"] = "4, 6 or 8 digits"
		}
		if l.NetWeightMg < 0 || l.GrossWeightMg < 0 || l.RatePaise < 0 || l.TaxablePaise < 0 {
			f[k+"net_weight_mg"] = "can't be negative"
		}
		if l.TaxablePaise == 0 && (l.NetWeightMg == 0 || l.RatePaise == 0) {
			f[k+"taxable_paise"] = "enter the amount, or weight and rate"
		}
		if l.GSTRate < 0 || l.GSTRate > 28000 {
			f[k+"gst_rate"] = "invalid GST rate"
		}
		out.NetWeightMg += l.NetWeightMg
		tl = append(tl, tax.PurchaseLine{HSN: l.HSN, GSTRate: l.GSTRate, NetMg: l.NetWeightMg, RatePaise: l.RatePaise, Taxable: l.TaxablePaise})
	}
	if len(in.Lines) == 0 {
		f["lines"] = "add at least one line"
	}
	if in.RoundOffPaise < -99 || in.RoundOffPaise > 99 {
		f["round_off_paise"] = "must be under ₹1"
	}
	var party db.Party
	if !uuidRe.MatchString(in.PartyID) {
		f["party_id"] = "choose the supplier"
	} else if p, err := q.GetParty(ctx, db.GetPartyParams{ID: in.PartyID, BusinessID: b.ID}); notFound(err) {
		f["party_id"] = "choose the supplier"
	} else if err != nil {
		return party, out, err
	} else {
		party = p
	}
	if len(f) > 0 {
		return party, out, unprocessable(f, "")
	}
	out.Registered = party.Gstin != nil
	intra := !out.Registered || b.StateCode == nil || (*party.Gstin)[:2] == *b.StateCode
	out.SupplyType = "inter"
	if intra {
		out.SupplyType = "intra"
	}
	r, err := tax.Purchase(tl, intra, !out.Registered, in.RoundOffPaise)
	if err != nil {
		return party, out, unprocessable(map[string]string{"lines": err.Error()}, "")
	}
	for _, l := range r.Lines {
		out.LineTaxable = append(out.LineTaxable, l.Taxable)
	}
	out.TaxablePaise, out.CGSTPaise, out.SGSTPaise, out.IGSTPaise = r.Taxable, r.CGST, r.SGST, r.IGST
	out.RoundOffPaise, out.TotalPaise = r.RoundOff, r.GrandTotal
	return party, out, nil
}

func (s *Server) computePurchase(w http.ResponseWriter, r *http.Request) {
	var in purchaseBody
	if !decode(w, r, &in) {
		return
	}
	_, out, err := s.preparePurchase(r.Context(), s.Q, bizFrom(r), &in)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) createPurchase(w http.ResponseWriter, r *http.Request) {
	var in purchaseBody
	if !decode(w, r, &in) {
		return
	}
	b, se := bizFrom(r), sessionFrom(r)
	f := map[string]string{}
	if in.SupplierBillNo = strings.TrimSpace(in.SupplierBillNo); in.SupplierBillNo == "" || len([]rune(in.SupplierBillNo)) > 30 {
		f["supplier_bill_no"] = "enter the supplier's bill number (up to 30 characters)"
	}
	if in.BillDate == "" {
		in.BillDate = todayIST()
	}
	date, ok := parseDate(in.BillDate)
	if !ok {
		f["bill_date"] = "use YYYY-MM-DD"
	}
	in.PaidMode, in.Note = clean(in.PaidMode), clean(in.Note)
	switch in.Settlement {
	case "paid":
		if in.PaidMode == nil || !slices.Contains([]string{"cash", "upi", "bank", "cheque"}, *in.PaidMode) {
			f["paid_mode"] = "choose cash, UPI, bank or cheque"
		}
	case "on_account":
		in.PaidMode = nil
	default:
		f["settlement"] = "paid or on_account"
	}
	if len(f) > 0 {
		fail(w, r, unprocessable(f, ""))
		return
	}
	var bill db.PurchaseBill
	err := pgx.BeginFunc(r.Context(), s.Pool, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		party, out, err := s.preparePurchase(r.Context(), q, b, &in)
		if err != nil {
			return err
		}
		lines, _ := json.Marshal(in.Lines)
		bill, err = q.CreatePurchaseBill(r.Context(), db.CreatePurchaseBillParams{BusinessID: b.ID, PartyID: party.ID, SupplierName: party.Name,
			SupplierGstin: party.Gstin, SupplierBillNo: in.SupplierBillNo, BillDate: date, SupplyType: out.SupplyType, Lines: lines,
			NetWeightMg: out.NetWeightMg, TaxablePaise: out.TaxablePaise, CgstPaise: out.CGSTPaise, SgstPaise: out.SGSTPaise, IgstPaise: out.IGSTPaise,
			RoundOffPaise: out.RoundOffPaise, TotalPaise: out.TotalPaise, Settlement: in.Settlement, PaidMode: in.PaidMode, Note: in.Note, CreatedBy: &se.UserID})
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.ConstraintName == "purchase_bills_supplier_no_uq" {
			return &httpErr{status: 409, code: "duplicate_bill", msg: "This supplier bill (" + in.SupplierBillNo + ") is already recorded"}
		} else if err != nil {
			return err
		}
		return docAudit(r.Context(), q, r, b.ID, "purchase.recorded", "purchase_bill", bill.ID,
			map[string]any{"supplier_bill_no": in.SupplierBillNo, "total_paise": out.TotalPaise})
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	warnings := []warning{}
	if in.PaidMode != nil && *in.PaidMode == "cash" && bill.TotalPaise > 1000000 {
		warnings = append(warnings, warning{"cash_out_10k", "Cash payments above ₹10,000 to one person in a day aren't allowed as a business expense under income-tax rules; pay by bank"})
	}
	if bill.SupplierGstin == nil {
		warnings = append(warnings, warning{"unregistered_supplier", "Supplier has no GSTIN on file, so no GST was added and this bill gives no input tax credit"})
	}
	writeJSON(w, 201, map[string]any{"purchase": bill, "warnings": warnings})
}

func (s *Server) listPurchases(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	p := db.ListPurchaseBillsParams{BusinessID: bizFrom(r).ID, PartyID: clean(ptr(v.Get("party_id")))}
	p.From, _ = parseDate(v.Get("from"))
	p.To, _ = parseDate(v.Get("to"))
	if c := v.Get("cursor"); c != "" {
		d, id, _ := strings.Cut(c, "|")
		p.AfterDate, _ = parseDate(d)
		p.AfterID = &id
	}
	rows, err := s.Q.ListPurchaseBills(r.Context(), p)
	if err != nil {
		fail(w, r, err)
		return
	}
	var next *string
	if len(rows) == 50 {
		l := rows[len(rows)-1]
		next = ptr(dateStr(l.BillDate) + "|" + l.ID)
	}
	writeJSON(w, 200, map[string]any{"items": nonNil(rows), "next_cursor": next})
}

func (s *Server) getPurchase(w http.ResponseWriter, r *http.Request) {
	bill, err := s.Q.GetPurchaseBill(r.Context(), db.GetPurchaseBillParams{ID: r.PathValue("id"), BusinessID: bizFrom(r).ID})
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"purchase": bill})
}

func (s *Server) cancelPurchase(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Reason string `json:"reason"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Reason = strings.TrimSpace(body.Reason); body.Reason == "" {
		fail(w, r, unprocessable(map[string]string{"reason": "required"}, ""))
		return
	}
	b, se := bizFrom(r), sessionFrom(r)
	var bill db.PurchaseBill
	err := pgx.BeginFunc(r.Context(), s.Pool, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		var err error
		bill, err = q.CancelPurchaseBill(r.Context(), db.CancelPurchaseBillParams{ID: r.PathValue("id"), BusinessID: b.ID, CancelReason: &body.Reason, CancelledBy: &se.UserID})
		if notFound(err) {
			if _, err := q.GetPurchaseBill(r.Context(), db.GetPurchaseBillParams{ID: r.PathValue("id"), BusinessID: b.ID}); err != nil {
				return err
			}
			return &httpErr{status: 409, code: "not_issued", msg: "Already cancelled"}
		} else if err != nil {
			return err
		}
		return docAudit(r.Context(), q, r, b.ID, "purchase.cancelled", "purchase_bill", bill.ID, map[string]any{"supplier_bill_no": bill.SupplierBillNo, "reason": body.Reason})
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"purchase": bill})
}

// ── reports ──

func (s *Server) purchaseRegister(w http.ResponseWriter, r *http.Request) {
	from, to, ok := period(r)
	if !ok {
		badPeriod(w, r)
		return
	}
	items, err := s.Q.PurchaseRegister(r.Context(), db.PurchaseRegisterParams{BusinessID: bizFrom(r).ID, DateFrom: from, DateTo: to})
	if err != nil {
		fail(w, r, err)
		return
	}
	rows := [][]string{}
	for _, i := range items {
		rows = append(rows, []string{dateStr(i.BillDate), i.SupplierBillNo, i.Status, i.SupplierName, deref(i.SupplierGstin), i.SupplyType,
			grams(i.NetWeightMg), rupees(i.TaxablePaise), rupees(i.CgstPaise), rupees(i.SgstPaise), rupees(i.IgstPaise),
			rupees(i.RoundOffPaise), rupees(i.TotalPaise)})
	}
	report(w, r, "purchase-register", nonNil(items), []string{"Date", "Supplier bill no", "Status", "Supplier", "GSTIN", "Supply",
		"Net wt (g)", "Taxable", "CGST", "SGST", "IGST", "Round off", "Total"}, rows)
}

func (s *Server) inputGST(w http.ResponseWriter, r *http.Request) {
	from, to, ok := period(r)
	if !ok {
		badPeriod(w, r)
		return
	}
	items, err := s.Q.InputGSTSummary(r.Context(), db.InputGSTSummaryParams{BusinessID: bizFrom(r).ID, DateFrom: from, DateTo: to})
	if err != nil {
		fail(w, r, err)
		return
	}
	rows := [][]string{}
	for _, i := range items {
		rows = append(rows, []string{i.Month, i.SupplyType, fmt.Sprint(i.Bills), rupees(i.TaxablePaise), rupees(i.CgstPaise),
			rupees(i.SgstPaise), rupees(i.IgstPaise), rupees(i.CgstPaise + i.SgstPaise + i.IgstPaise)})
	}
	report(w, r, "input-gst", nonNil(items), []string{"Month", "Supply", "Bills", "Taxable", "CGST", "SGST", "IGST", "Total ITC"}, rows)
}
