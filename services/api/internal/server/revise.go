package server

import (
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"

	"hisab/internal/db"
	"hisab/internal/inr"
	"hisab/internal/tax"
)

// reviseInvoice edits an issued bill that still has money due, keeping its number (paid add-on, admin switches it per shop).
// Bills with an old-gold exchange can't be edited: their purchase voucher is a separate numbered document.
func (s *Server) reviseInvoice(w http.ResponseWriter, r *http.Request) {
	b, se := bizFrom(r), sessionFrom(r)
	if !b.BillEditEnabled {
		apiError(w, 403, "feature_not_enabled", "Bill editing is not enabled for your shop", nil)
		return
	}
	var body invoiceBody
	if !decode(w, r, &body) {
		return
	}
	if body.Expected == nil {
		fail(w, r, unprocessable(map[string]string{"expected_grand_total_paise": "required"}, ""))
		return
	}
	var inv db.Invoice
	err := pgx.BeginFunc(r.Context(), s.Pool, func(tx pgx.Tx) error {
		ctx, q := r.Context(), s.Q.WithTx(tx)
		if _, err := tx.Exec(ctx, "SELECT set_config('hisab.bill_edit', 'on', true)"); err != nil {
			return err
		}
		cur, err := q.LockInvoice(ctx, db.LockInvoiceParams{ID: r.PathValue("id"), BusinessID: b.ID})
		if err != nil {
			return err
		}
		if cur.Status != "issued" {
			return &httpErr{status: 409, code: "not_issued", msg: "Only issued bills can be edited this way"}
		}
		if _, err := q.VoucherForInvoice(ctx, db.VoucherForInvoiceParams{BusinessID: b.ID, InvoiceID: &cur.ID}); err == nil {
			return &httpErr{status: 409, code: "has_old_gold", msg: "Bills with an old gold exchange can't be edited; cancel and make a new bill"}
		} else if !notFound(err) {
			return err
		}
		paid, err := q.PaidForInvoice(ctx, db.PaidForInvoiceParams{BusinessID: b.ID, InvoiceID: &cur.ID})
		if err != nil {
			return err
		}
		if paid >= cur.NetPayablePaise {
			return &httpErr{status: 409, code: "not_due", msg: "This bill is fully paid and can't be edited"}
		}
		st, err := s.loadSettings(ctx, q, b.ID)
		if err != nil {
			return err
		}
		// Give back this bill's deposited metal before checking the new draw.
		if err := q.CancelBillMetalEntries(ctx, db.CancelBillMetalEntriesParams{BusinessID: b.ID, InvoiceID: &cur.ID, CancelReason: ptr("bill edited"), CancelledBy: &se.UserID}); err != nil {
			return err
		}
		p, err := s.prepare(ctx, q, b, st.BusinessSetting, body.Input)
		if err != nil {
			return err
		}
		f := map[string]string{}
		if p.in.DocType != cur.DocType {
			f["doc_type"] = "can't change the bill type of an issued bill"
		}
		if int16(p.fy) != cur.Fy {
			f["invoice_date"] = "must stay in the same financial year as the bill number"
		}
		if p.out.OldGold != nil {
			f["old_gold"] = "old gold can't be added while editing an issued bill"
		}
		if len(f) > 0 {
			msg := ""
			for _, v := range f {
				msg = "Editing an issued bill: " + v
			}
			return unprocessable(f, msg)
		}
		if rule46Missing(p.in, p.res) {
			return unprocessable(map[string]string{"buyer.address": "required for ₹50,000+ to an unregistered buyer", "buyer.state_code": "required"},
				"Add the buyer's name, address and state (Rule 46)")
		}
		if p.out.GrandTotalPaise != *body.Expected {
			return &httpErr{status: 409, code: "totals_mismatch", msg: "Totals changed; please review and try again", extra: map[string]any{"computed": p.out}}
		}
		if p.out.NetPayablePaise < paid {
			return &httpErr{status: 409, code: "below_paid", msg: "The new total is less than what the customer has already paid (" + inr.Format(paid) + ")"}
		}
		if err := drawMetal(ctx, q, b, p, cur.ID, se.UserID); err != nil {
			return err
		}
		snap, err := s.buildSnapshot(ctx, b, st.BusinessSetting, p, deref(cur.InvoiceNo), "")
		if err != nil {
			return err
		}
		snapRaw, _ := json.Marshal(snap)
		inRaw, _ := json.Marshal(p.in)
		c := p.out
		if inv, err = q.ReviseInvoice(ctx, db.ReviseInvoiceParams{ID: cur.ID, BusinessID: b.ID, InvoiceDate: p.date, PartyID: p.in.PartyID,
			BuyerName: p.in.Buyer.Name, BuyerGstin: p.in.Buyer.GSTIN, Input: inRaw, Snapshot: snapRaw, EngineVersion: ptr(int16(tax.EngineVersion)),
			PlaceOfSupply: &c.PlaceOfSupply, SupplyType: &c.SupplyType, TaxablePaise: c.TaxablePaise, CgstPaise: c.CGSTPaise, SgstPaise: c.SGSTPaise,
			IgstPaise: c.IGSTPaise, TcsRate: int32(deref64(p.in.TCSRate)), TcsPaise: c.TCSPaise, RoundOffPaise: c.RoundOffPaise,
			GrandTotalPaise: c.GrandTotalPaise, OldGoldPaise: 0, NetPayablePaise: c.NetPayablePaise}); err != nil {
			return err
		}
		return docAudit(ctx, q, r, b.ID, "invoice.revised", "invoice", cur.ID, map[string]any{"invoice_no": cur.InvoiceNo,
			"from_total_paise": cur.GrandTotalPaise, "to_total_paise": c.GrandTotalPaise, "before": map[string]any{"input": cur.Input, "snapshot": cur.Snapshot}})
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"invoice": inv})
}
