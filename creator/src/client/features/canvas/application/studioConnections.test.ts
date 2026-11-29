import { expect, it } from 'vitest';
import { canConnectStudioNodes, changeStudioConnection, filterStudioConnections, restoreStudioReference } from "../model/studioConnections";
import { omniCopyReferenceInputs, omniCopyVideoInputs, resolveStudioInputs, selectVideoCopyKeyframe, selectVideoCopyStoryboard } from "./studioConnections";
import type { StudioScene } from "../model/types";
import { createVideoWorkflowProject } from "../model/videoWorkflowProjects";
import { studioSceneToCanvasGraph, syncCanvasGraphToStudioScene } from "../model/studioSceneAdapter";
import { withCanvasVideoFrameNodes } from "../model/canvasGraph";

const scene=():StudioScene=>({nodes:[{id:'text',type:'text-node',content:'上游文字'},{id:'ref',type:'input-image',content:'local-asset://image'},
  {id:'image',type:'gen-image',prompt:'图片'},{id:'video',type:'gen-video',prompt:'视频'}],connections:[],groups:[],textBoxes:[],strokes:[],view:{x:0,y:0,zoom:1}});

it('preserves named video frame inputs through swaps, removal, and the Studio round trip', () => {
  const value = scene();
  value.nodes[2].imageUrl = '/storage/second.png';
  value.nodes[3].settings = { beikeVideoMode: 'first_last_frame', inputImageOrder: ['/storage/second.png', 'local-asset://image'] };
  value.connections = [
    { id: 'tail', from: 'image', to: 'video', inputType: 'veo_end' },
    { id: 'head', from: 'ref', to: 'video', inputType: 'veo_start' },
    { id: 'prompt', from: 'text', to: 'video' },
  ];
  const graph = studioSceneToCanvasGraph(value);
  const target = graph.nodes.find(node => node.id === 'video')!;
  expect(target.videoFrameNodes).toEqual({ first: 'ref', last: 'image' });
  expect(graph.edges.filter(edge => edge.targetNodeId === 'video').map(edge => [edge.sourceNodeId, edge.targetHandle])).toEqual([
    ['ref', 'input-first-frame'], ['image', 'input-last-frame'], ['text', undefined],
  ]);
  expect(resolveStudioInputs(value, 'video').refs.map(ref => ref.nodeId)).toEqual(['ref', 'image']);

  const swapped = { ...target, ...withCanvasVideoFrameNodes(target, target.videoFrameNodes!, { first: 'image', last: 'ref' }) };
  const project = { id: 'project', title: '首尾帧', createdAt: 1, updatedAt: 1, studioScene: value, ...graph,
    nodes: graph.nodes.map(node => node.id === target.id ? swapped : node) };
  const saved = syncCanvasGraphToStudioScene(project);
  expect(saved.connections).toEqual([
    { id: 'tail', from: 'image', to: 'video', inputType: 'veo_start' },
    { id: 'head', from: 'ref', to: 'video', inputType: 'veo_end' },
    { id: 'prompt', from: 'text', to: 'video' },
  ]);
  expect(resolveStudioInputs(saved, 'video').refs.map(ref => ref.nodeId)).toEqual(['image', 'ref']);
  const withoutFirst = changeStudioConnection(saved, { kind: 'remove', id: 'tail' });
  expect(studioSceneToCanvasGraph(withoutFirst).nodes.find(node => node.id === 'video')?.videoFrameNodes).toEqual({ last: 'ref' });
  expect(() => resolveStudioInputs(withoutFirst, 'video')).toThrow('首帧和尾帧');
  const legacy = { ...value, connections: value.connections.map(({ id, from, to }) => ({ id, from, to })) };
  const legacyGraph = studioSceneToCanvasGraph(legacy);
  expect(legacyGraph.edges.filter(edge => edge.targetNodeId === 'video').map(edge => edge.targetHandle)).toEqual(['input-first-frame', 'input-last-frame', undefined]);
});

it('rejects a cycle when reconnecting through ten thousand Studio nodes', () => {
  const graph = scene();
  graph.nodes = Array.from({ length: 10_000 }, (_, index) => ({ id: `chain-${index}`, type: 'text-node' }));
  graph.connections = graph.nodes.slice(1).map((node, index) => ({ id: `link-${index}`, from: graph.nodes[index].id, to: node.id }));
  graph.connections.push({ id: 'reconnect', from: 'chain-0', to: 'chain-9999' });
  expect(() => changeStudioConnection(graph, { kind: 'reconnect', id: 'reconnect', from: 'chain-9999', to: 'chain-0' })).toThrow('循环');
});

it('submits references in the displayed strip order while retaining each source identity',()=>{
  const value=scene();
  value.nodes.push({id:'second',type:'input-image',content:'/storage/second.png'});
  value.nodes[2].settings={inputImageOrder:['/storage/second.png','local-asset://image']};
  value.connections=[{id:'first',from:'ref',to:'image'},{id:'second',from:'second',to:'image'}];
  expect(resolveStudioInputs(value,'image').refs.map(ref=>ref.nodeId)).toEqual(['second','ref']);
  value.nodes[2].settings={inputItemOrder:['/storage/second.png']};
  expect(resolveStudioInputs(value,'image').refs.map(ref=>ref.nodeId)).toEqual(['second','ref']);
  expect(value.connections[0].from).toBe('ref');
});

it('allows planning an image/video chain before results exist, while blocking self, duplicates, cycles and incompatible types',()=>{
  let value=scene();
  value=changeStudioConnection(value,{kind:'add',from:'ref',to:'image'});
  value=changeStudioConnection(value,{kind:'add',from:'image',to:'video'});
  expect(value.connections).toHaveLength(2);
  expect(()=>changeStudioConnection(value,{kind:'add',from:'ref',to:'image'})).toThrow('已经连接');
  expect(()=>changeStudioConnection(value,{kind:'add',from:'image',to:'image'})).toThrow('自身');
  expect(canConnectStudioNodes(value.nodes[3],value.nodes[2],value.connections)).toBe(false);
  expect(()=>changeStudioConnection(value,{kind:'add',from:'video',to:'image'})).toThrow('循环');
});
it('reconnects in place and removes stale group metadata without losing the original graph',()=>{
  const value=scene();value.connections=[{id:'edge',from:'text',to:'video',fromGroupId:'group',fromGroupNodeIds:['text','ref']}];
  const updated=changeStudioConnection(value,{kind:'reconnect',id:'edge',from:'image',to:'video'});
  expect(updated.connections).toEqual([{id:'edge',from:'image',to:'video'}]);
  expect(changeStudioConnection(updated,{kind:'remove',id:'edge'}).connections).toEqual([]);
  expect(value.connections[0].fromGroupId).toBe('group');
});

it('rejects a reconnection that closes a cycle through a group referenced by ID', () => {
  const value = scene();
  value.groups = [{ id: 'group', nodeIds: ['ref', 'image'] }];
  value.connections = [
    { id: 'edge', from: 'text', to: 'video' },
    { id: 'group-edge', from: 'ref', to: 'video', fromGroupId: 'group' },
  ];
  expect(() => changeStudioConnection(value, { kind: 'reconnect', id: 'edge', from: 'video', to: 'image' })).toThrow('循环');
});
it('applies the same cycle and duplicate checks to pointer additions without removing legacy edges',()=>{
  const value=scene();value.connections=[{id:'old',from:'text',to:'image'}];
  expect(filterStudioConnections(value,[...value.connections,{id:'next',from:'image',to:'video'},
    {id:'cycle',from:'video',to:'text'},{id:'duplicate',from:'text',to:'image'},{id:'self',from:'video',to:'video'}]))
    .toEqual([...value.connections,{id:'next',from:'image',to:'video'}]);
});
it('rejects empty, pending and failed upstream results instead of sending missing or old references',()=>{
  const value=scene();value.connections=[{id:'edge',from:'image',to:'video'}];
  expect(()=>resolveStudioInputs(value,'video')).toThrow('未就绪');
  value.nodes[2].imageUrl='/storage/old.png';value.nodes[2].isGenerating=true;
  expect(()=>resolveStudioInputs(value,'video')).toThrow('先完成');
  value.nodes[2].isGenerating=false;value.nodes[2].errorMsg='失败';
  expect(()=>resolveStudioInputs(value,'video')).toThrow('生成失败');
  value.nodes[2].content='/storage/new.png';delete value.nodes[2].errorMsg;
  expect(resolveStudioInputs(value,'video').refs[0].url).toBe('/storage/new.png');
});
it('includes all group text/media once, and follows the selected result rather than old workflow IDs',()=>{
  const value=scene();value.nodes[2].settings={beikeRequiredInputs:['deleted']};
  value.connections=[{id:'group-edge',from:'ref',to:'image',fromGroupNodeIds:['ref','text']},{id:'duplicate-text',from:'text',to:'image'}];
  expect(resolveStudioInputs(value,'image')).toEqual({prompt:'【@文本1】\n上游文字\n图片',refs:[{nodeId:'ref',type:'image',url:'local-asset://image',assetId:undefined}]});
  value.connections=[];
  expect(resolveStudioInputs(value,'image').refs).toEqual([]);
});
it('keeps the selected media of a preview node usable as a reference',()=>{
  const value=scene();value.nodes.push({id:'preview',type:'preview',content:'/storage/old.png',selectedPreviewImage:'/storage/selected.png'});
  value.connections=[{id:'preview-image',from:'preview',to:'image'}];
  expect(resolveStudioInputs(value,'image').refs[0].url).toBe('/storage/selected.png');
});

it('uses the selected video and its own cache ID when a legacy preview keeps an image selection', () => {
  const value = scene();
  value.nodes.push({ id: 'preview', type: 'preview', previewType: 'video', settings: { mediaType: 'image' },
    selectedPreviewVideo: 'local-asset://video', _selectedVideoAssetId: 'video',
    selectedPreviewImage: 'local-asset://image', _selectedImageAssetId: 'image',
  });
  value.connections = [{ id: 'preview-video', from: 'preview', to: 'video' }];
  expect(resolveStudioInputs(value, 'video').refs).toEqual([
    { nodeId: 'preview', type: 'video', url: 'local-asset://video', assetId: 'video' },
  ]);
});
it('uses the reviewed storyboard body after editing an analysis with an upstream brief',()=>{
  const value=scene();
  value.nodes[0].settings={beikeTextResultRequired:true,text:'旧的5秒分镜',textNodeDisplayText:'已审核的15秒室外分镜'};
  value.connections=[{id:'reviewed',from:'text',to:'image'}];
  expect(resolveStudioInputs(value,'image').prompt).toBe('【@文本1】\n已审核的15秒室外分镜\n图片');
  value.nodes[0].settings={beikeTextResultRequired:false,text:'旧的5秒分镜',textNodeDisplayText:'已审核的15秒室外分镜'};
  expect(resolveStudioInputs(value,'image').prompt).toBe('【@文本1】\n旧的5秒分镜\n图片');
});
it('rebuilds expired input preview state on reopen without replacing the saved source or its cache identity',()=>{
  const node={id:'ref',type:'input-image',content:'data:image/png;base64,original',settings:{mediaType:'image',
    _localCacheAssetId:'ref-file',_canvasDisplayPreviewUrl:'blob:previous-document',_useCanvasPreviewDisplay:true,_dropPreviewPending:true}};
  expect(restoreStudioReference(node)).toEqual({...node,settings:{mediaType:'image',_localCacheAssetId:'ref-file'}});
  expect(node.settings._useCanvasPreviewDisplay).toBe(true);
  const remote={...node,settings:{_canvasDisplayPreviewUrl:'/storage/preview.png'}};
  expect(restoreStudioReference(remote)).toBe(remote);
});
it('uses the selected original scene frame instead of a stale uploaded background',()=>{
 const value=scene();
 value.nodes[1].content='';value.nodes[1].missingMedia=true;
 value.nodes[2].settings={beikeReferencePreparationRole:'scene',beikeSceneFrameUrl:'/storage/original-frame.jpg'};
 value.nodes[2].prompt='从原片重建无人场景';
 value.connections=[{id:'old-background',from:'ref',to:'image'}];
 expect(resolveStudioInputs(value,'image')).toEqual({prompt:'从原片重建无人场景',refs:[{nodeId:'image',type:'image',url:'/storage/original-frame.jpg'}]});
});

const shared='【全片一致性】同一人物、自然光。【声音模式：静音】【全片一致性结束】';
const segment=(id=1,duration=8)=>`【视频片段 ${String(id).padStart(2,'0')}｜时长 ${duration} 秒】抬手后停稳。【视频片段结束】`;

it('sends only the opening pose to keyframe generation, leaving all motion for the video model',()=>{
  const script=shared+'【视频片段 01｜时长 15 秒】\n首帧：红门前俯身近景。\n本地时间轴：\n0–3秒：后退两步。\n3–15秒：转身再走近。\n结束状态：面部特写。\n【视频片段结束】';
  const image=selectVideoCopyKeyframe([script],'【使用片段：01】单张写实画面。');
  expect(image).toMatchObject({duration:15,audio:false});
  expect(image.prompt).toContain('红门前俯身近景');
  expect(image.prompt).not.toMatch(/后退两步|转身再走近|面部特写|本地时间轴/);
  expect(selectVideoCopyStoryboard([script],'').prompt).toContain('转身再走近');
  expect(()=>selectVideoCopyKeyframe([shared+segment()],'' )).toThrow('缺少首帧');
});

it('selects one complete segment and keeps unrelated analysis and notes out of the submitted script',()=>{
  const result=selectVideoCopyStoryboard(['观察报告。'+shared+segment()+segment(2),'额外操作教程'],'【使用片段：02】按时间轴执行。');
  expect(result).toMatchObject({duration:8,audio:false});
  expect(result.prompt).toContain('本次生成片段 02');
  expect(result.prompt).not.toMatch(/观察报告|操作教程|视频片段 01/);
  expect(selectVideoCopyStoryboard([shared.replace('静音','生成声音')+segment()],'').audio).toBe(true);
});
it('rejects unfinished, missing, ambiguous or out-of-range scripts rather than submitting the analysis instructions',()=>{
  for(const value of ['',shared,shared+segment().replace('【视频片段结束】',''),shared+segment()+segment(),shared+segment(1,3),shared+segment(1,16),shared.replace('【声音模式：静音】','')+segment()]) {
    expect(()=>selectVideoCopyStoryboard([value],'【使用片段：01】')).toThrow();
  }
  expect(()=>selectVideoCopyStoryboard([shared+segment()],'【使用片段：02】')).toThrow('片段 2');
  expect(()=>selectVideoCopyStoryboard([shared+segment(),shared+segment()],'')).toThrow('一份');
});

const script=(mode='保留原声')=>`【原片观察】原片红衣【原片风格分析】原片观察报告
【全片一致性】目标蓝衣【风格执行要求】柔和侧光【声音模式：${mode}】【全片一致性结束】
【参考图制作要求】中性展示【参考图制作要求结束】
【视频片段 01｜时长 5 秒】
源片范围：0至5秒
开场画面：站立
本地时间轴：0至5秒抬手
结束状态：停稳
声音：后期回贴
【视频片段结束】
【视频片段 02｜时长 8 秒】
开场画面：坐下
本地时间轴：0至8秒转身
结束状态：坐稳
【视频片段结束】`;

it('only sends the selected executable segment, appearance and style to video',()=>{
 const result=omniCopyVideoInputs([script()],'【使用片段：02】图片仅作外观参考');
 expect(result).toMatchObject({duration:8,audio:false,soundMode:'保留原声'});
 for(const value of ['坐下','转身','目标蓝衣','柔和侧光','图片仅作外观参考','全程静音'])expect(result.prompt).toContain(value);
 for(const value of ['原片红衣','原片观察报告','中性展示','抬手','源片范围','后期回贴','使用片段'])expect(result.prompt).not.toContain(value);
});
it('only passes appearance and static reference requirements to image generation',()=>{
 const result=omniCopyReferenceInputs([script(),'保留商品蓝色'],'生成参考图');
 for(const value of ['中性展示','柔和侧光','保留商品蓝色'])expect(result.prompt).toContain(value);
 for(const value of ['原片红衣','抬手','坐下','本地时间轴'])expect(result.prompt).not.toContain(value);
});
it('maps all three sound modes explicitly and fails closed on malformed selections',()=>{
 for(const mode of ['静音','保留原声','生成声音'])expect(omniCopyVideoInputs([script(mode)],'【使用片段：01】').audio).toBe(mode==='生成声音');
 for(const prompt of ['', '【使用片段：03】','【使用片段：01】【使用片段：02】'])expect(()=>omniCopyVideoInputs([script()],prompt)).toThrow();
 for(const value of [script().replace('本地时间轴：0至5秒','本地时间轴：1至5秒'),script().replace('本地时间轴：0至5秒','本地时间轴：0至4秒'),script().replace('【声音模式：保留原声】',''),script().replace('结束状态：停稳','缺少收势'),script()+script()])expect(()=>omniCopyVideoInputs([value],'【使用片段：01】')).toThrow();
});
function depthVideoScene(soundMode = '保留原声') {
  const scene = createVideoWorkflowProject('depth-copy', 'copy', 1).studioScene!;
  const video = scene.nodes.find(node => node.id === 'copy-video')!;
  const analysis = scene.nodes.find(node => node.id === 'copy-analysis')!;
  const wardrobe = scene.nodes.find(node => node.id === 'copy-wardrobe')!;
  wardrobe.content = '/storage/wardrobe.png';
  analysis.settings = { ...analysis.settings as object,
    textNodeDisplayText: script(soundMode).replace('声音：后期回贴', '声音：已确认台词“蓝色商品”，无音乐') };
  return { scene, video };
}

it('向07视频节点提交所选分镜和试穿图，仅使用直接连接的图片', () => {
  const { scene, video } = depthVideoScene();
  scene.nodes.push({ id: 'unconnected-sheet', type: 'input-image', content: '/storage/sheet.png',
    settings: { beikeStoryboardSourceId: 'copy-source', beikeStoryboardFacesMasked: true } });
  const result = resolveStudioInputs(scene, video.id);
  expect(result).toMatchObject({ duration: 5, audio: false });
  expect(result.refs.map(ref => ref.nodeId)).toEqual(['copy-wardrobe']);
  expect(result.prompt).toContain('抬手');
  expect(result.prompt).not.toContain('转身');
  scene.connections.push({ id: 'bad', from: 'copy-source', to: video.id });
  expect(() => resolveStudioInputs(scene, video.id)).toThrow('不接收视频');
});

it('preserves confirmed dialogue for generated sound while removing source-only notes',()=>{
 const value=script('生成声音').replace('声音：后期回贴','声音：说“这件是蓝色的”，无音乐');
 expect(omniCopyVideoInputs([value],'【使用片段：01】').prompt).toContain('这件是蓝色的');
});

it('07直接生成保留分镜和额外文字的引用编号', async () => {
  const { assertStudioTextReferences } = await import('../model/studioGeneration');
  const { scene, video } = depthVideoScene();
  scene.nodes.push({ id: 'extra', type: 'text-node', content: '保留蓝色商品' });
  scene.connections.push({ id: 'extra-video', from: 'extra', to: video.id });
  video.prompt = '【使用片段：01】按 @文本1 和 @文本2 生成';
  const result = resolveStudioInputs(scene, video.id);
  expect(() => assertStudioTextReferences(result.prompt)).not.toThrow();
  expect(result.prompt).toContain('保留蓝色商品');
  expect(result.prompt).not.toContain('原片观察报告');
});

it('preserves other connected text requirements and their numbering for video generation',async()=>{
 const {assertStudioTextReferences}=await import("../model/studioGeneration");
 const result=omniCopyVideoInputs(['图片1仅提供人物外观，保留蓝色商品，不参考背景',script(),'镜头保持固定，不新增字幕'],'【使用片段：01】按 @文本1 与 @文本3 执行');
 for(const value of ['图片1仅提供人物外观','不参考背景','镜头保持固定','【@文本1','【@文本2','【@文本3'])expect(result.prompt).toContain(value);
 expect(result.prompt).not.toContain('原片观察报告');
 expect(result.prompt).not.toContain('转身');
 expect(()=>assertStudioTextReferences(result.prompt)).not.toThrow();

});

it('07视频节点的声音选择与提交参数、提示词和原声合成模式一致', () => {
  for (const [original, override, expected] of [['生成声音', false, '静音'], ['生成声音', true, '生成声音'], ['保留原声', false, '静音']] as const) {
    const { scene, video } = depthVideoScene(original);
    video.settings = { ...video.settings as object, beikeVideoAudio: override };
    const result = resolveStudioInputs(scene, video.id);
    expect(result).toMatchObject({ audio: override, soundMode: expected });
    expect(result.prompt).not.toContain('后期回贴');
    if (override) expect(result.prompt).toContain('已确认台词“蓝色商品”');
    else expect(result.prompt).toContain('声音：全程静音，无台词、音乐、环境声或音效。');
    const restored = JSON.parse(JSON.stringify(scene)) as typeof scene;
    expect(resolveStudioInputs(restored, video.id)).toEqual(result);
  }
});

it('accepts Markdown field labels in a completed storyboard without forwarding source notes',()=>{
 const value=script().replace(/^源片范围：(.*)$/gm,'- **源片范围：** $1')
  .replace(/^开场画面：(.*)$/gm,'- **开场画面：** $1')
  .replace(/^本地时间轴：(.*)$/gm,'**本地时间轴**：$1')
  .replace(/^结束状态：(.*)$/gm,'  - **结束状态**：$1')
  .replace(/^声音：(.*)$/gm,'- **声音：** $1');
 const result=omniCopyVideoInputs([value],'【使用片段：01】');
 expect(result.duration).toBe(5);
 expect(result.prompt).toContain('开场画面：站立');
 expect(result.prompt).toContain('结束状态：停稳');
 expect(result.prompt).not.toContain('源片范围');
 expect(result.prompt).not.toContain('后期回贴');
});

it('提交视频前排除重复的分镜脚本，并标明来源',()=>{
 const old='开场画面：趴在木桌上，百叶窗硬光。\n0–1秒：看窗户。\n1–15秒：蹲姿收尾。';
 expect(()=>omniCopyVideoInputs([script(),old], '【使用片段：01】', {textNames:['05分镜','旧木桌脚本']})).toThrow(/旧木桌脚本.*第二套/);
 expect(()=>omniCopyVideoInputs([script()], '【使用片段：01】\n'+old)).toThrow(/07节点正文.*第二套/);
});

it('preserves grouped connections without duplicating member edges during graph sync', () => {
  const original = { id: 'saved-line', from: 'a', to: 'c', fromGroupId: 'group', fromGroupNodeIds: ['a', 'b'] };
  const scene: StudioScene = {
    nodes: ['a', 'b', 'c', 'd'].map((id) => ({ id, type: 'text-node', nodeName: id })),
    connections: [original],
    groups: [{ id: 'group', nodeIds: ['a', 'b'] }],
    textBoxes: [],
    strokes: [],
    view: { x: 0, y: 0, zoom: 1 },
  };
  const graph = studioSceneToCanvasGraph(scene);
  const synced = syncCanvasGraphToStudioScene({
    id: 'group-sync',
    title: '分组连线同步',
    createdAt: 1,
    updatedAt: 1,
    studioScene: scene,
    ...graph,
  });
  expect(synced.connections).toEqual([original]);

  const disconnectedMember = syncCanvasGraphToStudioScene({
    id: 'group-sync',
    title: '分组连线同步',
    createdAt: 1,
    updatedAt: 1,
    studioScene: scene,
    ...graph,
    nodes: graph.nodes.map((node) => (node.id === 'c' ? { ...node, referenceNodeIds: ['b'] } : node)),
    edges: graph.edges.filter((edge) => edge.sourceNodeId !== 'a'),
  });
  expect(disconnectedMember.connections).toHaveLength(1);
  expect(disconnectedMember.connections[0]).toMatchObject({ from: 'b', to: 'c' });
  expect(disconnectedMember.connections[0].fromGroupId).toBeUndefined();
});
