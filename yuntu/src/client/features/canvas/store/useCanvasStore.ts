import { deleteDB } from 'idb';
import { LocalizedServiceError } from '@client/shared/i18n/serviceError';
import { openDB } from 'idb';
import {
  canvasProjectStorage,
  canvasSaveError,
  canvasAssetDatabase,
  finishCanvasHydration,
  hasCanvasReadFailure,
  hasCanvasSaveFailure,
  hasStudioContent,
  isBuiltInCanvasProject,
  normalizeCanvasProjects,
  replaceCanvasRuntimeProjection,
  serializeCanvasProject,
  withBuiltInCanvasProjects,
} from './canvasProjectDefaults';
import { create } from 'zustand';
import { persist } from 'zustand/middleware';
export type { CanvasProject, CanvasNode, CanvasEdge, NodeRunHistory } from '../model/types';
import type { CanvasProject, CanvasNode, CanvasEdge, NodeRunHistory, StudioScene } from '../model/types';
import { appendNodeRun, assignCanvasFrameSource, canvasFrameRole, canvasVideoFrameImages, canvasVideoFrameNodes, connectionError, hasCanvasFramePorts, isCanvasFrameSource, rollbackNodeRun, syncEdgesWithNodeReferences, withCanvasVideoFrameNodes } from "../model/canvasGraph";
import { studioSceneToCanvasGraph, syncCanvasGraphToStudioScene } from "../model/studioSceneAdapter";
import { reconcileStudioReferenceChanges } from "../model/studioReferenceReconciliation";
import { createVideoWorkflowProject, type VideoWorkflowKind } from "../model/videoWorkflowProjects";
import { cloneCanvasProject, uniqueCanvasProjectTitle } from "../model/canvasProjectList";
import { createNativeCommerceProject, isNativeCommerceKind, type NativeCommerceKind } from "../model/creativeWorkflowProjects";

type CanvasWorkflowKind = VideoWorkflowKind | NativeCommerceKind;

/** Local asset IDs keep their graph references; their project-scoped files need an independent copy. */
async function copyCanvasMedia(sourceId: string, targetId: string): Promise<void> {
  const sourcePrefix = `beike.studio.${sourceId}.`;
  const targetPrefix = `beike.studio.${targetId}.`;
  if (typeof indexedDB.databases !== 'function') throw new Error('当前浏览器无法复制本地画布素材');
  for (const item of await indexedDB.databases()) {
    if (!item.name?.startsWith(sourcePrefix)) continue;
    const source = await openDB(item.name);
    let target: Awaited<ReturnType<typeof openDB>> | undefined;
    try {
      target = await openDB(targetPrefix + item.name.slice(sourcePrefix.length), source.version, {
        upgrade(db) {
          for (const name of source.objectStoreNames) {
            const store = source.transaction(name).objectStore(name);
            const copy = db.createObjectStore(name, { keyPath: store.keyPath, autoIncrement: store.autoIncrement });
            for (const indexName of store.indexNames) {
              const index = store.index(indexName);
              copy.createIndex(indexName, index.keyPath, { unique: index.unique, multiEntry: index.multiEntry });
            }
          }
        },
      });
      for (const name of source.objectStoreNames) {
        const read = source.transaction(name);
        const [keys, values] = await Promise.all([read.store.getAllKeys(), read.store.getAll()]);
        await read.done;
        const write = target.transaction(name, 'readwrite');
        for (let index = 0; index < keys.length; index++) {
          if (write.store.keyPath === null) await write.store.put(values[index], keys[index]);
          else await write.store.put(values[index]);
        }
        await write.done;
      }
    } finally { source.close(); target?.close(); }
  }
  for (const storage of [localStorage, sessionStorage]) {
    for (const key of Object.keys(storage)) {
      if (key.startsWith(sourcePrefix)) storage.setItem(targetPrefix + key.slice(sourcePrefix.length), storage.getItem(key)!);
    }
  }
}

function createWorkflowProject(kind: CanvasWorkflowKind, id: string, now: number) {
  const project = isNativeCommerceKind(kind)
    ? createNativeCommerceProject(kind, id, now)
    : createVideoWorkflowProject(kind, id, now);
  if (project.studioScene) {
    const graph = studioSceneToCanvasGraph(project.studioScene);
    project.nodes = graph.nodes;
    project.edges = graph.edges;
    project.viewport = project.viewport ?? graph.viewport;
  }
  return project;
}

function withSyncedStudioScene(project: CanvasProject, connections?: StudioScene['connections']): CanvasProject {
  if (!project.studioScene && !project.nodes.length) return project;
  const byId = new Map(project.nodes.map(node => [node.id, node]));
  let frameChanged = false;
  const nodes = project.nodes.map(node => {
    const frames = canvasVideoFrameNodes(node, byId);
    if (!frames || node.videoFrameNodes && frames.first === node.videoFrameNodes.first && frames.last === node.videoFrameNodes.last) return node;
    frameChanged = true;
    return { ...node, ...withCanvasVideoFrameNodes(node, frames, frames) };
  });
  const next = {
    ...project,
    ...(frameChanged ? { nodes } : {}),
    ...(frameChanged || project.nodes.some(node => node.videoFrameNodes) ? { edges: syncEdgesWithNodeReferences(nodes, project.edges) } : {}),
  };
  const nextScene = syncCanvasGraphToStudioScene(next);
  if (connections) nextScene.connections = connections;
  return {
    ...next,
    studioScene: project.studioScene
      ? reconcileStudioReferenceChanges(project.studioScene, nextScene)
      : nextScene,
  };
}

interface CanvasStoreState {
  projects: CanvasProject[];
  activeProjectId: string | null;
  /** 当前画布正在查看的节点，仅用于工作区联动，不持久化为项目内容。 */
  activeNodeId: string | null;
  selectedNodeIds: string[];
  selectProject: (id: string | null) => void;
  selectNode: (id: string | null) => void;
  selectNodes: (projectId: string, ids: string[]) => void;
  createProject: (title?: string, workflow?: CanvasWorkflowKind) => CanvasProject;
  updateProjectTitle: (id: string, title: string) => void;
  updateViewport: (id: string, viewport: NonNullable<CanvasProject['viewport']>) => void;
  duplicateProject: (id: string) => Promise<CanvasProject>;
  addNode: (projectId: string, node: Omit<CanvasNode, 'id' | 'createdAt'> & { id?: string; createdAt?: number }) => void;
  updateNode: (projectId: string, nodeId: string, patch: Partial<CanvasNode>) => void;
  patchNodes: (projectId: string, patches: Record<string, Partial<CanvasNode>>, projection?: boolean) => void;
  deleteNode: (projectId: string, nodeId: string) => void;
  deleteNodes: (projectId: string, nodeIds: ReadonlySet<string>) => void;
  addEdge: (projectId: string, edge: Omit<CanvasEdge, 'id'> & { id?: string }) => void;
  addEdges: (projectId: string, edges: Array<Omit<CanvasEdge, 'id'> & { id?: string }>) => void;
  deleteEdge: (projectId: string, edgeId: string) => void;
  recordNodeRun: (projectId: string, nodeId: string, run: Omit<NodeRunHistory, 'id' | 'createdAt'>) => void;
  switchNodeRun: (projectId: string, nodeId: string, runIndex: number) => void;
  replaceGraph: (projectId: string, nodes: CanvasNode[], edges?: CanvasEdge[], connections?: StudioScene['connections']) => void;
  syncStudioScene: (projectId: string, scene: StudioScene, loading?: boolean) => void;
}

export const useCanvasStore = create<CanvasStoreState>()(
  persist(
    (set, get) => ({
      projects: [],
      activeProjectId: null,
      activeNodeId: null,
      selectedNodeIds: [],

      selectProject: (id) => set({ activeProjectId: id, activeNodeId: null, selectedNodeIds: [] }),
      selectNode: (id) => set({ activeNodeId: id, selectedNodeIds: id ? [id] : [] }),
      selectNodes: (projectId, ids) => set(state => state.activeProjectId !== projectId ? state
        : { activeNodeId: ids.at(-1) || null, selectedNodeIds: ids }),

      createProject: (customTitle, workflow) => {
        if(!customTitle?.trim() && !workflow) {
          const draft=get().projects.find(project=>project.draft && !project.nodes.length && !hasStudioContent(project.studioScene));
          if(draft){set({activeProjectId:draft.id});return draft;}
        }
        const timestamp = Date.now();
        const id = `canvas-proj-${crypto.randomUUID()}`;
        const newProject: CanvasProject = workflow ? createWorkflowProject(workflow, id, timestamp) : {
          id,
          title: customTitle?.trim() || '未命名项目',
          draft:!customTitle?.trim(),
          subtitle: '画布 · 刚刚修改',
          thumbnail: undefined,
          createdAt: timestamp,
          updatedAt: timestamp,
          nodes: [],
        };

        newProject.title = uniqueCanvasProjectTitle(newProject.title, get().projects);
        set((state) => ({
          projects: [newProject, ...state.projects],
          activeProjectId: newProject.id,
        }));

        return newProject;
      },

      updateViewport: (id, viewport) => {
        if (![viewport.x, viewport.y, viewport.zoom].every(Number.isFinite) || viewport.zoom < 0.1 || viewport.zoom > 2.5) return;
        set(state => ({projects:state.projects.map(project => {
          if (project.id !== id) return project;
          if (project.viewport?.x === viewport.x && project.viewport.y === viewport.y && project.viewport.zoom === viewport.zoom) return project;
          const next = { ...project, viewport: { ...viewport } };
          return project.studioScene
            ? { ...next, studioScene: { ...project.studioScene, view: next.viewport } }
            : withSyncedStudioScene(next);
        })}));
      },

      updateProjectTitle: (id, title) => {
        if (!title.trim()) return;
        const cleanTitle = uniqueCanvasProjectTitle(title, get().projects, id);
        if(!cleanTitle)return;
        set((state) => ({
          projects: state.projects.map((p) =>
            p.id === id ? { ...p, title: cleanTitle, draft:false, updatedAt: Date.now(), subtitle: '画布 · 刚刚修改' } : p,
          ),
        }));
      },

      duplicateProject: async (id) => {
        if (hasCanvasReadFailure()) throw new Error('请先重试读取本机项目');
        const source = get().projects.find(project => project.id === id);
        if (!source) throw new Error('原项目不存在');
        const copy = cloneCanvasProject(serializeCanvasProject(source), `canvas-proj-${crypto.randomUUID()}`);
        await copyCanvasMedia(id, copy.id);
        const baseTitle = copy.title;
        for (;;) {
          const before = get().projects;
          const activeProjectId = get().activeProjectId;
          const project = { ...copy, title: uniqueCanvasProjectTitle(baseTitle, before, copy.id) };
          const projects = [project, ...before.filter(item => item.id !== copy.id)];
          await canvasProjectStorage.setItem('beike_canvas_projects_store', { state: { projects, activeProjectId }, version: 0 });
          if (hasCanvasSaveFailure()) throw canvasSaveError() ?? new LocalizedServiceError({ key: 'canvasNodes.localProject.duplicateFailed' });
          if (get().projects !== before || get().activeProjectId !== activeProjectId) continue;
          set({ projects });
          return project;
        }
      },

      addNode: (projectId, nodeData) => {
        const newNode: CanvasNode = {
          ...nodeData,
          id: nodeData.id || `node-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
          createdAt: nodeData.createdAt || Date.now(),
        };

        set((state) => ({
          projects: state.projects.map((p) => {
            if (p.id !== projectId) return p;
            const updatedNodes = [...p.nodes, newNode];
            const firstImage = updatedNodes.find((n) => (n.type === 'image' && n.imageUrl) || (n.type === 'video' && (n.imageUrl || n.videoUrl)))?.imageUrl;
            return withSyncedStudioScene({
              ...p,
              nodes: updatedNodes,
              title:p.draft ? (newNode.title?.trim().slice(0,30) || '创作画布') : p.title,
              draft:false,
              thumbnail: firstImage || p.thumbnail,
              updatedAt: Date.now(),
              subtitle: '画布 · 刚刚修改',
            });
          }),
        }));
      },

      updateNode: (projectId, nodeId, patch) => {
        set((state) => ({
          projects: state.projects.map((p) => {
            if (p.id !== projectId) return p;
            const updatedNodes = p.nodes.map((n) => (n.id === nodeId ? { ...n, ...patch } : n));
            const firstImage = updatedNodes.find((n) => (n.type === 'image' && n.imageUrl) || (n.type === 'video' && (n.imageUrl || n.videoUrl)))?.imageUrl;
            return withSyncedStudioScene({
              ...p,
              updatedAt: Date.now(),
              nodes: updatedNodes,
              thumbnail: firstImage || p.thumbnail,
            });
          }),
        }));
      },

      patchNodes: (projectId, patches, projection = false) => set(state => ({
        projects: state.projects.map(project => {
          if (project.id !== projectId) return project;
          const next = withSyncedStudioScene({
            ...project,
            updatedAt: projection ? project.updatedAt : Date.now(),
            nodes: project.nodes.map(node => patches[node.id] ? { ...node, ...patches[node.id] } : node),
          });
          return projection ? replaceCanvasRuntimeProjection(project, next) : next;
        }),
      })),

      deleteNode: (projectId, nodeId) => {
        get().deleteNodes(projectId, new Set([nodeId]));
      },

      deleteNodes: (projectId, nodeIds) => {
        if (!nodeIds.size) return;
        set((state) => ({
          projects: state.projects.map((p) => {
            if (p.id !== projectId) return p;
            const orphanedFolds = new Set(p.nodes.filter(node => node.isFoldLeader && nodeIds.has(node.id)).map(node => node.groupId));
            return withSyncedStudioScene({
              ...p,
              updatedAt: Date.now(),
              nodes: p.nodes.filter(node => !nodeIds.has(node.id)).map(node => {
                const referenceNodeIds = node.referenceNodeIds?.some(id => nodeIds.has(id))
                  ? node.referenceNodeIds.filter(id => !nodeIds.has(id)) : node.referenceNodeIds;
                const clearFold = Boolean(node.foldedInGroupId && orphanedFolds.has(node.foldedInGroupId));
                return referenceNodeIds !== node.referenceNodeIds || clearFold ? {
                  ...node, referenceNodeIds,
                  ...(clearFold ? { foldedInGroupId: undefined, isFoldLeader: undefined, foldedCount: undefined } : {}),
                } : node;
              }),
              edges: (p.edges || []).filter(edge => !nodeIds.has(edge.sourceNodeId) && !nodeIds.has(edge.targetNodeId)),
            });
          }),
          activeNodeId: state.activeNodeId && nodeIds.has(state.activeNodeId) ? null : state.activeNodeId,
          selectedNodeIds: state.selectedNodeIds.filter(id => !nodeIds.has(id)),
        }));
      },

      addEdge: (projectId, edgeData) => get().addEdges(projectId, [edgeData]),

      addEdges: (projectId, edgeList) => {
        if (!edgeList.length) return;
        const now = Date.now();
        const newEdges: CanvasEdge[] = edgeList.map((edgeData, idx) => ({
          ...edgeData,
          id: edgeData.id || `edge-${edgeData.sourceNodeId}-${edgeData.targetNodeId}-${(now + idx).toString(36)}`,
          createdAt: edgeData.createdAt || now,
        }));
        set((state) => ({
          projects: state.projects.map((p) => {
            if (p.id !== projectId) return p;
            const byId = new Map(p.nodes.map(node => [node.id, node]));
            const accepted: CanvasEdge[] = [];
            for (const edge of newEdges) {
              const source = byId.get(edge.sourceNodeId);
              const target = byId.get(edge.targetNodeId);
              if (!source || !target || target.status === 'generating') continue;
              const issue = connectionError([...byId.values()], source.id, target.id, [...(p.edges ?? []), ...accepted]);
              // Some commands pre-link a new node, then supply its display handles.
              if (issue && issue !== 'canvasNodes.connectionValidation.duplicate') continue;
              if (hasCanvasFramePorts(target) && isCanvasFrameSource(source)) {
                const frames = canvasVideoFrameNodes(target, byId) ?? {};
                const explicitRole = canvasFrameRole(edge.targetHandle);
                if (!explicitRole && target.referenceNodeIds?.includes(source.id)) continue;
                const loose = target.drawing?.references.length ?? 0;
                const role = explicitRole ?? (!frames.first && !loose ? 'first' : !frames.last && loose < 2 ? 'last' : undefined);
                if (!role) continue;
                const next = assignCanvasFrameSource(frames, role, source.id);
                const other = role === 'first' ? 'last' : 'first';
                const replacedUpload = !frames[role] && frames[other] !== source.id
                  ? canvasVideoFrameImages(target, byId, frames)[role] : undefined;
                const drawing = target.drawing;
                byId.set(target.id, {
                  ...target, ...withCanvasVideoFrameNodes(target, frames, next),
                  ...(drawing && replacedUpload ? { drawing: { ...drawing, references: drawing.references.filter(url => url !== replacedUpload) } } : {}),
                });
                accepted.push(edge);
              } else if (!(hasCanvasFramePorts(target) && canvasFrameRole(edge.targetHandle))) {
                byId.set(target.id, { ...target, referenceNodeIds: [...new Set([...(target.referenceNodeIds || []), edge.sourceNodeId])] });
                accepted.push(edge);
              }
            }
            if (!accepted.length) return p;
            const pairKeys = new Set(accepted.map(e => `${e.sourceNodeId}->${e.targetNodeId}`));
            const edges = [...(p.edges || []).filter(e => !pairKeys.has(`${e.sourceNodeId}->${e.targetNodeId}`)), ...accepted];
            const nodes = [...byId.values()];
            return withSyncedStudioScene({ ...p, edges, nodes, updatedAt: now });
          }),
        }));
      },

      deleteEdge: (projectId, edgeId) => {
        set((state) => ({
          projects: state.projects.map((p) => {
            if (p.id !== projectId) return p;
            const targetEdge = (p.edges || []).find(e => e.id === edgeId);
            const edges = (p.edges || []).filter(e => e.id !== edgeId);
            let nodes = p.nodes;
            if (targetEdge) {
              const stillConnected = edges.some(e => e.sourceNodeId === targetEdge.sourceNodeId && e.targetNodeId === targetEdge.targetNodeId);
              if (!stillConnected) {
                nodes = nodes.map(n => n.id === targetEdge.targetNodeId ? {
                  ...n,
                  referenceNodeIds: (n.referenceNodeIds || []).filter(id => id !== targetEdge.sourceNodeId),
                } : n);
              }
            }
            return withSyncedStudioScene({ ...p, edges, nodes, updatedAt: Date.now() });
          }),
        }));
      },

      recordNodeRun: (projectId, nodeId, run) => {
        set((state) => ({
          projects: state.projects.map((p) => {
            if (p.id !== projectId) return p;
            return withSyncedStudioScene({
              ...p,
              updatedAt: Date.now(),
              nodes: p.nodes.map(n => {
                if (n.id !== nodeId) return n;
                const patch = appendNodeRun(n, run);
                return { ...n, ...patch };
              }),
            });
          }),
        }));
      },

      switchNodeRun: (projectId, nodeId, runIndex) => {
        set((state) => ({
          projects: state.projects.map((p) => {
            if (p.id !== projectId) return p;
            return withSyncedStudioScene({
              ...p,
              updatedAt: Date.now(),
              nodes: p.nodes.map(n => {
                if (n.id !== nodeId) return n;
                const patch = rollbackNodeRun(n, runIndex);
                return patch ? { ...n, ...patch } : n;
              }),
            });
          }),
        }));
      },

      replaceGraph: (projectId, nodes, edges, connections) => {
        set(state => ({ projects: state.projects.map(project => project.id === projectId
          ? withSyncedStudioScene({ ...project, nodes, edges, updatedAt: Date.now() }, connections)
          : project) }));
      },

      syncStudioScene: (projectId, scene, loading = false) => {
        if (!Array.isArray(scene?.nodes) || !Array.isArray(scene.connections)) return;
        set((state) => ({
          projects: state.projects.map((p) => {
            if (p.id !== projectId) return p;
            const reconciled = reconcileStudioReferenceChanges(p.studioScene, scene);
            const graph = studioSceneToCanvasGraph(reconciled);
            const next = {
              ...p,
              studioScene: reconciled,
              nodes: graph.nodes,
              edges: graph.edges,
              viewport: graph.viewport,
              draft: p.draft && !hasStudioContent(reconciled),
              updatedAt: loading ? p.updatedAt : Date.now(),
            };
            return loading ? replaceCanvasRuntimeProjection(p, next) : next;
          }),
        }));
      },
    }),
    {
      name: 'beike_canvas_projects_store',
      onRehydrateStorage: () => (state, error) => { if (!error) finishCanvasHydration(state?.projects); },
      merge:(persisted,current)=>{
        const saved = persisted as {projects?:CanvasProject[]; activeProjectId?: string | null} | undefined;
        return {
          ...current,
        projects:normalizeCanvasProjects(withBuiltInCanvasProjects(saved?.projects || [])),
        activeProjectId: saved?.activeProjectId ?? current.activeProjectId,
        activeNodeId: null,
        selectedNodeIds: [],
        };
      },
      storage: canvasProjectStorage,
      partialize: (state) => ({
        projects: state.projects,
        activeProjectId: state.activeProjectId,
      }),
    },
  ),
);

export async function retryCanvasProjectRead(): Promise<void> {
  await useCanvasStore.persist.rehydrate();
  if (hasCanvasReadFailure()) throw new Error('无法读取本机项目，请稍后重试');
}

export async function saveCanvasProjects(): Promise<void> {
  if (hasCanvasReadFailure()) await useCanvasStore.persist.rehydrate();
  if (hasCanvasReadFailure()) throw new Error('无法读取本机项目，请稍后重试');
  if (!useCanvasStore.persist.hasHydrated()) throw new Error('项目仍在读取，请稍后重试');
  const { projects, activeProjectId } = useCanvasStore.getState();
  await canvasProjectStorage.setItem('beike_canvas_projects_store', { state: { projects, activeProjectId }, version: 0 });
  if (hasCanvasSaveFailure()) throw canvasSaveError() ?? new LocalizedServiceError({ key: 'canvasMedia.projectUnsaved' });
}

/** Failed deletion keeps its project available for another attempt. */
export async function deleteCanvasProject(id: string): Promise<void> {
  if (isBuiltInCanvasProject(id)) throw new LocalizedServiceError({ key: 'canvasNodes.localProject.protected' });
  // Ensure a legacy project has been migrated before removing it and its backup entry.
  await saveCanvasProjects();
  const { projects, activeProjectId } = useCanvasStore.getState();
  const index = projects.findIndex(project => project.id === id);
  if (index === -1) return;
  useCanvasStore.setState({
    projects: projects.filter(project => project.id !== id),
    activeProjectId: activeProjectId === id ? null : activeProjectId,
  });
  try {
    await saveCanvasProjects();
  } catch (error) {
    useCanvasStore.setState(state => {
      const remaining = [...state.projects];
      if (!remaining.some(project => project.id === id)) remaining.splice(index, 0, projects[index]);
      return { projects: remaining, activeProjectId: state.activeProjectId ?? activeProjectId };
    });
    throw error;
  }
  // The project record is committed first. An open tab may delay cache deletion.
  void deleteDB(canvasAssetDatabase(id)).catch(error => console.warn('无法清理画布素材缓存', error));
}
