-- File/header diagnostics refer to no input row. Only repair historical receipts
-- if their complete exception list is available and its counters reconcile.
ALTER TABLE quark_batches ADD COLUMN sheet_issues integer CHECK (sheet_issues >= 0);
UPDATE quark_batches SET sheet_issues=0 WHERE kind='SUPPLIER';
WITH old AS (
    SELECT id, jsonb_array_length(jsonb_path_query_array(exceptions,'$[*] ? (@.row_no <= 1)')) AS issues
    FROM quark_batches WHERE kind='CUSTOMER' AND NOT truncated
)
UPDATE quark_batches b SET sheet_issues=old.issues,total=b.total-old.issues,rejected=b.rejected-old.issues
FROM old WHERE b.id=old.id AND old.issues<=least(b.total,b.rejected);
ALTER TABLE quark_batches ALTER COLUMN sheet_issues SET DEFAULT 0;
