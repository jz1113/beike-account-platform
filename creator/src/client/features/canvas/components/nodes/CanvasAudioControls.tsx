import { getModelDisplayName } from '@client/shared/models/modelDisplayNames';
import { ChannelEmptyConnectState,ChannelProviderFilterHeader } from '@client/shared/models/ChannelProviderTabs';
import { ArrowUp, AudioLines, Check, Loader2, Music, SlidersHorizontal, Sparkles, Upload, Volume2 } from 'lucide-react';
import React from 'react';
import { AUDIO_MODE_OPTIONS, MUSIC_LYRIC_MODES, VOICE_SUB_MODES } from "../../application/canvasAudioCatalog";
import { useCanvasAudioNode } from "./useCanvasAudioNode";

type renderCanvasAudioControlsProps = Pick<ReturnType<typeof useCanvasAudioNode>,
  "setOpenPopover" | "t" | "activeModel" | "openPopover" | "audioFixedChannels" | "activeChannel" | "selectChannel" |
  "audioProviders" | "activeProvider" | "selectProvider" | "filteredModels" | "openAudioConnectSettings" | "handleSelectModel" | "activeMode" |
  "handleSelectMode" | "activeLyricMode" | "lyricModeId" | "patchSpecialized" | "voiceSubModeId" | "activeVoiceSubMode" | "cloneAudioInputRef" |
  "uploadingClone" | "cloneAudioName" | "cloneVoiceId" | "activeVoicePreset" | "activeVoicePresets" | "speechSpeed" | "canAdjustSpeed" |
  "text" | "node" | "generating" | "recovery" | "effectiveText" | "unsupported" | "handleGenerateTTS"
> & {
  triggerProps: (action: () => void, role?: "button" | "menuitem" | "tab") => { role: "button" | "menuitem" | "tab"; tabIndex: number; onClick: () => void; onKeyDown: (e: React.KeyboardEvent) => void; };
  SunoGlyph: ({ className }: { className?: string; }) => React.JSX.Element;
  HandheldMicGlyph: ({ className }: { className?: string; }) => React.JSX.Element;
};

export function renderCanvasAudioControls({
  setOpenPopover, t, activeModel, openPopover, audioFixedChannels, activeChannel, selectChannel,
  audioProviders, activeProvider, selectProvider, filteredModels, openAudioConnectSettings, handleSelectModel, activeMode,
  handleSelectMode, activeLyricMode, lyricModeId, patchSpecialized, voiceSubModeId, activeVoiceSubMode, cloneAudioInputRef,
  uploadingClone, cloneAudioName, cloneVoiceId, activeVoicePreset, activeVoicePresets, speechSpeed, canAdjustSpeed,
  text, node, generating, recovery, effectiveText, unsupported, handleGenerateTTS,
  triggerProps, SunoGlyph, HandheldMicGlyph,
}: renderCanvasAudioControlsProps) {
  return (
    <div className="mt-2 flex min-h-[34px] items-center justify-between gap-2">
      <div className="flex flex-wrap items-center gap-1">
        {/* 1. 模型选择器 (V6 / 2.8 HD 等) */}
        <div className="relative">
          <div
            {...triggerProps(() => setOpenPopover((prev) => (prev === 'model' ? null : 'model')))}
            aria-label={t('canvasNodes.audio.chooseModel')}
            data-audio-model-trigger="true"
            className="flex h-7 items-center gap-1.5 rounded-lg px-2 text-xs font-semibold text-zinc-100 transition-colors hover:bg-white/[0.08] cursor-pointer"
          >
            {activeModel?.brand === 'suno' ? (
              <SunoGlyph className="h-3.5 w-3.5 shrink-0 text-zinc-100" />
            ) : (
              <AudioLines size={14} className="shrink-0 text-zinc-300" />
            )}
            <span>{activeModel ? getModelDisplayName(activeModel.modelId || activeModel.id) ?? activeModel.shortLabel : t('canvasNodes.audio.chooseModel')}</span>
          </div>

          {openPopover === 'model' && (
            <div
              role="menu"
              aria-label={t('canvasNodes.audio.models')}
              className="absolute bottom-full left-0 z-50 mb-2 flex w-[276px] flex-col rounded-2xl border border-white/10 bg-[#222226] p-2 shadow-[0_18px_45px_rgba(0,0,0,0.75)]"
            >
              <ChannelProviderFilterHeader
                fixedChannels={audioFixedChannels} activeChannel={activeChannel} onSelectChannel={selectChannel}
                providers={audioProviders} activeProvider={activeProvider} onSelectProvider={selectProvider}
                tone="canvasDark" compact stopMouseDown
              />

              <div className="flex max-h-[280px] flex-col gap-0.5 overflow-y-auto pr-0.5">
                {filteredModels.length === 0 ? (
                  <ChannelEmptyConnectState
                    activeChannel={activeChannel}
                    onSwitchChannel={selectChannel}
                    onConnect={openAudioConnectSettings}
                    tone="canvasDark"
                    stopMouseDown
                  />
                ) : filteredModels.map((item) => {
                  const active = item.id === activeModel?.id;
                  const displayName = getModelDisplayName(item.modelId || item.id) ?? item.name;
                  return (
                    <div
                      key={item.id}
                      {...triggerProps(() => handleSelectModel(item), 'menuitem')}
                      className={`flex w-full items-center gap-2 rounded-xl px-2.5 py-2 text-left text-xs font-medium transition-colors cursor-pointer ${
                        active ? 'bg-white/[0.11] text-white' : 'text-zinc-300 hover:bg-white/[0.06] hover:text-white'
                      }`}
                    >
                      {item.brand === 'suno' ? (
                        <SunoGlyph className="h-3.5 w-3.5 shrink-0 text-zinc-200" />
                      ) : (
                        <AudioLines size={14} className="shrink-0 text-zinc-400" />
                      )}
                      <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">{displayName}</span>
                      {item.modelId && item.modelId !== displayName && (
                        <span className="max-w-[92px] shrink-0 truncate text-[10px] font-normal text-zinc-500">
                          {item.modelId}
                        </span>
                      )}
                      {active && <Check size={13} className="shrink-0 text-emerald-400" />}
                    </div>
                  );
                })}
              </div>
            </div>
          )}
        </div>

        <span className="mx-0.5 h-3.5 w-px bg-white/15" />

        {/* 2. 生成类型切换器：语音 / 音乐 / 音效 */}
        <div className="relative">
          <div
            {...triggerProps(() => setOpenPopover((prev) => (prev === 'mode' ? null : 'mode')))}
            aria-label={t('canvasNodes.audio.chooseType')}
            data-audio-mode-trigger="true"
            className="flex h-7 items-center gap-1.5 rounded-lg px-2 text-xs font-semibold text-zinc-100 transition-colors hover:bg-white/[0.08] cursor-pointer"
          >
            {activeMode === 'music' ? (
              <Music size={13} className="shrink-0 text-zinc-300" />
            ) : activeMode === 'sfx' ? (
              <Volume2 size={13} className="shrink-0 text-zinc-300" />
            ) : (
              <AudioLines size={13} className="shrink-0 text-zinc-300" />
            )}
            <span>{t(AUDIO_MODE_OPTIONS.find((m) => m.id === activeMode)?.label ?? 'canvasNodes.audio.speech')}</span>
          </div>

          {openPopover === 'mode' && (
            <div
              role="menu"
              aria-label={t('canvasNodes.audio.types')}
              className="absolute bottom-full left-0 z-50 mb-2 flex w-[256px] flex-col gap-1 rounded-2xl border border-white/10 bg-[#222226] p-1.5 shadow-[0_18px_45px_rgba(0,0,0,0.75)]"
            >
              {AUDIO_MODE_OPTIONS.filter(option => option.id === 'voice').map((option) => {
                const active = option.id === activeMode;
                const ModeIcon = option.id === 'music' ? Music : option.id === 'sfx' ? Volume2 : AudioLines;
                return (
                  <div
                    key={option.id}
                    {...triggerProps(() => handleSelectMode(option.id), 'menuitem')}
                    className={`flex items-center gap-3 rounded-xl px-2.5 py-2 text-left transition-colors cursor-pointer ${
                      active ? 'bg-white/[0.11] text-white' : 'text-zinc-200 hover:bg-white/[0.06] hover:text-white'
                    }`}
                  >
                    <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl border border-white/10 bg-white/[0.06] text-zinc-100">
                      <ModeIcon size={16} />
                    </span>
                    <div className="min-w-0 flex-1">
                      <div className="text-xs font-semibold text-white">{t(option.label)}</div>
                      <div className="truncate text-[11px] text-zinc-400">{t(option.description)}</div>
                    </div>
                    {active && <Check size={14} className="shrink-0 text-emerald-400" />}
                  </div>
                );
              })}
            </div>
          )}
        </div>

        <span className="mx-0.5 h-3.5 w-px bg-white/15" />

        {/* 3. 模式专属子控件 */}
        {activeMode === 'music' ? (
          <>
            <div className="relative">
              <div
                {...triggerProps(() => setOpenPopover((prev) => (prev === 'lyricMode' ? null : 'lyricMode')))}
                aria-label={t('canvasNodes.audio.chooseLyrics')}
                className="flex h-7 items-center gap-1.5 rounded-lg px-2 text-xs font-semibold text-zinc-100 transition-colors hover:bg-white/[0.08] cursor-pointer"
              >
                <Sparkles size={13} className="shrink-0 text-zinc-300" />
                <span>{t(activeLyricMode.label)}</span>
              </div>

              {openPopover === 'lyricMode' && (
                <div role="menu" className="absolute bottom-full left-0 z-50 mb-2 flex w-[236px] flex-col gap-1 rounded-2xl border border-white/10 bg-[#222226] p-1.5 shadow-2xl">
                  {MUSIC_LYRIC_MODES.map((mode) => {
                    const active = mode.id === lyricModeId;
                    return (
                      <div
                        key={mode.id}
                        {...triggerProps(() => {
                          patchSpecialized({ lyricMode: mode.id });
                          setOpenPopover(null);
                        }, 'menuitem')}
                        className={`flex items-center gap-3 rounded-xl px-2.5 py-2 text-left transition-colors cursor-pointer ${
                          active ? 'bg-white/[0.11] text-white' : 'text-zinc-200 hover:bg-white/[0.06] hover:text-white'
                        }`}
                      >
                        <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl border border-white/10 bg-white/[0.06] text-zinc-100">
                          <Sparkles size={15} />
                        </span>
                        <div className="min-w-0 flex-1">
                          <div className="text-xs font-semibold text-white">{t(mode.label)}</div>
                          <div className="truncate text-[10px] text-zinc-400">{t(mode.description)}</div>
                        </div>
                        {active && <Check size={14} className="shrink-0 text-emerald-400" />}
                      </div>
                    );
                  })}
                </div>
              )}
            </div>

            <span className="mx-0.5 h-3.5 w-px bg-white/15" />

            <div
              {...triggerProps(() => setOpenPopover((prev) => (prev === 'settings' ? null : 'settings')))}
              aria-label={t('canvasNodes.audio.advanced')}
              className="flex h-7 w-7 items-center justify-center rounded-lg text-zinc-300 transition-colors hover:bg-white/[0.08] hover:text-white cursor-pointer"
            >
              <SlidersHorizontal size={14} />
            </div>
          </>
        ) : activeMode === 'voice' ? (
          <>
            <div className="relative">
              <div
                {...triggerProps(() => setOpenPopover((prev) => (prev === 'subMode' ? null : 'subMode')))}
                aria-label={t('canvasNodes.audio.chooseSpeech')}
                data-audio-submode-trigger="true"
                className="flex h-7 items-center gap-1.5 rounded-lg px-2 text-xs font-semibold text-zinc-100 transition-colors hover:bg-white/[0.08] cursor-pointer"
              >
                {voiceSubModeId === 'clone' ? (
                  <HandheldMicGlyph className="h-3.5 w-3.5 shrink-0 text-zinc-300" />
                ) : (
                  <AudioLines size={13} className="shrink-0 text-zinc-300" />
                )}
                <span>{t(activeVoiceSubMode.label)}</span>
              </div>

              {openPopover === 'subMode' && (
                <div
                  role="menu"
                  aria-label={t('canvasNodes.audio.speechModes')}
                  className="absolute bottom-full left-0 z-50 mb-2 flex w-[252px] flex-col gap-1 rounded-2xl border border-white/10 bg-[#222226] p-1.5 shadow-[0_18px_45px_rgba(0,0,0,0.75)]"
                >
                  {VOICE_SUB_MODES.filter(sub => sub.id === 'tts').map((sub) => {
                    const active = sub.id === voiceSubModeId;
                    return (
                      <div
                        key={sub.id}
                        {...triggerProps(() => {
                          patchSpecialized({ voiceSubMode: sub.id });
                          setOpenPopover(null);
                        }, 'menuitem')}
                        className={`flex items-center gap-3 rounded-xl px-2.5 py-2 text-left transition-colors cursor-pointer ${
                          active ? 'bg-white/[0.11] text-white' : 'text-zinc-200 hover:bg-white/[0.06] hover:text-white'
                        }`}
                      >
                        <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl border border-white/10 bg-white/[0.06] text-zinc-100">
                          {sub.id === 'clone' ? <HandheldMicGlyph className="h-4 w-4" /> : <AudioLines size={16} />}
                        </span>
                        <div className="min-w-0 flex-1">
                          <div className="text-xs font-semibold text-white">{t(sub.label)}</div>
                          <div className="truncate text-[11px] text-zinc-400">{t(sub.description)}</div>
                        </div>
                        {active && <Check size={14} className="shrink-0 text-emerald-400" />}
                      </div>
                    );
                  })}
                </div>
              )}
            </div>

            <span className="mx-0.5 h-3.5 w-px bg-white/15" />

            {voiceSubModeId === 'clone' ? (
              <>
                {/* 音色复刻专属：上传音频 + id ... 输入框 */}
                <div
                  {...triggerProps(() => cloneAudioInputRef.current?.click())}
                  aria-label={t('canvasNodes.audio.uploadClone')}
                  className="flex h-7 items-center gap-1.5 rounded-lg px-2 text-xs font-semibold text-zinc-100 transition-colors hover:bg-white/[0.08] cursor-pointer"
                >
                  {uploadingClone ? (
                    <Loader2 size={13} className="shrink-0 animate-spin text-zinc-300" />
                  ) : (
                    <Upload size={13} className="shrink-0 text-zinc-300" />
                  )}
                  <span className="max-w-[96px] truncate">{cloneAudioName || t('canvasNodes.audio.uploadAudio')}</span>
                </div>

                <span className="mx-0.5 h-3.5 w-px bg-white/15" />

                <input
                  type="text"
                  aria-label={t('canvasNodes.audio.cloneId')}
                  value={cloneVoiceId}
                  onChange={(e) => patchSpecialized({ cloneVoiceId: e.target.value })}
                  onMouseDown={(e) => e.stopPropagation()}
                  placeholder="id ..."
                  className="h-7 w-20 rounded-md bg-transparent px-1.5 text-xs text-zinc-200 placeholder:text-zinc-500 outline-none focus:bg-white/[0.06]"
                />
              </>
            ) : (
              <>
                <div className="relative">
                  <div
                    {...triggerProps(() => setOpenPopover((prev) => (prev === 'voice' ? null : 'voice')))}
                    aria-label={t('canvasNodes.audio.chooseVoice')}
                    className="flex h-7 items-center gap-1.5 rounded-lg px-2 text-xs font-semibold text-zinc-100 transition-colors hover:bg-white/[0.08] cursor-pointer"
                  >
                    <span className="h-3.5 w-3.5 shrink-0 rounded-full" style={{ backgroundColor: activeVoicePreset.color }} />
                    <span>{t(activeVoicePreset.label)}</span>
                  </div>

                  {openPopover === 'voice' && (
                    <div role="menu" aria-label={t('canvasNodes.audio.voices')} className="absolute bottom-full left-0 z-50 mb-2 flex w-[176px] flex-col gap-0.5 rounded-2xl border border-white/10 bg-[#222226] p-1.5 shadow-2xl">
                      {activeVoicePresets.map((voice) => (
                        <div
                          key={voice.id}
                          {...triggerProps(() => {
                            patchSpecialized({ voicePreset: voice.id });
                            setOpenPopover(null);
                          }, 'menuitem')}
                          className={`flex items-center gap-2 rounded-xl px-2.5 py-1.5 text-xs font-medium cursor-pointer ${
                            voice.id === activeVoicePreset.id ? 'bg-white/[0.12] text-white' : 'text-zinc-300 hover:bg-white/[0.06] hover:text-white'
                          }`}
                        >
                          <span className="h-3 w-3 shrink-0 rounded-full" style={{ backgroundColor: voice.color }} />
                          <span className="flex-1 truncate">{t(voice.label)}</span>
                          {voice.id === activeVoicePreset.id && <Check size={12} className="text-emerald-400" />}
                        </div>
                      ))}
                    </div>
                  )}
                </div>

                <span className="mx-0.5 h-3.5 w-px bg-white/15" />

                <div
                  {...triggerProps(() => setOpenPopover((prev) => (prev === 'settings' ? null : 'settings')))}
                  aria-label={t('canvasNodes.audio.advanced')}
                  className="flex h-7 w-7 items-center justify-center rounded-lg text-zinc-300 transition-colors hover:bg-white/[0.08] hover:text-white cursor-pointer"
                >
                  <SlidersHorizontal size={14} />
                </div>
              </>
            )}
          </>
        ) : (
          <>
            <div className="flex h-7 items-center gap-1.5 rounded-lg px-2 text-xs font-semibold text-zinc-100">
              <Sparkles size={13} className="shrink-0 text-zinc-300" />
              <span>{t('canvasNodes.audio.autoDuration')}</span>
            </div>
            <span className="mx-0.5 h-3.5 w-px bg-white/15" />
            <div
              {...triggerProps(() => setOpenPopover((prev) => (prev === 'settings' ? null : 'settings')))}
              aria-label={t('canvasNodes.audio.advanced')}
              className="flex h-7 w-7 items-center justify-center rounded-lg text-zinc-300 transition-colors hover:bg-white/[0.08] hover:text-white cursor-pointer"
            >
              <SlidersHorizontal size={14} />
            </div>
          </>
        )}

        {/* 高级参数弹层 (语速 / 音调 / 情感控制) */}
        {openPopover === 'settings' && (
          <div className="absolute bottom-14 left-44 z-50 w-[240px] rounded-2xl border border-white/10 bg-[#222226] p-3.5 text-xs text-zinc-200 shadow-[0_18px_45px_rgba(0,0,0,0.75)]">
            <div className="mb-1.5 flex items-center justify-between">
              <span className="text-zinc-400">{t('canvasNodes.audio.rateAndTempo')}</span>
              <span className="tabular-nums font-semibold text-white">{speechSpeed.toFixed(1)}x</span>
            </div>
            <input aria-label={t('canvasNodes.audio.rate')} type="range" min={0.5} max={2.0} step={0.1} value={speechSpeed}
              disabled={!canAdjustSpeed} onChange={(e) => patchSpecialized({ speechSpeed: Number(e.target.value) })} className="w-full accent-white" />
            {!canAdjustSpeed && <p className="mt-2 text-zinc-400">{t('canvasNodes.audio.unsupportedRate')}</p>}
          </div>
        )}
      </div>

      {/* 右侧字数统计与提交按钮 */}
      <div className="flex items-center gap-2.5">
        {activeMode === 'voice' && <span className="tabular-nums text-xs text-zinc-500">{t('canvasNodes.audio.characterCount', { count: text.length })}</span>}
        <button
          type="button"
          title={t('canvasNodes.audio.generate')}
          aria-label={t('canvasNodes.audio.generate')}
          disabled={node.layerLocked || generating || (!recovery && (!effectiveText || unsupported || !activeModel))}
          onClick={handleGenerateTTS}
          className="flex h-9 w-9 items-center justify-center rounded-full bg-white text-black transition-opacity hover:bg-white/90 disabled:bg-white/25 disabled:text-zinc-900 disabled:opacity-60 cursor-pointer"
        >
          {generating ? <Loader2 size={15} className="animate-spin" /> : <ArrowUp size={17} strokeWidth={2.4} />}
        </button>
      </div>
    </div>
  );
}
