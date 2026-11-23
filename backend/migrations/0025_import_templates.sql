-- Every published header mapping remains usable by outstanding and previously downloaded workbooks.
CREATE TABLE import_template_revisions (
  kind text NOT NULL CHECK (kind IN ('SUPPLIER', 'HISTORY', 'DISTRIBUTION', 'QUARK_SUPPLIER', 'QUARK_CUSTOMER', 'HIGH_VALUE')),
  version integer NOT NULL CHECK (version > 0),
  columns jsonb NOT NULL CHECK (jsonb_typeof(columns) = 'array'),
  workbook bytea CHECK (workbook IS NULL OR octet_length(workbook) BETWEEN 1 AND 2097152),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (kind, version)
);

ALTER TABLE import_template_revisions ENABLE ROW LEVEL SECURITY;
CREATE POLICY template_read ON import_template_revisions FOR SELECT USING (true);
CREATE POLICY template_publish ON import_template_revisions FOR INSERT
  WITH CHECK (current_setting('app.global', true) = 'true');

GRANT SELECT, INSERT ON import_template_revisions TO beike_app;
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'beike_app_test') THEN
    GRANT SELECT, INSERT ON import_template_revisions TO beike_app_test;
  END IF;
END;
$$;
