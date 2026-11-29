import skillPackages from '@shared/domain/assistant/skills/compiledSkillPackages.json';

export const batchCoverSkill = skillPackages.find(skill => skill.id === 'cover-prompt-writer');
export const batchCoverLayouts = Array.from(
  batchCoverSkill?.files.find(file => file.path === 'references/phone-layouts.md')?.content
    .matchAll(/^- \*\*(PHONE-\d{2})｜([^\n]+?)\*\* \[样张\]\((\/cover-layouts\/[^\s)]+)\) (.+)$/gm) ?? [],
  ([, id, name, referencePath, guide]) => ({ id, referencePath, template: `- **${id}｜${name}** ${guide}` }),
);

export const coverProfiles = ['phone-front', 'phone-back', 'phone-both', 'earbuds', 'keyboard', 'camera', 'tablet', 'other'] as const;
type CoverProfile = typeof coverProfiles[number];
const nonPhoneLayouts = {
  earbuds: ['PHONE-20', 'PHONE-06', 'PHONE-38'],
  keyboard: ['PHONE-25', 'PHONE-29', 'PHONE-38'],
  camera: ['PHONE-15', 'PHONE-17', 'PHONE-18', 'PHONE-36'],
  tablet: ['PHONE-27'],
  other: ['PHONE-29', 'PHONE-32', 'PHONE-38'],
};
const dedicatedLayouts = new Set(['PHONE-15', 'PHONE-17', 'PHONE-18', 'PHONE-20', 'PHONE-27', 'PHONE-36']);
const phoneLayouts = batchCoverLayouts.filter(layout => !dedicatedLayouts.has(layout.id)).map(layout => layout.id);
const wideTitles = new Set(['PHONE-01', 'PHONE-04', 'PHONE-10', 'PHONE-12', 'PHONE-18', 'PHONE-22', 'PHONE-24', 'PHONE-30', 'PHONE-33', 'PHONE-37']);
const narrowTitles = new Set(['PHONE-03', 'PHONE-09', 'PHONE-19', 'PHONE-21', 'PHONE-28', 'PHONE-38']);
const cropDependent = new Set(['PHONE-01', 'PHONE-03', 'PHONE-05', 'PHONE-09', 'PHONE-19', 'PHONE-23', 'PHONE-26', 'PHONE-28', 'PHONE-31', 'PHONE-35']);

export type CoverLayoutSelection = {
  offset: number;
  preferred?: string;
  previous?: string;
  used?: string[];
  wallpaper?: number;
  title?: string;
  ratio?: string;
};

function coverTitleWidth(title: string) {
  return Array.from(title).reduce((width, char) => width + (/\s/u.test(char) ? 0.25 : /^[\x21-\x7e]$/.test(char) ? 0.55 : 1), 0);
}

export const coverEarbudDockingRule =
  '以 @图片1 的耳机和充电盒为唯一结构依据，保持原图开合状态、视角、左右耳朝向和入仓姿态；版式只借用背景与标题，不改变商品结构。' +
  '原图为开盖且双耳在仓内时，只呈现一只充电盒和左右各一只耳机，每只耳机对应自己的充电槽，不额外复制或漂浮。' +
  '有耳柄时，耳柄底端按实物深度进入槽内，仓体前缘位于耳柄下段前方并自然遮挡，耳柄不得贴在仓体外壁、跨过槽沿或悬在槽口上方；' +
  '耳机头部与对应槽口贴合并保留真实接触阴影，两个槽口独立清晰，不能穿模、错槽或融为一体。' +
  '无耳柄时按原图保持耳机与各自凹槽的贴合；指示灯和标识仅按原图可见形状与位置保留。' +
  '原图未显示开盖入仓状态时，不推测内部结构、不强制开盖或添加耳机。';

export function coverLayoutOptions(offset: number, profile: CoverProfile, previous?: string, used: string[] = []) {
  const front = ['PHONE-33', 'PHONE-05'];
  const ids = profile === 'phone-front' ? front
    : profile === 'phone-back' ? phoneLayouts.filter(id => id !== 'PHONE-05')
    : profile === 'phone-both' ? phoneLayouts
    : nonPhoneLayouts[profile];
  const available = ids.filter(id => batchCoverLayouts.some(layout => layout.id === id));
  const unused = available.filter(id => !used.includes(id));
  const pool = unused.length ? unused : available;
  if (!pool.length) return [];
  const previousIndex = previous ? pool.indexOf(previous) : -1;
  const start = (previousIndex >= 0 ? previousIndex + 1 : offset) % pool.length;
  const order = [...pool.slice(start), ...pool.slice(0, start)];
  return order.flatMap(id => batchCoverLayouts.filter(item => item.id === id));
}

export function coverLayoutCandidates(profile: CoverProfile, selection: CoverLayoutSelection) {
  const { offset, preferred, previous, used, title, ratio } = selection;
  const layouts = coverLayoutOptions(offset, profile, previous, preferred ? [] : used);
  if (preferred) return layouts.filter(item => item.id === preferred);
  if (title === undefined && ratio === undefined) return layouts.slice(0, 1);
  // Score compatibility before rotation. A used layout remains available when it
  // is materially better suited than the unused layouts.
  const pool = coverLayoutOptions(offset, profile, previous);
  const square = ratio === '1:1' || ratio === '4:3';
  const lines = (title || '').split(/\r?\n/);
  const long = coverTitleWidth(title || '') > (square ? 12 : 16) || lines.length > 2;
  const score = (id: string) =>
    (square && cropDependent.has(id) ? -8 : 0) +
    (long ? wideTitles.has(id) ? 4 : narrowTitles.has(id) ? -4 : 0 : 0) +
    (profile === 'earbuds' && id === 'PHONE-20' ? 4 : 0);
  const best = Math.max(...pool.map(item => score(item.id)));
  return pool.filter(item => score(item.id) >= best - 4)
    .sort((left, right) => score(right.id) - score(left.id) ||
      Number(Boolean(used?.includes(left.id))) - Number(Boolean(used?.includes(right.id))))
    .slice(0, 4);
}

export function coverLayoutInstructions(selection: CoverLayoutSelection) {
  const compatible = coverProfiles.filter(profile => profile !== 'phone-both')
    .map(profile => [profile, coverLayoutCandidates(profile, selection)] as const);
  const choices = compatible.map(([profile, layouts]) => `${profile}：${layouts.map(item => item.id).join(' / ') || '不兼容'}`).join('\n');
  const guides = [...new Set(compatible.flatMap(([, layouts]) => layouts.map(layout => layout.template)))];
  return [
    '先观察商品图，填写 profile。phone-front/phone-back 表示手机只看得到对应一面，phone-both 表示同一款手机有两面资料。phone-both 必须另填 view 为 front 或 back，再从相应的 phone-front 或 phone-back 候选选版。earbuds 是耳机，keyboard 是键盘，camera 是相机或云台，tablet 是平板，other 是其他。标题和宣传字不能作为判断视角的依据。',
    selection.preferred ? `使用指定版式 ${selection.preferred}，仅在该 profile 有对应编号时使用，不兼容时返回 error。`
      : '从已识别 profile 的候选中选择。优先使用排在前面的版式。若实际文案行数、关键部件位置或裁切要求与其冲突，选同组中更合适的候选。双面手机只选择其中一面，并在商品外观中明确该面。',
    choices,
    guides.join('\n'),
    '非手机按版式的文字、机位及背景迁移，省略手机结构。不要要求缺失的包装、屏幕内容或配件。构图、外观和保真段始终使用同一个主体和同一可见面。光线段只写一句，集中写光向、局部反光和接触影。',
  ].join('\n\n');
}

const coverLayoutHeading = /^画幅与构图[：:][ \t]*(PHONE-\d{2})\b/m;
export const coverLayoutId = (design: string) => coverLayoutHeading.exec(design)?.[1];

export const coverSquareSafeArea = [
  '横屏任务输出完整 1:1 方图，平台会从方图中心裁出 3:4 竖图：左右各 12.5% 会被裁掉。标题和完整商品放在中央横向 25%–75%、纵向 10%–90% 的区域内。',
  '标题使用比样张小一号的字，居中排在商品上方。每行含标点、描边和阴影的实际占宽最多为方图总宽 46%，长标题按语义拆成 3–4 行，保持型号及标点完整，必要时继续缩小字号。',
  '商品整体按比例缩小一档并居中。完整外轮廓含倾斜后的两端最多占方图总宽 48%，较高的商品同时控制高度，给标题留出独立空间。',
  '背景自然铺满整张方图，左右保留连续场景。禁止画中画、边框、拼贴、模糊填充和缩小整张图片。样张或正文中的大小和位置与安全区冲突时，以安全区为准。',
].join(' ');

export function coverLayoutImageInput(design: string, ratio: string, squareSafeArea = false) {
  const heading = coverLayoutHeading.exec(design);
  const layout = heading && batchCoverLayouts.find(item => item.id === heading[1]);
  if (!heading || !layout) return;
  const guide = layout.template.replace(/^- \*\*/, '').replace('**', '');
  const { referencePath } = layout;
  const referenceRole = squareSafeArea
    ? '只借用样张的字体风格、色调、布光和背景材质。按中央竖幅重新构图，画面边缘只保留自然延续的背景。'
    : '对齐其主体大小与位置、机位与裁切、背景分区、文字锚点与字形层级、主光和局部反光。';
  const roles = [
    '@图片1 是唯一商品外观依据：配色、轮廓、镜头/部件与标识均以它为准。只展示所选版式需要的可见角度。',
    '@图片2 是版式样张。' + referenceRole + '禁止带入样张商品、商品配色、标题、账号、水印或未提供的包装与配件。',
    `输出画幅以当前任务的 ${ratio} 为准。${squareSafeArea ? coverSquareSafeArea : '横竖转换时重排背景和留白，保持样张的空间关系、文字层级及关键部件；仅保留版式指定的有意裁切。'}上图文字仅使用七段设计中「标题与排版」逐行指定的文案。`,
    squareSafeArea ? '标题放在中央区域上方，完整商品放在其下，两者水平居中并留出间距。' : '本版式固定特征（商品品类和可见面以正文为准）：' + guide,
    '拍成自然实拍的一帧。光线保持局部、简洁。参考里的手机正反视图、界面或配件不得覆盖本次选定的商品与可见面。',
  ].join('\n');
  let body = design.slice(heading.index + heading[0].length).replace(/^[｜|]/, '').trimStart();
  if (squareSafeArea) {
    const background = /^背景[：:]/m.exec(body);
    if (background) body = body.slice(background.index);
    body = body.replace(
      /^(第\d+行：“[^\r\n]*”｜)字号：[^\r\n]*?｜位置：[^\r\n]*?｜样式：/gm,
      '$1字号：较样张缩小一号，按实际行宽调整并保留主次｜位置：中央安全区内居中，按行顺序从上到下｜样式：',
    );
  }
  return { referencePath, prompt: `画幅与构图：${layout.id}｜\n${roles}\n${body}${squareSafeArea ? `\n最终排版硬约束：${coverSquareSafeArea}` : ''}` };
}
