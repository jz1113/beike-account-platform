import { describe, expect, it } from 'vitest';
import { cloneCanvasProject, filterCanvasProjects, normalizeCanvasProjectTitles, uniqueCanvasProjectTitle } from "../model/canvasProjectList";
import { createNativeCommerceProject, upgradeNativeCommerceProject, validateNativeCommerceInputs } from "../model/creativeWorkflowProjects";
import { resolveStudioInputs } from './studioConnections';
import { studioSceneToCanvasGraph, syncCanvasGraphToStudioScene } from "../model/studioSceneAdapter";
import type { CanvasProject } from "../model/types";
import { buildVideoWorkflowProject, createVideoWorkflowProject } from "../model/videoWorkflowProjects";
import { preflightW3Copy, w3CopyInputKey } from './w3CopyRunner';

const now = 1793756000000;
const day = 86400000;
const projects: CanvasProject[] = [
  { id: 'older', title: '旧海报', createdAt: now - 60 * day, updatedAt: now - 40 * day, nodes: [] },
  { id: 'edited', title: '秋日海报', createdAt: now - 50 * day, updatedAt: now - day, nodes: [] },
  { id: 'new', title: '新品视频', createdAt: now - 10 * day, updatedAt: now - 8 * day, nodes: [] },
];
describe('canvas asset listing', () => {
  it('combines title search and modification date without hiding an older project edited recently', () => {
    expect(filterCanvasProjects(projects, { query: '  海报  ', period: 'week', order: 'updated' }, now).map(p => p.id)).toEqual(['edited']);
  });
  it('sorts by creation time separately from modification time, without mutating the source', () => {
    expect(filterCanvasProjects(projects, { query: '', period: 'month', order: 'created' }, now).map(p => p.id)).toEqual(['new', 'edited']);
    expect(projects.map(p => p.id)).toEqual(['older', 'edited', 'new']);
  });
  it('keeps every project in the all-time view', () => {
    expect(filterCanvasProjects(projects, { query: '', period: 'all', order: 'updated' }, now).map(p => p.id)).toEqual(['edited', 'new', 'older']);
  });
});

it('avoids future reserved names and keeps custom names stable',()=>{
 const list=['电商视频画布','电商视频画布','商品短片 · 02','我的成片'].map((title,index)=>({...createNativeCommerceProject('sales',String(index),1),title}));
 const named=normalizeCanvasProjectTitles(list);
 expect(named.map(row=>row.title)).toEqual(['商品短片','商品短片 · 03','商品短片 · 02','我的成片']);
 expect(normalizeCanvasProjectTitles(named)).toEqual(named);
 expect(uniqueCanvasProjectTitle('商品短片',named)).toBe('商品短片 · 04');
});
it('handles normalized collisions and limits complete suffixed names',()=>{
 expect(uniqueCanvasProjectTitle('Ａ',[{id:'a',title:'A'}])).toBe('Ａ · 02');
 const title='测'.repeat(40);
 expect(uniqueCanvasProjectTitle(title,[{id:'a',title}])).toHaveLength(40);
});

it('preserves custom titles that match inherited object properties',()=>{
 const list=['constructor','toString'].map((title,index)=>({...createNativeCommerceProject('sales',String(index),1),title}));
 expect(normalizeCanvasProjectTitles(list)).toEqual(list);
});

it('tolerates missing titles in legacy project records',()=>{
 expect(uniqueCanvasProjectTitle('商品封面',[{id:'old'} as never])).toBe('商品封面');
 expect(uniqueCanvasProjectTitle(undefined as never,[])).toBe('未命名画布');
 const list=[
  {...createNativeCommerceProject('sales','old',1),title:undefined as never},
  {...createNativeCommerceProject('sales','blank',1),title:'   '},
  {...createNativeCommerceProject('sales','custom',1),title:'我的成片'},
 ];
 const normalized=normalizeCanvasProjectTitles(list);
 expect(normalized.map(project=>project.title)).toEqual(['未命名画布','未命名画布 · 02','我的成片']);
 expect(normalizeCanvasProjectTitles(normalized)).toEqual(normalized);
 expect(list[0].title).toBeUndefined();
 expect(normalized[0].nodes).toBe(list[0].nodes);
});

it('copies the complete graph and result versions without retaining an active generation', () => {
  const source: CanvasProject = {id:'original', title:'已有项目', createdAt:1, updatedAt:2,
    nodes:[{id:'legacy',type:'image',createdAt:1,x:0,y:0,width:200,height:200,imageUrl:'/storage/image.png',status:'generating',taskId:'old-task',speechOperationId:'old-speech',speechRecoveryRequired:true,layerOperationId:'layer-original',layerSourceNodeId:'source',layerTask:true,
      studioRaw:{id:'legacy',type:'gen-image',beikeCanvasTaskId:'old-task',beikeCanvasTaskRecord:{id:'old-task'}}}],
    edges:[{id:'edge',sourceNodeId:'legacy',targetNodeId:'target'}],
    studioScene:{nodes:[{id:'result',type:'gen-video',content:'/storage/v1.mp4',beikeSpeechOperationId:'studio-speech',beikeSpeechRecoveryRequired:true,isGenerating:true,beikeTaskId:'active-task',beikeLastTaskId:'active-task',beikeTaskStopped:true,beikeTaskRecord:{id:'original'},beikeCanvasTaskId:'manual',beikeCanvasTaskRecord:{id:'manual'},
      settings:{isGenerating:true,_executeTrigger:123,_agentRunning:true,_preGenerateSnapshot:true,activeGenerationVersionIndex:0,generationVersions:[{content:'/storage/v1.mp4'},{content:'/storage/v2.mp4'}]}}],
      connections:[{id:'link',from:'input',to:'result'}],groups:[{id:'group'}],textBoxes:[{id:'note'}],strokes:[{points:[1,2]}],view:{x:12,y:34,zoom:.5}},
  };
  const copy = cloneCanvasProject(source,'copy',100);
  expect(copy).toMatchObject({id:'copy',title:'已有项目 副本',createdAt:100,updatedAt:100});
  expect(copy.studioScene?.connections).toEqual(source.studioScene?.connections);
  expect(copy.studioScene?.nodes[0]).toMatchObject({isGenerating:false,beikeSpeechOperationId:undefined,beikeSpeechRecoveryRequired:undefined,beikeTaskId:undefined,beikeLastTaskId:undefined,beikeTaskStopped:undefined,beikeTaskRecord:undefined,content:'/storage/v1.mp4',
    settings:{isGenerating:false,activeGenerationVersionIndex:0,generationVersions:[{content:'/storage/v1.mp4'},{content:'/storage/v2.mp4'}]}});
  expect(copy.nodes[0]).toMatchObject({status:'success',taskId:undefined,speechOperationId:undefined,speechRecoveryRequired:undefined,layerOperationId:undefined,layerSourceNodeId:undefined,layerTask:undefined});
  expect(copy.nodes[0].studioRaw).toMatchObject({beikeCanvasTaskId:undefined,beikeCanvasTaskRecord:undefined});
  expect(copy.studioScene!.nodes[0]).toMatchObject({beikeCanvasTaskId:undefined,beikeCanvasTaskRecord:undefined});
  expect(copy.studioScene!.nodes[0].settings).toMatchObject({_executeTrigger:undefined,_agentRunning:false,_preGenerateSnapshot:undefined});
  copy.studioScene!.nodes[0].content = '/storage/changed.mp4';
  expect(source.studioScene!.nodes[0].content).toBe('/storage/v1.mp4');
  expect(source.studioScene!.nodes[0].beikeTaskId).toBe('active-task');
});

it('copies saved sales media without copying the tasks that produced it', () => {
  const source: CanvasProject = {
    ...projects[0],
    sales: { draftId: projects[0].id, hiddenOutputIds: ['hidden'], draft: {
      productName: '相机',
      productionPlan: {
        pendingVideoTask: { taskId: 'video-job' },
        pendingVoiceTask: { taskId: 'sales_media_voice' },
        pendingMixTask: { taskId: 'sales_media_mix' },
        generatedVideoUrl: '/storage/video.mp4',
        voiceoverAudioUrl: '/storage/voice.mp3',
        mixedVideoUrl: '/storage/mix.mp4',
      },
    } },
  };

  expect(cloneCanvasProject(source, 'copy').sales).toEqual({
    draftId: 'copy', hiddenOutputIds: ['hidden'], draft: {
      productName: '相机',
      productionPlan: {
        generatedVideoUrl: '/storage/video.mp4',
        voiceoverAudioUrl: '/storage/voice.mp3',
        mixedVideoUrl: '/storage/mix.mp4',
      },
    },
  });
  expect(source.sales?.draft).toMatchObject({ productionPlan: {
    pendingVideoTask: { taskId: 'video-job' },
    pendingVoiceTask: { taskId: 'sales_media_voice' },
    pendingMixTask: { taskId: 'sales_media_mix' },
  } });
});

describe('native commerce workflows',()=>{
  it.each([['sales', 'script', 'keyframe'], ['workshop', 'design', 'image']] as const)(
    'checks linked product media and edited facts before %s submissions', (kind, text, image) => {
      const project = createNativeCommerceProject(kind, 'demo', 1);
      const scene = project.studioScene!;
      const product = scene.nodes.find(node => node.id === 'demo-product')!;
      const brief = scene.nodes.find(node => node.id === 'demo-brief')!;
      const validate = () => validateNativeCommerceInputs(project, 'demo-' + text);
      expect(validate).toThrow('上传并连接商品参考图，再填写并连接商品信息');
      product.content = '/storage/product.mp4';
      product.settings = { mediaType: 'video' };
      brief.settings = { text: '商品是银色耳机。' };
      expect(validate).toThrow('上传并连接商品参考图');
      product.content = '/storage/product.jpg';
      product.settings = { mediaType: 'image' };
      expect(validate).not.toThrow();
      expect(() => validateNativeCommerceInputs(project, 'demo-' + image)).not.toThrow();
      scene.connections = scene.connections.filter(edge => edge.from !== brief.id);
      expect(validate).toThrow('填写并连接商品信息');
    },
  );
  it.each(['sales','workshop'] as const)('uses native nodes and valid wiring for %s',kind=>{
    const project=createNativeCommerceProject(kind,'test',1), scene=project.studioScene!;
    const ids=new Set(scene.nodes.map(node=>node.id));
    expect(ids.size).toBe(scene.nodes.length);
    for(const edge of scene.connections){expect(ids.has(edge.from)).toBe(true);expect(ids.has(edge.to)).toBe(true);}
    expect(scene.nodes.some(node=>node.type==='local-save')).toBe(true);
    expect(scene.nodes.some(node=>(node.settings as Record<string,unknown>).beikeBusinessStage)).toBe(false);
    expect(scene.nodes.filter(node=>node.type==='gen-image'||node.type==='gen-video').length).toBeGreaterThan(0);
    expect(scene.nodes.some(node=>node.isGenerating)).toBe(false);
  });
  it('blocks generation until the required analysis has really finished',()=>{
    const scene=createNativeCommerceProject('workshop','a',1).studioScene!;
    scene.nodes.find(node=>node.id==='a-product')!.content='/storage/product.png';
    expect(()=>resolveStudioInputs(scene,'a-image')).toThrow('请先运行');
    scene.nodes.find(node=>node.id==='a-design')!.settings={beikeTextResultRequired:true,textNodeDisplayText:'完整封面设计'};
    expect(resolveStudioInputs(scene,'a-image')).toMatchObject({refs:[{url:'/storage/product.png'}]});
  });
  it('keeps old data and pending tasks during migration',()=>{
    const old: CanvasProject = {
      id: 'a',
      title: '商品短片画布',
      createdAt: 1,
      updatedAt: 1,
      draft: false,
      nodes: [],
      sales: { draftId: 'a', draft: { productName: '测试商品' } },
      studioScene: {
        nodes: [{ id: 'a-sales-product', type: 'text-node', nodeName: '1. 商品与卖点', x: 80, y: 80 }],
        connections: [],
        groups: [],
        strokes: [],
        textBoxes: [],
        view: { x: 30, y: 45, zoom: 0.8 },
      },
    };
    const migrated=upgradeNativeCommerceProject(old);
    expect(migrated.nativeCommerce?.legacyScene).toEqual(old.studioScene);
    expect(migrated.sales).toEqual(old.sales);
    expect(upgradeNativeCommerceProject(migrated)).toBe(migrated);
    old.studioScene!.nodes[0].isGenerating=true;
    expect(upgradeNativeCommerceProject(old).nativeCommerce?.legacyScene).toBe(old.studioScene);
  });
});

describe('studioSceneAdapter', () => {
  it('keeps a failed drawing prompt and its error separate across repeated scene conversions', () => {
    const project = createVideoWorkflowProject('w3-copy', 'failed-w3', 2000);
    const video = project.studioScene!.nodes.find(node => node.id === 'failed-w3-video')!;
    video.prompt = '【使用片段：01】';
    video.errorMsg = '请先运行 05 分镜分析';
    video.settings = { ...video.settings as object, error: video.errorMsg };
    const graph = studioSceneToCanvasGraph(project.studioScene!, 2000);
    const drawing = graph.nodes.find(node => node.id === video.id)!;
    expect(drawing).toMatchObject({ content: video.prompt, errorMessage: video.errorMsg, status: 'error' });
    const saved = syncCanvasGraphToStudioScene({ ...project, ...graph });
    expect(saved.nodes.find(node => node.id === video.id)).toMatchObject({
      prompt: video.prompt, errorMsg: video.errorMsg, settings: { error: video.errorMsg },
    });
    expect(studioSceneToCanvasGraph(saved).nodes.find(node => node.id === video.id)).toMatchObject({
      content: video.prompt, errorMessage: video.errorMsg,
    });
    drawing.content = '失败后修改的分镜提示词';
    const edited = syncCanvasGraphToStudioScene({ ...project, ...graph });
    expect(edited.nodes.find(node => node.id === video.id)).toMatchObject({
      prompt: drawing.content, errorMsg: video.errorMsg, settings: { error: video.errorMsg },
    });
    expect(studioSceneToCanvasGraph(edited).nodes.find(node => node.id === video.id)).toMatchObject({
      content: drawing.content, errorMessage: video.errorMsg, status: 'error',
    });
    drawing.status = 'success';
    const recovered = syncCanvasGraphToStudioScene({ ...project, ...graph }).nodes.find(node => node.id === video.id)!;
    expect(recovered.errorMsg).toBeUndefined();
    expect(recovered.settings).not.toHaveProperty('error');
  });

  it('converts nativeCommerce sales project to CanvasNode graph and back losslessly', () => {
    const project = createNativeCommerceProject('sales', 'proj-sales', 1000);
    expect(project.studioScene).toBeDefined();

    const graph = studioSceneToCanvasGraph(project.studioScene!, 1000);
    expect(graph.nodes.length).toBe(project.studioScene!.nodes.length);

    const productNode = graph.nodes.find((n) => n.id === 'proj-sales-product');
    expect(productNode?.type).toBe('file');
    expect(productNode?.title).toBe('商品参考图');

    const scriptNode = graph.nodes.find((n) => n.id === 'proj-sales-script');
    expect(scriptNode?.type).toBe('prompt');
    expect(scriptNode?.referenceNodeIds).toEqual(['proj-sales-product', 'proj-sales-brief']);

    const keyframeNode = graph.nodes.find((n) => n.id === 'proj-sales-keyframe');
    expect(keyframeNode?.type).toBe('drawing');
    expect(keyframeNode?.generationKind).toBe('image');

    const videoNode = graph.nodes.find((n) => n.id === 'proj-sales-video');
    expect(videoNode?.type).toBe('drawing');
    expect(videoNode?.generationKind).toBe('video');
    expect(videoNode?.drawing?.duration).toBe(5);

    const voiceNode = graph.nodes.find((n) => n.id === 'proj-sales-voice');
    expect(voiceNode?.type).toBe('audio');

    const hydrated = {
      ...project,
      nodes: graph.nodes,
      edges: graph.edges,
      viewport: graph.viewport,
    };
    const roundtrip = syncCanvasGraphToStudioScene(hydrated);
    expect(roundtrip.nodes.map((n) => n.id)).toEqual(
      project.studioScene!.nodes.map((n) => n.id),
    );
    expect(roundtrip.connections.length).toBe(project.studioScene!.connections.length);
  });

  it('preserves W3 workflow invariants and passes preflightW3Copy after media injection', () => {
    const project = createVideoWorkflowProject('w3-copy', 'proj-w3', 2000);
    const graph = studioSceneToCanvasGraph(project.studioScene!, 2000);

    const updatedNodes = graph.nodes.map((node) => {
      if (node.id === 'proj-w3-source') {
        return { ...node, type: 'video' as const, videoUrl: 'https://example.com/ref.mp4' };
      }
      if (['proj-w3-product', 'proj-w3-person', 'proj-w3-background'].includes(node.id)) {
        return { ...node, type: 'image' as const, imageUrl: `https://example.com/${node.id}.png` };
      }
      return node;
    });

    const syncedScene = syncCanvasGraphToStudioScene({
      ...project,
      nodes: updatedNodes,
      edges: graph.edges,
      viewport: graph.viewport,
    });

    const plan = preflightW3Copy(syncedScene);
    expect(plan.analysis.id).toBe('proj-w3-analysis');
    expect(plan.keyframe.id).toBe('proj-w3-keyframe');
    expect(plan.video.id).toBe('proj-w3-video');
    expect(w3CopyInputKey(syncedScene)).toContain('https://example.com/ref.mp4');
  });

  it('旧优化节点作为文本打开，保留上次编辑的稿件和自定义名称', () => {
    const project = buildVideoWorkflowProject('depth-copy', 'proj-depth', 2000);
    const scene = project.studioScene!;
    const previous = scene.nodes.find(node => node.id === 'proj-depth-prompt')!;
    previous.nodeName = '动作备注';
    previous.beikePromptOptimization = { draft: '前两秒保持机位固定' };
    const graph = studioSceneToCanvasGraph(scene, 2000);
    const editable = graph.nodes.find(node => node.id === previous.id)!;
    expect(editable).toMatchObject({ title: '动作备注', type: 'prompt', content: '前两秒保持机位固定' });
    expect(editable.studioSubType).toBeUndefined();
    const saved = syncCanvasGraphToStudioScene({ ...project, ...graph }).nodes.find(node => node.id === previous.id)!;
    expect(saved.settings).not.toHaveProperty('beikePromptCompiler');
    expect(saved.settings).toMatchObject({ text: '前两秒保持机位固定' });
  });


});
