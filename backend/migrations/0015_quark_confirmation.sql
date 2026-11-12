ALTER TABLE quark_batches ADD COLUMN pending integer NOT NULL DEFAULT 0,
    ADD COLUMN request_hash text;
CREATE UNIQUE INDEX quark_batch_replay ON quark_batches(org_id,kind,request_hash) WHERE request_hash IS NOT NULL;

CREATE TABLE quark_confirmations (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    batch_id bigint NOT NULL REFERENCES quark_batches(id),
    org_id bigint NOT NULL REFERENCES organizations(id),
    kind text NOT NULL CHECK(kind IN ('CUSTOMER','SUPPLIER')),
    row_no integer NOT NULL,
    homepage text NOT NULL,
    payload jsonb NOT NULL,
    candidates bigint[] NOT NULL,
    resolved_at timestamptz,
    resolved_by bigint REFERENCES users(id),
    target_id bigint REFERENCES quark_authorizations(id)
);
ALTER TABLE quark_confirmations ENABLE ROW LEVEL SECURITY;
ALTER TABLE quark_confirmations FORCE ROW LEVEL SECURITY;
CREATE POLICY review_scope ON quark_confirmations USING(scoped_org(org_id)) WITH CHECK(scoped_org(org_id));
GRANT SELECT,INSERT,UPDATE ON quark_confirmations TO beike_app;
GRANT USAGE,SELECT ON SEQUENCE quark_confirmations_id_seq TO beike_app;
