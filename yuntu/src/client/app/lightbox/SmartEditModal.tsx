import { useSmartEditState } from './useSmartEditState';
import type { SmartEditModalProps } from './smartEditTypes';
import { useId } from 'react';
import { useI18n } from '@client/shared/i18n';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import {
  X,
  MapPin,
  Crop,
  Minus,
  Plus,
  RotateCcw,
  RotateCw,
  ArrowUp,
  ImageOff,
  Loader2,
} from 'lucide-react';
import { LightboxGenConfigToolbar } from '@client/shared/modals/LightboxGenConfigToolbar';

export function SmartEditModal(props: SmartEditModalProps) {
  const { t } = useI18n();
  const { onClose } = props;
  const {
    markers, activeMarkerId, setActiveMarkerId, zoomLevel, prompt, setPrompt, editMode, setEditMode, currentDragBox,
    image, config, handlePointerDown, handlePointerMove, handlePointerUp, handlePointerCancel, handleRemoveMarker,
    canUndo, canRedo, handleUndo, handleRedo, handleZoomIn, handleZoomOut, canSubmit, handleSubmit,
  } = useSmartEditState(props);
  const titleId = useId();
  const dialogRef = useModalDialog(true, onClose, { initialFocusSelector: '[data-lightbox-close]' });
  const aspect = image.size ? image.size.width / image.size.height : 1;

  const activeMarker = markers.find((m) => m.id === activeMarkerId);

  return (
    <div
      className="fixed inset-0 z-[100] flex items-center justify-center bg-black/65 p-3 sm:p-6 select-none animate-fade-in"
      onClick={(event) => { event.stopPropagation(); onClose(); }}
    >
      <div
        ref={dialogRef} role="dialog" aria-modal="true" aria-labelledby={titleId} tabIndex={-1}
        className="relative w-full max-w-4xl bg-white rounded-3xl shadow-2xl border border-slate-200 flex flex-col max-h-[calc(100dvh-1.5rem)] sm:max-h-[calc(100dvh-3rem)] overflow-y-auto p-4 sm:p-6 space-y-3 sm:space-y-4 dark:border-white/10 dark:bg-[#18191c]"
        onClick={(e) => e.stopPropagation()}
      >
        <SmartEditToolbar
          titleId={titleId} editMode={editMode} setEditMode={setEditMode} canUndo={canUndo}
          canRedo={canRedo} zoomLevel={zoomLevel} handleUndo={handleUndo}
          handleRedo={handleRedo} handleZoomIn={handleZoomIn} handleZoomOut={handleZoomOut}
          onClose={onClose}
        />

        <div className="h-[clamp(13rem,56dvh,42rem)] min-h-44 overflow-auto rounded-2xl border border-slate-200 bg-slate-50 dark:border-white/10 dark:bg-white/5 [container-type:size]">
          <div className="flex min-h-full min-w-full w-max p-4">
            <div
              onPointerDown={handlePointerDown}
              onPointerMove={handlePointerMove}
              onPointerUp={handlePointerUp}
              onPointerCancel={handlePointerCancel}
              onLostPointerCapture={handlePointerCancel}
              className="relative m-auto touch-none cursor-crosshair select-none"
              style={{
                width: `calc(min(100cqw - 2rem, (100cqh - 2rem) * ${aspect}) * ${zoomLevel / 100})`,
                aspectRatio: aspect,
              }}
            >
              {image.src && (
                <img {...image.imageProps} alt={t('resultTools.smart.source')}
                  className={`absolute inset-0 h-full w-full pointer-events-none rounded-xl object-contain ${image.size ? '' : 'opacity-0'}`}
                />
              )}
              {!image.size && (
                <div role="status" className="absolute inset-0 flex flex-col items-center justify-center gap-2 text-sm text-slate-600 dark:text-slate-300">
                  {image.src ? <Loader2 className="size-5 animate-spin" /> : <ImageOff className="size-5" />}
                  {t(image.src ? 'resultTools.loadSource' : 'resultTools.imageFailed')}
                </div>
              )}
              {currentDragBox && (
                <div
                  className="absolute z-30 border-2 border-dashed border-[#007AFF] bg-[#007AFF]/20 rounded-lg pointer-events-none transition-none shadow-sm"
                  style={{
                    left: `${currentDragBox.x}%`,
                    top: `${currentDragBox.y}%`,
                    width: `${currentDragBox.width}%`,
                    height: `${currentDragBox.height}%`,
                  }}
                >
                  <div className="absolute -top-6 left-0 px-1.5 py-0.5 rounded bg-[#007AFF] text-white text-[10px] font-bold font-mono">
                    {t('resultTools.smart.selection')}
                  </div>
                </div>
              )}

              {markers.map((marker) => {
                const isActive = activeMarkerId === marker.id;

                if (marker.type === 'box') {
                  return (
                    <div
                      key={marker.id}
                      data-edit-marker
                      onClick={(e) => {
                        e.stopPropagation();
                        setActiveMarkerId(marker.id);
                      }}
                      className={`absolute z-20 rounded-lg transition-colors cursor-pointer ${
                        isActive
                          ? 'border-2 border-[#007AFF] bg-[#007AFF]/25 ring-2 ring-[#007AFF]/30 shadow-md'
                          : 'border-2 border-dashed border-[#007AFF] bg-[#007AFF]/15 hover:bg-[#007AFF]/25'
                      }`}
                      style={{
                        left: `${marker.x}%`,
                        top: `${marker.y}%`,
                        width: `${marker.width}%`,
                        height: `${marker.height}%`,
                      }}
                    >
                      {/* 左上角序号徽标 */}
                      <div className="absolute -top-3 -left-3 flex items-center gap-1 bg-[#007AFF] text-white px-1.5 py-0.5 rounded-full text-[10px] font-bold shadow-md">
                        <Crop className="w-2.5 h-2.5" />
                        <span>{marker.index}</span>
                      </div>

                      {/* 右上角删除按钮 */}
                      <button
                        type="button"
                        onClick={(e) => handleRemoveMarker(marker.id, e)}
                        className="absolute -top-2.5 -right-2.5 w-5 h-5 rounded-full bg-slate-900/80 hover:bg-black text-white flex items-center justify-center shadow-sm cursor-pointer opacity-80 hover:opacity-100 transition-opacity"
                        title={t('resultTools.smart.removeBox')}
                      >
                        <X className="w-3 h-3 stroke-[2.5]" />
                      </button>
                    </div>
                  );
                }

                return (
                  <div
                    key={marker.id}
                    data-edit-marker
                    onClick={(e) => {
                      e.stopPropagation();
                      setActiveMarkerId(marker.id);
                    }}
                    className="absolute z-20 -translate-x-1/2 -translate-y-full group/marker cursor-pointer animate-scale-up"
                    style={{ left: `${marker.x}%`, top: `${marker.y}%` }}
                  >
                    <div className="relative flex items-center justify-center">
                      <div
                        className={`w-7 h-7 rounded-full flex items-center justify-center shadow-lg border-2 border-white transition-transform ${
                          isActive
                            ? 'bg-[#007AFF] text-white scale-110 ring-2 ring-[#007AFF]/40'
                            : 'bg-[#007AFF]/90 hover:bg-[#007AFF] text-white'
                        }`}
                      >
                        <span className="text-[12px] font-bold leading-none font-mono">
                          {marker.index}
                        </span>
                      </div>

                      <button
                        type="button"
                        onClick={(e) => handleRemoveMarker(marker.id, e)}
                        className="absolute -top-1.5 -right-1.5 w-4 h-4 rounded-full bg-slate-900/80 hover:bg-black text-white flex items-center justify-center shadow-sm cursor-pointer opacity-80 group-hover/marker:opacity-100 transition-opacity"
                        title={t('resultTools.smart.removePoint')}
                      >
                        <Minus className="w-2.5 h-2.5 stroke-[3]" />
                      </button>
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        </div>

        <div className="shrink-0 bg-white rounded-2xl border border-slate-200/90 p-2.5 sm:p-3 shadow-xs space-y-2 dark:border-white/10 dark:bg-[#18191c]">
          <div className="flex items-center gap-2">
            {activeMarker && (
              <span className="shrink-0 rounded-lg bg-blue-100 px-2 py-1 text-xs text-blue-800 dark:bg-blue-500/20 dark:text-blue-100">
                {t(activeMarker.type === 'box' ? 'resultTools.smart.boxIndex' : 'resultTools.smart.pointIndex', { index: activeMarker.index })}
              </span>
            )}
            <input
              type="text"
              aria-label={t('resultTools.smart.prompt')}
              value={prompt}
              onChange={(e) => setPrompt(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                  e.preventDefault();
                  handleSubmit();
                }
              }}
              placeholder={t('resultTools.smart.placeholder')}
              className="min-w-0 flex-1 rounded-lg bg-slate-100 px-3 py-2 text-sm text-slate-900 placeholder:text-slate-500 focus-visible:outline-2 focus-visible:outline-blue-500 dark:bg-white/5 dark:text-slate-100 dark:placeholder:text-slate-400"
            />
          </div>

          {/* 参数与提交按钮组 */}
          <div className="flex flex-wrap items-center justify-between gap-2">
            {/* 模型选择下拉框 */}
            <LightboxGenConfigToolbar
              availableImageModels={config.availableImageModels}
              selectedModelId={config.selectedModelId}
              onSelectModel={config.handleSelectModel}
              selectedQuality={config.selectedQuality}
              onSelectQuality={config.handleSelectQuality}
              selectedAspectId={config.selectedAspectId}
              onSelectAspect={config.handleSelectAspect}
            />

            {/* 提交生成按钮 */}
            <button
              type="button"
              onClick={handleSubmit}
              disabled={!canSubmit}
              className={`flex items-center gap-1.5 px-4 py-1.5 rounded-xl text-xs font-bold transition-all cursor-pointer shadow-xs ${
                canSubmit
                  ? 'bg-slate-900 hover:bg-black text-white hover:scale-105 active:scale-95 shadow-md shadow-slate-900/20 dark:bg-white dark:text-slate-950 dark:hover:bg-slate-200'
                  : 'bg-slate-100 text-slate-400 cursor-not-allowed dark:bg-white/10'
              }`}
              title={t(canSubmit ? 'resultTools.smart.submit' : !image.size ? 'resultTools.waitSource'
                : config.selectedModelId ? 'resultTools.smart.enterPrompt' : 'resultTools.settingsEnableModel')}
            >
              <span>{t('resultTools.generate')}</span>
              <ArrowUp className="w-3.5 h-3.5 stroke-[2.5]" />
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

interface SmartEditToolbarProps {
  titleId: string;
  editMode: 'box' | 'point';
  setEditMode: (mode: 'box' | 'point') => void;
  canUndo: boolean;
  canRedo: boolean;
  zoomLevel: number;
  handleUndo: () => void;
  handleRedo: () => void;
  handleZoomIn: () => void;
  handleZoomOut: () => void;
  onClose: () => void;
}

function SmartEditToolbar({ titleId, editMode, setEditMode, canUndo, canRedo, zoomLevel,
  handleUndo, handleRedo, handleZoomIn, handleZoomOut, onClose }: SmartEditToolbarProps) {
  const { t } = useI18n();
  return (
    <div className="flex items-center justify-between flex-wrap border-b border-slate-100 pb-3.5 shrink-0 gap-3 dark:border-white/10">
      {/* 左侧：标题与改图模式切换 */}
      <div className="flex items-center gap-3">
        <h3 id={titleId} className="text-[17px] font-bold text-slate-900 tracking-tight dark:text-slate-100">{t('mediaPreview.smartEdit')}</h3>

        <div className="h-4 w-[1px] bg-slate-200 dark:bg-white/10" />

        {/* 模式选择胶囊：框选 / 标记 */}
        <div className="flex items-center gap-1 p-1 rounded-xl bg-slate-100/90 border border-slate-200/80 dark:bg-white/10 dark:border-white/10">
          {/* 1. 框选模式切换按钮 */}
          <button
            type="button"
            onClick={() => setEditMode('box')}
            aria-pressed={editMode === 'box'}
            className={`flex items-center gap-1.5 px-3 py-1 rounded-lg text-xs font-semibold transition-all cursor-pointer ${
              editMode === 'box'
                ? 'bg-white text-blue-700 shadow-xs font-bold dark:bg-blue-500/25 dark:text-blue-100'
                : 'text-slate-600 hover:text-slate-900 hover:bg-white/60 dark:hover:text-white dark:text-slate-300'
            }`}
            title={t('resultTools.smart.boxTitle')}
          >
            <Crop className="w-3.5 h-3.5 stroke-[2.2]" />
            <span>{t('resultTools.smart.box')}</span>
          </button>

          {/* 2. 单点标记模式切换按钮 */}
          <button
            type="button"
            onClick={() => setEditMode('point')}
            aria-pressed={editMode === 'point'}
            className={`flex items-center gap-1.5 px-3 py-1 rounded-lg text-xs font-semibold transition-all cursor-pointer ${
              editMode === 'point'
                ? 'bg-white text-blue-700 shadow-xs font-bold dark:bg-blue-500/25 dark:text-blue-100'
                : 'text-slate-600 hover:text-slate-900 hover:bg-white/60 dark:hover:text-white dark:text-slate-300'
            }`}
            title={t('resultTools.smart.pointTitle')}
          >
            <MapPin className="w-3.5 h-3.5 stroke-[2.2]" />
            <span>{t('resultTools.smart.point')}</span>
          </button>
        </div>

        <span className="hidden lg:inline-block text-xs text-slate-600 dark:text-slate-300 font-normal">
          {t(editMode === 'box' ? 'resultTools.smart.boxHint' : 'resultTools.smart.pointHint')}
        </span>
      </div>

      {/* 右侧：撤销重做 + 缩放比例 + 关闭按钮 */}
      <div className="flex items-center gap-2">
        {/* 撤销 / 重做 */}
        <div className="flex items-center gap-0.5 p-1 rounded-xl bg-slate-100/90 border border-slate-200/80 dark:bg-white/10 dark:border-white/10">
          <button
            type="button"
            onClick={handleUndo}
            disabled={!canUndo}
            className="p-1 rounded-lg text-slate-500 hover:text-slate-900 hover:bg-white disabled:opacity-30 disabled:pointer-events-none cursor-pointer transition-colors dark:hover:text-white dark:text-slate-400 dark:hover:bg-white/10"
            title={t('resultTools.smart.undo')}
          >
            <RotateCcw className="w-3.5 h-3.5 stroke-[2]" />
          </button>
          <button
            type="button"
            onClick={handleRedo}
            disabled={!canRedo}
            className="p-1 rounded-lg text-slate-500 hover:text-slate-900 hover:bg-white disabled:opacity-30 disabled:pointer-events-none cursor-pointer transition-colors dark:hover:text-white dark:text-slate-400 dark:hover:bg-white/10"
            title={t('resultTools.smart.redo')}
          >
            <RotateCw className="w-3.5 h-3.5 stroke-[2]" />
          </button>
        </div>

        {/* 缩放比例控制 */}
        <div className="flex items-center gap-1.5 px-2.5 py-1 rounded-xl bg-slate-100/90 border border-slate-200/80 text-xs font-medium text-slate-700 font-mono dark:text-slate-200 dark:bg-white/10 dark:border-white/10">
          <button
            type="button"
            onClick={handleZoomOut}
            disabled={zoomLevel <= 50}
            className="hover:text-black dark:hover:text-white cursor-pointer p-0.5 disabled:opacity-40"
            title={t('canvas.zoomOut')}
          >
            <Minus className="w-3 h-3 stroke-[2.5]" />
          </button>
          <span className="w-9 text-center select-none text-[11px] font-semibold">{zoomLevel}%</span>
          <button
            type="button"
            onClick={handleZoomIn}
            disabled={zoomLevel >= 200}
            className="hover:text-black dark:hover:text-white cursor-pointer p-0.5 disabled:opacity-40"
            title={t('canvas.zoomIn')}
          >
            <Plus className="w-3 h-3 stroke-[2.5]" />
          </button>
        </div>

        {/* 关闭按钮 */}
        <button
          type="button"
          onClick={onClose}
          className="w-8 h-8 rounded-full flex items-center justify-center text-slate-400 hover:text-slate-700 hover:bg-slate-100 transition-colors cursor-pointer ml-1 dark:hover:bg-white/10"
          data-lightbox-close aria-label={t('common.close')} title={t('resultTools.closeEsc')}
        >
          <X className="w-5 h-5" />
        </button>
      </div>
    </div>

  );
}
