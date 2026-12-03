export const DEFAULT_REJECTION_OPTIONS: string[] = [
  '粉丝数不符合要求',
  '作品数不符合要求',
  '主页链接无法访问',
  '主页信息与提报不符',
  '账号内容不符合要求',
  '账号已注销或异常',
  '账号内容重复',
  '账号资料不完整',
];

export interface DraftRejectReasonItem {
  id: string;
  original?: string;
  text: string;
}

export function createDraftReasonItems(
  reasons: string[],
  idPrefix = 'reason',
): DraftRejectReasonItem[] {
  return reasons.map((reason, idx) => ({
    id: `${idPrefix}-${idx}-${reason}`,
    original: reason,
    text: reason,
  }));
}

export function validateSingleRejectReason(
  raw: string,
  existingTexts: string[],
): { ok: true; value: string } | { ok: false; error: string } {
  const value = raw.trim();
  if (!value) {
    return { ok: false, error: '请输入快捷驳回原因' };
  }
  if (value.includes(';') || value.includes('；')) {
    return {
      ok: false,
      error: '单条快捷驳回原因不能包含分号（；/;），多条请分别添加',
    };
  }
  if (Array.from(value).length > 40) {
    return { ok: false, error: '单条快捷驳回原因最多 40 个字' };
  }
  if (existingTexts.includes(value)) {
    return { ok: false, error: '已存在相同的快捷驳回原因' };
  }
  return { ok: true, value };
}

export function reconcileSelectedReasons(
  selected: string[],
  draftItems: DraftRejectReasonItem[],
  finalReasons: string[],
): string[] {
  const renameMap = new Map<string, string>();
  for (const item of draftItems) {
    if (item.original && item.original !== item.text) {
      renameMap.set(item.original, item.text);
    }
  }
  const finalSet = new Set(finalReasons);
  const seen = new Set<string>();
  const next: string[] = [];
  for (const s of selected) {
    const mapped = renameMap.get(s) ?? s;
    if (finalSet.has(mapped) && !seen.has(mapped)) {
      seen.add(mapped);
      next.push(mapped);
    }
  }
  return next;
}
