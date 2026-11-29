import { useEffect } from 'react';
import { useAppStore } from '@client/store';
import type { AppView } from '@client/store/appView';
import { useMountedAfterFirstOpen } from './useAppBootstrap';

export function useAppGlobalModals() {
  const mountAssistant = useMountedAfterFirstOpen(useAppStore((s) => s.isAssistantOpen));
  // 关闭大图预览时立即卸载组件实例，释放后台对任务列表和会话列表的响应式订阅计算
  const mountPreview = useAppStore((s) => Boolean(s.previewTask));
  return { mountAssistant, mountPreview };
}

export function useCloseAssistantOutsideCanvas(currentView: AppView) {
  // 离开画布时清掉抽屉状态，避免重开项目时恢复上次的浮层。
  useEffect(() => {
    if (currentView !== 'canvas' && useAppStore.getState().isAssistantOpen) {
      useAppStore.getState().setIsAssistantOpen(false);
    }
  }, [currentView]);
}
