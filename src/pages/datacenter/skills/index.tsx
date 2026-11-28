import {
  DatabaseOutlined,
  PlusOutlined,
  RobotOutlined,
  SearchOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import { PageContainer } from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  App,
  Badge,
  Button,
  Card,
  Empty,
  Flex,
  Input,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import React, { useMemo, useState } from 'react';
import { novelApi } from '@/services/novel/api';
import type { AiCapabilityKey, CenterSkill } from '@/services/novel/types';
import {
  AI_CAPABILITY_OPTIONS,
  AiCapabilityTags,
  AiScopeSelect,
  AiScopeTagGroup,
  useAiCenterScope,
} from '../components/useAiCenterScope';
import { AgentTestDrawer } from './AgentTestDrawer';
import { SkillDetailDrawer } from './SkillDetailDrawer';
import { SkillFormDrawer } from './SkillFormDrawer';

const { Text } = Typography;

const ENV_STATUS_MAP: Record<
  string,
  { status: 'success' | 'processing' | 'error' | 'default'; text: string }
> = {
  ready: { status: 'success', text: '环境就绪' },
  installing: { status: 'processing', text: '自动安装中...' },
  failed: { status: 'error', text: '装配异常' },
  none: { status: 'default', text: '免外部依赖' },
};

const AiCenterSkillsPage: React.FC = () => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();

  const [capabilityFilter, setCapabilityFilter] = useState<
    AiCapabilityKey | 'all'
  >('all');
  const [keyword, setKeyword] = useState('');

  const [drawerOpen, setDrawerOpen] = useState(false);
  const [editing, setEditing] = useState<CenterSkill | null>(null);
  const [detailSkill, setDetailSkill] = useState<CenterSkill | null>(null);
  const [agentOpen, setAgentOpen] = useState(false);
  const [agentSkillId, setAgentSkillId] = useState<number>(0);

  const { data: skills = [], isLoading } = useQuery({
    queryKey: ['datacenter-skills'],
    queryFn: () => novelApi.listSkills(),
    refetchInterval: (query) => {
      const list = query.state.data || [];
      return list.some((s) => s.envStatus === 'installing') ? 3000 : false;
    },
  });

  const { data: materials = [] } = useQuery({
    queryKey: ['datacenter-materials'],
    queryFn: () => novelApi.listMaterials(),
  });

  const { data: runtimeInfo } = useQuery({
    queryKey: ['datacenter-runtime-info'],
    queryFn: () => novelApi.getAiRuntimeInfo(),
  });

  const {
    isPlatformAdmin,
    canManageGlobal,
    authorizedProjectKeys,
    enabledProjectKeys,
    projectSelectOptions,
    projectConfigMap,
    allowedDepts,
    scopeValue,
    setScopeValue,
    matchesScopeFilter,
    canEditRecord,
  } = useAiCenterScope();

  const materialNameMap = useMemo(() => {
    const m = new Map<number, string>();
    for (const item of materials) {
      m.set(item.id, item.title);
    }
    return m;
  }, [materials]);

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['datacenter-skills'] }),
      queryClient.invalidateQueries({ queryKey: ['datacenter-materials'] }),
      queryClient.invalidateQueries({ queryKey: ['datacenter-ai-projects'] }),
      queryClient.invalidateQueries({ queryKey: ['novel-dashboard-stats'] }),
    ]);
  };

  const filteredSkills = useMemo(() => {
    const q = keyword.trim().toLowerCase();
    return skills.filter((s) => {
      if (!matchesScopeFilter(s)) return false;
      if (
        capabilityFilter !== 'all' &&
        !(s.capabilities || []).includes(capabilityFilter)
      ) {
        return false;
      }
      if (!q) return true;
      return (
        s.name.toLowerCase().includes(q) ||
        s.skillCode.toLowerCase().includes(q) ||
        s.triggerDesc.toLowerCase().includes(q) ||
        s.description.toLowerCase().includes(q)
      );
    });
  }, [skills, matchesScopeFilter, capabilityFilter, keyword]);

  const columns: ColumnsType<CenterSkill> = [
    {
      title: 'Skill 名称',
      dataIndex: 'name',
      width: 210,
      render: (_, r) => (
        <div>
          <Space size={6}>
            <a style={{ fontWeight: 600 }} onClick={() => setDetailSkill(r)}>
              <ThunderboltOutlined
                style={{ marginRight: 4, color: '#722ed1' }}
              />
              {r.name}
            </a>
            {r.autoInvoke && (
              <Tag color="purple" style={{ margin: 0, fontSize: 11 }}>
                自动
              </Tag>
            )}
          </Space>
          <div>
            <Text code style={{ fontSize: 11 }}>
              {r.skillCode}
            </Text>
            <Text type="secondary" style={{ fontSize: 11, marginLeft: 6 }}>
              {r.version}
            </Text>
          </div>
        </div>
      ),
    },
    {
      title: '归属范围',
      dataIndex: 'scopeType',
      width: 130,
      render: (_, r) => (
        <AiScopeTagGroup scopeType={r.scopeType} projectKeys={r.projectKeys} />
      ),
    },
    {
      title: 'AI 能力',
      dataIndex: 'capabilities',
      width: 175,
      render: (_, r) => (
        <AiCapabilityTags capabilities={r.capabilities} compact />
      ),
    },
    {
      title: '触发条件与职责',
      dataIndex: 'triggerDesc',
      ellipsis: true,
      render: (_, r) => {
        const text = r.triggerDesc || r.description || '-';
        return (
          <Tooltip title={text}>
            <Text
              ellipsis
              style={{ maxWidth: '100%', display: 'inline-block' }}
            >
              {text}
            </Text>
          </Tooltip>
        );
      },
    },
    {
      title: '联动资产 & 环境',
      key: 'envStatus',
      width: 155,
      render: (_, r) => {
        const meta = ENV_STATUS_MAP[r.envStatus] || ENV_STATUS_MAP.none;
        const ids = r.linkedMaterialIds || [];
        const linkedNames = ids
          .map((mid) => materialNameMap.get(mid) || `#${mid}`)
          .join('、');
        return (
          <Flex vertical gap={4}>
            <a onClick={() => setDetailSkill(r)}>
              <Badge status={meta.status} text={meta.text} />
            </a>
            {ids.length > 0 ? (
              <Tooltip title={`联动资产：${linkedNames}`}>
                <Tag
                  icon={<DatabaseOutlined />}
                  color="cyan"
                  style={{ margin: 0, width: 'fit-content', fontSize: 11 }}
                >
                  绑 {ids.length} 份
                </Tag>
              </Tooltip>
            ) : (
              <Text type="secondary" style={{ fontSize: 11.5 }}>
                动态检索
              </Text>
            )}
          </Flex>
        );
      },
    },
    {
      title: '状态',
      dataIndex: 'enabled',
      width: 88,
      align: 'center',
      filters: [
        { text: '启用中', value: true },
        { text: '已停用', value: false },
      ],
      onFilter: (value, record) => record.enabled === value,
      render: (_, r) => (
        <Switch
          checked={r.enabled}
          disabled={!canEditRecord(r)}
          checkedChildren="启用"
          unCheckedChildren="停用"
          onChange={async (checked) => {
            await novelApi.saveSkill({ ...r, enabled: checked });
            message.success(checked ? '已启用' : '已停用');
            await refreshAll();
          }}
        />
      ),
    },
    {
      title: '操作',
      key: 'option',
      width: 165,
      align: 'center',
      render: (_, record) => {
        const editable = canEditRecord(record);
        return (
          <Space size={10}>
            <a onClick={() => setDetailSkill(record)}>详情</a>
            <a
              onClick={() => {
                setAgentSkillId(record.id);
                setAgentOpen(true);
              }}
            >
              测试
            </a>
            {editable && (
              <>
                <a
                  onClick={() => {
                    setEditing(record);
                    setDrawerOpen(true);
                  }}
                >
                  编辑
                </a>
                <Popconfirm
                  title={`确认删除技能「${record.name}」及其服务器隔离环境？`}
                  onConfirm={async () => {
                    await novelApi.deleteSkill(record.id);
                    message.success('已删除');
                    await refreshAll();
                  }}
                >
                  <a style={{ color: '#ff4d4f' }}>删除</a>
                </Popconfirm>
              </>
            )}
          </Space>
        );
      },
    },
  ];

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      <Card
        size="small"
        variant="outlined"
        style={{ borderRadius: 12 }}
        styles={{ body: { padding: '14px 18px' } }}
      >
        <Flex
          justify="space-between"
          align="center"
          wrap
          gap={10}
          style={{ marginBottom: 14 }}
        >
          <Space wrap size={8}>
            <AiScopeSelect
              isPlatformAdmin={isPlatformAdmin}
              allowedDepts={allowedDepts}
              authorizedProjectKeys={authorizedProjectKeys}
              projectConfigMap={projectConfigMap}
              value={scopeValue}
              onChange={setScopeValue}
            />

            <Select
              style={{ width: 148 }}
              popupMatchSelectWidth={false}
              value={capabilityFilter}
              onChange={(v) => setCapabilityFilter(v)}
              options={[
                { label: '全部 AI 能力', value: 'all' },
                ...AI_CAPABILITY_OPTIONS.map((c) => ({
                  value: c.value,
                  label: (
                    <Space size={6}>
                      {c.icon}
                      <span>{c.label}</span>
                    </Space>
                  ),
                })),
              ]}
            />

            <Input
              style={{ width: 210 }}
              allowClear
              prefix={<SearchOutlined style={{ color: '#94a3b8' }} />}
              placeholder="搜索 Skill 名称 / 编码"
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
            />
          </Space>

          <Space wrap size={10}>
            <Text type="secondary" style={{ fontSize: 12.5 }}>
              共 <b>{filteredSkills.length}</b> 个 Skill
            </Text>

            <Button
              icon={<RobotOutlined />}
              onClick={() => {
                setAgentSkillId(0);
                setAgentOpen(true);
              }}
            >
              Agent 测试台
            </Button>

            <Button
              type="primary"
              icon={<PlusOutlined />}
              onClick={() => {
                setEditing(null);
                setDrawerOpen(true);
              }}
            >
              新建 Skill
            </Button>
          </Space>
        </Flex>

        <Table<CenterSkill>
          bordered
          size="middle"
          rowKey="id"
          loading={isLoading}
          dataSource={filteredSkills}
          pagination={filteredSkills.length > 10 ? { pageSize: 10 } : false}
          scroll={filteredSkills.length > 0 ? { x: 1020 } : undefined}
          locale={{
            emptyText: (
              <Empty description="当前筛选范围下暂无 Skill，点击右上角「新建 Skill」即可创建" />
            ),
          }}
          columns={columns}
        />
      </Card>

      <SkillFormDrawer
        open={drawerOpen}
        editing={editing}
        canManageGlobal={canManageGlobal}
        enabledProjectKeys={enabledProjectKeys}
        projectConfigMap={projectConfigMap}
        materials={materials}
        onOpenChange={setDrawerOpen}
        onSaved={refreshAll}
      />

      <SkillDetailDrawer
        skill={detailSkill}
        materials={materials}
        canEdit={detailSkill ? canEditRecord(detailSkill) : false}
        onClose={() => setDetailSkill(null)}
        onProvisioned={(updated) => {
          setDetailSkill(updated);
          void refreshAll();
        }}
      />

      <AgentTestDrawer
        open={agentOpen}
        initialSkillId={agentSkillId}
        skills={skills}
        projectSelectOptions={projectSelectOptions}
        projectConfigMap={projectConfigMap}
        runtimeInfo={runtimeInfo}
        onClose={() => setAgentOpen(false)}
      />
    </PageContainer>
  );
};

export default AiCenterSkillsPage;
