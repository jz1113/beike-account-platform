import { studioChannels } from '@client/features/canvas/application/studioGeneration';
import { getModelCredentials } from '@client/shared/api/gatewayClient';
import { type TranslationKey } from '@client/shared/i18n';
import { modalityPickerSelections, readStoredApiProviders } from '@client/shared/models/modalityPreferences';
import { isPlatformCloudRoute, isPlatformPickerProvider } from '@shared/domain/models/platformRelayCatalog';

export type AudioGenerationMode = 'voice' | 'music' | 'sfx';
export type AudioChannelTab = 'cloud' | 'custom';

export interface AudioModelOption {
  id: string;
  channelId?: string;
  modelId?: string;
  provider?: string;
  name: string;
  shortLabel: string;
  mode: AudioGenerationMode;
  channel: AudioChannelTab;
  brand: 'suno' | 'minimax' | 'sfx';
}

export interface AudioVoicePreset {
  id: string;
  label: TranslationKey;
  color: string;
}

/** 加载已配置的音频模型列表，并按 平台算力 / 自配 进行二元归类。 */
export function loadConfiguredAudioModels(): AudioModelOption[] {
  const voiceChannels = studioChannels().filter((item) => item.kind === 'voice');
  if (!voiceChannels.length) return [];
  const storedProviders = readStoredApiProviders();
  const voiceSelections = modalityPickerSelections('voice') ?? [];
  return voiceChannels.map((ch) => {
    const modelId = ch.modelId || ch.route || ch.id;
    const routeKey = ch.route || modelId || ch.id;
    const rawName = ch.name || modelId;
    const isMusic = /suno|music|udio|stable-audio/i.test(`${modelId} ${rawName}`);
    const isSfx = /sfx|sound-effect|mmaudio/i.test(`${modelId} ${rawName}`);
    const creds = getModelCredentials(routeKey);
    const providerLabel = voiceSelections.find((item) => item.id === routeKey)?.provider
      || storedProviders.find((item) => item.id === creds.channelId)?.name?.trim()
      || undefined;
    const isCloud = isPlatformCloudRoute(routeKey) || isPlatformPickerProvider(providerLabel);
    return {
      id: routeKey,
      channelId: ch.id,
      modelId,
      provider: providerLabel,
      name: rawName,
      shortLabel: rawName,
      mode: isMusic ? 'music' : isSfx ? 'sfx' : 'voice',
      channel: isCloud ? 'cloud' : 'custom',
      brand: isMusic ? 'suno' : isSfx ? 'sfx' : 'minimax',
    };
  });
}

export const AUDIO_MODE_OPTIONS: ReadonlyArray<{ id: AudioGenerationMode; label: TranslationKey; description: TranslationKey }> = [
  { id: 'voice', label: 'canvasNodes.audio.speech', description: 'canvasNodes.audio.speechHint' },
  { id: 'music', label: 'canvasNodes.audio.music', description: 'canvasNodes.audio.musicHint' },
  { id: 'sfx', label: 'canvasNodes.audio.effects', description: 'canvasNodes.audio.effectsHint' },
];

export const VOICE_PRESETS: readonly AudioVoicePreset[] = [
  { id: 'male-qn-qingse', label: 'canvasNodes.audio.youth', color: '#2563eb' },
  { id: 'male-qn-jingying', label: 'canvasNodes.audio.professional', color: '#4f46e5' },
  { id: 'female-shaonv', label: 'canvasNodes.audio.lively', color: '#ec4899' },
  { id: 'female-yujie', label: 'canvasNodes.audio.warm', color: '#f43f5e' },
  { id: 'presenter_male', label: 'canvasNodes.audio.narrator', color: '#0891b2' },
  { id: 'presenter_female', label: 'canvasNodes.audio.news', color: '#10b981' },
];

export const OPENAI_VOICE_PRESETS: readonly AudioVoicePreset[] = [
  { id: 'coral', label: 'canvasNodes.audio.openaiCoral', color: '#f43f5e' },
  { id: 'alloy', label: 'canvasNodes.audio.openaiAlloy', color: '#3b82f6' },
  { id: 'ash', label: 'canvasNodes.audio.openaiAsh', color: '#4f46e5' },
  { id: 'ballad', label: 'canvasNodes.audio.openaiBallad', color: '#ec4899' },
  { id: 'nova', label: 'canvasNodes.audio.openaiNova', color: '#f59e0b' },
  { id: 'sage', label: 'canvasNodes.audio.openaiSage', color: '#10b981' },
  { id: 'verse', label: 'canvasNodes.audio.openaiVerse', color: '#8b5cf6' },
  { id: 'onyx', label: 'canvasNodes.audio.openaiOnyx', color: '#64748b' },
  { id: 'shimmer', label: 'canvasNodes.audio.openaiShimmer', color: '#06b6d4' },
];

/** 按模型 ID 匹配对应的语音音色预设集合。 */
export function selectAudioVoicePresets(modelId?: string): readonly AudioVoicePreset[] {
  if (/(?:^|\/)(?:gpt-4o-mini-tts|tts-1)(?:[-:]|$)/i.test(modelId || '')) {
    return OPENAI_VOICE_PRESETS;
  }
  return VOICE_PRESETS;
}

export const MUSIC_LYRIC_MODES: ReadonlyArray<{ id: string; label: TranslationKey; description: TranslationKey }> = [
  { id: 'auto', label: 'canvasNodes.audio.auto', description: 'canvasNodes.audio.autoLyrics' },
  { id: 'instrumental', label: 'canvasNodes.audio.instrumental', description: 'canvasNodes.audio.instrumentalHint' },
  { id: 'custom', label: 'canvasNodes.audio.customLyrics', description: 'canvasNodes.audio.customLyricsHint' },
];

export const VOICE_SUB_MODES: ReadonlyArray<{ id: 'tts' | 'clone'; label: TranslationKey; description: TranslationKey }> = [
  { id: 'tts', label: 'canvasNodes.audio.tts', description: 'canvasNodes.audio.ttsHint' },
  { id: 'clone', label: 'canvasNodes.audio.clone', description: 'canvasNodes.audio.cloneHint' },
];
