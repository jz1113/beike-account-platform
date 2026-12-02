export interface CreationSkillFlow {
  inputLabel: string;
  inputHint: string;
  placeholder: string;
  starter: string;
  output: string;
  steps: string[];
  example: string;
  accept: string;
  inputFormats: string;
  fixedImageAspect?: '16:9';
}

const characterThreeViewFlow: CreationSkillFlow = {
  inputLabel: '上传人物/穿搭参考图',
  inputHint: '上传人物参考图，或直接描述角色外貌、穿搭与画风；支持纯文生图与多图参考。',
  placeholder: '描述人物外貌、服装配饰，或说明 @图片1 锁脸、@图片2 换装等要求…',
  starter: '描述人物外貌、穿搭与画风（可传参考图），生成 16:9 四格三视图设定板',
  output: '固定 16:9 画幅的 1×4 全身三视图+脸部特写防抽卡提示词，自动匹配画风母版与参考图绑定。',
  steps: ['选择画风或上传参考图', '描述外貌与穿搭需求', '生成 16:9 四格设定板'],
  example: '年轻东亚女性，黑长直齐刘海，Y2K甜妹风穿搭，佩戴Y2K金属头饰与黑色颈环，冷白通透瓷肌，韩系清透裸妆，生成超写实商业美妆棚拍风格的 16:9 横版 1×4 全身三视图与正面头肩脸部特写设定板，白色背景。',
  accept: 'image/*', inputFormats: '图片', fixedImageAspect: '16:9',
};

const itemMultiviewFlow: CreationSkillFlow = {
  inputLabel: '上传 1–10 张商品角度/细节图',
  inputHint: '上传 1–10 张商品不同角度或细节参考图，或直接描述商品造型材质；支持单品与多商品批量拆单。',
  placeholder: '补充商品名称、材质卖点，或说明需重点放大的细节部位（默认自动剥离模特背景）…',
  starter: '上传 1–10 张商品图（或描述商品特征），生成 16:9 正侧背三视图与细节纹理展板',
  output: '固定 16:9 画幅的上三视图 + 下圆角细节纹理微距展板提示词，自动盘点多图分工与短标签。',
  steps: ['上传 1–10 张商品参考图', '确认呈现模式与特写布局', '生成 16:9 物品多视图展板'],
  example: '保留参考图中的黄黑条纹珊瑚绒小蜜蜂宠物马甲，彻底剥离模特与背景杂物，还原饱满立体净身单品；生成 16:9 横版纯白底（#FFFFFF）商业展板（全图标题与短标签统一采用不加粗细宋体直印纯白底、无灰色胶囊底框）：上区为服装三视图（正面、侧面、背面），下区左组饰品细节（触角细节、翅膀细节、领口包边）配右组面料纹理（翅膀连接、面料纹理）圆角微距特写框。',
  accept: 'image/*', inputFormats: '图片', fixedImageAspect: '16:9',
};

const BUILTIN_CREATION_FLOWS: Record<string, CreationSkillFlow> = {
  'beike-character-three-view': characterThreeViewFlow,
  'beike-item-multiview': itemMultiviewFlow,
};

export interface SkillAspectSource {
  id?: string;
  prompt?: string;
  files?: ReadonlyArray<{ path: string }>;
}

export function creationSkillFlow(id: string | undefined): CreationSkillFlow | undefined {
  const normalized = id?.replace(/^assistant:/, '');
  return normalized ? BUILTIN_CREATION_FLOWS[normalized] : undefined;
}

/** 识别内置“人物三视图”及其复制/微调后的自定义副本。 */
export function isCharacterThreeViewSkill(source?: SkillAspectSource | null): boolean {
  if (!source) return false;
  if (source.id?.replace(/^assistant:/, '') === 'beike-character-three-view') return true;
  if (source.files?.some(file => file.path === 'references/style-profiles.md')) return true;
  const prompt = source.prompt || '';
  return /(?:1×4|1x4)/.test(prompt) && prompt.includes('正面头肩脸部特写');
}

/** 识别内置“物品多视图”及其复制/微调后的自定义副本。 */
export function isItemMultiviewSkill(source?: SkillAspectSource | null): boolean {
  if (!source) return false;
  if (source.id?.replace(/^assistant:/, '') === 'beike-item-multiview') return true;
  if (source.files?.some(file => file.path === 'references/category-profiles.md')) return true;
  const prompt = source.prompt || '';
  return (prompt.includes('物品三视图') || prompt.includes('服装三视图')) && prompt.includes('58%');
}

/** 解析技能固定输出的图片画幅（如人物三视图与物品多视图均固定 16:9）。 */
export function skillFixedImageAspect(source?: SkillAspectSource | null): '16:9' | undefined {
  const flowAspect = creationSkillFlow(source?.id)?.fixedImageAspect;
  if (flowAspect) return flowAspect;
  return isCharacterThreeViewSkill(source) || isItemMultiviewSkill(source) ? '16:9' : undefined;
}

export function creationSkillAcceptsAttachment(flow: CreationSkillFlow, type: string, name = ''): boolean {
  const allowed = flow.accept.split(',');
  if (type === 'image' || type === 'video') return allowed.includes(`${type}/*`);
  return type === 'document' && allowed.some(format => format.startsWith('.') && name.toLowerCase().endsWith(format));
}

export function creationSkillAttachmentIssue(flow: CreationSkillFlow, attachments: readonly { type: string; name?: string }[]): string | undefined {
  const unsupported = attachments.filter(item => !creationSkillAcceptsAttachment(flow, item.type, item.name));
  if (unsupported.length) {
    return `此技能支持${flow.inputFormats}。请移除不支持的素材：${unsupported.map(item => item.name || '附件').join('、')}。`;
  }
}

/** 剥离注入的【强指令·...】片段，保留技能标签与用户正文。 */
export function stripSkillStrongDirectives(prompt: string): string {
  return prompt.replace(/【强指令·[^】]+】[^【\n]*?[！。；]\s*/g, '').trim();
}

/** 剥离技能标签与注入的【强指令·...】前缀，保留用户实际输入正文。 */
export function stripSkillPromptDirectives(prompt: string): string {
  return stripSkillStrongDirectives(prompt.replace(/#\[skill:[^\]]+\]\s*/gi, ''));
}

/** Replace the previous skill tag and clear an untouched starter from that skill. */
export function skillActivationPrompt(title: string, current: string, override?: string): string {
  const token = `#[skill:${title}]`;
  let body = (override ?? current).replace(/#\[skill:[^\]]+\]\s*/gi, '').trim();
  const isUntouchedStarter = Object.values(BUILTIN_CREATION_FLOWS).some(flow => flow.starter === body);
  if (override === undefined && isUntouchedStarter) body = '';
  return body ? `${token} ${body} ` : `${token} `;
}

export function creationSkillInputIssue(id: string | undefined, prompt: string, hasMedia: boolean): string | undefined {
  const flow = creationSkillFlow(id);
  if (!flow) return;
  const body = stripSkillPromptDirectives(prompt);
  if (!hasMedia && (!body || body === flow.starter)) return flow.inputHint;
}
