import { useRef, useState } from 'react';
import { exportZipDownload } from '@client/shared/api/exportZipDownload';
import { getSignedInWorkspace } from '@client/shared/api/workspaceClient';
import { permanentDeleteGeneration } from '@client/shared/api/permanentDeleteGeneration';
import { confirmAction } from '@client/shared/utils/confirmAction';
import { t } from '@client/shared/i18n';
import { getAssetDownloadExtension } from '@client/shared/utils/assetTaskData';
import { formatUserError } from '@shared/domain/models/upstreamErrors';
import type { AssetCanvasProject } from '../model/canvasAssets';
import { collectProtectedAssetMedia, type MergedAssetTask } from '../model/agentAssetFilter';
import { loadCustomAssets } from '@client/shared/media/customAssetStorage';

type Task = MergedAssetTask;
interface Params {
  canvasProjects: AssetCanvasProject[];
  mergedTasks: Task[];
  showToast: (message: string) => void;
  refetchAssetTasks: () => Promise<unknown>;
}

export function useAssetActions({ mergedTasks, showToast, refetchAssetTasks, canvasProjects }: Params) {
  const [isDeleting, setIsDeleting] = useState(false);
  const [isDownloadingZip, setIsDownloadingZip] = useState(false);
  const lock = useRef(false);
  const isBusy = isDeleting || isDownloadingZip;

  const handleBatchDeleteTasks = async (ids: string[]) => {
    const workspace = getSignedInWorkspace();
    const targets = mergedTasks.filter(task => ids.includes(task.id));
    if (!targets.length || lock.current || isBusy) return false;
    lock.current = true;
    try {
      if (!(await confirmAction({
        deletion: true,
        appearance: 'neutral',
        description: t('common.deletionIrreversible'),
      })) || getSignedInWorkspace() !== workspace) return false;
      setIsDeleting(true);
      const protectUrls = collectProtectedAssetMedia(canvasProjects, loadCustomAssets(), typeof window === 'undefined' ? undefined : window.location?.origin);
      const result = await permanentDeleteGeneration(targets, { protectUrls });
      if (!result.ok) throw new Error(`${result.partial ? '部分记录已删除，剩余记录仍保留。' : ''}${result.error || '服务端删除失败，请重试'}`);
      const success = `已删除选中的 ${targets.length} 条记录`;
      showToast(result.warning ? `${success}；${result.warning}` : success);
      await refetchAssetTasks().catch(() => undefined);
      return true;
    } catch (error) {
      showToast(`删除未全部完成：${formatUserError(error, '请重试')}`);
      void refetchAssetTasks().catch(() => undefined);
      return false;
    } finally {
      lock.current = false;
      setIsDeleting(false);
    }
  };

  const handleBatchDownloadTasks = async (ids: string[]) => {
    if (lock.current || isBusy) return;
    const tasks = mergedTasks.filter(task => ids.includes(task.id) && task.resultUrl && task.status !== 'FAILURE');
    if (!tasks.length) { showToast('选中的记录中没有可下载的媒体文件'); return; }
    lock.current = true;
    setIsDownloadingZip(true);
    showToast(`正在将 ${tasks.length} 个媒体打包为 ZIP…`);
    try {
      const images = tasks.map((task, index) => ({ url: task.resultUrl, filename: `${String(index + 1).padStart(3, '0')}_${(task.prompt || 'asset').slice(0, 20).replace(/[/\\?%*:|"<>]/g, '_')}.${getAssetDownloadExtension(task.mediaType, task.resultUrl)}` }));
      const result = await exportZipDownload({ images, folderName: `beike_batch_${Date.now()}` }, `beike_batch_${new Date().toISOString().slice(0, 10)}.zip`);
      showToast(result.partial ? `已导出 ${result.succeeded} 项，${result.failed} 项失败；压缩包内附失败清单，可重试` : 'ZIP 已打包，已发起浏览器下载');
    } catch (error) {
      showToast(`打包下载失败：${formatUserError(error, '请稍后重试')}`);
    } finally {
      lock.current = false;
      setIsDownloadingZip(false);
    }
  };

  return { isDeleting, isDownloadingZip, handleBatchDeleteTasks, handleBatchDownloadTasks };
}
