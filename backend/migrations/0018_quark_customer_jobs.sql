CREATE TABLE quark_customer_jobs (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 org_id bigint NOT NULL REFERENCES organizations(id),
 actor_id bigint NOT NULL REFERENCES users(id),
 filename text NOT NULL, file_hash text NOT NULL, workbook bytea,
 state text NOT NULL DEFAULT 'QUEUED' CHECK(state IN ('QUEUED','RUNNING','COMPLETED','FAILED')),
 batch_id bigint REFERENCES quark_batches(id), replay_of bigint REFERENCES quark_customer_jobs(id),
 processed integer NOT NULL DEFAULT 0, total integer NOT NULL DEFAULT 0,
 error text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(org_id,file_hash)
);
CREATE INDEX quark_customer_jobs_work ON quark_customer_jobs(id) WHERE state IN ('QUEUED','RUNNING');
CREATE UNIQUE INDEX quark_customer_job_batch ON quark_customer_jobs(batch_id)
 WHERE batch_id IS NOT NULL AND replay_of IS NULL;
CREATE TABLE quark_customer_chunks (
 job_id bigint NOT NULL REFERENCES quark_customer_jobs(id), part integer NOT NULL,
 payload jsonb NOT NULL, PRIMARY KEY(job_id,part)
);
ALTER TABLE quark_customer_jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE quark_customer_jobs FORCE ROW LEVEL SECURITY;
CREATE POLICY admin_only ON quark_customer_jobs USING(current_setting('app.global',true)='true');
ALTER TABLE quark_customer_chunks ENABLE ROW LEVEL SECURITY;
ALTER TABLE quark_customer_chunks FORCE ROW LEVEL SECURITY;
CREATE POLICY admin_only ON quark_customer_chunks USING(current_setting('app.global',true)='true');
GRANT SELECT,INSERT,UPDATE ON quark_customer_jobs TO beike_app;
GRANT SELECT,INSERT,DELETE ON quark_customer_chunks TO beike_app;
GRANT USAGE,SELECT ON SEQUENCE quark_customer_jobs_id_seq TO beike_app;
