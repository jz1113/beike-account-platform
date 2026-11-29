import type { TranslationKey } from '@client/shared/i18n';

export interface PromptSkillCatalogItem {
  id: string;
  label: string;
  modelId: string;
  skillId: string;
  defaultMode: 'first_frame' | 'omni' | 'text';
  labelKey: TranslationKey;
  tagKey: TranslationKey;
}

// Retain saved model choices when reopening old nodes. The picker requires a live skill match.
export const PROMPT_SKILL_CATALOG: PromptSkillCatalogItem[] = [
  { id: 'wan3.0-video', label: 'Wan 3.0 官方提示词整理', modelId: 'wan3.0-video', skillId: 'alibaba-wan-video-prompt', defaultMode: 'omni', labelKey: 'canvasNodes.skills.wan', tagKey: 'canvasNodes.skills.omni' },
  { id: 'doubao-seedance-2.0', label: 'Seedance 2.0 导演级分镜', modelId: 'doubao-seedance-2.0', skillId: 'volcengine-seedance-2-prompt', defaultMode: 'omni', labelKey: 'canvasNodes.skills.seedance20', tagKey: 'canvasNodes.skills.multimodal' },
  { id: 'doubao-seedance-2.5', label: 'Seedance 2.5 音画叙事编排', modelId: 'doubao-seedance-2.5', skillId: 'volcengine-seedance-2-prompt', defaultMode: 'omni', labelKey: 'canvasNodes.skills.seedance25', tagKey: 'canvasNodes.skills.long' },
  { id: 'veo3.1', label: 'Google Veo 3.1 电影级运镜', modelId: 'veo3.1', skillId: 'google-veo-prompt', defaultMode: 'first_frame', labelKey: 'canvasNodes.skills.veo', tagKey: 'canvasNodes.skills.sync' },
  { id: 'kling-video-v3', label: '可灵 3.0 运动与物理细化', modelId: 'kling-video-v3', skillId: 'kling-video-prompt', defaultMode: 'first_frame', labelKey: 'canvasNodes.skills.kling', tagKey: 'canvasNodes.skills.motion' },
  { id: 'kling-video-v3-omni', label: '可灵 3.0 Omni 多主体参考', modelId: 'kling-video-v3-omni', skillId: 'kling-video-prompt', defaultMode: 'omni', labelKey: 'canvasNodes.skills.klingOmni', tagKey: 'canvasNodes.skills.imageVideo' },
  { id: 'viduq3-turbo', label: 'Vidu Q3 主体一致性编排', modelId: 'viduq3-turbo', skillId: 'shengshu-vidu-prompt', defaultMode: 'omni', labelKey: 'canvasNodes.skills.vidu3', tagKey: 'canvasNodes.skills.multiImage' },
  { id: 'viduq4-preview', label: 'Vidu Q4 影视级镜头语法', modelId: 'viduq4-preview', skillId: 'shengshu-vidu-prompt', defaultMode: 'omni', labelKey: 'canvasNodes.skills.vidu4', tagKey: 'canvasNodes.skills.hd' },
  { id: 'MiniMax-H3', label: '海螺 / H3 情绪与镜头调度', modelId: 'MiniMax-H3', skillId: 'minimax-hailuo-video-prompt', defaultMode: 'first_frame', labelKey: 'canvasNodes.skills.hailuo', tagKey: 'canvasNodes.skills.acting' },
  { id: 'grok-imagine-video-1.5', label: 'Grok 1.5 动态视觉与音色', modelId: 'grok-imagine-video-1.5', skillId: 'openai-sora-2-prompt', defaultMode: 'omni', labelKey: 'canvasNodes.skills.grok', tagKey: 'canvasNodes.skills.audioVisual' },
  { id: 'sora-2', label: 'OpenAI Sora 2 连续时空叙事', modelId: 'sora-2', skillId: 'openai-sora-2-prompt', defaultMode: 'text', labelKey: 'canvasNodes.skills.sora', tagKey: 'canvasNodes.skills.narrative' },
];

export interface DiffToken {
  type: 'same' | 'added' | 'removed';
  text: string;
}

export function computePromptDiff(beforeText: string, afterText: string): DiffToken[] {
  const a = beforeText.trim();
  const b = afterText.trim();
  if (!a && !b) return [];
  if (!a) return [{ type: 'added', text: b }];
  if (!b) return [{ type: 'removed', text: a }];
  if (a === b) return [{ type: 'same', text: b }];

  const tokenize = (str: string) =>
    str.match(/[\u4e00-\u9fa5]|[a-zA-Z0-9_@]+|\s+|[^\s\u4e00-\u9fa5a-zA-Z0-9_@]+/g) || [];

  const tokensA = tokenize(a);
  const tokensB = tokenize(b);
  const m = tokensA.length;
  const n = tokensB.length;

  if (m * n > 90000) {
    return [
      { type: 'removed', text: a },
      { type: 'added', text: b },
    ];
  }

  const dp: Uint16Array[] = Array.from({ length: m + 1 }, () => new Uint16Array(n + 1));
  for (let i = m - 1; i >= 0; i--) {
    for (let j = n - 1; j >= 0; j--) {
      if (tokensA[i] === tokensB[j]) dp[i][j] = dp[i + 1][j + 1] + 1;
      else dp[i][j] = Math.max(dp[i + 1][j], dp[i][j + 1]);
    }
  }

  const raw: DiffToken[] = [];
  let i = 0;
  let j = 0;
  while (i < m && j < n) {
    if (tokensA[i] === tokensB[j]) {
      raw.push({ type: 'same', text: tokensA[i] });
      i++;
      j++;
    } else if (dp[i + 1][j] >= dp[i][j + 1]) {
      raw.push({ type: 'removed', text: tokensA[i] });
      i++;
    } else {
      raw.push({ type: 'added', text: tokensB[j] });
      j++;
    }
  }
  while (i < m) raw.push({ type: 'removed', text: tokensA[i++] });
  while (j < n) raw.push({ type: 'added', text: tokensB[j++] });

  const merged: DiffToken[] = [];
  for (const item of raw) {
    const prev = merged[merged.length - 1];
    if (prev && prev.type === item.type) prev.text += item.text;
    else merged.push({ ...item });
  }
  return merged;
}
