import { useCanvasNodeIssue } from '../CanvasNodeIssue';
import { studioChannels } from '@client/features/canvas/application/studioGeneration';
import { requiresGenerationRecovery } from '@client/shared/api/generation/generationRecovery';
import { useI18n } from '@client/shared/i18n';
import { useChannelProviderState } from '@client/shared/models/channelPickerFilter';
import { CUSTOM_PICKER_CHANNEL, PLATFORM_PICKER_CHANNEL } from '@shared/domain/models/platformRelayCatalog';
import { useAppStore } from '@client/store';
import React,{ useEffect,useRef,useState } from 'react';
import { type AudioChannelTab, type AudioGenerationMode, type AudioModelOption, loadConfiguredAudioModels, MUSIC_LYRIC_MODES, selectAudioVoicePresets, VOICE_SUB_MODES } from "../../application/canvasAudioCatalog";
import { persistCanvasMedia } from "../../application/canvasNodeFactory";
import { canvasSpeechRequest } from "../../application/studioSpeech";
import type { CanvasNode,CanvasSpecializedSettings } from '../../model/types';
import { saveCanvasProjects,useCanvasStore } from '../../store/useCanvasStore';

export interface Props {
  node: CanvasNode;
  nodes: CanvasNode[];
  projectId: string;
  selected: boolean;
}

export function useCanvasAudioNode({ node, nodes, projectId, selected }: Props) {
  const { t } = useI18n();
  const updateNode = useCanvasStore((s) => s.updateNode);
  const audioRef = useRef<HTMLAudioElement>(null);
  const editorAnchor = useRef<HTMLDivElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const cloneAudioInputRef = useRef<HTMLInputElement>(null);

  const [isPlaying, setIsPlaying] = useState(false);
  const upstreamNodes = (node.referenceNodeIds ?? [])
    .map((id) => nodes.find((item) => item.id === id))
    .filter(Boolean) as CanvasNode[];
  const upstreamText = upstreamNodes.map((item) => item.content?.trim()).filter(Boolean).join('\n');
  const upstreamImages = upstreamNodes.map((item) => item.imageUrl || item.referenceImageUrl).filter(Boolean) as string[];
  const upstreamAudios = upstreamNodes.filter((item) => Boolean(item.audioUrl));

  const [generating, setGenerating] = useState(false);
  const [uploadingRef, setUploadingRef] = useState(false);
  const [uploadingClone, setUploadingClone] = useState(false);
  const [error, setError] = useState(node.status === 'error' ? node.errorMessage || '' : '');
  useCanvasNodeIssue(error);
  const [openPopover, setOpenPopover] = useState<'model' | 'mode' | 'subMode' | 'voice' | 'lyricMode' | 'settings' | null>(null);

  const [audioModels, setAudioModels] = useState<AudioModelOption[]>(loadConfiguredAudioModels());
  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.addEventListener !== 'function') return;
    const refresh = () => setAudioModels(loadConfiguredAudioModels());
    window.addEventListener('models_updated', refresh);
    window.addEventListener('modality_models_updated', refresh);
    return () => { window.removeEventListener('models_updated', refresh); window.removeEventListener('modality_models_updated', refresh); };
  }, []);

  const specialized: CanvasSpecializedSettings = node.specialized ?? {};
  const savedText = node.content || '';
  const followsUpstream = specialized.audioTextOverride !== true && upstreamNodes.length > 0;
  const text = followsUpstream ? upstreamText : savedText;
  const rawModelId = node.model || specialized.audioModel || audioModels[0]?.id || '';
  const activeModel =
    audioModels.find((item) => item.id === rawModelId || item.modelId === rawModelId || item.channelId === rawModelId) ||
    audioModels[0];

  const activeMode: AudioGenerationMode = specialized.audioMode || activeModel?.mode || 'voice';
  const voiceAudioModels = audioModels.filter((item) => item.mode === 'voice');
  const {
    fixedChannels: audioFixedChannels, activeChannel, providersForChannel: audioProviders,
    activeProvider, filteredModels, connectTargetSection, selectChannel, selectProvider,
  } = useChannelProviderState({
    models: voiceAudioModels,
    modalityKind: 'audio',
    selectedModelId: activeModel?.id,
    isOpen: openPopover === 'model',
    defaultChannel: activeModel
      ? (activeModel.channel === 'cloud' ? PLATFORM_PICKER_CHANNEL : CUSTOM_PICKER_CHANNEL)
      : PLATFORM_PICKER_CHANNEL,
  });
  const activeChannelTabId: AudioChannelTab = activeChannel === PLATFORM_PICKER_CHANNEL ? 'cloud' : 'custom';

  const activeVoicePresets = selectAudioVoicePresets(activeModel?.modelId || activeModel?.id || '');
  const voicePresetId = specialized.voicePreset || activeVoicePresets[0].id;
  const activeVoicePreset = activeVoicePresets.find((v) => v.id === voicePresetId) || activeVoicePresets[0];

  const lyricModeId = specialized.lyricMode || 'auto';
  const activeLyricMode = MUSIC_LYRIC_MODES.find((m) => m.id === lyricModeId) || MUSIC_LYRIC_MODES[0];

  const voiceSubModeId = specialized.voiceSubMode === 'clone' ? 'clone' : 'tts';
  const activeVoiceSubMode = VOICE_SUB_MODES.find((m) => m.id === voiceSubModeId) || VOICE_SUB_MODES[0];

  const speechSpeed = typeof specialized.speechSpeed === 'number' ? specialized.speechSpeed : 1.0;
  const cloneVoiceId = specialized.cloneVoiceId || '';
  const cloneAudioName = specialized.cloneAudioName || '';

  const abortRef = useRef<AbortController | null>(null);
  const effectiveText = text.trim();
  const recovery = node.speechRecoveryRequired || node.status === 'generating';
  const unsupported = activeMode !== 'voice' || voiceSubModeId === 'clone' || upstreamImages.length > 0 || upstreamAudios.length > 0;
  const canAdjustSpeed = !activeModel || !/elevenlabs/i.test(activeModel.modelId || activeModel.id);

  useEffect(() => () => abortRef.current?.abort(), []);

  useEffect(() => {
    if (!openPopover) return;
    const onPointerDown = (event: PointerEvent) => {
      if (!panelRef.current?.contains(event.target as Node)) setOpenPopover(null);
    };
    document.addEventListener('pointerdown', onPointerDown);
    return () => document.removeEventListener('pointerdown', onPointerDown);
  }, [openPopover]);

  const patchSpecialized = (patch: Partial<CanvasSpecializedSettings>, nodePatch?: Partial<CanvasNode>) => {
    updateNode(projectId, node.id, { ...nodePatch, specialized: { ...specialized, ...patch } });
  };

  const handleSelectModel = (modelOption: AudioModelOption) => {
    patchSpecialized({ audioModel: modelOption.id, audioMode: modelOption.mode }, { model: modelOption.id });
    setOpenPopover(null);
  };

  const handleSelectMode = (nextMode: AudioGenerationMode) => {
    const matchingModel =
      activeModel?.mode === nextMode
        ? activeModel
        : audioModels.find((item) => item.mode === nextMode && item.channel === activeChannelTabId) ||
          audioModels.find((item) => item.mode === nextMode) ||
          activeModel;
    if (!matchingModel) {
      patchSpecialized({ audioMode: nextMode });
      setOpenPopover(null);
      return;
    }
    patchSpecialized({ audioMode: nextMode, audioModel: matchingModel.id }, { model: matchingModel.id });
    setOpenPopover(null);
  };

  const openAudioConnectSettings = () => {
    setOpenPopover(null);
    useAppStore.getState().navigateToSettings(connectTargetSection);
  };

  const handleUploadReferenceAudio = async (file?: File) => {
    if (!file || uploadingRef || node.layerLocked) return;
    setUploadingRef(true);
    try {
      const media = await persistCanvasMedia(file, node.x - 320, node.y);
      const refId = crypto.randomUUID();
      useCanvasStore.getState().addNode(projectId, {
        ...media,
        id: refId,
        x: Math.round(node.x - (media.width || 250) - 64),
        y: Math.round(node.y + upstreamNodes.length * 44),
      });
      const nextRefs = Array.from(new Set([...(node.referenceNodeIds || []), refId]));
      updateNode(projectId, node.id, { referenceNodeIds: nextRefs });
    } catch {
      // Upload errors are surfaced on next action if needed
    } finally {
      setUploadingRef(false);
    }
  };

  const handleUploadCloneSampleAudio = async (file?: File) => {
    if (!file || uploadingClone || node.layerLocked) return;
    setUploadingClone(true);
    const cleanName = file.name.replace(/\.[^/.]+$/, '') || '复刻样本';
    const defaultVoiceId = cloneVoiceId || `voice_${cleanName.slice(0, 8)}`;
    try {
      const media = await persistCanvasMedia(file, node.x - 320, node.y);
      patchSpecialized({ cloneAudioUrl: media.audioUrl || '', cloneAudioName: cleanName, cloneVoiceId: defaultVoiceId });
    } catch {
      patchSpecialized({ cloneAudioName: cleanName, cloneVoiceId: defaultVoiceId });
    } finally {
      setUploadingClone(false);
    }
  };

  const togglePlay = (e: React.MouseEvent) => {
    e.stopPropagation();
    if (!audioRef.current || !node.audioUrl) return;
    if (isPlaying) {
      audioRef.current.pause();
      setIsPlaying(false);
    } else {
      void audioRef.current.play();
      setIsPlaying(true);
    }
  };

  const handleGenerateTTS = async (e: React.MouseEvent) => {
    e.stopPropagation();
    if (node.layerLocked || (!recovery && (!effectiveText || unsupported || !activeModel)) || generating || (abortRef.current && !abortRef.current.signal.aborted)) return;
    abortRef.current?.abort();
    const controller = new AbortController();
    abortRef.current = controller;
    setGenerating(true);
    setError('');
    updateNode(projectId, node.id, { status: 'generating', errorMessage: undefined });
    try {
      const voiceChannels = studioChannels().filter((item) => item.kind === 'voice');
      const channel = voiceChannels.find(item => (activeModel && item.id === activeModel.channelId) ||
        item.id === rawModelId || item.route === rawModelId || item.modelId === rawModelId);
      const selectedVoice =
        activeMode === 'voice'
          ? voiceSubModeId === 'clone'
            ? cloneVoiceId.trim() || activeVoicePreset.id
            : activeVoicePreset.id
          : undefined;
      const audioUrl = await canvasSpeechRequest(
        channel?.id || '',
        effectiveText,
        selectedVoice,
        'studio-' + crypto.randomUUID(),
        {
          projectId,
          nodeId: node.id,
          signal: controller.signal,
          previousOperationId: node.speechOperationId || node.taskId,
          recoveryOnly: recovery,
          speed: canAdjustSpeed ? speechSpeed : undefined,
          onOperation: async (id) => {
            updateNode(projectId, node.id, {
              speechOperationId: id,
              speechRecoveryRequired: true,
              taskId: id,
            });
            await saveCanvasProjects();
          },
        },
      );
      updateNode(projectId, node.id, {
        title: effectiveText.slice(0, 15) || '音频',
        audioUrl,
        taskId: undefined,
        speechRecoveryRequired: false,
        status: 'success',
        errorMessage: undefined,
      });
    } catch (err) {
      if (controller.signal.aborted) return;
      const message = err instanceof Error ? err.message : '配音失败';
      setError(message);
      updateNode(projectId, node.id, {
        content: effectiveText,
        status: 'error',
        errorMessage: message,
        speechRecoveryRequired: requiresGenerationRecovery(err),
      });
    } finally {
      if (abortRef.current === controller) abortRef.current = null;
      if (!controller.signal.aborted) setGenerating(false);
    }
  };

  const cardHeight = node.height || 250;
  const placeholderText =
    activeMode === 'music'
      ? t('canvasNodes.audio.musicPrompt')
      : activeMode === 'sfx'
        ? t('canvasNodes.audio.effectsPrompt')
        : voiceSubModeId === 'clone'
          ? t('canvasNodes.audio.clonePrompt')
          : t('canvasNodes.audio.speechPrompt');

  return {
    editorAnchor, cardHeight, node, audioRef, setIsPlaying, isPlaying, t,
    togglePlay, generating, selected, panelRef, fileInputRef, handleUploadReferenceAudio, cloneAudioInputRef,
    handleUploadCloneSampleAudio, activeMode, uploadingRef, upstreamAudios, upstreamImages, text, patchSpecialized,
    placeholderText, upstreamNodes, followsUpstream, savedText, upstreamText, unsupported, error,
    setOpenPopover, activeModel, openPopover, audioFixedChannels, activeChannel, selectChannel, audioProviders,
    activeProvider, selectProvider, filteredModels, openAudioConnectSettings, handleSelectModel, handleSelectMode, activeLyricMode,
    lyricModeId, voiceSubModeId, activeVoiceSubMode, uploadingClone, cloneAudioName, cloneVoiceId, activeVoicePreset,
    activeVoicePresets, speechSpeed, canAdjustSpeed, recovery, effectiveText, handleGenerateTTS,
  };
}
