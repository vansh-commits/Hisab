-- name: CreateMetalEntry :one
INSERT INTO metal_entries (business_id, party_id, metal, kind, receipt_no, series_key, entry_date, description,
  gross_mg, purity_milli, pure_mg, invoice_id, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) RETURNING *;

-- name: GetMetalEntry :one
SELECT * FROM metal_entries WHERE id = $1 AND business_id = $2;

-- name: ListMetalEntries :many
SELECT e.*, i.invoice_no
FROM metal_entries e LEFT JOIN invoices i ON i.id = e.invoice_id
WHERE e.business_id = $1 AND e.party_id = $2
ORDER BY e.entry_date DESC, e.created_at DESC;

-- name: MetalBalances :many
-- Live pure-metal balance per metal for one customer.
SELECT metal, sum(pure_mg)::bigint AS pure_mg
FROM metal_entries WHERE business_id = $1 AND party_id = $2 AND status = 'issued'
GROUP BY metal ORDER BY metal;

-- name: AllMetalBalances :many
SELECT e.party_id, p.name, e.metal, sum(e.pure_mg)::bigint AS pure_mg
FROM metal_entries e JOIN parties p ON p.id = e.party_id
WHERE e.business_id = $1 AND e.status = 'issued'
GROUP BY e.party_id, p.name, e.metal
ORDER BY p.name, e.metal;

-- name: LockPartyForMetal :one
-- Serialises balance checks for one customer.
SELECT id FROM parties WHERE id = $1 AND business_id = $2 FOR UPDATE;

-- name: CancelMetalEntry :one
UPDATE metal_entries SET status = 'cancelled', cancel_reason = $3, cancelled_by = $4, cancelled_at = now(), updated_at = now()
WHERE id = $1 AND business_id = $2 AND status = 'issued' RETURNING *;

-- name: CancelBillMetalEntries :exec
UPDATE metal_entries SET status = 'cancelled', cancel_reason = $3, cancelled_by = $4, cancelled_at = now(), updated_at = now()
WHERE business_id = $1 AND invoice_id = $2 AND status = 'issued';

-- name: SetMetalDeposits :one
UPDATE businesses SET metal_deposits_enabled = $2, updated_at = now() WHERE id = $1 RETURNING *;

-- name: UpdateMetalEntry :one
UPDATE metal_entries SET metal = $3, entry_date = $4, description = $5, gross_mg = $6, purity_milli = $7, pure_mg = $8, updated_at = now()
WHERE id = $1 AND business_id = $2 AND kind <> 'bill' AND status = 'issued' RETURNING *;

-- name: DeleteMetalEntry :execrows
DELETE FROM metal_entries WHERE id = $1 AND business_id = $2 AND kind <> 'bill';
