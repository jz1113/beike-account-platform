import { describe, expect, it, vi } from 'vitest';
import { getRefMediaIdentity } from '@client/shared/media/refMediaRegistry';
import { formatSubjectMention } from '@shared/domain/prompts/prompt-engine/mentions';
import type { SubjectItem } from './promptBarConstants';
import { extractCaretOffsetFromDOM, extractTextBeforeCaret, extractTextFromDOM, formatMentionDisplayLabel, insertPastedTextWithMentions } from './promptMentionDom';
import { resolveSubjectByMention } from './promptMentions';

describe('promptMentions & inline pill utilities', () => {
  const subjects: SubjectItem[] = [
    {
      id: 'assistant-canvas-node:shot-1',
      name: '节点1',
      displayLabel: '图片节点 2 - 副本',
      url: 'https://cdn.example/shot1.png',
      thumbnailUrl: 'https://cdn.example/shot1.png',
      nodeKind: 'image',
      plainToken: true,
    },
    {
      id: 'canvas-node:ref-6',
      name: '图片6',
      url: 'https://cdn.example/scene6.png',
      nodeKind: 'image',
    },
  ];

  it('resolves plainToken @节点N and canvas-node mentions accurately', () => {
    expect(resolveSubjectByMention('@节点1', subjects)?.displayLabel).toBe('图片节点 2 - 副本');
    expect(
      resolveSubjectByMention(formatSubjectMention('canvas-node:ref-6', '图片6'), subjects, [
        'https://cdn.example/scene6.png',
      ])?.name,
    ).toBe('图片6');
  });

  it('formats standard mention labels with a readable space before index', () => {
    expect(formatMentionDisplayLabel('图片6')).toBe('图片 6');
    expect(formatMentionDisplayLabel('视频1')).toBe('视频 1');
    expect(formatMentionDisplayLabel('海岸参考')).toBe('海岸参考');
  });

  it('computes global flat-text caret offset across skill pills, text nodes, and mention pills', () => {
    vi.stubGlobal('Node', { TEXT_NODE: 3, ELEMENT_NODE: 1 });
    try {
      type MockDomNode = {
        nodeType: number;
        tagName?: string;
        textContent?: string;
        childNodes: MockDomNode[];
        hasAttribute?: (k: string) => boolean;
        getAttribute?: (k: string) => string | null;
        contains?: (target: unknown) => boolean;
      };
      const makeEl = (tagName: string, attrs: Record<string, string> = {}, children: MockDomNode[] = []): MockDomNode => {
        const node: MockDomNode = {
          nodeType: 1,
          tagName,
          childNodes: children,
          hasAttribute: (k: string) => Object.prototype.hasOwnProperty.call(attrs, k),
          getAttribute: (k: string) => (Object.prototype.hasOwnProperty.call(attrs, k) ? attrs[k] : null),
          contains(target: unknown): boolean {
            if (target === node) return true;
            return children.some((child) => (child.contains ? child.contains(target) : child === target));
          },
        };
        return node;
      };
      const makeText = (textContent: string): MockDomNode => ({ nodeType: 3, textContent, childNodes: [] });

      const skillPill = makeEl('SPAN', { 'data-skill-name': '导演分镜' });
      const middleText = makeText('\u00A0画一只@猫 后缀');
      const mediaId = getRefMediaIdentity('https://cdn.example/scene6.png');
      const mentionPill = makeEl('SPAN', { 'data-mention-media-id': mediaId, 'data-mention-name': '图片6' });
      const editor = makeEl('DIV', {}, [skillPill, middleText, mentionPill]) as unknown as HTMLElement;

      // 光标位于 middleText 中 "@猫" 之后（局部 offset = 6，即 "\u00A0画一只@猫".length）
      vi.stubGlobal('window', {
        getSelection: () => ({
          rangeCount: 1,
          anchorNode: middleText,
          getRangeAt: () => ({ startContainer: middleText, startOffset: 6 }),
        }),
      });

      const fullText = extractTextFromDOM(editor);
      const caretOffset = extractCaretOffsetFromDOM(editor);
      expect(fullText.slice(0, caretOffset)).toBe('#[skill:导演分镜] 画一只@猫');
      expect(extractTextBeforeCaret(editor)).toBe('#[skill:导演分镜] 画一只@猫');
      expect(fullText.slice(caretOffset)).toBe(` 后缀${formatSubjectMention(mediaId, '图片6')}`);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('inserts pasted text with #[skill:...] pills using DOM nodes', () => {
    const inserted: unknown[] = [];
    const makeNode = (kind: string, textContent = ''): Record<string, unknown> => ({
      nodeType: kind === 'text' ? 3 : 1,
      tagName: kind === 'text' ? undefined : 'SPAN',
      textContent,
      dataset: {},
      style: {},
      className: '',
      childNodes: [] as unknown[],
      setAttribute(k: string, v: string) {
        (this as Record<string, Record<string, string>>).attrs = { ...(this as Record<string, Record<string, string>>).attrs, [k]: v };
      },
      getAttribute(k: string) {
        return (this as Record<string, Record<string, string>>).attrs?.[k] ?? null;
      },
      hasAttribute(k: string) {
        return Boolean((this as Record<string, Record<string, string>>).attrs && k in (this as Record<string, Record<string, string>>).attrs);
      },
      append(...nodes: unknown[]) {
        (this.childNodes as unknown[]).push(...nodes);
      },
      appendChild(node: unknown) {
        (this.childNodes as unknown[]).push(node);
        return node;
      },
    });
    const fakeRange = {
      startContainer: null as unknown,
      startOffset: 0,
      deleteContents: vi.fn(),
      selectNodeContents: vi.fn(),
      collapse: vi.fn(),
      insertNode: vi.fn((n: unknown) => inserted.push(n)),
      setStartAfter: vi.fn(),
    };
    vi.stubGlobal('document', {
      createElement: () => makeNode('el'),
      createElementNS: () => makeNode('svg'),
      createTextNode: (text: string) => makeNode('text', text),
      createRange: () => fakeRange,
    });
    vi.stubGlobal('window', {
      getSelection: () => ({
        rangeCount: 1,
        anchorNode: editor,
        getRangeAt: () => fakeRange,
        removeAllRanges: vi.fn(),
        addRange: vi.fn(),
      }),
    });
    const editor = {
      nodeType: 1,
      childNodes: [] as unknown[],
      focus: vi.fn(),
      contains: () => true,
      hasAttribute: () => false,
    } as unknown as HTMLElement;

    try {
      insertPastedTextWithMentions(editor, '请用 #[skill:导演分镜] 生成', () => null);
      const skillEl = inserted.find((n) => typeof (n as { getAttribute?: (k: string) => string | null }).getAttribute === 'function'
        && (n as { getAttribute: (k: string) => string | null }).getAttribute('data-skill-name') === '导演分镜');
      expect(skillEl).toBeTruthy();
    } finally {
      vi.unstubAllGlobals();
    }
  });
});
