import {
  CopyOutlined,
  DownloadOutlined,
  FileMarkdownOutlined,
  FileTextOutlined,
} from '@ant-design/icons';
import {
  App,
  Button,
  Descriptions,
  Drawer,
  Flex,
  Select,
  Space,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import React, { useEffect, useMemo, useState } from 'react';
import {
  type DocViewMode,
  downloadTextAsFile,
  MarkdownDocViewer,
} from '@/components/MarkdownDocViewer';
import type { BuiltinPlatformSkill } from '@/services/manage/types';

const { Paragraph } = Typography;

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
    const list: Array<{
      path: string;
      label: React.ReactNode;
      content: string;
    }> = [
      {
        path: 'SKILL.md',
        label: (
          <span>
            <FileTextOutlined style={{ marginRight: 6 }} />
            SKILL.md（主指令）
          </span>
        ),
        content: skill?.prompt || '',
      },
      ...(skill?.files || []).map((f) => ({
        path: f.path,
        label: f.path,
        content: f.content || '',
      })),
    ];
    return list;
  }, [skill]);

  const activeFile =
    fileList.find((item) => item.path === activeKey) || fileList[0];

  const handleCopy = async () => {
    const text = activeFile?.content || '';
    if (!text) return;
    await navigator.clipboard.writeText(text);
    message.success(`已复制 ${activeFile.path} 全文到剪贴板`);
  };

  const handleDownload = () => {
    if (!activeFile?.content) return;
    const baseName = activeFile.path.split('/').pop() || 'SKILL.md';
    downloadTextAsFile(activeFile.content, baseName);
    message.success(`已下载 ${baseName}`);
  };

  const extLabel = (() => {
    const name = activeFile?.path || 'SKILL.md';
    const dot = name.lastIndexOf('.');
    return dot >= 0 ? name.slice(dot) : '.md';
  })();

  return (
    <Drawer
      open={Boolean(skill)}
      title={
        skill ? (
          <Space size={8} wrap>
            <FileMarkdownOutlined style={{ color: 'var(--ant-blue-7)' }} />
            <span>{skill.displayName || skill.name}</span>
            <Tag color="geekblue">{skill.category || '内置技能'}</Tag>
            {skill.version ? <Tag>{skill.version}</Tag> : null}
          </Space>
        ) : (
          '内置技能详情'
        )
      }
      size={860}
      destroyOnHidden
      onClose={onClose}
      extra={
        skill && (
          <Space size={8}>
            <Select<DocViewMode>
              value={viewMode}
              onChange={setViewMode}
              style={{ width: 108 }}
              options={[
                { label: '排版预览', value: 'preview' },
                { label: '原始源码', value: 'raw' },
              ]}
            />
            <Button
              icon={<CopyOutlined />}
              disabled={!activeFile?.content}
              onClick={() => void handleCopy()}
            >
              复制全文
            </Button>
            <Button
              type="primary"
              icon={<DownloadOutlined />}
              disabled={!activeFile?.content}
              onClick={handleDownload}
            >
              下载 {extLabel}
            </Button>
          </Space>
        )
      }
    >
      {skill && (
        <Flex vertical gap={16} style={{ width: '100%' }}>
          <Descriptions bordered size="small" column={2}>
            <Descriptions.Item label="技能标识">{skill.id}</Descriptions.Item>
            <Descriptions.Item label="版本号">
              {skill.version || '-'}
            </Descriptions.Item>
            <Descriptions.Item label="分类">
              {skill.category || '通用'}
            </Descriptions.Item>
            <Descriptions.Item label="开放状态">
              <Tag color={skill.enabled ? 'success' : 'default'}>
                {skill.enabled ? '已向创作台/C端开放' : '已在创作台/C端停用'}
              </Tag>
            </Descriptions.Item>
            <Descriptions.Item label="运行方式">
              <Tag color={skill.kind === 'creation' ? 'purple' : 'blue'}>
                {skill.kind === 'creation'
                  ? '创作卡片技能（用户直接选用）'
                  : '模型提示词引擎（Agent 自动调用）'}
              </Tag>
            </Descriptions.Item>
            <Descriptions.Item label="提供方">
              {skill.author || '贝壳'}
            </Descriptions.Item>
            <Descriptions.Item label="简介说明" span={2}>
              <Paragraph style={{ margin: 0 }}>{skill.description}</Paragraph>
            </Descriptions.Item>
          </Descriptions>

          <Tabs
            size="small"
            activeKey={activeFile?.path || 'SKILL.md'}
            onChange={setActiveKey}
            items={fileList.map((item) => ({
              key: item.path,
              label: item.label,
            }))}
          />

          <MarkdownDocViewer
            content={activeFile?.content}
            filePath={activeFile?.path || 'SKILL.md'}
            viewMode={viewMode}
            emptyText="（暂无指令内容）"
          />
        </Flex>
      )}
    </Drawer>
  );
};
