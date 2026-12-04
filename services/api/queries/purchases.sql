-- name: CreatePurchaseBill :one
INSERT INTO purchase_bills (business_id, party_id, supplier_name, supplier_gstin, supplier_bill_no, bill_date, supply_type, lines,
  net_weight_mg, taxable_paise, cgst_paise, sgst_paise, igst_paise, round_off_paise, total_paise, settlement, paid_mode, note, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19) RETURNING *;

-- name: GetPurchaseBill :one
SELECT * FROM purchase_bills WHERE id = $1 AND business_id = $2;

-- name: CancelPurchaseBill :one
UPDATE purchase_bills SET status = 'cancelled', cancel_reason = $3, cancelled_by = $4, cancelled_at = now(), updated_at = now()
WHERE id = $1 AND business_id = $2 AND status = 'issued' RETURNING *;

-- name: ListPurchaseBills :many
SELECT id, status, party_id, supplier_name, supplier_gstin, supplier_bill_no, bill_date, supply_type, net_weight_mg,
  taxable_paise, cgst_paise, sgst_paise, igst_paise, total_paise, settlement, paid_mode
FROM purchase_bills
WHERE business_id = @business_id
  AND (sqlc.narg('party_id')::uuid IS NULL OR party_id = sqlc.narg('party_id'))
  AND (sqlc.narg('from')::date IS NULL OR bill_date >= sqlc.narg('from'))
  AND (sqlc.narg('to')::date IS NULL OR bill_date <= sqlc.narg('to'))
  AND (sqlc.narg('after_date')::date IS NULL OR (bill_date, id) < (sqlc.narg('after_date'), sqlc.narg('after_id')::uuid))
ORDER BY bill_date DESC, id DESC
LIMIT 50;

-- name: PurchaseRegister :many
SELECT bill_date, supplier_bill_no, status, supplier_name, supplier_gstin, supply_type, net_weight_mg,
  taxable_paise, cgst_paise, sgst_paise, igst_paise, round_off_paise, total_paise
FROM purchase_bills
WHERE business_id = @business_id AND bill_date BETWEEN @date_from::date AND @date_to::date
ORDER BY bill_date, created_at;

-- name: InputGSTSummary :many
-- ITC: only live bills from registered suppliers.
SELECT to_char(bill_date, 'YYYY-MM') AS month, supply_type, count(*) AS bills,
  sum(taxable_paise)::bigint AS taxable_paise, sum(cgst_paise)::bigint AS cgst_paise,
  sum(sgst_paise)::bigint AS sgst_paise, sum(igst_paise)::bigint AS igst_paise
FROM purchase_bills
WHERE business_id = @business_id AND status = 'issued' AND supplier_gstin IS NOT NULL
  AND bill_date BETWEEN @date_from::date AND @date_to::date
GROUP BY 1, 2 ORDER BY 1, 2;
