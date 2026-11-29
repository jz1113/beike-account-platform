import { afterEach, describe, expect, it, vi } from 'vitest';
import { apiRequest } from '@client/shared/api/apiRequest';
import { deleteSalesScript, listSalesScripts } from './salesScripts';

vi.mock('@client/shared/api/apiRequest', () => ({ apiRequest: vi.fn() }));
afterEach(() => vi.resetAllMocks());

const sampleScript = {
  title: '法式室内五切镜穿搭',
  durationSec: 9,
  format: 'presenter',
  voiceMode: 'voiceover',
  shots: [
    { start: 0, end: 2, summary: '桌前定场', beats: [{ start: 0, end: 2, actionTemplate: '桌前抬眸看镜头', requiredView: 'front' }] },
    { start: 2, end: 9, summary: '转身展示背部', beats: [{ start: 2, end: 9, actionTemplate: '转身展示{{商品背部设计}}', requiredView: 'back' }] },
  ],
  sourceExclusions: [{ type: 'accessory', term: '黑色菱格纹链条包', replacementRule: '剔除' }],
};

describe('sales reference script API', () => {
  it('lists historical scripts and explains outdated servers', async () => {
    vi.mocked(apiRequest).mockResolvedValueOnce(new Response(JSON.stringify({
      success: true, items: [{ id: 'script_1', title: '法式室内', durationSec: 9, status: 'verified', version: 2, useCount: 3, script: sampleScript }],
    })));
    const list = await listSalesScripts();
    expect(list).toHaveLength(1);
    expect(list[0]).toMatchObject({ id: 'script_1', status: 'verified', useCount: 3 });

    vi.mocked(apiRequest).mockResolvedValueOnce(new Response('{}', { status: 404 }));
    await expect(listSalesScripts()).rejects.toThrow('重启贝壳服务');
  });
  it.each(['expression', 'transition'])('keeps old scripts readable when %s is malformed', async (field) => {
    const invalid = structuredClone(sampleScript);
    Object.assign(invalid.shots[0].beats[0], { [field]: ['浅笑', '回落'] });
    vi.mocked(apiRequest).mockResolvedValueOnce(new Response(JSON.stringify({
      success: true, items: [{ id: 'old-script', status: 'verified', script: invalid, promptVersion: 'current' }],
    })));
    const [stored] = await listSalesScripts();
    expect(stored).toMatchObject({ id: 'old-script', status: 'verified', promptVersion: 'current' });
    expect(stored.script.shots[0].beats[0]).toMatchObject({ [field]: '' });
  });
  it('reads historical source and depth video links', async () => {
    const links = { videoUrl: '/storage/source.mp4', depthVideoUrl: '/storage/depth.mp4', depthTaskId: 'depth-task', depthOperationId: 'depth-op' };
    vi.mocked(apiRequest).mockResolvedValueOnce(new Response(JSON.stringify({
      success: true, items: [{ id: 'script_linked', status: 'verified', script: sampleScript, ...links }],
    })));
    const [stored] = await listSalesScripts();
    expect(stored).toMatchObject(links);
  });
  it('removes a script through the current delete endpoint', async () => {
    vi.mocked(apiRequest).mockResolvedValueOnce(new Response(JSON.stringify({ success: true })));
    await deleteSalesScript('script_linked');
    expect(apiRequest).toHaveBeenCalledWith('DELETE', '/api/sales/scripts/{id}', { pathParams: { id: 'script_linked' } });
  });
});
