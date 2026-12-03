import { SearchOutlined } from '@ant-design/icons';
import { PageContainer } from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history, useAccess, useSearchParams } from '@umijs/max';
import {
  App,
  Card,
  Empty,
  Flex,
  Input,
  Popconfirm,
  Select,
  Space,
  Table,
  Tag,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import dayjs from 'dayjs';
import React, { useMemo, useState } from 'react';
import { governanceApi } from '@/services/manage/governance';
import { downloadWithAuth } from '@/services/manage/transport';
import type {
  GovernanceRuleProjectSummary,
  ImportTemplateInfo,
} from '@/services/manage/types';
import {
  BIZ_SCOPE_META,
  BIZ_SCOPE_ORDER,
  BizProjectTag,
  type ConcreteGovernanceBiz,
  SUPPLIER_DEPT_META,
  SUPPLIER_DEPT_ORDER,
  type SupplierDeptKey,
} from '../components/GovernanceScopeBar';
import { RuleConfigDrawer } from './RuleConfigDrawer';
import { TemplateManageDrawer } from './TemplateManageDrawer';

const { Text } = Typography;

type ViewDimension = 'rules' | 'templates';

function countForbiddenWords(raw?: string): number {
  if (!raw) return 0;
  return raw
    .split(/[,，\n\r；;]+/)
    .map((w) => w.trim())
    .filter(Boolean).length;
}

const WORKSPACE_PATH_BY_BIZ: Record<ConcreteGovernanceBiz, string> = {
  quark_account: '/quark/accounts',
  meituan_novel: '/novel/books',
  jd_graphic: '/jd/graphic',
  jd_video: '/jd/video',
};

const TEMPLATE_CAT_META: Record<string, { label: string; color: string }> = {
  SUBMISSION: { label: '业务提报', color: 'blue' },
  DATABANK: { label: '数据底库', color: 'purple' },
  CALIBRATION: { label: '评级校准', color: 'gold' },
};

const GovernanceRulesConfigPage: React.FC = () => {
  const { message } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();
  const [searchParams] = useSearchParams();

  const isAdmin = Boolean(access.isPlatformAdmin);

  const allowedProjects = useMemo<ConcreteGovernanceBiz[]>(() => {
    if (isAdmin) return BIZ_SCOPE_ORDER;
    return BIZ_SCOPE_ORDER.filter((pk) => {
      if (pk === 'quark_account') return access.canQuarkInternalAudit;
      if (pk === 'meituan_novel') return access.canViewMeituan;
      if (pk === 'jd_graphic') return access.canViewJdGraphic;
      if (pk === 'jd_video') return access.canViewJdVideo;
      return false;
    });
  }, [isAdmin, access]);

  const allowedDepts = useMemo<SupplierDeptKey[]>(() => {
    const set = new Set(allowedProjects.map((p) => BIZ_SCOPE_META[p].deptKey));
    return SUPPLIER_DEPT_ORDER.filter((d) => set.has(d));
  }, [allowedProjects]);

  const urlBiz = searchParams.get('biz') as ConcreteGovernanceBiz | null;
  const initialProj: ConcreteGovernanceBiz | 'all' =
    urlBiz && allowedProjects.includes(urlBiz) ? urlBiz : 'all';
  const initialDept: SupplierDeptKey | 'all' =
    initialProj !== 'all' ? BIZ_SCOPE_META[initialProj].deptKey : 'all';
  const initialDim: ViewDimension =
    searchParams.get('tab') === 'templates' ? 'templates' : 'rules';

  const [deptFilter, setDeptFilter] = useState<SupplierDeptKey | 'all'>(
    initialDept,
  );
  const [projFilter, setProjFilter] = useState<ConcreteGovernanceBiz | 'all'>(
    initialProj,
  );
  const [viewDim, setViewDim] = useState<ViewDimension>(initialDim);
  const [keyword, setKeyword] = useState('');

  const [ruleDrawerProject, setRuleDrawerProject] =
    useState<GovernanceRuleProjectSummary | null>(null);
  const [tplDrawerBiz, setTplDrawerBiz] =
    useState<ConcreteGovernanceBiz | null>(null);
  const [tplDrawerInitial, setTplDrawerInitial] =
    useState<ImportTemplateInfo | null>(null);

  const { data: overview, isLoading } = useQuery({
    queryKey: ['governance-rules-overview'],
    queryFn: () => governanceApi.getGovernanceRulesOverview(),
    enabled: allowedProjects.length > 0,
    refetchOnMount: 'always',
    refetchOnWindowFocus: true,
  });

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({
        queryKey: ['governance-rules-overview'],
      }),
      queryClient.invalidateQueries({ queryKey: ['quark-settings'] }),
      queryClient.invalidateQueries({ queryKey: ['quark-import-templates'] }),
      queryClient.invalidateQueries({ queryKey: ['biz-rules'] }),
    ]);
  };

  const availableProjectOptions = useMemo(() => {
    const base =
      deptFilter === 'all'
        ? allowedProjects
        : SUPPLIER_DEPT_META[deptFilter].projects.filter((p) =>
            allowedProjects.includes(p),
          );
    return base.map((pk) => {
      const pm = BIZ_SCOPE_META[pk];
      return {
        value: pk,
        label: (
          <Space size={6} align="center">
            {pm.icon}
            <span>{pm.shortLabel}</span>
          </Space>
        ),
      };
    });
  }, [deptFilter, allowedProjects]);

  const projects = overview?.projects || [];
  const allTemplates = overview?.templates || [];

  const matchesScope = (bizLine: string): boolean => {
    const pk = bizLine as ConcreteGovernanceBiz;
    if (deptFilter !== 'all' && BIZ_SCOPE_META[pk]?.deptKey !== deptFilter) {
      return false;
    }
    if (projFilter !== 'all' && pk !== projFilter) {
      return false;
    }
    return true;
  };

  const filteredProjects = useMemo(() => {
    const q = keyword.trim().toLowerCase();
    return projects.filter((p) => {
      if (!matchesScope(p.bizLine)) return false;
      if (!q) return true;
      const text = [
        p.deptLabel,
        p.projectLabel,
        p.bizLine,
        p.bizRule?.forbiddenWords || '',
      ]
        .join(' ')
        .toLowerCase();
      return text.includes(q);
    });
  }, [projects, deptFilter, projFilter, keyword]);

  const filteredTemplates = useMemo(() => {
    const q = keyword.trim().toLowerCase();
    return allTemplates.filter((t) => {
      const biz = t.bizLine || 'quark_account';
      if (!matchesScope(biz)) return false;
      if (!q) return true;
      const colHeaders = t.columns.map((c) => c.header).join(' ');
      const metaLabel =
        BIZ_SCOPE_META[biz as ConcreteGovernanceBiz]?.label || biz;
      return `${metaLabel} ${t.title} ${t.kind} ${colHeaders}`
        .toLowerCase()
        .includes(q);
    });
  }, [allTemplates, deptFilter, projFilter, keyword]);

  const ruleColumns: ColumnsType<GovernanceRuleProjectSummary> = [
    {
      title: '所属业务 / 子项目',
      width: 195,
      render: (_, row) => {
        const pk = row.bizLine as ConcreteGovernanceBiz;
        return (
          <Flex vertical gap={4}>
            <BizProjectTag
              bizLine={pk}
              onClick={
                allowedProjects.length > 1
                  ? () => {
                      setDeptFilter(BIZ_SCOPE_META[pk].deptKey);
                      setProjFilter(pk);
                    }
                  : undefined
              }
            />
            <Text type="secondary" style={{ fontSize: 12 }}>
              {row.deptLabel}
            </Text>
          </Flex>
        );
      },
    },
    {
      title: '核心准入与质检阈值',
      width: 310,
      render: (_, row) => {
        if (row.bizLine === 'quark_account') {
          const qs = row.quarkSettings;
          return (
            <Space size={[6, 6]} wrap>
              <Tag color={qs?.minFollowersBilibili ? 'blue' : 'default'}>
                B站{' '}
                {qs?.minFollowersBilibili
                  ? `≥ ${qs.minFollowersBilibili.toLocaleString()}粉`
                  : '不限'}
              </Tag>
              <Tag color={qs?.minFollowersDouyin ? 'blue' : 'default'}>
                抖音{' '}
                {qs?.minFollowersDouyin
                  ? `≥ ${qs.minFollowersDouyin.toLocaleString()}粉`
                  : '不限'}
              </Tag>
              <Tag color={qs?.minFollowersXiaohongshu ? 'blue' : 'default'}>
                小红书{' '}
                {qs?.minFollowersXiaohongshu
                  ? `≥ ${qs.minFollowersXiaohongshu.toLocaleString()}粉`
                  : '不限'}
              </Tag>
              <Tag color={qs?.minWorks ? 'blue' : 'default'}>
                作品 {qs?.minWorks ? `≥ ${qs.minWorks}个` : '不限'}
              </Tag>
            </Space>
          );
        }
        const br = row.bizRule;
        if (row.bizLine === 'meituan_novel') {
          return (
            <Space size={[6, 6]} wrap>
              <Tag color={br?.minChapterWords ? 'blue' : 'default'}>
                单章{' '}
                {br?.minChapterWords
                  ? `≥ ${br.minChapterWords.toLocaleString()}字`
                  : '不限'}
              </Tag>
              <Tag color={br?.minPublishChapters ? 'blue' : 'default'}>
                上架{' '}
                {br?.minPublishChapters
                  ? `≥ ${br.minPublishChapters}章`
                  : '不限'}
              </Tag>
              <Tag color={br?.requireCoverOnPublish ? 'blue' : 'default'}>
                {br?.requireCoverOnPublish ? '封面强校验' : '封面选填'}
              </Tag>
            </Space>
          );
        }
        if (row.bizLine === 'jd_graphic') {
          const imgLabel =
            br?.minImageCount && br?.maxImageCount
              ? `${br.minImageCount}~${br.maxImageCount}张`
              : br?.minImageCount
                ? `≥ ${br.minImageCount}张`
                : br?.maxImageCount
                  ? `≤ ${br.maxImageCount}张`
                  : '不限';
          const titleLabel =
            br?.minTitleWords && br?.maxTitleWords
              ? `${br.minTitleWords}~${br.maxTitleWords}字`
              : br?.minTitleWords
                ? `≥ ${br.minTitleWords}字`
                : br?.maxTitleWords
                  ? `≤ ${br.maxTitleWords}字`
                  : '不限';
          const bodyLabel =
            br?.minBodyWords && br?.maxBodyWords
              ? `${br.minBodyWords}~${br.maxBodyWords}字`
              : br?.minBodyWords
                ? `≥ ${br.minBodyWords.toLocaleString()}字`
                : br?.maxBodyWords
                  ? `≤ ${br.maxBodyWords.toLocaleString()}字`
                  : '不限';
          return (
            <Space size={[6, 6]} wrap>
              <Tag
                color={
                  br?.minImageCount || br?.maxImageCount ? 'blue' : 'default'
                }
              >
                实拍图 {imgLabel}
              </Tag>
              <Tag
                color={
                  br?.minTitleWords || br?.maxTitleWords ? 'blue' : 'default'
                }
              >
                标题 {titleLabel}
                {br?.forbidTitleSpaceBreak ? ' · 禁空格断句' : ''}
              </Tag>
              <Tag
                color={
                  br?.minBodyWords || br?.maxBodyWords ? 'blue' : 'default'
                }
              >
                正文 {bodyLabel}
                {br?.requireBodyPunctuation ? ' · 必加标点' : ''}
              </Tag>
              {br?.maxPostsPerSku ? (
                <Tag color="blue">单SKU ≤ {br.maxPostsPerSku}篇</Tag>
              ) : null}
              <Tag color={br?.requireSkuId ? 'blue' : 'default'}>
                {br?.requireSkuId ? 'SKU必填' : 'SKU选填'}
              </Tag>
            </Space>
          );
        }
        return (
          <Space size={[6, 6]} wrap>
            <Tag color={br?.minDurationSec ? 'blue' : 'default'}>
              最短 {br?.minDurationSec ? `${br.minDurationSec}秒` : '不限'}
            </Tag>
            <Tag color={br?.maxDurationSec ? 'blue' : 'default'}>
              最长 {br?.maxDurationSec ? `${br.maxDurationSec}秒` : '不限'}
            </Tag>
            <Tag color={br?.requireSkuId ? 'blue' : 'default'}>
              {br?.requireSkuId ? 'SKU必填' : 'SKU选填'}
            </Tag>
          </Space>
        );
      },
    },
    {
      title: '排重与合规拦截',
      width: 220,
      render: (_, row) => {
        if (row.bizLine === 'quark_account') {
          return (
            <Space size={[6, 6]} wrap>
              <Tag color="green" style={{ margin: 0 }}>
                全库三级键强排重
              </Tag>
              <Text type="secondary" style={{ fontSize: 12 }}>
                {row.dedupKeyCount.toLocaleString()} 个查重键
              </Text>
            </Space>
          );
        }
        const wordCnt = countForbiddenWords(row.bizRule?.forbiddenWords);
        const dedupOn = row.bizRule?.enableDatabankDedup !== false;
        const crossScanOn = Boolean(row.bizRule?.enableCrossWordScan);
        return (
          <Space size={[6, 6]} wrap>
            <Tag color={dedupOn ? 'green' : 'default'} style={{ margin: 0 }}>
              {dedupOn ? '底库强排重: 开启' : '底库强排重: 关闭'}
            </Tag>
            {crossScanOn && (
              <Tag color="cyan" style={{ margin: 0 }}>
                跨词连读拦截
              </Tag>
            )}
            <Tag
              color={wordCnt > 0 ? 'orange' : 'default'}
              style={{ margin: 0 }}
            >
              违禁词 {wordCnt} 个
            </Tag>
          </Space>
        );
      },
    },
    {
      title: '标准导入模板',
      width: 145,
      align: 'center',
      render: (_, row) => (
        <Space size={4}>
          <a
            style={{ fontWeight: 600 }}
            onClick={() => {
              setTplDrawerInitial(null);
              setTplDrawerBiz(row.bizLine as ConcreteGovernanceBiz);
            }}
          >
            {row.templateCount} 套模板
          </a>
          {row.customTemplateCount > 0 && (
            <Tag color="processing" style={{ margin: 0, fontSize: 11 }}>
              自定义 {row.customTemplateCount}
            </Tag>
          )}
        </Space>
      ),
    },
    {
      title: '关联数据底库',
      width: 155,
      align: 'center',
      render: (_, row) => (
        <a
          style={{ fontVariantNumeric: 'tabular-nums', fontWeight: 600 }}
          onClick={() => history.push(`/rules/databank?biz=${row.bizLine}`)}
        >
          {row.databankHistoryCount.toLocaleString()} 条历史
        </a>
      ),
    },
    {
      title: '最近更新',
      width: 165,
      align: 'center',
      render: (_, row) =>
        row.updatedAt > 0 ? (
          <Flex vertical gap={2}>
            <Text style={{ fontSize: 12.5 }}>{row.updatedBy || '系统'}</Text>
            <Text
              type="secondary"
              style={{ fontSize: 11.5, fontVariantNumeric: 'tabular-nums' }}
            >
              {dayjs(row.updatedAt).format('YYYY-MM-DD HH:mm')}
            </Text>
          </Flex>
        ) : (
          <Text type="secondary" style={{ fontSize: 12 }}>
            系统默认规则
          </Text>
        ),
    },
    {
      title: '操作',
      width: 195,
      align: 'center',
      fixed: 'right',
      render: (_, row) => {
        const pk = row.bizLine as ConcreteGovernanceBiz;
        return (
          <Flex justify="center" align="center" gap={10}>
            <a onClick={() => setRuleDrawerProject(row)}>配置规则</a>
            <a
              onClick={() => {
                setTplDrawerInitial(null);
                setTplDrawerBiz(pk);
              }}
            >
              管理模板
            </a>
            <a onClick={() => history.push(WORKSPACE_PATH_BY_BIZ[pk])}>
              作业台
            </a>
          </Flex>
        );
      },
    },
  ];

  const templateColumns: ColumnsType<ImportTemplateInfo> = [
    {
      title: '归属子项目',
      width: 155,
      render: (_, row) => (
        <BizProjectTag
          bizLine={(row.bizLine || 'quark_account') as ConcreteGovernanceBiz}
        />
      ),
    },
    {
      title: '模板名称 / 环节分类',
      width: 240,
      render: (_, row) => {
        const cat = TEMPLATE_CAT_META[row.category || 'SUBMISSION'] || {
          label: '业务模板',
          color: 'default',
        };
        return (
          <Flex vertical gap={4}>
            <Text strong style={{ fontSize: 13.5 }}>
              {row.title}
            </Text>
            <Space size={6}>
              <Tag color={cat.color} style={{ margin: 0, fontSize: 11 }}>
                {cat.label}
              </Tag>
              <Text type="secondary" style={{ fontSize: 11.5 }}>
                {row.columns.length} 列
              </Text>
            </Space>
          </Flex>
        );
      },
    },
    {
      title: '当前表头列结构预览（蓝色为必填映射字段）',
      render: (_, row) => (
        <Space size={[4, 4]} wrap>
          {row.columns.map((c, idx) => (
            <Tag
              key={`${row.kind}-${c.header}-${c.field}`}
              color={
                row.requiredFields.includes(c.field) ? 'geekblue' : undefined
              }
              style={{ margin: 0, fontSize: 11.5 }}
            >
              {idx + 1}. {c.header}
            </Tag>
          ))}
        </Space>
      ),
    },
    {
      title: '版本状态',
      width: 115,
      align: 'center',
      render: (_, row) => (
        <Tag color={row.version > 0 ? 'blue' : 'default'} style={{ margin: 0 }}>
          {row.version > 0 ? `自定义 v${row.version}` : '系统默认'}
        </Tag>
      ),
    },
    {
      title: '操作',
      width: 185,
      align: 'center',
      fixed: 'right',
      render: (_, row) => {
        const targetBiz = (row.bizLine ||
          'quark_account') as ConcreteGovernanceBiz;
        return (
          <Flex justify="center" align="center" gap={10}>
            <a
              onClick={() =>
                void downloadWithAuth(
                  `/api/governance/templates/${encodeURIComponent(targetBiz)}/${encodeURIComponent(row.kind)}/download`,
                  row.filename,
                )
              }
            >
              下载
            </a>
            <a
              onClick={() => {
                setTplDrawerInitial(row);
                setTplDrawerBiz(targetBiz);
              }}
            >
              配置映射
            </a>
            {row.version > 0 && (
              <Popconfirm
                title={`确认将「${row.title}」恢复为默认结构？`}
                onConfirm={async () => {
                  await governanceApi.resetGovernanceTemplate(
                    targetBiz,
                    row.kind,
                  );
                  message.success('已恢复默认模板');
                  await refreshAll();
                }}
              >
                <a>恢复</a>
              </Popconfirm>
            )}
          </Flex>
        );
      },
    },
  ];

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      {allowedProjects.length === 0 ? (
        <Card variant="outlined" style={{ borderRadius: 12 }}>
          <Empty description="当前账号暂无可配置的业务规则项目" />
        </Card>
      ) : (
        <>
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
              style={{ marginBottom: 12 }}
            >
              <Space wrap size={8}>
                {allowedDepts.length > 1 && (
                  <Select
                    style={{ width: 135 }}
                    value={deptFilter}
                    onChange={(v) => {
                      setDeptFilter(v);
                      setProjFilter('all');
                    }}
                    options={[
                      { label: '全部业务线', value: 'all' },
                      ...allowedDepts.map((dk) => ({
                        value: dk,
                        label: (
                          <Space size={6} align="center">
                            {SUPPLIER_DEPT_META[dk].icon}
                            <span>{SUPPLIER_DEPT_META[dk].label}</span>
                          </Space>
                        ),
                      })),
                    ]}
                  />
                )}

                {availableProjectOptions.length > 1 && (
                  <Select
                    style={{ width: 145 }}
                    value={projFilter}
                    onChange={setProjFilter}
                    options={[
                      { label: '全部子项目', value: 'all' },
                      ...availableProjectOptions,
                    ]}
                  />
                )}

                <Select
                  style={{ width: 140 }}
                  value={viewDim}
                  onChange={setViewDim}
                  options={[
                    { label: '项目规则总览', value: 'rules' },
                    { label: '导入模板明细', value: 'templates' },
                  ]}
                />

                <Input
                  style={{ width: 230 }}
                  allowClear
                  prefix={
                    <SearchOutlined
                      style={{ color: 'var(--ant-color-text-secondary)' }}
                    />
                  }
                  placeholder={
                    viewDim === 'rules'
                      ? '搜索子项目 / 违禁词'
                      : '搜索模板名称 / 表头列名'
                  }
                  value={keyword}
                  onChange={(e) => setKeyword(e.target.value)}
                />
              </Space>

              <Space wrap size={10}>
                <Text type="secondary" style={{ fontSize: 12.5 }}>
                  共 <b>{filteredProjects.length}</b> 个子项目 ·{' '}
                  <b>{filteredTemplates.length}</b> 套标准模板
                </Text>
              </Space>
            </Flex>

            {viewDim === 'rules' ? (
              <Table<GovernanceRuleProjectSummary>
                bordered
                size="middle"
                rowKey="bizLine"
                loading={isLoading}
                dataSource={filteredProjects}
                pagination={false}
                scroll={{ x: 1180 }}
                locale={{
                  emptyText: <Empty description="暂无匹配的业务规则配置" />,
                }}
                columns={ruleColumns}
              />
            ) : (
              <Table<ImportTemplateInfo>
                bordered
                size="middle"
                rowKey={(r) => `${r.bizLine || 'quark_account'}-${r.kind}`}
                loading={isLoading}
                dataSource={filteredTemplates}
                pagination={
                  filteredTemplates.length > 15 ? { pageSize: 15 } : false
                }
                scroll={{ x: 1100 }}
                locale={{
                  emptyText: <Empty description="暂无匹配的导入模板" />,
                }}
                columns={templateColumns}
              />
            )}
          </Card>

          <RuleConfigDrawer
            open={Boolean(ruleDrawerProject)}
            project={ruleDrawerProject}
            onClose={() => setRuleDrawerProject(null)}
            onSaved={refreshAll}
          />

          <TemplateManageDrawer
            open={Boolean(tplDrawerBiz)}
            bizLine={tplDrawerBiz}
            templates={allTemplates}
            initialTemplate={tplDrawerInitial}
            onClose={() => {
              setTplDrawerBiz(null);
              setTplDrawerInitial(null);
            }}
            onSaved={refreshAll}
          />
        </>
      )}
    </PageContainer>
  );
};

export default GovernanceRulesConfigPage;
