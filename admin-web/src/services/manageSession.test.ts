import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fetchManageUser } from './manageSession';
import { isExternalSupplier } from '@/utils/supplier';
import { saveManageUserSnapshot, UNIFIED_SESSION_CACHE_KEY } from '@/utils/sessionSnapshot';
import { buildAuthedDownloadUrl } from './manage/transport';
import { channelOrigin } from '@/pages/tech/ai/channelOrigin';

const mocks = vi.hoisted(() => ({
  currentUser: vi.fn(), expireManageSession: vi.fn(), getAuthToken: vi.fn(),
  resolveUnifiedRootUrl: (url: string) => url, setAuthToken: vi.fn(),
}));
vi.mock('@/services/ant-design-pro/api', () => mocks);
vi.mock('@/requestErrorConfig', () => mocks);
vi.mock('antd', () => ({message:{error:vi.fn()}}));

describe('管理中心跨端会话', () => {
  const cookieUser = {userid:'ent_u_18', role:'admin'};
  const storage = {setItem: vi.fn(), removeItem: vi.fn()};
  beforeEach(() => {
    vi.resetAllMocks();
    vi.stubGlobal('window', {sessionStorage: storage, location: new URL('https://example.test/manage/')});
  });
  it('新 Cookie 优先，成功时清理旧令牌且提示不含资料', async () => {
    mocks.getAuthToken.mockReturnValue('old');
    mocks.currentUser.mockResolvedValue({data:cookieUser});
    expect(await fetchManageUser()).toEqual(cookieUser);
    expect(mocks.currentUser).toHaveBeenCalledExactlyOnceWith({skipErrorHandler: true, cookieSessionOnly:true});
    expect(mocks.setAuthToken).toHaveBeenCalledWith('');
    expect(storage.setItem.mock.calls[0][0]).toBe(UNIFIED_SESSION_CACHE_KEY);
    expect(JSON.parse(storage.setItem.mock.calls[0][1])).toEqual({ts: expect.any(Number), userKey:'18'});
    saveManageUserSnapshot({ ...cookieUser, yuntuEnabled: false } as API.CurrentUser);
    expect(storage.removeItem).toHaveBeenCalledWith(UNIFIED_SESSION_CACHE_KEY);
  });
  it('临时失败保留令牌且不用旧账号作为成功结果', async () => {
    mocks.getAuthToken.mockReturnValue('old');
    mocks.currentUser.mockRejectedValue({response:{status:503}});
    await expect(fetchManageUser()).rejects.toEqual({response:{status:503}});
    expect(mocks.expireManageSession).not.toHaveBeenCalled();
    expect(mocks.setAuthToken).not.toHaveBeenCalled();
    expect(mocks.currentUser).toHaveBeenCalledTimes(1);
  });
  it('只有 Cookie 失效时尝试历史令牌，两者均失效才清理登录', async () => {
    mocks.getAuthToken.mockReturnValue('old');
    mocks.currentUser.mockRejectedValueOnce({response:{status:401}}).mockResolvedValueOnce({data:cookieUser});
    expect(await fetchManageUser()).toEqual(cookieUser);
    expect(mocks.currentUser).toHaveBeenNthCalledWith(2,{skipErrorHandler:true});
    mocks.currentUser.mockRejectedValue({response:{status:401}});
    expect(await fetchManageUser()).toBeUndefined();
    expect(mocks.expireManageSession).toHaveBeenCalledOnce();
  });
  it('供应商部门身份与后台匹配，管理员始终按内部权限', () => {
    expect(isExternalSupplier({role:'biz_lead', deptCode:'supplier', orgId:1})).toBe(true);
    expect(isExternalSupplier({role:'admin', deptCode:'supplier', orgId:9})).toBe(false);
  });
  it('仅为同源管理文件附加凭据，外部品牌资源保持原地址', () => {
    mocks.getAuthToken.mockReturnValue('fixture-token');
    expect(buildAuthedDownloadUrl('https://cdn.example.test/cover.png')).toBe('https://cdn.example.test/cover.png');
    expect(buildAuthedDownloadUrl('/images/logo.png')).toBe('/images/logo.png');
    expect(buildAuthedDownloadUrl('/api/file?q=1#part')).toBe('https://example.test/api/file?q=1&token=fixture-token#part');
  });
  it('凭据按有效协议、主机和端口区分，同源路径等价', () => {
    expect(channelOrigin('https://a.test:443/v2')).toBe(channelOrigin('https://a.test/v1'));
    expect(channelOrigin('https://a.test:9531/v1')).not.toBe(channelOrigin('https://a.test/v1'));
    expect(channelOrigin('')).toBe('');
  });
});
