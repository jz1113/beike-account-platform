import {
  DeleteOutlined,
  FileTextOutlined,
  FolderOpenOutlined,
  ReloadOutlined,
  UploadOutlined,
} from '@ant-design/icons';
import { useQueryClient } from '@tanstack/react-query';
import { useAccess } from '@umijs/max';
import {
  Alert,
  App,
  Button,
  Checkbox,
  Flex,
  Input,
  Modal,
  Popconfirm,
  Space,
  Tooltip,
  Typography,
  Upload,
} from 'antd';
import { useCallback, useState } from 'react';
import { jdApi } from '@/services/manage/jd';
import { JdAuditFeedbackLogDrawer } from './JdAuditFeedbackLogDrawer';
import { DEFAULT_LOCAL_ASSET_DIR } from './jdVisualAssetLibraryMeta';

const { Text } = Typography;

export interface VisualAssetImportActionsOptions {
  onImportSuccess?: () => void;
  onRefresh?: () => Promise<unknown>;
  refreshLoading?: boolean;
}

/**
 * 复用资产包上传（.zip）、本机目录同步弹窗与顶部操作按钮组。
 */
export function useVisualAssetImportActions({
  onImportSuccess,
  onRefresh,
  refreshLoading = false,
}: VisualAssetImportActionsOptions = {}) {
  const { message } = App.useApp();
  const access = useAccess();
  const canManageLead = Boolean(access.canDeleteData);
  const queryClient = useQueryClient();

  const [localModalOpen, setLocalModalOpen] = useState<boolean>(false);
  const [localDirInput, setLocalDirInput] = useState<string>(
    DEFAULT_LOCAL_ASSET_DIR,
  );
  const [replaceAllOnSync, setReplaceAllOnSync] = useState<boolean>(false);
  const [importingZip, setImportingZip] = useState<boolean>(false);
  const [importingLocal, setImportingLocal] = useState<boolean>(false);
  const [purgingAll, setPurgingAll] = useState<boolean>(false);
  const [logDrawerOpen, setLogDrawerOpen] = useState<boolean>(false);

  const invalidateAssets = useCallback(async () => {
    await queryClient.invalidateQueries({
      queryKey: ['jd-graphic-visual-assets'],
    });
    await queryClient.invalidateQueries({
      queryKey: ['jd-graphic-preview-prompt'],
    });
    await queryClient.invalidateQueries({
      queryKey: ['jd-graphic-content-recipe'],
    });
  }, [queryClient]);

  const handlePurgeAll = async () => {
    setPurgingAll(true);
    try {
      const res = await jdApi.purgeAllJdVisualAssets();
      message.success(`已彻底清空视觉资产库（共删除 ${res.purged} 项）`);
      onImportSuccess?.();
      await invalidateAssets();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '清空视觉资产库失败');
    } finally {
      setPurgingAll(false);
    }
  };

  const handleUploadZip = async (file: File) => {
    setImportingZip(true);
    try {
      const res = await jdApi.importJdVisualAssetsZip(file);
      message.success(
        `资产包导入完成：新增 ${res.imported} · 更新 ${res.updated} · 共 ${res.total} 条`,
      );
      onImportSuccess?.();
      await invalidateAssets();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '资产包导入失败');
    } finally {
      setImportingZip(false);
    }
    return false;
  };

  const handleImportLocalDir = async () => {
    const trimmed = localDirInput.trim();
    if (!trimmed) {
      message.warning('请输入本机资产库目录路径');
      return;
    }
    setImportingLocal(true);
    try {
      const res = await jdApi.importJdVisualAssetsLocalDir(trimmed, {
        replaceAll: replaceAllOnSync,
      });
      message.success(
        `目录同步完成：新增 ${res.imported} · 更新 ${res.updated} · 共 ${res.total} 条`,
      );
      setLocalModalOpen(false);
      onImportSuccess?.();
      await invalidateAssets();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '本机目录同步失败');
    } finally {
      setImportingLocal(false);
    }
  };

  const actionButtons = (
    <Space size={8} wrap>
      {canManageLead && (
        <>
          <Upload
            accept=".zip"
            showUploadList={false}
            disabled={importingZip}
            beforeUpload={(file) => void handleUploadZip(file)}
          >
            <Button icon={<UploadOutlined />} loading={importingZip}>
              上传资产包 (.zip)
            </Button>
          </Upload>
          <Button
            type="primary"
            icon={<FolderOpenOutlined />}
            onClick={() => setLocalModalOpen(true)}
          >
            从本机目录同步入库
          </Button>
          <Popconfirm
            title="确认彻底清空视觉资产库？"
            description="将永久删除当前库内全部动作线稿、空镜、色卡、人设与规则及托管图片（不影响任务池与成片），清空后可重新同步提交。"
            okText="确认清空"
            cancelText="取消"
            okButtonProps={{ danger: true, loading: purgingAll }}
            onConfirm={() => void handlePurgeAll()}
          >
            <Button danger icon={<DeleteOutlined />} loading={purgingAll}>
              清空资产库
            </Button>
          </Popconfirm>
        </>
      )}
      <Button
        icon={<FileTextOutlined />}
        onClick={() => setLogDrawerOpen(true)}
      >
        审核与删图日志
      </Button>
      <Tooltip title="刷新资产列表">
        <Button
          icon={<ReloadOutlined />}
          loading={refreshLoading}
          onClick={() => void (onRefresh ? onRefresh() : invalidateAssets())}
        />
      </Tooltip>
    </Space>
  );

  const localSyncModal = (
    <>
      <Modal
        centered
        width={520}
        open={localModalOpen}
        title="从本机目录同步实拍资产库"
        okText="立即同步入库"
        cancelText="取消"
        confirmLoading={importingLocal}
        onCancel={() => setLocalModalOpen(false)}
        onOk={() => void handleImportLocalDir()}
      >
        <Flex vertical gap={12}>
          <Alert
            type="info"
            showIcon
            title="将直接扫描服务端本机资产库目录（优先读取 system_assets_pack/，兼容根级旧目录），入库并刷新索引快照。"
          />
          <div>
            <Text strong style={{ display: 'block', marginBottom: 6 }}>
              本机资产库目录路径
            </Text>
            <Input
              value={localDirInput}
              onChange={(e) => setLocalDirInput(e.target.value)}
              placeholder={DEFAULT_LOCAL_ASSET_DIR}
              allowClear
            />
          </div>
          <Checkbox
            checked={replaceAllOnSync}
            onChange={(e) => setReplaceAllOnSync(e.target.checked)}
          >
            同步前清空旧版视觉资产（切换全量新资产包时建议勾选）
          </Checkbox>
        </Flex>
      </Modal>
      <JdAuditFeedbackLogDrawer
        open={logDrawerOpen}
        onClose={() => setLogDrawerOpen(false)}
      />
    </>
  );

  return {
    invalidateAssets,
    actionButtons,
    localSyncModal,
  };
}
