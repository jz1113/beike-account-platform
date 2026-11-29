/** Conservative text classification: ambiguous or unlabelled assets never auto-match. */
type AppearanceGender = 'male' | 'female' | 'unisex' | 'unknown';
function appearanceGender(value: string, outfit = false): AppearanceGender {
  const text = value.toLowerCase().replace(/(?:禁止|不要|不得|不能|不穿|非)(?:[^，。；;\n]{0,24})/g, '');
  const male = /男性|男士|男生|男人|男孩|男童|老男|爷爷|男模|男装|男款|\b(?:male|man|men|boy|menswear)\b/.test(text);
  const female = /女性|女士|女生|女人|女孩|女童|老女|奶奶|女模|女装|女款|\b(?:female|woman|women|girl|womenswear)\b/.test(text);
  const dress = outfit && /连衣裙|半身裙|百褶裙|短裙|长裙|旗袍|吊带裙|\b(?:dress|skirt|gown)\b/.test(text);
  if (outfit && /男女通用|男女皆可|中性款|无性别|\bunisex\b/.test(text) && !dress && !male && !female) return 'unisex';
  if (outfit && (female || dress)) return 'female';
  if (male && (female || dress)) return 'unknown';
  if (male) return 'male';
  if (female || dress) return 'female';
  return 'unknown';
}
function appearanceText(asset: Record<string, unknown>): string {
  return ['name', 'title', 'description', 'reversePrompt', 'top', 'bottom', 'tags', 'dimensions']
    .map(key => typeof asset[key] === 'string' ? asset[key] : '').filter(Boolean).join('；');
}

const APPEARANCE_AUDIENCES = [
  { id: 'adult_male', label: '成年男' }, { id: 'adult_female', label: '成年女' },
  { id: 'senior_male', label: '老年男' }, { id: 'senior_female', label: '老年女' },
  { id: 'child_male', label: '男童' }, { id: 'child_female', label: '女童' },
  { id: 'adult_unisex', label: '成年通用' }, { id: 'senior_unisex', label: '老年通用' },
  { id: 'child_unisex', label: '儿童通用' }, { id: 'unknown', label: '待分类' },
] as const;
type AppearanceAudience = typeof APPEARANCE_AUDIENCES[number]['id'];
type Asset = Record<string, unknown>;
function audienceOptions(outfit: boolean) {
  return APPEARANCE_AUDIENCES.filter(option => outfit || !option.id.endsWith('_unisex'));
}
export function audienceDimensions(value: unknown): Asset {
  if (value && typeof value === 'object' && !Array.isArray(value)) return { ...value as Asset };
  try { const parsed = JSON.parse(String(value || '{}')); return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? parsed : {}; }
  catch { return {}; }
}
export function setAudienceDimensions(value: unknown, audience: AppearanceAudience): string {
  return JSON.stringify({ ...audienceDimensions(value), audience, audienceSource: 'manual' });
}
function ageGroup(text: string): string | null {
  const ages = [...text.matchAll(/(\d{1,3})\s*(?:岁|years?\s*old|year-old)/gi)].map(match => Number(match[1]));
  const groups = new Set(ages.map(age => age < 18 ? 'child' : age >= 60 ? 'senior' : 'adult'));
  if (/儿童|童装|男童|女童|男孩|女孩|小孩|幼儿|少年|少女|\b(?:child|children|kid|kids|boy|girl|toddler)\b/i.test(text)) groups.add('child');
  if (/老年|老人|老男|老女|爷爷|奶奶|银发族|\b(?:senior|elderly)\b/i.test(text)) groups.add('senior');
  if (/成年|成人|青年|中年|\badult\b/i.test(text)) groups.add('adult');
  if (!groups.size && /男士|女士|男装|女装|\b(?:menswear|womenswear)\b/i.test(text)) groups.add('adult');
  return groups.size === 1 ? [...groups][0] : null;
}
/** Explicit metadata is editable; ambiguous historical descriptions remain unclassified. */
export function appearanceAudience(asset: Asset, outfit = false): AppearanceAudience {
  const explicit = audienceDimensions(asset.dimensions).audience;
  if (typeof explicit === 'string') return audienceOptions(outfit).some(option => option.id === explicit) ? explicit as AppearanceAudience : 'unknown';
  if (typeof asset.appearanceAudience === 'string' && audienceOptions(outfit).some(option => option.id === asset.appearanceAudience)) return asset.appearanceAudience as AppearanceAudience;
  const text = appearanceText(asset);
  const gender = appearanceGender(text, outfit);
  const age = ageGroup(text);
  const candidate = `${age}_${gender}`;
  return audienceOptions(outfit).some(option => option.id === candidate) ? candidate as AppearanceAudience : 'unknown';
}
