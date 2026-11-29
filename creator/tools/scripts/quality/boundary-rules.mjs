import { isBuiltin } from 'node:module';

const inTree = (file, directory) => file.startsWith(`${directory}/`);
const isPackage = (specifier, name) => specifier === name || specifier.startsWith(`${name}/`);
export function featureOf(file) {
  return /^src\/client\/features\/([^/]+)\//.exec(file)?.[1] || null;
}

/** File topology rules; applied equally to imports, exports and literal lazy imports. */
export function boundaryViolations(from, to, specifier, allowed = new Set()) {
  const errors = [];
  const web = inTree(from, 'src/client');
  const shared = inTree(from, 'src/shared');
  const domain = inTree(from, 'src/shared/domain');
  const contracts = inTree(from, 'src/shared/contracts');
  const serverOnly = inTree(to, 'src/backend') || inTree(to, 'database')
    || ['@server', '@prisma/client', 'prisma', 'sharp', 'aws-sdk', '@aws-sdk'].some(name => isPackage(specifier, name));
  if ((web || shared) && (isBuiltin(specifier) || serverOnly)) errors.push('browser-safe');
  if (shared && (inTree(to, 'src/client') || inTree(to, 'src/backend'))) errors.push('shared-no-runtime');
  if (domain && ['react', 'react-dom'].some(name => isPackage(specifier, name))) errors.push('domain-no-react');
  if (domain && inTree(to, 'src/shared') && !inTree(to, 'src/shared/domain') && !(inTree(to, 'src/shared/data') && to.endsWith('.json'))) errors.push('domain-is-independent');
  if (contracts && inTree(to, 'src/shared') && !inTree(to, 'src/shared/contracts')) errors.push('contracts-stay-thin');
  if (inTree(from, 'src/client/shared') && inTree(to, 'src/client/features')) errors.push('shared-no-features');
  if (inTree(from, 'src/client/shared') && inTree(to, 'src/client/store')) errors.push('shared-no-store');
  if (inTree(from, 'src/client/shared') && inTree(to, 'src/client/app')) errors.push('shared-no-app');
  const canvas = 'src/client/features/canvas';
  if (inTree(from, canvas) && inTree(to, canvas)) {
    if (inTree(from, `${canvas}/model`) && !inTree(to, `${canvas}/model`)) errors.push('canvas-model-is-independent');
    if (inTree(from, `${canvas}/store`) && !inTree(to, `${canvas}/store`) && !inTree(to, `${canvas}/model`)) {
      errors.push('canvas-store-only-model');
    }
    if (inTree(from, `${canvas}/application`) && !['application', 'model', 'store'].some(layer => inTree(to, `${canvas}/${layer}`))) {
      errors.push('canvas-application-layer');
    }
    if (inTree(from, `${canvas}/components/stage`) && inTree(to, `${canvas}/components/nodes`)) {
      errors.push('canvas-stage-receives-node-renderer');
    }
    if (inTree(from, `${canvas}/components/video`) && inTree(to, `${canvas}/components/stage`)) {
      errors.push('canvas-video-no-stage');
    }
  }
  if (inTree(from, 'src/client/shared/models') && inTree(to, 'src/client/shared/prompt-bar')) {
    errors.push('shared-models-no-prompt-bar');
  }
  if (inTree(from, 'src/shared/domain/model-registry') && inTree(to, 'src/shared/domain') && !inTree(to, 'src/shared/domain/model-registry')) {
    errors.push('model-registry-leaf-only');
  }
  if (
    (inTree(from, 'src/shared/domain/models') && inTree(to, 'src/shared/domain/media'))
    || (inTree(from, 'src/shared/domain/media') && inTree(to, 'src/shared/domain/models'))
  ) {
    errors.push('domain-models-media-acyclic');
  }
  const modelFeature = /^src\/client\/features\/([^/]+)\/model\//.exec(from)?.[1];
  const featureUI = /^src\/client\/features\/[^/]+\/(hooks|components|views|pages)\//.test(to)
    || /^src\/client\/features\/[^/]+\/[^/]+\.[jt]sx$/.test(to);
  if (modelFeature && featureUI) {
    errors.push('feature-model-no-ui');
  }
  if (modelFeature && /^src\/client\/features\/[^/]+\/(application|api|store)\//.test(to)) {
    errors.push('feature-model-no-runtime');
  }
  if (modelFeature && /^src\/client\/shared\/(api|models|telemetry)\//.test(to)) {
    errors.push('feature-model-no-adapters');
  }
  const sourceFeature = featureOf(from), targetFeature = featureOf(to);
  if (sourceFeature && targetFeature && sourceFeature !== targetFeature && !allowed.has(`${sourceFeature}->${targetFeature}`)) {
    errors.push(`cross-feature:${sourceFeature}->${targetFeature}`);
  }
  return errors;
}

function siblingDirectories(from, to) {
  const feature = featureOf(from);
  if (!feature || feature !== featureOf(to)) return;
  const left = from.split('/').slice(0, -1);
  const right = to.split('/').slice(0, -1);
  let common = 4;
  while (common < left.length && common < right.length && left[common] === right[common]) common++;
  if (common === left.length || common === right.length) return;
  return [left.slice(0, common + 1).join('/'), right.slice(0, common + 1).join('/')];
}

function reaches(graph, from, target) {
  const pending = [from];
  const visited = new Set();
  while (pending.length) {
    const dir = pending.pop();
    if (dir === target) return true;
    if (visited.has(dir)) continue;
    visited.add(dir);
    for (const next of graph.get(dir) || []) pending.push(next);
  }
  return false;
}

/** Find participating file edges in the graph of sibling directories at each feature level. */
export function findFeatureDirectoryCycles(edges) {
  const graph = new Map();
  const grouped = [];
  for (const [from, to] of edges) {
    const dirs = siblingDirectories(from, to);
    if (!dirs) continue;
    const [source, target] = dirs;
    if (!graph.has(source)) graph.set(source, new Set());
    graph.get(source).add(target);
    grouped.push({ from, to, source, target });
  }
  const cyclic = new Map();
  return grouped.filter(({ source, target }) => {
    const key = `${source} -> ${target}`;
    if (!cyclic.has(key)) cyclic.set(key, reaches(graph, target, source));
    return cyclic.get(key);
  });
}
