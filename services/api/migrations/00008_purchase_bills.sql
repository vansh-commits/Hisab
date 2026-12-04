-- +goose Up
-- Supplier bills the shop records (bullion, ready jewellery). Not numbered or printed by us:
-- the supplier's own invoice number is the reference. Input GST here is the shop's ITC.
CREATE TABLE purchase_bills (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  business_id     uuid NOT NULL REFERENCES businesses,
  status          text NOT NULL DEFAULT 'issued' CHECK (status IN ('issued','cancelled')),  -- 'issued' = recorded
  party_id        uuid NOT NULL,
  supplier_name   text NOT NULL CHECK (supplier_name <> ''),
  supplier_gstin  char(15),                -- NULL = unregistered supplier: no GST, no ITC
  supplier_bill_no text NOT NULL CHECK (supplier_bill_no <> '' AND char_length(supplier_bill_no) <= 30),
  bill_date       date NOT NULL,
  supply_type     text NOT NULL CHECK (supply_type IN ('intra','inter')),
  lines           jsonb NOT NULL,
  net_weight_mg   bigint NOT NULL DEFAULT 0 CHECK (net_weight_mg >= 0),
  taxable_paise   bigint NOT NULL CHECK (taxable_paise > 0),
  cgst_paise      bigint NOT NULL DEFAULT 0,
  sgst_paise      bigint NOT NULL DEFAULT 0,
  igst_paise      bigint NOT NULL DEFAULT 0,
  round_off_paise bigint NOT NULL DEFAULT 0 CHECK (round_off_paise BETWEEN -99 AND 99),
  total_paise     bigint NOT NULL CHECK (total_paise > 0),
  settlement      text NOT NULL CHECK (settlement IN ('paid','on_account')),
  paid_mode       text CHECK (paid_mode IN ('cash','upi','bank','cheque')),
  note            text,
  cancel_reason   text,
  created_by      uuid REFERENCES users,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  cancelled_at    timestamptz,
  cancelled_by    uuid REFERENCES users,
  FOREIGN KEY (business_id, party_id) REFERENCES parties (business_id, id),
  UNIQUE (business_id, id),
  CHECK ((settlement = 'paid') = (paid_mode IS NOT NULL)),
  CHECK (status <> 'cancelled' OR (cancel_reason IS NOT NULL AND cancelled_at IS NOT NULL))
);
-- One live entry per supplier bill; re-entering after a cancel is fine.
CREATE UNIQUE INDEX purchase_bills_supplier_no_uq ON purchase_bills (business_id, party_id, lower(supplier_bill_no))
  WHERE status = 'issued';
CREATE INDEX ON purchase_bills (business_id, bill_date DESC, id DESC);
CREATE TRIGGER purchase_bills_guard BEFORE UPDATE OR DELETE ON purchase_bills
  FOR EACH ROW EXECUTE FUNCTION invoices_guard();

-- Money paid out to a supplier is a payment with direction 'out'.
ALTER TABLE payments ADD COLUMN direction text NOT NULL DEFAULT 'in' CHECK (direction IN ('in','out'));
ALTER TABLE payments ADD CONSTRAINT payments_out_check
  CHECK (direction = 'in' OR (party_id IS NOT NULL AND invoice_id IS NULL AND mode <> 'old_gold'));

-- +goose Down
ALTER TABLE payments DROP CONSTRAINT payments_out_check;
ALTER TABLE payments DROP COLUMN direction;
DROP TABLE purchase_bills;
