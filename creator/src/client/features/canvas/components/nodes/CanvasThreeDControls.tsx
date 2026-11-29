import { type Translator } from '@client/shared/i18n';
import { ArrowUp, MoreHorizontal } from 'lucide-react';
import { ModelIcon } from '@client/shared/ui/ModelIcons';
import { useCanvasThreeDNode, THREE_D_MODEL_MENU_ITEMS, THREE_D_MATERIAL_OPTIONS } from "./useCanvasThreeDNode";
import type { ThreeDModelId } from "./useCanvasThreeDNode";

type renderCanvasThreeDControlsProps = Pick<ReturnType<typeof useCanvasThreeDNode>,
  "locked" | "t" | "setOpenPopover" | "activeMenuItem" | "openPopover" | "modelId" | "patchState" |
  "isHunyuanFalFamily" | "isTopology" | "activeMaterialOption" | "material" | "state" | "onPoll" | "disabled" |
  "onStart"
> & {
  getModelHint: (modelId: ThreeDModelId, t: Translator) => string;
};

export function renderCanvasThreeDControls({
  locked, t, setOpenPopover, activeMenuItem, openPopover, modelId, patchState,
  isHunyuanFalFamily, isTopology, activeMaterialOption, material, state, onPoll, disabled,
  onStart, getModelHint,
}: renderCanvasThreeDControlsProps) {
  return (
    <div className="mt-2 flex min-h-[34px] items-center justify-between gap-2">
      <div className="flex flex-wrap items-center gap-1">
        {/* 1. 3D 模型选择器 */}
        <div className="relative">
          <button
            type="button"
            disabled={locked}
            aria-label={t('canvasNodes.threeD.selectModel')}
            data-three-d-model-trigger="true"
            onClick={() => setOpenPopover((prev) => (prev === 'model' ? null : 'model'))}
            className="flex h-7 items-center gap-1.5 rounded-lg px-2 text-xs font-semibold text-zinc-100 transition-colors hover:bg-white/[0.08] disabled:opacity-45 cursor-pointer"
          >
            <ModelIcon modelId={activeMenuItem.brand} monochrome forceDark className="h-3.5 w-3.5 shrink-0 object-contain" />
            <span>{activeMenuItem.label}</span>
          </button>

          {openPopover === 'model' && (
            <div
              role="menu"
              aria-label={t('canvasNodes.threeD.models')}
              className="absolute bottom-full left-0 z-50 mb-2 flex w-[232px] flex-col gap-0.5 rounded-2xl border border-white/10 bg-[#222226] p-1.5 shadow-[0_18px_45px_rgba(0,0,0,0.72)]"
            >
              {THREE_D_MODEL_MENU_ITEMS.map((item) => {
                const active = item.id === activeMenuItem.id;
                return (
                  <button
                    key={item.id}
                    type="button"
                    role="menuitem"
                    onClick={() => {
                      const nextModel: ThreeDModelId =
                        item.id === 'hunyuan-3d-fal'
                          ? modelId === 'hunyuan-3d-rapid-fal'
                            ? 'hunyuan-3d-rapid-fal'
                            : 'hunyuan-3d-pro-fal'
                          : item.defaultModelId;
                      patchState({ threeDModel: nextModel });
                      setOpenPopover(null);
                    }}
                    className={`flex w-full items-center gap-2.5 rounded-xl px-3 py-2 text-left text-xs font-medium transition-colors cursor-pointer ${
                      active
                        ? 'bg-white/[0.11] text-white'
                        : 'text-zinc-300 hover:bg-white/[0.06] hover:text-white'
                    }`}
                  >
                    <ModelIcon modelId={item.brand} monochrome forceDark className="h-3.5 w-3.5 shrink-0 object-contain" />
                    <span className="truncate">{item.label}</span>
                  </button>
                );
              })}
            </div>
          )}
        </div>

        {/* 2. Hunyuan 3D - Fal 专属 Pro / Rapid 规格切换 */}
        {isHunyuanFalFamily && (
          <>
            <span className="mx-0.5 h-3.5 w-px bg-white/15" />
            <div className="relative">
              <button
                type="button"
                disabled={locked}
                aria-label={t('canvasNodes.threeD.chooseHunyuan')}
                data-three-d-variant-trigger="true"
                onClick={() => setOpenPopover((prev) => (prev === 'variant' ? null : 'variant'))}
                className="flex h-7 items-center rounded-lg px-2 text-xs font-semibold text-zinc-100 transition-colors hover:bg-white/[0.08] disabled:opacity-45 cursor-pointer"
              >
                <span>{modelId === 'hunyuan-3d-rapid-fal' ? 'Rapid' : 'Pro'}</span>
              </button>

              {openPopover === 'variant' && (
                <div
                  role="menu"
                  aria-label={t('canvasNodes.threeD.hunyuanVariants')}
                  className="absolute bottom-full left-1/2 z-50 mb-2 flex w-[92px] -translate-x-1/2 flex-col gap-0.5 rounded-2xl border border-white/10 bg-[#222226] p-1.5 shadow-[0_18px_45px_rgba(0,0,0,0.72)]"
                >
                  {(
                    [
                      { id: 'hunyuan-3d-pro-fal', label: 'Pro' },
                      { id: 'hunyuan-3d-rapid-fal', label: 'Rapid' },
                    ] as const
                  ).map((variant) => {
                    const active = modelId === variant.id;
                    return (
                      <button
                        key={variant.id}
                        type="button"
                        role="menuitem"
                        onClick={() => {
                          patchState({ threeDModel: variant.id });
                          setOpenPopover(null);
                        }}
                        className={`flex w-full items-center justify-center rounded-xl px-2.5 py-1.5 text-xs font-medium transition-colors cursor-pointer ${
                          active
                            ? 'bg-white/[0.12] text-white'
                            : 'text-zinc-300 hover:bg-white/[0.06] hover:text-white'
                        }`}
                      >
                        {variant.label}
                      </button>
                    );
                  })}
                </div>
              )}
            </div>
          </>
        )}

        {/* 3. 材质输出模式：几何 / 纹理 / PBR */}
        {!isTopology && (
          <>
            <span className="mx-0.5 h-3.5 w-px bg-white/15" />
            <div className="relative">
              <button
                type="button"
                disabled={locked}
                aria-label={t('canvasNodes.threeD.chooseMaterial')}
                data-three-d-material-trigger="true"
                onClick={() => setOpenPopover((prev) => (prev === 'material' ? null : 'material'))}
                className="flex h-7 items-center rounded-lg px-2 text-xs font-semibold text-zinc-100 transition-colors hover:bg-white/[0.08] disabled:opacity-45 cursor-pointer"
              >
                <span>{activeMaterialOption.label ? t(activeMaterialOption.label) : 'PBR'}</span>
              </button>

              {openPopover === 'material' && (
                <div
                  role="menu"
                  aria-label={t('canvasNodes.threeD.materials')}
                  className="absolute bottom-full left-1/2 z-50 mb-2 flex w-[84px] -translate-x-1/2 flex-col gap-0.5 rounded-2xl border border-white/10 bg-[#222226] p-1.5 shadow-[0_18px_45px_rgba(0,0,0,0.72)]"
                >
                  {THREE_D_MATERIAL_OPTIONS.map((option) => {
                    const active = option.id === material;
                    return (
                      <button
                        key={option.id}
                        type="button"
                        role="menuitem"
                        onClick={() => {
                          patchState({
                            threeDMaterial: option.id,
                            textured: option.id !== 'geometry',
                          });
                          setOpenPopover(null);
                        }}
                        className={`flex w-full items-center justify-center rounded-xl px-2.5 py-1.5 text-xs font-medium transition-colors cursor-pointer ${
                          active
                            ? 'bg-white/[0.12] text-white'
                            : 'text-zinc-300 hover:bg-white/[0.06] hover:text-white'
                        }`}
                      >
                        {option.label ? t(option.label) : 'PBR'}
                      </button>
                    );
                  })}
                </div>
              )}
            </div>
          </>
        )}

        {/* 4. 更多参数说明（...） */}
        <div className="relative">
          <button
            type="button"
            aria-label={t('canvasNodes.threeD.materialHelp')}
            onClick={() => setOpenPopover((prev) => (prev === 'more' ? null : 'more'))}
            className="flex h-7 w-7 items-center justify-center rounded-lg text-zinc-400 transition-colors hover:bg-white/[0.08] hover:text-zinc-200 cursor-pointer"
          >
            <MoreHorizontal size={15} />
          </button>

          {openPopover === 'more' && (
            <div className="absolute bottom-full left-0 z-50 mb-2 w-[268px] rounded-2xl border border-white/10 bg-[#222226] p-3 text-[11px] leading-relaxed text-zinc-300 shadow-[0_18px_45px_rgba(0,0,0,0.72)]">
              {!isTopology && (
                <p className="mb-1.5 text-zinc-200">
                  {t('canvasNodes.threeD.materialHint')}
                </p>
              )}
              <p className="text-zinc-400">{getModelHint(modelId, t)}</p>
            </div>
          )}
        </div>
      </div>

      {/* 右侧操作按钮区 */}
      <div className="flex items-center gap-1.5">
        <span role="status" className="sr-only">
          {state.taskStatus === 'done'
            ? t('canvasNodes.threeD.complete')
            : state.taskStatus === 'pending'
              ? t('canvasNodes.threeD.waiting')
              : activeMenuItem.label}
        </span>
        {state.taskStatus === 'pending' && (
          <button
            type="button"
            onClick={onPoll}
            className="rounded-lg border border-white/15 px-2.5 py-1 text-[11px] text-white/85 hover:bg-white/10 cursor-pointer"
          >
            {t('canvasNodes.threeD.checkTask')}
          </button>
        )}
        <button
          type="button"
          title={t('canvasNodes.threeD.generate')}
          aria-label={t('canvasNodes.threeD.generate')}
          disabled={disabled}
          onClick={onStart}
          className="flex h-9 w-9 items-center justify-center rounded-full bg-white text-black transition-opacity hover:bg-white/90 disabled:opacity-40 cursor-pointer"
        >
          <ArrowUp size={17} strokeWidth={2.4} />
        </button>
      </div>
    </div>
  );
}
