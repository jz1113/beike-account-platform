import { useEffect,useRef,useState } from 'react';
import { Copy,Check,Zap } from 'lucide-react';
import { useAppStore } from '@client/store';
import { useI18n } from '@client/shared/i18n';
import { describeServiceError,type ServiceMessage } from '@client/shared/i18n/serviceError';
import type { MediaAttachment } from '@client/store/appStoreTypes';
import { prepareAssistantImagePrompt } from '@client/shared/agent/batchReferences';

export function isImagePrompt(code: string, lang = '') {
  return /^(text|plaintext|prompt|markdown|md)?$/i.test(lang) && /--ar\s+\d+:\d+|特写|抓拍|原相机|实拍|光影|半身|全景|景深|焦点|质感|[@＠]\s*(?:图片|图)/i.test(code);
}

export default function AssistantCodeBlock({ 
  code, 
  lang, 
  referenceMedia,
  incomplete = false,
}: { 
  code: string; 
  lang?: string; 
  referenceMedia: MediaAttachment[];
  incomplete?: boolean;
}) {
  const { t } = useI18n();
  const [copied, setCopied] = useState(false);
  const [dispatched, setDispatched] = useState(false);
  const [dispatchError, setDispatchError] = useState<ServiceMessage>();
  const [loadedImageCount, setLoadedImageCount] = useState(0);
  const [copyError, setCopyError] = useState(false);
  const copyTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const dispatchTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(() => () => {
    if (copyTimerRef.current) clearTimeout(copyTimerRef.current);
    if (dispatchTimerRef.current) clearTimeout(dispatchTimerRef.current);
  }, []);

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(code);
      setCopyError(false);
      setCopied(true);
      if (copyTimerRef.current) clearTimeout(copyTimerRef.current);
      copyTimerRef.current = setTimeout(() => setCopied(false), 2000);
    } catch {
      setCopyError(true);
    }
  };

  const handleSendToGenerate = () => {
    try {
      const { prompt, urls } = prepareAssistantImagePrompt(code, referenceMedia);
      const store = useAppStore.getState();
      store.invalidatePromptAttachments();
      store.setQuickRefImages(urls);
      store.setQuickPrompt(prompt);
      store.setQuickGenMode('image');
      store.setCurrentView('home');
      store.setIsAssistantOpen(false);
      setDispatchError(undefined);
      setLoadedImageCount(urls.length);
      setDispatched(true);
      if (dispatchTimerRef.current) clearTimeout(dispatchTimerRef.current);
      dispatchTimerRef.current = setTimeout(() => setDispatched(false), 2500);
    } catch (error) {
      setDispatched(false);
      setDispatchError(describeServiceError(error, 'assistant.messageUi.usePromptFailed'));
    }
  };

  const ratioMatch = code.match(/--ar\s+([0-9:]+)/);
  const ar = ratioMatch ? ratioMatch[1] : undefined;
  const isPromptCode = isImagePrompt(code, lang);
  const displayLang = lang || t(isPromptCode ? 'assistant.messageUi.promptLabel' : 'assistant.messageUi.codeLabel');

  return (
    <div className="my-2 overflow-hidden rounded-xl border border-zinc-200/80 bg-zinc-100/80 font-mono text-xs dark:border-white/10 dark:bg-[#1c1c1f] dark:text-slate-100">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-200/70 bg-zinc-100 px-3 py-1.5 text-zinc-500 dark:border-white/10 dark:bg-white/5 dark:text-slate-400">
        <div className="flex items-center gap-1.5">
          <span className="text-[10px] font-bold tracking-wider text-slate-400 uppercase dark:text-slate-400">{displayLang}</span>
          {ar && (
            <span className="rounded bg-zinc-200/80 px-1.5 py-0.2 font-mono text-[9.5px] font-bold text-zinc-600 dark:bg-white/10 dark:text-slate-200">
              --ar {ar}
            </span>
          )}
        </div>

        <div className="flex items-center gap-2">
          {isPromptCode && !incomplete && (
            <button
              type="button"
              onClick={handleSendToGenerate}
              className="flex cursor-pointer items-center gap-1 rounded-lg border border-zinc-300/70 bg-white px-2 py-0.5 text-[11px] font-bold text-zinc-700 transition-colors hover:bg-zinc-200/60 hover:text-zinc-900 dark:border-white/15 dark:bg-white/10 dark:text-slate-100 dark:hover:bg-white/15 dark:hover:text-white"
              title={t('assistant.messageUi.usePromptHint')}
            >
              <Zap className="h-3 w-3 text-zinc-500 dark:text-slate-300" />
              <span>{t(dispatched ? loadedImageCount ? 'assistant.messageUi.loadedWithImages' : 'assistant.messageUi.loaded' : 'assistant.messageUi.usePrompt', { count: loadedImageCount })}</span>
            </button>
          )}

          <button
            type="button"
            onClick={handleCopy}
            className="flex cursor-pointer items-center gap-1 rounded px-1.5 py-0.5 text-[11px] text-slate-400 transition-colors hover:bg-zinc-200/70 hover:text-zinc-800 dark:text-slate-400 dark:hover:bg-white/10 dark:hover:text-slate-100"
          >
            {copied ? <Check className="h-3 w-3 text-emerald-500 dark:text-emerald-400" /> : <Copy className="h-3 w-3" />}
            <span>{t(copied ? 'assistant.messageUi.copied' : 'assistant.messageUi.copy')}</span>
          </button>
        </div>
      </div>
      {incomplete && <p className="px-3 py-1 text-[11px] text-zinc-500 dark:text-slate-400">{t('assistant.messageUi.incomplete')}</p>}
      {dispatchError && <p role="alert" className="bg-rose-50 px-3 py-2 text-xs text-rose-700 dark:bg-rose-950/50 dark:text-rose-200">{t(dispatchError.key, dispatchError.params)}</p>}
      {copyError && <p role="alert" className="px-3 py-2 text-xs text-rose-700 dark:text-rose-300">{t('assistant.copyFailed')}</p>}
      <pre className="overflow-x-auto p-3 text-[11.5px] leading-6 break-words whitespace-pre-wrap text-zinc-800 selection:bg-zinc-300/60 dark:text-slate-100 dark:selection:bg-white/20">
        <code>{code}</code>
      </pre>
    </div>
  );
}
