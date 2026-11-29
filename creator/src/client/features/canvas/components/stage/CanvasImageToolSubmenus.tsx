import React, { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import {
  Box,
  ChevronDown,
  ChevronRight,
  FastForward,
  Grid3X3,
  LayoutGrid,
  MountainSnow,
  Rewind,
  ScanFace,
  SunMedium,
  Table2,
  UserCog,
  UserRound,
  X,
} from 'lucide-react';
import { useAppTheme } from '@client/shared/hooks/useAppTheme';
import { useI18n, type TranslationSchema } from '@client/shared/i18n';
import { useCanvasStore } from '../../store/useCanvasStore';
import type { CanvasNode } from '../../model/types';

export { runCanvasQuickGridSplit, CanvasQuickSplitSubmenu } from "./CanvasQuickGridSplit";

type GridMessages = TranslationSchema['canvasNodes']['grids'];

export interface CanvasGridSkillPreset {
  id: Exclude<keyof GridMessages, 'title' | 'quickSplit' | 'selectSize' | 'size' | 'removePreset'>;
  label: string;
  aspect: '1:1' | '16:9';
  dividerBefore?: boolean;
  prompt: string;
}

/**
 * Liblib Canvas 九宫格 / 设定图 / 画面推演 11 项专业 Skill 预设与内置提示词
 */
const CANVAS_GRID_SKILL_PRESETS: CanvasGridSkillPreset[] = [
  {
    id: 'multi-camera-9grid',
    label: '多机位九宫格',
    aspect: '1:1',
    prompt:
      '参考 @图片1 的人物/主体形象、服装材质与环境光影，生成一张 3×3 多机位九宫格联系表（Multi-Camera 9-Grid Contact Sheet）。包含 9 个不同景别与机位角度：1.正面中景、2.侧面特写、3.高机位俯拍全景、4.低机位仰拍、5.三分之四侧脸近景、6.过肩镜头、7.背面全身、8.局部细节微距、9.动态抓拍镜头。严格保持主体身份、五官特征、服饰与色调在全部 9 个镜头中高度一致，网格排版整齐无边框重叠。',
  },
  {
    id: 'character-three-view',
    label: '角色三视图',
    aspect: '16:9',
    prompt:
      '严格参考 @图片1 锁定同一角色的面部五官骨相、妆容、发型发色与整套服装配饰，生成固定 16:9 横版、1×4 水平等宽四格无边框纯白无缝背景（#FFFFFF）人物设定板。从左至右依次为：1.正面全身平视自然站姿、2.严格左侧90度正侧面全身、3.严格180度正背面全身（背对镜头不回头，合理补全背面衣摆与鞋跟）、4.正面平视头肩脸部特写（完整清晰展示发际线、五官妆容及头饰颈部配饰细节）。前三格全身头顶与鞋底水平基线严格对齐、完整入画留安全边距，人物绝不跨格，无分割黑线、无文字水印，正交中长焦无透视畸变。',
  },
  {
    id: 'character-design-sheet',
    label: '角色设定图',
    aspect: '16:9',
    prompt:
      '参考 @图片1 的角色，生成完整角色概念设定图（Character Concept Design Sheet）。画面包含：左侧全身主视觉立绘，右侧排布角色正侧面结构展示、4 种核心面部表情特写（喜悦、严肃、惊讶、沉思）以及关键服装道具与材质细节拆解图。保持角色面部特征、色彩体系与画风高度统一，专业美术设定集排版。',
  },
  {
    id: 'character-face-three-view',
    label: '角色脸部三视图',
    aspect: '16:9',
    prompt:
      '参考 @图片1 的角色面部特征，生成角色脸部三视图（Facial Turnaround Sheet：正脸 0° Front、斜侧脸 45° Three-Quarter、正侧脸 90° Profile）。三个头部视角水平等高排列，五官比例、骨相轮廓、眉眼间距、鼻梁弧度、唇形与发型发际线细节高度一致，柔和均匀影棚布光，高精皮肤纹理与眼神光，纯净浅灰背景。',
  },
  {
    id: 'story-progression-4grid',
    label: '剧情推演四宫格',
    aspect: '16:9',
    prompt:
      '参考 @图片1 的角色、场景与故事氛围，生成 2×2 剧情推演四宫格分镜图（2×2 Sequential Narrative Storyboard）。按「起、承、转、合」四个连续时间节点推进画面叙事：第 1 格承接原图情境，第 2 格动作或冲突展开，第 3 格情绪与戏剧张力高潮，第 4 格关键转折或余韵收尾。保持人物造型、环境空间与电影级色调在四格中连贯统一。',
  },
  {
    id: 'scene-design-sheet',
    label: '场景设定图',
    aspect: '16:9',
    prompt:
      '参考 @图片1 的环境风格与空间美学，生成完整场景概念设定图（Environment Concept Design Sheet）。包含：主视角全景概念图、空间平面布局与动线示意、关键建筑或室内陈设结构拆解、昼夜/冷暖光影氛围小稿以及核心材质表面细节放大图。保持建筑语言、透视尺度与光影美学高度统一。',
  },
  {
    id: 'product-design-sheet',
    label: '产品设定图',
    aspect: '16:9',
    prompt:
      '参考 @图片1 的产品造型与工业设计语言，生成专业工业产品设定图（Product Industrial Design Sheet）。画面包含：主视角立体渲染图、正/侧/顶正交三视图、关键结构爆炸拆解图（Exploded View）以及表面材质工艺与接口微距细节特写。精准还原工业倒角、高光反射与 CMF 材质质感，极简纯净展示背景。',
  },
  {
    id: 'cinematic-lighting-grade',
    label: '电影级光影校正',
    aspect: '16:9',
    prompt:
      '参考 @图片1 的构图与主体，进行电影级光影校正与重布光（Cinematic Relighting & Color Grading）。统一全局主光源方向与冷暖色温对比，增强空间体积光（Volumetric Lighting）、环境光遮蔽（AO）与柔和轮廓光，优化高光滚降与暗部层次细节，呈现胶片级电影画面质感，严格保持主体五官与结构不变。',
  },
  {
    id: 'storyboard-25grid',
    label: '25宫格连贯分镜',
    aspect: '16:9',
    prompt:
      '参考 @图片1 的人物、服装与场景设定，生成 5×5 共 25 宫格连贯电影分镜联系表（5×5 Continuous Cinematic Storyboard Contact Sheet）。25 个画面按时间顺序从左到右、从上到下连贯演进，涵盖远景建立镜头、中景互动、近景情绪反应、特写细节与机位推拉摇移变化，严格保持主角外观、空间逻辑与电影光影色调贯穿始终。',
  },
  {
    id: 'time-forward-3s',
    label: '画面推演-3秒后',
    aspect: '16:9',
    dividerBefore: true,
    prompt:
      '参考 @图片1 的当前画面，精准推演并生成「3秒后」的连续画面（Temporal Continuation +3 Seconds）。延续原图人物的动作惯性、视线方向、表情变化以及物理环境动态（如衣摆飘动、光影移动、镜头轻微推进），严格保持人物身份、服装道具、场景空间与光影风格完全一致，呈现自然真实的下一拍电影画面。',
  },
  {
    id: 'time-backward-5s',
    label: '画面推演-5秒前',
    aspect: '16:9',
    prompt:
      '参考 @图片1 的当前画面，精准逆向推演并生成「5秒前」的前置画面（Temporal Prequel -5 Seconds）。还原导致当前画面发生前 5 秒的起始动作、人物站位与蓄势状态，严格保持人物身份、服装道具、场景空间架构与光影色温完全一致，使两幅画面构成因果连贯的电影前后镜头。',
  },
];

export function isCanvasGridSkillTitle(title?: string | null): boolean {
  if (!title) return false;
  return CANVAS_GRID_SKILL_PRESETS.some((item) => item.label === title);
}

export function getCanvasGridSkillPreset(idOrLabel?: string | null): CanvasGridSkillPreset | undefined {
  if (!idOrLabel) return undefined;
  return CANVAS_GRID_SKILL_PRESETS.find((item) => item.id === idOrLabel || item.label === idOrLabel);
}

function renderSkillPresetIcon(id: string) {
  switch (id) {
    case 'multi-camera-9grid':
      return <Grid3X3 size={14} className="shrink-0 opacity-85" />;
    case 'character-three-view':
      return <UserRound size={14} className="shrink-0 opacity-85" />;
    case 'character-design-sheet':
      return <UserCog size={14} className="shrink-0 opacity-85" />;
    case 'character-face-three-view':
      return <ScanFace size={14} className="shrink-0 opacity-85" />;
    case 'story-progression-4grid':
      return <LayoutGrid size={14} className="shrink-0 opacity-85" />;
    case 'scene-design-sheet':
      return <MountainSnow size={14} className="shrink-0 opacity-85" />;
    case 'product-design-sheet':
      return <Box size={14} className="shrink-0 opacity-85" />;
    case 'cinematic-lighting-grade':
      return <SunMedium size={14} className="shrink-0 opacity-85" />;
    case 'storyboard-25grid':
      return <Table2 size={14} className="shrink-0 opacity-85" />;
    case 'time-forward-3s':
      return <FastForward size={14} className="shrink-0 opacity-85" />;
    case 'time-backward-5s':
      return <Rewind size={14} className="shrink-0 opacity-85" />;
    default:
      return <Grid3X3 size={14} className="shrink-0 opacity-85" />;
  }
}

export function spawnCanvasGridSkillNode({
  projectId,
  sourceNode,
  preset,
  setSelectedNodeId,
  setEditingDrawingId,
}: {
  projectId: string;
  sourceNode: CanvasNode;
  preset: CanvasGridSkillPreset;
  setSelectedNodeId: (id: string | null) => void;
  setEditingDrawingId: (id: string | null) => void;
}) {
  const store = useCanvasStore.getState();
  const existing = store.projects
    .find((p) => p.id === projectId)
    ?.nodes.find(
      (n) =>
        n.type === 'drawing' &&
        n.title === preset.label &&
        (n.referenceNodeIds || []).includes(sourceNode.id),
    );
  if (existing) {
    setSelectedNodeId(existing.id);
    setEditingDrawingId(existing.id);
    return;
  }
  const nextId = crypto.randomUUID();
  const imageUrl = sourceNode.imageUrl || '';
  store.addNode(projectId, {
    id: nextId,
    type: 'drawing',
    generationKind: 'image',
    title: preset.label,
    content: preset.prompt,
    referenceImageUrl: imageUrl || undefined,
    referenceNodeIds: [sourceNode.id],
    x: sourceNode.x + sourceNode.width + 88,
    y: sourceNode.y,
    width: 540,
    height: 304,
    specialized: {
      operation: `skill:${preset.id}`,
    },
    drawing: {
      model: '',
      quality: 'medium',
      aspect: preset.aspect,
      count: 1,
      references: imageUrl ? [imageUrl] : [],
    },
  });
  setSelectedNodeId(nextId);
  setEditingDrawingId(nextId);
}

/**
 * 九宫格 / 设定图 / 画面推演 级联子菜单
 */
export function CanvasGridSkillsSubmenu({
  node,
  projectId,
  onRequestClose,
  setSelectedNodeId,
  setEditingDrawingId,
}: {
  node: CanvasNode;
  projectId: string;
  onRequestClose: () => void;
  setSelectedNodeId: (id: string | null) => void;
  setEditingDrawingId: (id: string | null) => void;
}) {
  const { t } = useI18n();
  const { isDark } = useAppTheme();
  const triggerRef = useRef<HTMLDivElement>(null);
  const popupRef = useRef<HTMLDivElement>(null);
  const timerRef = useRef<number | null>(null);
  const [open, setOpen] = useState(false);

  const clearTimer = useCallback(() => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  }, []);

  const handleOpen = useCallback(() => {
    clearTimer();
    setOpen(true);
  }, [clearTimer]);

  const handleDelayedClose = useCallback(() => {
    clearTimer();
    timerRef.current = window.setTimeout(() => setOpen(false), 140);
  }, [clearTimer]);

  useEffect(() => clearTimer, [clearTimer]);

  useLayoutEffect(() => {
    if (!open) return;
    const syncPosition = () => {
      const triggerEl = triggerRef.current;
      const popupEl = popupRef.current;
      if (!triggerEl || !popupEl) return;
      const tr = triggerEl.getBoundingClientRect();
      const pr = popupEl.getBoundingClientRect();
      const pad = 8;
      const gap = 8;
      const left =
        tr.right + gap + pr.width <= window.innerWidth - pad
          ? tr.right + gap
          : Math.max(pad, tr.left - gap - pr.width);
      const top = Math.min(
        Math.max(pad, tr.top),
        Math.max(pad, window.innerHeight - pr.height - pad),
      );
      popupEl.style.left = `${left}px`;
      popupEl.style.top = `${top}px`;
    };
    syncPosition();
    let raf = requestAnimationFrame(function loop() {
      syncPosition();
      raf = requestAnimationFrame(loop);
    });
    return () => cancelAnimationFrame(raf);
  }, [open]);

  const popup =
    open && typeof document !== 'undefined'
      ? createPortal(
          <div
            ref={popupRef}
            data-grid-skills-submenu="true"
            onMouseEnter={clearTimer}
            onMouseLeave={handleDelayedClose}
            onClick={(e) => e.stopPropagation()}
            onPointerDown={(e) => e.stopPropagation()}
            onMouseDown={(e) => e.stopPropagation()}
            className={`fixed z-[10220] flex min-w-[184px] flex-col rounded-2xl border py-1.5 shadow-[0_18px_48px_rgba(0,0,0,0.68)] ${
              isDark
                ? 'border-white/10 bg-[#1e1e22] text-zinc-100'
                : 'border-slate-200 bg-white text-zinc-900'
            }`}
          >
            {CANVAS_GRID_SKILL_PRESETS.map((preset) => (
              <React.Fragment key={preset.id}>
                {preset.dividerBefore && (
                  <div className="my-1 h-px bg-slate-200 dark:bg-white/10" />
                )}
                <button
                  type="button"
                  data-grid-skill-id={preset.id}
                  onClick={() => {
                    setOpen(false);
                    onRequestClose();
                    spawnCanvasGridSkillNode({
                      projectId,
                      sourceNode: node,
                      preset,
                      setSelectedNodeId,
                      setEditingDrawingId,
                    });
                  }}
                  className="flex w-full items-center gap-2.5 whitespace-nowrap px-3.5 py-2 text-left text-xs text-zinc-800 transition-colors hover:bg-zinc-100 dark:text-zinc-100 dark:hover:bg-white/10 cursor-pointer"
                >
                  {renderSkillPresetIcon(preset.id)}
                  <span>{t(`canvasNodes.grids.${preset.id}`)}</span>
                </button>
              </React.Fragment>
            ))}
          </div>,
          document.body,
        )
      : null;

  return (
    <div
      ref={triggerRef}
      onMouseEnter={handleOpen}
      onMouseLeave={handleDelayedClose}
      className={`flex w-full items-center px-3.5 py-2 text-xs transition-colors ${
        open
          ? 'bg-zinc-100 text-zinc-900 dark:bg-[#362923] dark:text-[#f5b895]'
          : 'text-zinc-800 hover:bg-zinc-100 dark:text-zinc-100 dark:hover:bg-[#362923] dark:hover:text-[#f5b895]'
      }`}
    >
      <button
        type="button"
        data-tool-id="gridSkills"
        onClick={() => setOpen((v) => !v)}
        className="flex min-w-0 flex-1 items-center gap-2.5 text-left cursor-pointer"
      >
        <Grid3X3 size={14} className="shrink-0 opacity-85" />
        <span className="whitespace-nowrap">{t('canvasNodes.grids.title')}</span>
      </button>
      <ChevronRight size={13} className="ml-2 shrink-0 opacity-60" />
      {popup}
    </div>
  );
}

/**
 * 生图节点底部提示词栏的 Skill 胶囊切换器（支持一键切换 11 种九宫格/设定图/画面推演 Skill 提示词）
 */
export function CanvasGridSkillChip({
  preset,
  onSelectPreset,
  onClear,
}: {
  preset: CanvasGridSkillPreset;
  onSelectPreset: (next: CanvasGridSkillPreset) => void;
  onClear: () => void;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (e: PointerEvent) => {
      if (!rootRef.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener('pointerdown', onPointerDown);
    return () => document.removeEventListener('pointerdown', onPointerDown);
  }, [open]);

  return (
    <div ref={rootRef} className="relative shrink-0" data-grid-skill-chip-root="true">
      <div className="inline-flex h-7 items-stretch overflow-hidden rounded-lg border border-slate-200 bg-slate-100 text-xs font-medium text-slate-800 dark:border-white/[0.14] dark:bg-white/[0.04] dark:text-white/90">
        <button
          type="button"
          data-grid-skill-chip="true"
          aria-expanded={open}
          onClick={() => setOpen((value) => !value)}
          className="flex cursor-pointer items-center gap-1.5 px-2 hover:bg-slate-200 dark:hover:bg-white/[0.08]"
        >
          <span className="flex h-4 w-4 items-center justify-center rounded-full bg-neutral-700 text-white dark:bg-neutral-200 dark:text-neutral-900">
            {renderSkillPresetIcon(preset.id)}
          </span>
          <span>{t(`canvasNodes.grids.${preset.id}`)}</span>
          <ChevronDown size={12} />
        </button>
        <button
          type="button"
          aria-label={t('canvasNodes.grids.removePreset')}
          title={t('canvasNodes.grids.removePreset')}
          onClick={() => {
            setOpen(false);
            onClear();
          }}
          className="grid w-6 cursor-pointer place-items-center border-l border-slate-200 hover:bg-slate-200 dark:border-white/[0.14] dark:hover:bg-white/[0.08]"
        >
          <X size={12} />
        </button>
      </div>
      {open && (
        <div
          data-grid-skill-popover="true"
          onMouseDown={(e) => e.stopPropagation()}
          onClick={(e) => e.stopPropagation()}
          className="absolute left-0 top-full z-[160] mt-2 flex min-w-[184px] flex-col rounded-2xl border border-slate-200 dark:border-white/10 bg-white dark:bg-[#1e1e22] py-1.5 text-xs text-slate-800 dark:text-zinc-100 shadow-[0_18px_48px_rgba(0,0,0,0.68)] select-none"
        >
          {CANVAS_GRID_SKILL_PRESETS.map((item) => {
            const active = item.id === preset.id;
            return (
              <React.Fragment key={item.id}>
                {item.dividerBefore && <div className="my-1 h-px bg-slate-200 dark:bg-white/10" />}
                <button
                  type="button"
                  onClick={() => {
                    setOpen(false);
                    onSelectPreset(item);
                  }}
                  className={`flex w-full items-center gap-2.5 whitespace-nowrap px-3.5 py-2 text-left text-xs transition-colors cursor-pointer ${
                    active
                      ? 'bg-slate-100 font-semibold text-slate-900 dark:bg-white/12 dark:text-white'
                      : 'text-slate-700 hover:bg-slate-50 dark:text-zinc-200 dark:hover:bg-white/8'
                  }`}
                >
                  {renderSkillPresetIcon(item.id)}
                  <span>{t(`canvasNodes.grids.${item.id}`)}</span>
                </button>
              </React.Fragment>
            );
          })}
        </div>
      )}
    </div>
  );
}
