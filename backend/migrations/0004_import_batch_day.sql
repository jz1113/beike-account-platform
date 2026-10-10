-- 导入批次按北京日期编号：同一机构、同一类型、同一天从 1 递增。
-- 客户评级批次按全局同一北京日从 1 递增。
ALTER TABLE imports ADD COLUMN batch_day date;
ALTER TABLE imports ADD COLUMN day_seq integer;

WITH ranked AS (
  SELECT id,
    (created_at AT TIME ZONE 'Asia/Shanghai')::date AS d,
    row_number() OVER (
      PARTITION BY org_id, kind, (created_at AT TIME ZONE 'Asia/Shanghai')::date
      ORDER BY id
    ) AS n
  FROM imports
)
UPDATE imports i SET batch_day = r.d, day_seq = r.n FROM ranked r WHERE i.id = r.id;

ALTER TABLE imports ALTER COLUMN batch_day SET NOT NULL;
ALTER TABLE imports ALTER COLUMN day_seq SET NOT NULL;
ALTER TABLE imports ADD CONSTRAINT imports_org_kind_day_seq_key UNIQUE (org_id, kind, batch_day, day_seq);

ALTER TABLE distribution_batches ADD COLUMN batch_day date;
ALTER TABLE distribution_batches ADD COLUMN day_seq integer;

WITH ranked AS (
  SELECT id,
    (created_at AT TIME ZONE 'Asia/Shanghai')::date AS d,
    row_number() OVER (
      PARTITION BY (created_at AT TIME ZONE 'Asia/Shanghai')::date
      ORDER BY id
    ) AS n
  FROM distribution_batches
)
UPDATE distribution_batches b SET batch_day = r.d, day_seq = r.n FROM ranked r WHERE b.id = r.id;

ALTER TABLE distribution_batches ALTER COLUMN batch_day SET NOT NULL;
ALTER TABLE distribution_batches ALTER COLUMN day_seq SET NOT NULL;
ALTER TABLE distribution_batches ADD CONSTRAINT distribution_batches_day_seq_key UNIQUE (batch_day, day_seq);
