/**
 * 京东商详原始规格参数清洗与卖点优先级排序工具。
 *
 * 剔除内部数字类目编码（如 商品分类: 1318）、零值毛重（如 商品毛重: 0）、
 * 无效占位值（- / 无 / 暂无 / null）及与顶部身份锚点重复的品牌/SKU 编号，
 * 并按外观变体 → 材质功能 → 型号版本 → 其他 → 物流重量排序。
 */

export interface CleanJdSpecItem {
  key: string;
  value: string;
  /** 长文本或较长键名跨双列展示，避免窄列折行凌乱 */
  fullSpan: boolean;
}

export interface CleanJdSpecContext {
  brand?: string;
  skuId?: string;
  catL1?: string;
  catL2?: string;
  catL3?: string;
}

export interface CleanJdSpecResult {
  rows: CleanJdSpecItem[];
  filteredNoiseCount: number;
}

const INVALID_VALUE_SET = new Set([
  '-',
  '--',
  '---',
  '/',
  '无',
  '暂无',
  '未知',
  'null',
  'undefined',
  'n/a',
  'na',
  'none',
]);

const CATEGORY_NOISE_KEYS = new Set([
  '商品分类',
  '分类',
  '类目',
  '三级类目',
  '分类id',
  '类目id',
  'cid',
]);

const BRAND_KEYS = new Set(['品牌', '商品品牌']);
const SKU_KEYS = new Set(['商品编号', 'sku', 'skuid', 'sku编号']);
const WEIGHT_KEYS = new Set(['商品毛重', '毛重', '净重', '重量']);

const PRIORITY_TIER_1 = [
  '颜色',
  '色号',
  '尺码',
  '尺寸',
  '款式',
  '版型',
  '适用性别',
  '适用人群',
];

const PRIORITY_TIER_2 = [
  '材质',
  '面料',
  '里料',
  '填充物',
  '科技',
  '功能',
  '防水',
  '防风',
  '透气',
  '最大流明',
  '最长续航',
  '电源方式',
  '电池',
  '调焦',
  '光源',
  '适用场景',
  '适用季节',
];

const PRIORITY_TIER_3 = ['型号', '货号', '版本', '国补备案型号'];

const PRIORITY_TIER_5 = [
  '商品毛重',
  '毛重',
  '净重',
  '重量',
  '产地',
  '上市时间',
];

function normalizeLooseText(input?: string): string {
  return (input || '').trim().toLowerCase();
}

function isZeroWeightValue(rawVal: string): boolean {
  const cleaned = rawVal
    .trim()
    .toLowerCase()
    .replace(/(kg|g|千克|克)$/i, '')
    .trim();
  if (!cleaned) return true;
  if (!/^-?\d+(\.\d+)?$/.test(cleaned)) return false;
  const num = Number(cleaned);
  return Number.isFinite(num) && num <= 0;
}

function formatWeightDisplay(rawVal: string): string {
  const trimmed = rawVal.trim();
  if (/^\d+(\.\d+)?$/.test(trimmed)) {
    return `${trimmed} kg`;
  }
  return trimmed;
}

function resolvePriorityRank(key: string): number {
  const k = key.trim();
  const idx1 = PRIORITY_TIER_1.findIndex((kw) => k === kw || k.includes(kw));
  if (idx1 >= 0) return 100 + idx1;

  const idx2 = PRIORITY_TIER_2.findIndex((kw) => k === kw || k.includes(kw));
  if (idx2 >= 0) return 200 + idx2;

  const idx3 = PRIORITY_TIER_3.findIndex((kw) => k === kw || k.includes(kw));
  if (idx3 >= 0) return 300 + idx3;

  const idx5 = PRIORITY_TIER_5.findIndex((kw) => k === kw || k.includes(kw));
  if (idx5 >= 0) return 500 + idx5;

  return 400;
}

function isRedundantBrand(
  keyLower: string,
  valLower: string,
  brandRaw?: string,
): boolean {
  if (!BRAND_KEYS.has(keyLower)) return false;
  const brandLower = normalizeLooseText(brandRaw);
  if (!brandLower) return false;
  return (
    valLower === brandLower ||
    valLower.includes(brandLower) ||
    brandLower.includes(valLower)
  );
}

function isNoiseCategoryValue(
  keyLower: string,
  valTrimmed: string,
  ctx?: CleanJdSpecContext,
): boolean {
  if (!CATEGORY_NOISE_KEYS.has(keyLower)) return false;
  if (/^\d+$/.test(valTrimmed)) return true;
  const valLower = valTrimmed.toLowerCase();
  return [ctx?.catL1, ctx?.catL2, ctx?.catL3].some(
    (c) => normalizeLooseText(c) !== '' && normalizeLooseText(c) === valLower,
  );
}

function isPlainObject(val: unknown): val is Record<string, unknown> {
  return typeof val === 'object' && val !== null && !Array.isArray(val);
}

function isDirtyObjectString(valLower: string): boolean {
  return valLower.includes('[object object]');
}

function formatSpecValue(rawVal: unknown): { value: string; isNoise: boolean } {
  if (rawVal === null || rawVal === undefined) {
    return { value: '', isNoise: true };
  }
  if (Array.isArray(rawVal)) {
    const parts: string[] = [];
    for (const item of rawVal) {
      if (item === null || item === undefined || typeof item === 'object') {
        continue;
      }
      const s = String(item).trim();
      const sLower = s.toLowerCase();
      if (!s || INVALID_VALUE_SET.has(sLower) || isDirtyObjectString(sLower)) {
        continue;
      }
      parts.push(s);
    }
    if (parts.length === 0) {
      return { value: '', isNoise: true };
    }
    return { value: parts.join(' / '), isNoise: false };
  }
  if (typeof rawVal === 'object') {
    return { value: '', isNoise: true };
  }
  const s = String(rawVal).trim();
  const sLower = s.toLowerCase();
  if (!s || INVALID_VALUE_SET.has(sLower) || isDirtyObjectString(sLower)) {
    return { value: '', isNoise: true };
  }
  return { value: s, isNoise: false };
}

export function buildCleanJdSpecRows(
  props?: Record<string, unknown> | null,
  context?: CleanJdSpecContext,
): CleanJdSpecResult {
  if (!props || typeof props !== 'object' || Array.isArray(props)) {
    return { rows: [], filteredNoiseCount: 0 };
  }

  const entries = Object.entries(props);
  let filteredNoiseCount = 0;
  const validRows: Array<{
    key: string;
    value: string;
    rank: number;
    origIndex: number;
  }> = [];
  const seenRowKeys = new Set<string>();
  const matchedVariantEntries: Array<[string, unknown]> = [];
  const targetSkuLower = normalizeLooseText(context?.skuId);

  const tryPushField = (
    rawKey: string,
    rawVal: unknown,
    origIndex: number,
    skipIfExists = false,
  ) => {
    const key = String(rawKey ?? '').trim();
    if (!key) {
      filteredNoiseCount += 1;
      return;
    }
    if (skipIfExists && seenRowKeys.has(key)) {
      return;
    }

    const formatted = formatSpecValue(rawVal);
    if (formatted.isNoise) {
      filteredNoiseCount += 1;
      return;
    }

    const valueTrimmed = formatted.value;
    const keyLower = key.toLowerCase();
    const valLower = valueTrimmed.toLowerCase();

    if (isNoiseCategoryValue(keyLower, valueTrimmed, context)) {
      filteredNoiseCount += 1;
      return;
    }
    if (isRedundantBrand(keyLower, valLower, context?.brand)) {
      filteredNoiseCount += 1;
      return;
    }
    if (
      SKU_KEYS.has(keyLower) &&
      targetSkuLower !== '' &&
      valLower === targetSkuLower
    ) {
      filteredNoiseCount += 1;
      return;
    }

    let displayValue = valueTrimmed;
    if (WEIGHT_KEYS.has(keyLower)) {
      if (isZeroWeightValue(valueTrimmed)) {
        filteredNoiseCount += 1;
        return;
      }
      displayValue = formatWeightDisplay(valueTrimmed);
    }

    seenRowKeys.add(key);
    validRows.push({
      key,
      value: displayValue,
      rank: resolvePriorityRank(key),
      origIndex,
    });
  };

  entries.forEach(([rawKey, rawVal], origIndex) => {
    const key = String(rawKey ?? '').trim();
    if (isPlainObject(rawVal)) {
      const keyLower = key.toLowerCase();
      if (targetSkuLower !== '' && keyLower === targetSkuLower) {
        matchedVariantEntries.push(...Object.entries(rawVal));
      } else {
        // 过滤其他纯数字 SKU 变体对象与未匹配嵌套对象，防止渲染 [object Object]
        filteredNoiseCount += 1;
      }
      return;
    }
    tryPushField(rawKey, rawVal, origIndex);
  });

  matchedVariantEntries.forEach(([subKey, subVal], subIndex) => {
    if (isPlainObject(subVal)) {
      filteredNoiseCount += 1;
      return;
    }
    tryPushField(subKey, subVal, entries.length + subIndex, true);
  });

  validRows.sort((a, b) => {
    if (a.rank !== b.rank) return a.rank - b.rank;
    return a.origIndex - b.origIndex;
  });

  const rows: CleanJdSpecItem[] = validRows.map((item) => ({
    key: item.key,
    value: item.value,
    fullSpan: item.value.length > 14 || item.key.length > 6,
  }));

  return { rows, filteredNoiseCount };
}
