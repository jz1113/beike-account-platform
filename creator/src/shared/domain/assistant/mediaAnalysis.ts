import { mentionsFilename, genericMaterial, currentScope, ordinalReferences, specificScope, historicScope, assetIdentity, selectHistoricalAttachments, selectionIdentity, attachmentKind, maskDocumentNames, negativeMaterial, workspaceRequest, visualType, missingMaterial, mergeAttachments } from "./agentHistoryMediaSelection";
import type { MediaMessage, Attachment } from "./agentHistoryMediaSelection";

/** A generation tool result is a request, not permission to spend without a user instruction. */
export function explicitBatchGenerationRequest(text: string): boolean {
  if (/(?:如果|假如|假设|要是|多少钱|多少(?:费用|积分|额度)|如何|怎么|是否|能不能|会不会|先(?:告诉|估算|报价))|\b(?:if|how|whether|cost|price|pricing|quote)\b|[？?]/i.test(text)) return false;
  if (/\b(?:do\s+not|don['’]t|never|not\s+yet)\s+(?:generate|render)|\b(?:only|just)\b.{0,30}\bprompts?\b|\b(?:generate|write)\b.{0,30}\bprompts?\b/i.test(text)) return false;
  if (/(?:不要|不用|先别|暂不|别|不能|不需要|不|勿).{0,10}(?:生成|出图|渲染)|只(?:要|写|给).{0,8}(?:提示词|prompt)|(?:生成|写).{0,20}(?:提示词|prompt)(?!.*(?:全部生成|直接生成|开始生成))/i.test(text)) return false;
  return /生成|出图|画出来|渲染|\bgenerate\b|\brender\b/i.test(text)
    && /全部|所有|上面|上述|这些|这组|这几|第\s*[\d一二三四五六七八九十]|图片|视频|出图|\bgenerate\b|\brender\b/i.test(text);
}

const exclusionEnd = /[，,。；;！？!?\n]|但|不过|而是|改用|(?:只|仅|请|再)(?=使用|参考|读取|采用|用)/;
const nextScopedExclusion = /(?:以及|[和与及、跟])\s*(?=(?:本轮|这轮|本次|这次|当前|新上传|刚上传|历史|此前|之前|过去|旧|上一轮|上轮|(?:倒数)?第\s*[\d零一二两三四五六七八九十百千]+\s*轮)\s*)/g;

function mediaExclusionRule(history: MediaMessage[], current: Attachment[], available: Attachment[], segment: string, target: string) {
  const namedDocs = available.filter(item => item.type === 'document' && mentionsFilename(target, item.name));
  const namesDocument = namedDocs.length > 0 || /\.(?:pdf|docx?|txt|md|pptx?|xlsx?|csv)\b/i.test(target);
  const kinds = new Set<Attachment['type']>();
  if (/视频|片段|\b(?:videos?|clips?)\b/i.test(segment)) kinds.add('video');
  if (/图片|照片|图(?!文)|\b(?:images?|photos?|pictures?)\b/i.test(segment)) kinds.add('image');
  if (namesDocument || /文档|文件|PDF|\b(?:documents?|files?)\b/i.test(segment)) kinds.add('document');
  if (!kinds.size && !genericMaterial.test(segment)) return;
  const currentOnly = currentScope.test(segment);
  const ordinals = ordinalReferences(segment);
  const specific = !currentOnly && (specificScope.test(segment) || ordinals.length > 0);
  const historyOnly = specific || (!currentOnly && historicScope.test(segment));
  const named = new Set(namedDocs.map(assetIdentity));
  const targets = kinds.size ? [target] : ['图片', '视频', '文档'].map(kind => target.replace(genericMaterial, kind));
  const selectedHistory = specific ? new Set(targets.flatMap(source =>
    selectHistoricalAttachments(history, [], source, false, false, false).selected.map(selectionIdentity),
  )) : undefined;
  const currentOrdinals = currentOnly ? ordinals : [];
  const numberedKinds = new Set(currentOrdinals.map(reference => reference.kind));
  const selectedCurrent = new Set(currentOrdinals.flatMap(({ kind, from, to, reverse }) => {
    if (from < 1 || to < from) return [];
    const items = current.filter(item => item.type === kind);
    return (reverse ? items.toReversed() : items).slice(from - 1, to).map(selectionIdentity);
  }));
  const excludes = (item: Attachment, historical: boolean) => {
    if ((currentOnly && historical) || (historyOnly && !historical)) return false;
    if (kinds.size && !kinds.has(item.type)) return false;
    const identity = assetIdentity(item);
    if (item.type === 'document' && namesDocument && !named.has(identity)) return false;
    if (numberedKinds.has(item.type)) return selectedCurrent.has(selectionIdentity(item));
    return !selectedHistory || selectedHistory.has(selectionIdentity(item));
  };
  const excludesHistoryDocuments = !currentOnly && (!kinds.size || kinds.has('document'));
  return { excludes, excludesHistoryDocuments, positionalHistoryDocuments: excludesHistoryDocuments && specific,
    namedHistoryDocuments: excludesHistoryDocuments && namesDocument };
}

function splitMediaExclusions(history: MediaMessage[], current: unknown[], text: string) {
  const currentMedia = current.filter(attachmentKind);
  const available = [...history.flatMap(message => (message.attachments || []).filter(attachmentKind)), ...currentMedia];
  const filenames = [...new Set(available.filter(item => item.type === 'document' && item.name).map(item => item.name!))]
    .sort((a, b) => b.length - a.length);
  const masked = maskDocumentNames(text, filenames);
  const matches = [...masked.matchAll(negativeMaterial)];
  const positive: string[] = [];
  const rules: NonNullable<ReturnType<typeof mediaExclusionRule>>[] = [];
  let cursor = 0;
  for (const [index, match] of matches.entries()) {
    const start = match.index + match[0].length;
    const segment = masked.slice(start, matches[index + 1]?.index).split(exclusionEnd, 1)[0];
    const boundaries = [...segment.matchAll(nextScopedExclusion)];
    let partStart = 0;
    let found = false;
    for (const { index: partEnd, length } of [
      ...boundaries.map(boundary => ({ index: boundary.index, length: boundary[0].length })),
      { index: segment.length, length: 0 },
    ]) {
      const rule = mediaExclusionRule(history, currentMedia, available,
        segment.slice(partStart, partEnd), text.slice(start + partStart, start + partEnd));
      if (rule) {
        rules.push(rule);
        found = true;
      }
      partStart = partEnd + length;
    }
    if (!found) continue;
    positive.push(text.slice(cursor, match.index));
    cursor = start + segment.length;
  }
  positive.push(text.slice(cursor));
  return {
    positive: positive.join('，'),
    excludes: (item: unknown, historical: boolean) => attachmentKind(item) && rules.some(rule => rule.excludes(item, historical)),
    hasExclusions: rules.length > 0,
    excludesHistoryDocuments: rules.some(rule => rule.excludesHistoryDocuments),
    positionalHistoryDocuments: rules.some(rule => rule.positionalHistoryDocuments),
    namedHistoryDocuments: rules.some(rule => rule.namedHistoryDocuments),
  };
}

export interface PreparedAgentInput {
  attachments: unknown[];
  enableAgentTools: boolean;
  onlySelectedDocuments: boolean;
  mediaExclusionsResolved?: true;
  historyDocuments?: Array<[messageId: string, name: string, occurrence: number]>;
  selectedDocumentSources?: Array<[attachmentIndex: number, messageId: string]>;
  selectedVisualSources?: Array<[attachmentIndex: number, messageId: string]>;
}

interface AgentMediaHistory {
  deletedSourceIds?: ReadonlySet<string>;
  legacyRetry?: boolean;
  historyChanged?: boolean;
  uncertainHistory?: boolean;
}

function maxTurnReferenceImages(skillId?: string): number {
  return skillId?.replace(/^assistant:/, '') === 'beike-item-multiview' ? 10 : 4;
}

/** Resolve references before applying the text window. A retry can supply the original resolution. */
export function prepareAgentMediaRequest<T extends MediaMessage>(
  messages: T[], skillId?: string, requiresVisual = false, historyTurns?: number, original?: PreparedAgentInput,
  historyState: AgentMediaHistory = {},
) {
  const { deletedSourceIds, legacyRetry, historyChanged, uncertainHistory } = historyState;
  const latestIndex = messages.findLastIndex(message => message.role === 'user');
  const latest = messages[latestIndex];
  if (!latest) return { messages, enableAgentTools: true, missingVideo: false, issue: undefined, input: undefined, uploadSlots: [] as number[] };
  const history = messages.slice(0, latestIndex).filter(message => message.role === 'user').map(message => {
    const source = message.attachmentSourceId || message.id;
    return (source && deletedSourceIds?.has(source)) || (message.id && deletedSourceIds?.has(message.id))
      ? { ...message, deletedSource: true as const, attachments: [] } : message;
  });
  const current = latest.attachments ?? [];
  const text = latest.content.trim();
  const restrictions = splitMediaExclusions(history, current, text);
  const workspace = workspaceRequest.test(restrictions.positive);
  const generation = explicitBatchGenerationRequest(text);
  const currentAllowed = current.filter(item => !restrictions.excludes(item, false));
  const documentSources = new Map(original?.selectedDocumentSources);
  const savedDocumentSlots = original?.attachments.flatMap((item, slot) => attachmentKind(item) && item.type === 'document' ? [slot] : []) || [];
  const verifyLegacyDocuments = legacyRetry && (historyChanged || uncertainHistory) && (!original
    || savedDocumentSlots.some(slot => !documentSources.has(slot)) || (original.onlySelectedDocuments && !savedDocumentSlots.length));
  const resolveSelection = !original || verifyLegacyDocuments;
  const resolved = resolveSelection ? selectHistoricalAttachments(history, current, restrictions.positive, requiresVisual, workspace, generation,
    verifyLegacyDocuments) : undefined;
  const selection = original ? undefined : resolved;
  const currentIds = new Set(current.map(assetIdentity));
  const visualSources = new Map(original?.selectedVisualSources);
  const availableVisuals = new Map<string, Set<unknown>>();
  const sourceByVisual = new Map<unknown, string>();
  for (const message of history) {
    const source = message.attachmentSourceId || message.id;
    if (!source || message.deletedSource) continue;
    const visuals = (message.attachments || []).filter(visualType);
    availableVisuals.set(source, new Set(visuals.map(assetIdentity)));
    for (const visual of visuals) sourceByVisual.set(visual, source);
  }
  const sourceByDocument = new Map(history.flatMap(message => {
    const source = message.attachmentSourceId || message.id;
    return source ? (message.attachments || []).filter(item => attachmentKind(item) && item.type === 'document')
      .map(item => [item, source] as const) : [];
  }));
  const availableDocuments = new Map(history.flatMap(message => {
    const id = message.attachmentSourceId || message.id;
    return id ? [[id, new Set((message.attachments || [])
      .filter(item => attachmentKind(item) && item.type === 'document').map(assetIdentity))] as const] : [];
  }));
  const historicalDocuments = new Set(history.flatMap(message => message.attachments || [])
    .filter(item => attachmentKind(item) && item.type === 'document').map(assetIdentity));
  const explicitDocuments = [...new Set(resolved?.selected)].filter(item => item.type === 'document');
  const documentReference = explicitDocuments.length > 0 || resolved?.issue === missingMaterial.document
    || (Boolean(resolved?.issue) && /文档|文件|\.pdf\b|\b(?:documents?|files?|pdf)\b/i.test(restrictions.positive));
  const unverifiedExplicitDocuments = legacyRetry && !historyChanged && !original?.historyDocuments && documentReference
    && (!original || savedDocumentSlots.some(slot => !documentSources.has(slot))
      || (explicitDocuments.length > 0 && !savedDocumentSlots.length));
  const cannotResolveLegacySource = verifyLegacyDocuments && documentReference
    && (uncertainHistory || Boolean(resolved?.issue) || explicitDocuments.some(item => !resolved?.positionedDocuments?.has(item)));
  const cannotRestoreExclusions = legacyRetry && (historyChanged || uncertainHistory) && !original?.historyDocuments
    && !original?.onlySelectedDocuments && (restrictions.positionalHistoryDocuments || (uncertainHistory && restrictions.namedHistoryDocuments));
  const promoted = new Map<unknown, Attachment>();
  let missingSelectedDocument = Boolean(cannotResolveLegacySource || (original && verifyLegacyDocuments && explicitDocuments.length && !savedDocumentSlots.length));
  const selectedDocumentSources: NonNullable<PreparedAgentInput['selectedDocumentSources']> = [];
  const selectedVisualSources: NonNullable<PreparedAgentInput['selectedVisualSources']> = [];
  let missingSelectedVisual = false;
  const retainedCurrentDocuments = new Set<unknown>();
  let outputSlot = 0;
  const attachments = original
    ? original.attachments.filter((item, index) => {
      const identity = assetIdentity(item);
      const historical = !currentIds.has(identity);
      const currentDocument = attachmentKind(item) && item.type === 'document'
        ? current.find(candidate => attachmentKind(candidate) && candidate.mentionName === item.mentionName && assetIdentity(candidate) === identity) : undefined;
      const visualSource = visualSources.get(index);
      if (visualType(item) && (visualSource
        ? !availableVisuals.get(visualSource)?.has(identity)
        : historical && (historyChanged || uncertainHistory) && ![...availableVisuals.values()].some(assets => assets.has(identity)))) {
        missingSelectedVisual = true;
        return false;
      }
      let source = documentSources.get(index);
      if (attachmentKind(item) && item.type === 'document') {
        if (!source && !currentDocument && verifyLegacyDocuments) {
          const candidates = explicitDocuments.filter(candidate => assetIdentity(candidate) === identity);
          source = !cannotResolveLegacySource && candidates.length === 1 ? sourceByDocument.get(candidates[0]) : undefined;
          if (!source) missingSelectedDocument = true;
        }
        if (source ? !availableDocuments.get(source)?.has(identity) : !currentDocument && !historicalDocuments.has(identity)) {
          missingSelectedDocument = true;
          return false;
        }
      }
      if (!original.mediaExclusionsResolved && restrictions.excludes(currentDocument ?? item, source ? true : historical)) return false;
      if (source) selectedDocumentSources.push([outputSlot, source]);
      else if (currentDocument) retainedCurrentDocuments.add(currentDocument);
      if (visualSource) selectedVisualSources.push([outputSlot, visualSource]);
      outputSlot++;
      return true;
    })
    : mergeAttachments(currentAllowed, (selection?.selected ?? []).filter(item => !restrictions.excludes(item, true)), promoted);
  if (!original) {
    for (const [index, item] of attachments.entries()) {
      const source = promoted.get(item);
      const sourceId = source && sourceByDocument.get(source);
      if (sourceId) selectedDocumentSources.push([index, sourceId]);
      const visualSource = sourceByVisual.get(source);
      if (visualSource) selectedVisualSources.push([index, visualSource]);
    }
  }
  const enableAgentTools = (original?.mediaExclusionsResolved || !restrictions.hasExclusions ? original?.enableAgentTools : undefined)
    ?? (Boolean(skillId) || workspace || generation || !attachments.some(item => visualType(item) === 'video'));
  const onlySelectedDocuments = original?.onlySelectedDocuments ?? selection?.onlySelectedDocuments ?? false;
  const selected = new Set(attachments.map(selectionIdentity));
  const uploadSlots = current.flatMap((item, index) => {
    const included = original && attachmentKind(item) && item.type === 'document'
      ? retainedCurrentDocuments.has(item)
      : selected.has(selectionIdentity(item));
    return included && (original?.mediaExclusionsResolved || !restrictions.excludes(item, false)) ? [index] : [];
  });
  const visibleHistory = messages.slice(0, latestIndex).filter(message => message.role === 'user' && !message.deletedSource
    && ![message.attachmentSourceId, message.id].some(id => id && deletedSourceIds?.has(id)));
  const restoreNamedExclusions = legacyRetry && historyChanged && !uncertainHistory && !original?.historyDocuments
    && restrictions.namedHistoryDocuments && !restrictions.positionalHistoryDocuments;
  // Deleted turns still occupy their original positions when reconstructing the document window.
  const documentHistory = restoreNamedExclusions
    ? messages.slice(0, latestIndex).filter(message => message.role === 'user' && message.historyWindow !== 'excluded') : visibleHistory;
  const windowStart = (turns: T[]) => {
    const oldest = historyTurns && turns.length > historyTurns ? turns.at(-historyTurns) : undefined;
    return oldest ? messages.indexOf(oldest) : 0;
  };
  const start = windowStart(visibleHistory);
  const documentStart = windowStart(documentHistory);
  const unverifiedLegacyDocumentWindow = legacyRetry && !historyChanged && !original?.historyDocuments
    && !onlySelectedDocuments && restrictions.excludesHistoryDocuments
    && documentHistory.some(message => message.attachments?.some(item =>
      attachmentKind(item) && item.type === 'document' && !restrictions.excludes(item, true)));
  // Old deletion records may not say whether a removed turn occupied a slot.
  const uncertainDocumentWindow = restoreNamedExclusions && !onlySelectedDocuments
    && documentHistory.some(message => message.historyWindow === 'unknown')
    && messages.slice(windowStart(documentHistory.filter(message => message.historyWindow !== 'unknown')), documentStart)
      .some(message => message.role === 'user' && !message.deletedSource && message.attachments?.some(item =>
        attachmentKind(item) && item.type === 'document' && !restrictions.excludes(item, true)));
  const maxImages = maxTurnReferenceImages(skillId);
  const issue = missingSelectedDocument || cannotRestoreExclusions || uncertainDocumentWindow || unverifiedLegacyDocumentWindow || unverifiedExplicitDocuments
    ? '原参考文档已删除或无法恢复，请重新选择文档后发送'
    : missingSelectedVisual ? '原参考图片或视频已删除或无法恢复，请重新选择素材后发送' : selection?.issue ?? (
    attachments.filter(item => visualType(item) === 'image').length > maxImages ? `每轮最多使用 ${maxImages} 张参考图，请减少本轮或历史参考图`
      : attachments.filter(item => visualType(item) === 'video').length > 4 ? '每轮最多使用 4 个参考视频，请分批发送' : undefined
  );
  // Older resolved requests lack stable historical document references. Keep only their saved selected attachments.
  const savedDocuments = original?.historyDocuments ?? (original && restrictions.excludesHistoryDocuments && !restoreNamedExclusions ? [] : undefined);
  const allowedDocuments = savedDocuments && new Set(savedDocuments.map(document => JSON.stringify(document)));
  const historyDocuments: NonNullable<PreparedAgentInput['historyDocuments']> = [];
  const wire = messages.slice(start).flatMap((message, offset) => {
    if (message.deletedSource || (message.attachmentSourceId && deletedSourceIds?.has(message.attachmentSourceId))
      || (message.id && deletedSourceIds?.has(message.id))) return [];
    const wireMessage = { ...message };
    delete wireMessage.sourceTurn;
    delete wireMessage.sourceTurnCount;
    delete wireMessage.attachmentSourceId;
    delete wireMessage.deletedSource;
    delete wireMessage.ambiguousSourceTurn;
    delete wireMessage.historyWindow;
    const messageId = message.id;
    if (message.sourceTurn !== undefined) delete wireMessage.id;
    const index = start + offset;
    if (index === latestIndex && (original || selection?.selected.length || restrictions.hasExclusions)) return { ...wireMessage, attachments };
    if (index >= latestIndex || message.role !== 'user' || !message.attachments?.length) return wireMessage;
    const source = message.attachmentSourceId || messageId;
    const occurrences = new Map<string, number>();
    const remaining = message.attachments.filter(item => {
      if (!attachmentKind(item)) return true;
      if (item.type !== 'document' || onlySelectedDocuments || index < documentStart) return false;
      const name = item.name || '';
      const occurrence = (occurrences.get(name) ?? 0) + 1;
      occurrences.set(name, occurrence);
      const reference: [string, string, number] | undefined = messageId ? [messageId, name, occurrence] : undefined;
      const allowed = !(source && deletedSourceIds?.has(source)) && !(messageId && deletedSourceIds?.has(messageId))
        && (allowedDocuments ? Boolean(reference && allowedDocuments.has(JSON.stringify(reference))) : !restrictions.excludes(item, true));
      if (allowed && reference) historyDocuments.push(reference);
      return allowed;
    });
    if (remaining.length === message.attachments.length) return wireMessage;
    const content = (message.content.trim() || remaining.length) ? message.content : '此前消息包含参考素材。';
    return { ...wireMessage, content, attachments: remaining };
  });
  const input: PreparedAgentInput = { attachments, enableAgentTools, onlySelectedDocuments,
    ...(restrictions.hasExclusions || original?.mediaExclusionsResolved ? { mediaExclusionsResolved: true } : {}),
    ...(savedDocuments || restrictions.excludesHistoryDocuments ? { historyDocuments: savedDocuments ?? historyDocuments } : {}),
    ...(selectedDocumentSources.length ? { selectedDocumentSources } : {}),
    ...(selectedVisualSources.length ? { selectedVisualSources } : {}) };
  return { messages: wire, enableAgentTools, issue, missingVideo: issue === missingMaterial.video, input, uploadSlots };
}
