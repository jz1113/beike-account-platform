import {
  CloseOutlined,
  DownloadOutlined,
  FileMarkdownOutlined,
  ReloadOutlined,
} from '@ant-design/icons';
import { ProCard } from '@ant-design/pro-components';
import { skipToken, useQuery } from '@tanstack/react-query';
import {
  App,
  Badge,
  Button,
  Drawer,
  Empty,
  Flex,
  Space,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useState } from 'react';
import {
  type DocViewMode,
  downloadTextAsFile,
} from '@/components/MarkdownDocViewer';
import { aiCenterApi } from '@/services/manage/aiCenter';
import { buildAuthedDownloadUrl } from '@/services/manage/transport';
import type { CenterMaterial, CenterSkill } from '@/services/manage/types';
import { AiScopeTagGroup } from '../components/useAiCenterScope';
import {
  type SkillExplorerFileItem,
  SkillFileExplorer,
} from './SkillFileExplorer';

const { Paragraph, Text } = Typography;

type SkillDetailTabKey = 'files' | 'tools' | 'materials';

const BUILTIN_TOOL_LABEL_MAP: Record<
  string,
  { label: string; description: string }
> = {
  search_ai_database: {
    label: 'AI 知识库检索',
    description: '检索当前授权项目及全局 AI 知识库文档',
  },
  run_skill_script: {
    label: '隔离脚本执行',
    description: '在服务器沙箱运行包内 Python / Node.js 脚本',
  },
  query_business_snapshot: {
    label: '业务快照只读查询',
    description: '读取授权业务线脱敏数据与近期样本',
  },
  generate_image: {
    label: 'AI 图像生成',
    description: '调用项目配置的生图网关生成图片',
  },
  generate_video: {
    label: 'AI 视频生成',
    description: '调用项目配置的视频网关生成短视频',
  },
};

const TOOL_STATUS_BADGE: Record<
  string,
  {
    status: 'success' | 'processing' | 'error' | 'warning' | 'default';
    text: string;
  }
> = {
  ready: { status: 'success', text: '环境就绪' },
  installing: { status: 'processing', text: '安装中' },
  missing: { status: 'warning', text: '缺少依赖' },
  failed: { status: 'error', text: '环境异常' },
  none: { status: 'default', text: '免外部依赖' },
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
  const [activeTab, setActiveTab] = useState<SkillDetailTabKey>('files');
  const [selection, setSelection] = useState<{
    skillId: number;
    path: string;
  }>();
  const [viewMode, setViewMode] = useState<DocViewMode>('preview');
  const [provisioning, setProvisioning] = useState(false);

  useEffect(() => {
    if (skill?.id) {
      setActiveTab('files');
    }
  }, [skill?.id]);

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

  const displayFiles = useMemo<SkillExplorerFileItem[]>(() => {
    if (sortedFiles.length > 0) {
      return sortedFiles.map((f) => ({ path: f.path, size: f.size }));
    }
    if (!skill) return [];
    return [
      {
        path: 'SKILL.md',
        size: new Blob([skill.promptContent || '']).size,
      },
    ];
  }, [sortedFiles, skill]);

  const activeFilePath =
    (skill &&
      selection?.skillId === skill.id &&
      displayFiles.some((f) => f.path === selection.path) &&
      selection.path) ||
    displayFiles[0]?.path ||
    '';

  const hasRemoteFile = sortedFiles.some((f) => f.path === activeFilePath);

  const file = useQuery({
    queryKey: ['skill-file', skill?.id, skill?.version, activeFilePath],
    queryFn:
      skill && activeFilePath && hasRemoteFile
        ? () => aiCenterApi.readSkillFile(skill.id, activeFilePath)
        : skipToken,
  });

  const isBinaryFile = Boolean(hasRemoteFile && file.data?.binary);
  const activeFileContent = hasRemoteFile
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
    try {
      await navigator.clipboard.writeText(activeFileContent);
      message.success(`已复制 ${activeFilePath || 'SKILL.md'} 全文到剪贴板`);
    } catch {
      message.warning('剪贴板受限，请手动选择复制');
    }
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

  const versionText = `v${String(skill?.version || '1.0.0').replace(/^v/i, '')}`;

  return (
    <Drawer
      title={
        skill ? (
          <Flex vertical gap={6} style={{ minWidth: 0 }}>
            <Flex align="center" gap={10} wrap={false}>
              <span
                style={{
                  width: 28,
                  height: 28,
                  borderRadius: 8,
                  background: 'var(--ant-blue-1)',
                  color: 'var(--ant-blue-6)',
                  display: 'inline-flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  flexShrink: 0,
                  fontSize: 15,
                }}
              >
                <FileMarkdownOutlined />
              </span>
              <span
                style={{
                  fontSize: 16,
                  fontWeight: 600,
                  lineHeight: '24px',
                  color: 'var(--ant-color-text-heading)',
                }}
              >
                {skill.name}
              </span>
              <Tag color="geekblue" style={{ margin: 0, flexShrink: 0 }}>
                {versionText}
              </Tag>
            </Flex>
            <Flex align="center" gap={8} wrap style={{ paddingLeft: 38 }}>
              <AiScopeTagGroup
                scopeType={skill.scopeType}
                projectKeys={skill.projectKeys}
              />
              {skill.autoInvoke && (
                <Tag color="purple" style={{ margin: 0 }}>
                  自动路由
                </Tag>
              )}
              <Text
                type="secondary"
                style={{
                  fontSize: 12,
                  fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace',
                }}
              >
                {skill.skillCode}
              </Text>
              <Badge
                status={envBadge.status}
                text={
                  <span
                    style={{
                      fontSize: 12,
                      color: 'var(--ant-color-text-secondary)',
                    }}
                  >
                    {envBadge.text}
                  </span>
                }
              />
            </Flex>
          </Flex>
        ) : (
          'Skill 详情'
        )
      }
      open={Boolean(skill)}
      onClose={onClose}
      closable={false}
      size={1040}
      destroyOnHidden
      styles={{
        header: { padding: '14px 20px' },
        body: {
          padding: '4px 20px 20px',
          display: 'flex',
          flexDirection: 'column',
          overflow: 'hidden',
        },
      }}
      extra={
        skill && (
          <Space size={8}>
            {canEdit && (
              <Button
                icon={<ReloadOutlined />}
                loading={provisioning}
                onClick={() => void handleProvision()}
              >
                环境检测
              </Button>
            )}
            <Button
              type="primary"
              icon={<DownloadOutlined />}
              onClick={() =>
                window.open(
                  buildAuthedDownloadUrl(
                    `/api/datacenter/skills/${skill.id}/download`,
                  ),
                  '_blank',
                  'noopener,noreferrer',
                )
              }
            >
              下载技能包
            </Button>
            <Button
              type="text"
              icon={<CloseOutlined />}
              onClick={onClose}
              aria-label="关闭"
            />
          </Space>
        )
      }
    >
      {skill && (
        <Flex vertical style={{ flex: 1, minHeight: 0 }}>
          <Tabs
            activeKey={activeTab}
            onChange={(key) => setActiveTab(key as SkillDetailTabKey)}
            style={{ marginBottom: 12, flexShrink: 0 }}
            items={[
              {
                key: 'files',
                label: `技能文件 (${displayFiles.length})`,
              },
              {
                key: 'tools',
                label: `工具与环境 (${(skill.builtinTools?.length || 0) + (skill.requiredTools?.length || 0)})`,
              },
              {
                key: 'materials',
                label: `关联知识库 (${linkedMaterials.length})`,
              },
            ]}
          />

          <div
            style={{
              flex: 1,
              minHeight: 0,
              display: 'flex',
              flexDirection: 'column',
            }}
          >
            {activeTab === 'files' && (
              <SkillFileExplorer
                files={displayFiles}
                activePath={activeFilePath}
                onSelectPath={(path) =>
                  setSelection({ skillId: skill.id, path })
                }
                content={activeFileContent}
                loading={hasRemoteFile && file.isLoading}
                error={hasRemoteFile && file.isError}
                binary={isBinaryFile}
                binarySize={file.data?.size || 0}
                viewMode={viewMode}
                onViewModeChange={setViewMode}
                onCopy={() => void handleCopy()}
                onDownload={handleDownloadCurrent}
              />
            )}

            {activeTab === 'tools' && (
              <div style={{ flex: 1, minHeight: 0, overflowY: 'auto' }}>
                <Flex vertical gap={12}>
                  <ProCard
                    title="宿主内置 Tools 权限清单"
                    variant="outlined"
                    size="small"
                    extra={
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        下载技能包时自动附带 TOOLS_CHECKLIST.md 与
                        TOOLS_MANIFEST.json
                      </Text>
                    }
                  >
                    {skill.builtinTools?.length ? (
                      <Flex vertical gap={8}>
                        {skill.builtinTools.map((toolName) => {
                          const meta = BUILTIN_TOOL_LABEL_MAP[toolName];
                          return (
                            <Flex
                              key={toolName}
                              align="center"
                              justify="space-between"
                              gap={12}
                              style={{
                                padding: '6px 10px',
                                borderRadius: 8,
                                background: 'var(--ant-color-fill-tertiary)',
                              }}
                            >
                              <Space size={8}>
                                <Tag color="blue" style={{ margin: 0 }}>
                                  {meta?.label || toolName}
                                </Tag>
                                <Text code style={{ fontSize: 12 }}>
                                  {toolName}
                                </Text>
                              </Space>
                              <Text type="secondary" style={{ fontSize: 12 }}>
                                {meta?.description || '宿主运行时声明工具'}
                              </Text>
                            </Flex>
                          );
                        })}
                      </Flex>
                    ) : (
                      <Text type="secondary" style={{ fontSize: 12.5 }}>
                        无需宿主内置 Tool（系统流水线直调或纯指令模式）
                      </Text>
                    )}
                  </ProCard>
                  <ProCard
                    title="系统运行时与第三方依赖清单"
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
                                <Text type="secondary" style={{ fontSize: 11 }}>
                                  ({t.source})
                                </Text>
                              </Space>
                            </Tag>
                          );
                        })}
                      </Flex>
                    ) : (
                      <Empty description="暂无声明的外部运行依赖" />
                    )}
                  </ProCard>
                  <ProCard
                    title="环境检测日志"
                    variant="outlined"
                    size="small"
                    extra={
                      <Space size={12}>
                        <Badge status={envBadge.status} text={envBadge.text} />
                        {skill.envUpdatedAt ? (
                          <Text type="secondary" style={{ fontSize: 12 }}>
                            最近执行：
                            {dayjs(skill.envUpdatedAt).format(
                              'YYYY-MM-DD HH:mm:ss',
                            )}
                          </Text>
                        ) : null}
                      </Space>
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
              </div>
            )}

            {activeTab === 'materials' && (
              <div style={{ flex: 1, minHeight: 0, overflowY: 'auto' }}>
                {linkedMaterials.length ? (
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
                )}
              </div>
            )}
          </div>
        </Flex>
      )}
    </Drawer>
  );
};
