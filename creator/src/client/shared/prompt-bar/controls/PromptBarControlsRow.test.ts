import { createElement, createRef } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { configureBrowserRuntime } from '@client/shared/config/runtime';
import type { DropdownMenuState } from '../hooks/usePromptActionBar';
import type { usePromptBarMedia } from '../hooks/usePromptBarMedia';
import { PromptBarControlsRow, type PromptBarControlsRowProps } from './PromptBarControlsRow';
import { PromptBarProvider } from '../PromptBarProvider';
import { useAppStore } from '@client/store';

function controlsElement(props: PromptBarControlsRowProps) {
  return createElement(PromptBarProvider, { value: {
    useSelection: useAppStore,
    readState: useAppStore.getState,
    patchDraft: patch => useAppStore.setState(patch),
  } }, createElement(PromptBarControlsRow, props));
}

const data = new Map<string, string>();
const storage = {
  getItem: (key: string) => data.get(key) ?? null,
  setItem: (key: string, value: string) => { data.set(key, value); },
  removeItem: (key: string) => { data.delete(key); },
};

const closedMenu = (): DropdownMenuState => ({
  isOpen: false,
  setIsOpen: vi.fn(),
  ref: createRef(),
  toggle: vi.fn(),
  close: vi.fn(),
});

const stubMedia = (): ReturnType<typeof usePromptBarMedia> => ({
  showAtMenu: false,
  setShowAtMenu: vi.fn(),
  atMenuTrigger: null,
  setAtMenuTrigger: vi.fn(),
  atMenuQuery: '',
  setAtMenuQuery: vi.fn(),
  cursorPosition: 0,
  setCursorPosition: vi.fn(),
  atMenuRef: createRef(),
  atMenuButtonRef: createRef(),
  allSubjects: [],
  activeSubjects: [],
  handleSelectSubject: vi.fn(),
  fileInputRef: createRef(),
  createSubjectInputRef: createRef(),
  refImagesContainerRef: createRef(),
  isDragging: false,
  readingFiles: false,
  attachmentErrors: [],
  dismissAttachmentErrors: vi.fn(),
  skillUploadIssue: null,
  clearSkillUploadIssue: vi.fn(),
  isExpandedRefImages: false,
  setIsExpandedRefImages: vi.fn(),
  dropZoneProps: {},
  handleFileUpload: vi.fn(),
  handleCreateSubject: vi.fn(),
  handlePasteFiles: vi.fn(),
  handleRemoveRefImage: vi.fn(),
  handleClearAllRefImages: vi.fn(),
  clearAudioReferences: vi.fn(),
  handleMouseEnterRefImages: vi.fn(),
  handleMouseLeaveRefImages: vi.fn(),
  resolveMediaFile: vi.fn(),
  resolveMediaKind: vi.fn(),
} as unknown as ReturnType<typeof usePromptBarMedia>);

function baseProps(quickGenMode: PromptBarControlsRowProps['quickGenMode']): PromptBarControlsRowProps {
  return {
    isUp: false,
    quickGenMode,
    isDepthMode: false,
    modeMenu: closedMenu(),
    modeButtonClass: '',
    handleModeSwitch: vi.fn(),
    modelMenu: closedMenu(),
    activeVideoModelObj: { id: 'v1', name: 'Video' },
    activeImageModelObj: { id: 'i1', name: 'Image' },
    availableVideoModels: [],
    availableImageModels: [],
    quickVideoModel: 'v1',
    quickModel: 'i1',
    quickAudioModel: 'a1',
    setQuickAudioModel: vi.fn(),
    quickVideoDuration: 5,
    setQuickVideoModel: vi.fn(),
    setQuickVideoDuration: vi.fn(),
    setQuickModel: vi.fn(),
    quickDepthStyle: 'cinematic' as PromptBarControlsRowProps['quickDepthStyle'],
    setQuickDepthStyle: vi.fn(),
    depthStyleMenu: closedMenu(),
    quickDepthQuality: 'standard' as PromptBarControlsRowProps['quickDepthQuality'],
    setQuickDepthQuality: vi.fn(),
    depthQualityMenu: closedMenu(),
    videoRefModeMenu: closedMenu(),
    activeVideoRefModeObj: { id: 'auto', label: '智能', description: '' } as unknown as PromptBarControlsRowProps['activeVideoRefModeObj'],
    effectiveVideoMode: 'auto',
    hasVideoReferences: false,
    setQuickVideoRefMode: vi.fn(),
    aspectMenu: closedMenu(),
    activeVideoRatioObj: { id: '16:9', label: '16:9' } as unknown as PromptBarControlsRowProps['activeVideoRatioObj'],
    quickVideoResolution: '1080p',
    quickVideoCount: 1,
    activeImageRatioObj: { id: '1:1', label: '1:1', w: 1024, h: 1024 } as unknown as PromptBarControlsRowProps['activeImageRatioObj'],
    quickQuality: 'medium',
    quickCount: 1,
    quickVideoAspectId: '16:9',
    setQuickVideoAspectId: vi.fn(),
    setQuickVideoResolution: vi.fn(),
    setQuickVideoCount: vi.fn(),
    quickAspectId: '1:1',
    setQuickAspectId: vi.fn(),
    setQuickQuality: vi.fn(),
    setQuickCount: vi.fn(),
    currentW: 1024,
    currentH: 1024,
    durationMenu: closedMenu(),
    videoDurationBounds: { min: 4, max: 15 },
    quickPrompt: '',
    media: stubMedia(),
    richInputRef: createRef(),
    handleSendPrompt: vi.fn(),
    canSend: true,
    isSubmitting: false,
  };
}

beforeEach(() => {
  data.clear();
  configureBrowserRuntime({ storage });
  vi.stubGlobal('window', {
    localStorage: storage,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    dispatchEvent: vi.fn(),
  });
  vi.stubGlobal('localStorage', storage);
});

afterEach(() => {
  configureBrowserRuntime({ storage: null });
  vi.unstubAllGlobals();
});

describe('PromptBarControlsRow', () => {
  it('omits the extra bottom upload button and orders controls as mode -> skills -> mention', () => {
    const html = renderToStaticMarkup(controlsElement(baseProps('agent')));

    expect(html).not.toContain('上传素材');
    expect(html).not.toContain('本地上传');
    expect(html).not.toContain('历史或资产');

    const modePos = html.indexOf('Agent模式');
    const skillsPos = html.indexOf('选择或管理创作技能');
    const atPos = html.indexOf('引用角色与素材');

    expect(modePos).toBeGreaterThan(-1);
    expect(skillsPos).toBeGreaterThan(modePos);
    expect(atPos).toBeGreaterThan(skillsPos);
    expect(html).not.toContain('创作设置');
  });

  it('renders the creation settings button between skills and mention when skillSettings is provided', () => {
    const html = renderToStaticMarkup(
      controlsElement({
        ...baseProps('agent'),
        skillSettings: {
          skillTitle: '人物三视图',
          slots: [
            {
              id: 'visualStyle',
              label: '画风锁定',
              defaultValue: '超写实商业美妆真人',
              placeholder: '选择目标画风母版',
              hint: '切换渲染语言',
              kind: 'select',
              options: ['超写实商业美妆真人', '日系动漫二次元'],
              buildInstruction: (value: string) => `【强指令·画风锁定】${value}。`,
            },
          ],
          quickPrompt: '#[skill:人物三视图] 【强指令·画风锁定】日系动漫二次元。 ',
          onUpdatePrompt: vi.fn(),
        },
      }),
    );

    const modePos = html.indexOf('Agent模式');
    const settingsPos = html.indexOf('创作设置');
    const skillsPos = html.indexOf('选择或管理创作技能');
    const atPos = html.indexOf('引用角色与素材');
    expect(modePos).toBeGreaterThan(-1);
    expect(skillsPos).toBeGreaterThan(modePos);
    expect(settingsPos).toBeGreaterThan(skillsPos);
    expect(atPos).toBeGreaterThan(settingsPos);
  });

  it('keeps @ visible after skills in image and video modes', () => {
    for (const mode of ['image', 'video'] as const) {
      const html = renderToStaticMarkup(controlsElement(baseProps(mode)));
      const modePos = html.indexOf(mode === 'image' ? '图片生成' : '视频生成');
      const skillsPos = html.indexOf('选择或管理创作技能');
      const atPos = html.indexOf('引用角色与素材');
      expect(skillsPos).toBeGreaterThan(modePos);
      expect(atPos).toBeGreaterThan(skillsPos);
    }
  });
});
