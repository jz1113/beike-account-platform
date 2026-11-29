import { expect, it } from 'vitest';
import { checkBaselineSet, checkFileCaps } from './architecture-baseline.mjs';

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
