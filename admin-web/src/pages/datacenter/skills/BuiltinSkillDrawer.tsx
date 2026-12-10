import {
  CloseOutlined,
  DownloadOutlined,
  FileMarkdownOutlined,
} from '@ant-design/icons';
import { App, Button, Drawer, Flex, Space, Tag, Typography } from 'antd';
import React, { useEffect, useMemo, useState } from 'react';
import {
  type DocViewMode,
  downloadTextAsFile,
} from '@/components/MarkdownDocViewer';
import { buildAuthedDownloadUrl } from '@/services/manage/transport';
import type { BuiltinPlatformSkill } from '@/services/manage/types';
import {
  type SkillExplorerFileItem,
  SkillFileExplorer,
} from './SkillFileExplorer';

const { Text } = Typography;

interface BuiltinSkillDrawerProps {
  skill: BuiltinPlatformSkill | null;
  onClose: () => void;
}

export const BuiltinSkillDrawer: React.FC<BuiltinSkillDrawerProps> = ({
  skill,
  onClose,
}) => {
  const { message } = App.useApp();
  const [activeKey, setActiveKey] = useState<string>('SKILL.md');
  const [viewMode, setViewMode] = useState<DocViewMode>('preview');

  useEffect(() => {
    setActiveKey('SKILL.md');
  }, [skill?.id]);

  const fileList = useMemo(() => {
    if (!skill) return [];
    const list: Array<{
      path: string;
      content: string;
      size: number;
    }> = [
      {
        path: 'SKILL.md',
        content: skill.prompt || '',
        size: new Blob([skill.prompt || '']).size,
      },
      ...(skill.files || []).map((f) => ({
        path: f.path,
        content: f.content || '',
        size: new Blob([f.content || '']).size,
      })),
    ];
    return list;
  }, [skill]);

  const explorerFiles = useMemo<SkillExplorerFileItem[]>(
    () => fileList.map((item) => ({ path: item.path, size: item.size })),
    [fileList],
  );

  const activeFile =
    fileList.find((item) => item.path === activeKey) || fileList[0];

  const handleCopy = async () => {
    const text = activeFile?.content || '';
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      message.success(`已复制 ${activeFile.path} 全文到剪贴板`);
    } catch {
      message.warning('剪贴板受限，请手动选择复制');
    }
  };

  const handleDownload = () => {
    if (!activeFile?.content) return;
    const baseName = activeFile.path.split('/').pop() || 'SKILL.md';
    downloadTextAsFile(activeFile.content, baseName);
    message.success(`已下载 ${baseName}`);
  };

  return (
    <Drawer
      open={Boolean(skill)}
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
                {skill.displayName || skill.name}
              </span>
              {skill.version ? (
                <Tag color="geekblue" style={{ margin: 0, flexShrink: 0 }}>
                  v{String(skill.version).replace(/^v/i, '')}
                </Tag>
              ) : null}
            </Flex>
            <Flex align="center" gap={8} wrap style={{ paddingLeft: 38 }}>
              <Tag color="blue" style={{ margin: 0 }}>
                {skill.category || '内置技能'}
              </Tag>
              <Tag
                color={skill.enabled ? 'success' : 'default'}
                style={{ margin: 0 }}
              >
                {skill.enabled ? '已开放使用' : '已停用'}
              </Tag>
              <Text
                type="secondary"
                style={{
                  fontSize: 12,
                  fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace',
                }}
              >
                {skill.id}
              </Text>
            </Flex>
          </Flex>
        ) : (
          '内置技能详情'
        )
      }
      closable={false}
      size={1000}
      destroyOnHidden
      onClose={onClose}
      styles={{
        header: { padding: '14px 20px' },
        body: {
          padding: '12px 20px 20px',
          display: 'flex',
          flexDirection: 'column',
          overflow: 'hidden',
        },
      }}
      extra={
        skill && (
          <Space size={8}>
            <Button
              type="primary"
              icon={<DownloadOutlined />}
              onClick={() =>
                window.open(
                  buildAuthedDownloadUrl(
                    `/api/datacenter/builtin-skills/${encodeURIComponent(skill.id)}/download`,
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
        <Flex vertical gap={10} style={{ flex: 1, minHeight: 0 }}>
          <Flex
            align="center"
            justify="space-between"
            wrap
            gap={8}
            style={{
              padding: '8px 12px',
              borderRadius: 8,
              background: 'var(--ant-color-fill-tertiary)',
              flexShrink: 0,
            }}
          >
            <Space size={[6, 6]} wrap>
              <Text strong style={{ fontSize: 12.5 }}>
                声明的宿主 Tools 清单：
              </Text>
              {skill.tools?.length ? (
                skill.tools.map((tool) => (
                  <Tag key={tool} color="geekblue" style={{ margin: 0 }}>
                    {tool}
                  </Tag>
                ))
              ) : (
                <Tag style={{ margin: 0 }}>免外部 Tool（纯模板指令）</Tag>
              )}
            </Space>
            <Text type="secondary" style={{ fontSize: 12 }}>
              下载技能包自动附带 TOOLS_CHECKLIST.md 与 TOOLS_MANIFEST.json
            </Text>
          </Flex>
          <div style={{ flex: 1, minHeight: 0, display: 'flex' }}>
            <SkillFileExplorer
              files={explorerFiles}
              activePath={activeFile?.path || 'SKILL.md'}
              onSelectPath={setActiveKey}
              content={activeFile?.content}
              viewMode={viewMode}
              onViewModeChange={setViewMode}
              onCopy={() => void handleCopy()}
              onDownload={handleDownload}
              emptyText="（暂无指令内容）"
            />
          </div>
        </Flex>
      )}
    </Drawer>
  );
};
