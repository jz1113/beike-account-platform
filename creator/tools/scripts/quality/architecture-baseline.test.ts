import { execFileSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { expect, it, vi } from 'vitest';
import { checkBaselineSet, checkFileCaps, readArchitectureBaseline } from './architecture-baseline.mjs';

it('allows deleting exact obsolete exemptions', () => {
  const kept = new Set(['shared/a.ts -> store/a.ts']);
  const previous = new Set([...kept, 'shared/b.ts -> store/b.ts']);
  expect(checkBaselineSet(kept, kept, previous, 'imports')).toEqual([]);
});

it('rejects new edges, replacement exemptions, and stale entries', () => {
  const a = 'shared/a.ts -> store/a.ts';
  const b = 'shared/b.ts -> store/b.ts';
  const c = 'shared/c.ts -> store/c.ts';
  expect(checkBaselineSet(new Set([b, c]), new Set([a, b]), new Set([a]), 'imports')).toEqual([
    `imports: new violation ${c}`,
    `imports: remove stale exemption ${a}`,
    `imports: baseline cannot add ${b}`,
  ]);
});

it('rejects new oversized files and upward changes to historical line caps', () => {
  const previous = { 'a.go': 700, 'b.go': 600 };
  expect(checkFileCaps({ 'a.go': 690 }, { 'a.go': 690 }, previous, 'size')).toEqual([]);
  expect(checkFileCaps({ 'a.go': 701, 'c.go': 501 }, { 'a.go': 700, 'b.go': 601 }, previous, 'size')).toEqual([
    'size: a.go grew from 700 to 701 lines',
    'size: new violation c.go (501 lines)',
    'size: remove stale exemption b.go',
    'size: baseline cannot add or raise the line cap for b.go',
  ]);
});


it('从 Git 子目录比较创作模块的历史基线', () => {
  const root = mkdtempSync(join(tmpdir(), 'creator-git-baseline-'));
  const mod = join(root, 'creator');
  try {
    mkdirSync(mod);
    writeFileSync(join(root, 'baseline.json'), '[100]');
    writeFileSync(join(mod, 'baseline.json'), '[1]');
    execFileSync('git', ['init', '-q', root]);
    execFileSync('git', ['add', '.'], { cwd: root });
    execFileSync('git', ['-c', 'user.name=Test', '-c', 'user.email=test@example.invalid',
      '-c', 'commit.gpgsign=false', '-c', 'core.hooksPath=/dev/null', 'commit', '-qm', 'fixture'], { cwd: root });
    writeFileSync(join(mod, 'baseline.json'), '[2]');
    vi.stubEnv('BEIKE_ARCHITECTURE_BASE_REF', 'HEAD');
    expect(readArchitectureBaseline(mod, 'baseline.json')).toEqual({ previous: [1], current: [2] });
  } finally {
    vi.unstubAllEnvs();
    rmSync(root, { recursive: true, force: true });
  }
});
