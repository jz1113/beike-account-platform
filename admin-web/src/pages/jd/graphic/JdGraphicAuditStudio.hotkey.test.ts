import { describe, expect, it } from 'vitest';
import { shouldIgnoreAuditHotkey } from './JdGraphicAuditStudio';

describe('shouldIgnoreAuditHotkey', () => {
  it('allows hotkeys when focus is on normal page elements without overlays', () => {
    expect(
      shouldIgnoreAuditHotkey({
        targetTagName: 'DIV',
        isContentEditable: false,
        isInsideInputLike: false,
        modalOrDrawerOpen: false,
        hasDomOverlay: false,
        submitting: false,
      }),
    ).toBe(false);
  });

  it('ignores hotkeys when editing inputs, textareas, or contenteditable regions', () => {
    expect(shouldIgnoreAuditHotkey({ targetTagName: 'INPUT' })).toBe(true);
    expect(shouldIgnoreAuditHotkey({ targetTagName: 'textarea' })).toBe(true);
    expect(shouldIgnoreAuditHotkey({ targetTagName: 'SELECT' })).toBe(true);
    expect(shouldIgnoreAuditHotkey({ isContentEditable: true })).toBe(true);
    expect(shouldIgnoreAuditHotkey({ isInsideInputLike: true })).toBe(true);
  });

  it('ignores hotkeys when modifier keys, modals/drawers, or submitting are active', () => {
    expect(shouldIgnoreAuditHotkey({ metaKey: true })).toBe(true);
    expect(shouldIgnoreAuditHotkey({ ctrlKey: true })).toBe(true);
    expect(shouldIgnoreAuditHotkey({ altKey: true })).toBe(true);
    expect(shouldIgnoreAuditHotkey({ modalOrDrawerOpen: true })).toBe(true);
    expect(shouldIgnoreAuditHotkey({ hasDomOverlay: true })).toBe(true);
    expect(shouldIgnoreAuditHotkey({ submitting: true })).toBe(true);
  });
});
