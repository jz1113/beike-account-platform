import { readFileSync } from 'node:fs';
import { extname, relative } from 'node:path';
import { fileURLToPath } from 'node:url';
import { expect, it } from 'vitest';
import { walkSourceFiles, isTestFile } from './source-files.mjs';

const root = fileURLToPath(new URL('../../../', import.meta.url));
const sourceTypes = new Set(['.go', '.ts', '.tsx', '.js', '.mjs', '.json', '.yaml', '.yml', '.md', '.example']);
const retired = /social[_-]?(?:parse|cache|media|collection)|parse_product_or_social_url|\/api\/catalog\/styles\/parse-link|qiyun|external[_-]?scraper|\bapia\b|社媒(?:链接|采集|解析|图集)|奇云|小红书\s*[/／]\s*抖音链接解析/i;
const compatibility = new Map([
  ['src/backend/internal/assistant/runtime_stream_http.go', 'if name == "parse_product_or_social_url" {'],
  ['src/backend/internal/config/loader.go', 'case "EXTERNAL_SCRAPER_ID", "EXTERNAL_SCRAPER_SECRET", "QIYUN_APP_ID", "QIYUN_APP_KEY":'],
  ['src/shared/domain/assistant/tools/resultPresentation.ts', "return name === 'parse_product_or_social_url' ? 'parse_product_url' : name;"],
]);

it('keeps retired social collection out of source, shipped tools, contracts and configuration examples', () => {
  const violations: string[] = [];
  for (const folder of ['src', 'tools/configs', 'tools/deploy']) {
    for (const path of walkSourceFiles(fileURLToPath(new URL('../../../' + folder, import.meta.url)))) {
      const file = relative(root, path).replaceAll('\\', '/');
      if (isTestFile(file) || file.endsWith('_test.go') || !sourceTypes.has(extname(file))) continue;
      if (retired.test(file)) violations.push(file);
      readFileSync(path, 'utf8').split('\n').forEach((line, index) => {
        if (retired.test(line) && line.trim() !== compatibility.get(file)) {
          violations.push(`${file}:${index + 1}`);
        }
      });
    }
  }
  expect(violations).toEqual([]);
});
