import { afterEach, describe, expect, it, vi } from 'vitest';
import type { CanvasArchive } from "../application/canvasArchive";
import type { CanvasProject, StudioScene } from '../model/types';

const mocks = vi.hoisted(()=>({open:vi.fn(),write:vi.fn(),failed:false,readFailed:false,publish:vi.fn(),
  transaction:vi.fn(),put:vi.fn(),
  state:{projects:[] as {id:string}[],activeProjectId:null as string | null,activeNodeId:null as string | null}}));
vi.mock('idb',()=>({openDB:mocks.open}));
vi.mock('./canvasProjectDefaults', async (importOriginal) => {
  const actual = await importOriginal<typeof import('./canvasProjectDefaults')>();
  return {
    ...actual,
    canvasProjectStorage: { setItem: mocks.write },
    hasCanvasReadFailure: () => mocks.readFailed,
    hasCanvasSaveFailure: () => mocks.failed,
  };
});
vi.mock('./useCanvasStore',()=>({useCanvasStore:{getState:()=>mocks.state,setState:mocks.publish,subscribe:vi.fn(()=>()=>{}),persist:{hasHydrated:()=>true}}}));
vi.mock('@client/shared/media/downloadMedia',()=>({fetchMediaBlob:vi.fn()}));
afterEach(()=>{vi.resetAllMocks();vi.unstubAllGlobals();vi.resetModules();mocks.failed=false;mocks.readFailed=false;mocks.state.activeProjectId=null;mocks.state.activeNodeId=null;});
const archive = (): CanvasArchive => ({project:{id:'restored',title:'恢复项目',nodes:[],createdAt:1,updatedAt:1,studioScene:{nodes:[],connections:[],groups:[],textBoxes:[],strokes:[],view:{x:0,y:0,zoom:1}}},
  assets:[{id:'file',blob:new Blob(['photo'],{type:'image/png'})}]});

it('keeps hidden batch nodes and folded group members out of the assistant context', async () => {
  const project = archive().project;
  const image = { type: 'image' as const, x: 0, y: 0, width: 200, height: 200, createdAt: 1, imageUrl: '/storage/cover.png' };
  project.nodes = [
    { ...image, id: 'current', title: '当前封面' },
    { ...image, id: 'archived', title: '旧批次', layerHidden: true },
    { ...image, id: 'folded', title: '折叠成员', foldedInGroupId: 'group' },
  ];
  mocks.state.projects = [project];
  mocks.state.activeProjectId = project.id;
  mocks.state.activeNodeId = 'folded';
  await import("../application/canvasAssistantWorkspace");
  const { getCanvasWorkspaceTurn } = await import('@client/shared/workspace/canvasWorkspace');
  expect(getCanvasWorkspaceTurn().snapshot).toMatchObject({
    nodeCount: 1,
    nodeTypes: { image: 1 },
    references: [],
    nodes: [{ title: '当前封面' }],
  });
  expect(getCanvasWorkspaceTurn().attachments).toEqual([]);
  mocks.state.activeNodeId = 'current';
  expect(getCanvasWorkspaceTurn().snapshot).toMatchObject({ nodeCount: 1, references: [{ title: '当前封面' }] });
  expect(getCanvasWorkspaceTurn().attachments).toMatchObject([{ id: 'canvas-node-current', mentionName: '节点1' }]);
  expect(project.nodes).toHaveLength(3);
});

it('keeps the original project list intact when asset or project persistence fails, and reuses the same ID on retry', async()=>{
  mocks.state.projects=[{id:'original'}];
  const close=vi.fn(),abort=vi.fn();
  const put=vi.fn().mockRejectedValueOnce(new Error('素材无法写入')).mockResolvedValue(undefined);
  mocks.open.mockResolvedValue({transaction:()=>({store:{put},done:Promise.resolve(),abort}),close});
  const {restoreCanvasArchive}=await import("../application/canvasArchiveStorage");
  const prepared=archive();
  await expect(restoreCanvasArchive(prepared,()=>{})).rejects.toThrow('素材无法写入');
  expect(mocks.write).not.toHaveBeenCalled();expect(mocks.publish).not.toHaveBeenCalled();expect(close).toHaveBeenCalled();
  mocks.failed=true;
  await expect(restoreCanvasArchive(prepared,()=>{})).rejects.toThrow('恢复项目未保存');
  expect(mocks.publish).not.toHaveBeenCalled();expect(mocks.state.projects).toEqual([{id:'original'}]);
  mocks.failed=false;
  expect((await restoreCanvasArchive(prepared,()=>{})).id).toBe('restored');
  expect(mocks.publish).toHaveBeenCalledWith({projects:[prepared.project,{id:'original'}]});
});

it('hydrates repeated media references once, serializes persistent references, and revokes URLs on close', async()=>{
  vi.stubGlobal('indexedDB',{databases:async()=>[{name:'beike.studio.restored.QiaodoumayiAssetCache'}]});
  const blob=new Blob(['photo'],{type:'image/png'}),get=vi.fn(async()=>({blob}));
  mocks.open.mockResolvedValue({objectStoreNames:{contains:()=>true},get,close:vi.fn()});
  const create=vi.spyOn(URL,'createObjectURL').mockReturnValue('blob:runtime');
  const revoke=vi.spyOn(URL,'revokeObjectURL').mockImplementation(()=>{});
  const {hydrateCanvasScene}=await import("../application/canvasArchiveStorage");
  const scene={nodes:[{id:'image',type:'gen-image',content:'local-asset://file',settings:{generationVersions:[{content:'local-asset://file'}]}}],
    connections:[],groups:[],textBoxes:[],strokes:[],view:{x:0,y:0,zoom:1}};
  const session=await hydrateCanvasScene('restored',scene);
  expect(create).toHaveBeenCalledTimes(1);expect(get).toHaveBeenCalledTimes(1);
  expect(session.scene?.nodes[0].content).toBe('blob:runtime');
  expect(session.serialize(session.scene!)).toEqual(scene);
  expect(session.assetRefs).toEqual([['blob:runtime','file']]);
  session.dispose();expect(revoke).toHaveBeenCalledWith('blob:runtime');
  create.mockRestore();revoke.mockRestore();
});

it('reopens inline replacement media as registered runtime URLs and persists the original source',async()=>{
  const create=vi.spyOn(URL,'createObjectURL').mockReturnValue('blob:replacement');
  const revoke=vi.spyOn(URL,'revokeObjectURL').mockImplementation(()=>{});
  try {
    const {hydrateCanvasScene}=await import("../application/canvasArchiveStorage");
    const content='data:image/png;base64,cGhvdG8=';
    const scene={nodes:[{id:'ref',type:'input-image',content,settings:{mediaType:'image',generatedImages:[{fullUrl:content}]}}],
      connections:[],groups:[],textBoxes:[],strokes:[],view:{x:0,y:0,zoom:1}};
    const session=await hydrateCanvasScene('replacement',scene);
    expect(create).toHaveBeenCalledTimes(1);
    expect(await (create.mock.calls[0][0] as Blob).text()).toBe('photo');
    expect(session.scene?.nodes[0].content).toBe('blob:replacement');
    expect(session.assetRefs).toEqual([['blob:replacement',expect.stringMatching(/^inline-/)]]);
    expect(session.serialize(session.scene!)).toEqual(scene);
    expect(mocks.open).not.toHaveBeenCalled();
    session.dispose();expect(revoke).toHaveBeenCalledWith('blob:replacement');
  } finally {create.mockRestore();revoke.mockRestore();}
});


it('restores the actual video kind when a legacy input still carries the default image kind',async()=>{
  const create=vi.spyOn(URL,'createObjectURL').mockReturnValue('blob:video-kind');
  const revoke=vi.spyOn(URL,'revokeObjectURL').mockImplementation(()=>{});
  try {
    const {hydrateCanvasScene}=await import("../application/canvasArchiveStorage");
    const content='data:video/mp4;base64,dmlkZW8=';
    const scene={nodes:[{id:'legacy-video',type:'input-image',content,previewType:'video',settings:{mediaType:'image'}}],
      connections:[],groups:[],textBoxes:[],strokes:[],view:{x:0,y:0,zoom:1}};
    const session=await hydrateCanvasScene('legacy-video',scene);
    expect(session.scene?.nodes[0].settings).toMatchObject({mediaType:'video'});
    expect(session.serialize(session.scene!)).toMatchObject({nodes:[{content,settings:{mediaType:'video'}}]});
    expect(scene.nodes[0].settings.mediaType).toBe('image');
    session.dispose();
  } finally {create.mockRestore();revoke.mockRestore();}
});

it.each(['completion', 'edit', 'delete', 'another import'])('preserves a concurrent %s before publishing a restored project', async kind=>{
  mocks.state.projects=[{id:'original'}];
  const prepared=archive();prepared.assets=[];
  let release!:()=>void;
  const gate=new Promise<void>(resolve=>{release=resolve;});
  let started!:()=>void;
  const writing=new Promise<void>(resolve=>{started=resolve;});
  const latest = kind==='delete' ? [] : [{id:kind==='another import'?'other-restored':'original',
    title:kind==='edit'?'edited':'original',nodes:kind==='completion'?[{status:'success',imageUrl:'/storage/result.png'}]:[]}];
  mocks.write.mockImplementationOnce(async()=>{started();await gate;}).mockResolvedValue(undefined);
  const {restoreCanvasArchive}=await import("../application/canvasArchiveStorage");
  const restoring=restoreCanvasArchive(prepared,()=>{});
  await writing;
  mocks.state.projects=latest;
  release();
  await restoring;
  expect(mocks.publish).toHaveBeenCalledWith({projects:[prepared.project,...latest]});
  const saved=mocks.write.mock.calls.at(-1)![1];
  expect(saved.state.projects).toEqual([prepared.project,...latest]);
  expect(saved.state.projects.filter((item:{id:string})=>item.id==='restored')).toHaveLength(1);
});


it('does not publish the import when saving a fresh concurrent merge fails', async()=>{
  mocks.state.projects=[{id:'original'}];
  const prepared=archive();prepared.assets=[];
  const latest=[{id:'original',title:'concurrent edit'}];
  mocks.write.mockImplementationOnce(async()=>{mocks.state.projects=latest;})
    .mockImplementationOnce(async()=>{mocks.failed=true;});
  const {restoreCanvasArchive}=await import("../application/canvasArchiveStorage");
  await expect(restoreCanvasArchive(prepared,()=>{})).rejects.toThrow('恢复项目未保存');
  expect(mocks.write).toHaveBeenCalledTimes(2);
  expect(mocks.publish).not.toHaveBeenCalled();
  expect(mocks.state.projects).toBe(latest);
});

it('恢复旧封面时显示批量成图和提示词，并保留原工作区', async () => {
  const { buildCanvasArchive, readCanvasArchive } = await import("../application/canvasArchive");
  const row = 'cover-12345678-1234-1234-1234-123456789abc-2-render';
  const writer = row + '-writer';
  const source: CanvasProject = { id: 'old-cover', title: '旧作品', createdAt: 1, updatedAt: 1, nodes: [],
    nativeCommerce: { kind: 'poster', version: 1 },
    studioScene: { nodes: [
      { id: writer, type: 'text-node', settings: { beikeBatchCoverWriter: true, beikeLayerHidden: true, textNodeDisplayText: '已保存的设计' } },
      { id: row, type: 'gen-image', imageUrl: 'local-asset://saved-cover', settings: { beikeLayerHidden: true } },
      { id: 'compare', type: 'image-compare', settings: { beikeCoverStage: 'compare' } },
      { id: 'review', type: 'preview', settings: { beikeCoverStage: 'review' } },
      { id: 'save', type: 'local-save' },
      { id: 'my-hidden-layer', type: 'text-node', settings: { text: '手动隐藏', beikeLayerHidden: true } },
    ], connections: [{ id: 'a', from: row, to: 'compare' }, { id: 'b', from: 'compare', to: 'review' },
      { id: 'c', from: 'review', to: 'save' }], groups: [], strokes: [], textBoxes: [], view: { x: 0, y: 0, zoom: 1 } },
  };
  const picture = new Blob(['saved image bytes'], { type: 'image/png' });
  const file = await buildCanvasArchive(source, async () => picture, async () => { throw new Error('归档应读取本机素材'); });
  const parsed = await readCanvasArchive(file);
  mocks.open.mockResolvedValue({ transaction: () => ({ store: { put: vi.fn() }, done: Promise.resolve() }), close: vi.fn() });
  mocks.state.projects = [source];
  const { restoreCanvasArchive } = await import("../application/canvasArchiveStorage");
  const restored = await restoreCanvasArchive(parsed, () => {});
  expect(restored.id).not.toBe(source.id);
  expect(restored.nodes.find(node => node.id === row)?.imageUrl).toBe('local-asset://saved-cover');
  expect(restored.nodes.find(node => node.id === writer)?.content).toBe('已保存的设计');
  expect(restored.nodes.find(node => node.id === row)?.layerHidden).toBeFalsy();
  expect(restored.nodes.find(node => node.id === writer)).toMatchObject({ type: 'prompt', layerHidden: undefined });
  expect(restored.nodes.find(node => node.id === 'my-hidden-layer')?.layerHidden).toBe(true);
  expect(restored.nodes.find(node => node.id === 'save')?.referenceNodeIds).toEqual([row]);
  const { normalizeCanvasProjects } = await import('./canvasProjectDefaults');
  const hiddenAgain = { ...restored, nodes: restored.nodes.map(node => node.id === row ? { ...node, layerHidden: true } : node) };
  expect(normalizeCanvasProjects([hiddenAgain])[0].nodes.find(node => node.id === row)?.layerHidden).toBe(true);
  expect(source.studioScene?.nodes[0].settings).toMatchObject({ beikeLayerHidden: true });
});

it('keeps an explicitly restored blank project visible alongside hidden automatic drafts', async () => {
  const { readCanvasArchive } = await import("../application/canvasArchive");
  const { visibleCanvasProjects } = await import('./canvasProjectDefaults');
  const { restoreCanvasArchive } = await import("../application/canvasArchiveStorage");
  const blank: CanvasProject = { id: 'blank', title: '未命名项目', nodes: [], draft: true, createdAt: 1, updatedAt: 1 };
  const parsed = await readCanvasArchive(new Blob([JSON.stringify(blank)]));
  mocks.state.projects = [];
  const restored = await restoreCanvasArchive(parsed, () => {});
  expect(visibleCanvasProjects([blank, restored]).map(project => project.id)).toEqual([restored.id]);
});

it('restores saved legacy sales media from the draft into the new graph before it opens', async () => {
  const { createNativeCommerceProject } = await import("../model/creativeWorkflowProjects");
  const { buildCanvasArchive, readCanvasArchive } = await import("../application/canvasArchive");
  const source = createNativeCommerceProject('sales', 'old-sales', 1);
  source.nativeCommerce!.legacyScene = { ...source.studioScene!, nodes: [{ id: 'old-job', type: 'gen-video', isGenerating: true }], connections: [] };
  source.sales = { draftId: source.id, draft: { productionPlan: {
    generatedVideoUrl: 'local-asset://saved-video', pendingVoiceTask: { taskId: 'original-voice-job' },
  } } };
  const video = new Blob(['saved video bytes'], { type: 'video/mp4' });
  const file = await buildCanvasArchive(source, async () => video, async () => { throw new Error('ZIP should be local'); });
  const parsed = await readCanvasArchive(file);
  mocks.state.projects = [source];
  mocks.open.mockResolvedValue({ transaction: () => ({ store: { put: vi.fn() }, done: Promise.resolve() }), close: vi.fn() });
  const { restoreCanvasArchive } = await import("../application/canvasArchiveStorage");
  const restored = await restoreCanvasArchive(parsed, () => {});
  expect(restored.studioScene?.nodes).toContainEqual(expect.objectContaining({
    nodeName: '生成原片', content: 'local-asset://saved-video',
  }));
  expect(restored.nodes).toContainEqual(expect.objectContaining({ title: '生成原片', videoUrl: 'local-asset://saved-video' }));
  expect(restored.sales?.draft).toEqual({ productionPlan: { generatedVideoUrl: 'local-asset://saved-video' } });
  expect(source.sales.draft).toMatchObject({ productionPlan: { pendingVoiceTask: { taskId: 'original-voice-job' } } });
});

it('keeps a failed native recovery unpublished and retries the same independent project with durable media', async()=>{
  mocks.state.projects=[{id:'original'}];
  const image=new Blob(['photo'],{type:'image/png'});
  const prepared:CanvasArchive={project:{id:'native-restored',title:'旧画布',createdAt:1,updatedAt:1,
    nodes:[{id:'image',type:'image',imageUrl:'local-asset://photo',x:0,y:0,width:200,height:200,createdAt:1}],viewport:{x:20,y:-30,zoom:1.4}},assets:[{id:'photo',blob:image}]};
  const {fetchMediaBlob}=await import('@client/shared/media/downloadMedia');
  vi.mocked(fetchMediaBlob).mockResolvedValue(image);
  const {restoreCanvasArchive}=await import("../application/canvasArchiveStorage");
  mocks.failed=true;
  await expect(restoreCanvasArchive(prepared,()=>{})).rejects.toThrow('恢复项目未保存');
  expect(mocks.publish).not.toHaveBeenCalled();
  expect(mocks.state.projects).toEqual([{id:'original'}]);
  mocks.failed=false;
  const project=await restoreCanvasArchive(prepared,()=>{});
  expect(project.id).toBe('native-restored');
  expect(project.nodes[0].imageUrl).toMatch(/^data:image\/png;base64,/);
  expect(project.viewport).toEqual({x:20,y:-30,zoom:1.4});
  expect(mocks.open).not.toHaveBeenCalled();
  expect(mocks.publish).toHaveBeenCalledWith({projects:[project,{id:'original'}]});
});


it('rebuilds cached video and reference content before rendering instead of reusing previous-document blob URLs',async()=>{
  vi.stubGlobal('indexedDB',{databases:async()=>[{name:'beike.studio.reopened.QiaodoumayiAssetCache'}]});
  const blobs=new Map([['video-file',new Blob(['video'],{type:'video/mp4'})],['photo-file',new Blob(['photo'],{type:'image/png'})]]);
  const get=vi.fn(async(_store:string,id:string)=>({blob:blobs.get(id)}));
  mocks.open.mockResolvedValue({objectStoreNames:{contains:()=>true},get,close:vi.fn()});
  const create=vi.spyOn(URL,'createObjectURL').mockImplementation(blob=>`blob:new-${(blob as Blob).type}`);
  const revoke=vi.spyOn(URL,'revokeObjectURL').mockImplementation(()=>{});
  try {
    const {hydrateCanvasScene}=await import("../application/canvasArchiveStorage");
    const scene={nodes:[{id:'video',type:'input-image',content:'blob:old-video',settings:{mediaType:'video',_localCacheAssetId:'video-file'}},
      {id:'photo',type:'input-image',content:'',settings:{mediaType:'image',_assetId:'photo-file'}},
      {id:'text',type:'text-node',content:'blob:literal-text'}],connections:[],groups:[],textBoxes:[],strokes:[],view:{x:0,y:0,zoom:1}};
    const session=await hydrateCanvasScene('reopened',scene);
    expect(session.scene!.nodes.map(node=>node.content)).toEqual(['blob:new-video/mp4','blob:new-image/png','blob:literal-text']);
    expect(session.assetRefs).toEqual(expect.arrayContaining([['blob:new-video/mp4','video-file'],['blob:new-image/png','photo-file']]));
    const stored=session.serialize(session.scene!);
    expect(stored.nodes.map(node=>node.content)).toEqual(['local-asset://video-file','local-asset://photo-file','blob:literal-text']);
    expect(scene.nodes[0].content).toBe('blob:old-video');
    expect(get).toHaveBeenCalledTimes(2);
    expect(mocks.open).toHaveBeenCalledTimes(1);
    session.dispose();expect(revoke).toHaveBeenCalledTimes(2);
  } finally {create.mockRestore();revoke.mockRestore();}
});

it('restores selected preview media and video posters with their separate file identities',async()=>{
  vi.stubGlobal('indexedDB',{databases:async()=>[{name:'beike.studio.preview.QiaodoumayiAssetCache'}]});
  const get=vi.fn(async(_store:string,id:string)=>({blob:new Blob([id],{type:id==='video'?'video/mp4':'image/png'})}));
  mocks.open.mockResolvedValue({objectStoreNames:{contains:()=>true},get,close:vi.fn()});
  let index=0;
  const create=vi.spyOn(URL,'createObjectURL').mockImplementation(()=>`blob:preview-${++index}`);
  const revoke=vi.spyOn(URL,'revokeObjectURL').mockImplementation(()=>{});
  try {
    const {hydrateCanvasScene}=await import("../application/canvasArchiveStorage");
    const scene={nodes:[{id:'preview',type:'preview',content:'/storage/video.mp4',previewType:'video',
      selectedPreviewVideo:'blob:old-video',_selectedVideoAssetId:'video',videoPosterUrl:'blob:old-poster',previewAssetId:'poster'}],
      connections:[],groups:[],textBoxes:[],strokes:[],view:{x:0,y:0,zoom:1}};
    const session=await hydrateCanvasScene('preview',scene);
    expect(session.serialize(session.scene!).nodes[0]).toMatchObject({content:'/storage/video.mp4',
      selectedPreviewVideo:'local-asset://video',videoPosterUrl:'local-asset://poster'});
    expect(create.mock.calls.map(([blob])=>(blob as Blob).type).sort()).toEqual(['image/png','video/mp4']);
    session.dispose();
  } finally {create.mockRestore();revoke.mockRestore();}
});

it('keeps successfully hydrated media usable when a different file is missing',async()=>{
  vi.stubGlobal('indexedDB',{databases:async()=>[{name:'beike.studio.partial.QiaodoumayiAssetCache'}]});
  let release!:(value:{blob:Blob})=>void;
  const waiting=new Promise<{blob:Blob}>(resolve=>{release=resolve;});
  const get=vi.fn(async(_store:string,id:string)=>id==='slow'?waiting:undefined);
  mocks.open.mockResolvedValue({objectStoreNames:{contains:()=>true},get,close:vi.fn()});
  let markCreated!:()=>void;
  const created=new Promise<void>(resolve=>{markCreated=resolve;});
  const create=vi.spyOn(URL,'createObjectURL').mockImplementation(()=>{markCreated();return 'blob:late';});
  const revoke=vi.spyOn(URL,'revokeObjectURL').mockImplementation(()=>{});
  try {
    const {hydrateCanvasScene}=await import("../application/canvasArchiveStorage");
    const scene={nodes:[{id:'missing',type:'input-image',content:'local-asset://missing'},
      {id:'slow',type:'input-image',content:'local-asset://slow'}],
      connections:[],groups:[],textBoxes:[],strokes:[],view:{x:0,y:0,zoom:1}};
    const opening=hydrateCanvasScene('partial',scene);
    await new Promise(resolve=>setTimeout(resolve,0));
    release({blob:new Blob(['slow'],{type:'image/png'})});
    await created;
    const session = await opening;
    expect(session.scene?.nodes).toMatchObject([
      { id: 'missing', missingMedia: true, content: 'local-asset://missing' },
      { id: 'slow', content: 'blob:late' },
    ]);
    expect(session.serialize(session.scene)?.nodes[1].content).toBe('local-asset://slow');
    expect(revoke).not.toHaveBeenCalled();
    session.dispose();
    expect(revoke).toHaveBeenCalledWith('blob:late');
  } finally {create.mockRestore();revoke.mockRestore();}
});

it('recovers each cached generation version independently and preserves durable remote results',async()=>{
  vi.stubGlobal('indexedDB',{databases:async()=>[{name:'beike.studio.versions.QiaodoumayiAssetCache'}]});
  const get=vi.fn(async(_store:string,id:string)=>id==='old-file'?{blob:new Blob(['old'],{type:'video/mp4'})}:undefined);
  mocks.open.mockResolvedValue({objectStoreNames:{contains:()=>true},get,close:vi.fn()});
  const create=vi.spyOn(URL,'createObjectURL').mockReturnValue('blob:new-version');
  const revoke=vi.spyOn(URL,'revokeObjectURL').mockImplementation(()=>{});
  try {
    const {hydrateCanvasScene}=await import("../application/canvasArchiveStorage");
    const scene={nodes:[{id:'video',type:'gen-video',content:'/storage/current.mp4',settings:{_assetId:'missing-current',generationVersions:[
      {assetId:'old-file',content:'blob:old-version'},{assetId:'missing-version',content:'blob:unavailable'}]}}],
      connections:[],groups:[],textBoxes:[],strokes:[],view:{x:0,y:0,zoom:1}};
    const session=await hydrateCanvasScene('versions',scene);
    expect(session.scene!.nodes[0].content).toBe('/storage/current.mp4');
    expect(session.serialize(session.scene!).nodes[0].settings).toMatchObject({generationVersions:[
      {assetId:'old-file',content:'local-asset://old-file'},{assetId:'missing-version',content:'blob:unavailable'}]});
    session.dispose();
  } finally {create.mockRestore();revoke.mockRestore();}
});

describe('canvasPersistence & canvasProjectDefaults', () => {
  const baseScene: StudioScene = { nodes: [], connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 } };
  const draft: CanvasProject = { id: 'draft', title: '未命名项目', nodes: [], createdAt: 0, updatedAt: 0, draft: true };

  it('保留仅有笔迹或文本框的草稿，按最后修改时间排列', async () => {
    vi.doUnmock('./canvasProjectDefaults');
    vi.resetModules();
    vi.stubGlobal('window', Object.assign(new EventTarget(), { location: { search: '', pathname: '/' } }));
    const { visibleCanvasProjects } = await import('./canvasProjectDefaults');
    const strokes = { ...draft, id: 'draw', updatedAt: 1, studioScene: { ...baseScene, strokes: [{}] } };
    const text = { ...draft, id: 'text', updatedAt: 2, studioScene: { ...baseScene, textBoxes: [{}] } };
    expect(visibleCanvasProjects([draft, strokes, text]).map(p => p.id)).toEqual(['text', 'draw']);
  });

  it('旧安装保留已编辑的封面作品，隐藏自动添加的空模板', async () => {
    const { normalizeCanvasProjects, visibleCanvasProjects } = await import('./canvasProjectDefaults');
    const id = 'canvas-proj-a714dcc3-884f-4d7e-8506-75bb9f236d51';
    const untouched: CanvasProject = { id, title: '封面生成', nodes: [], createdAt: 1, updatedAt: 1,
      nativeCommerce: { kind: 'poster', version: 1 }, studioScene: { ...baseScene,
        nodes: [{ id: id + '-design', type: 'text-node', settings: { beikeCoverPromptWriter: true } }] } };
    expect(visibleCanvasProjects([untouched])).toEqual([]);
    expect(normalizeCanvasProjects([untouched])[0].id).toBe(id);
    expect(visibleCanvasProjects([{ ...untouched, updatedAt: 2 }])).toHaveLength(1);
    expect(visibleCanvasProjects([{ ...untouched, studioScene: { ...baseScene, nodes: [
      { id: id + '-design', type: 'text-node', settings: { text: '已编辑' } },
    ] } }])).toHaveLength(1);
  });

  it('跳过临时地址及音视频正文，使用后续可恢复的图片', async () => {
    vi.doUnmock('./canvasProjectDefaults');
    vi.resetModules();
    vi.stubGlobal('window', Object.assign(new EventTarget(), { location: { search: '', pathname: '/' } }));
    const { studioCover } = await import('./canvasProjectDefaults');
    const nodes = [
      { id: 'v', type: 'preview', previewType: 'video', content: '/storage/clip.mp4', settings: { generatedImages: [{ fullUrl: '/storage/clip.mp4' }] } },
      { id: 'i', type: 'gen-image', generatedImages: [{ fullUrl: 'blob:temporary' }, { fullUrl: '/storage/cover.png' }] },
    ];
    expect(studioCover({ ...baseScene, nodes })).toBe('/storage/cover.png');
  });

  it('只显示新版电商视频演示，并保留旧演示的数据及同名普通项目', async () => {
    vi.doUnmock('./canvasProjectDefaults');
    vi.resetModules();
    const { normalizeCanvasProjects, visibleCanvasProjects, withBuiltInCanvasProjects } = await import('./canvasProjectDefaults');
    const legacy = { ...draft, id: 'canvas-proj-0ce0a1ff-d832-4e8c-bdbc-4958e0173073', title: '电商视频', draft: false };
    const ordinary = { ...legacy, id: 'ordinary' };
    const projects = withBuiltInCanvasProjects([legacy, ordinary]);
    const visible = visibleCanvasProjects(projects);

    expect(visible.map(project => project.id)).not.toContain(legacy.id);
    expect(visible.map(project => project.title)).toContain('电商视频 · 新版');
    expect(visible).toContainEqual(ordinary);
    expect(normalizeCanvasProjects(projects).map(project => project.id)).toContain(legacy.id);
  });

  it('旧电商示例保留改名、已编辑或有成片的项目', async () => {
    const { visibleCanvasProjects } = await import('./canvasProjectDefaults');
    for (const id of ['canvas-proj-70fc9c00-d162-423f-b5bf-4d6be5860b0c', 'canvas-proj-0ce0a1ff-d832-4e8c-bdbc-4958e0173073']) {
      const original = { ...draft, id, title: '电商视频', draft: false };
      expect(visibleCanvasProjects([original])).toHaveLength(0);
      const edited = [
        { ...original, title: '我的新版广告' },
        { ...original, updatedAt: original.createdAt + 1 },
        { ...original, studioScene: { ...baseScene, strokes: [{}] } },
        { ...original, thumbnail: '/storage/user-poster.jpg' },
        { ...original, sales: { draftId: 'user-draft' } },
        { ...original, productionDraft: { text: '尚未导出的用户草稿' } },
      ];
      for (const project of edited) expect(visibleCanvasProjects([project])[0]).toMatchObject(project);
    }
  });

  it('只清理原始 Unsplash 样例，保留改变封面、布局或更新时间的项目', async () => {
    const { normalizeCanvasProjects } = await import('./canvasProjectDefaults');
    const thumbnail = 'https://images.unsplash.com/photo-1579783900882-c0d3dad7b119?w=800&auto=format&fit=crop&q=80';
    const project: CanvasProject = { id: 'project-preset-2', title: '未命名项目', subtitle: '画布 · 1天前修改', thumbnail,
      createdAt: 1, updatedAt: 2 * 86400000 + 1,
      nodes: [{ id: 'node-3', type: 'image', title: '三视图设定稿', imageUrl: thumbnail, createdAt: 1,
        x: 140, y: 100, width: 380, height: 260 }],
    };
    expect(normalizeCanvasProjects([project])).toHaveLength(0);
    for (const edit of [{ thumbnail: '/storage/local/my-poster.jpg' }, { updatedAt: 999 },
      { nodes: [{ ...project.nodes[0], x: 222 }] }, { viewport: { x: 20, y: 10, zoom: 1 } }]) {
      expect(normalizeCanvasProjects([{ ...project, ...edit }])[0]).toMatchObject({ id: project.id, ...edit });
    }
  });

  it('saves an ordinary project when another tab already initialized the same demos', async () => {
    vi.doUnmock('./canvasProjectDefaults');
    vi.resetModules();
    const { canvasProjectStorage, finishCanvasHydration, withBuiltInCanvasProjects, hasCanvasSaveFailure } = await import('./canvasProjectDefaults');
    const demos = withBuiltInCanvasProjects([]);
    finishCanvasHydration(demos);
    const ids = demos.map(project => project.id);
    const revisions = Object.fromEntries(ids.map(id => [id, 'other-tab']));
    const store = { get: vi.fn(async () => ({ ids, revisions })), put: mocks.put.mockResolvedValue(undefined) };
    mocks.open.mockResolvedValue({ transaction: () => ({ objectStore: () => store, done: Promise.resolve() }) });
    const project = { id: 'ordinary', title: '我的项目', nodes: [], createdAt: 1, updatedAt: 1 };

    await canvasProjectStorage.setItem('projects', { state: { projects: [...demos, project] } });

    expect(hasCanvasSaveFailure()).toBe(false);
    expect(mocks.put).toHaveBeenCalledWith(project, project.id);
    for (const id of ids) expect(mocks.put).not.toHaveBeenCalledWith(expect.anything(), id);

    const changed = { ...demos[0], title: '本窗口修改' };
    await canvasProjectStorage.setItem('projects', { state: { projects: [changed, ...demos.slice(1), project] } });
    expect(hasCanvasSaveFailure()).toBe(true);
    expect(mocks.put).not.toHaveBeenCalledWith(changed, changed.id);
  });

  it('accepts an identical snapshot saved by another window while protecting different edits', async () => {
    vi.doUnmock('./canvasProjectDefaults');
    vi.resetModules();
    const original = { ...draft, id: 'shared', title: '原稿' };
    let stored = original;
    let revision = 'first';
    const meta = { get: vi.fn(async () => ({ ids: ['shared'], revisions: { shared: revision } })), put: vi.fn(async (value) => { revision = value.revisions.shared; }) };
    const projects = { get: vi.fn(async () => stored), put: vi.fn(async (value) => { stored = value; }), delete: vi.fn() };
    mocks.open.mockResolvedValue({ transaction: () => ({ objectStore: (name: string) => name === 'meta' ? meta : projects, done: Promise.resolve() }) });
    const { canvasProjectStorage, finishCanvasHydration, hasCanvasSaveFailure } = await import('./canvasProjectDefaults');
    const loaded = (await canvasProjectStorage.getItem('projects'))!;
    finishCanvasHydration(loaded.state.projects);
    const changed = { ...original, title: '共同结果' };
    stored = changed;
    revision = 'other-window';
    await canvasProjectStorage.setItem('projects', { state: { projects: [changed] } });
    expect(hasCanvasSaveFailure()).toBe(false);
    expect(projects.put).not.toHaveBeenCalled();
    await canvasProjectStorage.setItem('projects', { state: { projects: [{ ...changed, title: '后续编辑' }] } });
    expect(hasCanvasSaveFailure()).toBe(false);
    expect(stored.title).toBe('后续编辑');
    stored = { ...original, title: '其他窗口的不同编辑' };
    revision = 'other-window-again';
    await canvasProjectStorage.setItem('projects', { state: { projects: [{ ...changed, title: '本窗口的不同编辑' }] } });
    expect(hasCanvasSaveFailure()).toBe(true);
    expect(stored.title).toBe('其他窗口的不同编辑');
  });

  it('reports repeated save failures and saves the latest project snapshot on retry', async () => {
    vi.doUnmock('./canvasProjectDefaults');
    vi.resetModules();
    const events = Object.assign(new EventTarget(), { location: { search: '', pathname: '/' } });
    vi.stubGlobal('window', events);
    const failed = vi.fn(), completed = vi.fn();
    events.addEventListener('canvas-save-error', failed);
    events.addEventListener('canvas-save-complete', completed);
    const store = { get: vi.fn(async () => undefined), put: mocks.put.mockResolvedValue(undefined), delete: vi.fn() };
    mocks.open.mockResolvedValue({ transaction: mocks.transaction });
    mocks.transaction
      .mockImplementationOnce(() => { throw new Error('磁盘已满'); })
      .mockImplementationOnce(() => { throw new Error('磁盘仍然已满'); })
      .mockImplementation(() => ({ objectStore: () => store, done: Promise.resolve() }));
    const { canvasProjectStorage, finishCanvasHydration, hasCanvasSaveFailure } = await import('./canvasProjectDefaults');
    finishCanvasHydration();
    const snapshot = (title: string) => ({ version: 0, state: { projects: [{ id: 'project', title, nodes: [], createdAt: 1, updatedAt: 1, studioScene: { ...baseScene, nodes: [{ id: 'result', type: 'gen-image', content: '/storage/result.png' }], connections: [{ id: 'edge', from: 'input', to: 'result' }] } }] } });
    await canvasProjectStorage.setItem('projects', snapshot('第一次名称'));
    await canvasProjectStorage.setItem('projects', snapshot('最新名称'));
    expect(failed).toHaveBeenCalledTimes(2);
    expect(hasCanvasSaveFailure()).toBe(true);
    await canvasProjectStorage.setItem('projects', snapshot('最新名称'));
    expect(hasCanvasSaveFailure()).toBe(false);
    expect(completed).toHaveBeenCalledOnce();
    expect(mocks.put).toHaveBeenCalledWith(expect.objectContaining({ title: '最新名称', studioScene: expect.objectContaining({ connections: [{ id: 'edge', from: 'input', to: 'result' }] }) }), 'project');
  });

  it('blocks writes after a failed read until the original database has been recovered', async () => {
    vi.doUnmock('./canvasProjectDefaults');
    vi.resetModules();
    vi.stubGlobal('window', Object.assign(new EventTarget(), { location: { search: '', pathname: '/' } }));
    const backup = vi.fn(() => JSON.stringify({ state: { projects: [{ id: 'obsolete-backup', nodes: [] }] } }));
    vi.stubGlobal('localStorage', { getItem: backup });
    const get = vi.fn()
      .mockRejectedValueOnce(new Error('暂时无法读取'))
      .mockResolvedValueOnce({ ids: ['original'], version: 0 })
      .mockResolvedValueOnce({ id: 'original', title: '已保存的项目', nodes: [] });
    mocks.open.mockResolvedValue({ transaction: (_stores: unknown, mode: string) => mode === 'readonly'
      ? { objectStore: () => ({ get }), done: Promise.resolve() } : mocks.transaction() });
    const { canvasProjectStorage, finishCanvasHydration, hasCanvasReadFailure } = await import('./canvasProjectDefaults');
    backup.mockClear();
    expect(await canvasProjectStorage.getItem('projects')).toBeNull();
    expect(hasCanvasReadFailure()).toBe(true);
    finishCanvasHydration();
    await canvasProjectStorage.setItem('projects', { state: { projects: [] }, version: 0 });
    expect(mocks.transaction).not.toHaveBeenCalled();
    expect(backup).not.toHaveBeenCalled();
    const recovered = (await canvasProjectStorage.getItem('projects'))!;
    expect(recovered.state.projects[0].id).toBe('original');
    expect(hasCanvasReadFailure()).toBe(false);
  });

  it('does not acknowledge a superseded explicit save before the newer queued snapshot is durable', async () => {
    vi.doUnmock('./canvasProjectDefaults');
    vi.resetModules();
    vi.stubGlobal('window', Object.assign(new EventTarget(), { location: { search: '', pathname: '/' } }));
    let releaseOld!: () => void, releaseLatest!: () => void;
    const oldDone = new Promise<void>(resolve => { releaseOld = resolve; });
    const latestDone = new Promise<void>(resolve => { releaseLatest = resolve; });
    let manifest: unknown;
    const store = { get: vi.fn(async () => manifest), put: mocks.put.mockImplementation(async (value, key) => {
      if (key === 'projects') manifest = value;
    }), delete: vi.fn() };
    mocks.open.mockResolvedValue({ transaction: mocks.transaction });
    mocks.transaction
      .mockImplementationOnce(() => ({ objectStore: () => store, done: oldDone }))
      .mockImplementation(() => ({ objectStore: () => store, done: latestDone }));
    const { canvasProjectStorage, finishCanvasHydration } = await import('./canvasProjectDefaults');
    finishCanvasHydration();
    const snapshot = (title: string) => ({ version: 0, state: { projects: [{ id: 'project', title, nodes: [], createdAt: 1, updatedAt: 1 }] } });
    const old = canvasProjectStorage.setItem('projects', snapshot('before'));
    await vi.waitFor(() => expect(mocks.transaction).toHaveBeenCalledOnce());
    let acknowledged = false;
    const explicit = Promise.resolve(canvasProjectStorage.setItem('projects', snapshot('explicit'))).then(() => { acknowledged = true; });
    const latest = canvasProjectStorage.setItem('projects', snapshot('latest task input'));
    releaseOld();
    await vi.waitFor(() => expect(mocks.transaction).toHaveBeenCalledTimes(2));
    expect(acknowledged).toBe(false);
    expect(mocks.put).toHaveBeenCalledWith(expect.objectContaining({ title: 'latest task input' }), 'project');
    releaseLatest();
    await Promise.all([old, explicit, latest]);
    expect(acknowledged).toBe(true);
  });

  it('checks a shared legacy Blob only once and preserves unrelated media references', async () => {
    vi.doUnmock('./canvasProjectDefaults');
    vi.resetModules();
    vi.stubGlobal('window', Object.assign(new EventTarget(), { location: { search: '', pathname: '/' } }));
    const projects = [{
      id: 'legacy',
      nodes: [
        { imageUrl: 'blob:expired' }, { videoUrl: 'blob:expired' }, { audioUrl: 'blob:live' }, { imageUrl: '/storage/stable.png' },
      ],
    }];
    const cancel = vi.fn(async () => {});
    const fetch = vi.fn(async (url: string) => ({ ok: url === 'blob:live', body: { cancel } }));
    vi.stubGlobal('fetch', fetch);
    const get = vi.fn().mockResolvedValueOnce({ ids: ['legacy'], version: 0 }).mockResolvedValueOnce(projects[0]);
    mocks.open.mockResolvedValue({ transaction: () => ({ objectStore: () => ({ get }), done: Promise.resolve() }) });
    const { canvasProjectStorage } = await import('./canvasProjectDefaults');
    const restored = (await canvasProjectStorage.getItem('projects'))!;
    expect(fetch.mock.calls).toEqual([['blob:expired'], ['blob:live']]);
    expect(cancel).toHaveBeenCalledTimes(2);
    expect(restored.state.projects[0].nodes.map((node: { missingMedia?: boolean }) => node.missingMedia)).toEqual([true, true, undefined, undefined]);
  });
});

describe('canvasProjectDefaults conflict isolation & read recovery', () => {
  const baseScene: StudioScene = { nodes: [], connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 } };
  const makeProject = (id: string, title: string): CanvasProject => ({
    id,
    title,
    nodes: [],
    createdAt: 1,
    updatedAt: 1,
    studioScene: { ...baseScene },
  });

  function setupMemoryIdb() {
    const metaStore = new Map<string, { ids: string[]; activeProjectId?: string | null; revisions: Record<string, string>; version: number }>();
    const projectStore = new Map<string, CanvasProject>();
    const storeApi = (name: string) => {
      if (name === 'meta') {
        return {
          get: async (key: string) => metaStore.get(key),
          put: async (val: { ids: string[]; activeProjectId?: string | null; revisions: Record<string, string>; version: number }, key: string) => {
            metaStore.set(key, structuredClone(val));
          },
        };
      }
      return {
        get: async (key: string) => projectStore.get(key),
        put: async (val: CanvasProject, key: string) => {
          projectStore.set(key, structuredClone(val));
        },
        delete: async (key: string) => {
          projectStore.delete(key);
        },
      };
    };
    mocks.open.mockResolvedValue({
      transaction: () => ({ objectStore: storeApi, done: Promise.resolve(), abort: vi.fn() }),
      close: vi.fn(),
    });
    return { metaStore, projectStore };
  }

  function stubDomStorage() {
    const map = new Map<string, string>();
    const events: string[] = [];
    const storage = {
      get length() { return map.size; },
      key: (i: number) => [...map.keys()][i] ?? null,
      getItem: (k: string) => map.get(k) ?? null,
      setItem: (k: string, v: string) => { map.set(k, v); },
      removeItem: (k: string) => { map.delete(k); },
    };
    const win = Object.assign(new EventTarget(), {
      location: { search: '', pathname: '/' },
      localStorage: storage,
    });
    win.addEventListener('canvas-save-complete', () => { events.push('canvas-save-complete'); });
    win.addEventListener('canvas-save-error', () => { events.push('canvas-save-error'); });
    vi.stubGlobal('window', win);
    vi.stubGlobal('localStorage', storage);
    return { events };
  }

  it('isolates per-project write conflicts so non-conflicting projects still persist cleanly', async () => {
    vi.doUnmock('./canvasProjectDefaults');
    vi.resetModules();
    const { metaStore, projectStore } = setupMemoryIdb();
    stubDomStorage();

    const p1 = makeProject('p1', '项目1-v1');
    const p2 = makeProject('p2', '项目2-v1');
    projectStore.set('p1', structuredClone(p1));
    projectStore.set('p2', structuredClone(p2));
    metaStore.set('beike_canvas_projects_store', {
      ids: ['p1', 'p2'],
      revisions: { p1: 'rev-1', p2: 'rev-2' },
      version: 0,
    });

    const { canvasProjectStorage, finishCanvasHydration, hasCanvasSaveFailure } = await import('./canvasProjectDefaults');
    const loaded = (await canvasProjectStorage.getItem('beike_canvas_projects_store'))!;
    finishCanvasHydration(loaded.state.projects);

    // 模拟另一标签页修改了 p1（revision 推进）
    const remoteP1 = makeProject('p1', '项目1-远端修改');
    projectStore.set('p1', structuredClone(remoteP1));
    metaStore.set('beike_canvas_projects_store', {
      ids: ['p1', 'p2'],
      revisions: { p1: 'rev-1-other-tab', p2: 'rev-2' },
      version: 0,
    });

    const localP1 = makeProject('p1', '项目1-本地冲突');
    const localP2 = makeProject('p2', '项目2-本地更新');
    await canvasProjectStorage.setItem('beike_canvas_projects_store', {
      state: { projects: [localP1, localP2] },
      version: 0,
    });

    expect(hasCanvasSaveFailure()).toBe(true);
    // p1 未被覆盖，但 p2 已成功落盘
    expect(projectStore.get('p1')?.title).toBe('项目1-远端修改');
    expect(projectStore.get('p2')?.title).toBe('项目2-本地更新');

    // 后续仅再次修改 p2（p1 仍保持未覆盖的冲突态），p2 新编辑仍能落盘
    const localP2v2 = makeProject('p2', '项目2-第三次更新');
    await canvasProjectStorage.setItem('beike_canvas_projects_store', {
      state: { projects: [localP1, localP2v2] },
      version: 0,
    });
    expect(hasCanvasSaveFailure()).toBe(true);
    expect(projectStore.get('p1')?.title).toBe('项目1-远端修改');
    expect(projectStore.get('p2')?.title).toBe('项目2-第三次更新');
  });

  it('clears both readFailed and saveFailed and emits canvas-save-complete when re-read succeeds', async () => {
    vi.doUnmock('./canvasProjectDefaults');
    vi.resetModules();
    const { events } = stubDomStorage();
    const p1 = makeProject('p1', '正常项目');

    mocks.open.mockRejectedValueOnce(new Error('idb read broken'));
    const { canvasProjectStorage, hasCanvasReadFailure, hasCanvasSaveFailure } = await import('./canvasProjectDefaults');
    await canvasProjectStorage.getItem('beike_canvas_projects_store');
    expect(hasCanvasReadFailure()).toBe(true);
    expect(hasCanvasSaveFailure()).toBe(true);

    const { metaStore, projectStore } = setupMemoryIdb();
    projectStore.set('p1', structuredClone(p1));
    metaStore.set('beike_canvas_projects_store', { ids: ['p1'], revisions: { p1: 'rev-1' }, version: 0 });
    await canvasProjectStorage.getItem('beike_canvas_projects_store');

    expect(hasCanvasReadFailure()).toBe(false);
    expect(hasCanvasSaveFailure()).toBe(false);
    expect(events).toContain('canvas-save-complete');
  });

  it('retryCanvasProjectRead only calls rehydrate without invoking setItem', async () => {
    vi.doUnmock('./useCanvasStore');
    vi.resetModules();
    const rehydrate = vi.fn().mockResolvedValue(undefined);
    const setItem = vi.fn();
    vi.doMock('./canvasProjectDefaults', () => ({
      canvasProjectStorage: { getItem: vi.fn(), setItem, removeItem: vi.fn() },
      hasCanvasReadFailure: () => false,
      hasCanvasSaveFailure: () => false,
      canvasSaveError: () => undefined,
      isCanvasArchiveProject: () => false,
      loadBuiltInCanvasDemo: vi.fn(),
      normalizeCanvasProjects: (x: unknown[]) => x,
      stripArchive: (x: unknown) => x,
      visibleCanvasProjects: (x: unknown[]) => x,
      withBuiltInCanvasProjects: (x: unknown[]) => x,
      canvasProjectStorageDefaults: {},
      CANVAS_PROJECT_STORAGE_KEY: 'beike_canvas_projects_store',
    }));
    const storeMod = await import('./useCanvasStore');
    const origRehydrate = storeMod.useCanvasStore.persist.rehydrate;
    storeMod.useCanvasStore.persist.rehydrate = rehydrate;
    try {
      await storeMod.retryCanvasProjectRead();
      expect(rehydrate).toHaveBeenCalledTimes(1);
      expect(setItem).not.toHaveBeenCalled();
    } finally {
      storeMod.useCanvasStore.persist.rehydrate = origRehydrate;
      vi.doUnmock('./canvasProjectDefaults');
    }
  });

  it('persists and restores activeProjectId in IndexedDB meta even without project edits', async () => {
    vi.doUnmock('./canvasProjectDefaults');
    vi.resetModules();
    const { metaStore, projectStore } = setupMemoryIdb();
    stubDomStorage();

    const p1 = makeProject('p1', '项目1');
    const p2 = makeProject('p2', '项目2');
    projectStore.set('p1', structuredClone(p1));
    projectStore.set('p2', structuredClone(p2));
    metaStore.set('beike_canvas_projects_store', {
      ids: ['p1', 'p2'],
      activeProjectId: 'p1',
      revisions: { p1: 'rev-1', p2: 'rev-2' },
      version: 0,
    });

    const { canvasProjectStorage, finishCanvasHydration } = await import('./canvasProjectDefaults');
    const loaded = (await canvasProjectStorage.getItem('beike_canvas_projects_store'))!;
    expect(loaded.state.activeProjectId).toBe('p1');
    finishCanvasHydration(loaded.state.projects);

    // 仅切换 activeProjectId（项目内容未变化），也应写入 meta
    await canvasProjectStorage.setItem('beike_canvas_projects_store', {
      state: { projects: loaded.state.projects, activeProjectId: 'p2' },
      version: 0,
    });
    expect(metaStore.get('beike_canvas_projects_store')?.activeProjectId).toBe('p2');

    const reloaded = (await canvasProjectStorage.getItem('beike_canvas_projects_store'))!;
    expect(reloaded.state.activeProjectId).toBe('p2');
  });
});
