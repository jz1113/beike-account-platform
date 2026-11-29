import { beforeEach, expect, it, vi } from 'vitest';
import { apiFetch } from '@client/shared/api/apiClient';
import { testModelConnection } from './providerConnection';

vi.mock('@client/shared/api/apiClient', () => ({ apiFetch: vi.fn() }));

beforeEach(() => {
  vi.mocked(apiFetch).mockReset();
  vi.mocked(apiFetch).mockImplementation(async () => Response.json({ success: true }));
});

it('probes the configured model through inference with the same credentials and selected format', async () => {
  const body = {
    baseUrl: 'https://gateway.example/v1', apiKey: 'test-key',
    model: 'bound-model', textProtocol: 'openai', apiFormat: 'openai-responses',
  };
  await expect(testModelConnection('Bound channel', body)).resolves.toMatchObject({ ok: true });
  const [path, request] = vi.mocked(apiFetch).mock.calls[0];
  expect(path).toBe('/api/system/config');
  expect(JSON.parse(String(request?.body))).toMatchObject({ ...body, modality: 'chat' });
});

it('keeps channels with no bound text model on the read-only catalog check', async () => {
  await testModelConnection('Image channel', { baseUrl: 'https://gateway.example', apiKey: 'test-key' });
  expect(vi.mocked(apiFetch).mock.calls[0][0]).toBe('/api/system/models/fetch');
});
