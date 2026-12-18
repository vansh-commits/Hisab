package server

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"hisab/internal/db"
	"hisab/internal/pdf"
	"hisab/internal/tax"
)

// ── Customer metal account: metal held in a customer's name, in pure mg (docs/schema.md) ──

var metals = []string{"gold", "silver", "other"}

const metalPrefix = "MR/"

// metalOn gates the paid add-on; the admin switches it on per shop.
func metalOn(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !bizFrom(r).MetalDepositsEnabled {
			apiError(w, 403, "feature_not_enabled", "Metal deposits are not enabled for your shop", nil)
			return
		}
		fn(w, r)
	}
}

func balanceMap(ctx context.Context, q *db.Queries, bizID, partyID string) (map[string]int64, error) {
	rows, err := q.MetalBalances(ctx, db.MetalBalancesParams{BusinessID: bizID, PartyID: partyID})
	m := map[string]int64{}
	for _, r := range rows {
		m[r.Metal] = r.PureMg
	}
	return m, err
}

// metalShort says which metal the customer doesn't have enough of ("" if all fine).
func metalShort(ctx context.Context, q *db.Queries, bizID, partyID string, need map[string]int64) (string, error) {
	bal, err := balanceMap(ctx, q, bizID, partyID)
	if err != nil {
		return "", err
	}
	for _, m := range metals {
		if need[m] > bal[m] {
			return fmt.Sprintf("Customer has %s g pure %s, this needs %s g", grams(bal[m]), m, grams(need[m])), nil
		}
	}
	return "", nil
}

// drawMetal records a bill's use of deposited metal; the caller holds the transaction.
func drawMetal(ctx context.Context, q *db.Queries, b *db.Business, p prepared, invID, userID string) error {
	if p.metal == nil {
		return nil
	}
	party := *p.in.PartyID
	if _, err := q.LockPartyForMetal(ctx, db.LockPartyForMetalParams{ID: party, BusinessID: b.ID}); err != nil {
		return err
	}
	if short, err := metalShort(ctx, q, b.ID, party, p.metal); err != nil {
		return err
	} else if short != "" {
		return &httpErr{status: 409, code: "insufficient_metal", msg: short}
	}
	for i, l := range p.in.Lines {
		if l.Deposit == nil {
			continue
		}
		if _, err := q.CreateMetalEntry(ctx, db.CreateMetalEntryParams{BusinessID: b.ID, PartyID: party, Metal: l.Deposit.Metal, Kind: "bill",
			EntryDate: p.date, Description: l.Description, GrossMg: l.QtyMilli, PurityMilli: int32(l.Deposit.PurityMilli),
			PureMg: -p.out.Lines[i].PureMg, InvoiceID: &invID, CreatedBy: &userID}); err != nil {
			return err
		}
	}
	return nil
}

type metalBody struct {
	Metal       string `json:"metal"`
	PurityMilli int64  `json:"purity_milli"`
	GrossMg     int64  `json:"gross_mg"`
	EntryDate   string `json:"entry_date"`
	Description string `json:"description"`
}

func (s *Server) metalAccount(w http.ResponseWriter, r *http.Request) {
	b, id := bizFrom(r), r.PathValue("id")
	if _, err := s.Q.GetParty(r.Context(), db.GetPartyParams{ID: id, BusinessID: b.ID}); err != nil {
		fail(w, r, err)
		return
	}
	bal, err := balanceMap(r.Context(), s.Q, b.ID, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	entries, err := s.Q.ListMetalEntries(r.Context(), db.ListMetalEntriesParams{BusinessID: b.ID, PartyID: id})
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"balances": bal, "entries": nonNil(entries)})
}

func (s *Server) metalBalances(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Q.AllMetalBalances(r.Context(), bizFrom(r).ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": nonNil(rows)})
}

// check validates a deposit/return body and returns its date and pure mg (positive).
func (in *metalBody) check() (pgtype.Date, int64, map[string]string) {
	f := map[string]string{}
	if !slices.Contains(metals, in.Metal) {
		f["metal"] = "pick gold, silver or other"
	}
	if in.PurityMilli <= 0 || in.PurityMilli > 100000 {
		f["purity_milli"] = "between 0 and 100%"
	}
	if in.GrossMg <= 0 {
		f["gross_mg"] = "must be more than 0"
	}
	if in.EntryDate == "" {
		in.EntryDate = todayIST()
	}
	date, ok := parseDate(in.EntryDate)
	if !ok {
		f["entry_date"] = "use YYYY-MM-DD"
	}
	in.Description = strings.TrimSpace(in.Description)
	if len(in.Description) > 200 {
		f["description"] = "200 characters at most"
	}
	pure := tax.PureMg(in.GrossMg, in.PurityMilli)
	if pure <= 0 && len(f) == 0 {
		f["gross_mg"] = "too small to hold any pure metal"
	}
	return date, pure, f
}

// metalEntry records a deposit (kind "deposit") or a return ("return") with the next MR/ number.
func (s *Server) metalEntry(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in metalBody
		if !decode(w, r, &in) {
			return
		}
		b, se, party := bizFrom(r), sessionFrom(r), r.PathValue("id")
		date, pure, f := in.check()
		if len(f) > 0 {
			fail(w, r, unprocessable(f, ""))
			return
		}
		var e db.MetalEntry
		err := pgx.BeginFunc(r.Context(), s.Pool, func(tx pgx.Tx) error {
			q := s.Q.WithTx(tx)
			if _, err := q.LockPartyForMetal(r.Context(), db.LockPartyForMetalParams{ID: party, BusinessID: b.ID}); err != nil {
				return err
			}
			if kind == "return" {
				pure = -pure
				if short, err := metalShort(r.Context(), q, b.ID, party, map[string]int64{in.Metal: -pure}); err != nil {
					return err
				} else if short != "" {
					return &httpErr{status: 409, code: "insufficient_metal", msg: short}
				}
			}
			st, err := s.loadSettings(r.Context(), q, b.ID)
			if err != nil {
				return err
			}
			no, key, err := takeNumber(r.Context(), q, st.BusinessSetting, b.ID, "metal_receipt", metalPrefix, fyStart(date.Time))
			if err != nil {
				return err
			}
			if e, err = q.CreateMetalEntry(r.Context(), db.CreateMetalEntryParams{BusinessID: b.ID, PartyID: party, Metal: in.Metal, Kind: kind,
				ReceiptNo: &no, SeriesKey: &key, EntryDate: date, Description: in.Description, GrossMg: in.GrossMg,
				PurityMilli: int32(in.PurityMilli), PureMg: pure, CreatedBy: &se.UserID}); err != nil {
				return err
			}
			return docAudit(r.Context(), q, r, b.ID, "metal."+kind, "metal_entry", e.ID, map[string]any{"receipt_no": no, "metal": in.Metal, "pure_mg": pure})
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		writeJSON(w, 201, map[string]any{"entry": e})
	}
}

func (s *Server) cancelMetal(w http.ResponseWriter, r *http.Request) {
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
	var e db.MetalEntry
	err := pgx.BeginFunc(r.Context(), s.Pool, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		cur, err := q.GetMetalEntry(r.Context(), db.GetMetalEntryParams{ID: r.PathValue("id"), BusinessID: b.ID})
		if err != nil {
			return err
		}
		if cur.Kind == "bill" {
			return &httpErr{status: 409, code: "is_bill", msg: "Cancel the bill to give this metal back"}
		}
		if _, err := q.LockPartyForMetal(r.Context(), db.LockPartyForMetalParams{ID: cur.PartyID, BusinessID: b.ID}); err != nil {
			return err
		}
		if e, err = q.CancelMetalEntry(r.Context(), db.CancelMetalEntryParams{ID: cur.ID, BusinessID: b.ID, CancelReason: &body.Reason, CancelledBy: &se.UserID}); err != nil {
			if notFound(err) {
				return &httpErr{status: 409, code: "not_issued", msg: "Already cancelled"}
			}
			return err
		}
		if bal, err := balanceMap(r.Context(), q, b.ID, cur.PartyID); err != nil {
			return err
		} else if bal[cur.Metal] < 0 {
			return &httpErr{status: 409, code: "insufficient_metal", msg: "This metal has already been used; cancelling the deposit would leave a negative balance"}
		}
		return docAudit(r.Context(), q, r, b.ID, "metal.cancelled", "metal_entry", cur.ID, map[string]any{"receipt_no": cur.ReceiptNo, "reason": body.Reason})
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"entry": e})
}

// changeMetal runs fn on a deposit/return under the customer's lock, then refuses if any balance would go negative.
func (s *Server) changeMetal(r *http.Request, fn func(q *db.Queries, cur db.MetalEntry) (any, error)) (any, error) {
	b := bizFrom(r)
	var out any
	err := pgx.BeginFunc(r.Context(), s.Pool, func(tx pgx.Tx) error {
		q := s.Q.WithTx(tx)
		cur, err := q.GetMetalEntry(r.Context(), db.GetMetalEntryParams{ID: r.PathValue("id"), BusinessID: b.ID})
		if err != nil {
			return err
		}
		if cur.Kind == "bill" {
			return &httpErr{status: 409, code: "is_bill", msg: "This metal was used in a bill; cancel the bill instead"}
		}
		if _, err := q.LockPartyForMetal(r.Context(), db.LockPartyForMetalParams{ID: cur.PartyID, BusinessID: b.ID}); err != nil {
			return err
		}
		if out, err = fn(q, cur); err != nil {
			return err
		}
		bal, err := balanceMap(r.Context(), q, b.ID, cur.PartyID)
		if err != nil {
			return err
		}
		for _, m := range metals {
			if bal[m] < 0 {
				return &httpErr{status: 409, code: "insufficient_metal", msg: fmt.Sprintf("This would leave the customer at %s g pure %s; that metal has already been used or returned", grams(bal[m]), m)}
			}
		}
		return nil
	})
	return out, err
}

func (s *Server) updateMetal(w http.ResponseWriter, r *http.Request) {
	var in metalBody
	if !decode(w, r, &in) {
		return
	}
	date, pure, f := in.check()
	if len(f) > 0 {
		fail(w, r, unprocessable(f, ""))
		return
	}
	b := bizFrom(r)
	e, err := s.changeMetal(r, func(q *db.Queries, cur db.MetalEntry) (any, error) {
		if cur.Kind == "return" {
			pure = -pure
		}
		e, err := q.UpdateMetalEntry(r.Context(), db.UpdateMetalEntryParams{ID: cur.ID, BusinessID: b.ID, Metal: in.Metal, EntryDate: date,
			Description: in.Description, GrossMg: in.GrossMg, PurityMilli: int32(in.PurityMilli), PureMg: pure})
		if notFound(err) {
			return nil, &httpErr{status: 409, code: "not_issued", msg: "A cancelled entry can't be edited"}
		} else if err != nil {
			return nil, err
		}
		return e, docAudit(r.Context(), q, r, b.ID, "metal.updated", "metal_entry", cur.ID, map[string]any{"receipt_no": cur.ReceiptNo,
			"from": map[string]any{"metal": cur.Metal, "gross_mg": cur.GrossMg, "purity_milli": cur.PurityMilli, "pure_mg": cur.PureMg, "entry_date": dateStr(cur.EntryDate)},
			"to":   map[string]any{"metal": in.Metal, "gross_mg": in.GrossMg, "purity_milli": in.PurityMilli, "pure_mg": pure, "entry_date": in.EntryDate}})
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"entry": e})
}

func (s *Server) deleteMetal(w http.ResponseWriter, r *http.Request) {
	b := bizFrom(r)
	_, err := s.changeMetal(r, func(q *db.Queries, cur db.MetalEntry) (any, error) {
		if _, err := q.DeleteMetalEntry(r.Context(), db.DeleteMetalEntryParams{ID: cur.ID, BusinessID: b.ID}); err != nil {
			return nil, err
		}
		return nil, docAudit(r.Context(), q, r, b.ID, "metal.deleted", "metal_entry", cur.ID, map[string]any{"receipt_no": cur.ReceiptNo,
			"kind": cur.Kind, "status": cur.Status, "metal": cur.Metal, "gross_mg": cur.GrossMg, "purity_milli": cur.PurityMilli, "pure_mg": cur.PureMg, "entry_date": dateStr(cur.EntryDate)})
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(204)
}

func (s *Server) metalPDF(w http.ResponseWriter, r *http.Request) {
	b, ctx := bizFrom(r), r.Context()
	e, err := s.Q.GetMetalEntry(ctx, db.GetMetalEntryParams{ID: r.PathValue("id"), BusinessID: b.ID})
	if err == nil && e.Kind == "bill" {
		err = pgx.ErrNoRows // bill entries print on the bill itself
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	party, err := s.Q.GetParty(ctx, db.GetPartyParams{ID: e.PartyID, BusinessID: b.ID})
	if err != nil {
		fail(w, r, err)
		return
	}
	st, err := s.loadSettings(ctx, s.Q, b.ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	states, err := s.stateMap(ctx)
	if err != nil {
		fail(w, r, err)
		return
	}
	bal, err := balanceMap(ctx, s.Q, b.ID, e.PartyID)
	if err != nil {
		fail(w, r, err)
		return
	}
	title := map[string]string{"deposit": "METAL DEPOSIT RECEIPT", "return": "METAL RETURN RECEIPT"}[e.Kind]
	if e.Status == "cancelled" {
		title = "CANCELLED — " + title
	}
	m := pdf.MetalReceipt{Doc: pdf.Doc{Type: "metal_" + e.Kind, Title: title, No: deref(e.ReceiptNo), Date: dateStr(e.EntryDate)},
		Seller: sellerBlock(b, st.BusinessSetting, states), Kind: e.Kind, Metal: e.Metal, Description: e.Description,
		Customer: pdf.Party{Name: party.Name, Address: party.BillAddress, State: stateRef(states, party.BillStateCode), GSTIN: party.Gstin, Phone: party.Phone, PAN: party.Pan},
		GrossMg:  e.GrossMg, PurityMilli: int64(e.PurityMilli), PureMg: max(e.PureMg, -e.PureMg), BalanceMg: bal[e.Metal], Print: printBlock(st.BusinessSetting)}
	data, err := pdf.RenderMetalReceipt(m, s.logoFor(ctx, b.ID, b.LogoID))
	if err != nil {
		fail(w, r, err)
		return
	}
	writePDF(w, deref(e.ReceiptNo), data)
}
