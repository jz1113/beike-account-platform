import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { subscribeSignedInWorkspace } from '@client/shared/api/workspaceClient';
import { assetHistoryKey } from '@client/shared/utils/assetTaskData';
import { configureBrowserRuntime } from '@client/shared/config/runtime';
import { removeRetiredMiniMaxProvider } from '@client/shared/models/retiredMiniMaxProvider';
import { removeRetiredModelBindings } from '@client/shared/models/retiredModelBindings';
import { backfillQianwenImagePresets } from '@client/features/settings/application/providerModelPresets';
import { migrateLegacyMetasoProvider } from '@client/shared/models/legacyMetasoProvider';
import { StrictMode, type ReactNode } from 'react';
import { createRoot } from 'react-dom/client';
import App from './app/App';
import { useAppStore } from './store';
import { bootstrapAppStore } from './store/bootstrap';
import { AppThemeProvider } from '@client/shared/hooks/useAppTheme';
import AppErrorBoundary from '@client/shared/ui/AppErrorBoundary';
import './styles/globals.css';
import { applyViewportDensity, getViewportDensity } from '@client/shared/hooks/useMediaQuery';
import { initializeI18n } from '@client/shared/i18n';
import { PromptBarProvider, type PromptBarBindings } from '@client/shared/prompt-bar/PromptBarProvider';
import { AgentBatchProvider } from '@client/shared/agent/AgentBatchProvider';
import { agentBatchBindings } from './store/agentBatchAdapter';

const promptBarBindings: PromptBarBindings = {
  useSelection: useAppStore,
  readState: useAppStore.getState,
  patchDraft: patch => useAppStore.setState(patch),
};

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 30_000,
      refetchOnWindowFocus: true,
      retry: 1,
    },
  },
});

const stopWorkspaceCache = subscribeSignedInWorkspace(previous => {
  queryClient.removeQueries({ queryKey: assetHistoryKey(previous), exact: true });
  const store = useAppStore.getState();
  if (store.previewTask) store.setPreviewTask(null);
});
if (import.meta.hot) import.meta.hot.dispose(stopWorkspaceCache);

export function AppProviders({ children }: { children: ReactNode }) {
  return (
    <QueryClientProvider client={queryClient}>
      <AppThemeProvider>
        <PromptBarProvider value={promptBarBindings}>
          <AgentBatchProvider value={agentBatchBindings}>{children}</AgentBatchProvider>
        </PromptBarProvider>
      </AppThemeProvider>
    </QueryClientProvider>
  );
}

export { queryClient };

// Route chunks recover through lazyWithRetry. Optional downloads (such as languages)
// report failure at their caller; they must not reload the page and interrupt drafts.

applyViewportDensity(getViewportDensity());

configureBrowserRuntime({
  storage: window.localStorage,
  fetch: window.fetch.bind(window),
});
removeRetiredMiniMaxProvider();
removeRetiredModelBindings();
migrateLegacyMetasoProvider();
backfillQianwenImagePresets();

const storeBootstrap = bootstrapAppStore(useAppStore);
if (import.meta.hot) import.meta.hot.dispose(() => storeBootstrap.dispose());
if (import.meta.env.DEV) (window as { useAppStore?: typeof useAppStore }).useAppStore = useAppStore;

const appTree = (
  <AppErrorBoundary className="min-h-dvh">
    <AppProviders>
      <App />
    </AppProviders>
  </AppErrorBoundary>
);

void initializeI18n().then(() => {
  createRoot(document.getElementById('root')!).render(
    import.meta.env.DEV ? <StrictMode>{appTree}</StrictMode> : appTree,
  );
});
