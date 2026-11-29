import { studioChannels } from '@client/features/canvas/application/studioGeneration';
import { apiFetch } from '@client/shared/api/apiClient';
import { getGatewayClientOverrides,getModelCredentials } from '@client/shared/api/gatewayClient';
import { recordChatTokens } from '@client/shared/utils/modelUsage';
import { isValidElement,type ReactNode } from 'react';
import { afterEach,beforeEach,expect,it,vi } from 'vitest';
import type { CanvasNode } from '../../model/types';
import { saveCanvasProjects } from '../../store/useCanvasStore';
import { CanvasAudioNode } from './CanvasAudioNode';

const state = vi.hoisted(() => ({ update: vi.fn(), cleanups: [] as Array<() => void> }));
vi.mock('react', async original => ({ ...await original<typeof import('react')>(),
  useState: (initial: unknown) => [initial, vi.fn()], useRef: (current: unknown) => ({ current }),
  useMemo: (factory: () => unknown) => factory(),
  useContext: () => null,
  useEffect: (setup: () => (() => void) | undefined) => { const cleanup = setup(); if (cleanup) state.cleanups.push(cleanup); },
}));
vi.mock('@client/shared/api/apiClient', () => ({ apiFetch: vi.fn(), proxyMediaUrl: (url: string) => url }));
vi.mock('@client/shared/i18n', async original => {
  const i18n = await original<typeof import('@client/shared/i18n')>();
  return { ...i18n, useI18n: () => ({ t: i18n.t }) };
});
vi.mock('@client/shared/api/gatewayClient', async importOriginal => ({ ...await importOriginal<typeof import('@client/shared/api/gatewayClient')>(),
  getGatewayClientHeaders: () => ({}),
  getGatewayClientOverrides: vi.fn(() => ({})),
  getModelCredentials: vi.fn(() => ({})),
}));
vi.mock('@client/shared/utils/modelUsage', async original => ({ ...await original<typeof import('@client/shared/utils/modelUsage')>(), recordChatTokens: vi.fn() }));
vi.mock("@client/features/canvas/application/studioGeneration", () => ({
  studioChannels: vi.fn(() => [{ id: 'voice', kind: 'voice', route: 'original', modelId: 'speech-2.8-hd' }]),
}));
vi.mock('../../store/useCanvasStore', () => ({ useCanvasStore: (select: (store: { updateNode: typeof state.update }) => unknown) => select({ updateNode: state.update }), saveCanvasProjects: vi.fn() }));
let node: CanvasNode;
function generate(sources: CanvasNode[] = []) {
  const tree = CanvasAudioNode({ node, nodes: [node, ...sources], projectId: 'legacy-project', selected: true }) as ReactNode;
  function button(value: ReactNode): (() => Promise<void>) | undefined {
    if (Array.isArray(value)) return value.map(button).find(Boolean);
    if (!isValidElement<{ children?: ReactNode; 'aria-label'?: string; onClick?: (event: { stopPropagation: () => void }) => Promise<void> }>(value)) return;
    if (value.type === 'button' && value.props['aria-label'] === '生成音频' && value.props.onClick) {
      return () => value.props.onClick!({ stopPropagation: () => {} });
    }
    return button(value.props.children);
  }
  const click = button(tree);
  if (!click) throw Error('配音生成按钮不存在');
  return click;
}
beforeEach(() => {
  vi.clearAllMocks(); state.cleanups.length = 0;
  const rows = new Map<string, string>([['beike_workspace_secret', 'original-workspace-secret-'.repeat(3)]]);
  vi.stubGlobal('localStorage', { getItem: (key: string) => rows.get(key) ?? null, setItem: (key: string, value: string) => rows.set(key, value) });
  vi.stubGlobal('window', {});
  vi.stubGlobal('navigator', { locks: { request: async (_key: string, _options: unknown, callback: () => unknown) => callback() } });
  node = { id: 'audio', type: 'audio', content: '朗读文字', x: 0, y: 0, width: 200, height: 200, createdAt: 1 };
  state.update.mockImplementation((_project: string, _node: string, patch: Partial<CanvasNode>) => { node = { ...node, ...patch }; });
  vi.mocked(saveCanvasProjects).mockResolvedValue(undefined);
});

it('uses the current connected narration on reopen and keeps explicit local edits', async () => {
  const script: CanvasNode = { ...node, id: 'script', type: 'note', content: '新版旁白' };
  node = { ...node, referenceNodeIds: [script.id], content: '旧版旁白' };
  vi.mocked(apiFetch).mockResolvedValue(Response.json({ success: true, audioUrl: '/voice.mp3' }));
  await generate([script])();
  expect(JSON.parse(String(vi.mocked(apiFetch).mock.calls[0][1]?.body)).prompt).toBe('新版旁白');
  node = { ...node, content: '明确写入的旁白', specialized: { audioTextOverride: true } };
  vi.mocked(apiFetch).mockImplementation(async () => Response.json({ success: true, audioUrl: '/voice.mp3' }));
  await generate([script])();
  expect(JSON.parse(String(vi.mocked(apiFetch).mock.calls.at(-1)?.[1]?.body)).prompt).toBe('明确写入的旁白');
});
afterEach(() => { vi.unstubAllGlobals(); });

it('S10 legacy audio nodes recover a lost first response with the original operation and retain normal usage accounting', async () => {
  vi.mocked(apiFetch).mockRejectedValueOnce(Error('response lost'));
  await generate()();
  const id = node.speechOperationId;
  expect(node).toMatchObject({ status: 'error', speechRecoveryRequired: true, taskId: id });
  vi.mocked(apiFetch).mockResolvedValueOnce(Response.json({ success: true, audioUrl: '/recovered.mp3', usage: { totalTokens: 7 } }));
  await generate()();
  expect(node).toMatchObject({ status: 'success', audioUrl: '/recovered.mp3', speechOperationId: id, speechRecoveryRequired: false });
  expect(vi.mocked(apiFetch).mock.calls.map(([, init]) => init?.method || 'GET')).toEqual(['POST', 'GET']);
  expect(vi.mocked(apiFetch).mock.calls[1][0]).toBe('/api/generate/audio?taskKey=' + id + '&closeMissing=true');
  expect(recordChatTokens).toHaveBeenCalledWith(expect.objectContaining({ operationId: id, usage: expect.objectContaining({ totalTokens: 7 }) }));
});

it('S10 synchronous repeated legacy clicks submit once; unmount abort keeps the saved operation recoverable', async () => {
  vi.mocked(apiFetch).mockImplementationOnce((_url, init) => new Promise((_resolve, reject) => {
    init?.signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')));
  }));
  const click = generate();
  const first = click(), duplicate = click();
  await duplicate;
  await vi.waitFor(() => expect(apiFetch).toHaveBeenCalledOnce());
  expect(node.speechOperationId).toBeTruthy();
  state.cleanups.forEach(cleanup => cleanup());
  await first;
  expect(node.speechRecoveryRequired).toBe(true);
  vi.mocked(apiFetch).mockResolvedValueOnce(Response.json({ success: true, audioUrl: '/reopened.mp3' }));
  await generate()();
  expect(vi.mocked(apiFetch).mock.calls.map(([, init]) => init?.method || 'GET')).toEqual(['POST', 'GET']);
  expect(node.audioUrl).toBe('/reopened.mp3');
});

it('switches OpenAI TTS voices and classifies official channel tabs for audio models', async () => {
  vi.mocked(studioChannels).mockReturnValue([
    { id: 'beike:voice:speech-2.8-hd', kind: 'voice', route: 'speech-2.8-hd', modelId: 'speech-2.8-hd', name: 'MiniMax Speech', preferred: false },
    { id: 'beike:voice:gpt-4o-mini-tts', kind: 'voice', route: 'gpt-4o-mini-tts', modelId: 'gpt-4o-mini-tts', name: 'GPT-4o Mini TTS', preferred: false },
  ]);
  vi.mocked(getGatewayClientOverrides).mockReturnValue({ customBaseUrl: 'https://ai.comfly.org' });
  vi.mocked(getModelCredentials).mockImplementation((id?: string) => (
    id === 'gpt-4o-mini-tts'
      ? { baseUrl: 'https://api.openai.com/v1', apiKey: 'sk-openai', channelId: 'openai_official' }
      : { baseUrl: 'https://ai.comfly.org', apiKey: 'sk-comfly', channelId: 'comfly_gateway' }
  ));
  node = {
    ...node,
    specialized: { audioModel: 'gpt-4o-mini-tts', voicePreset: 'male-qn-qingse' },
  };
  vi.mocked(apiFetch).mockResolvedValueOnce(Response.json({ success: true, audioUrl: '/openai-coral.mp3' }));
  await generate()();
  const payload = JSON.parse(String(vi.mocked(apiFetch).mock.calls[0][1]?.body));
  expect(payload.model).toBe('gpt-4o-mini-tts');
  expect(payload.voice).toBe('coral');
});
