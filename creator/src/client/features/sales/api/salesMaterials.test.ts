import { afterEach, describe, expect, it, vi } from 'vitest';
import { apiFetch } from '@client/shared/api/apiClient';
import { invalidateGlobalAssetCache } from '@client/shared/api/assetLibraryCache';
import {
  updateSalesMaterial,
  fetchSalesStudioAssets,
  updateSalesSound,
} from './salesMaterials';

vi.mock('@client/shared/api/apiClient', () => ({ apiFetch: vi.fn() }));
vi.mock('@client/shared/api/assetLibraryCache', async (importOriginal) => ({
  ...await importOriginal<typeof import('@client/shared/api/assetLibraryCache')>(),
  invalidateGlobalAssetCache: vi.fn(),
}));
afterEach(() => vi.resetAllMocks());

describe('save reusable sales materials', () => {
  it('keeps both persona anchors and invalidates the shared library after confirmed save', async () => {
    vi.mocked(apiFetch).mockResolvedValue(new Response(JSON.stringify({ success: true })));
    await updateSalesMaterial('persona', 'persona-id', { name: '人物', avatarUrl: '/face.jpg', sourceImages: ['/body.jpg', '/face.jpg'] });
    const request = vi.mocked(apiFetch).mock.calls[0][1] as RequestInit;
    expect(JSON.parse(String(request.body))).toMatchObject({ assetType: 'persona', id: 'persona-id', data: { avatarUrl: '/face.jpg', sourceImages: ['/body.jpg', '/face.jpg'] } });
    expect(invalidateGlobalAssetCache).toHaveBeenCalledOnce();
  });
  it('surfaces server failure and retains the current cache', async () => {
    vi.mocked(apiFetch).mockResolvedValue(new Response(JSON.stringify({ success: false, error: '工作区不可写' }), { status: 403 }));
    await expect(updateSalesMaterial('action', 'action-id', { action: '转身' })).rejects.toThrow('工作区不可写');
    expect(invalidateGlobalAssetCache).not.toHaveBeenCalled();
  });
  it('transports edited synthesis IDs through the existing sound PATCH endpoint', async () => {
    vi.mocked(apiFetch).mockResolvedValue(new Response(JSON.stringify({ success: true })));
    await updateSalesSound('chosen', { soundType: 'voice', voiceId: 'provider-voice-code' });
    expect(apiFetch).toHaveBeenCalledWith('/api/sales/studio-sounds/chosen', expect.objectContaining({ method: 'PATCH' }));
    expect(JSON.parse(String(vi.mocked(apiFetch).mock.calls[0][1]?.body))).toEqual({ soundType: 'voice', voiceId: 'provider-voice-code' });
  });
});

describe('sales production APIs', () => {
  it('loads personas, scenes, voices and royalty-free BGMs', async () => {
    vi.mocked(apiFetch).mockResolvedValue(new Response(JSON.stringify({
      success: true,
      personas: [
        { id: 'p1', name: '若曦', identityUrl: '/original.jpg', fullBodyUrl: '/b.jpg', faceUrl: '/f.jpg', hasReferenceImage: true },
        { id: 'legacy', name: '旧DTO人物', sourceImages: ['/unlabelled-first.jpg'] },
        { id: 'placeholder', name: '待确认', description: '面部无法辨认' },
      ],
      scenes: [{ id: 's1', title: '法式客厅' }],
      voices: [{ id: 'v1', name: '温柔女声', ttsVoice: 'female-tianmei' }],
      bgms: [{ id: 'bgm_french_lazy', title: '法式暖阳', audioUrl: '/api/sales/bgm/bgm_french_lazy' }],
    })));
    const catalog = await fetchSalesStudioAssets();
    expect(catalog.personas.map(({ id }) => id)).toEqual(['p1', 'legacy']);
    expect(catalog.personas[0].fullBodyUrl).toBe('/b.jpg');
    expect(catalog.personas[0].identityUrl).toBe('/original.jpg');
    expect(catalog.personas[1].identityUrl).toBeUndefined();
    expect(catalog.bgms[0].id).toBe('bgm_french_lazy');
  });
});
