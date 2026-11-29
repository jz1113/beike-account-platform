import { legacySalesMediaFields, legacySalesPlan } from './creativeWorkflowProjects';
import { copyCanvasSpecialized } from "./canvasNodeDefaults";
import type { CanvasNode, CanvasProject, StudioScene } from '@client/features/canvas/model/types';

export type CanvasProjectOrder = 'updated' | 'created' | 'title';
export type CanvasProjectPeriod = 'all' | 'week' | 'month';

export function filterCanvasProjects(projects: CanvasProject[], options: { query: string; order: CanvasProjectOrder; period: CanvasProjectPeriod }, now = Date.now()) {
  const query = options.query.trim().toLocaleLowerCase();
  const days = options.period === 'week' ? 7 : options.period === 'month' ? 30 : Infinity;
  return projects.filter(project => (!query || project.title.toLocaleLowerCase().includes(query)) && project.updatedAt >= now - days * 86400000)
    .sort((a, b) => options.order === 'title' ? a.title.localeCompare(b.title, 'zh-CN') : (options.order === 'created' ? b.createdAt - a.createdAt : b.updatedAt - a.updatedAt));
}

export function uniqueCanvasProjectTitle(title:string, projects:Pick<CanvasProject,'id'|'title'>[], excludeId?:string):string {
  const base=(title || '').trim().slice(0,40)||'未命名画布';
  const used=new Set(projects.filter(project=>project.id!==excludeId).map(project=>(project.title || '').trim().normalize('NFKC').toLocaleLowerCase()));
  if(!used.has(base.normalize('NFKC').toLocaleLowerCase()))return base;
  for(let index=2;;index++) {
    const suffix=` · ${String(index).padStart(2,'0')}`, candidate=base.slice(0,40-suffix.length)+suffix;
    if(!used.has(candidate.normalize('NFKC').toLocaleLowerCase()))return candidate;
  }
}

export function normalizeCanvasProjectTitles(projects:CanvasProject[]):CanvasProject[] {
  const aliases:Record<string,string>={'电商视频画布':'商品短片','电商图文画布':'商品图文','封面画布':'商品封面','W3 视频复刻 · 电商视频':'视频复刻 · 四图替换','深度视频复刻 · 电商视频':'视频复刻 · 深度动作'};
  const mapped=projects.map(project=>{
    const title=Object.hasOwn(aliases,project.title)?aliases[project.title]:(project.title?.trim()?project.title:'未命名画布');
    return title===project.title?project:{...project,title};
  });
  const kept:CanvasProject[]=[];
  return mapped.map(project=>{
    const duplicate=kept.some(previous=>previous.title.trim().normalize('NFKC').toLocaleLowerCase()===(project.title || '').trim().normalize('NFKC').toLocaleLowerCase());
    const next=duplicate?{...project,title:uniqueCanvasProjectTitle(project.title,[...mapped.filter(row=>row.id!==project.id),...kept])}:project;
    kept.push(next);return next;
  });
}

export function cloneCanvasProject(project: CanvasProject, id: string, now = Date.now()): CanvasProject {
  const copy = structuredClone(project);
  copy.id = id;
  if (copy.sales) {
    copy.sales.draftId = id;
    const plan = legacySalesPlan(copy);
    if (plan) for (const [, pendingField] of legacySalesMediaFields) delete plan[pendingField];
  }
  if (project.workshop) copy.workshop = { sourceBatchId: project.workshop.batchId || project.workshop.sourceBatchId, ...(project.workshop.hiddenOutputIds ? { hiddenOutputIds: [...project.workshop.hiddenOutputIds] } : {}) };
  copy.title = project.title.slice(0, 37) + ' 副本';
  copy.draft = false;
  copy.createdAt = copy.updatedAt = now;
  const copyStudioNode = (node: StudioScene['nodes'][number]): StudioScene['nodes'][number] => ({
    ...node, beikePromptOperationId:undefined,beikePromptRecoveryRequired:undefined,beikePromptOptimizing:false,beikeTextOperationId:undefined,beikeTextRecoveryRequired:undefined, beikeSpeechOperationId:undefined, beikeSpeechRecoveryRequired:undefined, beikeTaskId: undefined, beikeTaskRecord:undefined,beikeLastTaskId:undefined, beikeTaskStopped:undefined, beikeLastTaskPrompt:undefined, beikeLastTaskSettings:undefined, isGenerating: false,
    beikeCanvasTaskId: undefined, beikeCanvasTaskRecord: undefined,
    settings: { ...(node.settings as object || {}), isGenerating: false,
      ...(node.settings && typeof node.settings === 'object' && 'beikeSpecialized' in node.settings ? {beikeSpecialized:copyCanvasSpecialized(node.settings.beikeSpecialized as CanvasNode['specialized'])} : {}),
      textNodeIsAnalyzing:false,beikeTextUnconfirmedFinal:undefined,beikeTextRunError:undefined,_executeTrigger: undefined, _agentRunning: false, _preGenerateSnapshot: undefined },
  });
  copy.nodes = copy.nodes.map(node => ({ ...node, specialized: copyCanvasSpecialized(node.specialized), taskId: undefined, generationIntent: undefined, promptOperationId:undefined,promptRecoveryRequired:undefined,textOperationId:undefined,textRecoveryRequired:undefined, speechOperationId:undefined, speechRecoveryRequired:undefined, layerOperationId:undefined, layerRetryAllowed:undefined, layerPrompt:undefined, layerSourceNodeId:undefined, layerTask:undefined,
    ...(node.studioRaw ? { studioRaw: copyStudioNode(node.studioRaw) } : {}),
    status: node.status === 'generating' ? node.imageUrl || node.videoUrl || node.audioUrl ? 'success' : 'idle' : node.status }));
  if (copy.studioScene) copy.studioScene.nodes = copy.studioScene.nodes.map(copyStudioNode);
  return copy;
}
