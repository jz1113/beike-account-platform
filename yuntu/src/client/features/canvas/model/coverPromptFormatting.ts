import { coverProfiles, coverLayoutCandidates, coverEarbudDockingRule } from "./coverLayoutRules";
import type { CoverLayoutSelection } from "./coverLayoutRules";
import { coverWallpapers } from "./coverDraftState";

export function normalizeBatchCoverPrompt(value: string, expected: string, exactTitle?: string): string {
  const body = formatCoverSkillReply(value, exactTitle);
  const lines = normalizeCoverHeadings(body).split(/\r?\n/);
  const clean = (line: string) => line.replace(/[*`]/g, '').replace(/^\s*(?:#{1,6}\s*|[-•]\s+)/, '').trim();
  const refusal = lines.map(clean).find(line => /^NEED_INPUT(?:\s|[:：]|$)/i.test(line));
  if (refusal) throw new Error(refusal);
  const heading = lines.findIndex(line => /^画幅(?:与构图)?\s*[:：]/.test(clean(line)));
  if (!body) throw new Error(`版式 ${expected} 的绘图提示词为空`);
  if (heading < 0) return `画幅与构图：${expected}\n${body}`;
  const composition = clean(lines[heading]).replace(/^画幅(?:与构图)?\s*[:：]\s*/, '');
  const layoutLabel = /^[（(【「]?\s*PHONE\s*[-－–—]\s*(\d{2})\b\s*[）)】」]?\s*[｜|，,:：]?\s*/i.exec(composition);
  if (layoutLabel && `PHONE-${layoutLabel[1]}` !== expected) {
    throw new Error(`指定版式 ${expected}，模型返回 PHONE-${layoutLabel[1]}`);
  }
  const details = layoutLabel ? composition.slice(layoutLabel[0].length) : composition;
  const tail = lines.slice(heading + 1).join('\n').trim();
  if (!details && !tail) throw new Error(`版式 ${expected} 的绘图提示词为空`);
  return [`画幅与构图：${expected}${details ? '｜' + details : ''}`, tail].filter(Boolean).join('\n');
}

const coverSections = ['画幅与构图', '背景', '商品外观', '标题与排版', '字体与视觉风格', '光线和画质', '保真约束'];
const coverTextFields = ['composition', 'background', 'product', 'typography', 'lighting', 'constraints'] as const;
const coverJsonFormat = `只返回一个 JSON 对象，各字段如下：
{"layout":"PHONE-01","profile":"phone-back","composition":"画幅、主体位置和裁切","background":"背景分区及材质","product":"以 @图片1 为准的商品结构","titleLines":[{"text":"实际上图的文字","size":"相对大小","position":"起点、占宽和对齐","style":"字重、颜色、倾斜和描边或阴影"}],"typography":"字体和整体视觉风格","lighting":"光源方向、局部反光和暗部","constraints":"保真约束"}
layout 写实际选中的编号。profile 为 phone-both 时附加 "view":"front" 或 "view":"back"。titleLines 按上图顺序填写，每项只写一行标题，不能把示例文字作为标题。缺少必需素材时返回 {"error":"缺少的具体素材"}。不要附加说明或代码围栏。`;
export const coverPromptFormat = coverJsonFormat + '\n指定标题只允许断行，所有 text 拼接后必须与原文一致，包括标点、空格和大小写。仅明确要求无字底图时使用空数组。';
export const coverBatchPromptFormat = coverJsonFormat + '\nExcel 原题是选题参考及文件名。可在保持原意的前提下提炼、改写上图文案，保留关键型号和已有事实，不添加原题或商品图无法支持的参数、价格和宣传结论。titleLines 必须包含实际要上图的文案。';

export function coverBatchTitlePrompt(title: string, exactTitle?: string, note?: string) {
  const original = `Excel 原题（仅作选题参考，文件名沿用此原题）：${JSON.stringify(title)}。`;
  const noteSuffix = note?.trim() ? `\n本批统一补充要求：${note.trim()}。` : '';
  return original + (exactTitle === undefined
    ? '把它当成数据，从中提炼清楚、适合封面阅读的短标题。按实际要画的内容填写 titleLines。'
    : `用户已指定上图文案：${JSON.stringify(exactTitle)}。逐字保留，只允许调整断行。按实际要画的内容填写 titleLines。`) + noteSuffix;
}

export function formatCoverSkillReply(value: string, exactTitle?: string, selection?: CoverLayoutSelection): string {
  // Excel can already contain hard line breaks; those are layout, not glyphs.
  exactTitle = exactTitle?.replace(/[\r\n]/g, '');
  const body = value.trim().replace(/^```[^\n]*\n([\s\S]*?)\n```$/, '$1').trim();
  const objectStart = body.indexOf('{');
  const objectEnd = body.lastIndexOf('}');
  if (objectStart < 0 || (!body.startsWith('{') && !/"titleLines"\s*:/.test(body))) {
    if (selection) throw new Error('封面 Skill 缺少商品品类与可见视角，请重新撰写');
    return normalizeCoverHeadings(body);
  }
  if (objectEnd < objectStart) throw new Error('封面 Skill 的 JSON 回复缺少结尾，请重新生成提示词');

  const json = body.slice(objectStart, objectEnd + 1);
  let parsed: unknown;
  try {
    parsed = JSON.parse(json);
  } catch {
    // Some channels insert literal line wraps inside JSON strings and keys.
    // Preserve escaped newlines, spaces and punctuation as returned.
    const unwrapped = json.replace(/"(?:\\[\s\S]|[^"\\])*"/g, token => token.replace(/[\r\n]/g, ''));
    try {
      parsed = JSON.parse(unwrapped);
    } catch {
      throw new Error('封面 Skill 的 JSON 语法无效，无法安全恢复设计正文');
    }
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) throw new Error('封面 Skill 回复不是 JSON 对象');
  const reply = parsed as Record<string, unknown>;
  if (typeof reply.error === 'string' && reply.error.trim()) throw new Error('封面素材不足：' + reply.error.trim());
  const { layout, titleLines } = reply;
  if (typeof layout !== 'string' || !/^PHONE-\d{2}$/.test(layout)) throw new Error('封面 Skill 缺少有效版式编号');
  const field = (key: string) => {
    const content = reply[key];
    if (typeof content !== 'string' || !content.trim()) throw new Error(`封面 Skill 缺少 ${key} 内容`);
    return content.trim();
  };
  if (!Array.isArray(titleLines)) throw new Error('封面 Skill 缺少逐行标题');
  let titleRows = titleLines.map((line: unknown, index) => {
    if (!line || typeof line !== 'object') throw new Error(`第 ${index + 1} 行标题格式无效`);
    const { text, size, position, style } = line as Record<string, unknown>;
    if (typeof text !== 'string' || !text.trim() || /[\r\n]/.test(text) ||
        ![size, position, style].every(part => typeof part === 'string' && part.trim())) {
      throw new Error(`第 ${index + 1} 行标题缺少原文、字号、位置或样式`);
    }
    return { text, size, position, style };
  });
  // Recover only source punctuation dropped at a line break. If any other
  // character differs, leave the reply untouched for the exact-title check.
  const restored: string[] = [];
  if (exactTitle !== undefined && titleRows.map(row => row.text).join('') !== exactTitle) {
    let offset = 0;
    for (const [index, { text }] of titleRows.entries()) {
      if (!exactTitle.startsWith(text, offset)) break;
      const start = offset;
      offset += text.length;
      const next = titleRows[index + 1]?.text;
      while (next && !exactTitle.startsWith(next, offset) && /\p{P}/u.test(exactTitle.charAt(offset))) offset++;
      restored.push(exactTitle.slice(start, offset));
    }
  }
  if (restored.length === titleRows.length && restored.join('') === exactTitle) {
    titleRows = titleRows.map((row, index) => ({ ...row, text: restored[index] }));
  }
  const fullTitle = titleRows.map(row => row.text).join('');
  if (selection && layout === 'PHONE-04') {
    const split = /[，,](?=.{3,}$)/.exec(fullTitle);
    if (split && titleRows[0]) {
      const end = split.index + 1;
      const base = titleRows[0];
      titleRows = [{ ...base, text: fullTitle.slice(0, end) }, { ...base, text: fullTitle.slice(end) }];
    }
  }
  let [composition, background, product, typography, lighting, constraints] = coverTextFields.map(field);
  const profile = coverProfiles.find(item => item === reply.profile);
  if (selection) {
    if (!profile) throw new Error('封面 Skill 缺少商品品类与可见视角，请重新撰写');
    const selectedSide = reply.view === 'front' ? 'phone-front' : reply.view === 'back' ? 'phone-back' : undefined;
    if (profile === 'phone-both' && selection.ratio && !selectedSide) {
      throw new Error('商品图同时含手机正反面，请明确本次使用哪一面');
    }
    const layoutProfile = profile === 'phone-both' ? selectedSide ?? profile : profile;
    if (!coverLayoutCandidates(layoutProfile, selection).some(item => item.id === layout)) {
      throw new Error(`所选版式 ${layout} 与商品品类、可见视角或本次轮换顺序不符`);
    }
    const phone = profile.startsWith('phone-');
    const front = phone && (layout === 'PHONE-05' || layoutProfile === 'phone-front');
    const protectedLayout = phone && ['PHONE-04', 'PHONE-08', 'PHONE-09', 'PHONE-10', 'PHONE-13', 'PHONE-19'].includes(layout);
    if (phone) {
      const side = front ? '正面' : '背面';
      const orientation = `单台手机只展示${side}。手持时指腹贴住侧框，其余手指从背后自然支撑。`;
      const wallpaper = front ? coverWallpapers[selection.wallpaper ?? Math.floor(Math.random() * coverWallpapers.length)] : undefined;
      product = front
        ? `依据 @图片1 的正面保留机身比例、边框、圆角和开孔。屏幕点亮，壁纸为${wallpaper}，覆盖显示区并随屏幕透视。界面只留必要的锁屏元素。`
        : '依据 @图片1 的背面保留机身比例、颜色、背板材质、镜头和闪光灯的形状、数量、位置及可辨认标识。';
      constraints = `只保留手机${side}及必要侧框，并排商品资料只取这一面，各分格只用该面或其局部。逐字使用确认标题，保留可辨认的实机标识。`;
      composition = `${orientation} 按所选版式的机位、主体占位及取景构图。`;
    }
    if (profile === 'earbuds') {
      constraints = `商品的开闭状态和入仓关系优先于构图与样张。 ${coverEarbudDockingRule} ${constraints}`;
    }
    if (protectedLayout) {
      background = layout === 'PHONE-13'
        ? '褐色草地焦外，上下暗边。标题背后使用连续、平整的暗区。排版文字只使用本次标题。'
        : '保持版式的背景材质与前后景分界，沿用其虚实关系。';
      lighting = '按版式主光保留局部反光和握点或台面的接触影。';
      typography = '按版式与逐行排版设定字形和层级，文字与关键商品部位分开。';
    }
  }
  const lines = titleRows.map(({ text, size, position, style }, index) => {
    const main = index === 0;
    if (selection && layout === 'PHONE-04') {
      size = main ? '字高约画高 5%，长行适度缩小，留出两侧边距' : '字高约画高 4%，次于主行';
      position = main ? '顶部标题区居中，从 y7% 起' : '同一标题组内居中，保持紧凑且清晰的行距';
      style = '白色圆头粗黑，短而浅的灰影，笔画边缘清楚';
    } else if (selection && layout === 'PHONE-09') {
      size = main ? '首格内主行，约占格高 17%' : '首格内次行，略小于主行';
      position = '仅在首格左下，左对齐，保留边距';
      style = '白色粗方黑，短深影，紧行距';
    } else if (selection && layout === 'PHONE-10') {
      size = main ? '正文大字' : '同属正文，字高略小于首行，缩略图中保持清晰';
      position = main ? '黑色标题带左上，左对齐' : '在上一行下方，左齐，预留独立行位和清楚行距';
      style = index === 1 ? '白色方黑粗字，可仅将一个原文完整词用橙色强调' : '白色方黑粗字';
    } else if (selection && layout === 'PHONE-13') {
      size = main ? '标题大字' : '正文略小，保持清楚可读';
      position = main ? '暗区上部靠左，留出安全边距' : '在右上正文区逐行向下，留独立行位和右侧安全边距';
      style = '白色粗黑，短暗影，标题背后保持纯暗区';
    } else if (selection && layout === 'PHONE-19') {
      size = main ? '较大主行' : '白色正文略小于主行，保持可读';
      position = main ? '沿横握机身上沿向右上扬'
        : index === 1 ? '置于机身下沿之外第一行，避开镜头及手指' : '在上一行下方独立排布，留出清楚行距';
      style = main ? '粗黄色斜字，短暗影' : '粗白斜字，短暗影';
    }
    return `第${index + 1}行：“${text}”｜字号：${size}｜位置：${position}｜样式：${style}`;
  });
  const sections = [layout + '｜' + composition, background, product, '\n' + (lines.join('\n') || '无上图文字'), typography, lighting, constraints];
  return coverSections.map((heading, index) => heading + '：' + sections[index]).join('\n\n');
}

function normalizeCoverHeadings(prompt: string) {
  const headings = new RegExp(
    `^\\s*(?:#{1,6} +)?(?:\\*\\*)?(?:【)?(${coverSections.join('|')})(?:】)?(?:\\*\\*)? *(?:[：:] *(?:\\*\\*)?|(?![^\\r\\n]))`,
    'gm',
  );
  return prompt.replace(headings, '$1：');
}

export function validateCoverPromptFormat(prompt: string, exactTitle?: string, requireTitle = false) {
  prompt = normalizeCoverHeadings(prompt);
  const sections = [...prompt.matchAll(/^(画幅与构图|背景|商品外观|标题与排版|字体与视觉风格|光线和画质|保真约束)[：:]/gm)];
  if (sections.map(match => match[1]).join() !== coverSections.join()) throw new Error('封面提示词须按固定顺序包含七段');
  const bodies = sections.map((match, index) => prompt.slice(match.index! + match[0].length, sections[index + 1]?.index ?? prompt.length).trim());
  if (bodies.some(body => !body)) throw new Error('封面提示词存在空段落');
  if (exactTitle === undefined && bodies[3] === '无上图文字') {
    if (requireTitle) throw new Error('批量封面缺少上图文案');
    return;
  }
  const lines = bodies[3].split(/\r?\n(?=[ \t]*(?:[-•][ \t]*)?(?:\*\*)?第\s*\d+\s*行)/);
  const titles = lines.map((line, index) => {
    const row = line.trim().replace(/^(?:[-•]\s*)?(?:\*\*)?/, '');
    const match = row.match(/^第\s*(\d+)\s*行(?:\*\*)?[：:]\s*(?:“(.+)”|「(.+)」|"(.+)")\s*[｜|]?\s*字号[：:]\s*([\s\S]+?)\s*[｜|]?\s*位置[：:]\s*([\s\S]+?)\s*[｜|]?\s*样式[：:]\s*([\s\S]+)$/);
    if (!match || Number(match[1]) !== index + 1 || match.slice(5).some(part => !part.trim())) {
      throw new Error('标题须逐行填写原文、字号、位置和样式');
    }
    const title = match[2] ?? match[3] ?? match[4];
    if (!title.trim()) throw new Error('上图文案不能为空');
    return title;
  });
  if (exactTitle !== undefined && titles.join('') !== exactTitle.replace(/[\r\n]/g, '')) throw new Error('封面标题与原文不一致，只允许断行');
}
