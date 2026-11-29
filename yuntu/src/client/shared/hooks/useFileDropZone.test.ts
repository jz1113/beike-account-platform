import { describe, expect, it } from 'vitest';
import { hasFilesTransfer } from './useFileDropZone';

describe('hasFilesTransfer', () => {
  it('ignores non-file in-page drags such as text or URLs', () => {
    expect(hasFilesTransfer(null)).toBe(false);
    expect(hasFilesTransfer(undefined)).toBe(false);
    expect(
      hasFilesTransfer({
        types: ['text/plain', 'text/uri-list'],
        items: [{ kind: 'string' }],
        files: [],
      } as unknown as DataTransfer),
    ).toBe(false);
  });

  it('recognizes Finder or File drags via types, items, or files', () => {
    expect(
      hasFilesTransfer({
        types: ['Files'],
        items: [],
        files: [],
      } as unknown as DataTransfer),
    ).toBe(true);
    expect(
      hasFilesTransfer({
        types: [],
        items: [{ kind: 'file' }],
        files: [],
      } as unknown as DataTransfer),
    ).toBe(true);
    expect(
      hasFilesTransfer({
        types: [],
        items: [],
        files: [{ name: 'demo.png' }],
      } as unknown as DataTransfer),
    ).toBe(true);
  });
});
