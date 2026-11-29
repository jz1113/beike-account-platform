import { useI18n } from '@client/shared/i18n';
import { memo } from 'react';
import type { GenerationTask } from '@client/store/appStoreTypes';
import { Compass, Image as ImageIcon, Maximize2, RotateCcw, RotateCw, Send, Wand2 } from 'lucide-react';
import { useAuthSession } from '@client/shared/hooks/useAuthSession';
import type { ImageEditAction } from "./useLightboxEditActions";

interface LightboxToolPanelProps {
  previewTask: GenerationTask;
  isVideo: boolean;
  isCurrentRefImage?: boolean;
  onUseAsReference?: () => void;
  onReEdit?: () => void;
  onRegenerate?: () => void;
  onDeliverToProject?: () => void;
  onToolAction?: (actionKey: ImageEditAction) => void;
}

export const LightboxToolPanel = memo(function LightboxToolPanel({ isVideo, isCurrentRefImage = false, onUseAsReference, onReEdit, onRegenerate, onDeliverToProject, onToolAction }: LightboxToolPanelProps) {
  const { t } = useI18n();
  const { authenticated, user } = useAuthSession();
  const canDeliverToProject = Boolean(authenticated && user?.canAccessManage);

  return (
    <div className="w-full space-y-2.5 select-none animate-fade-in">
      <div className="bg-white rounded-2xl p-3 border border-slate-100/90 shadow-xs dark:bg-[#18191c]">
        <button
          type="button"
          onClick={onUseAsReference}
          className={`w-full flex items-center gap-2 px-3 py-2 rounded-xl text-[13px] font-medium transition-all cursor-pointer group active:scale-98 ${
            isCurrentRefImage
              ? 'bg-[#F2F3F5] text-slate-900 font-semibold shadow-2xs dark:text-slate-100'
              : 'text-slate-800 hover:bg-slate-50 dark:text-slate-100 dark:hover:bg-white/5'
          }`}
          title={t(isCurrentRefImage ? 'mediaPreview.alreadyReference' : 'mediaPreview.addToComposer')}
        >
          <ImageIcon className={`w-4 h-4 shrink-0 stroke-[1.8] ${isCurrentRefImage ? 'text-black' : 'text-slate-700 group-hover:text-black dark:text-slate-200'}`} />
          <span>{t(isVideo ? 'mediaPreview.useMedia' : 'mediaPreview.useImage')}</span>
        </button>
      </div>

      {!isVideo && <div className="bg-white rounded-2xl p-3 border border-slate-100/90 shadow-xs dark:bg-[#18191c]">
        <div className="grid grid-cols-3 gap-1.5">
          <button
            type="button"
            onClick={() => onToolAction?.('multi_angle')}
            className="flex items-center justify-center gap-1 px-1.5 py-2 rounded-xl text-slate-800 hover:bg-slate-50 text-[12.5px] font-medium transition-all cursor-pointer group active:scale-98 dark:text-slate-100 dark:hover:bg-white/5"
          >
            <Compass className="w-4 h-4 text-slate-700 group-hover:text-black shrink-0 stroke-[1.8] dark:text-slate-200" />
            <span className="truncate">{t('mediaPreview.multiAngle')}</span>
          </button>

          <button
            type="button"
            onClick={() => onToolAction?.('smart_edit')}
            className="flex items-center justify-center gap-1.5 px-1.5 py-2 rounded-xl text-slate-800 hover:bg-slate-50 text-[12.5px] font-medium transition-all cursor-pointer group active:scale-98 dark:text-slate-100 dark:hover:bg-white/5"
          >
            <Wand2 className="w-4 h-4 text-slate-700 group-hover:text-black shrink-0 stroke-[1.8] dark:text-slate-200" />
            <span className="truncate">{t('mediaPreview.smartEdit')}</span>
          </button>

          <button
            type="button"
            onClick={() => onToolAction?.('outpaint')}
            className="flex items-center justify-center gap-1.5 px-1.5 py-2 rounded-xl text-slate-800 hover:bg-slate-50 text-[12.5px] font-medium transition-all cursor-pointer group active:scale-98 dark:text-slate-100 dark:hover:bg-white/5"
          >
            <Maximize2 className="w-4 h-4 text-slate-700 group-hover:text-black shrink-0 stroke-[1.8] dark:text-slate-200" />
            <span className="truncate">{t('mediaPreview.outpaint')}</span>
          </button>
        </div>
      </div>}

      <div className="bg-white rounded-2xl p-3 border border-slate-100/90 shadow-xs dark:bg-[#18191c]">
        <div className="grid grid-cols-2 gap-2">
          <button
            type="button"
            onClick={onReEdit}
            className="flex items-center justify-center gap-2 px-3 py-2 rounded-xl text-slate-800 hover:bg-slate-50 text-[13px] font-medium transition-all cursor-pointer active:scale-98 dark:text-slate-100 dark:hover:bg-white/5"
            title={t('mediaPreview.editAgainHint')}
          >
            <RotateCcw className="w-4 h-4 text-slate-700 shrink-0 stroke-[1.8] dark:text-slate-200" />
            <span>{t('mediaPreview.editAgain')}</span>
          </button>

          <button
            type="button"
            onClick={onRegenerate}
            className="flex items-center justify-center gap-2 px-3 py-2 rounded-xl text-slate-800 hover:bg-slate-50 text-[13px] font-medium transition-all cursor-pointer active:scale-98 dark:text-slate-100 dark:hover:bg-white/5"
            title={t('mediaPreview.regenerateHint')}
          >
            <RotateCw className="w-4 h-4 text-slate-700 shrink-0 stroke-[1.8] dark:text-slate-200" />
            <span>{t('mediaPreview.regenerate')}</span>
          </button>
        </div>
      </div>
      {canDeliverToProject && onDeliverToProject && (
        <div className="bg-white rounded-2xl p-3 border border-indigo-200/70 shadow-xs dark:border-indigo-500/20 dark:bg-[#18191c]">
          <button
            type="button"
            onClick={onDeliverToProject}
            className="w-full flex items-center justify-center gap-2 px-3 py-2 rounded-xl bg-indigo-600 text-white hover:bg-indigo-700 text-[13px] font-medium transition-all cursor-pointer active:scale-98"
          >
            <Send className="w-4 h-4 shrink-0 stroke-[1.8]" />
            <span>投递至管理项目</span>
          </button>
        </div>
      )}
    </div>
  );
});
