import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { isTestFile, walkSourceFiles } from './source-files.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');
const threshold = 500;
const generatedContract = 'src/client/shared/api/openapi-types.ts';
const localeDictionary = /^src\/client\/shared\/i18n\/locales\/(?:[^/]+\/)*[a-z]{2}(?:-[A-Z]{2})?\.ts$/;
const production = /\.(?:[cm]?[jt]sx?|go|py|css|wgsl|html|sh|ps1|sql|bat|command)$/;
const fixtures = /(?:^|\/)(?:testdata|vendor)(?:\/|$)|\.test-support\.[cm]?[jt]sx?$|_test\.go$|\.d\.ts$/;
const observed = {};
const sources = ['src', 'tools', '.github'].flatMap(dir => walkSourceFiles(path.join(root, dir)));
const rootSources = fs.readdirSync(root, { withFileTypes: true })
  .filter(entry => entry.isFile() && production.test(entry.name));
sources.push(...rootSources.map(entry => path.join(root, entry.name)));
for (const absolute of sources) {
  const file = path.relative(root, absolute).split(path.sep).join('/');
  if (!production.test(file) || fixtures.test(file) || isTestFile(file) || file === generatedContract || localeDictionary.test(file)) continue;
  const text = fs.readFileSync(absolute, 'utf8');
  const lines = text.split('\n').length - Number(!text || text.endsWith('\n'));
  if (lines > threshold) observed[file] = lines;
}
if (process.argv.includes('--inventory')) {
  console.log(JSON.stringify({ files: observed }, null, 2));
} else {
  const baseline = JSON.parse(fs.readFileSync(path.join(root, 'tools/configs/source-size-baseline.json'), 'utf8'));
  const errors = Object.entries(observed).map(([file, lines]) => `source line cap > ${threshold}: ${file} has ${lines} physical lines`);
  if (!baseline.files || Array.isArray(baseline.files) || typeof baseline.files !== 'object' || Object.keys(baseline.files).length) {
    errors.push('source-size-baseline.json must contain an empty files object');
  }
  if (errors.length) {
    console.error(errors.join('\n'));
    process.exitCode = 1;
  } else {
    console.log(`[architecture-lines] All production source files meet the ${threshold}-line cap.`);
  }
}
