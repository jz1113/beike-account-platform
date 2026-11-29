import { afterEach, expect, it, vi } from 'vitest';
import { loadPromptBarUploads, readAgentAttachment, snapshotAgentDocuments } from './agentAttachments';
import {
  clearRefMediaRegistry,
  getRefMediaIdentity,
  registerRefMedia,
  resolveRefMediaFile,
  resolveRefMediaIdentity,
  unregisterRefMedia,
} from '@client/shared/media/refMediaRegistry';
import { parseAgentAttachments } from '@client/shared/media/agentArtifact';
import { sanitizeTaskForStorage } from '@client/store/persist/generation';
import type { GenerationTask } from '@client/store/appStoreTypes';

vi.mock('@client/shared/api/apiClient', () => ({ apiFetch: vi.fn() }));
afterEach(() => vi.clearAllMocks());

it('restores the complete document after upload registry IDs are lost on reload', async () => {
  const text = '正文'.repeat(6000);
  const { agentUrls } = await loadPromptBarUploads([new File([text], 'brief.txt')], true);
  const documents = snapshotAgentDocuments(agentUrls).map(item => ({ ...item, id: 'agent-file:restored' }));
  const task: GenerationTask = { id: 'agent-task-doc', title: '', prompt: '分析', model: 'chat', size: '-', quality: 'high',
    status: 'SUCCESS', progress: '100%', useReferenceImage: true, mediaType: 'agent', referenceImages: ['agent-file:restored'], agentDocuments: documents };
  const restored = JSON.parse(JSON.stringify(sanitizeTaskForStorage(task)));
  expect(parseAgentAttachments(restored)).toEqual([expect.objectContaining({ name: 'brief.txt', textSnippet: text })]);
});

it('rejects audio instead of creating a metadata-only attachment', async () => {
  const result = await loadPromptBarUploads([new File(['audio'], 'voice.mp3', { type: 'audio/mpeg' })], true);
  expect(result.agentUrls).toEqual([]);
  expect(result.errors).toEqual([expect.stringContaining('voice.mp3：Agent 暂不支持音频附件')]);
});

it('bounds agent attachment metadata cache with LRU eviction', async () => {
  const files = Array.from({ length: 66 }, (_, i) => new File([`doc-${i}`], `doc-${i}.txt`, { type: 'text/plain' }));
  const firstBatch = await loadPromptBarUploads(files.slice(0, 64), true);
  // 访问首条使其刷新 LRU 顺序，随后新增 2 条应淘汰第 2、3 条而非首条。
  expect(readAgentAttachment(firstBatch.agentUrls[0])?.name).toBe('doc-0.txt');
  await loadPromptBarUploads(files.slice(64), true);
  expect(readAgentAttachment(firstBatch.agentUrls[0])?.name).toBe('doc-0.txt');
  expect(readAgentAttachment(firstBatch.agentUrls[1])).toBeUndefined();
  expect(readAgentAttachment(firstBatch.agentUrls[2])).toBeUndefined();
});

it('revokes evicted and unregistered blob URLs and clears identity mappings in refMediaRegistry', () => {
  clearRefMediaRegistry();
  const revokeSpy = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {});
  try {
    const firstId = getRefMediaIdentity('blob:ref-0');
    for (let i = 0; i < 129; i += 1) {
      registerRefMedia(`blob:ref-${i}`, new File(['x'], `f-${i}.png`, { type: 'image/png' }));
      if (i === 50) {
        // 读取第 1 条（blob:ref-1）以刷新 LRU，后续溢出应先淘汰 blob:ref-0。
        resolveRefMediaFile('blob:ref-1');
      }
    }
    expect(revokeSpy).toHaveBeenCalledWith('blob:ref-0');
    expect(resolveRefMediaIdentity(firstId)).toBeUndefined();
    expect(resolveRefMediaFile('blob:ref-1')).toBeDefined();

    revokeSpy.mockClear();
    unregisterRefMedia('blob:ref-1');
    expect(revokeSpy).toHaveBeenCalledWith('blob:ref-1');
  } finally {
    clearRefMediaRegistry();
    revokeSpy.mockRestore();
  }
});
