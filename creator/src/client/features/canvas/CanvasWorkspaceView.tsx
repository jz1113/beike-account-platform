import { renderCanvasFeatureNode } from './CanvasFeatureNodeContent';
import { useCanvasHydrated } from './hooks/useCanvasGenerationSync';
import React from 'react';
import { useCanvasStore } from './store/useCanvasStore';
import { CanvasLoadingSurface } from "./components/editor/CanvasLoadingSurface";
import { InfiniteCanvasEditor } from './components/editor/InfiniteCanvasEditor';
import { CanvasSaveStatus } from './components/projects/CanvasRecentProjects';
import "./application/canvasAssistantWorkspace";

export const CanvasWorkspaceView: React.FC<{onHome: () => void; onOpenProjects: () => void}> = ({onHome, onOpenProjects}) => {
  const hydrated = useCanvasHydrated();
  const activeProjectId = useCanvasStore(state=>state.activeProjectId);

  if (!hydrated) return <><CanvasLoadingSurface /><div className="relative p-8 text-sm text-slate-400"><CanvasSaveStatus failuresOnly /></div></>;

  if (activeProjectId) {
    return <InfiniteCanvasEditor key={activeProjectId} projectId={activeProjectId} onHome={onHome} onOpenProjects={onOpenProjects} renderFeatureNode={renderCanvasFeatureNode} />;
  }

  return null;
};

export default CanvasWorkspaceView;
