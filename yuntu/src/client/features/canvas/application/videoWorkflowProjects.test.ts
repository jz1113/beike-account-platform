import { describe, expect, it } from 'vitest';
import { compilerSettings } from "../model/studioConnections";
import { omniCopyPreparationInputs, resolveStudioInputs, wardrobeReferenceKey } from "./studioConnections";
import { assertStudioReferenceNumbers, assertStudioTextReferences } from "../model/studioGeneration";
import { studioStoryboardNode } from "./studioStoryboard";
import { wireStudioStoryboards } from "../model/studioStoryboardWiring";
import { buildVideoWorkflowProject, createVideoWorkflowProject, restoreVideoWorkflowPrompts, upgradeVideoReferencePreparation, upgradeVideoWorkflowNodes, upgradeVideoWorkflowProject } from "../model/videoWorkflowProjects";
import { studioSceneToCanvasGraph } from '../model/studioSceneAdapter';
import { normalizeCanvasProjects } from '../store/canvasProjectDefaults';

describe('复刻节点工作流',()=>{
  it('保存空白W3模板，四项素材分工固定，默认H3、768P、15秒、静音',()=>{
    const p=createVideoWorkflowProject('w3-copy','template',1),s=p.studioScene!;
    expect(p.title).toBe('W3复刻模板');
    expect(s.nodes.filter(n=>n.type==='input-image').map(n=>n.id)).toEqual(['source','product','person','background'].map(k=>`template-${k}`));
    const video=s.nodes.find(n=>n.id==='template-video')!;
    expect(video.settings).toMatchObject({model:'MiniMax-H3',resolution:'768P',duration:'15s',beikeVideoMode:'first_frame',beikeVideoAudio:false,beikeOptimizePrompt:false});
    expect(s.connections.filter(e=>e.to===video.id).map(e=>e.from)).toEqual(['template-keyframe','template-analysis']);
    expect(s.connections.filter(e=>e.to==='template-keyframe').map(e=>e.from)).toEqual(['product','person','brief','analysis','background'].map(k=>`template-${k}`));
    expect(s.connections.filter(e=>e.from==='template-source').map(e=>e.to)).toEqual(['template-analysis','template-frames']);
    expect(s.nodes.some(n=>(n.settings as Record<string,unknown>)?.beikeOperation==='compose-original')).toBe(false);
    expect(s.nodes.find(n=>n.id==='template-analysis')?.settings).toMatchObject({beikeTextImageCount:3});
    expect(s.nodes.every(n=>!n.content&&!n.imageUrl&&!n.videoUrl&&!n.beikeTaskId&&!n.beikeLastTaskId)).toBe(true);
    const other=createVideoWorkflowProject('w3-copy','other',2);
    s.nodes.find(n=>n.id==='template-source')!.content='/storage/one.mp4';
    expect(other.studioScene!.nodes.every(n=>!n.content)).toBe(true);
  });
  it('W3 生成只接收已分析脚本和图片，不提交原片，按选中片段设置时长',()=>{
    const scene=createVideoWorkflowProject('w3-copy','test',1).studioScene!;
    const video=scene.nodes.find(n=>n.id==='test-video')!;
    expect(video.settings).toMatchObject({beikeVideoWorkflow:'w3-copy',resolution:'768P',model:'MiniMax-H3'});
    expect(scene.connections.some(e=>e.from==='test-source'&&e.to==='test-video')).toBe(false);
    const analysis=scene.nodes.find(n=>n.id==='test-analysis')!;
    const frame=scene.nodes.find(n=>n.id==='test-keyframe')!;
    frame.content='/storage/keyframe.png';
    expect(()=>resolveStudioInputs(scene,video.id)).toThrow('分镜');
    analysis.settings={...analysis.settings as object,text:'原片观察报告，不应提交。\n【全片一致性】人物和服装由关键帧确定；自然日光；【声音模式：静音】。【全片一致性结束】\n【视频片段 01｜时长 8 秒】0–3秒抬手，3–8秒转身停稳。【视频片段结束】\n【视频片段 02｜时长 6 秒】0–6秒向镜头走两步。【视频片段结束】'};
    const result=resolveStudioInputs(scene,video.id);
    expect(result.refs.map(ref=>ref.type)).toEqual(['image']);
    expect(result).toMatchObject({duration:8,audio:false});
    expect(result.prompt).toContain('抬手');
    expect(result.prompt).not.toContain('不应提交');
    expect(result.prompt).not.toContain('走两步');
    video.prompt=String(video.prompt).replace('【使用片段：01】','【使用片段：02】');
    expect(resolveStudioInputs(scene,video.id)).toMatchObject({duration:6,prompt:expect.stringContaining('走两步')});
    scene.connections.push({id:'accidental-video',from:'test-source',to:video.id});
    scene.nodes.find(n=>n.id==='test-source')!.content='/storage/source.mp4';
    expect(()=>resolveStudioInputs(scene,video.id)).toThrow('不接收视频');
  });
  it('升级已交付 W3 项目但保留素材、生成结果、用户要求和布局，重复打开不再次修改',()=>{
    const id='canvas-proj-827c82ad-c7bc-4b5e-a8ef-d6c29022096d';
    const project=createVideoWorkflowProject('w3-copy',id,1),scene=project.studioScene!;
    const video=scene.nodes.find(n=>n.id===`${id}-video`)!;
    video.content='/storage/previous-result.mp4';video.x=999;
    video.settings={model:'wan3.0-video',resolution:'720P',duration:'5s'};
    scene.nodes.find(n=>n.id===`${id}-brief`)!.settings={text:'无，不要声音'};
    scene.connections.push({id:'old-video-input',from:`${id}-source`,to:video.id});
    scene.connections=scene.connections.filter(edge=>edge.to!==`${id}-analysis`).map(edge=>edge.to===`${id}-save`||edge.to===`${id}-preview`?{...edge,from:`${id}-compose`}:edge);
    const next=upgradeVideoWorkflowProject(project),updated=next.studioScene!;
    expect(updated.nodes.find(n=>n.id===video.id)).toMatchObject({content:video.content,x:999,settings:{beikeVideoWorkflow:'w3-copy',resolution:'768P'}});
    expect(updated.nodes.find(n=>n.id===`${id}-brief`)!.settings).toEqual({text:'无，不要声音'});
    expect(updated.connections.some(e=>e.from===`${id}-source`&&e.to===video.id)).toBe(false);
    expect(updated.connections.filter(e=>e.to===`${id}-save`||e.to===`${id}-preview`).every(e=>e.from===video.id)).toBe(true);
    expect(updated.connections.filter(e=>e.to===`${id}-analysis`).map(e=>e.from)).toEqual(['source','product','person','brief','background'].map(key=>`${id}-${key}`));
    expect(updated.view).toBe(scene.view);
    expect(upgradeVideoWorkflowProject(next)).toBe(next);
  });
  for(const kind of ['depth-copy','w3-copy'] as const) it(`${kind} 的素材连接和处理依赖有效`,()=>{
    const p=createVideoWorkflowProject(kind,'test',1);const s=p.studioScene!;
    const ids=new Set(s.nodes.map(n=>n.id));
    for(const edge of s.connections) expect(ids.has(edge.from)&&ids.has(edge.to)).toBe(true);
    const uploads=s.nodes.filter(n=>n.type==='input-image').map(n=>[n.id,(n.settings as {mediaType?:string}).mediaType]);
    expect(uploads).toEqual([
      ['test-source','video'],['test-product','image'],['test-person','image'],
      ...(kind==='w3-copy'?[['test-background','image']]:[]),
    ]);
    if(kind==='depth-copy') {
      expect(s.nodes.find(n=>n.id==='test-analysis')?.settings).toMatchObject({beikeStoryboardSceneSourceId:'test-source'});
      expect(s.connections.filter(e=>e.to==='test-wardrobe').map(e=>e.from)).toEqual(['test-product','test-person']);
    }
    expect(s.nodes.some(n=>n.type==='gen-image')).toBe(true);
    expect(s.nodes.some(n=>n.type==='gen-video')).toBe(true);
    for (const from of ['source','product','person','brief']) expect(s.connections.some(e=>e.from===`test-${from}`&&e.to==='test-analysis')).toBe(true);
    expect(s.connections.some(e=>e.from==='test-analysis'&&e.to===(kind==='depth-copy'?'test-video':'test-keyframe'))).toBe(true);
    const analysis=s.nodes.find(n=>n.id==='test-analysis')!;
    expect((analysis.settings as {textNodeDraftPrompt?:string}).textNodeDraftPrompt).toBe(analysis.prompt);
    expect(s.connections.some(e=>e.to==='test-save'&&e.from==='test-video')).toBe(true);
    expect(s.connections.some(e=>e.to==='test-timeline')).toBe(false);
    for(const n of s.nodes) for(const required of (n.settings as {beikeRequiredInputs?:string[]}).beikeRequiredInputs||[]) expect(ids.has(required)).toBe(true);
    expect(s.nodes.every(n=>!n.isGenerating&&!n.beikeTaskId)).toBe(true);
  });
  it('仅升级交付的旧文字项目，重复读取不恢复旧说明',()=>{
    const id='canvas-proj-4d8c2240-3ae8-4a81-bfda-bf73851516f6';
    const old=createVideoWorkflowProject('depth-copy',id,1);
    old.studioScene!.nodes=[{id:`${id}-step-0`,type:'text-node',content:'用户备注',settings:{text:'用户备注'}}];
    const next=upgradeVideoWorkflowProject(old);
    expect(next.studioScene!.nodes.map(n=>n.id)).toEqual(createVideoWorkflowProject('depth-copy',id,1).studioScene!.nodes.map(n=>n.id));
    expect(next.studioScene!.nodes.some(n=>n.id===`${id}-step-0`)).toBe(false);
    expect(upgradeVideoWorkflowProject(next)).toBe(next);
    const cleared={...old,studioScene:{...old.studioScene!,nodes:[]}};
    expect(upgradeVideoWorkflowProject(cleared)).toBe(cleared);
    expect(upgradeVideoWorkflowProject({...old,id:'other'}).studioScene).toBe(old.studioScene);
  });
  for(const [id,kind] of [
    ['canvas-proj-4d8c2240-3ae8-4a81-bfda-bf73851516f6','depth-copy'],
    ['canvas-proj-827c82ad-c7bc-4b5e-a8ef-d6c29022096d','w3-copy'],
  ] as const) it(`${kind} 清理旧说明及关联连线，保留当前流程、用户备注和布局`,()=>{
    const project=createVideoWorkflowProject(kind,id,1), scene=project.studioScene!;
    const working=[...scene.nodes];
    scene.nodes.push(...Array.from({length:8},(_,i)=>({id:`${id}-step-${i}`,type:'text-node',nodeName:'原说明'})));
    const note={id:'user-note',type:'text-node',nodeName:'原说明 · 我的备注',content:'保留'};
    scene.nodes.push(note);
    scene.connections.push({id:'old-edge',from:`${id}-step-0`,to:`${id}-analysis`});
    const next=upgradeVideoWorkflowProject(project);
    expect(next.studioScene!.nodes).toEqual([...working,note]);
    expect(next.studioScene!.connections.some(e=>e.id==='old-edge')).toBe(false);
    expect(next.studioScene!.connections).toHaveLength(scene.connections.length-1);
    expect(next.studioScene!.view).toBe(scene.view);
    expect(upgradeVideoWorkflowProject(next)).toBe(next);
  });
});

it('旧深度复刻项目改用遮脸分镜，保留已上传背景、生成结果和自定义要求',()=>{
 const project=buildVideoWorkflowProject('depth-copy','existing',1),scene=project.studioScene!;
 const background=scene.nodes.find(n=>n.id==='existing-background')!;
 background.content='/storage/old-background.png';
 const frame=scene.nodes.find(n=>n.id==='existing-keyframe')!;
 frame.prompt='保留红色鞋子';frame.content='/storage/retained.png';
 const upgraded=upgradeVideoWorkflowProject(project),next=upgraded.studioScene!;
 expect(next.nodes.find(n=>n.id===background.id)).toMatchObject({content:background.content});
 expect(next.nodes.find(n=>n.id===frame.id)).toMatchObject({content:frame.content,prompt:expect.stringContaining('保留红色鞋子')});
 expect(next.nodes.find(n=>n.id===frame.id)?.settings).toMatchObject({beikeStoryboardSceneSourceId:'existing-source'});
 expect(next.connections.some(e=>e.from===background.id)).toBe(false);
 expect(upgradeVideoWorkflowProject(upgraded)).toBe(upgraded);
});

it('为已保存的新版电商视频画布更新05和06提示词一次，保留草稿与旧产出',()=>{
 const project=buildVideoWorkflowProject('depth-copy','saved-storyboard',1),scene=project.studioScene!;
 const node=(key:string)=>scene.nodes.find(n=>n.id==='saved-storyboard-'+key)!;
 const video=node('video'),analysis=node('analysis'),frame=node('keyframe');
 delete compilerSettings(video).beikeStoryboardPromptVersion;
 analysis.settings={...compilerSettings(analysis),textNodeDraftPrompt:'保留旧创作要求',textNodeDisplayText:'旧分析结果'};
 frame.nodeName='我已命名的绘图节点';
 frame.prompt='保留已确认的场景要求';
 frame.content='/storage/old-portrait.jpg';
 video.content='/storage/old-video.mp4';
 const updated=upgradeVideoWorkflowProject(project),updatedNodes=updated.studioScene!.nodes;
 const nextAnalysis=updatedNodes.find(n=>n.id===analysis.id)!;
 expect(nextAnalysis.prompt).toContain('保留旧创作要求');
 expect(nextAnalysis.prompt).toContain('【逐段表情与视线】');
 expect(nextAnalysis.settings).toMatchObject({textNodeDraftPrompt:nextAnalysis.prompt,textNodeDisplayText:'旧分析结果'});
 const nextFrame=updatedNodes.find(n=>n.id===frame.id)!;
 expect(nextFrame.prompt).toContain('保留已确认的场景要求');
 expect(nextFrame.prompt).toContain('【真人实拍质感】');
 expect(nextFrame.nodeName).toBe(frame.nodeName);
 expect(compilerSettings(nextFrame).beikeArchivedOpeningReference).toBe(true);
 expect(updated.studioScene!.connections.some(edge=>edge.from===frame.id&&edge.to===video.id)).toBe(false);
 expect(nextFrame.content).toBe(frame.content);
 expect(updatedNodes.find(n=>n.id===video.id)?.content).toBe(video.content);
 expect(upgradeVideoWorkflowProject(updated)).toBe(updated);
});

it('uses original references without additional image generation and keeps free original materials available to official video compilation',()=>{
 const project=buildVideoWorkflowProject('depth-copy','prep',1),scene=project.studioScene!;
 const preparations=scene.nodes.filter(n=>compilerSettings(n).beikeReferencePreparationRole);
 expect(preparations).toHaveLength(0);
 expect(scene.connections.filter(e=>e.to==='prep-keyframe'&&e.from.includes('-reference-'))).toHaveLength(0);
 expect(scene.connections.filter(e=>e.to==='prep-prompt').map(e=>e.from).sort()).toEqual(['prep-analysis','prep-background','prep-keyframe','prep-person','prep-product']);
 expect(scene.nodes.find(n=>n.id==='prep-person')).toBeDefined();
 expect(upgradeVideoReferencePreparation(project)).toBe(project);
});
it('upgrades an existing canvas without losing user instructions, media or completed versions',()=>{
 const project=buildVideoWorkflowProject('depth-copy','saved-prep',1),scene=project.studioScene!;
 const frame=scene.nodes.find(n=>n.id==='saved-prep-keyframe')!;
 frame.content='/storage/retained.png';frame.beikePromptOptimization={submitted:'原稿'};
 const compiler=scene.nodes.find(n=>n.id==='saved-prep-prompt')!;
 compiler.settings={...compilerSettings(compiler),text:'已保存确认稿'};
 const updated=restoreVideoWorkflowPrompts(project);
 expect(updated.studioScene!.nodes.find(n=>n.id===frame.id)).toMatchObject({content:'/storage/retained.png',beikePromptOptimization:{submitted:'原稿'}});
 expect(updated.studioScene!.nodes.find(n=>n.id===compiler.id)?.settings).toMatchObject({text:'已保存确认稿'});
});
it('keeps identity preparation separate from product and action instructions',()=>{
 const script='【全片一致性】同一人物【全片一致性结束】\n【身份参考要求】黑发刘海【身份参考要求结束】\n【服装参考要求】灰色开衫【服装参考要求结束】\n【本地时间轴】0-15秒下蹲';
 const result=omniCopyPreparationInputs([script],'只提取身份','identity');
 expect(result.prompt).toContain('黑发刘海');
 expect(result.prompt).not.toContain('灰色开衫');expect(result.prompt).not.toContain('下蹲');
});

it('reuses completed legacy references without deleting their media or requesting new preparation',()=>{
 const project=buildVideoWorkflowProject('depth-copy','legacy',1),scene=project.studioScene!;
 const frame=scene.nodes.find(n=>n.id==='legacy-keyframe')!;
 frame.settings={...compilerSettings(frame),beikeReferencePreparationVersion:1};
 scene.nodes.push({id:'legacy-reference-scene',type:'gen-image',content:'/approved-scene.jpg',settings:{beikeReferencePreparationRole:'scene',beikeSceneFrameUrl:'/selected.jpg'}});
 const result=upgradeVideoReferencePreparation(project).studioScene!;
 expect(result.nodes.find(n=>n.id==='legacy-reference-scene')?.content).toBe('/approved-scene.jpg');
 expect(compilerSettings(result.nodes.find(n=>n.id===frame.id)!)).toMatchObject({beikeReferenceInputIds:['legacy-product','legacy-person','legacy-reference-scene']});
 expect(result.connections.some(e=>e.from==='legacy-reference-scene'&&e.to===frame.id)).toBe(true);
});

it('uses the selected source scene in 06 and official 07 without submitting a conflicting background',()=>{
 const scene=buildVideoWorkflowProject('depth-copy','selected',1).studioScene!;
 for(const suffix of ['product','person','background','keyframe'])scene.nodes.find(n=>n.id==='selected-'+suffix)!.content='/'+suffix+'.jpg';
 const frame=scene.nodes.find(n=>n.id==='selected-keyframe')!;
 frame.settings={...compilerSettings(frame),beikeSceneFrameUrl:'/chosen-masked-frame.jpg'};
 const analysis=scene.nodes.find(n=>n.id==='selected-analysis')!;
 analysis.settings={...compilerSettings(analysis),text:'【全片一致性】目标人物【声音模式：静音】【全片一致性结束】\n【参考图制作要求】站立【参考图制作要求结束】\n【视频片段 01｜时长 15 秒】\n开场画面：站立\n本地时间轴：0至15秒转身\n结束状态：停稳\n【视频片段结束】'};
 for(const target of ['selected-keyframe','selected-prompt']) {
  const refs=resolveStudioInputs(scene,target).refs;
  expect(refs.find(ref=>ref.nodeId==='selected-background')?.url).toBe('/chosen-masked-frame.jpg');
  expect(refs.some(ref=>ref.url==='/background.jpg')).toBe(false);
 }
});

const script='【全片一致性】目标人物和目标服装；【声音模式：静音】【全片一致性结束】\n【参考图制作要求】0秒窗边、桌面有书。【参考图制作要求结束】\n【视频片段 01｜时长 15 秒】\n开场画面：窗边翻书\n本地时间轴：\n0–8秒：低头看书，眉眼专注。\n8–15秒：抬眼看向镜头，嘴角轻提，合书后神态回落。\n结束状态：合上书\n【视频片段结束】';

it('keeps sheets at 05 and submits one dressed reference with the confirmed storyboard',()=>{
 const scene=createVideoWorkflowProject('depth-copy','copy',1).studioScene!;
 const node=(key:string)=>scene.nodes.find(n=>n.id==='copy-'+key)!;
 for(const key of ['source','person','product','wardrobe'])node(key).content='/storage/'+key+(key==='source'?'.mp4':'.jpg');
 const analysisNode=node('analysis');
 analysisNode.settings={...compilerSettings(analysisNode),textNodeDisplayText:script};
 expect(node('background')).toBeUndefined();
 expect(node('keyframe')).toBeUndefined();
 expect(()=>resolveStudioInputs(scene,analysisNode.id)).toThrow('遮脸分镜图');
 const wardrobe=node('wardrobe');
 const image=resolveStudioInputs(scene,wardrobe.id);
 expect(image.refs.map(ref=>ref.nodeId)).toEqual(['copy-product','copy-person']);
 expect(image.prompt).toContain('@图片2：目标人物身份、面部与体态');
 expect(image.prompt).toContain('每个视角都实际穿着目标商品');
 expect(image.prompt).toContain('针织纹理');
 assertStudioReferenceNumbers(image.prompt,image.refs.filter((ref):ref is typeof ref & {type:'image'|'video'}=>ref.type!=='audio'));
 assertStudioTextReferences(image.prompt);
 wardrobe.settings={...compilerSettings(wardrobe),generationVersions:[{recipe:{settings:{beikeWardrobeInputKey:wardrobeReferenceKey(image.refs)}}}]};
 const source=node('source'),first=studioStoryboardNode(source,'/storage/page1.jpg',16,'page-1');
 const second=studioStoryboardNode(source,'/storage/page2.jpg',14,'page-2',1);
 first.settings={...compilerSettings(first),beikeStoryboardSourceKey:source.content};
 scene.nodes.push(first,second,{...first,id:'unmasked',settings:{...compilerSettings(first),beikeStoryboardFacesMasked:false}});
 scene.connections=wireStudioStoryboards(scene).connections;
 const analysis=resolveStudioInputs(scene,analysisNode.id);
 expect(analysis.refs.map(ref=>ref.nodeId)).toEqual(['copy-source','copy-product','copy-person','page-1','page-2']);
 expect(analysis.prompt).toContain('把表演写进成片本地时间轴');
 expect(analysis.prompt).toContain('目标脚本先把每镜旧衣服换成02目标商品');
 const originalAnalysisSettings=analysisNode.settings;
 analysisNode.settings={...compilerSettings(analysisNode),inputItemOrder:['/storage/person.jpg'],textNodeDraftPrompt:'观察 @["canvas-node:copy-person","图片3"] 中的目标人物'};
 const orderedAnalysis=resolveStudioInputs(scene,analysisNode.id);
 expect(orderedAnalysis.refs.map(ref=>ref.nodeId)).toEqual(['copy-person','copy-source','copy-product','page-1','page-2']);
 expect(orderedAnalysis.prompt).toContain('观察 @图片1 中的目标人物');
 analysisNode.settings=originalAnalysisSettings;
 expect(node('prompt')).toBeUndefined();
 const videoNode=node('video');
 const video=resolveStudioInputs(scene,videoNode.id);
 expect(video.prompt).toContain('整理稿须在相应动作区间保留05已写明的视线、表情变化和收势');
 expect(video.prompt).toContain('8–15秒：抬眼看向镜头，嘴角轻提，合书后神态回落');
 expect(video.refs.map(ref=>ref.nodeId)).toEqual(['copy-wardrobe']);
 expect(video.prompt).toContain('@图片1：同一目标人物实际穿着目标商品');
 expect(video.prompt).not.toContain('各编号图片');
 analysisNode.settings={...compilerSettings(analysisNode),textNodeDisplayText:script.replace('窗边翻书','按@图片4构图')};
 expect(()=>resolveStudioInputs(scene,videoNode.id)).toThrow('仍引用原片或素材编号');
 analysisNode.settings=originalAnalysisSettings;
 node('product').content='/storage/new-product.jpg';
 expect(()=>resolveStudioInputs(scene,videoNode.id)).toThrow('重新生成06');
 scene.nodes.push({id:'ready',type:'input-image',content:'/storage/ready.jpg'});
 scene.connections=scene.connections.filter(edge=>edge.from!==wardrobe.id||edge.to!==videoNode.id);
 scene.connections.push({id:'ready-video',from:'ready',to:videoNode.id});
 expect(resolveStudioInputs(scene,videoNode.id).refs.map(ref=>ref.nodeId)).toEqual(['ready']);
 scene.connections.push({id:'extra',from:wardrobe.id,to:videoNode.id});
 expect(()=>resolveStudioInputs(scene,videoNode.id)).toThrow('一张穿着目标商品');
});

it('keeps old backgrounds and outputs as records, but invalidates old analysis and disconnects background inputs',()=>{
 const old=buildVideoWorkflowProject('depth-copy','old',1);
 const node=(key:string)=>old.studioScene!.nodes.find(n=>n.id==='old-'+key)!;
 node('background').content='/storage/old-background.jpg';
 node('keyframe').content='/storage/old-result.jpg';
 node('keyframe').settings={...compilerSettings(node('keyframe')),beikeSceneFrameUrl:'/storage/old-scene-frame.jpg'};
 node('analysis').settings={...compilerSettings(node('analysis')),textNodeDisplayText:script,_chatCompletedAt:100};
 const next=upgradeVideoWorkflowProject(old),scene=next.studioScene!;
 expect(scene.nodes.find(n=>n.id==='old-background')?.content).toBe('/storage/old-background.jpg');
 expect(scene.nodes.find(n=>n.id==='old-keyframe')?.content).toBe('/storage/old-result.jpg');
 expect(scene.connections.some(e=>e.from==='old-background')).toBe(false);
 expect(Number(compilerSettings(scene.nodes.find(n=>n.id==='old-analysis')!).beikeSourceVideoChangedAt)).toBeGreaterThan(100);
 expect(()=>resolveStudioInputs(scene,'old-video')).toThrow('素材流程已改为单张试穿三视图，请先重新运行05分析分镜');
 expect(upgradeVideoWorkflowProject(next)).toBe(next);
});

it('updates the full workflow and keeps its direct preview usable without optional composition',()=>{
 const project=createVideoWorkflowProject('depth-copy','latest',1),scene=project.studioScene!;
 expect(scene.nodes.find(n=>n.id==='latest-timeline')).toBeUndefined();
 expect(scene.nodes.find(n=>n.id==='latest-compose')?.nodeName).toContain('可选');
 expect(scene.nodes.find(n=>n.id==='latest-prompt')).toBeUndefined();
 expect(compilerSettings(scene.nodes.find(n=>n.id==='latest-video')!)).toMatchObject({model:'doubao-seedance-2.0-mini',resolution:'480P',duration:'15s',beikeOptimizePrompt:true});
 for(const to of ['preview','save'])expect(scene.connections.some(e=>e.from==='latest-video'&&e.to==='latest-'+to)).toBe(true);
 expect(upgradeVideoWorkflowProject(project)).toBe(project);
});

it('migrates the saved compiler and graph without losing previous video, selected route or prompt edits',()=>{
 const old=buildVideoWorkflowProject('depth-copy','saved-pe',1),scene=old.studioScene!;
 const compiler=scene.nodes.find(node=>node.id==='saved-pe-prompt')!;
 const video=scene.nodes.find(node=>node.id==='saved-pe-video')!;
 compiler.content='此前确认的提示词';
 compiler.settings={...compilerSettings(compiler),textNodeDraftPrompt:'保留衣领细节',textNodeChatModel:'beike:chat:route'};
 video.content='/storage/previous.mp4';
 video.settings={...compilerSettings(video),beikeVideoModelOverride:'beike:video:configured',resolution:'720P'};
 const project={...old,...studioSceneToCanvasGraph(scene)};
 const [updated]=normalizeCanvasProjects([project]);
 expect(updated.nodes.some(node=>node.id===compiler.id)).toBe(false);
 expect(updated.nodes.find(node=>node.id===video.id)).toMatchObject({videoUrl:video.content,content:expect.stringContaining('保留衣领细节')});
 expect(updated.studioScene?.nodes.find(node=>node.id===video.id)?.settings).toMatchObject({
   model:'beike:video:configured',resolution:'720P',beikePromptTextModel:'beike:chat:route',
   beikeArchivedPromptCompiler:{content:'此前确认的提示词'},
 });
 expect(updated.studioScene?.connections.some(edge=>edge.from==='saved-pe-analysis'&&edge.to===video.id)).toBe(true);
 compiler.beikePromptRecoveryRequired=true;
 expect(upgradeVideoWorkflowProject(project).studioScene?.nodes.some(node=>node.id===compiler.id)).toBe(true);
});
it('preserves custom titles, media, selected settings, and existing composed outputs',()=>{
 const project=createVideoWorkflowProject('depth-copy','saved',1),scene=project.studioScene!;
 const video=scene.nodes.find(n=>n.id==='saved-video')!,frame=scene.nodes.find(n=>n.id==='saved-wardrobe')!,compose=scene.nodes.find(n=>n.id==='saved-compose')!;
 video.settings={...compilerSettings(video),beikeWorkflowNodesVersion:undefined,model:'selected-model',duration:'10s'};
 frame.nodeName='我的定制外观参考';frame.content='/saved-image.jpg';compose.content='/saved-composed.webm';
 scene.connections=scene.connections.map(e=>e.to==='saved-preview'?{...e,from:compose.id}:e);
 const next=upgradeVideoWorkflowNodes(project).studioScene!;
 expect(next.nodes.find(n=>n.id===frame.id)).toMatchObject({nodeName:'我的定制外观参考',content:'/saved-image.jpg'});
 expect(compilerSettings(next.nodes.find(n=>n.id===video.id)!)).toMatchObject({model:'selected-model',duration:'10s'});
 expect(next.connections.some(e=>e.from===compose.id&&e.to==='saved-preview')).toBe(true);
});

it('removes obsolete prep cards and reconnects originals while preserving the paid scene reference',()=>{
 const p=buildVideoWorkflowProject('depth-copy','prune',1),scene=p.studioScene!;
 for(const role of ['identity','product','scene']){
  const id='prune-reference-'+role;
  scene.nodes.push({id,type:'gen-image',content:'/'+role+'.jpg',settings:{beikeReferencePreparationRole:role}});
  scene.connections.push({id,from:id,to:'prune-keyframe'});
 }
 const next=restoreVideoWorkflowPrompts(p),s=next.studioScene!,frame=s.nodes.find(n=>n.id==='prune-keyframe')!;
 expect(s.nodes.some(n=>n.id.startsWith('prune-reference-'))).toBe(false);
 expect(s.connections.some(e=>e.from.startsWith('prune-reference-'))).toBe(false);
 expect(compilerSettings(frame)).toMatchObject({beikeReferenceInputIds:['prune-product','prune-person','prune-background'],beikeSceneFrameUrl:'/scene.jpg'});
 expect(compilerSettings(frame).beikeRetiredReferenceNodes).toHaveLength(3);
 for(const key of ['product','person','background'])expect(s.connections.some(e=>e.from==='prune-'+key&&e.to===frame.id)).toBe(true);
 expect(restoreVideoWorkflowPrompts(next)).toBe(next);
});
it('retains a populated timeline and references still used outside the integrated image',()=>{
 const p=buildVideoWorkflowProject('depth-copy','keep',1),s=p.studioScene!;
 s.nodes.push({id:'keep-timeline',type:'video-timeline',settings:{videoTimelineClips:[{id:'clip'}]}},{id:'keep-reference-scene',type:'gen-image',content:'/scene.jpg',settings:{beikeReferencePreparationRole:'scene'}});
 s.connections.push({id:'custom',from:'keep-reference-scene',to:'keep-preview'});
 const next=restoreVideoWorkflowPrompts(p).studioScene!;
 expect(next.nodes.some(n=>n.id==='keep-timeline')).toBe(true);
 expect(next.nodes.some(n=>n.id==='keep-reference-scene')).toBe(true);
});

it('binds analysis roles to actual connections when the scene precedes product and person',()=>{
 const p=buildVideoWorkflowProject('depth-copy','roles',1),scene=p.studioScene!;
 const analysis=scene.nodes.find(n=>n.id==='roles-analysis')!;
 const edges=scene.connections.filter(e=>e.to===analysis.id);
 scene.connections=[...scene.connections.filter(e=>e.to!==analysis.id),...['source','background','product','person','brief'].map(role=>edges.find(e=>e.from===`roles-${role}`)!)];
 const next=restoreVideoWorkflowPrompts(p),prompt=next.studioScene!.nodes.find(n=>n.id===analysis.id)!.prompt;
 expect(prompt).toContain('@视频1 原片，@图片3 商品 / 服装，@图片4 目标人物，@图片2 场景');
 expect(restoreVideoWorkflowPrompts(next)).toBe(next);
});

it('binds template references to the reference strip order without changing user media ordering',()=>{
 const p=buildVideoWorkflowProject('depth-copy','order',1),scene=p.studioScene!;
 for(const role of ['source','product','person','background'])scene.nodes.find(n=>n.id===`order-${role}`)!.content=`/storage/${role}.png`;
 const analysis=scene.nodes.find(n=>n.id==='order-analysis')!;
 analysis.settings={...analysis.settings as object,inputItemOrder:['/storage/source.png','/storage/background.png','/storage/person.png','/storage/product.png']};
 const next=restoreVideoWorkflowPrompts(p).studioScene!.nodes.find(n=>n.id===analysis.id)!;
 expect(next.prompt).toContain('@视频1 原片，@图片4 商品 / 服装，@图片3 目标人物，@图片2 场景');
 expect(next.settings).toMatchObject({inputItemOrder:(analysis.settings as Record<string,unknown>).inputItemOrder,textNodeDraftPrompt:next.prompt});
});
