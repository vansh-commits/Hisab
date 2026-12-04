package server

import (
	"testing"

	"hisab/internal/gstin"
)

func TestPurchaseBills(t *testing.T) {
	hs := newHarness(t)
	c := hs.active("owner@example.com") // shop in Maharashtra (27)
	other := "24AAPFU0939F1Z"           // Gujarat
	other += string(gstin.CheckChar(other))
	local := expect(t, hs.do("POST", "/api/parties", map[string]any{"name": "Zaveri Bullion", "gstin": "27AAPFU0939F1ZV"}, c), 201)["id"].(string)
	guj := expect(t, hs.do("POST", "/api/parties", map[string]any{"name": "Ahmedabad Bullion", "gstin": other}, c), 201)["id"].(string)
	urd := expect(t, hs.do("POST", "/api/parties", map[string]any{"name": "Karigar Ram"}, c), 201)["id"].(string)

	bar := map[string]any{"description": "Gold bar 999", "hsn": "7108", "purity": "999", "net_weight_mg": 100000, "rate_paise": 750000, "gst_rate": 3000}
	body := func(party, no, settlement string) map[string]any {
		b := map[string]any{"party_id": party, "supplier_bill_no": no, "bill_date": "2026-11-20", "lines": []any{bar}, "settlement": settlement}
		if settlement == "paid" {
			b["paid_mode"] = "bank"
		}
		return b
	}

	// Same state → CGST + SGST; other state → IGST.
	comp := expect(t, hs.do("POST", "/api/purchase-bills/compute", body(local, "", ""), c), 200)
	if comp["supply_type"] != "intra" || comp["cgst_paise"].(float64) != 1125000 || comp["total_paise"].(float64) != 77250000 {
		t.Fatalf("intra compute: %v", comp)
	}
	pb := expect(t, hs.do("POST", "/api/purchase-bills", body(guj, "AB/101", "paid"), c), 201)["purchase"].(map[string]any)
	if pb["supply_type"] != "inter" || pb["igst_paise"].(float64) != 2250000 || pb["cgst_paise"].(float64) != 0 {
		t.Fatalf("inter bill: %v", pb)
	}
	expect(t, hs.do("POST", "/api/purchase-bills", body(guj, "ab/101", "paid"), c), 409, "duplicate_bill")
	expect(t, hs.do("POST", "/api/purchase-bills", body("", "X1", "paid"), c), 422)

	// On account: we owe the supplier until we pay them.
	onAcc := expect(t, hs.do("POST", "/api/purchase-bills", body(local, "ZB/7", "on_account"), c), 201)["purchase"].(map[string]any)
	balance := func(id string) float64 {
		for _, p := range expect(t, hs.do("GET", "/api/parties/balances", nil, c), 200)["items"].([]any) {
			if p.(map[string]any)["id"] == id {
				return p.(map[string]any)["balance_paise"].(float64)
			}
		}
		t.Fatalf("party %s missing", id)
		return 0
	}
	if b := balance(local); b != -77250000 {
		t.Fatalf("owed to supplier: %v", b)
	}
	if b := balance(guj); b != 0 {
		t.Fatalf("paid bill should net to zero: %v", b)
	}
	expect(t, hs.do("POST", "/api/payments", map[string]any{"party_id": local, "amount_paise": 77250000, "mode": "bank", "direction": "out"}, c), 201)
	if b := balance(local); b != 0 {
		t.Fatalf("after paying supplier: %v", b)
	}
	led := expect(t, hs.do("GET", "/api/parties/"+local+"/ledger", nil, c), 200)
	if led["closing_balance_paise"].(float64) != 0 || len(led["entries"].([]any)) != 2 {
		t.Fatalf("ledger: %v", led)
	}

	// Unregistered supplier: no GST, no ITC.
	u := expect(t, hs.do("POST", "/api/purchase-bills", body(urd, "R-1", "paid"), c), 201)["purchase"].(map[string]any)
	if u["cgst_paise"].(float64) != 0 || u["total_paise"].(float64) != 75000000 {
		t.Fatalf("unregistered: %v", u)
	}
	itc := expect(t, hs.do("GET", "/api/reports/input-gst?from=2026-11-01&to=2026-11-30", nil, c), 200)["items"].([]any)
	var cgst, igst float64
	for _, row := range itc {
		cgst += row.(map[string]any)["cgst_paise"].(float64)
		igst += row.(map[string]any)["igst_paise"].(float64)
	}
	if cgst != 1125000 || igst != 2250000 {
		t.Fatalf("ITC: cgst %v igst %v", cgst, igst)
	}

	// Cancel drops it from ITC and the ledger; the bill number can be re-entered.
	expect(t, hs.do("POST", "/api/purchase-bills/"+onAcc["id"].(string)+"/cancel", map[string]any{"reason": "typo"}, c), 200)
	expect(t, hs.do("POST", "/api/purchase-bills/"+onAcc["id"].(string)+"/cancel", map[string]any{"reason": "again"}, c), 409)
	if b := balance(local); b != 77250000 {
		t.Fatalf("after cancel the out payment is an advance: %v", b)
	}
	expect(t, hs.do("POST", "/api/purchase-bills", body(local, "ZB/7", "on_account"), c), 201)
	if reg := expect(t, hs.do("GET", "/api/reports/purchase-register?from=2026-11-01&to=2026-11-30", nil, c), 200)["items"].([]any); len(reg) != 4 {
		t.Fatalf("register rows: %d", len(reg))
	}

	// Old customer payments still work (direction defaults to in).
	expect(t, hs.do("POST", "/api/payments", map[string]any{"party_id": urd, "amount_paise": 100, "mode": "cash"}, c), 201)
	expect(t, hs.do("POST", "/api/payments", map[string]any{"party_id": urd, "amount_paise": 100, "mode": "cash", "direction": "sideways"}, c), 422)
}
