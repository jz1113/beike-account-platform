import { compilerSettings, studioEdgeSources, studioNodeKind, studioNodeMedia } from './studioConnections';
import type { CanvasProject, StudioScene } from './types';

const wardrobePrompt = `生成一张高清白底服装试穿三视图，左到右为正面、侧面、背面。三栏同一个成年人物，使用相同机位高度、比例与均匀中性色柔光，尽量填满各栏并完整展示服装下摆和袖口。每个视角都实际穿着目标商品。
人脸、发型、肤色和体态来自目标人物参考，舍弃该图上的衣服、帽子和饰品。颜色、针织纹理、领口、门襟、纽扣数量与排布、袖口、下摆和版型以商品参考中的可见细节为准，不把背景、衣架或商品图里的模特复制进去。被遮挡的部分自然延续实物可见结构，不添加未经证实的图案和装饰。
姿态自然放松，头发和手避开领口、纽扣和其他关键结构。纯白背景，主体和商品同等清晰，保留织物细节、真实皮肤和正常人体比例。仅输出一张横版图，不附标题、网格、边框或额外角度。`;

const analysisHandoff = `【新版交接｜单张试穿三视图】
以下06、07的素材分工和脚本格式覆盖旧交接说明。
05依据原片、遮脸分镜页和创作要求观察每镜的场景、光向、机位、道具、动作、接触、视线、节奏和切点。目标脚本先把每镜旧衣服换成02目标商品，写清服装在当前景别可见的领口、扣件、袖口、下摆和手部交互，遮挡时如实按可见范围描述。沿用可兼容的道具与动作，不把原片衣服、帽饰、结构或颜色带入目标脚本。若分镜页已手动换装，仍以02商品核对外观细节。
07只拿到一张人物实际穿目标商品的白底正、侧、背三视图和当前文字分镜。视频里的背景、道具、实际光线、站位、表情、镜头运动和转场全写进可执行分镜；不要让视频模型回看原片、分镜页或按图片编号猜测场景。源片观察报告可引用素材，目标的全片一致性与可执行片段用具体描述，禁止写 @图片N、视频N 或“参考上图”。`;

const videoInstructions = '唯一图片是目标人物已经穿好目标服装的白底三视图。三栏是同一人和同一件商品的正、侧、背外观，只用于还原身份、衣着与材质。画面是一段连续视频，实际场景、光线、道具、机位、分秒动作和剪切按05文字执行。人物与商品保持可辨，运动中保留可见的针织纹理和服装轮廓。不复制白底、三栏排版、站姿或照明，不把三视图当作首尾帧。';

const guide = '01 上传原片，检查自动抽帧和人脸遮挡。02 尽量上传高清白底原商品图，保留颜色、扣件和布料细节。03 上传清晰的目标人物图。\n05 把原片动作、场景、光线和换装要求整理为文字分镜。06 用02和03生成一张已经穿着目标商品的白底三视图，检查脸、服装结构和纹理。已有合格三视图也可上传为图片节点，断开06后单独接到07。\n07 只使用一张三视图和05文字分镜。选择支持全能参考的视频模型，核对分镜和参数后点击生成。原片分镜表留给05，原声可在成片后回贴。';

// 仅更新旧版模板的原始说明，用户自行编辑的说明继续保留。
const previousGuide = guide.replace('选择支持全能参考的视频模型，核对分镜和参数后点击生成。', '选择支持的全能参考视频模型后点击生成，核对 PE 确认稿再提交。');

function updatedVideoPrompt(node: StudioScene['nodes'][number], previousDefault: string) {
  const previous = String(node.prompt || '');
  const segmentPattern=/【使用片段[：:]\s*\d+】/;
  const segment = previous.match(segmentPattern)?.[0] || '【使用片段：01】';
  const body = previous.replace(segmentPattern, '').trim();
  const legacy = previousDefault.replace(segmentPattern, '').trim();
  const additions = legacy&&body.startsWith(legacy) ? body.slice(legacy.length).trim() : body;
  return [segment, videoInstructions, additions].filter(Boolean).join('\n');
}

/** Preserve opening-image results and in-flight receipts when the default handoff changes. */
export function upgradeVideoWardrobeWorkflow(project: CanvasProject, previousVideoPrompt: string): CanvasProject {
  const scene = project.studioScene;
  const video = scene?.nodes.find(node => node.id.endsWith('-video') && compilerSettings(node).beikeInlineVideoPrompt === true);
  if (scene && video && compilerSettings(video).beikeWardrobeStage === 'video') {
    const guideId = video.id.slice(0, -6) + '-guide';
    const original = scene.nodes.find(node => node.id === guideId && compilerSettings(node).text === previousGuide);
    if (!original) return project;
    return { ...project, studioScene: { ...scene, nodes: scene.nodes.map(node => node === original
      ? { ...node, settings: { ...compilerSettings(node), text: guide } } : node) } };
  }
  if (!scene || !video || video.isGenerating ||
      video.beikePromptReviewPending || video.beikePromptRecoveryRequired) return project;
  const prefix = video.id.slice(0, -6);
  const opening = scene.nodes.find(node => node.id === prefix + '-keyframe');
  const analysis = scene.nodes.find(node => node.id === prefix + '-analysis');
  const wardrobeId = prefix + '-wardrobe';
  const inputIds = [prefix + '-product', prefix + '-person'];
  if (!opening || !analysis || opening.isGenerating || analysis.beikeTextRecoveryRequired ||
      compilerSettings(analysis).textNodeIsAnalyzing || scene.nodes.some(node => node.id === wardrobeId) ||
      inputIds.some(id => !scene.nodes.some(node => node.id === id))) return project;

  const keepOpening = !!(studioNodeMedia(opening).url || opening.missingMedia || compilerSettings(opening).generationVersions ||
    scene.connections.some(edge => edge.to !== video.id && studioEdgeSources(edge, scene).includes(opening.id)));
  const frameSettings = compilerSettings(opening);
  const nodes = scene.nodes.filter(node => node !== opening || keepOpening).map(node => {
    const settings = compilerSettings(node);
    if (node === opening) return {...node, y:Number(node.y)+850,
      nodeName:String(node.nodeName||'').startsWith('06 ')?'旧开场整合图':node.nodeName,
      settings:{...settings, beikeArchivedOpeningReference:true}};
    if (node === analysis) {
      const prompt = [settings.textNodeDraftPrompt || node.prompt, analysisHandoff].filter(Boolean).join('\n\n');
      const edited = Number(settings._chatCompletedAt || 0);
      return {...node, prompt, settings:{...settings, textNodeDraftPrompt:prompt, beikeWardrobeStage:'analysis',
        ...(node.content || settings.textNodeDisplayText || edited ? {beikeWardrobeScriptUpdatedAt:Math.max(edited + 1, Date.now())} : {})}};
    }
    if (node === video) return {...node, prompt:updatedVideoPrompt(node, previousVideoPrompt),
      settings:{...settings, beikeWardrobeStage:'video', beikeRequiredInputs:[analysis.id],
        beikeDrawingReferences:[], beikeExplicitVideoFrames:undefined, inputItemOrder:undefined, inputImageOrder:undefined}};
    if (node.id === prefix + '-guide') return {...node, settings:{...settings, text:guide}};
    if (node.id === inputIds[0] && String(node.nodeName || '').startsWith('02 上传'))
      return {...node, nodeName:'02 上传高清白底商品图'};
    return node;
  });
  nodes.push({
    id:wardrobeId, type:'gen-image', nodeName:'06 穿着目标商品 · 白底三视图', x:opening.x,
    y:opening.y, width:380, height:255, prompt:wardrobePrompt,
    settings:{beikeWardrobeStage:'reference', model:frameSettings.model, ratio:'16:9', gptImageQuality:'high', batchCount:1,
      beikeRequiredInputs:inputIds, ...(keepOpening ? {} : {beikePreviousOpeningPrompt:opening.prompt})},
  });
  const byId = new Map(scene.nodes.map(node => [node.id, node]));
  const connections = scene.connections.flatMap(edge => {
    if (edge.to !== video.id) return edge.to === opening.id ? [] : [edge];
    const sources = studioEdgeSources(edge, scene);
    const texts = sources.filter(id => {
      const source = byId.get(id);
      return source && studioNodeKind(source) === 'text';
    });
    if (texts.length === sources.length) return [edge];
    return texts.map(id => ({id:`${edge.id}-${id}`, from:id, to:video.id}));
  });
  for (const [from,to] of [...inputIds.map(id => [id,wardrobeId]), [wardrobeId,video.id]]) {
    connections.push({id:`${from}-${to}`,from,to});
  }
  return {...project, studioScene:{...scene, nodes, connections}};
}
