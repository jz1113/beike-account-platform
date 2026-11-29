import { useI18n } from '@client/shared/i18n';
import React from 'react';
import {
  UploadCloud,
  Globe,
} from 'lucide-react';

interface StyleExtractSourcePanelProps {
  sourceType: 'upload' | 'url';
  setSourceType: (type: 'upload' | 'url') => void;
  styleUploadDropProps: React.HTMLAttributes<HTMLLabelElement>;
  handleFileUpload: (e: React.ChangeEvent<HTMLInputElement>) => void;
  urlInput: string;
  setUrlInput: (val: string) => void;
  handleAddUrls: () => void;
}

export const StyleExtractSourcePanel = React.memo(function StyleExtractSourcePanel({
  sourceType,
  setSourceType,
  styleUploadDropProps,
  handleFileUpload,
  urlInput,
  setUrlInput,
  handleAddUrls,
}: StyleExtractSourcePanelProps) {
  const { t } = useI18n();
  return (
    <div className="space-y-3">
      {/* Reference image sources */}
      <div className="grid grid-cols-2 gap-2 p-1.5 rounded-2xl bg-slate-100 border border-slate-200/80 dark:bg-white/10 dark:border-white/10">
        <button
          type="button"
          onClick={() => setSourceType('upload')}
          className={`py-2 px-3 rounded-xl text-xs font-bold transition-all cursor-pointer flex items-center justify-center gap-2 ${
            sourceType === 'upload'
              ? 'bg-white text-indigo-700 shadow-xs border border-slate-200/80 dark:border-white/10 dark:bg-[#18191c]'
              : 'text-slate-500 hover:text-slate-900 dark:hover:text-white dark:text-slate-400'
          }`}
        >
          <UploadCloud className="w-3.5 h-3.5" />
          <span>{t('skills.studio.style.upload')}</span>
        </button>

        <button
          type="button"
          onClick={() => setSourceType('url')}
          className={`py-2 px-3 rounded-xl text-xs font-bold transition-all cursor-pointer flex items-center justify-center gap-2 ${
            sourceType === 'url'
              ? 'bg-white text-indigo-700 shadow-xs border border-slate-200/80 dark:border-white/10 dark:bg-[#18191c]'
              : 'text-slate-500 hover:text-slate-900 dark:hover:text-white dark:text-slate-400'
          }`}
        >
          <Globe className="w-3.5 h-3.5" />
          <span>{t('skills.studio.style.url')}</span>
        </button>
      </div>

      {/* Panel Content for Local Upload */}
      {sourceType === 'upload' && (
        <div className="p-4 rounded-2xl bg-slate-50 border border-slate-200/80 dark:bg-white/5 dark:border-white/10">
          <label
            {...styleUploadDropProps}
            className="border-2 border-dashed border-slate-300 hover:border-indigo-400 rounded-2xl p-6 flex flex-col items-center justify-center gap-2 cursor-pointer transition-colors bg-white group dark:bg-[#18191c]"
          >
            <div className="w-12 h-12 rounded-2xl bg-indigo-50 group-hover:bg-indigo-100 flex items-center justify-center text-indigo-600 transition-colors">
              <UploadCloud className="w-6 h-6" />
            </div>
            <span className="text-xs font-bold text-slate-800 dark:text-slate-100">{t('skills.studio.style.uploadHint')}</span>
            <span className="text-[11px] text-slate-400">{t('skills.studio.style.uploadDetails')}</span>
            <input
              type="file"
              multiple
              accept="image/*"
              onChange={handleFileUpload}
              className="hidden"
            />
          </label>
        </div>
      )}

      {/* Panel Content for Direct URLs */}
      {sourceType === 'url' && (
        <div className="p-4 rounded-2xl bg-slate-50 border border-slate-200/80 space-y-2 dark:bg-white/5 dark:border-white/10">
          <textarea
            value={urlInput}
            onChange={(e) => setUrlInput(e.target.value)}
            placeholder={t('skills.studio.style.urlPlaceholder')}
            rows={3}
            className="soft-textarea w-full p-3 text-xs text-slate-900 placeholder-slate-400 font-mono resize-none dark:text-slate-100"
          />
          <div className="flex justify-end">
            <button
              type="button"
              onClick={handleAddUrls}
              className="px-4 py-2 rounded-xl bg-indigo-600 hover:bg-indigo-700 text-white text-xs font-bold cursor-pointer transition-colors"
            >
              {t('skills.studio.style.urlAdd')}
            </button>
          </div>
        </div>
      )}
    </div>
  );
});
