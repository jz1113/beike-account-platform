import type {
  BizRuleConfig,
  JdContentItem,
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
  {
    pattern: '姐妹',
    category: 'AI套话',
    suggestion: '改为「女生」或直接面向日常穿搭/通勤人群表述',
    severity: 'warning',
  },
  {
    pattern: '轻到没存在感',
    category: 'AI套话',
    suggestion: '改为具体克重与真实佩戴感受（如「65克拿在手里很轻」）',
    severity: 'warning',
  },
  {
    pattern: '套上就走',
    category: 'AI套话',
    suggestion: '改为具体穿搭场景或头围/尺码贴士收尾',
    severity: 'warning',
  },
  {
    pattern: '一整个爱住',
    category: 'AI套话',
    suggestion: '删去空洞网络套话，补充实际穿着或使用感受',
    severity: 'warning',
  },
  {
    pattern: '氛围感拉满',
    category: 'AI套话',
    suggestion: '具体描述颜色提亮或场景搭配效果',
    severity: 'warning',
  },
  {
    pattern: '盲选不出错',
    category: 'AI套话',
    suggestion: '改为客观测评与适用场景参考',
    severity: 'warning',
  },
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

export interface JdSeedBulletItem {
  label: string;
  content: string;
  raw: string;
}

export type JdSeedBodyBlock =
  | { type: 'paragraph'; text: string }
  | { type: 'bullets'; items: JdSeedBulletItem[] };

const BULLET_LINE_RE = /^[·•▪▸\u30fb\u2219]\s*(.+)$/;
const BULLET_SEP_RE = /^([^｜|:：\n]{2,20})[｜|:：]\s*(.*)$/;

function finalizeSegmentEnding(
  segment: string,
  allowAddPeriod: boolean,
): string {
  const s = segment.trimEnd();
  if (!s) return '';
  const last = s.slice(-1);
  if (/[。！？]$/.test(last)) return s;
  if (/[，、；]$/.test(last)) return `${s.slice(0, -1)}。`;
  if (allowAddPeriod && /[\u4e00-\u9fa5A-Za-z0-9）)]$/.test(last)) {
    return `${s}。`;
  }
  return s;
}

function formatJdSeedParagraphIndent(line: string): string {
  return line.replace(/^[ \t\u3000]+|[ \t\u3000]+$/g, '');
}

/**
 * 将「痛点/导语 + 分点清单 + 收尾总结」混排或单行散文正文规范化为
 * 「自然段顶格无首行缩进 + 段间单换行不空行」的阅读文本，
 * 保证对已分段文本完全幂等，且不误拆词中圆点（如「阿迪达斯·三叶草」「T12·S」）。
 */
export function formatJdSeedBodyText(raw = ''): string {
  const unescaped = (raw || '')
    .replace(/\\r\\n/g, '\n')
    .replace(/\\n/g, '\n');
  const normalized = unescaped
    .replace(/\r\n?/g, '\n')
    .replace(/^[ \t\u3000\n]+|[ \t\u3000\n]+$/g, '');
  if (!normalized) return '';

  // 0. 规范空格：压缩连续水平空白，并清除全角中文标点两侧紧邻的多余半角空格
  let text = normalized
    .replace(/[ \t]+/g, ' ')
    .replace(/[ \t]*([，。！？；：、｜（）])[ \t]*/g, '$1');

  const allowAddPeriod = countJdCopyWords(text) <= 245;

  // 1a. 任意位置出现「· 卖点标签｜」（即使紧跟在汉字/逗号/句号后）均断行，并在前句缺句号时自动收口
  text = text.replace(
    /([^\n]*?)[ \t]*[·•▪▸\u30fb\u2219][ \t]*([^\n·•▪▸\u30fb\u2219｜|:：，。！？；]{2,20})[｜|]/g,
    (_m, before: string, label: string) => {
      const cleanBefore = before.trimEnd();
      if (!cleanBefore) {
        return `· ${label.trim()}｜`;
      }
      const ended = finalizeSegmentEnding(cleanBefore, allowAddPeriod);
      return `${ended}\n· ${label.trim()}｜`;
    },
  );

  // 1b. 兼容无「｜」但带空格分隔的「 · 分点描述」或句末标点紧跟「· 分点：」
  text = text
    .replace(
      /([^\n]*?)(^|[。！？；\n])[ \t]*[·•▪▸\u30fb\u2219][ \t]*([^\n｜|:：]{2,20}：)/g,
      (_m, before: string, sep: string, head: string) => {
        const prefix = `${before}${sep}`.trimEnd();
        return prefix ? `${prefix}\n· ${head.trim()}` : `· ${head.trim()}`;
      },
    )
    .replace(
      /([^\n]*?)[ \t]+[·•▪▸\u30fb\u2219][ \t]+(?=[\u4e00-\u9fa5A-Za-z0-9]{3,})/g,
      (_m, before: string) => {
        const ended = finalizeSegmentEnding(before, allowAddPeriod);
        return ended ? `${ended}\n· ` : '· ';
      },
    );

  // 2. 逐行规整，并分离最后一条分点之后紧贴的收尾总结句
  const rawLines = text
    .split('\n')
    .map((line) => line.replace(/^[ \t\u3000]+|[ \t\u3000]+$/g, ''))
    .filter(Boolean);

  const lines: string[] = [];
  for (let i = 0; i < rawLines.length; i += 1) {
    const line = rawLines[i];
    const bulletMatch = line.match(BULLET_LINE_RE);
    if (!bulletMatch) {
      lines.push(line);
      continue;
    }
    const cleanBullet = `· ${bulletMatch[1].trim()}`;
    const isLastOrFollowedByParagraph =
      i === rawLines.length - 1 || !BULLET_LINE_RE.test(rawLines[i + 1]);

    if (isLastOrFollowedByParagraph && /[｜|:：]/.test(cleanBullet)) {
      const punctMatch = cleanBullet.match(/[。！？]/);
      if (punctMatch && punctMatch.index !== undefined) {
        const splitPos = punctMatch.index + 1;
        const headPart = cleanBullet.slice(0, splitPos).trim();
        const tailPart = cleanBullet.slice(splitPos).trim();
        if (tailPart.length >= 8 && !/[｜|]/.test(tailPart)) {
          lines.push(headPart);
          lines.push(tailPart);
          continue;
        }
      }
    }
    lines.push(cleanBullet);
  }

  // 3. 若全文仍为单行纯散文且无分点，按句末标点做三段式自然换行（顶格无首行缩进，段间不空行）
  const hasBullets = lines.some((l) => BULLET_LINE_RE.test(l));
  if (lines.length === 1 && !hasBullets) {
    const sentences = (lines[0].match(/[^。！？]+[。！？]+|[^。！？]+$/g) || [])
      .map((s) => s.trim())
      .filter(Boolean);
    if (sentences.length >= 3) {
      if (sentences.length === 3) {
        return sentences.map(formatJdSeedParagraphIndent).join('\n');
      }
      if (sentences.length === 4) {
        return [
          sentences[0],
          `${sentences[1]}${sentences[2]}`,
          sentences[3],
        ]
          .map(formatJdSeedParagraphIndent)
          .join('\n');
      }
      return [
        `${sentences[0]}${sentences[1]}`,
        sentences.slice(2, -1).join(''),
        sentences[sentences.length - 1],
      ]
        .map(formatJdSeedParagraphIndent)
        .join('\n');
    }
  }

  // 4. 所有段落与分点均采用单换行（\n）不空行，顶格无首行缩进
  return lines
    .map(formatJdSeedParagraphIndent)
    .join('\n')
    .replace(/\n{2,}/g, '\n')
    .replace(/[ \t\r\n]+$/, '');
}

/**
 * 清洗并规整用于「前端展示 / 人工保存 / 导出」的正文文本，确保 100% 所见即所得：
 * - 单行未分段或挤在一起的分点文本，自动调用 formatJdSeedBodyText 分段；
 * - 已含换行（包括人工在编辑器里调整的分段或单空行）按逐行剥离行首/尾半角及全角缩进空格、统一项目符号，保留实际换行节奏。
 */
export function cleanJdSeedExportBodyText(raw = ''): string {
  const unescaped = (raw || '')
    .replace(/\\r\\n/g, '\n')
    .replace(/\\n/g, '\n');
  const normalized = unescaped
    .replace(/\r\n?/g, '\n')
    .replace(/^[ \t\u3000\n]+|[ \t\u3000\n]+$/g, '');
  if (!normalized) return '';
  if (!normalized.includes('\n')) {
    return formatJdSeedBodyText(normalized);
  }
  const cleanedLines = normalized.split('\n').map((rawLine) => {
    const line = rawLine.replace(/^[ \t\u3000]+|[ \t\u3000]+$/g, '');
    if (!line) return '';
    const bulletMatch = line.match(BULLET_LINE_RE);
    if (bulletMatch) {
      return `· ${bulletMatch[1].trim()}`;
    }
    return line;
  });
  return cleanedLines
    .join('\n')
    .replace(/\n{3,}/g, '\n\n')
    .replace(/^\n+|\n+$/g, '');
}

/**
 * 将种草正文解析为「普通段落」与「分点清单」块，便于右栏做层次化阅读渲染。
 */
export function parseJdSeedBodyBlocks(raw = ''): JdSeedBodyBlock[] {
  const formatted = formatJdSeedBodyText(raw);
  if (!formatted) return [];

  const blocks: JdSeedBodyBlock[] = [];
  const lines = formatted.split('\n');
  let currentBullets: JdSeedBulletItem[] = [];

  const flushBullets = () => {
    if (currentBullets.length > 0) {
      blocks.push({ type: 'bullets', items: currentBullets });
      currentBullets = [];
    }
  };

  for (const rawLine of lines) {
    const line = rawLine.trim();
    if (!line) {
      flushBullets();
      continue;
    }
    const bulletMatch = line.match(BULLET_LINE_RE);
    if (bulletMatch) {
      const body = bulletMatch[1].trim();
      const sepMatch = body.match(BULLET_SEP_RE);
      if (sepMatch) {
        currentBullets.push({
          label: sepMatch[1].trim(),
          content: sepMatch[2].trim(),
          raw: body,
        });
      } else {
        currentBullets.push({
          label: '',
          content: body,
          raw: body,
        });
      }
    } else {
      flushBullets();
      blocks.push({ type: 'paragraph', text: line });
    }
  }
  flushBullets();

  return blocks;
}
