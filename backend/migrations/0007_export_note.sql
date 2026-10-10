-- 导出批次描述，和导出时间一起用来分辨历史文件。
ALTER TABLE exports ADD COLUMN IF NOT EXISTS note text NOT NULL DEFAULT '';
