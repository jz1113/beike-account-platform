export interface MediaMessage {
  id?: string;
  attachmentSourceId?: string;
  role: string;
  content: string;
  attachments?: unknown[];
  sourceTurn?: number;
  sourceTurnCount?: number;
  deletedSource?: true;
  ambiguousSourceTurn?: true;
  historyWindow?: 'excluded' | 'unknown';
}

const workspaceResource = '资产库|素材库|提示词库|商品库|工作区|画布|asset library|workspace|catalog';
const workspaceVerb = '搜索|查询|查找|检索|找出|列出|打开|载入|写入|导入|保存|search|find|list|open|save';
export const workspaceRequest = new RegExp(`(?:${workspaceVerb}).{0,24}(?:${workspaceResource})|(?:${workspaceResource}).{0,24}(?:${workspaceVerb})`, 'i');
const previousVideo = /(?:上一[个段条轮]|上[个段条轮]|上面|上述|刚才|之前|原来)(?:上传|发(?:来|过)?|看过|的|[这那]些?|一|个|条|段|部){0,8}(?:视频|片段)|\b(?:previous|earlier|last|above)\s+(?:video|clip)\b/i;
const videoFollowUp = /(?:继续|上[一个段条轮]|上面|刚才|之前|这[个段条部]|最后|开头|结尾).{0,24}(?:视频|镜头|片段|画面|分镜|帧|原声|台词)|视频(?:中|里|的|开头|结尾)|\b(?:this|that|previous|last|first)\s+(?:video|clip|scene|shot|frame)\b/i;
const previousImage = /(?:上[一张轮]|上面|上述|刚才|之前|原来).{0,12}(?:图(?:片)?|照片)|\b(?:previous|earlier|last|above)\s+(?:image|photo|picture)\b/i;
const previousDocument = /(?:上一轮|上一份|刚才|之前)(?:的|那|这|一|份|发的|上传的?){0,6}\s*(?:文档|文件|PDF)|\b(?:previous|earlier|last)\s+(?:document|file|pdf)\b/i;
const numberPattern = '[\\d零一二两三四五六七八九十百千]+';
const assetOrdinal = new RegExp(
  `(倒数)?第\\s*(${numberPattern})(?:\\s*(?:个|段|条|部|张|份)?\\s*(?:到|至|[-–—])\\s*第?\\s*(${numberPattern}))?\\s*(?:个|段|条|部|张|份)?\\s*(视频|片段|图片|照片|图|文档|文件|PDF)`,
  'gi',
);
const englishOrdinal = /\b(?:(video|clip|image|photo|document)\s*#?\s*(\d+)|(first|second|third|fourth)\s+(video|clip|image|photo|document))\b/gi;
const explicitHistory = /最早|此前|之前|刚才|上一轮|历史|原来|previous|earlier|above/i;
const sourceBeforeOrdinal = /(?:按(?:照)?|参考|使用|基于|根据|沿用|用|以|\b(?:use|using|from|based on)\b)\s*(?:倒数)?第|\b(?:use|using|from|based on)\s+(?:the\s+)?(?:video|clip|image|photo|document|first|second|third|fourth)\b/i;
export const negativeMaterial = /(?:不(?:要|再|需要)?|无需|别|请勿)(?:再)?(?:使用|参考|复用|读取|采用|用)|\b(?:do not use|don['’]t use|without|do not reference)\b/gi;
export const historicScope = /历史|此前|之前|过去|旧的?|上(?:一|个|张|条|段|轮)|(?:倒数)?第\s*[\d零一二两三四五六七八九十百千]|\b(?:previous|prior|historical|old)\b/i;
export const currentScope = /本轮|这轮|本次|这次|当前|新上传|刚上传|\b(?:current|newly uploaded)\b/i;
export const specificScope = /(?:倒数)?第\s*[\d零一二两三四五六七八九十百千]|上一轮|上轮/i;
const numberedRound = new RegExp(`(倒数)?第\\s*(${numberPattern})(?:\\s*轮?\\s*(?:到|至|[-–—])\\s*(倒数)?第?\\s*(${numberPattern}))?\\s*轮`, 'g');
export const genericMaterial = /素材|参考|附件|\b(?:attachments?|references?|media)\b/i;

export interface Attachment {
  type: 'image' | 'video' | 'document';
  url?: string;
  name?: string;
  mentionName?: string;
  extractedText?: string;
}

export function attachmentKind(value: unknown): value is Attachment {
  return Boolean(value && typeof value === 'object' && 'type' in value
    && (value.type === 'image' || value.type === 'video' || value.type === 'document'));
}

function filenamePattern(name: string, flags = 'i') {
  const filename = name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  return new RegExp(`(?:^|[^a-z0-9_.-])${filename}(?![a-z0-9_-]|\\.[a-z0-9])`, flags);
}

export function mentionsFilename(text: string, name?: string) {
  return Boolean(name && filenamePattern(name).test(text));
}

export function maskDocumentNames(text: string, filenames: string[]) {
  return filenames.reduce((masked, name) => masked.replace(filenamePattern(name, 'gi'), (match, offset: number) => {
    // Keep any delimiter consumed by the filename boundary and preserve offsets.
    const prefix = match.length > name.length ? text[offset] : '';
    return prefix + ' '.repeat(name.length);
  }), text);
}

export function visualType(value: unknown) {
  if (attachmentKind(value) && value.type !== 'document') return value.type;
}

export function assetIdentity(attachment: unknown) {
  if (!attachmentKind(attachment)) return attachment;
  if (attachment.type === 'document') return `document:${JSON.stringify([attachment.name, attachment.extractedText])}`;
  return attachment.url || attachment;
}

function ordinalNumber(token: string) {
  if (/^\d+$/.test(token)) return Number(token);
  const digits = '零一二两三四五六七八九';
  const values = [0, 1, 2, 2, 3, 4, 5, 6, 7, 8, 9];
  const units: Record<string, number> = { 十: 10, 百: 100, 千: 1000 };
  let total = 0;
  let digit = 0;
  for (const char of token) {
    if (units[char]) {
      total += (digit || 1) * units[char];
      digit = 0;
    } else {
      digit = values[digits.indexOf(char)];
    }
  }
  return total + digit;
}

function referencedKind(noun: string): Attachment['type'] {
  if (/视频|片段|video|clip/i.test(noun)) return 'video';
  if (/图|照片|image|photo/i.test(noun)) return 'image';
  return 'document';
}

export function ordinalReferences(text: string) {
  return [
    ...[...text.matchAll(assetOrdinal)].map(([, reverse, first, last, noun]) => ({
      kind: referencedKind(noun), from: ordinalNumber(first), to: ordinalNumber(last || first), reverse: Boolean(reverse),
    })),
    ...[...text.matchAll(englishOrdinal)].map(([, noun, number, ordinal, trailingNoun]) => {
      const index = number ? Number(number) : ['first', 'second', 'third', 'fourth'].indexOf(ordinal.toLowerCase()) + 1;
      return { kind: referencedKind(noun || trailingNoun), from: index, to: index, reverse: false };
    }),
  ];
}

export const missingMaterial = { image: '找不到指定的历史图片', video: '找不到指定序号的视频', document: '找不到指定的历史文档' };

export function selectHistoricalAttachments(history: MediaMessage[], current: unknown[], text: string, requiresVisual: boolean, workspace: boolean, generation: boolean,
  verifyDocumentRounds = false,
): {
  selected: Attachment[]; positionedDocuments?: ReadonlySet<Attachment>; onlySelectedDocuments: boolean; issue?: string;
} {
  const groups = history.map(message => (message.attachments ?? []).filter(attachmentKind));
  const all = groups.flat();
  const selected: Attachment[] = [];
  const explicit = new Set<Attachment['type']>();
  const filenames = [...new Set([...all, ...current.filter(attachmentKind)]
    .flatMap(item => item.type === 'document' && item.name ? [item.name] : []))].sort((a, b) => b.length - a.length);
  const referenceText = maskDocumentNames(text, filenames);
  const historicalSource = explicitHistory.test(referenceText) || sourceBeforeOrdinal.test(referenceText);
  const latest = (kind?: Attachment['type']) => groups.map(group => group.filter(item => kind ? item.type === kind : Boolean(visualType(item))))
    .findLast(group => group.length) ?? [];
  const roundMatches = [...referenceText.matchAll(numberedRound)];
  const totalTurns = Math.max(history.length, ...history.map(message => message.sourceTurnCount ?? message.sourceTurn ?? 0));
  const sourceNumber = (token: string, reverse: boolean) => {
    const index = ordinalNumber(token);
    return Number.isSafeInteger(index) && index > 0 && index <= totalTurns ? reverse ? totalTurns - index + 1 : index : 0;
  };
  const outsideRounds: string[] = [];
  const positionedDocuments = new Set<Attachment>();
  let cursor = 0;
  for (const [index, match] of roundMatches.entries()) {
    const start = match.index! + match[0].length;
    const end = roundMatches[index + 1]?.index ?? text.length;
    const tail = text.slice(start, end);
    const masked = referenceText.slice(start, end);
    const segment = masked.split(/[，,。；;！？!?]|(?:生成|出图|做分镜|用于|渲染)|(?:和|与|及|、|跟|以及)\s*(?=(?:上[一张轮个条段]|上面|此前|之前|刚才|本轮|这轮|本次|这次|此次|这回|当前|我刚|刚上传|新上传|倒数|最近))/, 1)[0];
    const clause = tail.slice(0, segment.length);
    const names = all.filter(item => item.type === 'document' && mentionsFilename(clause, item.name));
    const namedDocument = names.length > 0 || /\.(?:pdf|docx?|txt|md|pptx?|xlsx?|csv)\b/i.test(clause);
    const kinds = new Set<Attachment['type']>();
    if (namedDocument || /文档|文件|PDF/i.test(segment)) kinds.add('document');
    if (/视频|片段/.test(segment)) kinds.add('video');
    if (/图片|照片|图(?!文)/.test(segment)) kinds.add('image');
    if (!kinds.size) continue;
    outsideRounds.push(text.slice(cursor, match.index));
    cursor = start + segment.length;

    const from = sourceNumber(match[2], Boolean(match[1]));
    const to = match[4] ? sourceNumber(match[4], Boolean(match[3] || match[1])) : from;
    const inRange = (message: MediaMessage, position: number) => {
      const turn = message.sourceTurn ?? position + 1;
      return Boolean(from && to && turn >= Math.min(from, to) && turn <= Math.max(from, to));
    };
    if (verifyDocumentRounds && kinds.has('document') && history.some((message, position) => inRange(message, position)
      && (message.deletedSource || message.ambiguousSourceTurn))) {
      return { selected, onlySelectedDocuments: true, issue: missingMaterial.document };
    }
    const groupsInRange = groups.filter((_, position) => inRange(history[position], position));
    if (from > to) groupsInRange.reverse();
    const group = groupsInRange.flat();
    const withinRound = ordinalReferences(segment);
    for (const kind of kinds) {
      const candidates = group.filter(item => item.type === kind && (kind !== 'document' || !namedDocument || names.includes(item)));
      const ordinals = withinRound.filter(reference => reference.kind === kind);
      explicit.add(kind);
      if (!candidates.length) return { selected, onlySelectedDocuments: true, issue: missingMaterial[kind] };
      if (kind === 'document' && !ordinals.length) for (const candidate of candidates) positionedDocuments.add(candidate);
      if (!ordinals.length) selected.push(...candidates);
      for (const { from, to, reverse } of ordinals) {
        if (from < 1 || to < from || to > candidates.length) return { selected, onlySelectedDocuments: true, issue: missingMaterial[kind] };
        selected.push(...(reverse ? candidates.toReversed() : candidates).slice(from - 1, to));
      }
    }
  }
  outsideRounds.push(text.slice(cursor));
  const unscoped = outsideRounds.join(' ');
  const unscopedReferences = maskDocumentNames(unscoped, filenames);
  for (const { kind, from, to, reverse } of ordinalReferences(unscopedReferences)) {
    if (generation && !historicalSource && !reverse && !previousVideo.test(referenceText) && !previousImage.test(referenceText)) continue;
    if (current.some(item => attachmentKind(item) && item.type === kind) && !explicitHistory.test(referenceText) && !reverse
      && !(kind === 'video' && previousVideo.test(referenceText)) && !(kind === 'image' && previousImage.test(referenceText))) continue;
    explicit.add(kind);
    const items = all.filter(item => item.type === kind);
    if (!Number.isSafeInteger(from) || !Number.isSafeInteger(to) || from < 1 || to < from || to > items.length) {
      return { selected, onlySelectedDocuments: false, issue: missingMaterial[kind] };
    }
    const ordered = reverse ? items.toReversed() : items;
    selected.push(...ordered.slice(from - 1, to));
  }
  const currentNames = new Set(current.filter(attachmentKind).filter(item => item.type === 'document' && mentionsFilename(unscoped, item.name)).map(item => item.name!.toLowerCase()));
  const docNames = all.filter(item => item.type === 'document' && mentionsFilename(unscoped, item.name)
    && (explicitHistory.test(unscoped) || !currentNames.has(item.name!.toLowerCase())));
  const namesFile = /(?:用|参考|读取|打开|查看|根据|\b(?:use|read|open)\b).{0,100}\.(?:pdf|docx?|txt|md|pptx?|xlsx?|csv)\b/i.test(unscoped);
  if (namesFile && !docNames.length && !currentNames.size && (explicitHistory.test(unscoped) || latest('document').length)) {
    return { selected, onlySelectedDocuments: true, issue: missingMaterial.document };
  }
  if (docNames.length) {
    if (docNames.some((item, index) => docNames.slice(index + 1).some(other => other.name?.toLowerCase() === item.name?.toLowerCase()
      && assetIdentity(item) !== assetIdentity(other)))) {
      return { selected, onlySelectedDocuments: true, issue: '历史里有多份同名文档，请指定上传轮次' };
    }
    explicit.add('document');
    selected.push(...new Map(docNames.map(item => [assetIdentity(item), item])).values());
  }
  if (!currentNames.size && previousDocument.test(unscopedReferences)) {
    const docs = latest('document');
    if (!docs.length) return { selected, onlySelectedDocuments: true, issue: missingMaterial.document };
    explicit.add('document');
    selected.push(...docs);
  }
  if (previousVideo.test(unscopedReferences) || (!explicit.has('video') && !workspace && !generation && !current.some(item => visualType(item) === 'video')
    && (videoFollowUp.test(unscopedReferences) || /^(?:请)?继续(?:分析|拆解|提取)[。！!?？]?$/.test(text)))) {
    selected.push(...latest('video'));
  }
  if (previousImage.test(unscopedReferences)) selected.push(...latest('image'));
  if (requiresVisual && !current.some(visualType) && !selected.length) selected.push(...latest());
  return { selected, positionedDocuments, onlySelectedDocuments: explicit.size > 0 || currentNames.size > 0, issue: undefined };
}

export function mergeAttachments(current: unknown[], selected: Attachment[], promoted: Map<unknown, Attachment>) {
  const identities = new Set(current.map(selectionIdentity));
  const names = new Set(current.filter(attachmentKind).map(item => item.mentionName));
  const merged = [...current];
  let nextIndex = current.length + 1;
  for (const item of selected) {
    const identity = selectionIdentity(item);
    if (identities.has(identity)) continue;
    identities.add(identity);
    while (names.has(`附件${nextIndex}`)) nextIndex++;
    const mentionName = `附件${nextIndex++}`;
    names.add(mentionName);
    const attachment = { ...item, mentionName };
    promoted.set(attachment, item);
    merged.push(attachment);
  }
  return merged;
}

export function selectionIdentity(item: unknown) {
  return attachmentKind(item) && item.type === 'document' ? item : assetIdentity(item);
}
