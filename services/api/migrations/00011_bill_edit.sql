-- +goose Up
-- Bill editing: paid add-on, switched on per shop by the admin. Issued bills stay immutable except
-- inside a transaction that sets hisab.bill_edit = 'on' (the revise endpoint), and then only issued → issued.
ALTER TABLE businesses ADD COLUMN bill_edit_enabled boolean NOT NULL DEFAULT false;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION invoices_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE allowed text[] := ARRAY['status','cancel_reason','cancelled_at','cancelled_by','updated_at'];
BEGIN
  IF TG_OP = 'DELETE' THEN
    IF OLD.status <> 'draft' THEN RAISE EXCEPTION 'issued document % cannot be deleted', OLD.id; END IF;
    RETURN OLD;
  END IF;
  IF OLD.status = 'draft' THEN RETURN NEW; END IF;
  IF OLD.status = 'issued' AND NEW.status = 'cancelled'
     AND (to_jsonb(NEW) - allowed) = (to_jsonb(OLD) - allowed) THEN
    RETURN NEW;
  END IF;
  IF TG_TABLE_NAME = 'invoices' AND OLD.status = 'issued' AND NEW.status = 'issued'
     AND current_setting('hisab.bill_edit', true) = 'on' THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'document % is immutable (status %)', OLD.id, OLD.status;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION invoices_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE allowed text[] := ARRAY['status','cancel_reason','cancelled_at','cancelled_by','updated_at'];
BEGIN
  IF TG_OP = 'DELETE' THEN
    IF OLD.status <> 'draft' THEN RAISE EXCEPTION 'issued document % cannot be deleted', OLD.id; END IF;
    RETURN OLD;
  END IF;
  IF OLD.status = 'draft' THEN RETURN NEW; END IF;
  IF OLD.status = 'issued' AND NEW.status = 'cancelled'
     AND (to_jsonb(NEW) - allowed) = (to_jsonb(OLD) - allowed) THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'document % is immutable (status %)', OLD.id, OLD.status;
END $$;
-- +goose StatementEnd
ALTER TABLE businesses DROP COLUMN bill_edit_enabled;
