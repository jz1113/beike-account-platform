import { expect, it, vi } from 'vitest';
import JSZip from 'jszip';
import { buildCanvasArchive, completeCanvasArchive, readCanvasArchive } from './canvasArchive';
import { resolveStudioInputs } from './studioConnections';
import { pendingStudioStoryboards } from './studioStoryboard';
import { studioSceneToCanvasGraph, syncCanvasGraphToStudioScene } from "../model/studioSceneAdapter";
import type { CanvasProject } from "../model/types";

const project = (): CanvasProject => ({id:'source',title:'带素材的画布',nodes:[],createdAt:1,updatedAt:2,
  studioScene:{nodes:[{id:'input',type:'input-image',content:'local-asset://photo',assetId:'photo'},
    {id:'result',type:'gen-video',content:'/storage/current.mp4',videoUrl:'/storage/current.mp4',beikeTaskId:'active-task',isGenerating:true,
      settings:{activeGenerationVersionIndex:1,generationVersions:[
        {id:'old',content:'/storage/old.mp4',mediaType:'video'},
        {id:'new',content:'/storage/current.mp4',mediaType:'video',recipe:{prompt:'move',settings:{referenceImageUrl:'local-asset://photo'}}},
      ]}}],connections:[{id:'edge',from:'input',to:'result'}],groups:[],textBoxes:[{id:'note',text:'批注'}],strokes:[],view:{x:10,y:20,zoom:0.5}}});
const image = new Blob(['image bytes'],{type:'image/png'});
const video = (url:string) => new Blob([url],{type:'video/mp4'});

it('round-trips files and every generated version with independent archive entries and stable graph IDs', async () => {
  const original = project();
  const calls:string[]=[];
  const blob = await buildCanvasArchive(original,async id=>id==='photo'?image:undefined,async url=>{calls.push(url);return video(url);});
  const zip = await JSZip.loadAsync(await blob.arrayBuffer());
  const manifest = JSON.parse(await zip.file('manifest.json')!.async('string'));
  expect(new Set(Object.values(manifest.assets).map(item=>(item as {fileName:string}).fileName)).size).toBe(3);
  expect(calls.sort()).toEqual(['/storage/current.mp4','/storage/old.mp4']);
  const restored = await readCanvasArchive(blob);
  expect(restored.project.id).not.toBe('source');
  expect(restored.project.title).toBe(original.title);
  expect(restored.project.studioScene?.connections).toEqual(original.studioScene?.connections);
  expect(restored.project.studioScene?.view).toEqual(original.studioScene?.view);
  const node = restored.project.studioScene!.nodes[1];
  expect(node.isGenerating).toBe(false);
  expect(node.beikeTaskId).toBeUndefined();
  const settings = node.settings as {generationVersions:unknown[];activeGenerationVersionIndex:number};
  expect(settings.generationVersions).toHaveLength(2);
  expect(settings.activeGenerationVersionIndex).toBe(1);
  expect((await Promise.all(restored.assets.map(asset=>asset.blob.text()))).sort()).toEqual(['image bytes','/storage/current.mp4','/storage/old.mp4'].sort());
  expect(original.studioScene!.nodes[1].content).toBe('/storage/current.mp4');
});

it('fails export when a version cannot be fetched instead of producing a partial successful backup', async () => {
  await expect(buildCanvasArchive(project(),async()=>image,async url=>{if(url.includes('old'))throw new Error('视频下载失败');return video(url);})).rejects.toThrow('视频下载失败');
  await expect(buildCanvasArchive(project(),async()=>undefined,async url=>video(url))).rejects.toThrow('找不到');
});

it('rejects incomplete assets and dangling connections before a restored project can be published', async () => {
  const blob = await buildCanvasArchive(project(),async()=>image,async url=>video(url));
  const zip = await JSZip.loadAsync(await blob.arrayBuffer());
  zip.remove('assets/0.bin');
  await expect(readCanvasArchive(await zip.generateAsync({type:'blob'}))).rejects.toThrow('素材缺失');
  const invalid=project(); invalid.studioScene!.connections[0].to='missing';
  await expect(readCanvasArchive(new Blob([JSON.stringify(invalid)]))).rejects.toThrow('不存在的节点');
});

it('supports an existing native workflow JSON and refuses temporary blob URLs that cannot survive refresh', async () => {
  const native={projectName:'旧工作流',nodes:[{id:'a',type:'text-node',content:'提示词'}],connections:[],groups:[],canvasTextBoxes:[],canvasDoodleStrokes:[]};
  expect((await readCanvasArchive(new Blob([JSON.stringify(native)]))).project.title).toBe('旧工作流');
  native.nodes[0].type='input-image';native.nodes[0].content='blob:expired';
  await expect(readCanvasArchive(new Blob([JSON.stringify(native)]))).rejects.toThrow('临时素材');
});

it('restores a Studio backup when its obsolete editor projection points to an expired blob', async () => {
  const source = project();
  source.studioScene!.nodes = [{ id: 'input', type: 'input-image', content: '/storage/photo.png' }];
  source.studioScene!.connections = [];
  source.nodes = [{ id: 'input', type: 'image', imageUrl: 'blob:old-editor-preview', x: 0, y: 0, width: 200, height: 160, createdAt: 1 }];
  const restored = await readCanvasArchive(new Blob([JSON.stringify(source)]));
  expect(restored.project.studioScene!.nodes[0].content).toBe('/storage/photo.png');
  expect(restored.project.nodes).toEqual([]);
});

it('preserves the current storyboard identity when its source video is archived locally', async () => {
  const source = project();
  const url = '/storage/source.mp4';
  const pageSettings = { beikeStoryboardSourceId: 'source-video', beikeStoryboardSourceKey: url };
  source.studioScene!.nodes = [
    { id: 'source-video', type: 'video-input', content: url },
    { id: 'current-page', type: 'input-image', content: '/storage/current-page.png', settings: pageSettings },
    { id: 'stale-page', type: 'input-image', content: '/storage/stale-page.png', settings: {
      ...pageSettings, beikeStoryboardSourceKey: '/storage/old-source.mp4',
    } },
    { id: 'result', type: 'gen-video' },
  ];
  source.studioScene!.connections = [{ id: 'page-link', from: 'current-page', to: 'result' }];
  const fetchMedia = async (address: string) => address.endsWith('.mp4') ? video(address) : image;
  const original = source.studioScene!;
  const zip = await readCanvasArchive(await buildCanvasArchive(source, async () => undefined, fetchMedia));
  const json = await completeCanvasArchive(await readCanvasArchive(new Blob([JSON.stringify(source)])), fetchMedia);
  for (const archive of [zip, json]) {
    const restored = archive.project.studioScene!;
    expect(resolveStudioInputs(restored, 'result').refs).toMatchObject([{ nodeId: 'current-page', url: expect.stringMatching(/^local-asset:\/\//) }]);
    expect(restored.nodes[2].settings).toMatchObject({ beikeStoryboardSourceKey: '/storage/old-source.mp4' });
    expect(restored.nodes[0].content).toBe(`local-asset://${restored.nodes[0]._contentAssetId}`);
  }
  expect(original.nodes[1].settings).toEqual(pageSettings);
});

async function oldStoryboardZip(sourceKey: string, originalFile?: Blob, duplicate?: { page: number; separateTarget?: boolean; differentImage?: boolean }) {
  const source = project();
  source.studioScene!.nodes = [
    { id: 'clip-source', type: 'video-input', content: 'local-asset://archive-video' },
    { id: 'sheet', type: 'input-image', content: 'local-asset://sheet-file', settings: {
      beikeStoryboardSourceId: 'clip-source', beikeStoryboardSourceKey: sourceKey,
      beikeStoryboardFacesMasked: true, beikeStoryboardActive: true,
      beikeStoryboardPageIndex: 0, beikeStoryboardFrameCount: 16, beikeStoryboardInterval: 0.5,
    } },
    { id: 'retired-sheet', type: 'input-image', content: 'local-asset://sheet-file', settings: {
      beikeStoryboardSourceId: 'clip-source', beikeStoryboardSourceKey: sourceKey,
      beikeStoryboardFacesMasked: true, beikeStoryboardActive: false,
    } },
    { id: 'clip-video', type: 'gen-video', settings: { beikeVideoWorkflow: 'depth-copy' } },
    { id: 'result', type: 'gen-video' },
  ];
  source.studioScene!.connections = [{ id: 'sheet-link', from: 'sheet', to: 'result' }];
  if (duplicate) {
    source.studioScene!.nodes.push({ id: 'mixed-sheet', type: 'input-image', content: duplicate.differentImage ? 'local-asset://different-sheet' : 'local-asset://sheet-file', settings: {
      beikeStoryboardSourceId: 'clip-source', beikeStoryboardSourceKey: 'asset:missing-original',
      beikeStoryboardFacesMasked: true, beikeStoryboardActive: true,
      beikeStoryboardPageIndex: duplicate.page, beikeStoryboardFrameCount: 16, beikeStoryboardInterval: 0.5,
    } });
    source.studioScene!.connections.push({ id: 'mixed-link', from: 'mixed-sheet', to: duplicate.separateTarget ? 'clip-video' : 'result' });
  }
  const assets = new Map([['archive-video', video('same video')], ['sheet-file', image]]);
  if (duplicate?.differentImage) assets.set('different-sheet', new Blob(['other image'], { type: 'image/png' }));
  if (originalFile) assets.set('old-video', originalFile);
  const zip = new JSZip();
  zip.file('project.json', JSON.stringify(source));
  const manifest = Object.fromEntries(await Promise.all([...assets].map(async ([id, blob]) => {
    const fileName = `assets/${id}.bin`;
    zip.file(fileName, await blob.arrayBuffer());
    return [id, { fileName, mimeType: blob.type, size: blob.size }];
  })));
  zip.file('manifest.json', JSON.stringify({ format: 'beike-canvas', version: 1, assets: manifest }));
  return zip.generateAsync({ type: 'blob' });
}

it.each(['data:video/mp4;base64,c2FtZSB2aWRlbw==', 'asset:old-video', 'local-asset://old-video'])(
  'keeps an old ZIP storyboard when the earlier source and packed video have identical bytes (%s)', async key => {
    const restored = await readCanvasArchive(await oldStoryboardZip(key, video('same video')));
    const scene = restored.project.studioScene!;
    expect(pendingStudioStoryboards(scene, new Map())).toEqual([]);
    expect(resolveStudioInputs(scene, 'result').refs).toMatchObject([{ nodeId: 'sheet', url: 'local-asset://sheet-file' }]);
    expect(scene.nodes[2].settings).toMatchObject({ beikeStoryboardActive: false, beikeStoryboardSourceKey: key });
    expect(scene.connections).toEqual([{ id: 'sheet-link', from: 'sheet', to: 'result' }]);
  },
);

it('leaves a storyboard unbound when an old ZIP contains a different video of the same size', async () => {
  const { project: restored } = await readCanvasArchive(await oldStoryboardZip('asset:old-video', video('else video')));
  const scene = restored.studioScene!;
  expect(scene.nodes[1].settings).toMatchObject({ beikeStoryboardSourceKey: 'asset:old-video' });
  expect(() => resolveStudioInputs(scene, 'result')).toThrow('原视频已更换');
});

it('keeps the verified copy of a storyboard page and retires its unverified duplicate', async () => {
  const { project: restored } = await readCanvasArchive(await oldStoryboardZip('asset:old-video', video('same video'), { page: 0 }));
  const scene = restored.studioScene!;
  expect(pendingStudioStoryboards(scene, new Map())).toEqual([]);
  expect(resolveStudioInputs(scene, 'result').refs.map(ref => ref.nodeId)).toEqual(['sheet']);
  expect(scene.nodes.find(node => node.id === 'mixed-sheet')?.settings).toMatchObject({
    beikeStoryboardActive: false, beikeStoryboardSourceKey: 'asset:missing-original',
  });
  expect(scene.nodes.find(node => node.id === 'mixed-sheet')?.content).toBe('local-asset://sheet-file');
});

it.each([{ page: 1 }, { page: 0, separateTarget: true }, { page: 0, differentImage: true }])('keeps an unverified page with unique frames, artwork or wiring: %j', async duplicate => {
  const { project: restored } = await readCanvasArchive(await oldStoryboardZip('asset:old-video', video('same video'), duplicate));
  const scene = restored.studioScene!;
  expect(pendingStudioStoryboards(scene, new Map())).toEqual(['clip-source']);
  expect(scene.nodes.find(node => node.id === 'mixed-sheet')?.settings).toMatchObject({ beikeStoryboardActive: true });
  expect(() => resolveStudioInputs(scene, duplicate.separateTarget ? 'clip-video' : 'result')).toThrow('原视频已更换');
});

it('stops using a recovered storyboard when the video is replaced in the editor', async () => {
  const { project: restored } = await readCanvasArchive(await oldStoryboardZip('asset:old-video', video('same video')));
  const graph = studioSceneToCanvasGraph(restored.studioScene!);
  graph.nodes = graph.nodes.map(node => node.id === 'clip-source' ? { ...node, videoUrl: '/storage/replacement.mp4' } : node);
  const changed = syncCanvasGraphToStudioScene({ ...restored, ...graph });
  expect(pendingStudioStoryboards(changed, new Map())).toEqual(['clip-source']);
  expect(() => resolveStudioInputs(changed, 'result')).toThrow('原视频已更换');
});

it('checks original videos from this workspace and skips external or missing addresses', async () => {
  vi.stubGlobal('location', { origin: 'https://beike.example' });
  const fetchOriginal = vi.fn(async (url: string) => url.endsWith('/missing.mp4')
    ? new Response(null, { status: 404 }) : new Response(video('same video')));
  vi.stubGlobal('fetch', fetchOriginal);
  try {
    for (const key of ['/storage/source.mp4', 'https://beike.example/storage/source.mp4']) {
      const { project: restored } = await readCanvasArchive(await oldStoryboardZip(key));
      expect(pendingStudioStoryboards(restored.studioScene!, new Map())).toEqual([]);
    }
    for (const key of ['https://external.example/storage/source.mp4', '/api/system/config', '/storage/missing.mp4']) {
      const { project: restored } = await readCanvasArchive(await oldStoryboardZip(key));
      expect(restored.studioScene!.nodes[1].settings).toMatchObject({ beikeStoryboardSourceKey: key });
    }
    expect(fetchOriginal.mock.calls.map(([url]) => url)).toEqual([
      'https://beike.example/storage/source.mp4', 'https://beike.example/storage/source.mp4', 'https://beike.example/storage/missing.mp4',
    ]);
  } finally { vi.unstubAllGlobals(); }
});

it('keeps URL text in prompt nodes and does not fetch it as media', async () => {
  const source=project();source.studioScene!.nodes.push({id:'url-text',type:'text-node',content:'https://example.test/product'});
  const calls:string[]=[];
  const blob=await buildCanvasArchive(source,async()=>image,async url=>{calls.push(url);return video(url);});
  expect(calls).not.toContain('https://example.test/product');
  expect((await readCanvasArchive(blob)).project.studioScene!.nodes.find(node=>node.id==='url-text')?.content).toBe('https://example.test/product');
});

it('materializes external media in older JSON before recovery succeeds, without changing a failed input', async () => {
  const original={project:project(),assets:[{id:'photo',blob:image}]};
  await expect(completeCanvasArchive(original,async()=>{throw new Error('远端不可读');})).rejects.toThrow('远端不可读');
  expect(original.project.studioScene!.nodes[1].content).toBe('/storage/current.mp4');
  const completed=await completeCanvasArchive(original,async url=>video(url));
  expect(completed.assets).toHaveLength(3);
  expect(completed.project.studioScene!.nodes[1].content).toMatch(/^local-asset:\/\//);
});

it('restores native ZIP cache-only content as durable references before the first render', async()=>{
  const zip=new JSZip();
  zip.file('project.json',JSON.stringify({projectName:'旧 ZIP',nodes:[{id:'photo',type:'input-image',content:'',settings:{_assetId:'file'}}],connections:[]}));
  zip.file('manifest.json',JSON.stringify({assets:{file:{fileName:'images/photo.png',mimeType:'image/png',size:image.size}}}));
  zip.file('images/photo.png',await image.arrayBuffer());
  const restored=await readCanvasArchive(await zip.generateAsync({type:'blob'}));
  expect(restored.project.studioScene!.nodes[0].content).toBe('local-asset://file');
  expect(restored.assets[0].blob.size).toBe(image.size);
});

it('exports and restores cached preview selections and their independent poster from an older project', async () => {
  const source = project();
  source.studioScene!.nodes = [{ id: 'preview', type: 'preview', previewType: 'video',
    selectedPreviewVideo: 'blob:expired-video', _selectedVideoAssetId: 'preview-video',
    selectedPreviewImage: 'blob:expired-image', _selectedImageAssetId: 'preview-image',
    videoPosterUrl: 'blob:expired-poster', _thumbnailAssetId: 'poster',
  }];
  source.studioScene!.connections = [];
  const files = new Map([['preview-video', video('preview video')], ['preview-image', image],
    ['poster', new Blob(['poster bytes'], { type: 'image/png' })]]);
  const noRemote = async () => { throw new Error('素材已保存在本机'); };
  const generated = await buildCanvasArchive(source, async id => files.get(id), noRemote);
  const generatedZip = await JSZip.loadAsync(await generated.arrayBuffer());
  // Older exporters left the preview's page-scoped URLs in project.json.
  generatedZip.file('project.json', JSON.stringify(source));
  const restored = await readCanvasArchive(await generatedZip.generateAsync({ type: 'blob' }));
  expect(restored.project.studioScene!.nodes[0]).toMatchObject({
    selectedPreviewVideo: 'local-asset://preview-video', selectedPreviewImage: 'local-asset://preview-image',
    videoPosterUrl: 'local-asset://poster',
  });
  expect(restored.assets.map(asset => asset.id)).toHaveLength(3);
});

const nativeProject = (): CanvasProject => ({id:'native',title:'旧画布',createdAt:1,updatedAt:2,
  viewport:{x:-123,y:456,zoom:1.4},nodes:[
    {id:'input',type:'image',imageUrl:'/storage/photo.png',x:1,y:2,width:300,height:200,createdAt:1,layerLocked:true,groupId:'group-a'},
    {id:'result',type:'drawing',generationKind:'video',videoUrl:'/storage/current.mp4',audioUrl:'/storage/sound.wav',x:400,y:2,width:300,height:200,createdAt:1,
      taskId:'old-task',status:'generating',referenceNodeIds:['input'],drawing:{model:'model',quality:'high',aspect:'3:4',count:1,references:['/storage/reference.png']},
      runs:[{id:'old',videoUrl:'/storage/old.mp4',status:'success',createdAt:1}],activeRunIndex:0},
    {id:'note',type:'note',content:'https://example.test/a-text-only-link',x:1,y:400,width:300,height:100,createdAt:1},
  ],edges:[{id:'edge',sourceNodeId:'input',targetNodeId:'result'}]});
const nativeMedia = async (url:string) => url.endsWith('.png')?image:url.endsWith('.wav')?new Blob(['sound'],{type:'audio/wav'}):video(url);

it('round-trips a complete native canvas including viewport, references, audio and every saved run', async()=>{
  const source=nativeProject(),original=structuredClone(source),calls:string[]=[];
  const blob=await buildCanvasArchive(source,async()=>undefined,async url=>{calls.push(url);return nativeMedia(url);});
  expect(calls.sort()).toEqual(['/storage/photo.png','/storage/current.mp4','/storage/sound.wav','/storage/reference.png','/storage/old.mp4'].sort());
  const restored=await readCanvasArchive(blob);
  expect(restored.project.studioScene).toBeUndefined();
  expect(restored.project.id).not.toBe(source.id);
  expect(restored.project.viewport).toEqual(source.viewport);
  expect(restored.project.edges).toEqual(source.edges);
  expect(restored.project.nodes[0]).toMatchObject({groupId:'group-a',layerLocked:true});
  expect(restored.project.nodes[1]).toMatchObject({referenceNodeIds:['input'],drawing:{model:'model',quality:'high'},activeRunIndex:0,status:'success'});
  expect(restored.project.nodes[1].taskId).toBeUndefined();
  expect(restored.assets).toHaveLength(5);
  expect(source).toEqual(original);
});

it('materializes native archive media as durable inline URLs usable by the native editor after refresh', async()=>{
  const packed=await readCanvasArchive(await buildCanvasArchive(nativeProject(),async()=>undefined,nativeMedia));
  const completed=await completeCanvasArchive(packed,async()=>{throw new Error('ZIP must be self-contained');});
  expect(completed.project.nodes[0].imageUrl).toMatch(/^data:image\/png;base64,/);
  expect(completed.project.nodes[1].videoUrl).toMatch(/^data:video\/mp4;base64,/);
  expect(completed.project.nodes[1].audioUrl).toMatch(/^data:audio\/wav;base64,/);
  expect(completed.project.nodes[1].drawing?.references[0]).toMatch(/^data:image\//);
  expect(completed.project.nodes[1].runs?.[0].videoUrl).toMatch(/^data:video\//);
  expect(completed.project.nodes[2].content).toBe(nativeProject().nodes[2].content);
  expect(completed.assets).toEqual([]);
});

it('accepts native JSON without a historical viewport and rejects broken native graph/geometry before publication', async()=>{
  const source=nativeProject();delete source.viewport;
  expect((await readCanvasArchive(new Blob([JSON.stringify(source)]))).project.viewport).toBeUndefined();
  const invalid=nativeProject();invalid.edges![0].targetNodeId='missing';
  await expect(readCanvasArchive(new Blob([JSON.stringify(invalid)]))).rejects.toThrow('不存在的节点');
  const bad=nativeProject();bad.nodes[0].width=-1;
  await expect(readCanvasArchive(new Blob([JSON.stringify(bad)]))).rejects.toThrow('节点');
});

it('refuses a native backup when only a drawing reference or historical result is unavailable', async()=>{
  for(const missing of ['/storage/reference.png','/storage/old.mp4']){
    await expect(buildCanvasArchive(nativeProject(),async()=>undefined,async url=>{
      if(url===missing)throw new Error('素材缺失');return nativeMedia(url);
    })).rejects.toThrow('素材缺失');
  }
});


it('keeps empty native archives in the native editor with a default viewport', async()=>{
  const source=nativeProject();source.nodes=[];source.edges=[];delete source.viewport;
  const restored=await readCanvasArchive(new Blob([JSON.stringify(source)]));
  expect(restored.project.studioScene).toBeUndefined();
  expect(restored.project.viewport).toEqual({x:0,y:0,zoom:1});
});

it('rejects native ZIPs with missing media and invalid references without mutating their source', async()=>{
  const source=nativeProject(),original=structuredClone(source);
  const zip=await JSZip.loadAsync(await (await buildCanvasArchive(source,async()=>undefined,nativeMedia)).arrayBuffer());
  zip.remove('assets/0.bin');
  await expect(readCanvasArchive(await zip.generateAsync({type:'blob'}))).rejects.toThrow('素材缺失');
  const duplicate=nativeProject();duplicate.nodes[1].id=duplicate.nodes[0].id;
  await expect(readCanvasArchive(new Blob([JSON.stringify(duplicate)]))).rejects.toThrow('重复');
  const dangling=nativeProject();dangling.nodes[1].referenceNodeIds=['missing'];
  await expect(readCanvasArchive(new Blob([JSON.stringify(dangling)]))).rejects.toThrow('不存在的节点');
  expect(source).toEqual(original);
});

it('encodes native media across base64 chunk boundaries without losing any bytes', async()=>{
  const bytes=Uint8Array.from({length:70001},(_,index)=>index%256);
  const source=nativeProject();source.nodes=[source.nodes[0]];source.edges=[];
  const packed=await readCanvasArchive(await buildCanvasArchive(source,async()=>undefined,async()=>new Blob([bytes],{type:'image/png'})));
  const complete=await completeCanvasArchive(packed,async()=>{throw new Error('unexpected download');});
  const response=await fetch(complete.project.nodes[0].imageUrl!);
  expect(new Uint8Array(await response.arrayBuffer())).toEqual(bytes);
});

it('preserves archived business scenes when restoring native commerce projects',async()=>{
 const original=project();
 original.nativeCommerce={kind:'poster',version:1,legacyScene:{nodes:[{id:'legacy-note',type:'text-node',content:'保留旧稿'}],connections:[],groups:[],textBoxes:[],strokes:[],view:{x:0,y:0,zoom:1}}};
 const archive=await buildCanvasArchive(original,async()=>image,async url=>video(url));
 const restored=await readCanvasArchive(archive);
 expect(restored.project.nativeCommerce?.legacyScene?.nodes[0].content).toBe('保留旧稿');
});
