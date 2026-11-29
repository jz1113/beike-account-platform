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
  requiresMedia?: boolean;
  fixedImageAspect?: '16:9';
}

export const CREATION_SKILL_MEDIA_REQUIRED = '请先上传要分析的图片或视频。';

const FLOWS: Record<string, CreationSkillFlow> = {
  'beike-prompt-extraction': {
    inputLabel: '上传图片或视频', inputHint: '先上传要分析的素材，可补充只提取构图、动作或完整风格。',
    placeholder: '想提取哪些内容？例如：保留构图和光线，替换成我的商品…',
    starter: '请分析我上传的图片或视频，提取主体、构图、光线、动作与风格，输出可直接使用的提示词。',
    output: '图片提示词，或按镜头拆分的视频提示词；事实与推测分别说明。',
    steps: ['上传素材', '提取与核对', '复用提示词'],
    example: '请提取这份素材的构图、镜头和光线，分别说明可见事实与推测，保留原画面风格。',
    accept: 'image/*,video/*', inputFormats: '图片、视频', requiresMedia: true,
  },
  'beike-cinematic-storyboard': {
    inputLabel: '添加参考素材', inputHint: '用一句话描述故事；可补充总时长、画幅和人物参考。',
    placeholder: '故事讲什么？想拍多长、什么画幅？',
    starter: '请把我的故事想法整理成电影分镜，先给镜头表，再给各镜头可独立使用的视频提示词。',
    output: '连续分镜表、逐镜视频提示词；需要时补充关键帧图片提示词。',
    steps: ['描述故事', '确认分镜', '逐镜生成'],
    example: '雨后车站，一位成年摄影师拾起旧照片，抬头看见远处同样的自己。16秒、16:9，拆为两个8秒镜头。',
    accept: 'image/*,.pdf,.docx,.txt,.md', inputFormats: '图片、PDF、DOCX、TXT、Markdown',
  },
  'beike-character-three-view': {
    inputLabel: '上传人物/穿搭参考图',
    inputHint: '上传人物参考图，或直接描述角色外貌、穿搭与画风；支持纯文生图与多图参考。',
    placeholder: '描述人物外貌、服装配饰，或说明 @图片1 锁脸、@图片2 换装等要求…',
    starter: '描述人物外貌、穿搭与画风（可传参考图），生成 16:9 四格三视图设定板',
    output: '固定 16:9 画幅的 1×4 全身三视图+脸部特写防抽卡提示词，自动匹配画风母版与参考图绑定。',
    steps: ['选择画风或上传参考图', '描述外貌与穿搭需求', '生成 16:9 四格设定板'],
    example: '年轻东亚女性，黑长直齐刘海，Y2K甜妹风穿搭，佩戴Y2K金属头饰与黑色颈环，冷白通透瓷肌，韩系清透裸妆，生成超写实商业美妆棚拍风格的 16:9 横版 1×4 全身三视图与正面头肩脸部特写设定板，白色背景。',
    accept: 'image/*', inputFormats: '图片', fixedImageAspect: '16:9',
  },
  'beike-ugc-product-sales': {
    inputLabel: '添加商品素材', inputHint: '上传商品图或填写商品信息，补充真实卖点、受众和视频时长。',
    placeholder: '卖什么商品？面向谁？有哪些真实卖点，想拍多长？',
    starter: '请根据我的商品图或商品信息，设计自然生活化的达人带货视频，先给口播与镜头安排，再给完整视频提示词。',
    output: '有事实依据的口播脚本、商品演示镜头与可执行的视频提示词。',
    steps: ['提供商品信息', '确认口播与演示', '生成视频镜头'],
    example: '米白与深蓝色头戴式耳机，只展示外观，不写未知性能。面向年轻通勤人群，8秒9:16，展示佩戴与取下动作。',
    accept: 'image/*,.pdf,.docx,.txt,.md', inputFormats: '图片、PDF、DOCX、TXT、Markdown',
  },
};

export interface SkillAspectSource {
  id?: string;
  prompt?: string;
  files?: ReadonlyArray<{ path: string }>;
}

export function creationSkillFlow(id: string | undefined): CreationSkillFlow | undefined {
  return id ? FLOWS[id.replace(/^assistant:/, '')] : undefined;
}

/** 识别内置“人物三视图”及其复制/微调后的自定义副本。 */
export function isCharacterThreeViewSkill(source?: SkillAspectSource | null): boolean {
  if (!source) return false;
  if (source.id?.replace(/^assistant:/, '') === 'beike-character-three-view') return true;
  if (source.files?.some(file => file.path === 'references/style-profiles.md')) return true;
  const prompt = source.prompt || '';
  return /(?:1×4|1x4)/.test(prompt) && prompt.includes('正面头肩脸部特写');
}

/** 解析技能固定输出的图片画幅（如人物三视图固定 16:9）。 */
export function skillFixedImageAspect(source?: SkillAspectSource | null): '16:9' | undefined {
  const flowAspect = creationSkillFlow(source?.id)?.fixedImageAspect;
  if (flowAspect) return flowAspect;
  return isCharacterThreeViewSkill(source) ? '16:9' : undefined;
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
  if (override === undefined && Object.values(FLOWS).some(flow => flow.starter === body)) body = '';
  return body ? `${token} ${body} ` : `${token} `;
}

export function creationSkillInputIssue(id: string | undefined, prompt: string, hasMedia: boolean): string | undefined {
  const flow = creationSkillFlow(id);
  if (!flow) return;
  if (flow.requiresMedia && !hasMedia) return CREATION_SKILL_MEDIA_REQUIRED;
  const body = stripSkillPromptDirectives(prompt);
  if (!hasMedia && (!body || body === flow.starter)) return flow.inputHint;
}
