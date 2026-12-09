import {
  DeleteOutlined,
  EllipsisOutlined,
  ExclamationCircleOutlined,
  FileTextOutlined,
  InboxOutlined,
  ReloadOutlined,
  UploadOutlined,
} from '@ant-design/icons';
import { useQueryClient } from '@tanstack/react-query';
import { useAccess } from '@umijs/max';
import type { MenuProps } from 'antd';
import {
  App,
  Button,
  Checkbox,
  Dropdown,
  Flex,
  Input,
  Modal,
  Segmented,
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
 * 复用资产包导入（本机目录同步 + .zip 上传合一弹窗）与精简顶部操作组。
 */
export function useVisualAssetImportActions({
  onImportSuccess,
  onRefresh,
  refreshLoading = false,
}: VisualAssetImportActionsOptions = {}) {
  const { message, modal } = App.useApp();
  const access = useAccess();
  const canManageLead = Boolean(access.canDeleteData);
  const queryClient = useQueryClient();

  const [importModalOpen, setImportModalOpen] = useState<boolean>(false);
  const [importTab, setImportTab] = useState<'local' | 'zip'>('local');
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

  const confirmPurgeAll = () => {
    modal.confirm({
      title: '确认彻底清空视觉资产库？',
      icon: <ExclamationCircleOutlined style={{ color: '#ff4d4f' }} />,
      content:
        '将永久删除当前库内全部动作线稿、空镜、色卡、人设与规则及托管图片（不影响任务池与成片），清空后可重新同步提交。',
      okText: '确认清空',
      cancelText: '取消',
      okButtonProps: { danger: true, loading: purgingAll },
      onOk: handlePurgeAll,
    });
  };

  const handleUploadZip = async (file: File) => {
    setImportingZip(true);
    try {
      const res = await jdApi.importJdVisualAssetsZip(file);
      message.success(
        `资产包导入完成：新增 ${res.imported} · 更新 ${res.updated} · 共 ${res.total} 条`,
      );
      setImportModalOpen(false);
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
      setImportModalOpen(false);
      onImportSuccess?.();
      await invalidateAssets();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '本机目录同步失败');
    } finally {
      setImportingLocal(false);
    }
  };

  const moreMenuItems: MenuProps['items'] = [
    {
      key: 'logs',
      icon: <FileTextOutlined />,
      label: '审核与删图日志',
      onClick: () => setLogDrawerOpen(true),
    },
    ...(canManageLead
      ? [
          { type: 'divider' as const },
          {
            key: 'purge',
            icon: <DeleteOutlined />,
            danger: true,
            label: '清空资产库',
            disabled: purgingAll,
            onClick: confirmPurgeAll,
          },
        ]
      : []),
  ];

  const actionButtons = (
    <Space size={6} wrap>
      {canManageLead && (
        <Button
          type="primary"
          icon={<UploadOutlined />}
          style={{ height: 34, borderRadius: 8 }}
          onClick={() => setImportModalOpen(true)}
        >
          导入资产
        </Button>
      )}
      <Tooltip title="刷新">
        <Button
          icon={<ReloadOutlined />}
          style={{ width: 34, height: 34, borderRadius: 8 }}
          loading={refreshLoading}
          onClick={() => void (onRefresh ? onRefresh() : invalidateAssets())}
        />
      </Tooltip>
      <Dropdown
        menu={{ items: moreMenuItems }}
        placement="bottomRight"
        trigger={['click']}
      >
        <Tooltip title="更多操作">
          <Button
            icon={<EllipsisOutlined />}
            style={{ width: 34, height: 34, borderRadius: 8 }}
            loading={purgingAll}
          />
        </Tooltip>
      </Dropdown>
    </Space>
  );

  const localSyncModal = (
    <>
      <Modal
        centered
        width={500}
        open={importModalOpen}
        title="导入视觉资产"
        onCancel={() => {
          if (!importingLocal && !importingZip) setImportModalOpen(false);
        }}
        footer={
          importTab === 'local' ? (
            <Space>
              <Button
                disabled={importingLocal}
                onClick={() => setImportModalOpen(false)}
              >
                取消
              </Button>
              <Button
                type="primary"
                loading={importingLocal}
                onClick={() => void handleImportLocalDir()}
              >
                立即同步
              </Button>
            </Space>
          ) : null
        }
      >
        <Flex vertical gap={14}>
          <Segmented
            block
            value={importTab}
            onChange={(v) => setImportTab(v as 'local' | 'zip')}
            options={[
              { label: '从本机目录同步', value: 'local' },
              { label: '上传 .zip 资产包', value: 'zip' },
            ]}
          />

          {importTab === 'local' ? (
            <Flex vertical gap={12}>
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
          ) : (
            <Upload.Dragger
              accept=".zip"
              showUploadList={false}
              disabled={importingZip}
              beforeUpload={(file) => void handleUploadZip(file)}
            >
              <p className="ant-upload-drag-icon">
                <InboxOutlined />
              </p>
              <p className="ant-upload-text">
                {importingZip
                  ? '正在上传并导入资产包...'
                  : '点击或拖拽 .zip 资产包到此区域'}
              </p>
              <p className="ant-upload-hint">
                支持动作线稿、空镜组、色卡、人设与机位光影资产包
              </p>
            </Upload.Dragger>
          )}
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
