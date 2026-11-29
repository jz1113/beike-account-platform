export interface CanvasRefNodeData {
  id: string;
  mention: string;
  shortTag: string;
  title: string;
  resolution: string;
  src: string;
}

export type PromptSegment =
  | { type: 'text'; value: string }
  | { type: 'mention'; refIndex: number };

export interface CanvasWorkflowCase {
  id: string;
  tabLabel: string;
  refs: CanvasRefNodeData[];
  output: {
    kind: 'video' | 'image';
    nodeTitle: string;
    resolution: string;
    poster: string;
    video?: string;
    durationText?: string;
    modelId: string;
    modelLabel: string;
    paramsLabel: string;
    segments: PromptSegment[];
  };
}

export const CANVAS_WORKFLOW_CASES: CanvasWorkflowCase[] = [
  {
    id: 'video-workflow',
    tabLabel: '多参图生视频',
    refs: [
      {
        id: 'ref-wusong',
        mention: '图片1',
        shortTag: '图1',
        title: '角色参考 · 武松',
        resolution: '1024 × 1365',
        src: '/inspirations/shadow_puppet_wusong_ref.jpg',
      },
      {
        id: 'ref-tiger',
        mention: '图片2',
        shortTag: '图2',
        title: '主体参考 · 猛虎',
        resolution: '1024 × 1024',
        src: '/inspirations/shadow_puppet_tiger_ref.jpg',
      },
      {
        id: 'ref-scene',
        mention: '图片3',
        shortTag: '图3',
        title: '场景参考 · 景阳冈',
        resolution: '1440 × 810',
        src: '/inspirations/shadow_puppet_scene_ref.jpg',
      },
    ],
    output: {
      kind: 'video',
      nodeTitle: '视频 1 · 新国风皮影短片',
      resolution: '1920 × 1080',
      poster: '/inspirations/shadow_puppet_wusong_tiger_poster.jpg',
      video: '/inspirations/shadow_puppet_wusong_tiger.mp4',
      durationText: '0:05',
      modelId: 'doubao-seedance-2.5',
      modelLabel: 'Seedance 2.5',
      paramsLabel: '全能参考 · 16:9 · 1080p · 5s',
      segments: [
        { type: 'text', value: '参考 ' },
        { type: 'mention', refIndex: 0 },
        { type: 'text', value: ' 武松与 ' },
        { type: 'mention', refIndex: 1 },
        { type: 'text', value: ' 猛虎造型，在 ' },
        { type: 'mention', refIndex: 2 },
        { type: 'text', value: ' 景阳冈夜色背景下展开对峙搏斗，保持传统皮影镂空光影纹理与连贯武术动作运镜。' },
      ],
    },
  },
  {
    id: 'image-workflow',
    tabLabel: '多图参考生图',
    refs: [
      {
        id: 'ref-style',
        mention: '图片1',
        shortTag: '图1',
        title: '材质参考 · 东方丝绸',
        resolution: '1080 × 1440',
        src: '/inspirations/insp_21.jpg',
      },
      {
        id: 'ref-layout',
        mention: '图片2',
        shortTag: '图2',
        title: '版式参考 · 杂志构图',
        resolution: '1080 × 1440',
        src: '/inspirations/insp_13.jpg',
      },
      {
        id: 'ref-tone',
        mention: '图片3',
        shortTag: '图3',
        title: '光影参考 · 自然柔光',
        resolution: '1080 × 1440',
        src: '/inspirations/thumbnails/gen_soup_lily.jpg',
      },
    ],
    output: {
      kind: 'image',
      nodeTitle: '图片 4 · 春日初摘海报',
      resolution: '2048 × 2730',
      poster: '/inspirations/insp_10.jpg',
      modelId: 'seedream-v5.5',
      modelLabel: 'Seedream 5.5',
      paramsLabel: '3:4 · 4K 超清 · 1×',
      segments: [
        { type: 'text', value: '融合 ' },
        { type: 'mention', refIndex: 0 },
        { type: 'text', value: ' 细腻材质表现、' },
        { type: 'mention', refIndex: 1 },
        { type: 'text', value: ' 商业留白版式与 ' },
        { type: 'mention', refIndex: 2 },
        { type: 'text', value: ' 清透自然布光，直出「春日初摘 · 三倍绿意」商业摄影海报。' },
      ],
    },
  },
];

export interface TheaterWorkItem {
  kind: 'video' | 'image';
  orientation: 'landscape' | 'portrait';
  model: string;
  title: string;
  subtitle: string;
  poster: string;
  video?: string;
}

export const THEATER_WORKS: TheaterWorkItem[] = [
  {
    kind: 'video',
    orientation: 'landscape',
    model: 'Seedance 2.5 · 多图参考锁定',
    title: '武松打虎 · 新国风皮影动作短片',
    subtitle: '角色一致 · 光影质感与连续动作分镜成片',
    poster: '/inspirations/shadow_puppet_wusong_tiger_poster.jpg',
    video: '/inspirations/shadow_puppet_wusong_tiger.mp4',
  },
  {
    kind: 'video',
    orientation: 'landscape',
    model: 'Veo 3.1 · 连续空间调度',
    title: '《童年》航拍写实乡村叙事短片',
    subtitle: '高动态写实场景 · 大尺度推进镜头成片',
    poster: '/inspirations/childhood-village/poster.jpg',
    video: '/inspirations/childhood-village/video.mp4',
  },
  {
    kind: 'image',
    orientation: 'portrait',
    model: 'Seedream 4 · 中文字体直出',
    title: '春日初摘 · 三倍绿意商业视觉海报',
    subtitle: 'AI 商业摄影与中文字体排版一体化生成',
    poster: '/inspirations/insp_10.jpg',
  },
  {
    kind: 'video',
    orientation: 'landscape',
    model: '可灵 3.0 · 物理光影微距',
    title: '极简手作纸艺光影微距短片',
    subtitle: '纸张纹理与物理折射 · 微距慢动作视频成片',
    poster: '/inspirations/fold-craft/poster.jpg',
    video: '/inspirations/fold-craft/video.mp4',
  },
  {
    kind: 'image',
    orientation: 'portrait',
    model: 'FLUX / Seedream · 多元素拼贴',
    title: '复古港风穿搭 · 商业杂志级多元素拼贴',
    subtitle: '人像精修 · 胶片质感与多层次平面构图',
    poster: '/inspirations/insp_13.jpg',
  },
  {
    kind: 'image',
    orientation: 'portrait',
    model: 'Seedream 4 · 织物材质表现',
    title: '七夕丝绸喜鹊 · 东方美学节气海报',
    subtitle: '精细织物材质表现 · 品牌节庆视觉海报直出',
    poster: '/inspirations/insp_21.jpg',
  },
];

export const MODEL_ECOSYSTEM_CATEGORIES = [
  { key: 'image', label: '图片生成', detail: '支持 GPT-Image-2.6/2.5/2、Nano Banana 2.1、Seedream 5.5/5.0 Flash、MiniMax-H3-Image、Qwen Image 3' },
  { key: 'video', label: '视频生成', detail: '支持 Seedance 2.5/2.0、Wan 3.0、MAGI-2、Kling 4.0、MiniMax-H3-Max、Omni 1.2 Flash、Vidu Q4' },
  { key: 'chat', label: '多模态对话', detail: '支持 GPT-6.2/6.1、Gemini 4、Claude 5、Grok 4.7、Muse 1.0、DeepSeek V4.1、Kimi K3.1、Qwen 3.8、GLM-5.3' },
] as const;

export type PortalInfoDocKey = 'guide';

export interface PortalInfoSection {
  heading: string;
  body: string;
}

export interface PortalInfoDoc {
  title: string;
  updatedAt: string;
  sections: PortalInfoSection[];
}

export const PORTAL_INFO_DOCS: Record<PortalInfoDocKey, PortalInfoDoc> = {
  guide: {
    title: '帮助与接入指南',
    updatedAt: '适用版本 v2026',
    sections: [
      {
        heading: '1. 快速开启工作台',
        body: '注册并完成登录验证后，即可在对话创作、无限节点画布（/canvas）与技能管理间自由切换；从画布左侧拖入或上传参考素材即可连线生成图像与视频。',
      },
      {
        heading: '2. 平台算力与自有 API 双模式',
        body: '可在工作台左下角「设置 → API 接入」选用平台统一算力按量计费，亦可填写您个人持有的第三方 API Key 与自定义网关地址，切换后仅走自有额度，不扣减平台积分。',
      },
    ],
  },
};

export type ComposerModality = 'agent' | 'image' | 'video';

export const HERO_STAGE_SLIDES = [
  {
    engine: 'Seedance 2.5 · 多图参考视频生成',
    poster: '/inspirations/shadow_puppet_wusong_tiger_poster.jpg',
    video: '/inspirations/shadow_puppet_wusong_tiger.mp4',
    glowClass: 'bg-amber-500/[0.09] dark:bg-amber-500/[0.11]',
  },
  {
    engine: 'Veo 3.1 · 连续空间叙事视频',
    poster: '/inspirations/childhood-village/poster.jpg',
    video: '/inspirations/childhood-village/video.mp4',
    glowClass: 'bg-sky-500/[0.08] dark:bg-sky-400/[0.09]',
  },
  {
    engine: '可灵 3.0 · 物理微距光影视频',
    poster: '/inspirations/fold-craft/poster.jpg',
    video: '/inspirations/fold-craft/video.mp4',
    glowClass: 'bg-zinc-400/[0.12] dark:bg-zinc-300/[0.08]',
  },
  {
    engine: 'Veo 3.1 · 赛博都市霓虹夜景',
    poster: '/inspirations/neon-car/poster.jpg',
    video: '/inspirations/neon-car/video.mp4',
    glowClass: 'bg-sky-500/[0.08] dark:bg-sky-400/[0.09]',
  },
] as const;

export const HERO_COMPOSER_MODES: Array<{
  id: ComposerModality;
  label: string;
  placeholder: string;
  paramPill: string;
  models: Array<{ id: string; name: string }>;
}> = [
  {
    id: 'agent',
    label: 'Agent 对话',
    placeholder: '描述你的创作想法，多模态对话助手协同构思与出图成片…',
    paramPill: '思考强度：默认',
    models: [
      { id: 'gpt-6.2-sol', name: 'GPT-6.2 Sol' },
      { id: 'gemini-4-neon', name: 'Gemini 4 Neon' },
      { id: 'claude-fable-5-2', name: 'Claude Fable 5.2' },
      { id: 'deepseek-v4.1-flash-1017', name: 'DeepSeek V4.1 Flash' },
    ],
  },
  {
    id: 'video',
    label: '视频生成',
    placeholder: 'Seedance 2.5 / MAGI-2 / Wan 3.0 全能参考，上传参考图、输入文字或 @ 引用主体…',
    paramPill: '全能参考 · 16:9 · 1080p · 5s',
    models: [
      { id: 'doubao-seedance-2.5', name: 'Seedance 2.5' },
      { id: 'kling-4.0', name: 'Kling 4.0' },
      { id: 'magi-2', name: 'MAGI-2' },
      { id: 'viduq4-preview', name: 'Vidu Q4' },
    ],
  },
  {
    id: 'image',
    label: '图片生成',
    placeholder: '描述画面主体、光影质感与构图要求，支持上传参考图…',
    paramPill: '3:4 · 2K 超清 · 1×',
    models: [
      { id: 'seedream-v5.5', name: 'Seedream 5.5' },
      { id: 'gpt-image-2.6-flare', name: 'GPT-Image-2.6 Flare' },
      { id: 'gemini-nano-banana-2.1', name: 'Nano Banana 2.1' },
      { id: 'minimax-h3-image', name: 'MiniMax-H3-Image' },
    ],
  },
];
