import { prepareTextRequest } from '@client/shared/api/modelRequests';
import { configureBrowserRuntime } from '@client/shared/config/runtime';
import { getUsageLogs } from '@client/shared/utils/usageTracker';
import { afterEach,beforeEach,expect,it,vi } from 'vitest';
import { executeClientToolAction } from '../api/assistantClientActions';
import { readAssistantRetryDecision } from "../application/assistantActivity";
import { useAssistantTurn } from './useAssistantTurn';
const mocks = vi.hoisted(() => ({ headers: {} as Record<string, string>, events: [] as Record<string, unknown>[], fetch: vi.fn(), snapshot: vi.fn(),
  credentials: { customBaseUrl: 'https://original.example', customApiKey: 'original-key', textProtocol: 'openai' } as { customBaseUrl?: string; customApiKey?: string; textProtocol: string; apiFormat?: 'openai-responses' } }));
vi.mock('react', () => ({ useRef: (current: unknown) => ({ current }), useCallback: (fn: unknown) => fn }));
vi.mock('@client/shared/api/apiClient', async (original) => ({ ...await original<typeof import('@client/shared/api/apiClient')>(), apiFetch: mocks.fetch }));
vi.mock('@client/shared/api/gatewayClient', async importOriginal => ({ ...await importOriginal<typeof import('@client/shared/api/gatewayClient')>(), getGatewayClientOverrides: () => ({ customBaseUrl: mocks.credentials.customBaseUrl, customApiKey: mocks.credentials.customApiKey }), getMultimodalClientOverrides: () => ({ ...mocks.credentials }), getGatewayClientHeaders: () => mocks.headers }));
vi.mock('../api/assistantClientActions', () => ({ approveAssistantTool: vi.fn(), executeClientToolAction: vi.fn(), fetchAssistantTurnSnapshot: mocks.snapshot }));
vi.mock('@client/shared/api/sseStream', () => ({ readSseEvents: async function* () { yield* mocks.events; } }));
vi.mock('@client/shared/prompt-bar/promptBarPreferencesTypes', () => ({ loadPromptPreferences: () => ({}) }));

beforeEach(() => {
 vi.clearAllMocks();
 mocks.headers = {};
 const values = new Map<string, string>([['beike_workspace_secret', 'original-workspace-secret'.repeat(3)]]);
 vi.stubGlobal('localStorage', { get length() { return values.size; }, key: (i: number) => [...values.keys()][i] ?? null,
  getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, value: string) => { values.set(key, value); }, removeItem: (key: string) => { values.delete(key); } });
 configureBrowserRuntime({ storage: localStorage });
 vi.stubGlobal('window', { dispatchEvent: vi.fn() });
 mocks.credentials = { customBaseUrl: 'https://original.example', customApiKey: 'original-key', textProtocol: 'openai' };
 mocks.events = [{ type: 'usage', usage: { prompt_tokens: 5 } }, { type: 'turn/completed' }];
 mocks.fetch.mockResolvedValue(new Response('stream', { headers: { 'content-type': 'text/event-stream' } }));
});
afterEach(() => {
 configureBrowserRuntime({ storage: null });
 vi.unstubAllGlobals();
});
const params = () => ({ sessionId: 'chat', assistantMsgId: 'reply', messages: [{ role: 'user', content: 'hello' }], model: 'gpt-6.2-sol',
 fallbackModels: [], historyLimit: 20, systemPrompt: '', language: 'zh', clientContext: {}, sessionApprovals: [],
 signal: new AbortController().signal, onUpdate: vi.fn(), onTurnPrepared: vi.fn(), showToast: vi.fn() });
const changeSettings = () => {
 mocks.credentials = { customBaseUrl: 'https://new.example', customApiKey: 'new-key', textProtocol: 'openai' };
 localStorage.setItem('beike_workspace_secret', 'changed-workspace-secret'.repeat(3));
};
it.each([
 'openai-responses', undefined,
] as const)('keeps the selected OpenAI credentials with an existing gateway and format %s', async apiFormat => {
 mocks.headers = { 'x-custom-base-url': 'https://shared.example', 'x-custom-api-key': 'shared-key' };
 mocks.credentials.apiFormat = apiFormat;
 await useAssistantTurn().runTurn(params());
 const [path, request] = mocks.fetch.mock.calls[0];
 expect(path).toBe('/api/assistant/turn/start');
 const body = JSON.parse(String(request.body));
 expect(body.textProtocol).toBe('openai');
 expect(body.apiFormat).toBe(apiFormat);
 const headers = new Headers(request.headers);
 expect(headers.get('x-custom-base-url')).toBe('https://original.example');
 expect(headers.get('x-custom-api-key')).toBe('original-key');
});

it('submits a custom model with its configured Gemini protocol', async () => {
 mocks.credentials = { textProtocol: 'gemini' };
 await useAssistantTurn().runTurn({ ...params(), model: 'custom-text-model' });
 const [path, request] = mocks.fetch.mock.calls[0];
 expect(path).toBe('/api/assistant/turn/start');
 expect(request.method).toBe('POST');
 const body = JSON.parse(String(request.body));
 expect(body).toMatchObject({ model: 'custom-text-model', textProtocol: 'gemini' });
 expect(body).not.toHaveProperty('apiFormat');
});

it('freezes wire credentials and persists scope before the prepared callback can change settings', async () => {
 const hook = useAssistantTurn(); const input = params();
 input.onTurnPrepared.mockImplementation((id: string) => {
  expect(localStorage.getItem(`ai_assistant_turn_usage:${id}`)).toContain('channelId'); changeSettings();
 });
 await hook.runTurn(input);
 const body = JSON.parse(mocks.fetch.mock.calls[0][1].body);
 expect(new Headers(mocks.fetch.mock.calls[0][1].headers).get('x-workspace-token')).toBe('original-workspace-secret'.repeat(3));
 expect(body).toMatchObject({ customBaseUrl: 'https://original.example', customApiKey: 'original-key' });
 const saved = JSON.parse(localStorage.getItem(`ai_assistant_turn_usage:${hook.turnIdRef.current}`)!);
 expect(JSON.stringify(saved)).not.toContain('original-key');
 expect(getUsageLogs()[0]).toMatchObject({ scope: saved.scope, taskId: `text:assistant:${hook.turnIdRef.current}`, promptTokens: 5 });
});
it.each([['manual-retry', 'error'], ['manual-retry', 'EOF'], ['snapshot-read', 'error']])('accounts %s after %s once in the original channel', async (mode, failure) => {
 const hook = useAssistantTurn(); mocks.events = [{ type: 'usage', usage: { prompt_tokens: 5 } }, ...(failure === 'error' ? [{ type: 'error', error: 'delivery lost' }] : [])];
 const errorLog = vi.spyOn(console, 'error').mockImplementation(() => {});
 try { await expect(hook.runTurn(params())).rejects.toThrow(); } finally { errorLog.mockRestore(); }
 const original = getUsageLogs()[0]; expect(original.promptTokens).toBe(5);
 const turnId = hook.turnIdRef.current!; changeSettings();
 const snapshot = { id: turnId, threadId: 'chat', status: 'completed', modelUsed: 'gpt-6.2-sol', items: [], usage: { inputTokens: 5, outputTokens: 7 } };
 if (mode === 'manual-retry') {
  const request = vi.fn(async () => Response.json({ success: true, snapshot }));
  expect(await readAssistantRetryDecision(turnId, 'chat', request)).toMatchObject({ kind: 'completed' });
  await readAssistantRetryDecision(turnId, 'chat', request);
  expect(request).toHaveBeenCalledWith(`/api/assistant/turns/${turnId}/snapshot`);
 } else { mocks.snapshot.mockResolvedValue(snapshot); await hook.fetchTurnSnapshot(turnId, vi.fn(), 'chat'); }
 expect(getUsageLogs()).toHaveLength(1);
 expect(getUsageLogs()[0]).toMatchObject({ scope: original.scope, promptTokens: 5, completionTokens: 7, totalTokens: 12 });
 expect(mocks.fetch).toHaveBeenCalledOnce();
});
it('does not dispatch if the immutable accounting scope cannot be saved', async () => {
 vi.spyOn(localStorage, 'setItem').mockImplementation(() => { throw new Error('quota'); });
 const input = params();
 await expect(useAssistantTurn().runTurn(input)).rejects.toThrow('存储空间');
 expect(input.onTurnPrepared).not.toHaveBeenCalled(); expect(mocks.fetch).not.toHaveBeenCalled();
});

it('blocks the assistant request if its selected provider is disabled during preparation', async () => {
 const provider = { id: 'assistant-route-provider', enabled: true };
 localStorage.setItem('beike_api_providers_v2', JSON.stringify([provider]));
 localStorage.setItem('beike_modality_models_v1_chat', JSON.stringify([{ id: 'assistant-route', modelId: 'gpt-6.2-sol', channelId: provider.id }]));
 const input = { ...params(), model: 'assistant-route' };
 input.onTurnPrepared.mockImplementation(() => localStorage.setItem('beike_api_providers_v2', JSON.stringify([{ ...provider, enabled: false }])));
 await expect(useAssistantTurn().runTurn(input)).rejects.toThrow('原对话模型线路已停用');
 expect(input.onTurnPrepared).toHaveBeenCalledOnce();
 expect(mocks.fetch).not.toHaveBeenCalled();
});

it('accounts usage reported only on completion and ignores a mismatched recovery snapshot', async () => {
 const hook = useAssistantTurn(); mocks.events = [{ type: 'turn/completed', turnId: 'unused', usage: { inputTokens: 3, outputTokens: 4 } }];
 await hook.runTurn(params()); const turnId = hook.turnIdRef.current!;
 const request = vi.fn(async () => Response.json({ success: true, snapshot: { id: turnId, threadId: 'foreign', status: 'completed', items: [], usage: { inputTokens: 999, outputTokens: 999 } } }));
 expect(await readAssistantRetryDecision(turnId, 'chat', request)).toMatchObject({ kind: 'blocked' });
 expect(getUsageLogs()).toHaveLength(1); expect(getUsageLogs()[0].totalTokens).toBe(7);
});

it('keeps the original sidebar receipt when its snapshot arrives after an initial 404', async () => {
 const request = vi.fn<(url: string) => Promise<Response>>()
   .mockResolvedValueOnce(Response.json({ success: false }, { status: 404 }))
   .mockResolvedValueOnce(Response.json({ success: true, snapshot: { id: 'late', threadId: 'chat', status: 'completed', items: [] } }));
 expect(await readAssistantRetryDecision('late', 'chat', request)).toMatchObject({ kind: 'blocked' });
 expect(await readAssistantRetryDecision('late', 'chat', request)).toMatchObject({ kind: 'completed' });
 expect(request.mock.calls).toEqual([['/api/assistant/turns/late/snapshot'], ['/api/assistant/turns/late/snapshot']]);
});

it('keeps an original default channel empty when settings are filled during persistence', async () => {
 mocks.credentials = { textProtocol: 'openai' };
 const input = params(); input.onTurnPrepared.mockImplementation(changeSettings);
 mocks.fetch.mockImplementationOnce(async (_url, init) => {
  const delivered = prepareTextRequest(init, { assistantAttachments: true });
  expect(JSON.parse(String(delivered.body))).toMatchObject({ customBaseUrl: '', customApiKey: '' });
  return new Response('stream', { headers: { 'content-type': 'text/event-stream' } });
 });
 await useAssistantTurn().runTurn(input);
 expect(getUsageLogs()).toHaveLength(1);
});

it('retains the product widget from a direct collection stream', async () => {
 const widget = { itemId: '10231557417974', platform: 'jd', title: '测试商品', mainImages: ['https://example.com/main.jpg'], detailImages: [], skuImages: [], allImages: ['https://example.com/main.jpg'] };
 mocks.events = [{ type: 'meta', modelUsed: 'direct-collection', productWidget: widget }, { type: 'turn/snapshot', snapshot: { items: [{ id: 'reply', kind: 'agentMessage', content: '商品采集完成', status: 'done' }], modelUsed: 'direct-collection' } }, { type: 'turn/completed' }];
 const state = await useAssistantTurn().runTurn(params());
 expect(state.productWidget).toEqual(widget);
});

it('does not offer a tool again when the terminal snapshot repeats an applied action', async () => {
 const action = { action: 'trigger_generate', prompt: '原草稿' };
 const tool = { id: 'tool', kind: 'toolCall', name: 'trigger_generate', displayName: '准备草稿', status: 'done', action };
 vi.mocked(executeClientToolAction).mockResolvedValueOnce(true);
 mocks.events = [
  { type: 'item/toolCall/completed', itemId: tool.id, name: tool.name, status: 'done', action },
  { type: 'turn/snapshot', snapshot: { items: [tool] } },
  { type: 'turn/completed' },
 ];
 const state = await useAssistantTurn().runTurn(params());
 expect(executeClientToolAction).toHaveBeenCalledOnce();
 expect(state.appliedToolActions).toEqual(['tool']);
 expect(state.deferredToolActions).toEqual([]);
});
