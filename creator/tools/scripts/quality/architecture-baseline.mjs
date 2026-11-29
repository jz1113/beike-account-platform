import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';

function git(root, args) {
  return spawnSync('git', args, { cwd: root, encoding: 'utf8' });
}

export function readArchitectureBaseline(root, file) {
  const current = JSON.parse(fs.readFileSync(path.join(root, file), 'utf8'));
  const configured = process.env.BEIKE_ARCHITECTURE_BASE_REF?.trim();
  const ref = configured && !/^0+$/.test(configured) ? configured : 'HEAD';
  const checkout = git(root, ['rev-parse', '--is-inside-work-tree']);
  if (checkout.status !== 0 || checkout.stdout.trim() !== 'true') {
    if (ref !== 'HEAD') throw new Error(`Cannot compare architecture baseline to ${ref} outside the Git checkout`);
    return { current, previous: undefined };
  }
  const revision = git(root, ['rev-parse', '--verify', '--end-of-options', `${ref}^{commit}`]);
  if (revision.status !== 0) throw new Error(`Cannot resolve architecture baseline reference ${ref}`);
  const sha = revision.stdout.trim();
  const tree = git(root, ['ls-tree', sha, '--', file]);
  if (tree.status !== 0) throw new Error(`Cannot inspect ${file} at ${sha}: ${tree.stderr.trim()}`);
  if (!tree.stdout) return { current, previous: undefined };
  // 路径相对于当前模块，在独立仓库和一体化仓库中都能读取相同的基线。
  const blob = git(root, ['show', `${sha}:./${file}`]);
  if (blob.status !== 0) throw new Error(`Cannot read ${file} at ${sha}: ${blob.stderr.trim()}`);
  return { current, previous: JSON.parse(blob.stdout) };
}

export function checkBaselineSet(observed, current, previous, label) {
  const errors = [];
  for (const key of observed) {
    if (!current.has(key)) errors.push(`${label}: new violation ${key}`);
  }
  for (const key of current) {
    if (!observed.has(key)) errors.push(`${label}: remove stale exemption ${key}`);
    if (previous && !previous.has(key)) errors.push(`${label}: baseline cannot add ${key}`);
  }
  return errors;
}

export function checkFileCaps(observed, current, previous, label) {
  const errors = [];
  for (const [file, lines] of Object.entries(observed)) {
    if (!Object.hasOwn(current, file)) errors.push(`${label}: new violation ${file} (${lines} lines)`);
    else if (lines > current[file]) errors.push(`${label}: ${file} grew from ${current[file]} to ${lines} lines`);
  }
  for (const [file, cap] of Object.entries(current)) {
    if (!Number.isInteger(cap) || cap < 1) errors.push(`${label}: invalid line cap for ${file}`);
    if (!Object.hasOwn(observed, file)) errors.push(`${label}: remove stale exemption ${file}`);
    if (previous && (!Object.hasOwn(previous, file) || cap > previous[file])) {
      errors.push(`${label}: baseline cannot add or raise the line cap for ${file}`);
    }
  }
  return errors;
}
