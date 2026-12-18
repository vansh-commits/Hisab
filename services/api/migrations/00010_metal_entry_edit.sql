-- +goose Up
-- Deposits and returns can be edited or deleted; entries drawn by a bill stay immutable.
DROP TRIGGER metal_entries_guard ON metal_entries;
CREATE TRIGGER metal_entries_guard BEFORE UPDATE OR DELETE ON metal_entries
  FOR EACH ROW WHEN (OLD.kind = 'bill') EXECUTE FUNCTION invoices_guard();

-- +goose Down
DROP TRIGGER metal_entries_guard ON metal_entries;
CREATE TRIGGER metal_entries_guard BEFORE UPDATE OR DELETE ON metal_entries
  FOR EACH ROW EXECUTE FUNCTION invoices_guard();
