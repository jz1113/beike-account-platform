import { afterEach, describe, expect, it, vi } from 'vitest';
import { deleteAssistantSessionRemote } from './index';

const apiRequestMock = vi.hoisted(() => vi.fn());

vi.mock('@client/shared/api/apiRequest', () => ({
  apiRequest: apiRequestMock,
}));

describe('deleteAssistantSessionRemote', () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  it('marks HTTP 401 responses as unauthorized without masking error details', async () => {
    apiRequestMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ success: false, error: '请先登录' }), { status: 401 }),
    );

    const result = await deleteAssistantSessionRemote('session-unauth');
    expect(result).toEqual({
      success: false,
      error: '请先登录',
      unauthorized: true,
    });
  });

  it('does not mark non-401 failures as unauthorized', async () => {
    apiRequestMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ success: false }), { status: 500 }),
    );

    const result = await deleteAssistantSessionRemote('session-error');
    expect(result).toEqual({
      success: false,
      error: '删除失败 (HTTP 500)',
    });
  });

  it('returns success when the server confirms deletion', async () => {
    apiRequestMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ success: true }), { status: 200 }),
    );

    const result = await deleteAssistantSessionRemote('session-ok');
    expect(result).toEqual({ success: true });
  });
});
