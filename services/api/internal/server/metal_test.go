package server

import (
	"strings"
	"testing"
)

func TestMetalDeposits(t *testing.T) {
	hs := newHarness(t)
	c := hs.active("owner@example.com")
	cust := expect(t, hs.do("POST", "/api/parties", map[string]any{"name": "Meena", "bill_address": "Andheri", "bill_state_code": "27"}, c), 201)["id"].(string)
	dep := map[string]any{"metal": "gold", "purity_milli": 91600, "gross_mg": 100000, "entry_date": "2026-11-16", "description": "Old bangles"}

	// Off until the admin turns it on; /me tells the app which page to show.
	expect(t, hs.do("POST", "/api/parties/"+cust+"/metal/deposits", dep, c), 403, "feature_not_enabled")
	if decodeBody(t, hs.do("GET", "/api/me", nil, c))["business"].(map[string]any)["metal_deposits"] != false {
		t.Fatal("flag should start off")
	}
	biz := decodeBody(t, hs.do("GET", "/api/me", nil, c))["business"].(map[string]any)["id"].(string)
	admin := hs.login("admin@example.com", audAdmin)
	expect(t, hs.do("POST", "/api/admin/clients/"+biz+"/metal-deposits", map[string]any{"enabled": true}, admin), 200)
	if decodeBody(t, hs.do("GET", "/api/me", nil, c))["business"].(map[string]any)["metal_deposits"] != true {
		t.Fatal("flag should be on")
	}

	balance := func() float64 {
		b, _ := expect(t, hs.do("GET", "/api/parties/"+cust+"/metal", nil, c), 200)["balances"].(map[string]any)["gold"].(float64)
		return b
	}

	// 100 g @ 91.6% → 91.600 g pure.
	e := expect(t, hs.do("POST", "/api/parties/"+cust+"/metal/deposits", dep, c), 201)["entry"].(map[string]any)
	if e["receipt_no"] != "MR/26-27/0001" || e["pure_mg"].(float64) != 91600 || balance() != 91600 {
		t.Fatalf("deposit: %v balance %v", e, balance())
	}
	expect(t, hs.do("GET", "/api/metal-entries/"+e["id"].(string)+"/pdf", nil, c), 200)
	expect(t, hs.do("POST", "/api/parties/"+cust+"/metal/deposits", map[string]any{"metal": "brass", "purity_milli": 0, "gross_mg": 0}, c), 422, `"metal"`, `"purity_milli"`, `"gross_mg"`)

	// Mode A: 50 g @ 86% from the deposit, metal value out of the taxable value.
	line := map[string]any{"description": "Gold chain", "hsn": "7113", "unit": "g", "qty_milli": 50000, "rate_paise": 700000,
		"making": map[string]any{"mode": "flat", "value": 1000000}, "gst_rate": 3000, "deposit": map[string]any{"metal": "gold", "purity_milli": 86000}}
	in := input(line)
	in["party_id"], in["deposit_mode"] = cust, "deduct_value"
	comp := expect(t, hs.do("POST", "/api/invoices/compute", map[string]any{"input": in}, c), 200)
	l0 := comp["lines"].([]any)[0].(map[string]any)
	if comp["taxable_paise"].(float64) != 1000000 || comp["grand_total_paise"].(float64) != 1030000 || l0["pure_mg"].(float64) != 43000 || l0["metal_paise"].(float64) != 35000000 {
		t.Fatalf("mode A compute: %v", comp)
	}
	inv := expect(t, hs.do("POST", "/api/invoices", map[string]any{"input": in, "issue": true, "expected_grand_total_paise": 1030000}, c), 201)["invoice"].(map[string]any)
	if balance() != 48600 {
		t.Fatalf("after bill: %v", balance())
	}
	expect(t, hs.do("GET", "/api/invoices/"+inv["id"].(string)+"/pdf", nil, c), 200)
	acct := expect(t, hs.do("GET", "/api/parties/"+cust+"/metal", nil, c), 200)
	if ents := acct["entries"].([]any); len(ents) != 2 || ents[0].(map[string]any)["invoice_no"] != inv["invoice_no"] {
		t.Fatalf("history: %v", acct)
	}
	// A bill entry is undone by cancelling the bill, not directly.
	billEntry := acct["entries"].([]any)[0].(map[string]any)["id"].(string)
	expect(t, hs.do("POST", "/api/metal-entries/"+billEntry+"/cancel", map[string]any{"reason": "x"}, c), 409, "is_bill")

	// Mode B: totals same as a normal bill.
	plain := input(map[string]any{"description": "Gold chain", "hsn": "7113", "unit": "g", "qty_milli": 50000, "rate_paise": 700000,
		"making": map[string]any{"mode": "flat", "value": 1000000}, "gst_rate": 3000})
	in["deposit_mode"] = "inventory_only"
	b := expect(t, hs.do("POST", "/api/invoices/compute", map[string]any{"input": in}, c), 200)
	p := expect(t, hs.do("POST", "/api/invoices/compute", map[string]any{"input": plain}, c), 200)
	if b["grand_total_paise"] != p["grand_total_paise"] {
		t.Fatalf("mode B %v vs plain %v", b["grand_total_paise"], p["grand_total_paise"])
	}

	// Overdraw: warning while drafting, 409 on issue. 48.6 g left; 60 g @ 86% = 51.6 g.
	line["qty_milli"] = 60000
	in = input(line)
	in["party_id"], in["deposit_mode"] = cust, "inventory_only"
	over := expect(t, hs.do("POST", "/api/invoices/compute", map[string]any{"input": in}, c), 200, "metal_short")
	expect(t, hs.do("POST", "/api/invoices", map[string]any{"input": in, "issue": true, "expected_grand_total_paise": over["grand_total_paise"]}, c), 409, "insufficient_metal")
	expect(t, hs.do("POST", "/api/parties/"+cust+"/metal/returns", map[string]any{"metal": "gold", "purity_milli": 100000, "gross_mg": 50000}, c), 409, "insufficient_metal")

	// Deposit lines need a customer and a mode; deduct_value can't go with "Total se".
	in = input(line)
	expect(t, hs.do("POST", "/api/invoices/compute", map[string]any{"input": in}, c), 422, `"party_id"`, `"deposit_mode"`)

	// Cancelling the bill gives the metal back; cancelling a used deposit is refused.
	expect(t, hs.do("POST", "/api/metal-entries/"+e["id"].(string)+"/cancel", map[string]any{"reason": "typo"}, c), 409, "insufficient_metal")
	expect(t, hs.do("POST", "/api/invoices/"+inv["id"].(string)+"/cancel", map[string]any{"reason": "returned"}, c), 200)
	if balance() != 91600 {
		t.Fatalf("after bill cancel: %v", balance())
	}

	// Return 10 g of 91.6% → 9.160 g pure off; receipt numbered in the same series.
	r := expect(t, hs.do("POST", "/api/parties/"+cust+"/metal/returns", map[string]any{"metal": "gold", "purity_milli": 91600, "gross_mg": 10000}, c), 201)["entry"].(map[string]any)
	if r["receipt_no"] != "MR/26-27/0002" || balance() != 82440 {
		t.Fatalf("return: %v balance %v", r, balance())
	}
	all := expect(t, hs.do("GET", "/api/metal/balances", nil, c), 200)["items"].([]any)
	if len(all) != 1 || !strings.Contains(all[0].(map[string]any)["name"].(string), "Meena") {
		t.Fatalf("all balances: %v", all)
	}

	// Edit: deposit 100 g → 50 g @ 91.6% = 45.8 g pure; balance 45.8 − 9.16 = 36.64 g. Receipt number kept.
	dep["gross_mg"] = 50000
	ed := expect(t, hs.do("PUT", "/api/metal-entries/"+e["id"].(string), dep, c), 200)["entry"].(map[string]any)
	if ed["receipt_no"] != "MR/26-27/0001" || ed["pure_mg"].(float64) != 45800 || balance() != 36640 {
		t.Fatalf("edit: %v balance %v", ed, balance())
	}
	// Shrinking the deposit below what was returned is refused; so is a bad body and editing a bill entry.
	dep["gross_mg"] = 5000
	expect(t, hs.do("PUT", "/api/metal-entries/"+e["id"].(string), dep, c), 409, "insufficient_metal")
	expect(t, hs.do("PUT", "/api/metal-entries/"+e["id"].(string), map[string]any{"metal": "brass"}, c), 422, `"metal"`)
	expect(t, hs.do("PUT", "/api/metal-entries/"+billEntry, dep, c), 409, "is_bill")
	expect(t, hs.do("DELETE", "/api/metal-entries/"+billEntry, nil, c), 409, "is_bill")
	// Deleting the deposit would leave the return unbacked; deleting the return first works.
	expect(t, hs.do("DELETE", "/api/metal-entries/"+e["id"].(string), nil, c), 409, "insufficient_metal")
	expect(t, hs.do("DELETE", "/api/metal-entries/"+r["id"].(string), nil, c), 204)
	if balance() != 45800 {
		t.Fatalf("after delete return: %v", balance())
	}
	expect(t, hs.do("DELETE", "/api/metal-entries/"+e["id"].(string), nil, c), 204)
	expect(t, hs.do("DELETE", "/api/metal-entries/"+e["id"].(string), nil, c), 404)

	// Turning it off blocks the routes again.
	expect(t, hs.do("POST", "/api/admin/clients/"+biz+"/metal-deposits", map[string]any{"enabled": false}, admin), 200)
	expect(t, hs.do("GET", "/api/parties/"+cust+"/metal", nil, c), 403)
}
