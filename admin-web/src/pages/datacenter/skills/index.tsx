import {
  AppstoreOutlined,
  DatabaseOutlined,
  PlusOutlined,
  RobotOutlined,
  SearchOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import { PageContainer } from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Badge,
  Button,
  Card,
  Empty,
  Flex,
  Input,
  Popconfirm,
  Segmented,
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
import { aiCenterApi } from '@/services/manage/aiCenter';
import type {
  AiCapabilityKey,
  BuiltinPlatformSkill,
  CenterSkill,
} from '@/services/manage/types';
import {
  AI_CAPABILITY_OPTIONS,
  AiCapabilityTags,
  AiScopeSelect,
  AiScopeTagGroup,
  useAiCenterScope,
} from '../components/useAiCenterScope';
import { AgentTestDrawer } from './AgentTestDrawer';
import { BuiltinSkillDrawer } from './BuiltinSkillDrawer';
import { SkillDetailDrawer } from './SkillDetailDrawer';
import { SkillFormDrawer } from './SkillFormDrawer';

const { Text } = Typography;

type SkillSourceFilter = 'all' | 'custom' | 'builtin';

type UnifiedSkillRow =
  | { rowKey: string; rowKind: 'custom'; raw: CenterSkill }
  | { rowKey: string; rowKind: 'builtin'; raw: BuiltinPlatformSkill };

const ENV_STATUS_MAP: Record<
  string,
  { status: 'success' | 'processing' | 'error' | 'default'; text: string }
> = {
  ready: { status: 'success', text: '环境就绪' },
  installing: { status: 'processing', text: '自动安装中...' },
  failed: { status: 'error', text: '装配异常' },
  none: { status: 'default', text: '免外部依赖' },
};

function matchesBuiltinCapability(
  builtin: BuiltinPlatformSkill,
  filter: AiCapabilityKey | 'all',
): boolean {
  if (filter === 'all') return true;
  if (filter === 'image') return (builtin.genres || []).includes('图片');
  if (filter === 'video') return (builtin.genres || []).includes('视频');
  if (filter === 'skill_agent') return true;
  if (filter === 'multimodal') return builtin.kind === 'creation';
  return false;
}

const AiCenterSkillsPage: React.FC = () => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();

  const [sourceFilter, setSourceFilter] = useState<SkillSourceFilter>('all');
  const [capabilityFilter, setCapabilityFilter] = useState<
    AiCapabilityKey | 'all'
  >('all');
  const [keyword, setKeyword] = useState('');

  const [drawerOpen, setDrawerOpen] = useState(false);
  const [editing, setEditing] = useState<CenterSkill | null>(null);
  const [detailSkill, setDetailSkill] = useState<CenterSkill | null>(null);
  const [builtinDetail, setBuiltinDetail] =
    useState<BuiltinPlatformSkill | null>(null);
  const [togglingBuiltinId, setTogglingBuiltinId] = useState<string | null>(
    null,
  );
  const [agentOpen, setAgentOpen] = useState(false);
  const [agentSkillId, setAgentSkillId] = useState<number>(0);

  const { data: skills = [], isLoading: loadingCustom } = useQuery({
    queryKey: ['datacenter-skills'],
    queryFn: () => aiCenterApi.listSkills(),
    refetchOnMount: 'always',
    refetchOnWindowFocus: true,
    refetchInterval: (query) => {
      const list = query.state.data || [];
      return list.some((s) => s.envStatus === 'installing') ? 3000 : false;
    },
  });

  const { data: builtinSkills = [], isLoading: loadingBuiltin } = useQuery({
    queryKey: ['datacenter-builtin-skills'],
    queryFn: () => aiCenterApi.listBuiltinSkills(),
    refetchOnMount: 'always',
    refetchOnWindowFocus: true,
  });

  const { data: materials = [] } = useQuery({
    queryKey: ['datacenter-materials'],
    queryFn: () => aiCenterApi.listMaterials(),
    refetchOnMount: 'always',
    refetchOnWindowFocus: true,
  });

  const { data: runtimeInfo } = useQuery({
    queryKey: ['datacenter-runtime-info'],
    queryFn: () => aiCenterApi.getAiRuntimeInfo(),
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
      queryClient.invalidateQueries({
        queryKey: ['datacenter-builtin-skills'],
      }),
      queryClient.invalidateQueries({ queryKey: ['datacenter-materials'] }),
      queryClient.invalidateQueries({ queryKey: ['datacenter-ai-projects'] }),
      queryClient.invalidateQueries({ queryKey: ['novel-dashboard-stats'] }),
    ]);
  };

  const filteredCustomSkills = useMemo(() => {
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

  const filteredBuiltinSkills = useMemo(() => {
    if (scopeValue !== 'all' && scopeValue !== 'global') {
      return [];
    }
    const q = keyword.trim().toLowerCase();
    return builtinSkills.filter((b) => {
      if (!matchesBuiltinCapability(b, capabilityFilter)) return false;
      if (!q) return true;
      return (
        (b.displayName || '').toLowerCase().includes(q) ||
        b.name.toLowerCase().includes(q) ||
        b.id.toLowerCase().includes(q) ||
        b.category.toLowerCase().includes(q) ||
        b.description.toLowerCase().includes(q)
      );
    });
  }, [builtinSkills, scopeValue, capabilityFilter, keyword]);

  const unifiedRows = useMemo<UnifiedSkillRow[]>(() => {
    const rows: UnifiedSkillRow[] = [];
    if (sourceFilter !== 'builtin') {
      for (const item of filteredCustomSkills) {
        rows.push({
          rowKey: `custom-${item.id}`,
          rowKind: 'custom',
          raw: item,
        });
      }
    }
    if (sourceFilter !== 'custom') {
      for (const item of filteredBuiltinSkills) {
        rows.push({
          rowKey: `builtin-${item.id}`,
          rowKind: 'builtin',
          raw: item,
        });
      }
    }
    return rows;
  }, [sourceFilter, filteredCustomSkills, filteredBuiltinSkills]);

  const columns: ColumnsType<UnifiedSkillRow> = [
    {
      title: '技能名称',
      key: 'name',
      width: 240,
      render: (_, row) => {
        if (row.rowKind === 'builtin') {
          const b = row.raw;
          return (
            <div>
              <Space size={6} wrap>
                <a
                  style={{ fontWeight: 600 }}
                  onClick={() => setBuiltinDetail(b)}
                >
                  <AppstoreOutlined
                    style={{ marginRight: 4, color: 'var(--ant-cyan-8)' }}
                  />
                  {b.displayName || b.name}
                </a>
                <Tag
                  color={b.kind === 'creation' ? 'purple' : 'blue'}
                  style={{ margin: 0, fontSize: 11 }}
                >
                  {b.kind === 'creation'
                    ? '系统 · 创作模板'
                    : '系统 · 模型引擎'}
                </Tag>
              </Space>
              <div style={{ marginTop: 2 }}>
                <Text code style={{ fontSize: 11 }}>
                  {b.id}
                </Text>
                {b.version && (
                  <Text
                    type="secondary"
                    style={{ fontSize: 11, marginLeft: 6 }}
                  >
                    v{b.version.replace(/^v/i, '')}
                  </Text>
                )}
              </div>
            </div>
          );
        }
        const r = row.raw;
        return (
          <div>
            <Space size={6} wrap>
              <a style={{ fontWeight: 600 }} onClick={() => setDetailSkill(r)}>
                <ThunderboltOutlined
                  style={{ marginRight: 4, color: 'var(--ant-purple-7)' }}
                />
                {r.name}
              </a>
              <Tag color="gold" style={{ margin: 0, fontSize: 11 }}>
                平台主控
              </Tag>
              {r.autoInvoke && (
                <Tag color="purple" style={{ margin: 0, fontSize: 11 }}>
                  自动
                </Tag>
              )}
            </Space>
            <div style={{ marginTop: 2 }}>
              <Text code style={{ fontSize: 11 }}>
                {r.skillCode}
              </Text>
              <Text type="secondary" style={{ fontSize: 11, marginLeft: 6 }}>
                {r.version}
              </Text>
            </div>
          </div>
        );
      },
    },
    {
      title: '适用范围',
      key: 'scopeType',
      width: 170,
      render: (_, row) => {
        if (row.rowKind === 'builtin') {
          return (
            <Space size={4} wrap>
              <Tag color="green" style={{ margin: 0 }}>
                全局（含 C 端）
              </Tag>
              {row.raw.category && (
                <Tag style={{ margin: 0 }}>{row.raw.category}</Tag>
              )}
            </Space>
          );
        }
        return (
          <Space size={4} wrap>
            <AiScopeTagGroup
              scopeType={row.raw.scopeType}
              projectKeys={row.raw.projectKeys}
            />
            {row.raw.scopeType === 'global' ? (
              <Tag color="green" style={{ margin: 0, fontSize: 11 }}>
                C端可调用
              </Tag>
            ) : (
              <Tag color="volcano" style={{ margin: 0, fontSize: 11 }}>
                仅限该项目 · 禁C端
              </Tag>
            )}
          </Space>
        );
      },
    },
    {
      title: '能力类型',
      key: 'capabilities',
      width: 175,
      render: (_, row) => {
        if (row.rowKind === 'builtin') {
          const genres = row.raw.genres?.length ? row.raw.genres : ['多模态'];
          return (
            <Space size={4} wrap>
              {genres.map((g) => (
                <Tag key={g} color="geekblue" style={{ margin: 0 }}>
                  {g}
                </Tag>
              ))}
            </Space>
          );
        }
        return <AiCapabilityTags capabilities={row.raw.capabilities} compact />;
      },
    },
    {
      title: '技能说明',
      key: 'triggerDesc',
      ellipsis: true,
      render: (_, row) => {
        const text =
          row.rowKind === 'builtin'
            ? row.raw.description
            : row.raw.triggerDesc || row.raw.description || '-';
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
      title: '运行环境与资料',
      key: 'envStatus',
      width: 155,
      render: (_, row) => {
        if (row.rowKind === 'builtin') {
          const count = row.raw.files?.length || 0;
          return (
            <Flex vertical gap={4}>
              <Badge status="success" text="环境就绪" />
              <Text type="secondary" style={{ fontSize: 11.5 }}>
                {count > 0 ? `${count} 份参考文档` : '仅含主指令'}
              </Text>
            </Flex>
          );
        }
        const r = row.raw;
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
      title: '启用状态',
      key: 'enabled',
      width: 96,
      align: 'center',
      render: (_, row) => {
        if (row.rowKind === 'builtin') {
          const b = row.raw;
          return (
            <Tooltip
              title={
                isPlatformAdmin
                  ? '关闭后，创作台与 C 端用户将同步隐藏该内置技能'
                  : '仅平台管理部可修改系统内置技能总开关'
              }
            >
              <Switch
                checked={b.enabled}
                disabled={!isPlatformAdmin}
                loading={togglingBuiltinId === b.id}
                checkedChildren="启用"
                unCheckedChildren="停用"
                onChange={async (checked) => {
                  setTogglingBuiltinId(b.id);
                  try {
                    await aiCenterApi.toggleBuiltinSkill(b.id, checked);
                    message.success(
                      checked
                        ? `已向创作台与 C 端开放「${b.displayName || b.name}」`
                        : `已在创作台与 C 端停用「${b.displayName || b.name}」`,
                    );
                    await refreshAll();
                  } finally {
                    setTogglingBuiltinId(null);
                  }
                }}
              />
            </Tooltip>
          );
        }
        const r = row.raw;
        return (
          <Switch
            checked={r.enabled}
            disabled={!canEditRecord(r)}
            checkedChildren="启用"
            unCheckedChildren="停用"
            onChange={async (checked) => {
              await aiCenterApi.saveSkill({ ...r, enabled: checked });
              message.success(checked ? '已启用并同步下发' : '已停用');
              await refreshAll();
            }}
          />
        );
      },
    },
    {
      title: '操作',
      key: 'option',
      width: 180,
      align: 'center',
      onCell: () => ({ style: { whiteSpace: 'nowrap' } }),
      render: (_, row) => {
        if (row.rowKind === 'builtin') {
          const b = row.raw;
          return (
            <Space size={10}>
              <Button
                type="link"
                size="small"
                autoInsertSpace={false}
                style={{ paddingInline: 0 }}
                onClick={() => setBuiltinDetail(b)}
              >
                详情
              </Button>
              <a href="/skill">打开技能库</a>
            </Space>
          );
        }
        const record = row.raw;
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
                    await aiCenterApi.deleteSkill(record.id);
                    message.success('已删除');
                    await refreshAll();
                  }}
                >
                  <a style={{ color: 'var(--ant-red-7)' }}>删除</a>
                </Popconfirm>
              </>
            )}
          </Space>
        );
      },
    },
  ];

  const isLoading = loadingCustom || loadingBuiltin;
  const totalCount = filteredCustomSkills.length + filteredBuiltinSkills.length;

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      <Card
        size="small"
        variant="outlined"
        style={{ borderRadius: 12 }}
        styles={{ body: { padding: '14px 18px' } }}
      >
        <Alert
          type="info"
          showIcon
          style={{ marginBottom: 14 }}
          title="内置技能和全局技能启用后，可在创作空间技能库与 C 端使用；项目专属技能不在创作空间展示，仅在本页总控及对应业务工作台（如京东图文）内部调用。"
        />

        <Flex
          justify="space-between"
          align="center"
          wrap
          gap={10}
          style={{ marginBottom: 14 }}
        >
          <Space wrap size={8}>
            <Segmented<SkillSourceFilter>
              value={sourceFilter}
              onChange={(v) => setSourceFilter(v)}
              options={[
                { label: `全部 (${totalCount})`, value: 'all' },
                {
                  label: `自定义 (${filteredCustomSkills.length})`,
                  value: 'custom',
                },
                {
                  label: `系统内置 (${filteredBuiltinSkills.length})`,
                  value: 'builtin',
                },
              ]}
            />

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
              prefix={<SearchOutlined style={{ color: 'var(--ant-color-text-secondary)' }} />}
              placeholder="搜索技能名称或编码"
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
            />
          </Space>

          <Space wrap size={10}>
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
              新建技能
            </Button>
          </Space>
        </Flex>

        <Table<UnifiedSkillRow>
          bordered
          size="middle"
          rowKey="rowKey"
          loading={isLoading}
          dataSource={unifiedRows}
          pagination={unifiedRows.length > 15 ? { pageSize: 15 } : false}
          scroll={unifiedRows.length > 0 ? { x: 1080 } : undefined}
          locale={{
            emptyText: (
              <Empty description="暂无符合条件的技能" />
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

      <BuiltinSkillDrawer
        skill={builtinDetail}
        onClose={() => setBuiltinDetail(null)}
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
