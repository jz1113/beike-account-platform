export const UNIFIED_SESSION_CACHE_KEY = 'beike_agi_session_cache_v1';
const SNAPSHOT_TTL_MS = 5 * 60 * 1000;

export interface CrossSurfaceUserSnapshot {
  id?: string;
  aigcUserId?: number;
  username?: string;
  nickname?: string;
  avatar?: string;
  role?: string;
  bizLine?: string;
  deptCode?: string;
  allowedProjects?: string[];
  orgId?: number;
  orgName?: string;
  isSupplier?: boolean;
  department?: string;
  title?: string;
  email?: string;
  phone?: string;
  yuntuEnabled?: boolean;
  aiQuotaPoints?: number;
  pointsAvailable?: number;
}

interface UnifiedSessionCache {
  ts: number;
  manageUser?: API.CurrentUser & Record<string, unknown>;
  yuntuUser?: CrossSurfaceUserSnapshot;
  yuntuPayload?: {
    authenticated?: boolean;
    user?: CrossSurfaceUserSnapshot;
  };
}

function readCache(): UnifiedSessionCache | null {
  if (typeof window === 'undefined') return null;
  try {
    const raw = window.sessionStorage.getItem(UNIFIED_SESSION_CACHE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as UnifiedSessionCache;
    if (!parsed || typeof parsed.ts !== 'number') return null;
    if (Date.now() - parsed.ts > SNAPSHOT_TTL_MS) {
      window.sessionStorage.removeItem(UNIFIED_SESSION_CACHE_KEY);
      return null;
    }
    return parsed;
  } catch {
    return null;
  }
}

function writeCache(next: UnifiedSessionCache): void {
  if (typeof window === 'undefined') return;
  try {
    window.sessionStorage.setItem(
      UNIFIED_SESSION_CACHE_KEY,
      JSON.stringify(next),
    );
  } catch {
    /* 忽略存储配额或隐私模式异常 */
  }
}

export function readManageUserSnapshot():
  | (API.CurrentUser & Record<string, unknown>)
  | undefined {
  const cached = readCache();
  if (!cached) return undefined;
  if (cached.manageUser?.userid) {
    return cached.manageUser;
  }
  const yu =
    (cached.yuntuPayload?.authenticated
      ? cached.yuntuPayload.user
      : undefined) ?? cached.yuntuUser;
  if (yu && (yu.username || yu.id || yu.aigcUserId)) {
    const resolvedUserId =
      yu.aigcUserId && Number(yu.aigcUserId) > 0
        ? String(yu.aigcUserId)
        : String(yu.id || yu.username || '').replace(/^ent_(?:u_)?/, '');
    const sameCachedManage =
      cached.manageUser &&
      String(cached.manageUser.userid ?? '') === resolvedUserId
        ? (cached.manageUser as Record<string, unknown>)
        : undefined;
    return {
      userid: resolvedUserId,
      name: yu.nickname || yu.username || '运营用户',
      username: yu.username,
      avatar: yu.avatar || '/manage/logo.png',
      access: yu.role,
      role: yu.role,
      bizLine: yu.bizLine,
      deptCode: yu.deptCode,
      allowedProjects: yu.allowedProjects,
      orgId: yu.orgId,
      orgName: yu.orgName,
      isSupplier: yu.isSupplier,
      group: yu.department,
      title: yu.title,
      email: yu.email,
      phone: yu.phone,
      yuntuEnabled: yu.yuntuEnabled,
      aiAvailablePoints: yu.pointsAvailable ?? yu.aiQuotaPoints ?? 0,
      ...(sameCachedManage?.aiEnabledProjects
        ? { aiEnabledProjects: sameCachedManage.aiEnabledProjects }
        : {}),
      ...(sameCachedManage?.projectAiCapabilities
        ? { projectAiCapabilities: sameCachedManage.projectAiCapabilities }
        : {}),
    };
  }
  return undefined;
}

export function saveManageUserSnapshot(
  user: (API.CurrentUser & Record<string, unknown>) | undefined,
): void {
  if (!user) return;
  const prev = readCache();
  writeCache({
    ...prev,
    ts: Date.now(),
    manageUser: user,
  });
}

export function clearUnifiedSessionSnapshot(): void {
  if (typeof window === 'undefined') return;
  try {
    window.sessionStorage.removeItem(UNIFIED_SESSION_CACHE_KEY);
  } catch {
    /* ignore */
  }
}
