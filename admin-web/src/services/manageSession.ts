import { currentUser } from '@/services/ant-design-pro/api';
import { clearUnifiedSessionSnapshot, saveManageUserSnapshot } from '@/utils/sessionSnapshot';
import { expireManageSession, getAuthToken, resolveUnifiedRootUrl, setAuthToken } from '@/requestErrorConfig';

function isUnauthorized(error: unknown) {
  return (error as { response?: { status?: number } })?.response?.status === 401;
}

/** 管理端的身份和授权由当前 HTTP 会话决定。浏览器快照仅用于跨端过渡。 */
export async function fetchManageUser(): Promise<API.CurrentUser | undefined> {
  let response: Awaited<ReturnType<typeof currentUser>>;
  try {
    const legacyToken = getAuthToken();
    try {
      response = await currentUser({ skipErrorHandler: true, cookieSessionOnly: true });
      if (legacyToken) setAuthToken('');
    } catch (error) {
      if (!legacyToken || !isUnauthorized(error)) throw error;
      response = await currentUser({ skipErrorHandler: true });
    }
  } catch (error) {
    if (isUnauthorized(error)) {
      expireManageSession();
      return undefined;
    }
    throw error;
  }
  const user = response.data as API.CurrentUser & { role?: string };
  if (!user?.userid) throw new Error('服务未返回有效的管理账号资料');
  if (user.role === 'c_user') {
    clearUnifiedSessionSnapshot();
    window.location.replace(resolveUnifiedRootUrl('/home'));
    return undefined;
  }
  saveManageUserSnapshot(user);
  return user;
}
