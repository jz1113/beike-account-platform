-- 兼容旧程序的空性质认领流程。已标高价值的待认领档案只对供应商登记事务可见，
-- 旧版本回滚后，其按非空性质读取的列表和明细也不会看到这些跨机构档案。
ALTER POLICY org_scope ON quark_authorizations
  USING (
    scoped_org(org_id)
    OR nature=''
    OR (
      source='CUSTOMER' AND quark_id=''
      AND current_setting('app.quark_supplier_claim_lookup', true)='true'
    )
  )
  WITH CHECK (scoped_org(org_id));

-- 旧程序查不到高价值待认领档案时，阻止它另建同一主页的供应商档案。
CREATE FUNCTION guard_quark_pending_claim_insert() RETURNS trigger
LANGUAGE plpgsql
SET search_path = pg_catalog, public
SET app.quark_supplier_claim_lookup = 'true'
AS $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM public.quark_authorizations
    WHERE platform=NEW.platform AND url_key=NEW.url_key
      AND nature<>'' AND source='CUSTOMER' AND quark_id=''
  ) THEN
    RAISE EXCEPTION 'An existing authorization requires claim confirmation'
      USING ERRCODE='23505', CONSTRAINT='quark_pending_claim';
  END IF;
  RETURN NEW;
END;
$$;

CREATE TRIGGER quark_pending_claim_insert
BEFORE INSERT ON quark_authorizations
FOR EACH ROW
WHEN (
  NEW.source='SUPPLIER' AND NEW.url_key<>''
  AND current_setting('app.quark_supplier_claim_lookup', true) IS DISTINCT FROM 'true'
)
EXECUTE FUNCTION guard_quark_pending_claim_insert();
