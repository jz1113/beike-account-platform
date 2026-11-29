import { useEffect, useRef } from 'react';
import { mountCoverWorkflowHost } from '../application/coverWorkflowHost';
import type { StudioTaskCommands } from '../application/studioTaskState';
import type { CanvasProject } from '../model/types';

/** Register the current cover workflow with the canvas assistant while its editor is mounted. */
export function useCoverWorkflowHost(project: CanvasProject, commands: StudioTaskCommands, onFocusNode?: (nodeId: string) => void) {
  const enabled = project.nativeCommerce?.kind === 'poster';
  const projectId = project.id;
  const live = useRef({ commands, onFocusNode });
  live.current = { commands, onFocusNode };

  useEffect(() => {
    if (enabled) return mountCoverWorkflowHost(projectId, () => live.current);
  }, [enabled, projectId]);
}
