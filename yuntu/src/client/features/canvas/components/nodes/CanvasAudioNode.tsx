import { renderCanvasAudioControls } from "./CanvasAudioControls";
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { FileAudio, Loader2, Pause, Play, Plus } from 'lucide-react';
import React from 'react';
import { type AudioChannelTab, type AudioGenerationMode, type AudioModelOption } from "../../application/canvasAudioCatalog";
import { canvasNodeTitle } from "../../application/canvasNodeTitle";
import { CanvasDrawingEditor, CanvasEditorExpandButton } from '../editor/CanvasNodeMenu';
import { useCanvasAudioNode } from "./useCanvasAudioNode";
import type { Props } from "./useCanvasAudioNode";

export type { AudioChannelTab,AudioGenerationMode,AudioModelOption };

function triggerProps(action: () => void, role: 'button' | 'menuitem' | 'tab' = 'button') {
  return {
    role,
    tabIndex: 0,
    onClick: action,
    onKeyDown: (e: React.KeyboardEvent) => {
      if (e.key === 'Enter' || e.key === ' ') action();
    },
  };
}

function SunoGlyph({ className = 'h-3.5 w-3.5' }: { className?: string }) {
  return (
    <svg viewBox="0 0 16 16" fill="currentColor" aria-hidden="true" className={className}>
      <path d="M10.8 2.2c-2.1 0-3.8 1.5-4.1 3.5-.3 1.7-1.6 3-3.3 3-1.2 0-2.2.9-2.2 2.1 0 1.6 1.3 3 3 3 2.1 0 3.8-1.5 4.1-3.5.3-1.7 1.6-3 3.3-3 1.2 0 2.2-.9 2.2-2.1 0-1.6-1.3-3-3-3Z" />
    </svg>
  );
}

/** 音色复刻入口的麦克风图标。 */
function HandheldMicGlyph({ className = 'h-3.5 w-3.5' }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.9} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className={className}>
      <circle cx="16.5" cy="7.5" r="3.5" />
      <path d="M14 10 6.5 17.5a1.8 1.8 0 0 0 2.5 2.5L16.5 12.5" />
      <path d="m5 19-2 2" />
    </svg>
  );
}

function CenterWaveformGlyph() {
  const heights = [10, 16, 12, 24, 32, 20, 26, 14, 10];
  return (
    <div className="flex items-center gap-[3px]" aria-hidden="true">
      {heights.map((h, idx) => (
        <span key={idx} className="w-[2.5px] rounded-full bg-zinc-500/75" style={{ height: `${h}px` }} />
      ))}
    </div>
  );
}

export const CanvasAudioNode: React.FC<Props> = (props: Props) => {
  const {
    editorAnchor, cardHeight, node, audioRef, setIsPlaying, isPlaying, t,
    togglePlay, generating, selected, panelRef, fileInputRef, handleUploadReferenceAudio, cloneAudioInputRef,
    handleUploadCloneSampleAudio, activeMode, uploadingRef, upstreamAudios, upstreamImages, text, patchSpecialized,
    placeholderText, upstreamNodes, followsUpstream, savedText, upstreamText, unsupported,
    setOpenPopover, activeModel, openPopover, audioFixedChannels, activeChannel, selectChannel, audioProviders,
    activeProvider, selectProvider, filteredModels, openAudioConnectSettings, handleSelectModel, handleSelectMode, activeLyricMode,
    lyricModeId, voiceSubModeId, activeVoiceSubMode, uploadingClone, cloneAudioName, cloneVoiceId, activeVoicePreset,
    activeVoicePresets, speechSpeed, canAdjustSpeed, recovery, effectiveText, handleGenerateTTS,
  } = useCanvasAudioNode(props);

  return (
    <div ref={editorAnchor} data-testid="drawing-preview" className="pointer-events-auto relative w-full select-none" style={{ height: `${cardHeight}px` }}>
      <div
        style={{ height: `${cardHeight}px` }}
        className="relative flex w-full cursor-grab active:cursor-grabbing flex-col items-center justify-center overflow-hidden rounded-2xl border border-white/[0.14] bg-[#1f1f1f] text-zinc-400 shadow-[0_8px_28px_rgba(0,0,0,0.45)] transition-colors"
      >
        {node.audioUrl ? (
          <div className="flex w-full max-w-[360px] items-center gap-3.5 rounded-2xl border border-white/10 bg-white/[0.04] px-4 py-3.5">
            <audio
              ref={audioRef}
              src={proxyMediaUrl(node.audioUrl)}
              preload="none"
              onPlay={() => setIsPlaying(true)}
              onPause={() => setIsPlaying(false)}
              onEnded={() => setIsPlaying(false)}
            />
            <button
              type="button"
              aria-label={isPlaying ? t('canvasNodes.audio.pauseAudio') : t('canvasNodes.audio.playAudio')}
              onClick={togglePlay}
              className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-white text-zinc-900 shadow-sm transition hover:bg-zinc-200 cursor-pointer"
            >
              {isPlaying ? <Pause className="h-4 w-4" /> : <Play className="ml-0.5 h-4 w-4" />}
            </button>
            <div className="min-w-0 flex-1">
              <p className="truncate text-xs font-semibold text-zinc-100">{canvasNodeTitle(node, t) || t('assets.audio')}</p>
              <div className="mt-1.5 flex items-center gap-1">
                {[4, 12, 8, 16, 6, 14, 10, 18, 5, 12, 7, 15, 9, 4, 11].map((h, i) => (
                  <span key={i} className={`w-1 rounded-full ${isPlaying ? 'bg-emerald-400 animate-pulse' : 'bg-zinc-600'}`} style={{ height: `${h}px` }} />
                ))}
              </div>
            </div>
          </div>
        ) : generating ? (
          <div className="pointer-events-none flex flex-col items-center gap-2.5 text-xs text-zinc-300">
            <Loader2 size={26} className="animate-spin text-white/80" />
            <span>{t('canvasNodes.audio.generating')}</span>
          </div>
        ) : (
          <CenterWaveformGlyph />
        )}
      </div>

      {/* 悬浮音频提示词与模型控制面板 */}
      {selected && (
        <CanvasDrawingEditor
          anchor={editorAnchor}
          panelRef={panelRef}
          preferredWidth={680}
          data-gen-prompt-panel="true"
          data-audio-prompt-panel="true"
          aria-label={t('canvasNodes.audio.prompt')}
          onMouseDown={(e) => e.stopPropagation()}
          onClick={(e) => e.stopPropagation()}
          className="pointer-events-auto rounded-[22px] border border-white/[0.08] bg-[#1b1b1e]/98 px-5 pt-4 pb-3.5 text-zinc-100 shadow-[0_20px_50px_rgba(0,0,0,0.75)] backdrop-blur-xl"
        >
          {/* 顶部参考音频 / 素材上传栏 */}
          <div className="mb-2.5 flex flex-wrap items-center gap-2">
            <input
              ref={fileInputRef}
              type="file"
              accept="audio/*,video/*,image/*"
              className="hidden"
              onChange={(event) => {
                void handleUploadReferenceAudio(event.target.files?.[0]);
                event.target.value = '';
              }}
            />
            <input
              ref={cloneAudioInputRef}
              type="file"
              accept="audio/*"
              className="hidden"
              onChange={(event) => {
                void handleUploadCloneSampleAudio(event.target.files?.[0]);
                event.target.value = '';
              }}
            />
            {activeMode !== 'voice' && <span
              {...triggerProps(() => fileInputRef.current?.click())}
              title={t('canvasNodes.audio.referenceMedia')}
              aria-label={t('canvasNodes.audio.addReference')}
              className="flex h-11 w-11 shrink-0 items-center justify-center rounded-[12px] border border-white/[0.08] bg-[#2a2a2e] text-zinc-300 transition-colors hover:border-white/20 hover:bg-[#333338] hover:text-white cursor-pointer"
            >
              {uploadingRef ? <Loader2 size={16} className="animate-spin" /> : <Plus size={17} />}
            </span>}

            {activeMode === 'music' && (
              <div
                {...triggerProps(() => fileInputRef.current?.click())}
                className="inline-flex items-center gap-2 text-xs text-zinc-400 hover:text-zinc-200 cursor-pointer"
              >
                <span className="flex h-11 w-11 items-center justify-center rounded-[12px] border border-white/12 bg-[#232326] text-zinc-200">
                  <FileAudio size={17} />
                </span>
                <span>{upstreamAudios.length > 0 ? t('canvasNodes.audio.connected', { count: upstreamAudios.length }) : t('canvasNodes.audio.optionalReference')}</span>
              </div>
            )}

            {upstreamImages.map((imgUrl, idx) => (
              <img key={`${imgUrl}-${idx}`} src={proxyMediaUrl(imgUrl)} alt="" className="h-11 w-11 rounded-[12px] border border-white/15 object-cover" />
            ))}
            <CanvasEditorExpandButton />
          </div>

          {/* 中部提示词输入区 */}
          <textarea
            data-canvas-editor-body=""
            aria-label={t('canvasNodes.audio.prompt')}
            value={text}
            onChange={(e) => {
              patchSpecialized({ audioTextOverride: true }, { content: e.target.value });
            }}
            onMouseDown={(e) => e.stopPropagation()}
            onWheel={(e) => e.stopPropagation()}
            placeholder={placeholderText}
            className="min-h-[80px] w-full resize-none bg-transparent text-[14.5px] leading-relaxed text-zinc-100 placeholder:text-zinc-500 outline-none"
          />
          {upstreamNodes.length > 0 && (followsUpstream
            ? savedText.trim() && savedText !== upstreamText && <button type="button" className="text-xs text-zinc-300 underline"
              onClick={() => patchSpecialized({ audioTextOverride: true })}>{t('canvasNodes.audio.savedText')}</button>
            : <button type="button" className="text-xs text-zinc-300 underline"
              onClick={() => patchSpecialized({ audioTextOverride: false })}>{t('canvasNodes.audio.followText')}</button>)}

          {unsupported && <p role="status" className="mt-1 text-xs text-amber-300">
            {t('canvasNodes.audio.speechOnly')}
          </p>}

          {/* 底部控制栏 */}
          {renderCanvasAudioControls({
            setOpenPopover, t, activeModel, openPopover, audioFixedChannels, activeChannel, selectChannel,
            audioProviders, activeProvider, selectProvider, filteredModels, openAudioConnectSettings, handleSelectModel, activeMode,
            handleSelectMode, activeLyricMode, lyricModeId, patchSpecialized, voiceSubModeId, activeVoiceSubMode, cloneAudioInputRef,
            uploadingClone, cloneAudioName, cloneVoiceId, activeVoicePreset, activeVoicePresets, speechSpeed, canAdjustSpeed,
            text, node, generating, recovery, effectiveText, unsupported, handleGenerateTTS,
            triggerProps, SunoGlyph, HandheldMicGlyph,
          })}
        </CanvasDrawingEditor>
      )}
    </div>
  );
};
