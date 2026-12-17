-- +goose Up
-- Customer metal account: metal the shop holds in a customer's name, kept in pure milligrams.
-- Paid add-on, switched on per shop by the admin.
ALTER TABLE businesses ADD COLUMN metal_deposits_enabled boolean NOT NULL DEFAULT false;

ALTER TABLE number_series DROP CONSTRAINT number_series_doc_type_check;
ALTER TABLE number_series ADD CONSTRAINT number_series_doc_type_check
  CHECK (doc_type IN ('invoice','purchase_voucher','credit_note','debit_note','metal_receipt'));

CREATE TABLE metal_entries (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  business_id   uuid NOT NULL REFERENCES businesses,
  party_id      uuid NOT NULL,
  metal         text NOT NULL CHECK (metal IN ('gold','silver','other')),
  kind          text NOT NULL CHECK (kind IN ('deposit','return','bill')),
  status        text NOT NULL DEFAULT 'issued' CHECK (status IN ('issued','cancelled')),
  receipt_no    text CHECK (char_length(receipt_no) <= 16),   -- deposits and returns (MR/ series)
  series_key    smallint,
  entry_date    date NOT NULL,
  description   text NOT NULL DEFAULT '',
  gross_mg      bigint NOT NULL CHECK (gross_mg > 0),
  purity_milli  int NOT NULL CHECK (purity_milli BETWEEN 1 AND 100000),   -- 91.6% = 91600
  pure_mg       bigint NOT NULL,                                          -- + deposit, − return / bill
  invoice_id    uuid,
  cancel_reason text,
  created_by    uuid REFERENCES users,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  cancelled_at  timestamptz,
  cancelled_by  uuid REFERENCES users,
  FOREIGN KEY (business_id, party_id)   REFERENCES parties  (business_id, id),
  FOREIGN KEY (business_id, invoice_id) REFERENCES invoices (business_id, id),
  UNIQUE (business_id, id),
  CHECK ((kind = 'bill') = (invoice_id IS NOT NULL)),
  CHECK ((kind = 'bill') = (receipt_no IS NULL)),
  CHECK (CASE kind WHEN 'deposit' THEN pure_mg > 0 ELSE pure_mg < 0 END),
  CHECK (status <> 'cancelled' OR (cancel_reason IS NOT NULL AND cancelled_at IS NOT NULL))
);
CREATE INDEX ON metal_entries (business_id, party_id, entry_date DESC, created_at DESC);
CREATE INDEX ON metal_entries (business_id, invoice_id) WHERE invoice_id IS NOT NULL;
CREATE TRIGGER metal_entries_guard BEFORE UPDATE OR DELETE ON metal_entries
  FOR EACH ROW EXECUTE FUNCTION invoices_guard();

-- +goose Down
DROP TABLE metal_entries;
DELETE FROM number_series WHERE doc_type = 'metal_receipt';
ALTER TABLE number_series DROP CONSTRAINT number_series_doc_type_check;
ALTER TABLE number_series ADD CONSTRAINT number_series_doc_type_check
  CHECK (doc_type IN ('invoice','purchase_voucher','credit_note','debit_note'));
ALTER TABLE businesses DROP COLUMN metal_deposits_enabled;
