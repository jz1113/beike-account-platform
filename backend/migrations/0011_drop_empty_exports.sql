-- 没有导出账号的批次不保留。应用角色需要能删掉这类空记录。
DELETE FROM exports e
WHERE e.accepted = 0
  AND NOT EXISTS (SELECT 1 FROM export_items i WHERE i.export_id = e.id)
  AND NOT EXISTS (SELECT 1 FROM dedup_keys d WHERE d.export_id = e.id);
GRANT DELETE ON exports TO beike_app;
