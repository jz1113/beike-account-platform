import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { configureBrowserRuntime } from '@client/shared/config/runtime';
import { setClientGatewayApiKey, setClientGatewayBaseUrl } from '@client/shared/api/gatewayClient';
import { upstreamModalityModelId } from '@client/shared/models/modalityPreferences';
import type { GenerationTask } from '@client/store';
import { submitSingleGenerationTask } from './generationTaskSubmitter';
import { pollTasksOnce } from './generationTaskPolling';

const state = vi.hoisted(() => ({ tasks: [] as GenerationTask[] }));
vi.mock('@client/store', () => ({ useAppStore: { getState: () => ({ generationTasks: state.tasks, sessions: [] }) } }));

vi.mock('@client/shared/api/apiToken', () => ({ getClientAccessToken: () => '', syncAppTokenCookie: () => {} }));
vi.mock('@client/shared/api/workspaceClient', () => ({ getWorkspaceSecret: () => '', syncWorkspaceCookie: () => {} }));
vi.mock('@client/shared/utils/modelUsage', async original => ({ ...await original<typeof import('@client/shared/utils/modelUsage')>(), recordMediaTaskUsage: vi.fn() }));

const values = new Map<string, string>();
const storage = { getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, value: string) => { values.set(key, value); }, removeItem: (key: string) => { values.delete(key); } };
const channel = { id: 'selected', providerType: 'openai', enabled: true, baseUrl: 'https://selected.example', apiKey: 'selected-key' };
const calls: Array<{ input: string; headers: Headers; body?: Record<string, unknown> }> = [];
beforeEach(() => {
  calls.length = 0; state.tasks = []; values.clear(); configureBrowserRuntime({ storage });
  vi.stubGlobal('window', { localStorage: storage }); vi.stubGlobal('localStorage', storage);
  setClientGatewayApiKey(undefined); setClientGatewayBaseUrl(undefined);
  values.set('ai_base_url', 'https://global.example'); values.set('ai_api_key', 'global-key');
  values.set('beike_api_providers_v2', JSON.stringify([channel]));
  values.set('beike_modality_models_v1_image', JSON.stringify([{ id: 'gpt-image-2', modelId: 'gpt-image-2', name: 'Selected', isCustom: true, modality: 'image', channelId: channel.id }]));
  vi.stubGlobal('fetch', vi.fn(async (input: string, init?: RequestInit) => {
    calls.push({ input, headers: new Headers(init?.headers), ...(typeof init?.body === 'string' ? { body: JSON.parse(init.body) } : {}) });
    if (init?.method === 'POST') {
      return Response.json({ success: true, taskId: 'original/task', recordId: 'original-record', status: 'IN_PROGRESS' });
    }
    return Response.json({ success: true, status: 'SUCCESS', resultUrl: 'https://media.example/result.png' });
  }));
});
afterEach(() => { configureBrowserRuntime({ storage: null }); setClientGatewayApiKey(undefined); setClientGatewayBaseUrl(undefined); vi.unstubAllGlobals(); });

const update = (id: string, patch: Partial<GenerationTask>) => {
  state.tasks = state.tasks.map(task => task.id === id ? { ...task, ...patch } : task);
};

async function submitImage(selection = 'gpt-image-2') {
  const model = upstreamModalityModelId('image', selection);
  const task: GenerationTask = {
    id: 'local-image', title: 'test', prompt: 'test', model, modelRouteKey: selection === model ? undefined : selection,
    mediaType: 'image', status: 'IN_PROGRESS', size: '1024x1024', quality: 'medium',
    progress: '15%', useReferenceImage: false,
  };
  state.tasks = [task];
  await submitSingleGenerationTask(task, update, {}, new Set());
  return state.tasks[0];
}

async function submitAndPollImage(selection?: string) {
  const saved = await submitImage(selection);
  expect(saved).toMatchObject({ taskId: 'original/task', dbId: 'original-record' });
  await pollTasksOnce([saved], update, {}, new Set());
  return state.tasks[0];
}

it('S06/S07 uses the selected pair on submit and sends the original record when polling', async () => {
  await expect(submitAndPollImage()).resolves.toMatchObject({ status: 'SUCCESS', resultUrl: 'https://media.example/result.png' });
  expect(calls).toHaveLength(2);
  expect(calls[0].headers.get('x-idempotency-key')).toBe('local-image');
  expect(calls[1].headers.get('x-task-record-id')).toBe('original-record');
  expect(calls[0].body).toMatchObject({ customBaseUrl: channel.baseUrl, customApiKey: channel.apiKey });
  for (const call of calls) {
    expect(call.headers.get('x-custom-base-url')).toBe(channel.baseUrl);
    expect(call.headers.get('x-custom-api-key')).toBe(channel.apiKey);
  }
});

it('submits the manual Seedream route with the drawing settings’ global address and key', async () => {
  values.set('beike_modality_global_config_v1', JSON.stringify({ baseUrl: channel.baseUrl, apiKey: 'drawing-global-key' }));
  values.set('beike_modality_models_v1_image', JSON.stringify([
    { id: 'manual-seedream', modelId: 'seedream-v5.5', modality: 'image', useGlobalChannel: true, isCustom: true },
  ]));

  await submitAndPollImage('manual-seedream');
  expect(calls[0].body).toMatchObject({
    model: 'seedream-v5.5', customBaseUrl: channel.baseUrl, customApiKey: 'drawing-global-key',
  });
  for (const call of calls) {
    expect(call.headers.get('x-custom-base-url')).toBe(channel.baseUrl);
    expect(call.headers.get('x-custom-api-key')).toBe('drawing-global-key');
  }
});

it('preserves the selected Gemini protocol on a custom gateway during submit and poll', async () => {
  values.set('beike_api_providers_v2', JSON.stringify([{ ...channel, providerType: 'gemini' }]));
  await submitAndPollImage('gpt-image-2');
  expect(calls[0].body?.customProtocol).toBe('gemini');
  expect(calls.map(call => call.headers.get('x-custom-protocol'))).toEqual(['gemini', 'gemini']);
});

it('S08 keeps a complete model override over channel and global defaults', async () => {
  values.set('beike_modality_models_v1_image', JSON.stringify([{ id: 'gpt-image-2', modelId: 'gpt-image-2', name: 'Own', isCustom: true, modality: 'image', channelId: channel.id, baseUrl: 'https://own.example', apiKey: 'own-key' }]));
  await submitAndPollImage('gpt-image-2');
  expect(calls[0].body).toMatchObject({ customBaseUrl: 'https://own.example', customApiKey: 'own-key' });
  expect(calls[1].headers.get('x-custom-api-key')).toBe('own-key');
});

it('S06/S08 retains channel identity when two selected entries share an upstream model ID', async () => {
  values.set('beike_api_providers_v2', JSON.stringify([channel, { ...channel, id: 'other', baseUrl: 'https://other.example', apiKey: 'other-key' }]));
  values.set('beike_modality_models_v1_image', JSON.stringify([
    { id: 'first', modelId: 'gpt-image-2', name: 'First', isCustom: true, modality: 'image', channelId: channel.id },
    { id: 'second', modelId: 'gpt-image-2', name: 'Second', isCustom: true, modality: 'image', channelId: 'other' },
  ]));
  await submitAndPollImage('second');
  expect(calls[0].body).toMatchObject({ model: 'gpt-image-2', customBaseUrl: 'https://other.example', customApiKey: 'other-key' });
  expect(calls[1].headers.get('x-custom-base-url')).toBe('https://other.example');
});

it('S08 resolves a channel entry ID to the upstream model while retaining its credentials', async () => {
  values.set('beike_modality_models_v1_image', JSON.stringify([{ id: 'chosen-entry', modelId: 'gpt-image-2', name: 'Chosen', isCustom: true, modality: 'image', channelId: channel.id }]));
  await submitAndPollImage('chosen-entry');
  expect(calls[0].body).toMatchObject({ model: 'gpt-image-2', customBaseUrl: channel.baseUrl });
  expect(calls[1].input).toContain('model=gpt-image-2');
});

it('S07 pins the upstream model as well as the route when the catalog changes during submission', async () => {
  values.set('beike_modality_models_v1_image', JSON.stringify([{ id: 'chosen-entry', modelId: 'gpt-image-2', name: 'Chosen', isCustom: true, modality: 'image', channelId: channel.id }]));
  const original = vi.mocked(fetch).getMockImplementation()!;
  vi.mocked(fetch).mockImplementation(async (...args) => {
    const response = await original(...args);
    if (args[1]?.method === 'POST') values.set('beike_modality_models_v1_image', JSON.stringify([
      { id: 'chosen-entry', modelId: 'different-image-model', name: 'Changed', isCustom: true, modality: 'image', channelId: channel.id },
    ]));
    return response;
  });
  await submitAndPollImage('chosen-entry');
  expect(calls[1].input).toContain('model=gpt-image-2');
});

it('S07 reports a persisted route conflict and retains the original receipt without resubmitting', async () => {
  const saved = await submitImage();
  values.set('beike_api_providers_v2', JSON.stringify([{ ...channel, baseUrl: 'https://later.example', apiKey: 'later-key' }]));
  vi.mocked(fetch).mockImplementationOnce(async (input, init) => {
    expect(new URL(String(input), 'https://app.example').searchParams.get('taskId')).toBe(saved.taskId);
    expect(new Headers(init?.headers).get('x-task-record-id')).toBe('original-record');
    return Response.json({ success: false, code: 'task_route_changed', submissionUnknown: true, error: '原任务渠道已变化，请核对' }, { status: 409 });
  });
  await pollTasksOnce([saved], update, {}, new Set());
  expect(state.tasks[0]).toMatchObject({
    status: 'IN_PROGRESS', routeQueryBlock: '原任务渠道已变化，请核对', dbId: 'original-record', taskId: 'original/task',
  });
  expect(fetch).toHaveBeenCalledTimes(2);
  expect(vi.mocked(fetch).mock.calls.filter(([, init]) => init?.method === 'POST')).toHaveLength(1);
});

it('P2 stores a record-only synchronous response without a second network request', async () => {
  vi.mocked(fetch).mockResolvedValueOnce(Response.json({
    success: true, status: 'SUCCESS', resultUrl: '/storage/sync.png', recordId: 'sync-record',
  }));
  await expect(submitImage()).resolves.toMatchObject({ status: 'SUCCESS', dbId: 'sync-record', resultUrl: '/storage/sync.png' });
  expect(fetch).toHaveBeenCalledOnce();
});

it('uses the synchronized visual route instead of a legacy record with the same model ID', async () => {
  values.set('custom_models', JSON.stringify([{ id:'gpt-image-2', customBaseUrl:'https://old.example', customApiKey:'old-key' }]));
  await submitAndPollImage();
  expect(calls[0].body).toMatchObject({customBaseUrl:channel.baseUrl,customApiKey:channel.apiKey});
});

it('does not attach the global or saved channel key to a different per-model address', async () => {
  values.set('beike_modality_models_v1_image', JSON.stringify([
    { id:'gpt-image-2', modelId:'gpt-image-2', name:'Other address', modality:'image', channelId:channel.id, baseUrl:'https://other.example' },
  ]));
  await submitAndPollImage();
  expect(calls[0].body).toMatchObject({customBaseUrl:'https://other.example'});
  for (const call of calls) expect(call.headers.has('x-custom-api-key')).toBe(false);
  expect(calls[0].body).not.toHaveProperty('customApiKey');
});

it('does not attach a global Key to a canvas text route with an explicit different address', async () => {
  const { modelFetch } = await import('@client/shared/api/modelRequests');
  await modelFetch('/api/generate/canvas-text', { method: 'POST', body: JSON.stringify({ model: 'test-chat', customBaseUrl: 'https://other.example' }) });
  expect(calls[0].headers.get('x-custom-base-url')).toBe('https://other.example');
  expect(calls[0].headers.has('x-custom-api-key')).toBe(false);
});

it('leaves request bodies untouched when the caller uses plain HTTP transport', async () => {
  const { apiFetch } = await import('@client/shared/api/apiClient');
  const body = { model: 'test-chat', prompt: 'test' };
  await apiFetch('/api/generate/canvas-text', { method: 'POST', body: JSON.stringify(body) });
  expect(calls[0].body).toEqual(body);
});

it('routes an external lookalike media proxy through the app without sending it app credentials', async () => {
  const { apiFetch, proxyMediaUrl } = await import('@client/shared/api/apiClient');
  const external = 'https://media.example/api/system/proxy-image?url=external';
  expect(proxyMediaUrl(external)).toBe('/api/system/proxy-image?url=' + encodeURIComponent(external));
  await expect(apiFetch(external)).rejects.toThrow('外部地址');
  expect(fetch).not.toHaveBeenCalled();
});
