import { describe, expect, it } from 'vitest';
import { getRefMediaIdentity } from '@client/shared/media/refMediaRegistry';
import { formatSubjectMention } from '@shared/domain/prompts/prompt-engine/mentions';
import { formatCanvasNodeReadableTitle } from './canvasNodeTitle';
import { remapPromptMediaMentions } from './canvasReferenceRemap';

describe('remapPromptMediaMentions', () => {
  const imgA = 'https://cdn.example/a.png';
  const imgB = 'https://cdn.example/b.png';
  const imgC = 'https://cdn.example/c.png';
  const vidA = 'https://cdn.example/clip1.mp4';

  it('swaps @图片1 and @图片2 atomically in a single pass without cascading overwrite', () => {
    const prompt = '让 @图片1 的人物站在 @图片2 的街道中央，保留 @文本1 的台词';
    const remapped = remapPromptMediaMentions(prompt, [imgA, imgB], [imgB, imgA]);
    expect(remapped).toBe('让 @图片2 的人物站在 @图片1 的街道中央，保留 @文本1 的台词');
  });

  it('rotates 3 image slots accurately when moving the last reference to the front', () => {
    const prompt = '前景 @图片1，中景 @图片2，远景 @图片3';
    const remapped = remapPromptMediaMentions(prompt, [imgA, imgB, imgC], [imgC, imgA, imgB]);
    expect(remapped).toBe('前景 @图片2，中景 @图片3，远景 @图片1');
  });

  it('shifts surviving slot numbers down and safely unwraps removed reference tokens on deletion', () => {
    const prompt = '参考 @图片1 的构图与 @图片2 的服装';
    const remapped = remapPromptMediaMentions(prompt, [imgA, imgB], [imgB]);
    expect(remapped).toBe('参考 图片1 的构图与 @图片1 的服装');
  });

  it('remaps composite @[mediaId,"图片N"] tokens and canvas-node tokens consistently', () => {
    const idA = getRefMediaIdentity(imgA);
    const prompt = `融合 ${formatSubjectMention(idA, '图片1')} 与 ${formatSubjectMention('canvas-node:n2', '图片2')}`;
    const nodeMap = new Map([['n2', imgB]]);
    const remapped = remapPromptMediaMentions(prompt, [imgA, imgB], [imgB, imgA], { nodeIdToUrl: nodeMap });
    expect(remapped).toBe(`融合 ${formatSubjectMention(idA, '图片2')} 与 ${formatSubjectMention('canvas-node:n2', '图片1')}`);
  });

  it('handles mixed image and video modality numbering', () => {
    const prompt = '角色取自 @图片1，动作取自 @视频1，场景取自 @图片2';
    const remapped = remapPromptMediaMentions(prompt, [imgA, vidA, imgB], [imgB, vidA, imgA]);
    expect(remapped).toBe('角色取自 @图片2，动作取自 @视频1，场景取自 @图片1');
  });
});

describe('formatCanvasNodeReadableTitle', () => {
  it('replaces raw 32-char hex hashes and preserves copy suffixes', () => {
    expect(formatCanvasNodeReadableTitle('294bdd47ce11665d6b0113f7d8a978f3', 'image', 1)).toBe('图片节点 1');
    expect(formatCanvasNodeReadableTitle('294bdd47ce11665d6b0113f7d8a978f3 - 副本', 'image', 2)).toBe('图片节点 2 - 副本');
    expect(formatCanvasNodeReadableTitle('a1b2c3d4-e5f6-7890-abcd-ef1234567890.mp4', 'video', 3)).toBe('视频节点 3');
  });

  it('preserves meaningful user titles unchanged', () => {
    expect(formatCanvasNodeReadableTitle('海岸参考', 'image', 1)).toBe('海岸参考');
    expect(formatCanvasNodeReadableTitle('镜头笔记', 'text', 1)).toBe('镜头笔记');
  });
});
