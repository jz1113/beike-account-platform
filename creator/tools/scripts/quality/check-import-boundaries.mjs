/** Check imports and sibling directory cycles with exact file-edge exemptions. */
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import ts from 'typescript';
import { checkBaselineSet, readArchitectureBaseline } from './architecture-baseline.mjs';
import { boundaryViolations, featureOf, findFeatureDirectoryCycles } from './boundary-rules.mjs';
import { isTestFile, moduleReferences, walkSourceFiles } from './source-files.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');
const config = ts.readConfigFile(path.join(root, 'tsconfig.json'), ts.sys.readFile);
if (config.error) throw new Error(ts.flattenDiagnosticMessageText(config.error.messageText, '\n'));
const options = ts.parseJsonConfigFileContent(config.config, ts.sys, root).options;
const files = walkSourceFiles(path.join(root, 'src'))
  .filter(file => /\.[cm]?[jt]sx?$/.test(file) && !isTestFile(file) && !file.endsWith('.d.ts'));
const relative = file => path.relative(root, file).split(path.sep).join('/');
const edgeKey = ([from, to]) => `${from} -> ${to}`;
const keyed = edges => new Map(edges.map(edge => [edgeKey(edge), edge]));
const crossFeature = new Set();
const sharedStore = new Map();
const references = new Map();
const errors = [];
const inventory = process.argv.includes('--inventory');
const { current, previous } = inventory ? { current: { edges: [] } }
  : readArchitectureBaseline(root, 'tools/configs/import-boundary-baseline.json');
const allowed = new Set(current.edges);

function resolveAsset(from, specifier) {
  const [pathname] = specifier.split('?');
  const aliased = /^@(client|shared)\/(.+)$/.exec(pathname);
  const target = aliased ? path.resolve(root, 'src', aliased[1], aliased[2])
    : pathname.startsWith('.') ? path.resolve(path.dirname(from), pathname) : '';
  return target && fs.existsSync(target) ? target : '';
}

for (const absolute of files) {
  const source = ts.createSourceFile(absolute, fs.readFileSync(absolute, 'utf8'), ts.ScriptTarget.Latest, true);
  const from = relative(absolute);
  for (const specifier of moduleReferences(source)) {
    const resolved = ts.resolveModuleName(specifier, absolute, options, ts.sys).resolvedModule?.resolvedFileName
      || resolveAsset(absolute, specifier);
    const to = resolved ? relative(resolved) : '';
    const edge = [from, to];
    if (!resolved && /^@(client|shared|server)\//.test(specifier)) errors.push(`unresolved-source: ${from} -> ${specifier}`);
    for (const rule of boundaryViolations(from, to, specifier, allowed)) {
      if (rule === 'shared-no-store') sharedStore.set(edgeKey(edge), edge);
      else errors.push(`${rule}: ${from} -> ${to || specifier}`);
    }
    const sourceFeature = featureOf(from);
    const targetFeature = featureOf(to);
    if (sourceFeature && targetFeature && sourceFeature !== targetFeature) crossFeature.add(`${sourceFeature}->${targetFeature}`);
    if (to.startsWith('src/')) references.set(edgeKey(edge), edge);
  }
}
const cycles = findFeatureDirectoryCycles([...references.values()]);
const featureCycles = keyed(cycles.map(({ from, to }) => [from, to]));
const sortedEdges = edges => [...edges].sort(([a], [b]) => a < b ? -1 : a > b ? 1 : 0).map(([, edge]) => edge);
function checkEdges(observed, field, label) {
  const entries = current[field];
  if (!Array.isArray(entries) || entries.some(edge => !Array.isArray(edge) || edge.length !== 2 || edge.some(file => typeof file !== 'string'))) {
    errors.push(`${label}: invalid baseline entries`);
    return;
  }
  const allowedEdges = new Set(entries.map(edgeKey));
  if (allowedEdges.size !== entries.length) errors.push(`${label}: duplicate exemptions`);
  const earlier = previous?.[field];
  errors.push(...checkBaselineSet(new Set(observed.keys()), allowedEdges, earlier && new Set(earlier.map(edgeKey)), label));
}
if (inventory) {
  console.log(JSON.stringify({ sharedStore: sortedEdges(sharedStore), featureCycles: sortedEdges(featureCycles), cycles, references: [...references.values()] }));
} else {
  errors.push(...checkBaselineSet(crossFeature, allowed, previous?.edges && new Set(previous.edges), 'cross-feature'));
  if (!Array.isArray(current.sharedStore) || current.sharedStore.length !== 0 || Object.hasOwn(current, 'unlandedSharedStore')) {
    errors.push('shared-no-store: the sharedStore baseline must remain empty');
  }
  for (const edge of sharedStore.keys()) errors.push(`shared-no-store: ${edge}`);
  checkEdges(featureCycles, 'featureCycles', 'feature-directory-cycle');
}
if (errors.length) {
  console.error('Import boundary violations:\n' + [...new Set(errors)].join('\n'));
  process.exitCode = 1;
} else if (!inventory) {
  console.log(`Import boundary gate passed; ${files.length} source files; ${allowed.size} cross-feature exemptions, ${sharedStore.size} shared-to-store edges, ${featureCycles.size} cyclic feature file edges.`);
}
