#!/usr/bin/env node
/** Enforce import direction for explicit layers, using the compiler's import graph. */
import { spawnSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { resolveGo } from '../common/go-toolchain.mjs';

const root = fileURLToPath(new URL('../../..', import.meta.url));
const go = resolveGo();
const options = { cwd: root, encoding: 'utf8', env: { ...process.env, GOTOOLCHAIN: 'local' } };
const result = spawnSync(go, ['list', '-deps', '-f', '{{.ImportPath}}|{{.Standard}}|{{join .Imports ","}}', './src/backend/...'], options);
if (result.status !== 0) {
  process.stderr.write(result.stderr || result.stdout);
  process.exit(result.status || 1);
}
const prefix = 'beike.local/cloud/src/backend/internal/';
const errors = [];
let checked = 0;
const packages = result.stdout.trim().split('\n').map(row => row.split('|'));
const standard = new Set(packages.filter(([, std]) => std === 'true').map(([name]) => name));
for (const [name, , rawImports] of packages) {
  if (!name.startsWith(prefix)) continue;
  const source = name.slice(prefix.length);
  const layer = source.split('/')[1];
  const imports = rawImports.split(',').filter(Boolean);
  for (const dependency of imports.filter(value => value.startsWith(prefix))) {
    const target = dependency.slice(prefix.length);
    if (source.startsWith('mediajobs') && /^sales(\/|$)/.test(target)) {
      errors.push(`${source} -> ${target}: media jobs must use injected sales stages`);
    }
    if (source.startsWith('gateway') && /^(app|assistant|generate|mediajobs|relay|sales|system)(\/|$)/.test(target)) {
      errors.push(`${source} -> ${target}: gateway must stay independent of API orchestration`);
    }
  }
  if (!['domain', 'application', 'http'].includes(layer) && !source.startsWith('common/')) continue;
  checked += 1;
  for (const dependency of imports) {
    const target = dependency.replace(prefix, '');
    const local = dependency.startsWith(prefix);
    if (layer === 'domain' && ((local && !target.includes('/domain') && !target.startsWith('common/errors'))
      || /^(net\/http|database\/sql|os|os\/exec|log|log\/slog)$/.test(dependency)
      || (!local && dependency.split('/')[0].includes('.')))) errors.push(`${source} -> ${target}: domain must be pure`);
    if (layer === 'application' && (/^(net\/http|database\/sql|os|os\/exec)$/.test(dependency)
      || (local && (/^(app|platform|httpx)(\/|$)/.test(target) || /\/(http|client)(\/|$)/.test(target))))) errors.push(`${source} -> ${target}: inject a consumer-owned port`);
    if (layer === 'http' && (dependency === 'database/sql' || (local && target.startsWith('platform/')))) errors.push(`${source} -> ${target}: HTTP must call application services`);
    if (source.startsWith('common/') && (!(standard.has(dependency) || (local && target.startsWith('common/')))
      || dependency.startsWith('database/'))) errors.push(`${source} -> ${target}: common only permits non-database standard libraries and sibling common packages`);
  }
}
if (errors.length) {
  console.error(errors.join('\n'));
  process.exit(1);
}
console.log(`[go-architecture] ${checked} layered packages checked`);
const ast = spawnSync(go, ['run', 'tools/scripts/quality/go-http-boundaries.go'], options);
if (ast.status !== 0) {
  process.stderr.write(ast.stderr || ast.error?.message || 'Go AST scan failed');
  process.exit(ast.status || 1);
}
const { files, adapters, handlers, mixed } = JSON.parse(ast.stdout);
const baselinePath = new URL('../../configs/go-http-sql-baseline.json', import.meta.url);
const baseline = JSON.parse(readFileSync(baselinePath, 'utf8')).files;
if (!baseline || typeof baseline !== 'object' || Array.isArray(baseline) || Object.keys(baseline).length !== 0) {
  errors.push('go HTTP/SQL baseline must contain an empty files object');
}
for (const [file, entry] of Object.entries(mixed).sort(([a], [b]) => a.localeCompare(b))) {
  errors.push(`${file}: HTTP and database imports cannot coexist (${entry.imports.join(', ')})`);
}
if (errors.length) {
  console.error(errors.join('\n'));
  process.exit(1);
}
console.log(`[go-architecture] AST checked ${handlers} HTTP handlers, ${adapters} HTTP adapter files and the gateway model transport`);
console.log(`[go-architecture] ${files} non-platform Go files scanned, zero HTTP/SQL violations`);
