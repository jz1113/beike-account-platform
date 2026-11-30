import {
  CopyOutlined,
  DownloadOutlined,
  FileMarkdownOutlined,
  FileTextOutlined,
  ReloadOutlined,
} from '@ant-design/icons';
import { ProCard } from '@ant-design/pro-components';
import { skipToken, useQuery } from '@tanstack/react-query';
import {
  App,
  Badge,
  Button,
  Descriptions,
  Drawer,
  Empty,
  Flex,
  Select,
  Space,
  Spin,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useMemo, useState } from 'react';
import {
  type DocViewMode,
  downloadTextAsFile,
  MarkdownDocViewer,
} from '@/components/MarkdownDocViewer';
import { aiCenterApi } from '@/services/manage/aiCenter';
import { buildAuthedDownloadUrl } from '@/services/manage/transport';
import type { CenterMaterial, CenterSkill } from '@/services/manage/types';
import {
  AiCapabilityTags,
  AiScopeTagGroup,
} from '../components/useAiCenterScope';

const { Paragraph, Text } = Typography;

function formatBytes(size: number): string {
  if (!size) return '0 B';
  if (size < 1024) return `${size} B`;
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`;
  return `${(size / (1024 * 1024)).toFixed(2)} MB`;
}

const TOOL_STATUS_BADGE: Record<
  string,
  {
    status: 'success' | 'processing' | 'error' | 'warning' | 'default';
    text: string;
  }
> = {
  ready: { status: 'success', text: '已就绪' },
  installing: { status: 'processing', text: '安装中' },
  missing: { status: 'warning', text: '服务器缺失' },
  failed: { status: 'error', text: '安装失败' },
  none: { status: 'default', text: '无需外部依赖' },
};

interface SkillDetailDrawerProps {
  skill: CenterSkill | null;
  materials: CenterMaterial[];
  canEdit: boolean;
  onClose: () => void;
  onProvisioned: (updated: CenterSkill) => void;
}

export const SkillDetailDrawer: React.FC<SkillDetailDrawerProps> = ({
  skill,
  materials,
  canEdit,
  onClose,
  onProvisioned,
}) => {
  const { message } = App.useApp();
  const [selection, setSelection] = useState<{
    skillId: number;
    path: string;
  }>();
  const [viewMode, setViewMode] = useState<DocViewMode>('preview');
  const [provisioning, setProvisioning] = useState(false);

  const sortedFiles = useMemo(() => {
    const files = [...(skill?.files || [])];
    files.sort((a, b) => {
      const aIsMain = a.path.toLowerCase().endsWith('skill.md') ? 0 : 1;
      const bIsMain = b.path.toLowerCase().endsWith('skill.md') ? 0 : 1;
      if (aIsMain !== bIsMain) return aIsMain - bIsMain;
      return a.path.localeCompare(b.path);
    });
    return files;
  }, [skill?.files]);

  const activeFilePath =
    (skill &&
      selection?.skillId === skill.id &&
      sortedFiles.some((f) => f.path === selection.path) &&
      selection.path) ||
    sortedFiles[0]?.path ||
    '';

  const file = useQuery({
    queryKey: ['skill-file', skill?.id, skill?.version, activeFilePath],
    queryFn:
      skill && activeFilePath
        ? () => aiCenterApi.readSkillFile(skill.id, activeFilePath)
        : skipToken,
  });

  const isBinaryFile = Boolean(activeFilePath && file.data?.binary);
  const activeFileContent = activeFilePath
    ? file.data?.content
    : skill?.promptContent;

  const handleProvision = async () => {
    if (!skill) return;
    setProvisioning(true);
    try {
      const updated = await aiCenterApi.provisionSkill(skill.id);
      message.success('服务器隔离工具环境检查与配置完成');
      onProvisioned(updated);
    } finally {
      setProvisioning(false);
    }
  };

  const handleCopy = async () => {
    if (!activeFileContent) return;
    await navigator.clipboard.writeText(activeFileContent);
    message.success(`已复制 ${activeFilePath || 'SKILL.md'} 全文到剪贴板`);
  };

  const handleDownloadCurrent = () => {
    if (!activeFileContent) return;
    const baseName =
      (activeFilePath || 'SKILL.md').split('/').pop() || 'SKILL.md';
    downloadTextAsFile(activeFileContent, baseName);
    message.success(`已下载 ${baseName}`);
  };

  const linkedMaterials = skill
    ? materials.filter((m) => skill.linkedMaterialIds?.includes(m.id))
    : [];

  const envBadge =
    TOOL_STATUS_BADGE[skill?.envStatus || 'none'] || TOOL_STATUS_BADGE.none;

  return (
    <Drawer
      title={
        skill ? (
          <Space size={8} wrap>
            <FileMarkdownOutlined style={{ color: 'var(--ant-blue-7)' }} />
            <span>{skill.name}</span>
            <AiScopeTagGroup
              scopeType={skill.scopeType}
              projectKeys={skill.projectKeys}
            />
            {skill.scopeType === 'project' && (
              <Tag color="volcano">项目专属 · 禁其他项目及C端</Tag>
            )}
            <Tag color="geekblue">{skill.version}</Tag>
          </Space>
        ) : (
          'Skill 详情'
        )
      }
      open={Boolean(skill)}
      onClose={onClose}
      size={880}
      destroyOnHidden
      extra={
        skill && (
          <Space size={8} wrap>
            <Select<DocViewMode>
              value={viewMode}
              onChange={setViewMode}
              style={{ width: 108 }}
              options={[
                { label: '排版预览', value: 'preview' },
                { label: '原始源码', value: 'raw' },
              ]}
            />
            {canEdit && (
              <Button
                icon={<ReloadOutlined />}
                loading={provisioning}
                onClick={() => void handleProvision()}
              >
                装配环境
              </Button>
            )}
            <Button
              icon={<CopyOutlined />}
              disabled={!activeFileContent || file.isError || isBinaryFile}
              onClick={() => void handleCopy()}
            >
              复制全文
            </Button>
            <Button
              icon={<DownloadOutlined />}
              disabled={!activeFileContent || file.isError || isBinaryFile}
              onClick={handleDownloadCurrent}
            >
              下载当前文件
            </Button>
            <Button
              type="primary"
              icon={<DownloadOutlined />}
              onClick={() =>
                window.open(
                  buildAuthedDownloadUrl(
                    `/api/datacenter/skills/${skill.id}/download`,
                  ),
                  '_blank',
                )
              }
            >
              下载 .zip 包
            </Button>
          </Space>
        )
      }
    >
      {skill && (
        <Flex vertical gap={16}>
          <Descriptions bordered size="small" column={3}>
            <Descriptions.Item label="唯一编码">
              <Text code>{skill.skillCode}</Text>
            </Descriptions.Item>
            <Descriptions.Item label="适用范围">
              <AiScopeTagGroup
                scopeType={skill.scopeType}
                projectKeys={skill.projectKeys}
              />
            </Descriptions.Item>
            <Descriptions.Item label="工具环境状态">
              <Badge status={envBadge.status} text={envBadge.text} />
            </Descriptions.Item>
            <Descriptions.Item label="涉及 AI 能力" span={3}>
              <AiCapabilityTags capabilities={skill.capabilities} />
            </Descriptions.Item>
            <Descriptions.Item label="自动调用触发条件" span={3}>
              {skill.autoInvoke ? (
                <span>
                  <Tag color="purple">自动路由已开启</Tag>
                  {skill.triggerDesc || skill.description || '-'}
                </span>
              ) : (
                <Tag>仅手动调试</Tag>
              )}
            </Descriptions.Item>
          </Descriptions>

          <Tabs
            items={[
              {
                key: 'files',
                label: `包内文件 (${skill.fileCount || 1})`,
                children: (
                  <Flex vertical gap={14}>
                    {sortedFiles.length > 0 && (
                      <Tabs
                        size="small"
                        activeKey={activeFilePath}
                        onChange={(key) =>
                          setSelection({ skillId: skill.id, path: key })
                        }
                        items={sortedFiles.map((f) => {
                          const isMain = f.path
                            .toLowerCase()
                            .endsWith('skill.md');
                          return {
                            key: f.path,
                            label: isMain ? (
                              <span>
                                <FileTextOutlined style={{ marginRight: 6 }} />
                                SKILL.md（主指令）
                              </span>
                            ) : (
                              <span>
                                {f.path}{' '}
                                <Text type="secondary" style={{ fontSize: 11 }}>
                                  ({formatBytes(f.size)})
                                </Text>
                              </span>
                            ),
                          };
                        })}
                      />
                    )}

                    {file.isLoading ? (
                      <Flex justify="center" style={{ padding: 56 }}>
                        <Spin />
                      </Flex>
                    ) : file.isError ? (
                      <Empty description="读取当前文件失败，请重新选择或刷新。" />
                    ) : isBinaryFile ? (
                      <Empty
                        description={`二进制文件（大小 ${formatBytes(file.data?.size || 0)}），暂不支持在线排版预览，请下载查看。`}
                      />
                    ) : (
                      <MarkdownDocViewer
                        content={activeFileContent}
                        filePath={activeFilePath || 'SKILL.md'}
                        viewMode={viewMode}
                      />
                    )}
                  </Flex>
                ),
              },
              {
                key: 'tools',
                label: `Tools 与安装日志 (${skill.requiredTools?.length || 0})`,
                children: (
                  <Flex vertical gap={12}>
                    <ProCard
                      title="声明与自动发现的 Tools 清单"
                      variant="outlined"
                      size="small"
                    >
                      {skill.requiredTools?.length ? (
                        <Flex gap={8} wrap>
                          {skill.requiredTools.map((t) => {
                            const b =
                              TOOL_STATUS_BADGE[t.status] ||
                              TOOL_STATUS_BADGE.none;
                            return (
                              <Tag
                                key={`${t.kind}-${t.name}`}
                                style={{ padding: '4px 10px', margin: 0 }}
                              >
                                <Space size={6}>
                                  <Badge status={b.status} />
                                  <Text strong>[{t.kind}]</Text>
                                  <Text code>{t.name}</Text>
                                  <Text
                                    type="secondary"
                                    style={{ fontSize: 11 }}
                                  >
                                    ({t.source})
                                  </Text>
                                </Space>
                              </Tag>
                            );
                          })}
                        </Flex>
                      ) : (
                        <Empty description="暂无声明的 Tools" />
                      )}
                    </ProCard>
                    <ProCard
                      title="服务器隔离环境自动配置日志"
                      variant="outlined"
                      size="small"
                      extra={
                        skill.envUpdatedAt ? (
                          <Text type="secondary" style={{ fontSize: 12 }}>
                            最近执行：
                            {dayjs(skill.envUpdatedAt).format(
                              'YYYY-MM-DD HH:mm:ss',
                            )}
                          </Text>
                        ) : null
                      }
                    >
                      <Paragraph
                        style={{
                          whiteSpace: 'pre-wrap',
                          fontFamily: 'monospace',
                          fontSize: 12,
                          background: 'var(--ant-color-fill-tertiary)',
                          color: 'var(--ant-color-text)',
                          padding: 12,
                          borderRadius: 8,
                          marginBottom: 0,
                        }}
                      >
                        {skill.envLog ||
                          '暂无外部依赖安装记录（纯提示词或仅使用内置工具）。'}
                      </Paragraph>
                    </ProCard>
                  </Flex>
                ),
              },
              {
                key: 'materials',
                label: `联动 AI 数据库资产 (${linkedMaterials.length})`,
                children: linkedMaterials.length ? (
                  <Flex vertical gap={10}>
                    {linkedMaterials.map((m) => (
                      <ProCard
                        key={m.id}
                        size="small"
                        variant="outlined"
                        title={
                          <Space>
                            <Text code>{m.assetCode}</Text>
                            <Text strong>{m.title}</Text>
                            <Tag color="cyan">{m.category}</Tag>
                          </Space>
                        }
                        extra={
                          <AiScopeTagGroup
                            scopeType={m.scopeType}
                            projectKeys={m.projectKeys}
                          />
                        }
                      >
                        <Text type="secondary">
                          {m.summary || '（无摘要）'}
                        </Text>
                      </ProCard>
                    ))}
                  </Flex>
                ) : (
                  <Empty description="当前未显式绑定固定资产；Agent 运行时仍会自动按关键词检索同项目 AI 数据库。" />
                ),
              },
            ]}
          />
        </Flex>
      )}
    </Drawer>
  );
};
