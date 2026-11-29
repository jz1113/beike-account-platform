import {
  ArrowDownOutlined,
  ArrowUpOutlined,
  DeleteOutlined,
  InboxOutlined,
  PlusOutlined,
  SearchOutlined,
} from '@ant-design/icons';
import { PageContainer, ProCard } from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history } from '@umijs/max';
import {
  Alert,
  App,
  Button,
  Card,
  Col,
  DatePicker,
  Drawer,
  Flex,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Row,
  Select,
  Space,
  Statistic,
  Table,
  Tabs,
  Tag,
  Typography,
  Upload,
  theme,
} from 'antd';
import dayjs, { type Dayjs } from 'dayjs';
import React, { useEffect, useMemo, useState } from 'react';
import { PlatformLogo } from '@/components';
import { downloadPostWithAuth, downloadWithAuth } from '@/services/manage/transport';
import { quarkApi } from '@/services/manage/quark';
import type {
  DistributionBatch,
  DistributionRow,
  DistributionSummary,
  ImportTemplateColumn,
  ImportTemplateInfo,
  QuarkAdmissionSettings,
  QuarkAuthLibraryItem,
  QuarkHistoryRecord,
} from '@/services/manage/types';
import { FilterTabs } from '@/components/FilterTabs';

const { Text } = Typography;

export type QuarkDatabaseSection =
  | 'distribution'
  | 'history'
  | 'dedup_check'
  | 'library'
  | 'settings'
  | 'templates'
  | 'config'
  | 'databank';

export interface QuarkDatabaseHubPageProps {
  embedded?: boolean;
  /** 指定单独渲染的二级模块；不传时保留顶部胶囊切换兼容模式 */
  section?: QuarkDatabaseSection;
  /** 内联插入到卡片头部右侧的业务线切换器等扩展控件 */
  headerExtra?: React.ReactNode;
  /** 数据底库初始子标签 */
  initialTab?: 'history' | 'library';
  /** 是否默认弹出只读批量查重窗口 */
  initialDedupOpen?: boolean;
}

const QuarkDatabaseHubPage: React.FC<QuarkDatabaseHubPageProps> = ({
  embedded,
  section,
  headerExtra,
  initialTab,
  initialDedupOpen,
}) => {
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const queryClient = useQueryClient();

  const [tab, setTab] = useState<QuarkDatabaseSection>(
    section || 'distribution',
  );
  const [databankTab, setDatabankTab] = useState<'history' | 'library'>(
    initialTab || 'history',
  );
  const [dedupModalOpen, setDedupModalOpen] = useState(
    Boolean(initialDedupOpen),
  );
  const activeTab = section || tab;

  useEffect(() => {
    if (initialTab) setDatabankTab(initialTab);
  }, [initialTab]);

  useEffect(() => {
    if (initialDedupOpen) setDedupModalOpen(true);
  }, [initialDedupOpen]);

  // ---------- 1. 客户评级分发状态 ----------
  const [distLoading, setDistLoading] = useState(false);
  const [distFilename, setDistFilename] = useState('');
  const [distSummary, setDistSummary] = useState<DistributionSummary | null>(
    null,
  );
  const [distRows, setDistRows] = useState<DistributionRow[]>([]);
  const [overrideIds, setOverrideIds] = useState<number[]>([]);
  const [distSynced, setDistSynced] = useState(false);
  const [distExportOrgId, setDistExportOrgId] = useState<number>(0);
  const [distBatchKeyword, setDistBatchKeyword] = useState('');

  // ---------- 2. 历史查重库状态 ----------
  const [histPlatform, setHistPlatform] = useState('ALL');
  const [histKeyword, setHistKeyword] = useState('');
  const [histAppliedQ, setHistAppliedQ] = useState('');
  const [histPage, setHistPage] = useState(1);
  const [histUploading, setHistUploading] = useState(false);

  // ---------- 3. 批量查重（不入库）状态 ----------
  const [dedupFile, setDedupFile] = useState<File | null>(null);
  const [dedupBusy, setDedupBusy] = useState(false);

  type EditableTemplateColumn = ImportTemplateColumn & { _uid: string };

  let tplColSeq = 1;
  function withUid(c: ImportTemplateColumn): EditableTemplateColumn {
    return { ...c, _uid: `tpl-col-${tplColSeq++}` };
  }

  // ---------- 4. 夸克官方授权库状态 ----------
  const [libPlatform, setLibPlatform] = useState('');
  const [libLinked, setLibLinked] = useState('');
  const [libChannelResult, setLibChannelResult] = useState('');
  const [libSubmitRange, setLibSubmitRange] = useState<
    [Dayjs | null, Dayjs | null] | null
  >(null);
  const [libLinkedRange, setLibLinkedRange] = useState<
    [Dayjs | null, Dayjs | null] | null
  >(null);
  const [libKeyword, setLibKeyword] = useState('');
  const [libPage, setLibPage] = useState(1);
  const [libUploading, setLibUploading] = useState(false);

  // ---------- 5. 准入规则设置状态 ----------
  const [rulesForm, setRulesForm] = useState<QuarkAdmissionSettings>({
    minFollowersBilibili: 0,
    minFollowersDouyin: 0,
    minFollowersXiaohongshu: 0,
    minWorks: 50,
  });
  const [rulesSaving, setRulesSaving] = useState(false);

  // ---------- 6. 导入模板配置状态 ----------
  const [editingTpl, setEditingTpl] = useState<ImportTemplateInfo | null>(null);
  const [tplCols, setTplCols] = useState<EditableTemplateColumn[]>([]);
  const [tplFile, setTplFile] = useState<File | null>(null);
  const [tplSaving, setTplSaving] = useState(false);

  const { data: accSummary } = useQuery({
    queryKey: ['quark-accounts-summary', 0],
    queryFn: () => quarkApi.getQuarkAccountSummary(),
    enabled:
      activeTab === 'history' ||
      activeTab === 'dedup_check' ||
      activeTab === 'databank',
  });

  const { data: distBatches = [] } = useQuery({
    queryKey: ['quark-dist-batches'],
    queryFn: () => quarkApi.listDistributionBatches(),
    enabled: activeTab === 'distribution',
  });

  const { data: historyData, isLoading: histLoading } = useQuery({
    queryKey: ['quark-history-records', histPlatform, histAppliedQ, histPage],
    queryFn: () =>
      quarkApi.listQuarkHistoryRecords({
        platform: histPlatform,
        keyword: histAppliedQ || undefined,
        page: histPage,
        pageSize: 50,
      }),
    enabled:
      activeTab === 'history' ||
      (activeTab === 'databank' && databankTab === 'history'),
  });

  const libSubmitStart = libSubmitRange?.[0]
    ? libSubmitRange[0].format('YYYY-MM-DD')
    : undefined;
  const libSubmitEnd = libSubmitRange?.[1]
    ? libSubmitRange[1].format('YYYY-MM-DD')
    : undefined;
  const libLinkedStart = libLinkedRange?.[0]
    ? libLinkedRange[0].format('YYYY-MM-DD')
    : undefined;
  const libLinkedEnd = libLinkedRange?.[1]
    ? libLinkedRange[1].format('YYYY-MM-DD')
    : undefined;

  const { data: libPageData, isLoading: libLoading } = useQuery({
    queryKey: [
      'quark-auth-library',
      libPlatform,
      libLinked,
      libChannelResult,
      libSubmitStart,
      libSubmitEnd,
      libLinkedStart,
      libLinkedEnd,
      libKeyword,
      libPage,
    ],
    queryFn: () =>
      quarkApi.listQuarkLibraryPaged({
        platform: libPlatform || undefined,
        linked: libLinked || undefined,
        channelResult: libChannelResult || undefined,
        submitStart: libSubmitStart,
        submitEnd: libSubmitEnd,
        linkedStart: libLinkedStart,
        linkedEnd: libLinkedEnd,
        keyword: libKeyword || undefined,
        page: libPage,
        pageSize: 50,
      }),
    enabled:
      activeTab === 'library' ||
      (activeTab === 'databank' && databankTab === 'library'),
  });
  const libItems = libPageData?.items || [];
  const libTotal = libPageData?.total ?? 0;
  const libSummary = libPageData?.summary;

  const { data: serverRules } = useQuery({
    queryKey: ['quark-settings'],
    queryFn: () => quarkApi.getQuarkSettings(),
    enabled: activeTab === 'settings' || activeTab === 'config',
  });

  useEffect(() => {
    if (serverRules) {
      setRulesForm({
        minFollowersBilibili: serverRules.minFollowersBilibili ?? 0,
        minFollowersDouyin: serverRules.minFollowersDouyin ?? 0,
        minFollowersXiaohongshu: serverRules.minFollowersXiaohongshu ?? 0,
        minWorks: serverRules.minWorks ?? 50,
      });
    }
  }, [serverRules]);

  const { data: templates = [], isLoading: tplLoading } = useQuery({
    queryKey: ['quark-import-templates'],
    queryFn: () => quarkApi.listImportTemplates(),
    enabled: activeTab === 'templates' || activeTab === 'config',
  });

  const filteredDistBatches = useMemo(() => {
    const q = distBatchKeyword.trim().toLowerCase();
    if (!q) return distBatches;
    return distBatches.filter((b) =>
      `${b.filename} ${b.actorName} #${b.id}`.toLowerCase().includes(q),
    );
  }, [distBatches, distBatchKeyword]);

  const conflictRows = distRows.filter((r) => r.conflict);

  const distributionSection = (
    <Flex vertical gap={16}>
      <Card
        size="small"
        variant="outlined"
        style={{ borderRadius: 12 }}
        title="上传 16 列客户评级回执表（自动对准机构、检测人工编辑冲突并按机构导出标黄分发表）"
        extra={
          <Space size={8}>
            <Button
              size="small"
              type="link"
              onClick={() =>
                void downloadWithAuth(
                  '/api/quark/import-templates/DISTRIBUTION/download',
                  '客户评级校准模板.xlsx',
                )
              }
            >
              下载 16 列客户评级模板
            </Button>
            <Button
              size="small"
              onClick={() => history.push('/quark/accounts')}
            >
              前往账号提报 / 交付导出
            </Button>
          </Space>
        }
      >
        <Upload.Dragger
          accept=".xlsx"
          showUploadList={false}
          disabled={distLoading}
          beforeUpload={(file) => {
            void (async () => {
              setDistLoading(true);
              try {
                const res = await quarkApi.matchDistributionWorkbook(file);
                setDistFilename(res.filename);
                setDistSummary(res.summary);
                setDistRows(res.rows);
                setOverrideIds([]);
                setDistSynced(false);
                message.success(
                  `已解析 ${res.summary.totalRows} 行：成功匹配库内账号 ${res.summary.matchedRows} 条`,
                );
              } finally {
                setDistLoading(false);
              }
            })();
            return false;
          }}
        >
          <p className="ant-upload-drag-icon">
            <InboxOutlined />
          </p>
          <p className="ant-upload-text">
            点击或拖拽客户评级 .xlsx 回执表到此处解析对准
          </p>
          <p className="ant-upload-hint">
            按「规范化主页链接」精确对准来源合作机构与历史底库，导出时自动将重点列标黄（#FFF2CC）
          </p>
        </Upload.Dragger>

        {distSummary && (
          <div style={{ marginTop: 16 }}>
            <Row gutter={[12, 12]} style={{ marginBottom: 14 }}>
              <Col xs={12} sm={4}>
                <Statistic title="回执总行" value={distSummary.totalRows} />
              </Col>
              <Col xs={12} sm={4}>
                <Statistic
                  title="匹配成功"
                  value={distSummary.matchedRows}
                  styles={{ content: { color: token.green8 } }}
                />
              </Col>
              <Col xs={12} sm={4}>
                <Statistic title="未匹配" value={distSummary.unmatchedRows} />
              </Col>
              <Col xs={12} sm={4}>
                <Statistic
                  title="审核通过"
                  value={distSummary.approvedRows}
                  styles={{ content: { color: token.blue8 } }}
                />
              </Col>
              <Col xs={12} sm={4}>
                <Statistic
                  title="审核不通过"
                  value={distSummary.rejectedRows}
                  styles={{ content: { color: token.red8 } }}
                />
              </Col>
              <Col xs={12} sm={4}>
                <Statistic
                  title="人工修正冲突"
                  value={distSummary.conflictRows}
                  styles={{
                    content: {
                      color:
                        distSummary.conflictRows > 0
                          ? token.gold9
                          : token.colorTextSecondary,
                    },
                  }}
                />
              </Col>
            </Row>

            {conflictRows.length > 0 && (
              <Alert
                type="warning"
                showIcon
                style={{ marginBottom: 14 }}
                title={`检测到 ${conflictRows.length} 条账号此前已被人工修正过客户评级。勾选下方条目表示用本次表格覆盖人工结果；未勾选条目将保留原人工结果：`}
                description={
                  <Table<DistributionRow>
                    size="small"
                    rowKey="matchedInternalId"
                    style={{ marginTop: 8 }}
                    pagination={false}
                    dataSource={conflictRows}
                    rowSelection={{
                      selectedRowKeys: overrideIds,
                      onChange: (keys) => setOverrideIds(keys.map(Number)),
                    }}
                    columns={[
                      {
                        title: '账号',
                        render: (_, r) =>
                          `${r.platform} · ${r.nickname} (${r.matchedOrgName})`,
                      },
                      {
                        title: '原人工结果',
                        render: (_, r) =>
                          `${r.currentRating?.auditStatus || '-'} / ${r.currentRating?.level || '-'}`,
                      },
                      {
                        title: '本次表格值',
                        render: (_, r) =>
                          `${r.auditStatus || '-'} / ${r.level || '-'}`,
                      },
                    ]}
                  />
                }
              />
            )}

            <Flex
              justify="space-between"
              align="center"
              wrap
              gap={12}
              style={{
                padding: '12px 16px',
                background: token.colorFillQuaternary,
                borderRadius: 10,
              }}
            >
              <Space wrap>
                <Button
                  type="primary"
                  loading={distLoading}
                  disabled={distSynced}
                  onClick={async () => {
                    setDistLoading(true);
                    try {
                      const b = await quarkApi.confirmDistributionBatch({
                        filename: distFilename,
                        rows: distRows,
                        overrideIds,
                      });
                      setDistSynced(true);
                      message.success(
                        b.skippedUnexported
                          ? `已同步落库 ${b.synced} 条已交付账号（跳过 ${b.skippedUnexported} 条未导出账号）`
                          : `已同步落库 ${b.synced} 条账号客户评级结果`,
                      );
                      await Promise.all([
                        queryClient.invalidateQueries({
                          queryKey: ['quark-dist-batches'],
                        }),
                        queryClient.invalidateQueries({
                          queryKey: ['quark-accounts-list'],
                        }),
                        queryClient.invalidateQueries({
                          queryKey: ['quarkDashboardAnalytics'],
                        }),
                      ]);
                    } finally {
                      setDistLoading(false);
                    }
                  }}
                >
                  {distSynced ? '已同步落库' : '第一步：确认同步评级至账号库'}
                </Button>
              </Space>

              <Space wrap>
                <Select
                  style={{ width: 200 }}
                  value={distExportOrgId}
                  onChange={setDistExportOrgId}
                  options={[
                    {
                      label: `全部已匹配机构 (${distSummary.matchedRows})`,
                      value: 0,
                    },
                    ...distSummary.orgStats.map((o) => ({
                      label: `${o.orgName} (${o.total}条)`,
                      value: o.orgId,
                    })),
                  ]}
                />
                <Button
                  type="primary"
                  onClick={() => {
                    const orgLabel =
                      distExportOrgId > 0
                        ? distSummary.orgStats.find(
                            (o) => o.orgId === distExportOrgId,
                          )?.orgName || '机构'
                        : '全机构';
                    void downloadPostWithAuth(
                      '/api/quark/distribution/export',
                      {
                        orgId: distExportOrgId,
                        rows: distRows,
                        overrideIds,
                      },
                      `${orgLabel}_客户评级分发表_${distSummary.currentBeijingDay}.xlsx`,
                    );
                  }}
                >
                  第二步：导出标黄分发表 (.xlsx)
                </Button>
              </Space>
            </Flex>
          </div>
        )}
      </Card>

      <Card
        size="small"
        variant="outlined"
        style={{ borderRadius: 12 }}
        title={`历史客户评级校准同步批次（${filteredDistBatches.length}）`}
        extra={
          <Input
            size="small"
            style={{ width: 220 }}
            allowClear
            prefix={<SearchOutlined />}
            placeholder="搜索回执文件名或操作人"
            value={distBatchKeyword}
            onChange={(e) => setDistBatchKeyword(e.target.value)}
          />
        }
      >
        <Table<DistributionBatch>
          size="middle"
          rowKey="id"
          dataSource={filteredDistBatches}
          pagination={{ pageSize: 8 }}
          scroll={{ x: 860 }}
          columns={[
            {
              title: '批次 ID',
              dataIndex: 'id',
              width: 85,
              render: (v: number) => <Text strong>#{v}</Text>,
            },
            {
              title: '回执文件名',
              dataIndex: 'filename',
              ellipsis: true,
            },
            {
              title: '总行数',
              dataIndex: 'total',
              width: 95,
              align: 'right',
              render: (v: number) => (
                <span style={{ fontVariantNumeric: 'tabular-nums' }}>
                  {v.toLocaleString()}
                </span>
              ),
            },
            {
              title: '匹配 / 落库',
              width: 145,
              align: 'right',
              render: (_, r) => (
                <span style={{ fontVariantNumeric: 'tabular-nums' }}>
                  {r.matched.toLocaleString()} /{' '}
                  <b>{r.synced.toLocaleString()}</b>
                </span>
              ),
            },
            {
              title: '通过',
              dataIndex: 'approved',
              width: 95,
              align: 'right',
              render: (v: number) => (
                <Tag color="success" style={{ margin: 0 }}>
                  {v.toLocaleString()}
                </Tag>
              ),
            },
            {
              title: '驳回',
              dataIndex: 'rejected',
              width: 95,
              align: 'right',
              render: (v: number) => (
                <Tag color={v > 0 ? 'error' : 'default'} style={{ margin: 0 }}>
                  {v.toLocaleString()}
                </Tag>
              ),
            },
            {
              title: '操作人',
              dataIndex: 'actorName',
              width: 95,
            },
            {
              title: '同步时间',
              width: 145,
              render: (_, r) => dayjs(r.createdAt).format('YYYY-MM-DD HH:mm'),
            },
          ]}
        />
      </Card>
    </Flex>
  );

  const historySection = (
    <Flex vertical gap={16}>
      <Row gutter={[14, 14]} align="stretch">
        <Col xs={12} sm={7}>
          <ProCard variant="outlined" size="small" style={{ height: '100%' }}>
            <Statistic
              title="有效历史查重账号"
              value={accSummary?.historyRowCount ?? 0}
            />
          </ProCard>
        </Col>
        <Col xs={12} sm={7}>
          <ProCard variant="outlined" size="small" style={{ height: '100%' }}>
            <Statistic
              title="全局唯一查重键 (ID + URL)"
              value={accSummary?.dedupKeyCount ?? 0}
            />
          </ProCard>
        </Col>
        <Col xs={24} sm={10}>
          <ProCard variant="outlined" size="small" style={{ height: '100%' }}>
            <Flex
              justify="space-between"
              align="center"
              wrap
              gap={8}
              style={{ height: '100%' }}
            >
              <Upload
                accept=".xlsx"
                showUploadList={false}
                disabled={histUploading}
                beforeUpload={(file) => {
                  void (async () => {
                    setHistUploading(true);
                    try {
                      const b = await quarkApi.uploadQuarkAccountsWorkbook({
                        file,
                        kind: 'HISTORY',
                        orgId: 1,
                      });
                      message.success(
                        `历史库导入完成：新增有效 ${b.accepted} 条，新增查重键 ${b.keysAdded} 个`,
                      );
                      await Promise.all([
                        queryClient.invalidateQueries({
                          queryKey: ['quark-history-records'],
                        }),
                        queryClient.invalidateQueries({
                          queryKey: ['quark-accounts-summary'],
                        }),
                      ]);
                    } finally {
                      setHistUploading(false);
                    }
                  })();
                  return false;
                }}
              >
                <Button type="primary" loading={histUploading}>
                  上传历史查重表 (.xlsx)
                </Button>
              </Upload>
              <Space size={4} wrap>
                <Button
                  size="small"
                  type="link"
                  onClick={() =>
                    void downloadWithAuth(
                      '/api/quark/import-templates/HISTORY/download',
                      '历史账号库导入模板.xlsx',
                    )
                  }
                >
                  下载模板
                </Button>
                {section && (
                  <Button
                    size="small"
                    type="link"
                    onClick={() => setDedupModalOpen(true)}
                  >
                    只读批量查重
                  </Button>
                )}
              </Space>
            </Flex>
          </ProCard>
        </Col>
      </Row>

      <Card
        size="small"
        variant="outlined"
        title={`已入库有效历史查重数据（共 ${historyData?.total ?? 0} 条）`}
        extra={
          <Button
            size="small"
            onClick={() =>
              void downloadWithAuth(
                '/api/quark/history-valid.xlsx',
                '全部有效历史查重数据.xlsx',
              )
            }
          >
            导出有效历史数据
          </Button>
        }
      >
        <Space wrap style={{ marginBottom: 12 }}>
          <Select
            style={{ width: 130 }}
            value={histPlatform}
            onChange={(v) => {
              setHistPlatform(v);
              setHistPage(1);
            }}
            options={[
              { label: '全部平台', value: 'ALL' },
              { label: '抖音', value: '抖音' },
              { label: '小红书', value: '小红书' },
              { label: '哔哩哔哩', value: 'B站' },
            ]}
          />
          <Input
            style={{ width: 260 }}
            allowClear
            prefix={<SearchOutlined />}
            value={histKeyword}
            onChange={(e) => setHistKeyword(e.target.value)}
            onPressEnter={() => {
              setHistAppliedQ(histKeyword.trim());
              setHistPage(1);
            }}
          />
          <Button
            type="primary"
            onClick={() => {
              setHistAppliedQ(histKeyword.trim());
              setHistPage(1);
            }}
          >
            查询
          </Button>
        </Space>

        <Table<QuarkHistoryRecord>
          size="small"
          rowKey="id"
          loading={histLoading}
          dataSource={historyData?.items || []}
          pagination={{
            current: histPage,
            pageSize: 50,
            total: historyData?.total ?? 0,
            showSizeChanger: false,
            showQuickJumper: true,
            showTotal: (t) => `共 ${t.toLocaleString()} 条`,
            onChange: (p) => setHistPage(p),
          }}
          columns={[
            {
              title: '平台',
              dataIndex: 'platform',
              width: 110,
              render: (v: string) => (
                <Space size={6} align="center">
                  <PlatformLogo platform={v} size={18} />
                  <span>{v || '-'}</span>
                </Space>
              ),
            },
            {
              title: '账号昵称',
              dataIndex: 'nickname',
              width: 180,
              ellipsis: true,
            },
            {
              title: '账号 ID',
              dataIndex: 'accountId',
              width: 180,
              ellipsis: true,
            },
            {
              title: '规范主页链接',
              dataIndex: 'homepage',
              ellipsis: true,
              render: (v: string) =>
                v?.startsWith('http') ? (
                  <a href={v} target="_blank" rel="noreferrer">
                    {v}
                  </a>
                ) : (
                  v || '—'
                ),
            },
            {
              title: '导入批次文件',
              dataIndex: 'filename',
              width: 200,
              ellipsis: true,
            },
          ]}
        />
      </Card>
    </Flex>
  );

  const dedupCheckSection = (
    <Row gutter={[16, 16]} align="stretch">
      <Col xs={24} xl={14}>
        <Card
          variant="outlined"
          style={{ borderRadius: 12, height: '100%' }}
          title="只读批量查重工具"
          extra={
            <Text type="secondary" style={{ fontSize: 12 }}>
              全库比对 · 不入库
            </Text>
          }
        >
          <Flex vertical gap={16}>
            <Alert
              type="info"
              showIcon
              title="待查重 Excel 第一行需包含「主页链接」（或主页url）或「账号ID」（仅填 ID 时需同时包含「平台」列）。查重结果与命中机构将追加在原表右侧并立即下载。"
            />
            <Upload.Dragger
              accept=".xlsx"
              maxCount={1}
              fileList={
                dedupFile
                  ? [{ uid: '1', name: dedupFile.name, status: 'done' }]
                  : []
              }
              onChange={(info) => {
                if (info.fileList.length === 0) setDedupFile(null);
              }}
              beforeUpload={(f) => {
                setDedupFile(f);
                return false;
              }}
            >
              <p className="ant-upload-drag-icon">
                <InboxOutlined />
              </p>
              <p className="ant-upload-text">
                将待查重 .xlsx 工作簿拖至此处，或点击选择
              </p>
              <p className="ant-upload-hint">
                支持同时校验平台全量在库账号与历史查重底库，完全只读不入库
              </p>
            </Upload.Dragger>

            <div>
              <Button
                type="primary"
                size="large"
                disabled={!dedupFile}
                loading={dedupBusy}
                onClick={async () => {
                  if (!dedupFile) return;
                  setDedupBusy(true);
                  try {
                    const fd = new FormData();
                    fd.append('file', dedupFile);
                    const outName = `${dedupFile.name.replace(/\.xlsx$/i, '')}（查重结果）.xlsx`;
                    await downloadPostWithAuth(
                      '/api/quark/dedup-check.xlsx',
                      fd,
                      outName,
                    );
                    message.success('查重完成，已开始下载结果表格');
                  } finally {
                    setDedupBusy(false);
                  }
                }}
              >
                执行只读查重并下载结果
              </Button>
            </div>
          </Flex>
        </Card>
      </Col>

      <Col xs={24} xl={10}>
        <Card
          variant="outlined"
          style={{ borderRadius: 12, height: '100%' }}
          title="实时查重底库规模与识别规范"
          extra={
            section && (
              <Button
                type="link"
                size="small"
                style={{ padding: 0 }}
                onClick={() => history.push('/rules/databank?tab=history')}
              >
                查看历史查重库
              </Button>
            )
          }
        >
          <Flex vertical gap={16}>
            <Row gutter={[12, 12]} align="stretch">
              <Col span={8}>
                <div
                  style={{
                    height: '100%',
                    padding: '10px 12px',
                    borderRadius: 10,
                    background: token.colorFillQuaternary,
                    border: `1px solid ${token.colorSplit}`,
                  }}
                >
                  <Statistic
                    title={
                      <span style={{ whiteSpace: 'nowrap' }}>在库账号</span>
                    }
                    value={accSummary?.total ?? 0}
                  />
                </div>
              </Col>
              <Col span={8}>
                <div
                  style={{
                    height: '100%',
                    padding: '10px 12px',
                    borderRadius: 10,
                    background: token.green1,
                    border: `1px solid ${token.green3}`,
                  }}
                >
                  <Statistic
                    title={
                      <span style={{ whiteSpace: 'nowrap' }}>历史查重库</span>
                    }
                    value={accSummary?.historyRowCount ?? 0}
                  />
                </div>
              </Col>
              <Col span={8}>
                <div
                  style={{
                    height: '100%',
                    padding: '10px 12px',
                    borderRadius: 10,
                    background: token.blue1,
                    border: `1px solid ${token.blue3}`,
                  }}
                >
                  <Statistic
                    title={
                      <span style={{ whiteSpace: 'nowrap' }}>唯一查重键</span>
                    }
                    value={accSummary?.dedupKeyCount ?? 0}
                  />
                </div>
              </Col>
            </Row>

            <div
              style={{
                padding: '12px 14px',
                borderRadius: 10,
                background: token.colorFillQuaternary,
                border: `1px solid ${token.colorBorderSecondary}`,
              }}
            >
              <Text strong style={{ display: 'block', marginBottom: 8 }}>
                三级匹配与输出规则说明
              </Text>
              <Flex
                vertical
                gap={6}
                style={{ fontSize: 13, color: token.colorTextSecondary }}
              >
                <div>
                  1. <b>URL 规范化匹配</b>：自动剥离主页链接 `?`
                  后追踪参数，比对全局规范主页。
                </div>
                <div>
                  2. <b>平台 + 账号 ID 匹配</b>：当未提供完整主页 URL 时，通过
                  `平台 + 账号ID` 精准判重。
                </div>
                <div>
                  3. <b>原表追加输出</b>：命中状态（可提报 /
                  重复拦截）与首次归属供应商机构直接追加至原表格右侧列。
                </div>
              </Flex>
            </div>
          </Flex>
        </Card>
      </Col>
    </Row>
  );

  const librarySection = (
    <Card
      size="small"
      variant="outlined"
      style={{ borderRadius: 12 }}
      title={`官方客户授权表沉淀底库（共 ${libTotal.toLocaleString()} 条）`}
      extra={
        <Button
          size="small"
          onClick={() =>
            void downloadWithAuth(
              '/api/quark/library.xlsx',
              `夸克官方授权库_${dayjs().format('YYYYMMDD')}.xlsx`,
            )
          }
        >
          导出官方库
        </Button>
      }
    >
      <Space wrap style={{ marginBottom: 12 }}>
        <Select
          style={{ width: 125 }}
          value={libPlatform}
          onChange={(v) => {
            setLibPlatform(v);
            setLibPage(1);
          }}
          options={[
            { label: '全部平台', value: '' },
            { label: '抖音', value: '抖音' },
            { label: '小红书', value: '小红书' },
          ]}
        />
        <Select
          style={{ width: 125 }}
          value={libLinked}
          onChange={(v) => {
            setLibLinked(v);
            setLibPage(1);
          }}
          options={[
            { label: '全部关联', value: '' },
            { label: '已关联', value: 'linked' },
            { label: '待关联', value: 'pending' },
          ]}
        />
        <Input
          style={{ width: 250 }}
          allowClear
          prefix={<SearchOutlined />}
          value={libKeyword}
          onChange={(e) => {
            setLibKeyword(e.target.value);
            setLibPage(1);
          }}
        />
      </Space>

      <Table<QuarkAuthLibraryItem>
        size="small"
        rowKey="id"
        loading={libLoading}
        dataSource={libItems}
        pagination={{
          current: libPage,
          pageSize: 50,
          total: libTotal,
          showSizeChanger: false,
          showQuickJumper: true,
          showTotal: (t) => `共 ${t.toLocaleString()} 条`,
          onChange: (p) => setLibPage(p),
        }}
        columns={[
          {
            title: '平台',
            dataIndex: 'platform',
            width: 110,
            render: (v: string) => (
              <Space size={6} align="center">
                <PlatformLogo platform={v} size={18} />
                <span>{v || '-'}</span>
              </Space>
            ),
          },
          {
            title: '夸克名 / 外站作者',
            width: 210,
            render: (_, r) =>
              `${r.accountName || '-'} / ${r.authorName || '-'}`,
          },
          {
            title: '主页链接',
            dataIndex: 'homepage',
            ellipsis: true,
          },
          {
            title: '提交授权 / 关联时间',
            width: 220,
            render: (_, r) =>
              `${r.submitAuthAt || '-'} / ${r.linkedAt || '待关联'}`,
          },
          {
            title: '渠道结果',
            width: 115,
            render: (_, r) => (
              <Tag
                color={r.platformAuth === '授权成功' ? 'success' : 'default'}
              >
                {r.platformAuth || '授权中'}
              </Tag>
            ),
          },
          {
            title: '来源文件',
            dataIndex: 'filename',
            width: 180,
            ellipsis: true,
          },
        ]}
      />
    </Card>
  );

  const settingsSection = (
    <Row gutter={[16, 16]} align="stretch">
      <Col xs={24} xl={15}>
        <Card variant="outlined" style={{ borderRadius: 12, height: '100%' }}>
          <Flex vertical gap={20}>
            <Flex justify="space-between" align="center" wrap gap={10}>
              <Text strong style={{ fontSize: 15 }}>
                阿里 · 夸克引入准入阈值规则
              </Text>
              {headerExtra}
            </Flex>
            <Alert
              type="info"
              showIcon
              title="数值设为 0 表示不限制；规则仅作用于新提报或新导入批次，已入库历史账号不受追溯影响。"
            />
            <Row gutter={[16, 16]}>
              <Col xs={24} sm={8}>
                <div style={{ marginBottom: 6, fontWeight: 600 }}>
                  哔哩哔哩最低粉丝量
                </div>
                <InputNumber
                  style={{ width: '100%' }}
                  min={0}
                  precision={0}
                  value={rulesForm.minFollowersBilibili}
                  onChange={(v) =>
                    setRulesForm((p) => ({
                      ...p,
                      minFollowersBilibili: Number(v || 0),
                    }))
                  }
                />
              </Col>
              <Col xs={24} sm={8}>
                <div style={{ marginBottom: 6, fontWeight: 600 }}>
                  抖音最低粉丝量
                </div>
                <InputNumber
                  style={{ width: '100%' }}
                  min={0}
                  precision={0}
                  value={rulesForm.minFollowersDouyin}
                  onChange={(v) =>
                    setRulesForm((p) => ({
                      ...p,
                      minFollowersDouyin: Number(v || 0),
                    }))
                  }
                />
              </Col>
              <Col xs={24} sm={8}>
                <div style={{ marginBottom: 6, fontWeight: 600 }}>
                  小红书最低粉丝量
                </div>
                <InputNumber
                  style={{ width: '100%' }}
                  min={0}
                  precision={0}
                  value={rulesForm.minFollowersXiaohongshu}
                  onChange={(v) =>
                    setRulesForm((p) => ({
                      ...p,
                      minFollowersXiaohongshu: Number(v || 0),
                    }))
                  }
                />
              </Col>
            </Row>

            <div style={{ maxWidth: 260 }}>
              <div style={{ marginBottom: 6, fontWeight: 600 }}>
                最低有效作品数（个）
              </div>
              <InputNumber
                style={{ width: '100%' }}
                min={0}
                precision={0}
                value={rulesForm.minWorks}
                onChange={(v) =>
                  setRulesForm((p) => ({
                    ...p,
                    minWorks: Number(v || 0),
                  }))
                }
              />
            </div>

            <div>
              <Button
                type="primary"
                loading={rulesSaving}
                onClick={async () => {
                  setRulesSaving(true);
                  try {
                    await quarkApi.saveQuarkSettings(rulesForm);
                    message.success('账号准入阈值规则已保存');
                    await queryClient.invalidateQueries({
                      queryKey: ['quark-settings'],
                    });
                  } finally {
                    setRulesSaving(false);
                  }
                }}
              >
                保存准入规则
              </Button>
            </div>
          </Flex>
        </Card>
      </Col>

      <Col xs={24} xl={9}>
        <Card
          variant="outlined"
          style={{ borderRadius: 12, height: '100%' }}
          title="当前生效规则速览"
          extra={<Tag color="processing">自动准入拦截</Tag>}
        >
          <Flex vertical gap={12}>
            {[
              {
                label: '哔哩哔哩粉丝门槛',
                val: rulesForm.minFollowersBilibili,
                unit: '粉',
              },
              {
                label: '抖音粉丝门槛',
                val: rulesForm.minFollowersDouyin,
                unit: '粉',
              },
              {
                label: '小红书粉丝门槛',
                val: rulesForm.minFollowersXiaohongshu,
                unit: '粉',
              },
              {
                label: '最低有效作品数',
                val: rulesForm.minWorks,
                unit: '个',
              },
            ].map((item) => (
              <Flex
                key={item.label}
                justify="space-between"
                align="center"
                style={{
                  padding: '10px 12px',
                  borderRadius: 8,
                  background: token.colorFillQuaternary,
                  border: `1px solid ${token.colorSplit}`,
                }}
              >
                <Text style={{ fontSize: 13 }}>{item.label}</Text>
                <Tag
                  color={item.val > 0 ? 'blue' : 'default'}
                  style={{ margin: 0 }}
                >
                  {item.val > 0
                    ? `≥ ${item.val.toLocaleString()} ${item.unit}`
                    : '不限制'}
                </Tag>
              </Flex>
            ))}

            <div
              style={{
                padding: '10px 12px',
                borderRadius: 8,
                background: token.green1,
                border: `1px solid ${token.green3}`,
                fontSize: 12.5,
                color: token.green8,
                lineHeight: 1.6,
              }}
            >
              <b>自动拦截节点：</b>
              供应商在「账号提报」单条录入或批量上传 `.xlsx`
              工作簿时即时触发校验，未达门槛的数据将归类至「未通过明细」供下载修正。
            </div>
          </Flex>
        </Card>
      </Col>
    </Row>
  );

  const templatesSection = (
    <Row gutter={[16, 16]}>
      {templates.map((tpl) => (
        <Col xs={24} md={12} xl={8} key={tpl.kind}>
          <ProCard
            variant="outlined"
            loading={tplLoading}
            title={tpl.title}
            extra={<Tag color="blue">v{tpl.version}</Tag>}
            actions={[
              <a
                key="dl"
                onClick={() =>
                  void downloadWithAuth(
                    `/api/quark/import-templates/${tpl.kind}/download`,
                    tpl.filename,
                  )
                }
              >
                下载当前版
              </a>,
              <a
                key="edit"
                onClick={() => {
                  setEditingTpl(tpl);
                  setTplCols(tpl.columns.map((c) => withUid(c)));
                  setTplFile(null);
                }}
              >
                配置映射
              </a>,
              <Popconfirm
                key="reset"
                title="确认恢复为系统初始表头模板？"
                onConfirm={async () => {
                  await quarkApi.resetImportTemplate(tpl.kind);
                  message.success('已恢复默认模板');
                  await queryClient.invalidateQueries({
                    queryKey: ['quark-import-templates'],
                  });
                }}
              >
                <a>恢复默认</a>
              </Popconfirm>,
            ]}
          >
            <Flex vertical gap={8}>
              <Text type="secondary" style={{ fontSize: 12 }}>
                必填系统字段：{tpl.requiredFields.join('、')}
              </Text>
              <Space size={[4, 4]} wrap>
                {tpl.columns.map((c, idx) => (
                  <Tag
                    key={c.field || c.header}
                    color={
                      tpl.requiredFields.includes(c.field)
                        ? 'geekblue'
                        : undefined
                    }
                    style={{ margin: 0 }}
                  >
                    {idx + 1}. {c.header}
                  </Tag>
                ))}
              </Space>
            </Flex>
          </ProCard>
        </Col>
      ))}
    </Row>
  );

  const configSection = (
    <Flex vertical gap={14}>
      {/* 上半区：准入阈值规则（单行 4 列高密度表单） */}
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
          gap={12}
          style={{ marginBottom: 14 }}
        >
          <Space wrap size={10} align="center">
            <Text strong style={{ fontSize: 15 }}>
              阿里 · 夸克引入 · 账号准入阈值规则
            </Text>
            <Text type="secondary" style={{ fontSize: 12 }}>
              数值设为 0
              表示不限制，仅在供应商「账号提报」新录入/批量导入时即时拦截
            </Text>
          </Space>

          <Space wrap size={8}>
            {headerExtra}
            <Button
              type="primary"
              loading={rulesSaving}
              onClick={async () => {
                setRulesSaving(true);
                try {
                  await quarkApi.saveQuarkSettings(rulesForm);
                  message.success('账号准入阈值规则已保存');
                  await queryClient.invalidateQueries({
                    queryKey: ['quark-settings'],
                  });
                } finally {
                  setRulesSaving(false);
                }
              }}
            >
              保存准入规则
            </Button>
          </Space>
        </Flex>

        <Row gutter={[14, 12]}>
          {[
            {
              key: 'minFollowersBilibili' as const,
              label: '哔哩哔哩最低粉丝量',
              unit: '粉',
            },
            {
              key: 'minFollowersDouyin' as const,
              label: '抖音最低粉丝量',
              unit: '粉',
            },
            {
              key: 'minFollowersXiaohongshu' as const,
              label: '小红书最低粉丝量',
              unit: '粉',
            },
            {
              key: 'minWorks' as const,
              label: '最低有效作品数（个）',
              unit: '个',
            },
          ].map((item) => {
            const val = rulesForm[item.key] ?? 0;
            return (
              <Col xs={12} md={6} key={item.key}>
                <div
                  style={{
                    padding: '10px 12px',
                    borderRadius: 10,
                    background: token.colorFillQuaternary,
                    border: `1px solid ${token.colorSplit}`,
                  }}
                >
                  <Flex
                    justify="space-between"
                    align="center"
                    gap={6}
                    style={{ marginBottom: 6 }}
                  >
                    <Text style={{ fontSize: 12.5, fontWeight: 600 }}>
                      {item.label}
                    </Text>
                    <Tag
                      color={val > 0 ? 'blue' : 'default'}
                      style={{ margin: 0, fontSize: 11 }}
                    >
                      {val > 0
                        ? `≥ ${val.toLocaleString()} ${item.unit}`
                        : '不限制'}
                    </Tag>
                  </Flex>
                  <InputNumber
                    style={{ width: '100%' }}
                    min={0}
                    precision={0}
                    value={val}
                    onChange={(v) =>
                      setRulesForm((p) => ({
                        ...p,
                        [item.key]: Number(v || 0),
                      }))
                    }
                  />
                </div>
              </Col>
            );
          })}
        </Row>
      </Card>

      {/* 下半区：标准导入模板与表头映射 */}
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
          <Space size={8} wrap>
            <Text strong style={{ fontSize: 15 }}>
              标准导入模板与表头映射（{templates.length} 套）
            </Text>
            <Text type="secondary" style={{ fontSize: 12 }}>
              支持自定义各环节 Excel
              表头列名映射与版本发布，点击「恢复默认」可回退系统内置结构
            </Text>
          </Space>
        </Flex>
        {templatesSection}
      </Card>
    </Flex>
  );

  const databankSection = (
    <Card
      size="small"
      variant="outlined"
      style={{ borderRadius: 12 }}
      styles={{ body: { padding: '14px 18px' } }}
    >
      {/* 顶栏第一行：切换底库视角 + 内联核心体量标签 + 右侧操作按钮 */}
      <Flex
        justify="space-between"
        align="center"
        wrap
        gap={12}
        style={{ marginBottom: 12 }}
      >
        <Space wrap size={10} align="center">
          <FilterTabs<'history' | 'library'>
            nowrap
            value={databankTab}
            showCounts={false}
            items={[
              { key: 'history', label: '历史查重底库' },
              { key: 'library', label: '夸克官方授权库' },
            ]}
            onChange={setDatabankTab}
          />

          {databankTab === 'history' ? (
            <Space size={6} wrap>
              <Tag color="blue" style={{ margin: 0, borderRadius: 999 }}>
                有效历史 {(accSummary?.historyRowCount ?? 0).toLocaleString()}{' '}
                条
              </Tag>
              <Tag style={{ margin: 0, borderRadius: 999 }}>
                唯一查重键 {(accSummary?.dedupKeyCount ?? 0).toLocaleString()}{' '}
                个
              </Tag>
            </Space>
          ) : (
            <Tag color="blue" style={{ margin: 0, borderRadius: 999 }}>
              官方授权沉淀 {libTotal.toLocaleString()} 条
            </Tag>
          )}
        </Space>

        {databankTab === 'history' ? (
          <Space wrap size={8}>
            <Button
              onClick={() =>
                void downloadWithAuth(
                  '/api/quark/import-templates/HISTORY/download',
                  '历史账号库导入模板.xlsx',
                )
              }
            >
              下载模板
            </Button>
            <Button
              onClick={() =>
                void downloadWithAuth(
                  '/api/quark/history-valid.xlsx',
                  '全部有效历史查重数据.xlsx',
                )
              }
            >
              导出历史数据
            </Button>
            <Button
              onClick={() =>
                void downloadWithAuth(
                  '/api/quark/rejections.xlsx?kind=HISTORY',
                  '历史库导入异常明细.xlsx',
                )
              }
            >
              下载异常明细
            </Button>
            <Button onClick={() => setDedupModalOpen(true)}>
              只读批量查重
            </Button>
            <Upload
              accept=".xlsx"
              showUploadList={false}
              disabled={histUploading}
              beforeUpload={(file) => {
                void (async () => {
                  setHistUploading(true);
                  try {
                    const b = await quarkApi.uploadQuarkAccountsWorkbook({
                      file,
                      kind: 'HISTORY',
                      orgId: 1,
                    });
                    message.success(
                      `历史库导入完成：新增有效 ${b.accepted} 条，新增查重键 ${b.keysAdded} 个`,
                    );
                    await Promise.all([
                      queryClient.invalidateQueries({
                        queryKey: ['quark-history-records'],
                      }),
                      queryClient.invalidateQueries({
                        queryKey: ['quark-accounts-summary'],
                      }),
                    ]);
                  } finally {
                    setHistUploading(false);
                  }
                })();
                return false;
              }}
            >
              <Button type="primary" loading={histUploading}>
                上传历史查重表 (.xlsx)
              </Button>
            </Upload>
          </Space>
        ) : (
          <Space wrap size={8}>
            <Upload
              accept=".xlsx,.csv"
              showUploadList={false}
              disabled={libUploading}
              beforeUpload={(file) => {
                void (async () => {
                  setLibUploading(true);
                  try {
                    const b = await quarkApi.importQuarkCustomerFile(file);
                    message.success(
                      `客户授权表同步完成：命中 ${b.matched} 条，待认领 ${b.createdCount} 条`,
                    );
                    await Promise.all([
                      queryClient.invalidateQueries({
                        queryKey: ['quark-auth-library'],
                      }),
                      queryClient.invalidateQueries({
                        queryKey: ['quark-auths'],
                      }),
                      queryClient.invalidateQueries({
                        queryKey: ['quark-summary'],
                      }),
                    ]);
                  } finally {
                    setLibUploading(false);
                  }
                })();
                return false;
              }}
            >
              <Button type="primary" loading={libUploading}>
                上传客户授权表 (.xlsx / .csv)
              </Button>
            </Upload>
            <Button
              onClick={() => {
                const p = new URLSearchParams();
                if (libPlatform) p.set('platform', libPlatform);
                if (libLinked) p.set('linked', libLinked);
                if (libChannelResult) p.set('channelResult', libChannelResult);
                if (libSubmitStart) p.set('submitStart', libSubmitStart);
                if (libSubmitEnd) p.set('submitEnd', libSubmitEnd);
                if (libLinkedStart) p.set('linkedStart', libLinkedStart);
                if (libLinkedEnd) p.set('linkedEnd', libLinkedEnd);
                if (libKeyword.trim()) p.set('keyword', libKeyword.trim());
                const qs = p.toString();
                void downloadWithAuth(
                  `/api/quark/library.xlsx${qs ? `?${qs}` : ''}`,
                  `夸克官方授权库_${dayjs().format('YYYYMMDD')}.xlsx`,
                );
              }}
            >
              导出官方库
            </Button>
          </Space>
        )}
      </Flex>

      {databankTab === 'history' ? (
        <>
          <Flex
            justify="space-between"
            align="center"
            wrap
            gap={10}
            style={{
              padding: '10px 0 12px',
              borderTop: `1px solid ${token.colorSplit}`,
            }}
          >
            <Space wrap size={8}>
              <Select
                style={{ width: 130 }}
                value={histPlatform}
                onChange={(v) => {
                  setHistPlatform(v);
                  setHistPage(1);
                }}
                options={[
                  { label: '全部平台', value: 'ALL' },
                  { label: '抖音', value: '抖音' },
                  { label: '小红书', value: '小红书' },
                  { label: '哔哩哔哩', value: 'B站' },
                ]}
              />
              <Input
                style={{ width: 260 }}
                allowClear
                placeholder="搜索昵称 / 账号 ID / 规范链接"
                prefix={<SearchOutlined />}
                value={histKeyword}
                onChange={(e) => setHistKeyword(e.target.value)}
                onPressEnter={() => {
                  setHistAppliedQ(histKeyword.trim());
                  setHistPage(1);
                }}
              />
              <Button
                type="primary"
                onClick={() => {
                  setHistAppliedQ(histKeyword.trim());
                  setHistPage(1);
                }}
              >
                查询
              </Button>
            </Space>
            <Text type="secondary" style={{ fontSize: 12.5 }}>
              共 <b>{(historyData?.total ?? 0).toLocaleString()}</b> 条记录
            </Text>
          </Flex>

          <Table<QuarkHistoryRecord>
            size="small"
            rowKey="id"
            loading={histLoading}
            dataSource={historyData?.items || []}
            pagination={{
              current: histPage,
              pageSize: 50,
              total: historyData?.total ?? 0,
              showSizeChanger: false,
              showQuickJumper: true,
              showTotal: (t) => `共 ${t.toLocaleString()} 条`,
              onChange: (p) => setHistPage(p),
            }}
            columns={[
              {
                title: '平台',
                dataIndex: 'platform',
                width: 110,
                render: (v: string) => (
                  <Space size={6} align="center">
                    <PlatformLogo platform={v} size={18} />
                    <span>{v || '-'}</span>
                  </Space>
                ),
              },
              {
                title: '账号昵称',
                dataIndex: 'nickname',
                width: 180,
                ellipsis: true,
              },
              {
                title: '账号 ID',
                dataIndex: 'accountId',
                width: 180,
                ellipsis: true,
              },
              {
                title: '规范主页链接',
                dataIndex: 'homepage',
                ellipsis: true,
                render: (v: string) =>
                  v?.startsWith('http') ? (
                    <a href={v} target="_blank" rel="noreferrer">
                      {v}
                    </a>
                  ) : (
                    v || '—'
                  ),
              },
              {
                title: '导入批次文件',
                dataIndex: 'filename',
                width: 190,
                ellipsis: true,
              },
              {
                title: '导入时间',
                dataIndex: 'createdAt',
                width: 150,
                render: (v: number) =>
                  v ? dayjs(v).format('YYYY-MM-DD HH:mm') : '-',
              },
            ]}
          />
        </>
      ) : (
        <>
          {libSummary && (
            <Flex wrap gap={8} style={{ padding: '8px 0 6px' }}>
              <Tag color="blue" style={{ margin: 0 }}>
                总档案 {libSummary.total.toLocaleString()}
              </Tag>
              <Tag color="cyan" style={{ margin: 0 }}>
                已关联 {libSummary.linkedCount.toLocaleString()}
              </Tag>
              <Tag style={{ margin: 0 }}>
                待关联 {libSummary.pendingLink.toLocaleString()}
              </Tag>
              <Tag color="success" style={{ margin: 0 }}>
                授权成功 {libSummary.authSuccess.toLocaleString()}
              </Tag>
              <Tag color="processing" style={{ margin: 0 }}>
                授权中 {libSummary.authPending.toLocaleString()}
              </Tag>
              <Tag color="error" style={{ margin: 0 }}>
                授权失败 {libSummary.authFailed.toLocaleString()}
              </Tag>
              <Tag color="warning" style={{ margin: 0 }}>
                解除授权 {libSummary.authRevoked.toLocaleString()}
              </Tag>
            </Flex>
          )}
          <Flex
            justify="space-between"
            align="center"
            wrap
            gap={10}
            style={{
              padding: '10px 0 12px',
              borderTop: `1px solid ${token.colorSplit}`,
            }}
          >
            <Space wrap size={8}>
              <Select
                style={{ width: 115 }}
                value={libPlatform}
                onChange={(v) => {
                  setLibPlatform(v);
                  setLibPage(1);
                }}
                options={[
                  { label: '全部平台', value: '' },
                  { label: '抖音', value: '抖音' },
                  { label: '小红书', value: '小红书' },
                ]}
              />
              <Select
                style={{ width: 115 }}
                value={libLinked}
                onChange={(v) => {
                  setLibLinked(v);
                  setLibPage(1);
                }}
                options={[
                  { label: '全部关联', value: '' },
                  { label: '已关联', value: 'linked' },
                  { label: '待关联', value: 'pending' },
                ]}
              />
              <Select
                style={{ width: 120 }}
                value={libChannelResult}
                onChange={(v) => {
                  setLibChannelResult(v);
                  setLibPage(1);
                }}
                options={[
                  { label: '全部结果', value: '' },
                  { label: '授权成功', value: '授权成功' },
                  { label: '授权中', value: '授权中' },
                  { label: '授权失败', value: '授权失败' },
                  { label: '解除授权', value: '解除授权' },
                ]}
              />
              <DatePicker.RangePicker
                placeholder={['提交授权起', '提交授权止']}
                value={libSubmitRange}
                onChange={(vals) => {
                  setLibSubmitRange(vals);
                  setLibPage(1);
                }}
              />
              <DatePicker.RangePicker
                placeholder={['后台关联起', '后台关联止']}
                value={libLinkedRange}
                onChange={(vals) => {
                  setLibLinkedRange(vals);
                  setLibPage(1);
                }}
              />
              <Input
                style={{ width: 220 }}
                allowClear
                placeholder="搜索夸克名 / 外站作者 / 主页"
                prefix={<SearchOutlined />}
                value={libKeyword}
                onChange={(e) => {
                  setLibKeyword(e.target.value);
                  setLibPage(1);
                }}
              />
            </Space>
            <Text type="secondary" style={{ fontSize: 12.5 }}>
              共 <b>{libTotal.toLocaleString()}</b> 条记录
            </Text>
          </Flex>

          <Table<QuarkAuthLibraryItem>
            size="small"
            rowKey="id"
            loading={libLoading}
            dataSource={libItems}
            pagination={{
              current: libPage,
              pageSize: 50,
              total: libTotal,
              showSizeChanger: false,
              showQuickJumper: true,
              showTotal: (t) => `共 ${t.toLocaleString()} 条`,
              onChange: (p) => setLibPage(p),
            }}
            columns={[
              {
                title: '平台',
                dataIndex: 'platform',
                width: 110,
                render: (v: string) => (
                  <Space size={6} align="center">
                    <PlatformLogo platform={v} size={18} />
                    <span>{v || '-'}</span>
                  </Space>
                ),
              },
              {
                title: '夸克名 / 外站作者',
                width: 210,
                render: (_, r) =>
                  `${r.accountName || '-'} / ${r.authorName || '-'}`,
              },
              {
                title: '主页链接',
                dataIndex: 'homepage',
                ellipsis: true,
              },
              {
                title: '提交授权 / 关联时间',
                width: 220,
                render: (_, r) =>
                  `${r.submitAuthAt || '-'} / ${r.linkedAt || '待关联'}`,
              },
              {
                title: '渠道结果',
                width: 115,
                render: (_, r) => (
                  <Tag
                    color={
                      r.platformAuth === '授权成功' ? 'success' : 'default'
                    }
                  >
                    {r.platformAuth || '授权中'}
                  </Tag>
                ),
              },
              {
                title: '来源文件',
                dataIndex: 'filename',
                width: 180,
                ellipsis: true,
              },
            ]}
          />
        </>
      )}
    </Card>
  );

  const inner = (
    <>
      {section === 'config' ? (
        configSection
      ) : section === 'databank' ? (
        databankSection
      ) : section === 'distribution' ? (
        distributionSection
      ) : section === 'history' ? (
        historySection
      ) : section === 'dedup_check' ? (
        dedupCheckSection
      ) : section === 'library' ? (
        librarySection
      ) : section === 'settings' ? (
        settingsSection
      ) : section === 'templates' ? (
        templatesSection
      ) : (
        <>
          <Card
            variant="outlined"
            styles={{ body: { padding: '12px 18px' } }}
            style={{ marginBottom: 16, borderRadius: 12 }}
          >
            <FilterTabs
              value={tab}
              showCounts={false}
              items={[
                { key: 'distribution', label: '客户评级校准' },
                { key: 'history', label: '历史查重库' },
                { key: 'dedup_check', label: '只读批量查重' },
                { key: 'library', label: '夸克官方授权库' },
                { key: 'settings', label: '准入规则设置' },
                { key: 'templates', label: '导入模板管理' },
              ]}
              onChange={(k) => setTab(k as QuarkDatabaseSection)}
            />
          </Card>

          <Tabs
            activeKey={tab}
            onChange={(k) => setTab(k as QuarkDatabaseSection)}
            tabBarStyle={{ display: 'none' }}
            items={[
              {
                key: 'distribution',
                label: '客户评级分发',
                children: distributionSection,
              },
              {
                key: 'history',
                label: '历史查重库',
                children: historySection,
              },
              {
                key: 'dedup_check',
                label: '批量查重（不入库）',
                children: dedupCheckSection,
              },
              {
                key: 'library',
                label: '夸克官方授权库',
                children: librarySection,
              },
              {
                key: 'settings',
                label: '准入规则设置',
                children: settingsSection,
              },
              {
                key: 'templates',
                label: '导入模板配置',
                children: templatesSection,
              },
            ]}
          />
        </>
      )}

      {/* 只读批量查重工具弹窗（不入库、全库三级键比对） */}
      <Modal
        title="只读批量查重工具（全库比对 · 不入库）"
        open={dedupModalOpen}
        width={640}
        centered
        destroyOnHidden
        footer={null}
        onCancel={() => setDedupModalOpen(false)}
      >
        <Flex vertical gap={14}>
          <Space wrap size={8}>
            <Tag color="blue" style={{ margin: 0 }}>
              在库账号 {(accSummary?.total ?? 0).toLocaleString()}
            </Tag>
            <Tag color="green" style={{ margin: 0 }}>
              历史查重库 {(accSummary?.historyRowCount ?? 0).toLocaleString()}
            </Tag>
            <Tag color="geekblue" style={{ margin: 0 }}>
              唯一查重键 {(accSummary?.dedupKeyCount ?? 0).toLocaleString()}
            </Tag>
          </Space>

          <Alert
            type="info"
            showIcon
            title="待查重 Excel 第一行需包含「主页链接」（或主页url）或「账号ID」（仅填 ID 时需同时包含「平台」列）。查重结果与命中机构将追加在原表右侧并立即下载。"
          />

          <Upload.Dragger
            accept=".xlsx"
            maxCount={1}
            fileList={
              dedupFile
                ? [{ uid: '1', name: dedupFile.name, status: 'done' }]
                : []
            }
            onChange={(info) => {
              if (info.fileList.length === 0) setDedupFile(null);
            }}
            beforeUpload={(f) => {
              setDedupFile(f);
              return false;
            }}
          >
            <p className="ant-upload-drag-icon">
              <InboxOutlined />
            </p>
            <p className="ant-upload-text">
              将待查重 .xlsx 工作簿拖至此处，或点击选择
            </p>
            <p className="ant-upload-hint">
              按「规范主页 URL → 平台 + 账号
              ID」比对全部在库及历史底库，完全只读不入库
            </p>
          </Upload.Dragger>

          <Flex justify="flex-end" gap={8}>
            <Button onClick={() => setDedupModalOpen(false)}>关闭</Button>
            <Button
              type="primary"
              disabled={!dedupFile}
              loading={dedupBusy}
              onClick={async () => {
                if (!dedupFile) return;
                setDedupBusy(true);
                try {
                  const fd = new FormData();
                  fd.append('file', dedupFile);
                  const outName = `${dedupFile.name.replace(/\.xlsx$/i, '')}（查重结果）.xlsx`;
                  await downloadPostWithAuth(
                    '/api/quark/dedup-check.xlsx',
                    fd,
                    outName,
                  );
                  message.success('查重完成，已开始下载结果表格');
                } finally {
                  setDedupBusy(false);
                }
              }}
            >
              执行只读查重并下载结果
            </Button>
          </Flex>
        </Flex>
      </Modal>

      {/* 导入模板列映射编辑抽屉 */}
      <Drawer
        title={
          editingTpl ? `配置模板表头映射：${editingTpl.title}` : '配置模板'
        }
        size={680}
        open={Boolean(editingTpl)}
        onClose={() => setEditingTpl(null)}
        extra={
          <Button
            type="primary"
            loading={tplSaving}
            onClick={async () => {
              if (!editingTpl) return;
              const trimmedCols = tplCols.map((c) => ({
                field: c.field,
                header: c.header.trim(),
              }));
              if (trimmedCols.length === 0) {
                message.error('模板至少需要保留 1 列');
                return;
              }
              const seenH = new Set<string>();
              const boundFields = new Set<string>();
              for (let i = 0; i < trimmedCols.length; i += 1) {
                const c = trimmedCols[i];
                if (!c.header) {
                  message.error(`第 ${i + 1} 列表头名称不能为空`);
                  return;
                }
                const lh = c.header.toLowerCase();
                if (seenH.has(lh)) {
                  message.error(`列名重复：${c.header}`);
                  return;
                }
                seenH.add(lh);
                if (c.field) {
                  if (boundFields.has(c.field)) {
                    message.error(`系统字段「${c.field}」不能重复绑定`);
                    return;
                  }
                  boundFields.add(c.field);
                }
              }
              const missingReq = editingTpl.requiredFields.filter(
                (rf) => !boundFields.has(rf),
              );
              if (missingReq.length > 0) {
                message.error(`缺少必填系统字段：${missingReq.join('、')}`);
                return;
              }
              setTplSaving(true);
              try {
                const res = await quarkApi.publishImportTemplate(
                  editingTpl.kind,
                  trimmedCols,
                  tplFile,
                );
                message.success(`已发布模板新版本 v${res.version}`);
                setEditingTpl(null);
                await queryClient.invalidateQueries({
                  queryKey: ['quark-import-templates'],
                });
              } finally {
                setTplSaving(false);
              }
            }}
          >
            发布新版本
          </Button>
        }
      >
        {editingTpl && (
          <Flex vertical gap={14}>
            <Flex justify="space-between" align="center" wrap gap={8}>
              <Upload
                accept=".xlsx"
                showUploadList={false}
                beforeUpload={(f) => {
                  void (async () => {
                    const res = await quarkApi.inspectImportTemplate(
                      editingTpl.kind,
                      f,
                    );
                    setTplFile(f);
                    setTplCols(res.columns.map((c) => withUid(c)));
                    message.success(
                      `已读取工作簿首行 ${res.columns.length} 列`,
                    );
                  })();
                  return false;
                }}
              >
                <Button>上传自定义空白 .xlsx 自动识别首行表头</Button>
              </Upload>
              <Button
                icon={<PlusOutlined />}
                onClick={() => {
                  setTplFile(null);
                  setTplCols((prev) => [
                    ...prev,
                    withUid({ field: '', header: '' }),
                  ]);
                }}
              >
                添加列名
              </Button>
            </Flex>

            <Flex wrap gap={6} align="center">
              <Text type="secondary" style={{ fontSize: 12 }}>
                必填字段校验：
              </Text>
              {editingTpl.requiredFields.map((rf) => {
                const bound = tplCols.some((c) => c.field === rf);
                return (
                  <Tag
                    key={rf}
                    color={bound ? 'success' : 'error'}
                    style={{ margin: 0 }}
                  >
                    {rf}
                    {bound ? ' ✓' : ' (未绑定)'}
                  </Tag>
                );
              })}
            </Flex>

            <Table<EditableTemplateColumn>
              size="small"
              rowKey="_uid"
              pagination={false}
              dataSource={tplCols}
              columns={[
                {
                  title: '序号',
                  width: 52,
                  render: (_, __, idx) => idx + 1,
                },
                {
                  title: 'Excel 表头名称',
                  render: (_, r, idx) => (
                    <Input
                      value={r.header}
                      placeholder="请输入列名"
                      onChange={(e) => {
                        const val = e.target.value;
                        setTplFile(null);
                        setTplCols((prev) =>
                          prev.map((item, i) =>
                            i === idx ? { ...item, header: val } : item,
                          ),
                        );
                      }}
                    />
                  ),
                },
                {
                  title: '绑定系统字段',
                  width: 200,
                  render: (_, r, idx) => {
                    const usedByOthers = new Set(
                      tplCols
                        .filter((_, i) => i !== idx)
                        .map((c) => c.field)
                        .filter(Boolean),
                    );
                    return (
                      <Select
                        style={{ width: '100%' }}
                        value={r.field}
                        onChange={(val) => {
                          setTplCols((prev) =>
                            prev.map((item, i) =>
                              i === idx ? { ...item, field: val } : item,
                            ),
                          );
                        }}
                        options={[
                          { label: '不绑定（忽略列）', value: '' },
                          ...editingTpl.systemFields.map((sf) => ({
                            label: editingTpl.requiredFields.includes(sf)
                              ? `${sf}（必填）`
                              : sf,
                            value: sf,
                            disabled: usedByOthers.has(sf),
                          })),
                        ]}
                      />
                    );
                  },
                },
                {
                  title: '列序 / 操作',
                  width: 112,
                  render: (_, __, idx) => (
                    <Space size={4}>
                      <Button
                        size="small"
                        type="text"
                        icon={<ArrowUpOutlined />}
                        disabled={idx === 0}
                        onClick={() => {
                          setTplFile(null);
                          setTplCols((prev) => {
                            if (idx <= 0) return prev;
                            const next = [...prev];
                            [next[idx - 1], next[idx]] = [
                              next[idx],
                              next[idx - 1],
                            ];
                            return next;
                          });
                        }}
                      />
                      <Button
                        size="small"
                        type="text"
                        icon={<ArrowDownOutlined />}
                        disabled={idx === tplCols.length - 1}
                        onClick={() => {
                          setTplFile(null);
                          setTplCols((prev) => {
                            if (idx >= prev.length - 1) return prev;
                            const next = [...prev];
                            [next[idx], next[idx + 1]] = [
                              next[idx + 1],
                              next[idx],
                            ];
                            return next;
                          });
                        }}
                      />
                      <Button
                        size="small"
                        type="text"
                        danger
                        icon={<DeleteOutlined />}
                        disabled={tplCols.length <= 1}
                        onClick={() => {
                          setTplFile(null);
                          setTplCols((prev) =>
                            prev.filter((_, i) => i !== idx),
                          );
                        }}
                      />
                    </Space>
                  ),
                },
              ]}
            />
          </Flex>
        )}
      </Drawer>
    </>
  );

  if (embedded) return inner;
  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      {inner}
    </PageContainer>
  );
};

export default QuarkDatabaseHubPage;
