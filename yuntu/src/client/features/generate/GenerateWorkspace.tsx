import { generationTaskTimestamp } from '@client/shared/utils/taskBatchGrouping';
import { useState, useRef, useEffect, useMemo, useCallback, type DragEventHandler } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { useAppStore, GenerationTask } from '@client/store';
import { useAppTheme } from '@client/shared/hooks/useAppTheme';
import { useQuickRefMediaDrop } from '@client/shared/hooks/useQuickRefMediaDrop';
import { resolveSkillKind } from '@shared/domain/assistant/skills/types';
import PromptActionBar from '@client/shared/prompt-bar/PromptActionBar';
import { GenerateTaskFeed } from './components/GenerateTaskFeed';
import {
  groupTasksIntoBatches,
  groupBatchesByDate,
  flattenDateBatches,
  isAgentTurnTask,
} from './model/generateWorkspaceLayout';
import { pageRoot } from '@client/shared/ui/layoutClasses';
import { useSafeTimeout } from '@client/shared/hooks/useSafeTimeout';
import { useGenerateFeedHistory } from './hooks/useGenerateFeedHistory';

interface Props {
  onOpenSettings?: () => void;
}

export default function GenerateWorkspace({
  onOpenSettings,
}: Props) {
  void onOpenSettings;
  const { backgroundStyle } = useAppTheme();
  const backgroundClass = backgroundStyle === 'clean' ? 'bg-white dark:bg-[#18181b]' : 'bg-transparent';
  const {
    sessions,
    currentSessionId,
    previewTask,
  } = useAppStore(
    useShallow((s) => ({
      sessions: s.sessions,
      currentSessionId: s.currentSessionId,
      previewTask: s.previewTask,
    })),
  );

  // 吐司提示状态
  const { setSafeTimeout } = useSafeTimeout();
  const [toastMsg, setToastMsg] = useState<string | null>(null);
  const showToast = useCallback((msg: string) => {
    setToastMsg(msg);
    setSafeTimeout(() => setToastMsg(null), 2500);
  }, [setSafeTimeout]);

  useEffect(() => {
    const handleStorageError = (event: Event) => {
      const message = (event as CustomEvent<unknown>).detail;
      if (typeof message === 'string') showToast(message);
    };
    window.addEventListener('beike:generation-storage-error', handleStorageError);
    return () => window.removeEventListener('beike:generation-storage-error', handleStorageError);
  }, [showToast]);

  const addQuickRefImage = useAppStore(state => state.addQuickRefImage);
  const { dropZoneProps: pageMediaDropProps, toastMsg: dropToastMsg } = useQuickRefMediaDrop(addQuickRefImage, useAppStore.getState);
  const combinedToast = toastMsg || dropToastMsg;
  const composerDrop = useRef<DragEventHandler<HTMLDivElement>>(null);
  const handlePageDrop: DragEventHandler<HTMLDivElement> = event => {
    const state = useAppStore.getState();
    const skill = state.quickGenMode === 'agent' ? state.getActiveAssistantSkill() : null;
    if (composerDrop.current && (state.quickGenMode === 'image' || state.quickGenMode === 'audio' || (skill && resolveSkillKind(skill) === 'creation'))) {
      composerDrop.current(event);
    } else {
      pageMediaDropProps.onDrop(event);
    }
  };

  const promptDockRef = useRef<HTMLDivElement>(null);
  const scrollContainerRef = useRef<HTMLDivElement>(null);

  // 测量输入区高度，供“回到最新消息”浮动按钮定位使用。
  useEffect(() => {
    const dock = promptDockRef.current;
    const scroll = scrollContainerRef.current;
    if (!dock || !scroll) return;

    const updateDockHeight = () => {
      scroll.style.setProperty('--prompt-dock-h', `${dock.offsetHeight}px`);
      document.documentElement.style.setProperty('--prompt-dock-h', `${dock.offsetHeight}px`);
    };

    updateDockHeight();
    const ro = new ResizeObserver(updateDockHeight);
    ro.observe(dock);
    return () => ro.disconnect();
  }, []);

  const activeSession = sessions.find(s => s.id === currentSessionId);
  const taskList = useMemo(() => {
    const rawTasks = activeSession?.tasks || [];
    const map = new Map<string, GenerationTask>();
    rawTasks.forEach(t => {
      if (t && (t.id || t.taskId)) {
        const key = t.id || t.taskId!;
        if (!map.has(key)) map.set(key, t);
      }
    });
    return Array.from(map.values()).sort((a, b) => {
      const tA = generationTaskTimestamp(a.createdAt);
      const tB = generationTaskTimestamp(b.createdAt);
      return tA - tB;
    });
  }, [activeSession]);

  const taskBatches = useMemo(
    () => groupTasksIntoBatches(taskList),
    [taskList],
  );
  const isAgentConversation = taskList.some(task =>
    isAgentTurnTask(task) || task.generationOrigin?.sourceId.startsWith('agent:'),
  );

  const dateGroupedBatches = useMemo(
    () => groupBatchesByDate(taskBatches),
    [taskBatches],
  );

  const flatBatches = useMemo(
    () => flattenDateBatches(dateGroupedBatches),
    [dateGroupedBatches],
  );

  const { visibleFlatBatches, hasMoreBatches, loadMoreSentinelRef, pinToLatest } = useGenerateFeedHistory(
    flatBatches,
    currentSessionId,
    scrollContainerRef,
  );

  return (
    <div className={`${pageRoot} ${backgroundClass} select-none relative`}>
      {/* 全局浮动操作提示 (Toast) */}
      {combinedToast && (
        <div className="absolute top-16 left-1/2 -translate-x-1/2 z-50 px-4 py-2 rounded-2xl bg-slate-900/90 backdrop-blur-md text-white text-xs font-semibold shadow-2xl border border-white/10 animate-fade-in flex items-center gap-2">
          <span className="w-2 h-2 rounded-full bg-emerald-400 animate-pulse" />
          <span>{combinedToast}</span>
        </div>
      )}

        <GenerateTaskFeed
          scrollContainerRef={scrollContainerRef}
          pageMediaDropProps={{ ...pageMediaDropProps, onDrop: handlePageDrop }}
          taskBatches={taskBatches}
          visibleFlatBatches={visibleFlatBatches}
          isAgentConversation={isAgentConversation}
          hasMoreBatches={hasMoreBatches}
          loadMoreSentinelRef={loadMoreSentinelRef}
          onPinToLatest={pinToLatest}
          onShowToast={showToast}
        />

        {/* 输入区占据独立空间，消息与操作按钮不会滚入输入框背后。 */}
        <div ref={promptDockRef} className={`relative shrink-0 px-4 pb-4 pt-2 sm:px-6 ${previewTask ? 'z-55' : 'z-30'} pointer-events-none min-w-0`}>
          <div className="w-full max-w-3xl mx-auto pointer-events-auto min-w-0 overflow-visible">
            <PromptActionBar
              pageDropHandlerRef={composerDrop}
              dropdownPlacement="up"
              collapsible={true}
            />
          </div>
        </div>

    </div>
  );
}
