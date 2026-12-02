import {
  RobotOutlined,
  SendOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import { ProCard } from '@ant-design/pro-components';
import {
  Alert,
  Badge,
  Button,
  Drawer,
  Empty,
  Flex,
  Input,
  Select,
  Space,
  Tag,
  Typography,
} from 'antd';
import React, { useEffect, useState } from 'react';
import { aiCenterApi } from '@/services/manage/aiCenter';
import type {
  AgentRunResponse,
  AiProjectConfigSummary,
  AiRuntimeInfo,
  CenterSkill,
} from '@/services/manage/types';
import { AiCapabilityTags } from '../components/useAiCenterScope';

const { Paragraph, Text } = Typography;

interface AgentTestDrawerProps {
  open: boolean;
  initialSkillId?: number;
  skills: CenterSkill[];
  projectSelectOptions: { value: string; label: string }[];
  projectConfigMap: Record<string, AiProjectConfigSummary>;
  runtimeInfo?: AiRuntimeInfo;
  onClose: () => void;
}

export const AgentTestDrawer: React.FC<AgentTestDrawerProps> = ({
  open,
  initialSkillId = 0,
  skills,
  projectSelectOptions,
  projectConfigMap,
  runtimeInfo,
  onClose,
}) => {
  const [projectKey, setProjectKey] = useState<string>(
    projectSelectOptions[0]?.value || '',
  );
  const [skillId, setSkillId] = useState<number>(initialSkillId);
  const [prompt, setPrompt] = useState('');
  const [running, setRunning] = useState(false);
  const [result, setResult] = useState<AgentRunResponse | null>(null);

  useEffect(() => {
    if (open) {
      const targetId = initialSkillId || 0;
      setSkillId(targetId);
      const targetSkill = skills.find((s) => s.id === targetId);
      if (
        targetSkill?.scopeType === 'project' &&
        targetSkill.projectKeys?.[0] &&
        projectSelectOptions.some(
          (opt) => opt.value === targetSkill.projectKeys[0],
        )
      ) {
        setProjectKey(targetSkill.projectKeys[0]);
      } else if (!projectKey && projectSelectOptions.length > 0) {
        setProjectKey(projectSelectOptions[0].value);
      }
    }
  }, [open, initialSkillId, skills, projectKey, projectSelectOptions]);

  const handleRun = async () => {
    if (!prompt.trim()) return;
    setRunning(true);
    try {
      const res = await aiCenterApi.runInternalAgent({
        prompt: prompt.trim(),
        projectKey,
        skillId: skillId || undefined,
      });
      setResult(res);
    } finally {
      setRunning(false);
    }
  };

  return (
    <Drawer
      title={
        <Space>
          <RobotOutlined style={{ color: 'var(--ant-blue-7)' }} />
          <span>内部小 Agent 自动调用与知识库联动测试台</span>
          {runtimeInfo?.llmConfigured ? (
            <Tag color="success">大模型网关已就绪 · {runtimeInfo.llmModel}</Tag>
          ) : (
            <Tag color="processing">自动意图路由预检模式</Tag>
          )}
        </Space>
      }
      open={open}
      onClose={onClose}
      size={780}
      destroyOnHidden
    >
      <Flex vertical gap={14}>
        {!runtimeInfo?.llmConfigured && (
          <Alert
            type="info"
            showIcon
            title="当前「API → 外部模型接入」尚未启用可用的多模态站点，测试台将自动验证 Skill 意图路由匹配、AI 知识库全文检索联动与工具环境状态；配置站点后将自动开启大模型多轮推理。"
          />
        )}

        <Flex gap={10} wrap>
          <Select
            style={{ width: 220 }}
            value={projectKey || undefined}
            onChange={(v) => {
              setProjectKey(v);
              if (skillId > 0) {
                const cur = skills.find((s) => s.id === skillId);
                if (
                  cur &&
                  cur.scopeType === 'project' &&
                  !(cur.projectKeys || []).includes(v)
                ) {
                  setSkillId(0);
                }
              }
            }}
            options={projectSelectOptions}
            placeholder="选择已开启 AI 的业务上下文"
          />
          <Select
            style={{ flex: 1, minWidth: 240 }}
            value={skillId}
            onChange={(v) => setSkillId(v)}
            options={[
              {
                value: 0,
                label: '✨ 全自动意图路由（由 Agent 自动判断调用哪个 Skill）',
              },
              ...skills
                .filter(
                  (s) =>
                    s.scopeType === 'global' ||
                    !projectKey ||
                    (s.projectKeys || []).includes(projectKey),
                )
                .map((s) => ({
                  value: s.id,
                  label: `指定调试：${s.name} (${s.skillCode})`,
                })),
            ]}
          />
        </Flex>

        {projectKey && projectConfigMap[projectKey] && (
          <Flex align="center" gap={8} wrap>
            <Text type="secondary" style={{ fontSize: 12 }}>
              本项目已开通能力：
            </Text>
            <AiCapabilityTags
              capabilities={projectConfigMap[projectKey].aiCapabilities}
              compact
            />
          </Flex>
        )}

        <Flex gap={8}>
          <Input.TextArea
            rows={3}
            value={prompt}
            onChange={(e) => setPrompt(e.target.value)}
            placeholder="输入业务任务描述，例如：帮我按京东图文违禁词规范预审这条推广文案，并参考 AI 知识库里的 SOP"
          />
          <Button
            type="primary"
            icon={<SendOutlined />}
            loading={running}
            onClick={() => void handleRun()}
            style={{ height: 'auto', minWidth: 100 }}
          >
            执行验证
          </Button>
        </Flex>

        {!result ? (
          <ProCard variant="outlined" size="small">
            <Empty description="输入一条业务任务并点击「执行验证」，即可观测 Skill 自动路由、AI 知识库联动与 Tools 调用链" />
          </ProCard>
        ) : (
          <Flex vertical gap={12}>
            <ProCard
              size="small"
              variant="outlined"
              title="1. 自动路由命中的 Skill"
            >
              {result.activatedSkills.length ? (
                <Flex vertical gap={6}>
                  {result.activatedSkills.map((sk) => (
                    <Space key={sk.skillCode} wrap>
                      <ThunderboltOutlined
                        style={{ color: 'var(--ant-purple-7)' }}
                      />
                      <Text strong>{sk.name}</Text>
                      <Text code>{sk.skillCode}</Text>
                      <Tag color="purple">{sk.bizScope}</Tag>
                      <Tag>{sk.matchReason}</Tag>
                    </Space>
                  ))}
                </Flex>
              ) : (
                <Text type="secondary">本次未命中启用的自动调用 Skill</Text>
              )}
            </ProCard>

            <ProCard
              size="small"
              variant="outlined"
              title={`2. 联动检索的 AI 知识库 (${result.referencedMaterials.length})`}
            >
              {result.referencedMaterials.length ? (
                <Flex vertical gap={8}>
                  {result.referencedMaterials.map((m) => (
                    <div
                      key={m.id}
                      style={{
                        padding: '8px 10px',
                        borderRadius: 6,
                        background: 'var(--ant-color-fill-tertiary)',
                        border: '1px solid var(--ant-color-border-secondary)',
                      }}
                    >
                      <Space wrap>
                        <Text code>{m.assetCode}</Text>
                        <Text strong>{m.title}</Text>
                        <Tag
                          color={m.matchedBy === 'linked' ? 'purple' : 'blue'}
                        >
                          {m.matchedBy === 'linked'
                            ? 'Skill 显式绑定'
                            : '全文检索命中'}
                        </Tag>
                        <Tag>{m.bizScope}</Tag>
                      </Space>
                      {m.snippet && (
                        <Paragraph
                          type="secondary"
                          style={{
                            fontSize: 12,
                            marginTop: 4,
                            marginBottom: 0,
                          }}
                        >
                          {m.snippet}
                        </Paragraph>
                      )}
                    </div>
                  ))}
                </Flex>
              ) : (
                <Text type="secondary">未检索到匹配的 AI 知识库文档</Text>
              )}
            </ProCard>

            <ProCard
              size="small"
              variant="outlined"
              title={`3. Tools 执行轨迹 (${result.toolCalls.length})`}
            >
              <Flex vertical gap={6}>
                {result.toolCalls.map((tc) => (
                  <div
                    key={`${tc.tool}-${tc.input}-${tc.elapsedMs}-${tc.output.slice(0, 24)}`}
                    style={{ fontSize: 12.5 }}
                  >
                    <Space>
                      <Badge status={tc.success ? 'success' : 'error'} />
                      <Text code>{tc.tool}</Text>
                      <Text type="secondary">输入: {tc.input || '-'}</Text>
                      <Tag>{tc.elapsedMs} ms</Tag>
                    </Space>
                    <div
                      style={{
                        paddingLeft: 18,
                        color: 'var(--ant-color-text-secondary)',
                      }}
                    >
                      {tc.output}
                    </div>
                  </div>
                ))}
              </Flex>
            </ProCard>

            <ProCard size="small" variant="outlined" title="4. Agent 输出结果">
              <Paragraph style={{ whiteSpace: 'pre-wrap', marginBottom: 0 }}>
                {result.answer}
              </Paragraph>
            </ProCard>
          </Flex>
        )}
      </Flex>
    </Drawer>
  );
};
