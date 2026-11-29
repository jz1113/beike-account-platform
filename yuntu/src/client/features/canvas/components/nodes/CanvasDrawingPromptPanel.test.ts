import { createElement, type ReactNode } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import { CanvasDrawingPromptPanel } from './CanvasDrawingPromptPanel';
import { buildQuickCanvasNode } from "../../application/canvasQuickNode";

vi.mock('@client/shared/prompt-bar/PromptBarProvider', () => ({
  usePromptBarBindings: () => ({ useSelection: () => vi.fn() }),
}));

vi.mock('../editor/CanvasNodeMenu', () => ({
  CanvasEditorExpandButton: () => createElement('button', { type: 'button' }),
  CanvasDrawingEditor: ({ children, className, 'aria-label': ariaLabel }: {
    children?: ReactNode;
    className?: string;
    'aria-label'?: string;
  }) => createElement('div', { 'data-canvas-node-editor': true, className, 'aria-label': ariaLabel }, children),
}));

vi.mock('../../store/useCanvasStore', () => ({
  useCanvasStore: Object.assign(
    (select: (state: { updateNode: () => void; addEdge: () => void; projects: [] }) => unknown) =>
      select({ updateNode: vi.fn(), addEdge: vi.fn(), projects: [] }),
    { getState: () => ({ addNode: vi.fn(), addEdge: vi.fn(), selectNode: vi.fn() }) },
  ),
}));

vi.mock('../video/StudioStoryboardDialog', () => ({
  VideoPromptOptimizationDetails: () => null,
}));

const noop = () => {};

describe('CanvasDrawingPromptPanel 对标图1外观与有效功能测试', () => {
  it('空视频节点（含首帧模式与全能参考）不提前显示黄色报错条且提交按钮保持可点击，无伪功能与多余胶囊', () => {
    const firstFrameVideo = buildQuickCanvasNode('video-generation', { x: 400, y: 300 }, { id: 'vid-1' });
    firstFrameVideo.drawing = {
      ...firstFrameVideo.drawing!,
      model: 'doubao-seedance-2.5',
      refMode: 'first_frame',
    };

    const html = renderToStaticMarkup(
      createElement(CanvasDrawingPromptPanel, {
        editorAnchor: { current: null },
        node: firstFrameVideo,
        projectId: 'proj-1',
        nodes: [firstFrameVideo],
        isVideo: true,
        config: firstFrameVideo.drawing!,
        models: [{ id: 'doubao-seedance-2.5', name: 'Seedance 2.5', modelId: 'doubao-seedance-2.5' }],
        selectedModel: 'doubao-seedance-2.5',
        videoModel: 'doubao-seedance-2.5',
        videoMode: 'first_frame',
        duration: 5,
        busy: false,
        uploading: false,
        recovering: false,
        optimizing: false,
        error: '',
        refs: [],
        referenceNames: [],
        linkedNodes: [],
        linkedTextNodes: [],
        onChangeConfig: noop,
        onUploadFiles: noop,
        onMoveMediaRef: noop,
        onCancelOptimize: noop,
        onOptimize: noop,
        onGenerate: noop,
      }),
    );

    expect(html).toContain('data-reference-add-trigger="true"');
    expect(html).toContain('描述画面或镜头，输入 @ 引用素材');
    expect(html).toMatch(/data-gen-dropdown-type="video-mode"[^>]*>[\s\S]*?首帧生视频/);
    expect(html).toContain('自适应 · 480p · 5s · 1个');
    expect(html).toContain('class="qiaodoumayi-gen-submit cursor-pointer"');
    expect(html).not.toMatch(/class="qiaodoumayi-gen-submit[^"]*"[^>]*disabled/);
    expect(html).not.toContain('首帧模式需要一张图片');
    expect(html).not.toContain('role="status"');
    expect(html).not.toContain('总字数');
    expect(html).not.toContain('>特效<');
    expect(html).not.toContain('>运镜<');
    expect(html).not.toContain('aria-label="画布参考"');
    expect(html).not.toContain('>角色库<');
    expect(html).not.toContain('语音');
  });

  it('全能参考默认视频节点展示精简工具栏，并在点击提交校验失败时才展示错误提示', () => {
    const omniVideo = buildQuickCanvasNode('video-generation', { x: 400, y: 300 }, { id: 'vid-2' });
    omniVideo.drawing = {
      ...omniVideo.drawing!,
      model: 'doubao-seedance-2.5',
    };

    const html = renderToStaticMarkup(
      createElement(CanvasDrawingPromptPanel, {
        editorAnchor: { current: null },
        node: omniVideo,
        projectId: 'proj-1',
        nodes: [omniVideo],
        isVideo: true,
        config: omniVideo.drawing!,
        models: [{ id: 'doubao-seedance-2.5', name: 'Seedance 2.5', modelId: 'doubao-seedance-2.5' }],
        selectedModel: 'doubao-seedance-2.5',
        videoModel: 'doubao-seedance-2.5',
        videoMode: 'omni',
        duration: 5,
        busy: false,
        uploading: false,
        recovering: false,
        optimizing: false,
        error: '请输入描述你想生成的视频提示词或上传参考素材',
        refs: [],
        referenceNames: [],
        linkedNodes: [],
        linkedTextNodes: [],
        onChangeConfig: noop,
        onUploadFiles: noop,
        onMoveMediaRef: noop,
        onCancelOptimize: noop,
        onOptimize: noop,
        onGenerate: noop,
      }),
    );

    expect(html).toMatch(/data-gen-dropdown-type="video-mode"[^>]*>[\s\S]*?全能参考/);
    expect(html).toContain('自适应 · 480p · 5s · 1个');
    expect(html).toMatch(/aria-label="影视指导"[^>]*aria-expanded="false"/);
    expect(html).not.toContain('aria-label="摄影指导"');
    expect(html).toContain('aria-label="优化提示词"');
    expect(html).toContain('role="status"');
    expect(html).toContain('请输入描述你想生成的视频提示词或上传参考素材');
  });

  it('绘图节点默认只显示收起的影视指导入口', () => {
    const imageNode = buildQuickCanvasNode('image-generation', { x: 200, y: 200 }, { id: 'img-1' });
    imageNode.drawing = {
      ...imageNode.drawing!,
      model: 'nano-banana-2',
    };

    const renderNode = (node: typeof imageNode) => renderToStaticMarkup(
      createElement(CanvasDrawingPromptPanel, {
        editorAnchor: { current: null },
        node,
        projectId: 'proj-1',
        nodes: [node],
        isVideo: false,
        config: node.drawing!,
        models: [{ id: 'nano-banana-2', name: 'Nano Banana 2', modelId: 'nano-banana-2' }],
        selectedModel: 'nano-banana-2',
        videoModel: '',
        videoMode: 'omni',
        duration: 5,
        busy: false,
        uploading: false,
        recovering: false,
        optimizing: false,
        error: '',
        refs: [],
        referenceNames: [],
        linkedNodes: [],
        linkedTextNodes: [],
        onChangeConfig: noop,
        onUploadFiles: noop,
        onMoveMediaRef: noop,
        onCancelOptimize: noop,
        onOptimize: noop,
        onGenerate: noop,
      }),
    );

    const html = renderNode(imageNode);
    expect(html).toContain('aria-label="预设提示词"');
    const cover = { ...imageNode, studioRaw: { type: 'gen-image', id: imageNode.id, settings: { beikeCoverExportRatio: '4:3' } } };
    expect(renderNode(cover)).not.toContain('aria-label="预设提示词"');
    const portrait = { ...imageNode, title: '人像质感调节' };
    expect(renderNode(portrait)).toContain('data-portrait-texture-chip="true"');
    expect(renderNode({ ...portrait, drawing: { ...portrait.drawing!, portraitTexture: { isActive: false } } }))
      .not.toContain('data-portrait-texture-chip="true"');
    expect(html).toContain('data-reference-add-trigger="true"');
    expect(html).toContain('描述画面或镜头，输入 @ 引用素材');
    expect(html).toMatch(/aria-label="影视指导"[^>]*aria-expanded="false"/);
    expect(html).not.toContain('aria-label="摄影指导"');
    expect(html).not.toContain('data-photography-control="camera"');
    expect(html).toContain('class="qiaodoumayi-gen-submit cursor-pointer"');
    expect(html).not.toContain('总字数');
    expect(html).not.toContain('>词库<');
    expect(html).not.toContain('>特效<');
    expect(html).not.toContain('>角色库<');
  });
});
