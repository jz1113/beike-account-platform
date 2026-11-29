import { create, type StateCreator } from 'zustand';
import { normalizeCollectedProductImages } from '@shared/domain/collection/productImages';
import { normalizeAppView, isAppView, requestEcommerceCanvas } from './appView';
import { createHomeSlice } from './homeSlice';
import { createGenerateSlice } from './generateSlice';
import { createAssistantSlice } from './assistantSlice';
import { createAssistantSkillSlice } from './assistantSkillSlice';
import type { AppState, ProductImage, ViewSlice, WorkshopSlice } from '@client/store/types';

export const createWorkshopSlice: StateCreator<AppState, [], [], WorkshopSlice> = (set, get) => ({
  product: null,
  images: [],

  setProductData: (product, imagesInput) => {
    const { mainImgs, skuImgs, descImgs, coverImg } = normalizeCollectedProductImages({
      product: product ? { ...product } : {}, images: imagesInput,
    });
    const formattedImages: ProductImage[] = [
      ...mainImgs.map(url => ({ url, type: 'main' as const, selected: false })),
      ...skuImgs.map(url => ({ url, type: 'sku' as const, selected: false })),
      ...descImgs.map(url => ({ url, type: 'detail' as const, selected: false })),
    ];
    const cleanProduct = product ? { ...product, picUrl: coverImg } : null;
    const firstImg = formattedImages[0]?.url || null;

    set({
      product: cleanProduct,
      images: formattedImages,
      quickRefImage: firstImg || get().quickRefImage,
    });
    requestEcommerceCanvas();
  },
});

const createViewSlice: StateCreator<AppState, [], [], ViewSlice> = (set, get) => ({
  currentView: typeof window === 'undefined' ? 'home' : normalizeAppView(new URLSearchParams(window.location.search).get('view')) ?? 'home',
  previousView: null,
  setCurrentView: (currentView) => {
    if (!isAppView(currentView)) currentView = 'home';
    const prev = get().currentView;
    if (prev === currentView) return;
    set({
      currentView,
      previousView: currentView !== 'settings' && prev !== 'settings' ? prev : get().previousView,
    });
  },
  navigateToSettings: (section?: string) => {
    if (section && typeof window !== 'undefined') {
      try {
        window.localStorage.setItem('beike.settings.pendingSection', section);
      } catch {
        // 忽略无存储权限环境
      }
    }
    const current = get().currentView;
    if (current !== 'settings') {
      set({ previousView: current, currentView: 'settings' });
    }
  },
  backFromSettings: () => {
    const target = get().previousView || 'home';
    set({ currentView: target === 'settings' ? 'home' : target });
  },
});

export const useAppStore = create<AppState>()((...a) => ({
  ...createViewSlice(...a),
  ...createHomeSlice(...a),
  ...createGenerateSlice(...a),
  ...createWorkshopSlice(...a),
  ...createAssistantSlice(...a),
  ...createAssistantSkillSlice(...a),
}));

// Audio is a text-only view of the same draft. Reads started in a media mode can still finish there.
useAppStore.subscribe((state, previous) => {
  const changedMediaMode = state.quickGenMode !== previous.quickGenMode
    && state.quickGenMode !== 'audio' && previous.quickGenMode !== 'audio';
  if (state.currentSessionId !== previous.currentSessionId
    || changedMediaMode || state.quickVideoRefMode !== previous.quickVideoRefMode) {
    state.invalidatePromptAttachments();
  }
});

export type { AppView } from './appView';
export { normalizeAppView, isAppView } from './appView';

export type {
  AppState,
  ViewSlice,
  HomeSlice,
  GenerateSlice,
  WorkshopSlice,
  AssistantSlice,
  ProductImage,
  ProductData,
  GenerationTask,
  ChatSession,
  MediaAttachment,
  ProductWidgetData,
  AssistantMessage,
  AssistantSession,
} from '@client/store/types';

export {
  sanitizeAssistantSessions,
  persistAssistantSessions,
  persistDrawingStateToStorage,
} from './persist/index';
