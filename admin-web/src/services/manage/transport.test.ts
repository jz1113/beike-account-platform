import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  downloadPostBlob,
  MAX_UPLOAD_FILE_BYTES,
  materializeUploadFile,
  openAuthedUrlWithTicket,
  requestDownloadTicket,
} from './transport';

const mocks = vi.hoisted(() => ({
  messageError: vi.fn(),
  expireManageSession: vi.fn(),
  getAuthToken: vi.fn(),
}));

vi.mock('@/utils/antdFeedback', () => ({
  feedbackMessage: {
    error: mocks.messageError,
  },
}));

vi.mock('@/requestErrorConfig', () => ({
  expireManageSession: mocks.expireManageSession,
  getAuthToken: mocks.getAuthToken,
}));

describe('manage transport 文件上传快照与导出下载', () => {
  beforeEach(() => {
    vi.resetAllMocks();
    mocks.getAuthToken.mockReturnValue('test-jwt-token');
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('正常文件固化为内存 File 并携带同源凭证触发下载', async () => {
    const fakeAnchor = {
      href: '',
      download: '',
      click: vi.fn(),
      remove: vi.fn(),
    };
    vi.stubGlobal('document', {
      createElement: vi.fn(() => fakeAnchor),
      body: { appendChild: vi.fn() },
    });
    vi.stubGlobal('URL', {
      createObjectURL: vi.fn(() => 'blob:mock-xlsx'),
      revokeObjectURL: vi.fn(),
    });
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(new Uint8Array([0x50, 0x4b, 0x03, 0x04]), {
        status: 200,
        headers: {
          'Content-Type':
            'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
        },
      }),
    );
    vi.stubGlobal('fetch', fetchMock);

    const rawFile = new File([new Uint8Array([1, 2, 3])], '1.xlsx', {
      type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    });
    const memFile = await materializeUploadFile(rawFile);
    expect(memFile).not.toBe(rawFile);
    expect(memFile.name).toBe('1.xlsx');
    expect(memFile.size).toBe(3);

    const fd = new FormData();
    fd.append('file', rawFile);
    await downloadPostBlob(
      '/api/governance/databank/quark_account/dedup-check',
      fd,
      '1（查重结果）.xlsx',
    );

    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [reqUrl, reqInit] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(reqUrl).toBe('/api/governance/databank/quark_account/dedup-check');
    expect(reqInit.credentials).toBe('same-origin');
    expect((reqInit.headers as Record<string, string>).Authorization).toBe(
      'Bearer test-jwt-token',
    );
    expect(fakeAnchor.download).toBe('1（查重结果）.xlsx');
    expect(fakeAnchor.click).toHaveBeenCalledOnce();
  });

  it('本地文件被 Excel 占用或修改导致不可读时，精准报错且不误报网络异常', async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);

    const lockedFile = new File([new Uint8Array([1, 2, 3])], '1.xlsx');
    vi.spyOn(lockedFile, 'arrayBuffer').mockRejectedValue(
      new DOMException('File locked', 'NotReadableError'),
    );

    const fd = new FormData();
    fd.append('file', lockedFile);
    await expect(
      downloadPostBlob(
        '/api/governance/databank/quark_account/dedup-check',
        fd,
        '1（查重结果）.xlsx',
      ),
    ).rejects.toThrow('无法读取本地表格文件');

    expect(fetchMock).not.toHaveBeenCalled();
    expect(mocks.messageError).toHaveBeenCalledWith(
      expect.stringContaining('无法读取本地表格文件'),
    );
    expect(mocks.messageError).not.toHaveBeenCalledWith(
      '网络请求异常，导出文件失败',
    );
  });

  it('文件超出 128MB 上限时直接拦截提示而不发起请求', async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);

    const oversized = {
      name: 'huge.xlsx',
      size: MAX_UPLOAD_FILE_BYTES + 1,
    } as File;

    await expect(materializeUploadFile(oversized)).rejects.toThrow(
      '上传文件体积超出限制（最大 128MB）',
    );
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('服务端返回 413 JSON 时优先展示精确 errorMessage，HTML 413 时回退 128MB 提示', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            success: false,
            code: 413,
            errorMessage: '模板工作簿大小超出限制（最大 3MB）',
          }),
          { status: 413, headers: { 'Content-Type': 'application/json' } },
        ),
      )
      .mockResolvedValueOnce(
        new Response('<html>413 Request Entity Too Large</html>', {
          status: 413,
          headers: { 'Content-Type': 'text/html' },
        }),
      );
    vi.stubGlobal('fetch', fetchMock);

    const fd1 = new FormData();
    fd1.append('file', new File([new Uint8Array([1, 2])], 'tpl.xlsx'));
    await expect(
      downloadPostBlob('/api/quark/dedup-check', fd1, 'out.xlsx'),
    ).rejects.toThrow('模板工作簿大小超出限制（最大 3MB）');

    const fd2 = new FormData();
    fd2.append('file', new File([new Uint8Array([1, 2])], 'big.xlsx'));
    await expect(
      downloadPostBlob('/api/quark/dedup-check', fd2, 'out.xlsx'),
    ).rejects.toThrow('上传文件体积超出限制（最大 128MB）');
  });

  it('新无后缀路由返回 404 时自动兼容回退到 .xlsx 路由', async () => {
    const fakeAnchor = {
      href: '',
      download: '',
      click: vi.fn(),
      remove: vi.fn(),
    };
    vi.stubGlobal('document', {
      createElement: vi.fn(() => fakeAnchor),
      body: { appendChild: vi.fn() },
    });
    vi.stubGlobal('URL', {
      createObjectURL: vi.fn(() => 'blob:fallback'),
      revokeObjectURL: vi.fn(),
    });
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(new Response('not found', { status: 404 }))
      .mockResolvedValueOnce(
        new Response(new Uint8Array([0x50, 0x4b]), { status: 200 }),
      );
    vi.stubGlobal('fetch', fetchMock);

    const fd = new FormData();
    fd.append('file', new File([new Uint8Array([9, 8])], '1.xlsx'));
    await downloadPostBlob('/api/quark/dedup-check', fd, 'out.xlsx');

    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(fetchMock.mock.calls[0][0]).toBe('/api/quark/dedup-check');
    expect(fetchMock.mock.calls[1][0]).toBe('/api/quark/dedup-check.xlsx');
    expect(fakeAnchor.click).toHaveBeenCalledOnce();
  });

  it('requestDownloadTicket 申请短时单次票据并由 openAuthedUrlWithTicket 拼接 ?ticket= 而非 ?token=', async () => {
    const openMock = vi.fn(() => ({}) as Window);
    vi.stubGlobal('window', {
      location: new URL('https://example.test/manage/datacenter/materials'),
      open: openMock,
    });
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          success: true,
          code: 0,
          msg: 'ok',
          data: { ticket: 'dl_short_ticket_xyz', expiresInSec: 60 },
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    const ticket = await requestDownloadTicket();
    expect(ticket).toBe('dl_short_ticket_xyz');
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [reqUrl, reqInit] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(reqUrl).toBe('/api/auth/download-ticket');
    expect(reqInit.method).toBe('POST');
    expect(reqInit.credentials).toBe('same-origin');
    expect((reqInit.headers as Record<string, string>).Authorization).toBe(
      'Bearer test-jwt-token',
    );

    fetchMock.mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          success: true,
          code: 0,
          msg: 'ok',
          data: { ticket: 'dl_once_999', expiresInSec: 60 },
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    );
    const opened = await openAuthedUrlWithTicket(
      '/api/datacenter/materials/42/download?inline=1',
    );
    expect(opened).toBe(
      'https://example.test/api/datacenter/materials/42/download?inline=1&ticket=dl_once_999',
    );
    expect(opened).not.toContain('token=');
    expect(openMock).toHaveBeenCalledWith(
      'https://example.test/api/datacenter/materials/42/download?inline=1&ticket=dl_once_999',
      '_blank',
      'noopener,noreferrer',
    );
  });

  it('openAuthedUrlWithTicket 不会向外部域名或非 /api/ 路径申请或泄露票据', async () => {
    const openMock = vi.fn(() => ({}) as Window);
    vi.stubGlobal('window', {
      location: new URL('https://example.test/manage/'),
      open: openMock,
    });
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);

    const externalUrl = await openAuthedUrlWithTicket(
      'https://cdn.other.test/file.pdf',
    );
    expect(externalUrl).toBe('https://cdn.other.test/file.pdf');
    expect(fetchMock).not.toHaveBeenCalled();
    expect(openMock).toHaveBeenCalledWith(
      'https://cdn.other.test/file.pdf',
      '_blank',
      'noopener,noreferrer',
    );
  });

  it('window.open 被弹窗拦截返回 null 时，自动回退为临时 <a> 标签触发下载', async () => {
    const fakeAnchor = {
      href: '',
      rel: '',
      click: vi.fn(),
      remove: vi.fn(),
    };
    const appendChild = vi.fn();
    vi.stubGlobal('document', {
      createElement: vi.fn(() => fakeAnchor),
      body: { appendChild },
    });
    const openMock = vi.fn(() => null);
    vi.stubGlobal('window', {
      location: new URL('https://example.test/manage/datacenter/skills'),
      open: openMock,
    });
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          success: true,
          code: 0,
          msg: 'ok',
          data: { ticket: 'dl_fallback_777', expiresInSec: 60 },
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    const opened = await openAuthedUrlWithTicket(
      '/api/datacenter/skills/8/download',
    );
    expect(opened).toBe(
      'https://example.test/api/datacenter/skills/8/download?ticket=dl_fallback_777',
    );
    expect(openMock).toHaveBeenCalledOnce();
    expect(fakeAnchor.href).toBe(opened);
    expect(fakeAnchor.rel).toBe('noopener noreferrer');
    expect(appendChild).toHaveBeenCalledWith(fakeAnchor);
    expect(fakeAnchor.click).toHaveBeenCalledOnce();
    expect(fakeAnchor.remove).toHaveBeenCalledOnce();
  });

  it('requestDownloadTicket 失败时 openAuthedUrlWithTicket 吞错返回空串而不抛出未捕获拒绝', async () => {
    const openMock = vi.fn();
    vi.stubGlobal('window', {
      location: new URL('https://example.test/manage/datacenter/materials'),
      open: openMock,
    });
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          success: false,
          code: 500,
          errorMessage: '票据服务暂不可用',
        }),
        { status: 500, headers: { 'Content-Type': 'application/json' } },
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    const opened = await openAuthedUrlWithTicket(
      '/api/datacenter/materials/9/download',
    );
    expect(opened).toBe('');
    expect(openMock).not.toHaveBeenCalled();
    expect(mocks.messageError).toHaveBeenCalledWith('票据服务暂不可用');
  });
});
