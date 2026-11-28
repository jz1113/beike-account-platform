import { ReloadOutlined, ThunderboltOutlined } from '@ant-design/icons';
import { ProCard } from '@ant-design/pro-components';
import {
  App,
  Badge,
  Button,
  Col,
  Descriptions,
  Drawer,
  Empty,
  Flex,
  Menu,
  Row,
  Space,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useState } from 'react';
import { buildAuthedDownloadUrl, novelApi } from '@/services/novel/api';
import type { CenterMaterial, CenterSkill } from '@/services/novel/types';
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
  const [activeFilePath, setActiveFilePath] = useState('');
  const [activeFileContent, setActiveFileContent] = useState('');
  const [loadingFile, setLoadingFile] = useState(false);
  const [provisioning, setProvisioning] = useState(false);

  useEffect(() => {
    if (!skill) {
      setActiveFilePath('');
      setActiveFileContent('');
      return;
    }
    const defaultFile =
      skill.files?.find((f) => f.path.toLowerCase().endsWith('skill.md'))
        ?.path ||
      skill.files?.[0]?.path ||
      '';
    if (defaultFile) {
      setActiveFilePath(defaultFile);
      setLoadingFile(true);
      novelApi
        .readSkillFile(skill.id, defaultFile)
        .then((res) =>
          setActiveFileContent(
            res.binary
              ? `（二进制文件，大小 ${formatBytes(res.size)}）`
              : res.content,
          ),
        )
        .catch(() => setActiveFileContent(skill.promptContent))
        .finally(() => setLoadingFile(false));
    } else {
      setActiveFileContent(skill.promptContent);
    }
  }, [skill]);

  const handleSelectFile = async (path: string) => {
    if (!skill) return;
    setActiveFilePath(path);
    setLoadingFile(true);
    try {
      const res = await novelApi.readSkillFile(skill.id, path);
      setActiveFileContent(
        res.binary
          ? `（二进制文件，大小 ${formatBytes(res.size)}）`
          : res.content,
      );
    } finally {
      setLoadingFile(false);
    }
  };

  const handleProvision = async () => {
    if (!skill) return;
    setProvisioning(true);
    try {
      const updated = await novelApi.provisionSkill(skill.id);
      message.success('服务器隔离工具环境检查与配置完成');
      onProvisioned(updated);
    } finally {
      setProvisioning(false);
    }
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
          <Space>
            <ThunderboltOutlined style={{ color: '#722ed1' }} />
            <span>{skill.name}</span>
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
          <Space>
            {canEdit && (
              <Button
                icon={<ReloadOutlined />}
                loading={provisioning}
                onClick={() => void handleProvision()}
              >
                重新装配工具环境
              </Button>
            )}
            <Button
              onClick={async () => {
                await navigator.clipboard.writeText(
                  activeFileContent || skill.promptContent,
                );
                message.success('已复制当前文件内容');
              }}
            >
              复制内容
            </Button>
            <Button
              type="primary"
              onClick={() =>
                window.open(
                  buildAuthedDownloadUrl(
                    `/api/datacenter/skills/${skill.id}/download`,
                  ),
                  '_blank',
                )
              }
            >
              下载完整 .zip 包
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
                  <Row gutter={12}>
                    {skill.files?.length > 0 && (
                      <Col span={7}>
                        <ProCard
                          title="文件目录"
                          variant="outlined"
                          size="small"
                        >
                          <Menu
                            mode="inline"
                            selectedKeys={[activeFilePath]}
                            onClick={({ key }) => void handleSelectFile(key)}
                            items={skill.files.map((f) => ({
                              key: f.path,
                              label: `${f.path} (${formatBytes(f.size)})`,
                            }))}
                          />
                        </ProCard>
                      </Col>
                    )}
                    <Col span={skill.files?.length > 0 ? 17 : 24}>
                      <ProCard
                        title={activeFilePath || 'SKILL.md'}
                        variant="outlined"
                        size="small"
                        loading={loadingFile}
                      >
                        <Paragraph
                          style={{
                            whiteSpace: 'pre-wrap',
                            fontFamily: 'monospace',
                            fontSize: 12.5,
                            marginBottom: 0,
                          }}
                        >
                          {activeFileContent}
                        </Paragraph>
                      </ProCard>
                    </Col>
                  </Row>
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
                          background: '#0f172a',
                          color: '#e2e8f0',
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
