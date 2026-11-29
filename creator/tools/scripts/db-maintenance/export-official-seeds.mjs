#!/usr/bin/env node
/**
 * 从运行库的一致性快照导出官方提示词架构。
 */
import { execFileSync } from 'node:child_process';
import { existsSync, mkdirSync, renameSync, rmSync } from 'node:fs';
import { randomUUID } from 'node:crypto';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { resolveSqliteFile } from './sqlite-path.mjs';
import { createSqliteSnapshot } from './sqlite-snapshot.mjs';

const root = join(dirname(fileURLToPath(import.meta.url)), '../../..');

const py = `
import json, sqlite3, sys
db, recipes_path = sys.argv[1:]
import pathlib
con = sqlite3.connect(pathlib.Path(db).as_uri() + '?immutable=1', uri=True)
con.row_factory = sqlite3.Row

recipes = [dict(row) for row in con.execute("SELECT * FROM StyleRecipe WHERE workspaceId = ?", ("official",))]
official_recipes = [{
    "id": row["id"], "name": row["name"], "category": row.get("category") or "",
    "tag": row.get("tag") or "", "desc": row.get("desc") or "",
    "promptSnippet": row.get("promptSnippet") or "",
    "coverUrl": row.get("coverUrl"), "sampleImages": row.get("sampleImages"),
    "isFavorite": bool(row.get("isFavorite", True)),
} for row in recipes]
if any(not row["id"] or not row["name"] or not row["promptSnippet"] for row in official_recipes):
    raise ValueError("官方架构种子须有 id、名称和提示词正文")
if len({row["id"] for row in official_recipes}) != len(official_recipes):
    raise ValueError("官方架构种子 id 重复")
open(recipes_path, "w", encoding="utf-8").write(json.dumps(official_recipes, ensure_ascii=False, indent=2) + "\\n")
print(len(official_recipes))
`;

export function exportOfficialSeeds(dbPath, outputRoot = root) {
  if (!existsSync(dbPath)) throw new Error(`找不到数据库：${dbPath}`);
  const seedDir = join(outputRoot, 'src/shared/data');
  const backupDir = join(outputRoot, '.local/deploy-backup');
  mkdirSync(seedDir, { recursive: true });
  mkdirSync(backupDir, { recursive: true, mode: 0o700 });
  const stamp = new Date().toISOString().replace(/[:.]/g, '-');
  const snapshotPath = join(backupDir, `azhuo-${stamp}-${randomUUID()}.db`);
  createSqliteSnapshot(dbPath, snapshotPath);
  const recipesPath = join(seedDir, 'officialMasterRecipes.json');
  const suffix = `.${randomUUID()}.tmp`;
  const stagedRecipes = recipesPath + suffix;
  try {
    const recipeCount = Number(execFileSync(process.env.SQLITE_BACKUP_PYTHON || 'python3', ['-c', py, snapshotPath, stagedRecipes], { encoding: 'utf8' }).trim());
    renameSync(stagedRecipes, recipesPath);
    return { recipeCount, recipesPath, snapshotPath };
  } finally {
    rmSync(stagedRecipes, { force: true });
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const result = exportOfficialSeeds(resolveSqliteFile(process.argv[2] || process.env.AZHUO_DB_PATH));
  console.log(`已导出官方架构：${result.recipeCount} 条`);
  console.log(`架构：${result.recipesPath}`);
  console.log(`数据库备份：${result.snapshotPath}（不进 Git）`);
}
