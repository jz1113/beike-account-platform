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
      message.success(
        `已彻底清空摄影剧本与视觉资产库（共删除 ${res.purged} 项）`,
      );
      onImportSuccess?.();
      await invalidateAssets();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '清空摄影剧本库失败');
    } finally {
      setPurgingAll(false);
    }
  };

  const confirmPurgeAll = () => {
    modal.confirm({
      title: '确认彻底清空摄影剧本库？',
      icon: <ExclamationCircleOutlined style={{ color: '#ff4d4f' }} />,
      content:
        '将删除当前库内全部摄影剧本及历史视觉资产记录（绝不影响商品池、16:9多视图与已产成片），清空后可随时重新从本机剧本库同步导入。',
      okText: '确认清空',
      cancelText: '取消',
      okButtonProps: { danger: true, loading: purgingAll },
      onOk: handlePurgeAll,
    });
  };

  const handleUploadZip = async (file: File) => {
    setImportingZip(true);
    try {
      if (file.name.toLowerCase().endsWith('.json')) {
        const rawText = await file.text();
        const parsed: unknown = JSON.parse(rawText);
        const recipes = Array.isArray(parsed)
          ? parsed
          : parsed &&
              typeof parsed === 'object' &&
              Array.isArray((parsed as { recipes?: unknown[] }).recipes)
            ? (parsed as { recipes: unknown[] }).recipes
            : parsed && typeof parsed === 'object'
              ? [parsed]
              : [];
        if (recipes.length === 0) {
          message.warning('JSON 文件中未发现合法的摄影剧本条目');
          setImportingZip(false);
          return false;
        }
        const res = await jdApi.importJdSceneRecipes({
          sourceBatch: file.name.replace(/\.json$/i, ''),
          recipes: recipes as Record<string, unknown>[],
        });
        message.success(
          `摄影剧本导入完成：新增 ${res.imported} 套 · 更新 ${res.updated} 套（已保留线上 QA 飞轮数据）`,
        );
      } else {
        const res = await jdApi.importJdVisualAssetsZip(file);
        message.success(
          `资产包导入完成：新增 ${res.imported} · 更新 ${res.updated} · 共 ${res.total} 条`,
        );
      }
      setImportModalOpen(false);
      onImportSuccess?.();
      await invalidateAssets();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '导入摄影剧本失败');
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
            label: '清空剧本库',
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
          导入剧本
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
        title="同步与导入摄影剧本库（0 原图纯文本）"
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
                立即同步剧本库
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
              { label: '从本机剧本主库同步', value: 'local' },
              { label: '上传剧本 JSON / .zip 包', value: 'zip' },
            ]}
          />

          {importTab === 'local' ? (
            <Flex vertical gap={12}>
              <div>
                <Text strong style={{ display: 'block', marginBottom: 6 }}>
                  本机摄影剧本主库目录（自动扫描 {'摄影剧本/**/*.json'} · 0
                  原图入库）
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
                同步前清空现有剧本与历史旧资产（全量重构剧本库时勾选）
              </Checkbox>
            </Flex>
          ) : (
            <Upload.Dragger
              accept=".json,.zip,application/json"
              showUploadList={false}
              disabled={importingZip}
              beforeUpload={(file) => void handleUploadZip(file)}
            >
              <p className="ant-upload-drag-icon">
                <InboxOutlined />
              </p>
              <p className="ant-upload-text">
                {importingZip
                  ? '正在解析并导入摄影剧本...'
                  : '点击或拖拽 摄影剧本汇总包.json 或 .zip 到此区域'}
              </p>
              <p className="ant-upload-hint">
                支持反商业化自然语言摄影剧本 JSON（保留线上 QA 飞轮数据）及兼容
                .zip 归档包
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
