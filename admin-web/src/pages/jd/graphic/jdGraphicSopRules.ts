import type {
  BizRuleConfig,
  JdContentItem,
  JdQualityGrade,
  JdSkuPoolItem,
} from '@/services/manage/types';

export interface SopWordHit {
  word: string;
  category:
    | '连读误伤'
    | '穿搭日用'
    | '营销职场'
    | '数码擦边'
    | '广告法夸大'
    | '外站导流'
    | 'AI套话';
  suggestion: string;
  severity: 'error' | 'warning';
}

export interface SopCheckIssue {
  id: string;
  severity: 'error' | 'warning';
  dimension: '标题' | '正文' | '图片' | '类目品牌' | '敏感词';
  message: string;
}

export interface SopEvaluationResult {
  score: number;
  titleLength: number;
  bodyLength: number;
  hasSpaceBreakInTitle: boolean;
  hasBodyPunctuation: boolean;
  wordHits: SopWordHit[];
  issues: SopCheckIssue[];
  specialHints: string[];
}

export const SOP_SENSITIVE_RULES: Array<{
  pattern: string;
  category: SopWordHit['category'];
  suggestion: string;
  severity: 'error' | 'warning';
}> = [
  {
    pattern: '冬日治愈',
    category: '连读误伤',
    suggestion: '替换为「冬日温暖治愈感」（避开跨词连读“日治”）',
    severity: 'error',
  },
  {
    pattern: '宝藏独立',
    category: '连读误伤',
    suggestion: '替换为「宝藏小众设计」（避开跨词连读“藏独”）',
    severity: 'error',
  },
  {
    pattern: '蟹肉棒',
    category: '连读误伤',
    suggestion: '替换为「蟹味柳」',
    severity: 'warning',
  },
  {
    pattern: '悄咪咪',
    category: '连读误伤',
    suggestion: '替换为「悄悄」',
    severity: 'warning',
  },
  {
    pattern: '飞天小女警',
    category: '连读误伤',
    suggestion: '替换为「经典卡通联名」',
    severity: 'warning',
  },
  {
    pattern: '私服',
    category: '穿搭日用',
    suggestion: '替换为「日常穿搭」',
    severity: 'warning',
  },
  {
    pattern: '水手服',
    category: '穿搭日用',
    suggestion: '替换为「学院海军领」',
    severity: 'warning',
  },
  {
    pattern: '维尼熊',
    category: '穿搭日用',
    suggestion: '替换为「卡通熊图案」',
    severity: 'error',
  },
  {
    pattern: '小熊',
    category: '穿搭日用',
    suggestion: '替换为「卡通小熊图案 / 萌趣熊纹」',
    severity: 'warning',
  },
  {
    pattern: '桃花色',
    category: '穿搭日用',
    suggestion: '替换为「粉桃色」',
    severity: 'warning',
  },
  {
    pattern: '白手套',
    category: '穿搭日用',
    suggestion: '替换为「白色手套单品」',
    severity: 'warning',
  },
  {
    pattern: '万能',
    category: '营销职场',
    suggestion: '替换为「百搭多用 / 多场景适配」',
    severity: 'warning',
  },
  {
    pattern: '清仓',
    category: '营销职场',
    suggestion: '替换为「换季特惠 / 限时直降」',
    severity: 'error',
  },
  {
    pattern: '御用',
    category: '营销职场',
    suggestion: '替换为「同款常备」',
    severity: 'warning',
  },
  {
    pattern: '社畜',
    category: '营销职场',
    suggestion: '替换为「上班族 / 打工人」',
    severity: 'warning',
  },
  {
    pattern: '隐形耳机',
    category: '数码擦边',
    suggestion: '替换为「迷你入耳式耳机」',
    severity: 'warning',
  },
  {
    pattern: '调教',
    category: '数码擦边',
    suggestion: '替换为「参数调校」',
    severity: 'error',
  },
  {
    pattern: '救星',
    category: '广告法夸大',
    suggestion: '删除绝对化疗效词，改写具体使用感受',
    severity: 'error',
  },
  {
    pattern: '根源',
    category: '广告法夸大',
    suggestion: '严禁宣称“根源解决”，改为日常养护体验',
    severity: 'error',
  },
  {
    pattern: '消肿',
    category: '广告法夸大',
    suggestion: '非药品医疗器械严禁功效断言',
    severity: 'error',
  },
  {
    pattern: '样样行',
    category: '广告法夸大',
    suggestion: '改写具体功能点',
    severity: 'error',
  },
  {
    pattern: '弯道超车',
    category: '广告法夸大',
    suggestion: '改写客观使用对比',
    severity: 'error',
  },
  {
    pattern: '妈生底色',
    category: '广告法夸大',
    suggestion: '改为「自然清透妆感 / 贴肤表现」',
    severity: 'error',
  },
  {
    pattern: '国家级',
    category: '广告法夸大',
    suggestion: '删除极限违禁词',
    severity: 'error',
  },
  {
    pattern: '抗氧化',
    category: '广告法夸大',
    suggestion: '普通食品严禁宣传保健/抗衰功效',
    severity: 'error',
  },
  {
    pattern: '延缓衰老',
    category: '广告法夸大',
    suggestion: '普通食品严禁宣传医疗保健功效',
    severity: 'error',
  },
  {
    pattern: '保护视力',
    category: '广告法夸大',
    suggestion: '普通食品严禁宣传医疗保健功效',
    severity: 'error',
  },
  {
    pattern: '增强记忆力',
    category: '广告法夸大',
    suggestion: '普通食品严禁宣传医疗保健功效',
    severity: 'error',
  },
  {
    pattern: '淘宝',
    category: '外站导流',
    suggestion: '严禁出现外站平台名称',
    severity: 'error',
  },
  {
    pattern: '小红书',
    category: '外站导流',
    suggestion: '严禁出现外站平台名称',
    severity: 'error',
  },
  {
    pattern: '抖音',
    category: '外站导流',
    suggestion: '严禁出现外站平台名称',
    severity: 'error',
  },
  {
    pattern: '拼多多',
    category: '外站导流',
    suggestion: '严禁出现外站平台名称',
    severity: 'error',
  },
  {
    pattern: '加v',
    category: '外站导流',
    suggestion: '严禁站外引流联系方式',
    severity: 'error',
  },
  {
    pattern: '加V',
    category: '外站导流',
    suggestion: '严禁站外引流联系方式',
    severity: 'error',
  },
  {
    pattern: '姐妹们',
    category: 'AI套话',
    suggestion: '删去空洞呼语，直接切入真实痛点与实测参数',
    severity: 'warning',
  },
  {
    pattern: '按头安利',
    category: 'AI套话',
    suggestion: '替换为具体场景体验细节',
    severity: 'warning',
  },
  {
    pattern: '不管干皮还是油皮',
    category: 'AI套话',
    suggestion: '避免万能套话，写明具体适配人群/参数',
    severity: 'warning',
  },
  {
    pattern: '用过都说真香',
    category: 'AI套话',
    suggestion: '改为真实细节与参数对比',
    severity: 'warning',
  },
  {
    pattern: '体验感超棒',
    category: 'AI套话',
    suggestion: '替换为摸得着/测得出的实物细节',
    severity: 'warning',
  },
  {
    pattern: '质量杠杠的',
    category: 'AI套话',
    suggestion: '替换为材质克重、接口工艺或实测手感',
    severity: 'warning',
  },
  {
    pattern: '总而言之',
    category: 'AI套话',
    suggestion: '改为自然尺码或选型贴士收尾',
    severity: 'warning',
  },
];

export const SOP_GRAPHIC_REJECT_REASONS = [
  { group: '图片与边距', reason: '四周主体/人脸/花字被边缘裁切截断' },
  { group: '图片与边距', reason: '非 1440×1920（3:4竖图）或清晰度不足 1080P' },
  { group: '图片与边距', reason: '花字扭曲/换行异常或缺失核心卖点花字' },
  { group: '图片与边距', reason: '画面偏色/滤镜过重/昏暗随手拍低质' },
  {
    group: 'AI与盗图红线',
    reason: '疑似直接盗用/抠改商详原图或借用商详模特场景',
  },
  {
    group: 'AI与盗图红线',
    reason: 'AI 人脸塑料假脸、多指穿模或 Logo 字母拼写错误',
  },
  { group: 'AI与盗图红线', reason: '人物出镜时尚度未达「中高」以上标准' },
  { group: '文案与参数', reason: '正文参数/颜色/版本与京东商详事实锚点不符' },
  { group: '文案与参数', reason: '文案照抄商详或含 AI 万能套话/缺标点' },
  { group: '文案与参数', reason: '标题空格代断句或含广告法/敏感词/跨词连读' },
  { group: '专条与防重', reason: '带屏数码出现影视画面或 Apple 违禁对比/切边' },
  { group: '专条与防重', reason: '同 SKU 多篇创作方向/角度雷同（易降优质率）' },
];

export function detectSopSpecialHints(
  catL1 = '',
  catL2 = '',
  catL3 = '',
  skuName = '',
): string[] {
  const joined = `${catL1} ${catL2} ${catL3} ${skuName}`.toLowerCase();
  const hints: string[] = [];

  if (/(内衣|文胸|胸罩|内裤|情趣)/.test(joined)) {
    hints.push(
      '⛔ SOP 全面禁做类目：内衣类（即使不露肤摆拍也判弱相关），请核实是否立即剔除',
    );
  }
  if (
    /(蓝帽|保健品|保健食品|国药准字|医疗器械|血压计|血糖仪|体温计|制氧机)/.test(
      joined,
    )
  ) {
    hints.push('⛔ SOP 全面禁做类目：保健品/药品/医疗器械缺《广告审查表》必驳');
  }
  if (/(apple|iphone|ipad|macbook|airpods|苹果)/.test(joined)) {
    hints.push(
      '🍎 Apple 六禁令：机身必须完整无遮挡截断、严禁他牌同框对比、禁暴力测试/恶搞/透明3D/未发预测',
    );
  }
  if (
    /(显示器|电视|广告机|投影|平板|笔记本|一体机|switch|掌机|屏幕)/.test(joined)
  ) {
    hints.push(
      '🖥️ 带屏数码专条：屏幕内严禁出现任何影视剧画面（绝对低质），仅限静态风景/艺术壁纸或息屏/桌面界面',
    );
  }
  if (/(打印机|清洗机|咖啡机|料理机|小家电)/.test(joined)) {
    hints.push(
      '⚠️ 精密/小家电提醒：复杂按键接口易致 AI 失真，建议以真实商详参数校验或实拍结构为核心',
    );
  }
  if (
    /(显卡|cpu|主板|内存|硬盘|组装电脑|服务器|工作站|路由器|光模块)/.test(
      joined,
    )
  ) {
    hints.push(
      '🧩 DIY/硬核数码建议：可拆解参数对比表（限同品牌新老代际客观对比）、装机桌搭或接口微距实测，禁虚构跑分',
    );
  }
  return hints;
}

export function scanSopSensitiveWords(text: string): SopWordHit[] {
  if (!text) return [];
  const lower = text.toLowerCase();
  const hits: SopWordHit[] = [];
  const seen = new Set<string>();
  for (const rule of SOP_SENSITIVE_RULES) {
    if (seen.has(rule.pattern)) continue;
    const hit =
      rule.pattern === '加V'
        ? text.includes('加V') || lower.includes('加v')
        : lower.includes(rule.pattern.toLowerCase());
    if (hit) {
      seen.add(rule.pattern);
      hits.push({
        word: rule.pattern,
        category: rule.category,
        suggestion: rule.suggestion,
        severity: rule.severity,
      });
    }
  }
  return hits;
}

/**
 * 京东种草有效字数折算：空白符不计，汉字/全角计 1 字，ASCII 可见字符每 2 个折算 1 字（向上取整）
 */
export function countJdCopyWords(text = ''): number {
  let fullCount = 0;
  let asciiCount = 0;
  for (const ch of (text || '').trim()) {
    if (/\s/.test(ch)) continue;
    const code = ch.codePointAt(0) ?? 0;
    if (code >= 0x21 && code <= 0x7e) {
      asciiCount += 1;
    } else {
      fullCount += 1;
    }
  }
  return fullCount + Math.ceil(asciiCount / 2);
}

export function hasSpaceUsedAsBreakInTitle(title: string): boolean {
  const t = (title || '').trim();
  if (!t) return false;
  // 检测中文字符与中文字符之间直接用空格断开（如 “显高显瘦 通勤必入”）
  return /[\u4e00-\u9fa5]\s+[\u4e00-\u9fa5]/.test(t);
}

export function evaluateJdGraphicPost(
  item: Pick<
    JdContentItem,
    | 'title'
    | 'bodyText'
    | 'mediaCount'
    | 'skuId'
    | 'productName'
    | 'catL1'
    | 'catL2'
    | 'catL3'
  >,
  sku?: Pick<
    JdSkuPoolItem,
    'catL1' | 'catL2' | 'catL3' | 'skuName' | 'forbiddenRisk'
  > | null,
  bizRule?: Partial<BizRuleConfig> | null,
): SopEvaluationResult {
  const title = (item.title || '').trim();
  const body = (item.bodyText || '').trim();
  const titleLength = countJdCopyWords(title);
  const bodyLength = countJdCopyWords(body);
  const hasSpaceBreakInTitle = hasSpaceUsedAsBreakInTitle(title);
  const hasBodyPunctuation = /[，。！？；：、,.!?;:]/.test(body);

  const minTitle = bizRule?.minTitleWords ?? 12;
  const maxTitle = bizRule?.maxTitleWords ?? 20;
  const minBody = bizRule?.minBodyWords ?? 80;
  const maxBody = bizRule?.maxBodyWords ?? 250;
  const minImg = bizRule?.minImageCount ?? 3;
  const maxImg = bizRule?.maxImageCount ?? 20;
  const forbidSpace = bizRule?.forbidTitleSpaceBreak ?? true;
  const requirePunct = bizRule?.requireBodyPunctuation ?? true;
  const requireSku = bizRule?.requireSkuId ?? true;

  const issues: SopCheckIssue[] = [];
  if (requireSku && !item.skuId?.trim()) {
    issues.push({
      id: 'no-sku',
      severity: 'error',
      dimension: '类目品牌',
      message: '未绑定京东 SKU 编号',
    });
  }
  if (titleLength === 0) {
    issues.push({
      id: 'empty-title',
      severity: 'error',
      dimension: '标题',
      message: '缺少种草标题',
    });
  } else {
    if (minTitle > 0 && titleLength < minTitle) {
      issues.push({
        id: 'title-short',
        severity: 'warning',
        dimension: '标题',
        message: `标题当前 ${titleLength} 字，少于配置下限 ${minTitle} 字${maxTitle > 0 ? `（建议 ${minTitle}～${maxTitle} 字）` : ''}`,
      });
    } else if (maxTitle > 0 && titleLength > maxTitle) {
      issues.push({
        id: 'title-long',
        severity: 'warning',
        dimension: '标题',
        message: `标题当前 ${titleLength} 字，超出配置上限 ${maxTitle} 字${minTitle > 0 ? `（建议 ${minTitle}～${maxTitle} 字）` : ''}`,
      });
    }
  }
  if (forbidSpace && hasSpaceBreakInTitle) {
    issues.push({
      id: 'title-space-break',
      severity: 'error',
      dimension: '标题',
      message:
        '标题中存在中文间用空格断句（SOP 铁律：空格不算断句，双分句须用中文标点或「｜」）',
    });
  }

  if (bodyLength === 0) {
    issues.push({
      id: 'body-short',
      severity: 'error',
      dimension: '正文',
      message: `正文为空（标准三段式建议 ${minBody > 0 ? minBody : 80}～${maxBody > 0 ? maxBody : 250} 字）`,
    });
  } else if (minBody > 0 && bodyLength < minBody) {
    issues.push({
      id: 'body-short',
      severity: 'warning',
      dimension: '正文',
      message: `正文当前 ${bodyLength} 字，少于配置下限 ${minBody} 字${maxBody > 0 ? `（建议 ${minBody}～${maxBody} 字）` : ''}`,
    });
  } else if (maxBody > 0 && bodyLength > maxBody) {
    issues.push({
      id: 'body-long',
      severity: 'warning',
      dimension: '正文',
      message: `正文当前 ${bodyLength} 字，超出配置上限 ${maxBody} 字`,
    });
  }
  if (requirePunct && bodyLength > 0 && !hasBodyPunctuation) {
    issues.push({
      id: 'body-no-punct',
      severity: 'error',
      dimension: '正文',
      message: '正文未检测到标准标点符号（SOP 规定不加标点直接判低质）',
    });
  }

  const mediaCount = item.mediaCount || 0;
  if (minImg > 0 && mediaCount < minImg) {
    issues.push({
      id: 'img-count',
      severity: 'error',
      dimension: '图片',
      message: `当前仅 ${mediaCount} 张图片，规则要求 ${minImg}${maxImg > 0 ? `～${maxImg}` : ' 张及以上'} 张（1 封面 + ≥2 内页）`,
    });
  } else if (maxImg > 0 && mediaCount > maxImg) {
    issues.push({
      id: 'img-count-max',
      severity: 'warning',
      dimension: '图片',
      message: `当前 ${mediaCount} 张图片，超出配置上限 ${maxImg} 张`,
    });
  }

  const wordHits = scanSopSensitiveWords(`${title}\n${body}`);
  for (const h of wordHits) {
    issues.push({
      id: `word-${h.word}`,
      severity: h.severity,
      dimension: '敏感词',
      message: `命中${h.category}「${h.word}」→ ${h.suggestion}`,
    });
  }

  const specialHints = detectSopSpecialHints(
    sku?.catL1 || item.catL1 || '',
    sku?.catL2 || item.catL2 || '',
    sku?.catL3 || item.catL3 || '',
    sku?.skuName || item.productName || '',
  );
  if (sku?.forbiddenRisk && !specialHints.some((s) => s.includes('禁做'))) {
    specialHints.unshift(sku.forbiddenRisk);
  }

  let score = 100;
  for (const iss of issues) {
    score -= iss.severity === 'error' ? 18 : 7;
  }
  return {
    score: Math.max(0, score),
    titleLength,
    bodyLength,
    hasSpaceBreakInTitle,
    hasBodyPunctuation,
    wordHits,
    issues,
    specialHints,
  };
}

export function getJdQualityMeta(
  item: Pick<JdContentItem, 'auditStatus' | 'qualityGrade'>,
): {
  gradeKey: JdQualityGrade | 'pending';
  label: string;
  shortLabel: string;
  color: string;
  badgeBg: string;
} {
  if (item.auditStatus === 'pending') {
    return {
      gradeKey: 'pending',
      label: '待质检',
      shortLabel: '待审',
      color: 'warning',
      badgeBg: 'rgba(217, 119, 6, 0.88)',
    };
  }
  if (item.qualityGrade === 'excellent') {
    return {
      gradeKey: 'excellent',
      label: '优质通过',
      shortLabel: '优质',
      color: 'gold',
      badgeBg: 'rgba(16, 185, 129, 0.92)',
    };
  }
  if (item.auditStatus === 'approved') {
    return {
      gradeKey: 'normal',
      label: '普通通过',
      shortLabel: '通过',
      color: 'success',
      badgeBg: 'rgba(22, 163, 74, 0.88)',
    };
  }
  if (item.qualityGrade === 'low_quality') {
    return {
      gradeKey: 'low_quality',
      label: '低质打回',
      shortLabel: '低质',
      color: 'orange',
      badgeBg: 'rgba(234, 88, 12, 0.9)',
    };
  }
  return {
    gradeKey: 'rejected',
    label: '违规驳回',
    shortLabel: '驳回',
    color: 'error',
    badgeBg: 'rgba(220, 38, 38, 0.9)',
  };
}

export function getChannelGalleryTitle(catL1 = '', catL2 = ''): string {
  const joined = `${catL1} ${catL2}`;
  if (/电脑|办公|数码|手机|外设|游戏|网络/.test(joined)) return '数码好物精选';
  if (/服饰|男装|女装|鞋靴|箱包/.test(joined)) return '穿搭精选';
  if (/美妆|护肤|个护/.test(joined)) return '美妆种草精选';
  if (/食品|生鲜|酒|冲调/.test(joined)) return '好味试吃精选';
  if (/家居|家电|厨具|母婴/.test(joined)) return '生活好物精选';
  return '京东种草精选';
}
