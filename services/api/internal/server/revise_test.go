package server

import (
	"net/http/httptest"
	"testing"
)

func TestReviseInvoice(t *testing.T) {
	hs := newHarness(t)
	c := hs.active("owner@example.com")
	inv := expect(t, hs.do("POST", "/api/invoices", map[string]any{"input": input(billB()), "issue": true, "expected_grand_total_paise": 44611900}, c), 201)["invoice"].(map[string]any)
	id := inv["id"].(string)
	revise := func(in map[string]any, total float64) *httptest.ResponseRecorder {
		return hs.do("POST", "/api/invoices/"+id+"/revise", map[string]any{"input": in, "expected_grand_total_paise": total}, c)
	}

	// Off until the admin turns it on.
	expect(t, revise(input(billB()), 44611900), 403, "feature_not_enabled")
	biz := decodeBody(t, hs.do("GET", "/api/me", nil, c))["business"].(map[string]any)["id"].(string)
	admin := hs.login("admin@example.com", audAdmin)
	expect(t, hs.do("POST", "/api/admin/clients/"+biz+"/bill-edit", map[string]any{"enabled": true}, admin), 200)
	if decodeBody(t, hs.do("GET", "/api/me", nil, c))["business"].(map[string]any)["bill_edit"] != true {
		t.Fatal("bill_edit flag should be on")
	}

	// Halve the weight: same number, new total, PDF rebuilt.
	half := billB()
	half["gross_weight_mg"], half["qty_milli"] = 15900, 15685
	comp := expect(t, hs.do("POST", "/api/invoices/compute", map[string]any{"input": input(half)}, c), 200)
	total := comp["grand_total_paise"].(float64)
	expect(t, revise(input(half), 1), 409, "totals_mismatch")
	got := expect(t, revise(input(half), total), 200)["invoice"].(map[string]any)
	if got["invoice_no"] != "SJ/26-27/0001" || got["grand_total_paise"].(float64) != total || got["status"] != "issued" {
		t.Fatalf("revised: %v", got)
	}
	expect(t, hs.do("GET", "/api/invoices/"+id+"/pdf", nil, c), 200)

	// Other financial year refused; can't go below what's paid; fully paid can't be edited.
	other := input(half)
	other["invoice_date"] = "2027-04-02"
	expect(t, revise(other, total), 422, "invoice_date")
	expect(t, hs.do("POST", "/api/payments", map[string]any{"invoice_id": id, "amount_paise": 20000000, "mode": "cash"}, c), 201)
	tiny := billB()
	tiny["gross_weight_mg"], tiny["qty_milli"] = 1000, 1000
	tc := expect(t, hs.do("POST", "/api/invoices/compute", map[string]any{"input": input(tiny)}, c), 200)
	expect(t, revise(input(tiny), tc["grand_total_paise"].(float64)), 409, "below_paid")
	expect(t, hs.do("POST", "/api/payments", map[string]any{"invoice_id": id, "amount_paise": int64(total) - 20000000, "mode": "cash"}, c), 201)
	expect(t, revise(input(half), total), 409, "not_due")

	// Old gold exchange bills are blocked.
	pid := expect(t, hs.do("POST", "/api/parties", map[string]any{"name": "Meena", "bill_address": "Andheri", "bill_state_code": "27"}, c), 201)["id"].(string)
	og := input(billB())
	og["party_id"] = pid
	og["old_gold"] = map[string]any{"seller_kind": "individual", "lines": []map[string]any{{"description": "Old bangles", "purity": "22K",
		"gross_weight_mg": 10500, "less_weight_mg": 300, "rate_paise": 1280000}}}
	ogInv := expect(t, hs.do("POST", "/api/invoices", map[string]any{"input": og, "issue": true, "expected_grand_total_paise": 44611900}, c), 201)["invoice"].(map[string]any)
	expect(t, hs.do("POST", "/api/invoices/"+ogInv["id"].(string)+"/revise", map[string]any{"input": og, "expected_grand_total_paise": 44611900}, c), 409, "has_old_gold")

	// Deposited metal: the old draw is given back and the new one taken. 100 g @ 100% deposited.
	expect(t, hs.do("POST", "/api/admin/clients/"+biz+"/metal-deposits", map[string]any{"enabled": true}, admin), 200)
	expect(t, hs.do("POST", "/api/parties/"+pid+"/metal/deposits", map[string]any{"metal": "gold", "purity_milli": 100000, "gross_mg": 100000}, c), 201)
	gold := func() float64 {
		return expect(t, hs.do("GET", "/api/parties/"+pid+"/metal", nil, c), 200)["balances"].(map[string]any)["gold"].(float64)
	}
	dl := func(mg int) map[string]any {
		in := input(map[string]any{"description": "Chain", "hsn": "7113", "unit": "g", "qty_milli": mg, "rate_paise": 700000,
			"making": map[string]any{"mode": "flat", "value": 1000000}, "gst_rate": 3000, "deposit": map[string]any{"metal": "gold", "purity_milli": 100000}})
		in["party_id"], in["deposit_mode"] = pid, "inventory_only"
		return in
	}
	tot := func(in map[string]any) float64 {
		return expect(t, hs.do("POST", "/api/invoices/compute", map[string]any{"input": in}, c), 200)["grand_total_paise"].(float64)
	}
	mInv := expect(t, hs.do("POST", "/api/invoices", map[string]any{"input": dl(60000), "issue": true, "expected_grand_total_paise": tot(dl(60000))}, c), 201)["invoice"].(map[string]any)
	if gold() != 40000 {
		t.Fatalf("after bill: %v", gold())
	}
	expect(t, hs.do("POST", "/api/invoices/"+mInv["id"].(string)+"/revise", map[string]any{"input": dl(30000), "expected_grand_total_paise": tot(dl(30000))}, c), 200)
	if gold() != 70000 {
		t.Fatalf("after revise: %v", gold())
	}
	expect(t, hs.do("POST", "/api/invoices/"+mInv["id"].(string)+"/revise", map[string]any{"input": dl(120000), "expected_grand_total_paise": tot(dl(120000))}, c), 409, "insufficient_metal")
	if gold() != 70000 {
		t.Fatalf("failed revise must roll back: %v", gold())
	}
}
