import { describe, expect, it } from 'vitest';
import {
  buildUseAsReferencePatch,
  clampContextMenuPosition,
  cleanOriginalMediaUrl,
  isExcludedBrandOrUiUrl,
  parseContextMediaDataset,
  resolveDeleteStrategy,
  resolveHomeShowcaseState,
  resolveViewAfterUseAsReference,
  shouldBlockContextMenuForInteractiveControl,
  shouldIgnoreDetectedMediaElement,
  type ReferenceDraftSnapshot,
} from './contextMenuActions';

function baseDraft(overrides: Partial<ReferenceDraftSnapshot> = {}): ReferenceDraftSnapshot {
  return {
    quickGenMode: 'image',
    quickRefImages: [],
    quickVideoRefMode: 'omni',
    quickVideoFirstFrame: null,
    quickVideoLastFrame: null,
    quickVideoMultiFrames: [],
    ...overrides,
  };
}

describe('cleanOriginalMediaUrl', () => {
  it('保留直链与普通相对路径不变', () => {
    expect(cleanOriginalMediaUrl('  https://cdn.example.com/a.png  ')).toBe('https://cdn.example.com/a.png');
    expect(cleanOriginalMediaUrl('/generated/demo.mp4')).toBe('/generated/demo.mp4');
  });

  it('递归解包 proxy-image 与 proxy-video 代理地址', () => {
    const wrappedImg = '/api/system/proxy-image?url=https%3A%2F%2Foss.example.com%2Fpic.webp&w=640';
    const wrappedVideo = `/api/system/proxy-video?url=${encodeURIComponent(
      'https://oss.example.com/clip.mp4',
    )}&asVideo=true`;
    const doubleWrapped = `/api/system/proxy-image?url=${encodeURIComponent(wrappedVideo)}`;

    expect(cleanOriginalMediaUrl(wrappedImg)).toBe('https://oss.example.com/pic.webp');
    expect(cleanOriginalMediaUrl(wrappedVideo)).toBe('https://oss.example.com/clip.mp4');
    expect(cleanOriginalMediaUrl(doubleWrapped)).toBe('https://oss.example.com/clip.mp4');
  });
});

describe('isExcludedBrandOrUiUrl & shouldIgnoreDetectedMediaElement', () => {
  it('排除品牌 Logo、Favicon 与 SVG 占位图', () => {
    expect(isExcludedBrandOrUiUrl('/app_logo.png')).toBe(true);
    expect(isExcludedBrandOrUiUrl('https://host.local/app_logo.png?t=1')).toBe(true);
    expect(isExcludedBrandOrUiUrl('/favicon-32x32.png')).toBe(true);
    expect(isExcludedBrandOrUiUrl('data:image/svg+xml;utf8,<svg></svg>')).toBe(true);
    expect(isExcludedBrandOrUiUrl('/uploads/cover.png')).toBe(false);
  });

  it('无显式触发器时过滤 aria-hidden 或小尺寸装饰图，显式触发器放行卡片缩略图', () => {
    expect(
      shouldIgnoreDetectedMediaElement({
        url: '/uploads/a.png',
        hasNoContextMenuAncestor: true,
        hasExplicitTrigger: true,
        ariaHidden: false,
      }),
    ).toBe(true);

    expect(
      shouldIgnoreDetectedMediaElement({
        url: '/uploads/a.png',
        hasNoContextMenuAncestor: false,
        hasExplicitTrigger: false,
        ariaHidden: true,
        width: 300,
        height: 300,
      }),
    ).toBe(true);

    expect(
      shouldIgnoreDetectedMediaElement({
        url: '/uploads/icon.png',
        hasNoContextMenuAncestor: false,
        hasExplicitTrigger: false,
        ariaHidden: false,
        width: 28,
        height: 28,
      }),
    ).toBe(true);

    expect(
      shouldIgnoreDetectedMediaElement({
        url: '/uploads/card.png',
        hasNoContextMenuAncestor: false,
        hasExplicitTrigger: true,
        ariaHidden: false,
        width: 36,
        height: 36,
      }),
    ).toBe(false);
  });
});

describe('shouldBlockContextMenuForInteractiveControl', () => {
  it('仅对普通按钮及卡片内部子操作按钮阻止，对媒体卡片触发按钮本身放行', () => {
    expect(
      shouldBlockContextMenuForInteractiveControl({
        hasMediaTrigger: false,
        isInteractiveControl: true,
        interactiveIsTriggerItself: false,
      }),
    ).toBe(true);

    expect(
      shouldBlockContextMenuForInteractiveControl({
        hasMediaTrigger: true,
        isInteractiveControl: true,
        interactiveIsTriggerItself: false,
      }),
    ).toBe(true);

    expect(
      shouldBlockContextMenuForInteractiveControl({
        hasMediaTrigger: true,
        isInteractiveControl: true,
        interactiveIsTriggerItself: true,
      }),
    ).toBe(false);
  });
});

describe('parseContextMediaDataset', () => {
  it('正确解析合法元数据并过滤无效来源', () => {
    expect(
      parseContextMediaDataset({
        contextMediaUrl: ' /uploads/one.png ',
        contextMediaType: 'image',
        contextMediaId: 'task-1',
        contextMediaSource: 'assets',
        contextMediaBuiltIn: 'true',
        contextMediaHomePublished: 'false',
        contextMediaProjectId: 'proj-1',
        contextMediaNodeId: 'node-9',
      }),
    ).toEqual({
      url: '/uploads/one.png',
      mediaType: 'image',
      alt: undefined,
      dbId: 'task-1',
      prompt: undefined,
      title: undefined,
      builtIn: true,
      homePublished: false,
      source: 'assets',
      canvasProjectId: 'proj-1',
      nodeId: 'node-9',
    });

    const invalid = parseContextMediaDataset({
      contextMediaType: 'audio',
      contextMediaSource: 'unknown',
    });
    expect(invalid.mediaType).toBeUndefined();
    expect(invalid.source).toBeUndefined();
  });
});

describe('buildUseAsReferencePatch & resolveViewAfterUseAsReference', () => {
  it('图片模式下追加图片并去重，音频/深度模式下切换回图片模式', () => {
    expect(
      buildUseAsReferencePatch(baseDraft({ quickRefImages: ['/a.png'] }), '/b.png', 'image'),
    ).toEqual({
      quickGenMode: 'image',
      quickRefImages: ['/a.png', '/b.png'],
      quickRefImage: '/a.png',
    });

    expect(
      buildUseAsReferencePatch(baseDraft({ quickGenMode: 'audio', quickRefImages: ['/a.png'] }), '/a.png', 'image'),
    ).toEqual({
      quickGenMode: 'image',
      quickRefImages: ['/a.png'],
      quickRefImage: '/a.png',
    });
  });

  it('视频素材或当前为视频首尾帧模式时，保留已有帧并切至 video omni 模式', () => {
    expect(
      buildUseAsReferencePatch(
        baseDraft({ quickGenMode: 'image', quickRefImages: ['/frame.png'] }),
        '/clip.mp4',
        'video',
      ),
    ).toEqual({
      quickGenMode: 'video',
      quickVideoRefMode: 'omni',
      quickRefImages: ['/frame.png', '/clip.mp4'],
      quickRefImage: '/frame.png',
    });

    expect(
      buildUseAsReferencePatch(
        baseDraft({
          quickGenMode: 'video',
          quickVideoRefMode: 'first_last_frame',
          quickVideoFirstFrame: '/first.png',
          quickVideoLastFrame: '/last.png',
        }),
        '/extra.png',
        'image',
      ),
    ).toEqual({
      quickGenMode: 'video',
      quickVideoRefMode: 'omni',
      quickRefImages: ['/first.png', '/last.png', '/extra.png'],
      quickRefImage: '/first.png',
    });
  });

  it('根据当前视图与首页创作区可见性决定跳转策略', () => {
    expect(resolveViewAfterUseAsReference('generate', false)).toBe('stay');
    expect(resolveViewAfterUseAsReference('home', true)).toBe('stay');
    expect(resolveViewAfterUseAsReference('home', false)).toBe('generate');
    expect(resolveViewAfterUseAsReference('assets', true)).toBe('generate');
  });
});

describe('resolveHomeShowcaseState & resolveDeleteStrategy', () => {
  it('正确计算首页展示状态：内置未追加为已展示禁用，个人已发布为可取消', () => {
    expect(
      resolveHomeShowcaseState(
        { url: '/seed.jpg', mediaType: 'image', builtIn: true, source: 'home' },
        false,
      ),
    ).toEqual({ mode: 'already-built-in', published: true, disabled: true });

    expect(
      resolveHomeShowcaseState(
        { url: '/mine.png', mediaType: 'image', builtIn: false, source: 'home' },
        true,
      ),
    ).toEqual({ mode: 'unpublish', published: true, disabled: false });

    expect(
      resolveHomeShowcaseState({ url: '/new.png', mediaType: 'image', source: 'generate' }, false),
    ).toEqual({ mode: 'publish', published: false, disabled: false });
  });

  it('针对内置作品、任务记录、画布节点与首页个人展示卡生成安全删除策略', () => {
    // 静态内置作品与未知来源 DOM 图片不可删除
    expect(
      resolveDeleteStrategy('/seed.jpg', { url: '/seed.jpg', mediaType: 'image', builtIn: true, source: 'home' }, false),
    ).toEqual({ kind: 'none' });
    expect(
      resolveDeleteStrategy('/avatar.png', { url: '/avatar.png', mediaType: 'image', source: 'dom' }, false),
    ).toEqual({ kind: 'none' });

    // 含 dbId 的创作或资产记录
    expect(
      resolveDeleteStrategy(
        '/gen/1.png',
        { url: '/gen/1.png', mediaType: 'image', dbId: 'db-123', source: 'assets' },
        true,
      ),
    ).toEqual({ kind: 'generation', ids: ['db-123'], urls: ['/gen/1.png'], clearHomeShowcase: true });

    // 无 dbId 的画布节点资产
    expect(
      resolveDeleteStrategy(
        '/canvas/node.png',
        {
          url: '/canvas/node.png',
          mediaType: 'image',
          canvasProjectId: 'proj-1',
          nodeId: 'n-2',
          source: 'assets',
        },
        false,
      ),
    ).toEqual({ kind: 'canvas-node', projectId: 'proj-1', nodeId: 'n-2' });

    // 首页中用户自行发布的展示卡片（无 dbId）仅取消首页展示
    expect(
      resolveDeleteStrategy(
        '/home/mine.mp4',
        { url: '/home/mine.mp4', mediaType: 'video', homePublished: true, source: 'home' },
        true,
      ),
    ).toEqual({ kind: 'home-showcase', url: '/home/mine.mp4' });

    // 生成/资产/灯箱记录仅有 URL 无 dbId 时，也按 URL tombstone 删除生成记录
    expect(
      resolveDeleteStrategy('/gen/local.png', { url: '/gen/local.png', mediaType: 'image', source: 'generate' }, false),
    ).toEqual({ kind: 'generation', ids: [], urls: ['/gen/local.png'], clearHomeShowcase: false });
  });
});

describe('clampContextMenuPosition', () => {
  it('菜单靠近右下边界时自动回退且保留内边距', () => {
    const pos = clampContextMenuPosition({
      x: 1200,
      y: 720,
      menuType: 'image',
      viewportWidth: 1280,
      viewportHeight: 800,
    });
    expect(pos.x).toBeLessThanOrEqual(1280 - 204 - 12);
    expect(pos.y).toBeLessThanOrEqual(800 - 228 - 12);

    const neg = clampContextMenuPosition({
      x: -20,
      y: -10,
      menuType: 'selection',
      viewportWidth: 800,
      viewportHeight: 600,
    });
    expect(neg).toEqual({ x: 12, y: 12 });
  });
});
