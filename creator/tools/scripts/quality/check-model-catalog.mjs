#!/usr/bin/env node
/**
 * 校验模型目录中的每条记录都有文档、都能匹配到适配器，防止清单与文档漂移。
 */
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { readDocumentAnchors } from './document-anchors.mjs';

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const workspaceRoot = path.resolve(scriptDir, '../../..');

const catalog = JSON.parse(fs.readFileSync(path.join(workspaceRoot, 'src/shared/data/modelCatalog.json'), 'utf8'));
const mediaRoutes = fs.readFileSync(path.join(workspaceRoot, 'src/backend/internal/gateway/media_routing.go'), 'utf8');

function productionFamilies(functionName) {
  const body = mediaRoutes.match(new RegExp(`func ${functionName}\\([^]*?\\n\\}`))?.[0];
  if (!body) throw new Error(`Missing production model router: ${functionName}`);
  return [...body.matchAll(/return "([^"]+)"/g)].map(match => match[1]);
}

const adapterIds = new Set([
  ...productionFamilies('ImageModelFamily'),
  ...productionFamilies('VideoModelFamily'),
  'openai-chat',
]);

const blocks = catalog.models;
if (!Array.isArray(blocks) || blocks.length === 0) {
  console.error('[check:model-catalog] modelCatalog.json 缺少模型列表或列表为空');
  process.exit(1);
}

const errors = [];
const seen = new Set();
const checkedDocs = new Set();

for (const { id, adapter, docs } of blocks) {
  if (seen.has(id)) errors.push(`重复 id：${id}`);
  seen.add(id);

  if (!adapterIds.has(adapter)) {
    errors.push(`${id} 的 adapter「${adapter}」不在 Go 图像/视频路由或 openai-chat 中`);
  }

  if (checkedDocs.has(docs)) continue;
  checkedDocs.add(docs);
  const [documentPath, anchor] = docs.split('#');
  const abs = path.join(workspaceRoot, documentPath);
  if (anchor !== undefined) {
    if (!readDocumentAnchors(abs).has(anchor)) errors.push(`${id} 缺少文档章节：${docs}`);
    continue;
  }
  const dir = path.dirname(abs);
  const stem = path.basename(docs, '.md');
  const hasIndex = fs.existsSync(abs);
  const hasSpecs = fs.existsSync(dir)
    ? fs.readdirSync(dir).some((name) => name === `${stem}.md` || name.startsWith(`${stem}__`))
    : false;
  if (!hasIndex && !hasSpecs) {
    errors.push(`${id} 缺少文档：${docs}`);
  }
}

const selectionRules = catalog.selectionRules;
const selectableProfiles = new Map();
for (const { profile, pattern } of selectionRules) {
  if (profile !== 'voice' && !seen.has(profile)) errors.push(`模型筛选规则缺少能力档案：${profile}`);
  if (!pattern) {
    errors.push(`模型筛选规则缺少匹配表达式：${profile}`);
    continue;
  }
  const matcher = new RegExp(`^(?:${pattern})$`, 'i');
  if (profile !== 'voice') selectableProfiles.set(profile, selectableProfiles.get(profile) || matcher.test(profile));
}
for (const [profile, matched] of selectableProfiles) {
  if (!matched) errors.push(`模型筛选规则无法匹配自身档案：${profile}`);
}

if (errors.length > 0) {
  for (const msg of errors) console.error('[check:model-catalog] ' + msg);
  process.exit(1);
}

console.log(`[check:model-catalog] OK  ${blocks.length} 条模型，文档与适配器齐全`);
