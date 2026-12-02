import { resolveSkillKind, type AssistantSkill } from '@shared/domain/assistant/skills/types';
import { creationSkillFlow, isCharacterThreeViewSkill, isItemMultiviewSkill, stripSkillPromptDirectives } from './creationSkillFlows';
import type { SkillItem } from './skillTypes';

export interface CreationSkillSlot {
  id: string;
  label: string;
  defaultValue: string;
  placeholder: string;
  hint: string;
  kind: 'text' | 'select';
  options?: string[];
  buildInstruction: (value: string) => string;
}

export interface CreationSkillModifiableSummary {
  /** 技能的参考素材引导 */
  uploadSlotLabel: string;
  /** 输入框引导提示文案 */
  composerPlaceholder: string;
  /** 可修改的参数槽位列表 */
  slots: CreationSkillSlot[];
}

const THREE_VIEW_SLOTS: CreationSkillSlot[] = [
  {
    id: 'visualStyle',
    label: '画风锁定',
    defaultValue: '超写实商业美妆真人',
    placeholder: '选择目标画风母版',
    hint: '切换专属渲染语言与防抽卡负面词，严禁不同画风混词',
    kind: 'select',
    options: [
      '超写实商业美妆真人',
      '日系动漫二次元',
      '精致韩漫 / 都市条漫',
      '游戏原画 / 国风厚涂',
      '3D 动画电影渲染',
      '3D 盲盒潮玩手办',
      '电影大师银幕定妆',
      '爆款短剧 / 电商剧主角',
      '日常自然实拍真人',
      '东方古风 / 仙侠影视真人',
    ],
    buildInstruction: (value: string) =>
      `【强指令·画风锁定】严格采用「${value}」风格母版及专属负面词，严禁混入其他画风渲染词。`,
  },
];

const ITEM_MULTIVIEW_SLOTS: CreationSkillSlot[] = [
  {
    id: 'itemDisplayMode',
    label: '主体呈现',
    defaultValue: '净身立体单品（剥离模特/宠物/背景）',
    placeholder: '选择商品主体呈现方式',
    hint: '默认剥离参考图模特、宠物、人手与衣架，还原饱满独立立体单品',
    kind: 'select',
    options: [
      '净身立体单品（剥离模特/宠物/背景）',
      '保留穿戴载体（统一模特/宠物三视图）',
    ],
    buildInstruction: (value: string) =>
      `【强指令·主体呈现】严格采用「${value}」模式呈现三视图与特写主体。`,
  },
  {
    id: 'detailLayout',
    label: '特写布局',
    defaultValue: '自动适配（3细节 + 1~2纹理）',
    placeholder: '选择下区细节纹理排版',
    hint: '基础极简款自动优先 3+1 四框，多配件款用 3+2 五框，严禁凑数编造部件',
    kind: 'select',
    options: [
      '自动适配（3细节 + 1~2纹理）',
      '3+2 五框（3结构细节 + 2工艺纹理）',
      '3+1 四框（3结构细节 + 1宽幅纹理）',
    ],
    buildInstruction: (value: string) =>
      `【强指令·特写布局】下区严格按「${value}」排列圆角微距特写框。`,
  },
  {
    id: 'labelStyle',
    label: '文字标注',
    defaultValue: '同款中文标注版（不加粗细宋体 + 纯白底无框）',
    placeholder: '选择展板文字渲染方式',
    hint: '默认在纯白背景（#FFFFFF）直印不加粗常规细宋体标题与 2～6 字短标签（无胶囊灰底框）；无字版专供下游垫图',
    kind: 'select',
    options: [
      '同款中文标注版（不加粗细宋体 + 纯白底无框）',
      '纯净无字展板（仅保留三视图与特写框）',
    ],
    buildInstruction: (value: string) =>
      value.includes('纯净无字')
        ? `【强指令·文字标注】严格执行「${value}」，全图采用纯白底（#FFFFFF），无字模式下禁止生成任何汉字或字母。`
        : `【强指令·文字标注】严格执行「${value}」，全图所有标题与短标签统一采用不加粗常规细宋体直接排印在纯白背景（#FFFFFF）上，严禁加粗黑体或添加灰色胶囊文字底框。`,
  },
];

function extractDefaultFromText(text: string): string | null {
  const match = text.match(/[（(]默认[：:]\s*([^）)\s,，。]+)[）)]/);
  return match?.[1]?.trim() || null;
}

function isFirstPersonScholarSkill(idOrTitle: string, prompt: string): boolean {
  return (
    idOrTitle.includes('creation-first-person-scholar') ||
    idOrTitle.includes('金榜题名') ||
    idOrTitle.includes('金榜提名') ||
    (prompt.includes('丁显') && prompt.includes('状元'))
  );
}

/**
 * 解析创作技能在使用时可供用户修改的参数槽位与上传引导。
 */
export function resolveCreationSkillModifiableSummary(
  source: Pick<SkillItem, 'id' | 'title' | 'description' | 'prompt' | 'promptGuide' | 'assetGuide' | 'files'> | AssistantSkill,
): CreationSkillModifiableSummary {
  const id = (source.id || '').replace(/^assistant:/, '');
  const flow = creationSkillFlow(id);
  const title = 'title' in source ? source.title : (source.displayName || source.name);
  const description = source.description || '';
  const prompt = ('prompt' in source && source.prompt) || '';
  const promptGuide = 'title' in source ? (source.promptGuide || '') : (source.meta?.promptGuide || '');
  const assetGuide = 'title' in source ? (source.assetGuide || '') : (source.meta?.assetGuide || '');
  if (isCharacterThreeViewSkill(source)) {
    return {
      uploadSlotLabel: flow?.inputLabel || assetGuide || '上传人物/穿搭参考图',
      composerPlaceholder: flow?.placeholder || promptGuide || '描述人物外貌、服装配饰，或说明 @图片1 锁脸、@图片2 换装等要求…',
      slots: THREE_VIEW_SLOTS,
    };
  }
  if (isItemMultiviewSkill(source)) {
    return {
      uploadSlotLabel: flow?.inputLabel || assetGuide || '上传 1–10 张商品角度/细节图',
      composerPlaceholder: flow?.placeholder || promptGuide || '补充商品名称、材质卖点，或说明需重点放大的细节部位（默认自动剥离模特背景）…',
      slots: ITEM_MULTIVIEW_SLOTS,
    };
  }
  if (flow) {
    return {
      uploadSlotLabel: flow.inputLabel,
      composerPlaceholder: flow.placeholder,
      slots: [],
    };
  }

  if (isFirstPersonScholarSkill(`${id} ${title}`, prompt)) {
    const defaultName = extractDefaultFromText(description) || '丁显';
    return {
      uploadSlotLabel: assetGuide || '改状元姓名给强指令',
      composerPlaceholder: `可直接输入要修改的状元姓名（默认：${defaultName}）、垫图参考要求或补充强指令…`,
      slots: [
        {
          id: 'protagonistName',
          label: '状元姓名',
          defaultValue: defaultName,
          placeholder: `默认：${defaultName}（输入新姓名生成强指令）`,
          hint: '自动生成全局强指令，同步替换金榜唱名、路人回头议论、官绅递名帖与殿试宣读台词',
          kind: 'text',
          buildInstruction: (value: string) =>
            `【强指令·修改状元姓名】将脚本中所有主角状元姓名“${defaultName}”全部替换为“${value}”（含金榜唱名“一甲第一名——${value}！”、路人议论“${value}？”、官绅称呼、礼官宣读“新科进士${value}——上前”及殿试诏书“今科殿试——${value}”），全程严格执行新姓名！`,
        },
        {
          id: 'costumeStyle',
          label: '朝代与官服',
          defaultValue: '灰青士子服 → 深朱砂红状元袍',
          placeholder: '选择或输入官服制式',
          hint: 'VIDEO 01 保持士子服，VIDEO 02 御前钦点后由内侍真实披上状元红袍',
          kind: 'select',
          options: [
            '灰青士子服 → 深朱砂红状元袍',
            '宋制青衫 → 宋制朱红官袍配长翅乌纱帽',
            '明制蓝衫 → 明制大红状元吉服配乌纱展翅帽',
            '唐制素色圆领衫 → 唐制绯红进士官袍',
          ],
          buildInstruction: (value: string) =>
            `【强指令·服饰与朝代】服饰形制设定为“${value}”，保留真实织物纹理与穿脱垂坠感。`,
        },
        {
          id: 'audioStyle',
          label: '声音与配乐',
          defaultValue: '无配乐 · 纯真实同期声',
          placeholder: '选择声音氛围设定',
          hint: '控制唱名、马蹄、礼鼓、诏书同期声与配乐比例',
          kind: 'select',
          options: [
            '无配乐 · 纯真实同期声',
            '极低音量古代雅乐/礼乐铺底（不盖台词与同期声）',
            '强化皇城礼鼓共鸣与大殿空间回响',
          ],
          buildInstruction: (value: string) =>
            `【强指令·声音设计】声音氛围采用“${value}”，确保唱名、马蹄、诏书与礼鼓层次清晰。`,
        },
        {
          id: 'sceneOverride',
          label: '自定义强指令',
          defaultValue: '',
          placeholder: '补充画面细节、天气光线或台词微调…',
          hint: '作为附加高优先级创作要求注入本次生成',
          kind: 'text',
          buildInstruction: (value: string) => `【强指令·画面微调】${value.replace(/[！。；]+$/, '')}。`,
        },
      ],
    };
  }

  return {
    uploadSlotLabel: assetGuide || '上传参考垫图',
    composerPlaceholder: promptGuide || `描述你想用「${title}」创作的内容…`,
    slots: [],
  };
}

const TEXT_SLOT_MARKER = '\uE000SLOT\uE001';

/**
 * 从当前提示词文本中反解各槽位已选中的强指令值，用于创作栏「创作设置」浮层同步回显。
 */
export function parseCreationSkillOverridesFromPrompt(
  prompt: string,
  slots: readonly CreationSkillSlot[],
): Record<string, string> {
  const result: Record<string, string> = {};
  for (const slot of slots) {
    if (slot.kind === 'select') {
      if (!slot.options?.length) continue;
      const matched = slot.options.find(
        (option) => option !== slot.defaultValue && prompt.includes(slot.buildInstruction(option)),
      );
      result[slot.id] = matched ?? slot.defaultValue;
      continue;
    }

    const template = slot.buildInstruction(TEXT_SLOT_MARKER);
    const markerIndex = template.indexOf(TEXT_SLOT_MARKER);
    if (markerIndex === -1) continue;
    const prefix = template.slice(0, markerIndex);
    const rest = template.slice(markerIndex + TEXT_SLOT_MARKER.length);
    const nextMarkerIndex = rest.indexOf(TEXT_SLOT_MARKER);
    const suffixAnchor = nextMarkerIndex === -1 ? rest : rest.slice(0, nextMarkerIndex);

    const start = prefix ? prompt.indexOf(prefix) : -1;
    if (start === -1) continue;
    const valueStart = start + prefix.length;
    const valueEnd = suffixAnchor
      ? prompt.indexOf(suffixAnchor, valueStart)
      : prompt.slice(valueStart).search(/[！。；\n]/);
    const resolvedEnd = suffixAnchor
      ? valueEnd
      : valueEnd === -1
        ? prompt.length
        : valueStart + valueEnd;
    if (resolvedEnd <= valueStart) continue;

    const extracted = prompt.slice(valueStart, resolvedEnd).trim();
    if (
      extracted &&
      extracted !== slot.defaultValue &&
      !extracted.includes('【强指令·') &&
      !extracted.includes('\n') &&
      prompt.includes(slot.buildInstruction(extracted))
    ) {
      result[slot.id] = extracted;
    }
  }
  return result;
}

/**
 * 将用户在可修改槽位中填写的内容合成为提示词中的强指令片段，并与现有输入融合。
 */
export function applyCreationSkillOverridesToPrompt(
  currentPrompt: string,
  skillTitle: string,
  overrides: Record<string, string>,
  slots: CreationSkillSlot[],
): string {
  const skillToken = `#[skill:${skillTitle}]`;
  const instructions: string[] = [];

  for (const slot of slots) {
    const raw = (overrides[slot.id] ?? '').trim();
    if (!raw || raw === slot.defaultValue) continue;
    instructions.push(slot.buildInstruction(raw));
  }

  const stripped = stripSkillPromptDirectives(currentPrompt);

  const parts = [skillToken];
  if (instructions.length > 0) {
    parts.push(instructions.join(' '));
  }
  if (stripped) {
    parts.push(stripped);
  }
  return parts.join(' ').trim() + ' ';
}

/**
 * 提取参数选项的精简展示标签与补充说明（去除冗余括号）。
 */
export function resolveCreationSkillOptionDisplay(
  option: string,
): { label: string; description?: string } {
  const match = option.match(/^(.*?)[（(]([^）)]+)[）)]$/);
  if (match && match[1].trim()) {
    return { label: match[1].trim(), description: match[2].trim() };
  }
  return { label: option };
}

/**
 * 在提交生成/对话前，将外部状态栏中的自定义创作参数合成为模型可读强指令；
 * 未改动任何默认参数时不污染原始提示词。
 */
export function mergeCreationSkillOverridesForSubmit(
  prompt: string,
  skill: AssistantSkill | null | undefined,
  overrides: Record<string, string> | undefined,
): string {
  if (!skill || resolveSkillKind(skill) !== 'creation') return prompt;
  // 旧版草稿可能包含已下线的预设指令，按原模板识别，保留正文中的明确要求。
  const currentPrompt = isCharacterThreeViewSkill(skill)
    ? prompt
        .replace(/【强指令·参考职责】按「[^」\n]+」模式精准锚定角色特征与参考图职责。[^\S\n]*/g, '')
        .replace(/【强指令·特写配饰】第4格正面头肩脸部特写采用「[^」\n]+」，并与前三格全身配饰严格统一。[^\S\n]*/g, '')
    : prompt;
  if (!overrides) return currentPrompt;
  const { slots } = resolveCreationSkillModifiableSummary(skill);
  const hasCustom = slots.some((slot) => {
    const value = (overrides[slot.id] ?? '').trim();
    return Boolean(value && value !== slot.defaultValue);
  });
  if (!hasCustom) return currentPrompt;
  const title = skill.displayName || skill.name;
  return applyCreationSkillOverridesToPrompt(currentPrompt, title, overrides, slots).trim();
}
