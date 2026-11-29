import { mediaReferenceSlots } from '@client/shared/media/videoReferences';
import { resolveRefMediaIdentity } from '@client/shared/media/refMediaRegistry';
import {
  formatSubjectMention,
  mentionTokenToName,
  parseSubjectMention,
  PROMPT_MENTION_REGEX,
} from '@shared/domain/prompts/prompt-engine/mentions';

export interface RemapPromptMediaOptions {
  oldVideoFlags?: readonly boolean[];
  newVideoFlags?: readonly boolean[];
  mixedOrder?: boolean;
  /** 可选：节点 ID 到旧媒体 URL 的映射（用于解析 @["canvas-node:xxx","图片1"]） */
  nodeIdToUrl?: ReadonlyMap<string, string>;
}

/**
 * 当画布节点的参考素材发生拖拽重排或删除时，单遍原子重映射提示词中的 @图片N / @视频N 及 @[id,"图片N"] 引用。
 * - 若原引用对应的媒体在新列表中移动到了新槽位，自动更新为新槽位名称（如 @图片1 <-> @图片2）；
 * - 若原引用对应的媒体已被移除，自动褪去 @ 引用外壳保留可读文本，防止误绑到顶替上来序号的其他素材。
 */
export function remapPromptMediaMentions(
  prompt: string,
  oldUrls: string[],
  newUrls: string[],
  options?: RemapPromptMediaOptions,
): string {
  if (!prompt || (oldUrls.length === 0 && newUrls.length === 0)) return prompt;
  if (
    oldUrls.length === newUrls.length &&
    oldUrls.every((url, index) => url === newUrls[index])
  ) {
    return prompt;
  }

  const mixed = Boolean(options?.mixedOrder);
  const oldSlots = mediaReferenceSlots(oldUrls, options?.oldVideoFlags, mixed);
  const newSlots = mediaReferenceSlots(newUrls, options?.newVideoFlags, mixed);

  const oldNameToUrl = new Map<string, string>();
  for (const slot of oldSlots) {
    oldNameToUrl.set(slot.name, slot.url);
  }

  const urlToNewName = new Map<string, string>();
  for (const slot of newSlots) {
    urlToNewName.set(slot.url, slot.name);
  }

  return prompt.replace(new RegExp(PROMPT_MENTION_REGEX.source, 'gi'), (token) => {
    const parsed = parseSubjectMention(token);
    if (parsed) {
      const compactName = parsed.name.replace(/\s+/g, '');
      let targetUrl: string | undefined;
      if (parsed.id.startsWith('canvas-node:')) {
        const nodeId = parsed.id.slice('canvas-node:'.length);
        targetUrl = options?.nodeIdToUrl?.get(nodeId) ?? oldNameToUrl.get(compactName);
      } else {
        targetUrl = resolveRefMediaIdentity(parsed.id) || oldNameToUrl.get(compactName);
      }
      if (!targetUrl || !oldUrls.includes(targetUrl)) {
        return token;
      }
      const nextName = urlToNewName.get(targetUrl);
      if (!nextName) {
        return compactName || parsed.name;
      }
      return formatSubjectMention(parsed.id, nextName);
    }

    const rawName = mentionTokenToName(token);
    const compactName = rawName.replace(/\s+/g, '');
    if (!/^(图片|视频)\d+$/.test(compactName)) {
      return token;
    }

    const oldUrl = oldNameToUrl.get(compactName);
    if (!oldUrl) {
      return token;
    }

    const nextName = urlToNewName.get(oldUrl);
    if (!nextName) {
      return compactName;
    }
    return `@${nextName}`;
  });
}
