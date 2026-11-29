import { FileTextOutlined } from '@ant-design/icons';
import { Descriptions, Drawer, Flex, Tabs, Tag, Typography } from 'antd';
import React from 'react';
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
  const fileTabs = [
    {
      key: 'SKILL.md',
      label: (
        <span>
          <FileTextOutlined style={{ marginRight: 6 }} />
          SKILL.md（主指令）
        </span>
      ),
      children: (
        <pre
          style={{
            margin: 0,
            padding: 14,
            borderRadius: 8,
            background: 'var(--ant-color-fill-tertiary)',
            color: 'var(--ant-color-text)',
            fontSize: 12.5,
            lineHeight: 1.65,
            whiteSpace: 'pre-wrap',
            wordBreak: 'break-word',
            maxHeight: 520,
            overflow: 'auto',
          }}
        >
          {skill?.prompt || '（暂无指令内容）'}
        </pre>
      ),
    },
    ...(skill?.files || []).map((f) => ({
      key: f.path,
      label: f.path,
      children: (
        <pre
          style={{
            margin: 0,
            padding: 14,
            borderRadius: 8,
            background: 'var(--ant-color-fill-tertiary)',
            border: '1px solid var(--ant-color-border-secondary)',
            color: 'var(--ant-color-text)',
            fontSize: 12,
            lineHeight: 1.6,
            whiteSpace: 'pre-wrap',
            wordBreak: 'break-word',
            maxHeight: 520,
            overflow: 'auto',
          }}
        >
          {f.content}
        </pre>
      ),
    })),
  ];

  return (
    <Drawer
      open={Boolean(skill)}
      title={
        skill
          ? `内置技能详情：${skill.displayName || skill.name}`
          : '内置技能详情'
      }
      size={720}
      destroyOnHidden
      onClose={onClose}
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

          <Tabs size="small" items={fileTabs} />
        </Flex>
      )}
    </Drawer>
  );
};
