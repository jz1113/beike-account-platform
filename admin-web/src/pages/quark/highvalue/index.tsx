import { CopyOutlined, InboxOutlined, SearchOutlined } from '@ant-design/icons';
import { PageContainer } from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history, useAccess, useModel } from '@umijs/max';
import {
  Alert,
  App,
  Button,
  Card,
  Drawer,
  Empty,
  Flex,
  Input,
  Modal,
  Popconfirm,
  Segmented,
  Select,
  Space,
  Table,
  Tag,
  Timeline,
  Typography,
  theme,
  Upload,
} from 'antd';
import dayjs from 'dayjs';
import React, { useMemo, useState } from 'react';
import { PlatformLogo } from '@/components';
import { FilterTabs } from '@/components/FilterTabs';
import { quarkApi } from '@/services/manage/quark';
import { downloadWithAuth } from '@/services/manage/transport';
import type {
  QuarkBatchException,
  QuarkBatchItem,
  QuarkHighValueItem,
} from '@/services/manage/types';

const { Text } = Typography;
const { TextArea } = Input;

const LEVEL_TAG_COLORS: Record<string, string> = {
  S: 'gold',
  A: 'blue',
  B: 'green',
  C: 'default',
  D: 'red',
};

const QuarkHighValuePage: React.FC = () => {
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();
  const { initialState } = useModel('@@initialState');
  const currentUser = initialState?.currentUser as
    | (API.CurrentUser & { orgName?: string })
    | undefined;

  const [statusFilter, setStatusFilter] = useState<
    'all' | 'unassigned' | 'assigned'
  >('all');
  const [platform, setPlatform] = useState('');
  const [levelFilter, setLevelFilter] = useState('');
  const [orgFilter, setOrgFilter] = useState<number>(0);
  const [keyword, setKeyword] = useState('');
  const [selectedRowKeys, setSelectedRowKeys] = useState<React.Key[]>([]);
  const [inlineAssignOrgId, setInlineAssignOrgId] = useState<
    number | undefined
  >(undefined);
  const [inlineBusy, setInlineBusy] = useState(false);

  // 导入弹窗（仅贝壳内部可见）
  const [importOpen, setImportOpen] = useState(false);
  const [importMode, setImportMode] = useState<'text' | 'file'>('text');
  const [batchText, setBatchText] = useState('');
  const [importFile, setImportFile] = useState<File | null>(null);
  const [importOrgId, setImportOrgId] = useState<number>(0);
  const [importNote, setImportNote] = useState('');
  const [importing, setImporting] = useState(false);

  // 派单弹窗（仅贝壳内部可见）
  const [assignIds, setAssignIds] = useState<number[]>([]);
  const [assignOrgId, setAssignOrgId] = useState<number | undefined>(undefined);
  const [assignNote, setAssignNote] = useState('');
  const [assigning, setAssigning] = useState(false);

  // 导入结果回执与批次抽屉
  const [hvReceipt, setHvReceipt] = useState<{
    batchId?: number;
    imported: number;
    created?: number;
    updated: number;
    rejected: number;
    exceptions: QuarkBatchException[];
  } | null>(null);
  const [batchesDrawerOpen, setBatchesDrawerOpen] = useState(false);

  // 流转时间轴抽屉
  const [detailItem, setDetailItem] = useState<QuarkHighValueItem | null>(null);

  const { data: orgs = [] } = useQuery({
    queryKey: ['quark-orgs'],
    queryFn: () => quarkApi.listQuarkOrgs(),
  });

  const supplierOrgs = useMemo(
    () => orgs.filter((o) => o.kind === 'SUPPLIER' && o.active),
    [orgs],
  );

  const {
    data: rawItems = [],
    isLoading,
    isError: hvError,
    error: hvErrObj,
    refetch: refetchHv,
  } = useQuery({
    queryKey: ['quark-high-value'],
    queryFn: () => quarkApi.listQuarkHighValue(),
  });

  const { data: hvBatches = [], isLoading: hvBatchesLoading } = useQuery({
    queryKey: ['quark-hv-batches'],
    queryFn: () => quarkApi.listQuarkBatches('HIGH_VALUE'),
    enabled: batchesDrawerOpen && access.canQuarkInternalAudit,
  });

  const { data: events = [] } = useQuery({
    queryKey: ['quark-hv-events', detailItem?.id],
    queryFn: () => quarkApi.listQuarkHighValueEvents(detailItem?.id || 0),
    enabled: Boolean(detailItem?.id),
  });

  const levelOptions = useMemo(() => {
    const set = new Set<string>();
    for (const item of rawItems) {
      const lvl = item.accountLevel?.trim();
      if (lvl) set.add(lvl);
    }
    return Array.from(set).sort((a, b) => a.localeCompare(b, 'zh-CN'));
  }, [rawItems]);

  const scopedItems = useMemo(() => {
    const q = keyword.trim().toLowerCase();
    return rawItems.filter((item) => {
      if (
        !access.isSupplier &&
        orgFilter > 0 &&
        item.assignedOrgId !== orgFilter
      ) {
        return false;
      }
      if (platform && item.platform !== platform) return false;
      if (levelFilter && (item.accountLevel || '').trim() !== levelFilter) {
        return false;
      }
      if (
        q &&
        !`${item.nickname} ${item.externalId} ${item.homepage} ${item.assignedSupplier} ${item.accountLevel || ''}`
          .toLowerCase()
          .includes(q)
      ) {
        return false;
      }
      return true;
    });
  }, [rawItems, access.isSupplier, orgFilter, platform, levelFilter, keyword]);

  const counts = useMemo(() => {
    let assigned = 0;
    let unassigned = 0;
    for (const r of scopedItems) {
      if (r.assignedOrgId > 0) assigned++;
      else unassigned++;
    }
    return { total: scopedItems.length, assigned, unassigned };
  }, [scopedItems]);

  const filteredItems = useMemo(() => {
    if (access.isSupplier || statusFilter === 'all') return scopedItems;
    return scopedItems.filter((item) =>
      statusFilter === 'unassigned'
        ? item.assignedOrgId <= 0
        : item.assignedOrgId > 0,
    );
  }, [scopedItems, access.isSupplier, statusFilter]);

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['quark-high-value'] }),
      queryClient.invalidateQueries({ queryKey: ['novel-dashboard-stats'] }),
    ]);
  };

  const copyText = async (val: string, tip: string) => {
    if (!val) return;
    await navigator.clipboard.writeText(val);
    message.success(`${tip}已复制`);
  };

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      {access.isSupplier && (
        <Alert
          type="info"
          showIcon
          style={{ marginBottom: 14 }}
          title="以下为平台派发给贵机构跟进建联的高价值达人账号，达成授权意向后请前往「夸克授权」登记授权档案。"
        />
      )}

      {hvReceipt && (
        <Alert
          type={hvReceipt.rejected > 0 ? 'warning' : 'success'}
          showIcon
          closable={{ onClose: () => setHvReceipt(null) }}
          style={{ marginBottom: 14 }}
          title={
            <Flex justify="space-between" align="center" wrap gap={8}>
              <span>
                高价值账号导入完成：新增{' '}
                <b>{hvReceipt.created ?? hvReceipt.imported}</b> 条，更新{' '}
                <b>{hvReceipt.updated}</b> 条，异常{' '}
                <b style={{ color: token.red8 }}>{hvReceipt.rejected}</b> 条。
              </span>
              {hvReceipt.rejected > 0 && hvReceipt.batchId && (
                <Button
                  size="small"
                  danger
                  onClick={() =>
                    void downloadWithAuth(
                      `/api/quark/batches/${hvReceipt.batchId}/exceptions.xlsx`,
                      `高价值导入异常明细_${hvReceipt.batchId}.xlsx`,
                    )
                  }
                >
                  下载异常明细
                </Button>
              )}
            </Flex>
          }
          description={
            hvReceipt.exceptions.length > 0 ? (
              <div
                style={{
                  fontSize: 12,
                  color: token.colorTextSecondary,
                  marginTop: 4,
                }}
              >
                前 {Math.min(3, hvReceipt.exceptions.length)} 条异常示例：
                {hvReceipt.exceptions
                  .slice(0, 3)
                  .map((e) => `第${e.rowNo}行(${e.reason})`)
                  .join('；')}
              </div>
            ) : undefined
          }
        />
      )}

      <Card
        variant="outlined"
        styles={{ body: { padding: '14px 18px' } }}
        style={{ marginBottom: 16, borderRadius: 12 }}
      >
        <Flex
          justify="space-between"
          align="center"
          wrap
          gap={12}
          style={{ marginBottom: 12 }}
        >
          {!access.isSupplier ? (
            <FilterTabs<'all' | 'unassigned' | 'assigned'>
              nowrap
              value={statusFilter}
              items={[
                { key: 'all', label: '全部', count: counts.total },
                {
                  key: 'unassigned',
                  label: '待派单',
                  count: counts.unassigned,
                },
                { key: 'assigned', label: '已派单', count: counts.assigned },
              ]}
              onChange={setStatusFilter}
            />
          ) : (
            <Tag
              color="gold"
              style={{
                fontSize: 13,
                padding: '6px 14px',
                borderRadius: 9,
                margin: 0,
              }}
            >
              {currentUser?.orgName || '本机构'}获派高价值达人：
              {filteredItems.length.toLocaleString()} 位
            </Tag>
          )}

          <Space wrap>
            <Button
              style={{ height: 36, borderRadius: 9 }}
              onClick={() => {
                const qs = new URLSearchParams();
                if (!access.isSupplier && statusFilter !== 'all')
                  qs.set('status', statusFilter);
                if (!access.isSupplier && orgFilter > 0)
                  qs.set('orgId', String(orgFilter));
                if (platform) qs.set('platform', platform);
                if (levelFilter) qs.set('level', levelFilter);
                if (keyword.trim()) qs.set('keyword', keyword.trim());
                void downloadWithAuth(
                  `/api/quark/high-value.xlsx?${qs.toString()}`,
                  `高价值账号名单_${dayjs().format('YYYYMMDD')}.xlsx`,
                );
              }}
            >
              导出名单
            </Button>

            {access.canQuarkInternalAudit && (
              <>
                <Button
                  style={{ height: 36, borderRadius: 9 }}
                  onClick={() => setBatchesDrawerOpen(true)}
                >
                  导入记录
                </Button>
                <Button
                  style={{ height: 36, borderRadius: 9 }}
                  onClick={() =>
                    void downloadWithAuth(
                      '/api/quark/import-templates/HIGH_VALUE/download',
                      '高价值账号导入模板.xlsx',
                    )
                  }
                >
                  下载模板
                </Button>
                <Button
                  type="primary"
                  style={{
                    height: 36,
                    borderRadius: 9,
                  }}
                  onClick={() => {
                    setBatchText('');
                    setImportFile(null);
                    setImportOrgId(0);
                    setImportNote('');
                    setImportOpen(true);
                  }}
                >
                  导入高价值账号
                </Button>
              </>
            )}
          </Space>
        </Flex>

        <Flex
          justify="space-between"
          align="center"
          wrap
          gap={10}
          style={{ paddingTop: 12, borderTop: `1px solid ${token.colorSplit}` }}
        >
          <Space wrap size={8}>
            <Input
              style={{ width: 250, height: 36 }}
              allowClear
              placeholder="搜索达人昵称 / 主页链接 / 外站 ID"
              prefix={
                <SearchOutlined style={{ color: token.colorTextSecondary }} />
              }
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
            />
            <Select
              style={{ width: 125, height: 36 }}
              value={platform}
              onChange={setPlatform}
              options={[
                { label: '全部平台', value: '' },
                { label: '抖音', value: '抖音' },
                { label: '小红书', value: '小红书' },
                { label: '哔哩哔哩', value: 'B站' },
              ]}
            />
            <Select
              style={{ width: 125, height: 36 }}
              value={levelFilter}
              onChange={setLevelFilter}
              options={[
                { label: '全部等级', value: '' },
                ...levelOptions.map((lvl) => ({ label: lvl, value: lvl })),
              ]}
            />
            {!access.isSupplier && (
              <Select
                style={{ width: 165, height: 36 }}
                value={orgFilter}
                onChange={setOrgFilter}
                options={[
                  { label: '全部派单机构', value: 0 },
                  ...supplierOrgs.map((o) => ({ label: o.name, value: o.id })),
                ]}
              />
            )}
            {(keyword ||
              platform ||
              levelFilter ||
              orgFilter > 0 ||
              statusFilter !== 'all') && (
              <Button
                style={{ height: 36, borderRadius: 9 }}
                onClick={() => {
                  setKeyword('');
                  setPlatform('');
                  setLevelFilter('');
                  setOrgFilter(0);
                  setStatusFilter('all');
                }}
              >
                重置
              </Button>
            )}
          </Space>
          <Text type="secondary" style={{ fontSize: 13 }}>
            共 <b>{filteredItems.length.toLocaleString()}</b> 个高价值账号
          </Text>
        </Flex>

        {/* 对标原版勾选内联批量派单条 */}
        {access.canQuarkInternalAudit && selectedRowKeys.length > 0 && (
          <Flex
            justify="space-between"
            align="center"
            wrap
            gap={10}
            style={{
              marginTop: 12,
              padding: '10px 14px',
              borderRadius: 10,
              background: token.blue1,
              border: `1px solid ${token.blue3}`,
            }}
          >
            <Space wrap size={10}>
              <Text strong style={{ color: token.blue8 }}>
                已选中 {selectedRowKeys.length} 个高价值账号
              </Text>
              <Select
                style={{ width: 190 }}
                placeholder="选择目标合作供应商"
                value={inlineAssignOrgId}
                onChange={setInlineAssignOrgId}
                options={supplierOrgs.map((o) => ({
                  label: o.name,
                  value: o.id,
                }))}
              />
              <Button
                type="primary"
                loading={inlineBusy}
                onClick={async () => {
                  const targetId = inlineAssignOrgId || supplierOrgs[0]?.id;
                  if (!targetId) {
                    message.warning('请先选择目标供应商机构');
                    return;
                  }
                  setInlineBusy(true);
                  try {
                    const targetOrg = supplierOrgs.find(
                      (o) => o.id === targetId,
                    );
                    await quarkApi.assignQuarkHighValue({
                      ids: selectedRowKeys.map(Number),
                      orgId: targetId,
                      supplierName: targetOrg?.name,
                    });
                    message.success(
                      `已下发 ${selectedRowKeys.length} 个账号至「${targetOrg?.name || ''}」`,
                    );
                    setSelectedRowKeys([]);
                    await refreshAll();
                  } finally {
                    setInlineBusy(false);
                  }
                }}
              >
                下发 / 改派到供应商
              </Button>
              <Popconfirm
                title={`确认收回选中的 ${selectedRowKeys.length} 个账号至待派单池？`}
                onConfirm={async () => {
                  setInlineBusy(true);
                  try {
                    await quarkApi.assignQuarkHighValue({
                      ids: selectedRowKeys.map(Number),
                      orgId: 0,
                      note: '批量收回待重新分配',
                    });
                    setSelectedRowKeys([]);
                    message.success('已收回至待派单池');
                    await refreshAll();
                  } finally {
                    setInlineBusy(false);
                  }
                }}
              >
                <Button loading={inlineBusy}>批量收回</Button>
              </Popconfirm>
            </Space>
            <a onClick={() => setSelectedRowKeys([])}>取消选择</a>
          </Flex>
        )}
      </Card>

      <Card variant="outlined" style={{ borderRadius: 12 }}>
        {hvError ? (
          <Alert
            type="error"
            showIcon
            title="高价值账号池加载失败"
            description={
              hvErrObj instanceof Error
                ? hvErrObj.message
                : '请检查网络或重新登录后重试'
            }
            action={
              <Button size="small" onClick={() => void refetchHv()}>
                重试
              </Button>
            }
          />
        ) : (
          <Table<QuarkHighValueItem>
            rowKey="id"
            loading={isLoading}
            dataSource={filteredItems}
            rowSelection={
              access.canQuarkInternalAudit
                ? {
                    selectedRowKeys,
                    onChange: setSelectedRowKeys,
                  }
                : undefined
            }
            pagination={{ pageSize: 24, showSizeChanger: true }}
            locale={{
              emptyText: (
                <Empty
                  description={
                    access.isSupplier
                      ? '当前暂无派发给贵机构的高价值账号'
                      : '暂无高价值账号，可点击右上角导入'
                  }
                />
              ),
            }}
            columns={[
              {
                title: '高价值达人 / 平台',
                width: 260,
                render: (_, r) => (
                  <Space size={10}>
                    <PlatformLogo platform={r.platform} size={34} />
                    <div>
                      <Text strong>{r.nickname}</Text>
                      <div
                        style={{
                          fontSize: 12,
                          color: token.colorTextSecondary,
                        }}
                      >
                        {r.platform}
                        {r.externalId ? (
                          <>
                            {' · '}
                            {r.externalId}{' '}
                            <CopyOutlined
                              style={{ cursor: 'pointer' }}
                              onClick={() =>
                                void copyText(r.externalId, '达人 ID')
                              }
                            />
                          </>
                        ) : null}
                      </div>
                    </div>
                  </Space>
                ),
              },
              {
                title: '等级',
                dataIndex: 'accountLevel',
                width: 96,
                render: (v: string) => {
                  const lvl = v?.trim();
                  if (!lvl) return '—';
                  const color = LEVEL_TAG_COLORS[lvl.toUpperCase()] || 'gold';
                  return (
                    <Tag color={color} style={{ margin: 0, fontWeight: 600 }}>
                      {lvl}
                    </Tag>
                  );
                },
              },
              {
                title: '规范主页链接',
                dataIndex: 'homepage',
                ellipsis: true,
                render: (v: string) =>
                  v?.startsWith('http') ? (
                    <Space size={6}>
                      <a href={v} target="_blank" rel="noreferrer">
                        打开主页
                      </a>
                      <a onClick={() => void copyText(v, '主页链接')}>复制</a>
                    </Space>
                  ) : (
                    v || '-'
                  ),
              },
              ...(!access.isSupplier
                ? [
                    {
                      title: '当前派单归属机构',
                      width: 170,
                      render: (_: unknown, r: QuarkHighValueItem) =>
                        r.assignedOrgId > 0 ? (
                          <Tag color="cyan">
                            {r.assignedSupplier || `机构#${r.assignedOrgId}`}
                          </Tag>
                        ) : (
                          <Tag>待派单</Tag>
                        ),
                    },
                  ]
                : []),
              {
                title: '派单 / 更新时间',
                width: 150,
                render: (_, r) =>
                  dayjs(r.assignedAt || r.updatedAt).format('YYYY-MM-DD HH:mm'),
              },
              {
                title: '备注',
                dataIndex: 'note',
                width: 160,
                ellipsis: true,
                render: (v: string) => v || '—',
              },
              {
                title: '操作',
                width: access.isSupplier ? 130 : 210,
                render: (_, r) =>
                  access.isSupplier ? (
                    <a onClick={() => history.push('/quark/auth')}>
                      去登记授权
                    </a>
                  ) : (
                    <Space size={10}>
                      <a
                        onClick={() => {
                          setAssignIds([r.id]);
                          setAssignOrgId(
                            r.assignedOrgId || supplierOrgs[0]?.id,
                          );
                          setAssignNote(r.note || '');
                        }}
                      >
                        {r.assignedOrgId > 0 ? '改派' : '派单'}
                      </a>
                      {r.assignedOrgId > 0 && (
                        <Popconfirm
                          title="确认收回该高价值账号？"
                          onConfirm={async () => {
                            await quarkApi.assignQuarkHighValue({
                              ids: [r.id],
                              orgId: 0,
                              note: '收回重新分配',
                            });
                            message.success('已收回');
                            await refreshAll();
                          }}
                        >
                          <a>收回</a>
                        </Popconfirm>
                      )}
                      <a onClick={() => setDetailItem(r)}>轨迹</a>
                      {access.canDeleteData && (
                        <Popconfirm
                          title="确认从高价值池移除？"
                          onConfirm={async () => {
                            await quarkApi.deleteQuarkHighValue(r.id);
                            message.success('已移除');
                            await refreshAll();
                          }}
                        >
                          <a style={{ color: token.red8 }}>删除</a>
                        </Popconfirm>
                      )}
                    </Space>
                  ),
              },
            ]}
          />
        )}
      </Card>

      {/* 导入高价值账号弹窗（双模式：文本粘贴 / Excel/CSV 文件） */}
      <Modal
        centered
        destroyOnHidden
        title="导入高价值目标账号"
        open={importOpen}
        confirmLoading={importing}
        onCancel={() => setImportOpen(false)}
        okText="确认导入"
        onOk={async () => {
          setImporting(true);
          try {
            const targetOrg = supplierOrgs.find((o) => o.id === importOrgId);
            const res = await quarkApi.importQuarkHighValue({
              file: importMode === 'file' ? importFile : null,
              batchText: importMode === 'text' ? batchText : undefined,
              assignedOrgId: importOrgId || undefined,
              assignedSupplier: targetOrg?.name,
              note: importNote,
            });
            setHvReceipt({
              batchId: res.batchId,
              imported: res.imported,
              created: res.created,
              updated: res.updated,
              rejected: res.rejected,
              exceptions: res.exceptions || [],
            });
            message.success(
              `导入完成：新增 ${res.created ?? res.imported} 条，更新 ${res.updated} 条，异常 ${res.rejected} 条`,
            );
            setImportOpen(false);
            await refreshAll();
          } finally {
            setImporting(false);
          }
        }}
      >
        <Flex vertical gap={14}>
          <Flex justify="space-between" align="center">
            <Segmented
              value={importMode}
              onChange={(v) => setImportMode(v as 'text' | 'file')}
              options={[
                { label: '多行文本粘贴', value: 'text' },
                { label: '表格导入 (.xlsx/.csv)', value: 'file' },
              ]}
            />
            <Button
              size="small"
              type="link"
              onClick={() =>
                void downloadWithAuth(
                  '/api/quark/import-templates/HIGH_VALUE/download',
                  '高价值账号导入模板.xlsx',
                )
              }
            >
              下载导入模板
            </Button>
          </Flex>

          {importMode === 'text' ? (
            <div>
              <div
                style={{
                  marginBottom: 4,
                  fontSize: 12.5,
                  color: token.colorTextSecondary,
                }}
              >
                每行一条，格式：账号昵称 + 空格/制表符/逗号 +
                完整主页链接（可选第 3 列：等级）
              </div>
              <TextArea
                rows={6}
                value={batchText}
                onChange={(e) => setBatchText(e.target.value)}
              />
            </div>
          ) : (
            <Upload.Dragger
              accept=".xlsx,.csv"
              maxCount={1}
              fileList={
                importFile
                  ? [{ uid: '1', name: importFile.name, status: 'done' }]
                  : []
              }
              onChange={(info) => {
                if (info.fileList.length === 0) setImportFile(null);
              }}
              beforeUpload={(f) => {
                setImportFile(f);
                return false;
              }}
            >
              <p className="ant-upload-drag-icon">
                <InboxOutlined />
              </p>
              <p className="ant-upload-text">点击或拖拽 .xlsx / .csv 文件</p>
            </Upload.Dragger>
          )}

          <div>
            <div style={{ marginBottom: 4, fontSize: 13 }}>
              导入时直接派单给合作供应商机构（选填，留空则进入待派单池）
            </div>
            <Select
              style={{ width: '100%' }}
              value={importOrgId}
              onChange={setImportOrgId}
              options={[
                { label: '暂不派单（留入待派单池）', value: 0 },
                ...supplierOrgs.map((o) => ({ label: o.name, value: o.id })),
              ]}
            />
          </div>

          <Space.Compact style={{ width: '100%' }}>
            <Space.Addon>派单备注</Space.Addon>
            <Input
              value={importNote}
              onChange={(e) => setImportNote(e.target.value)}
            />
          </Space.Compact>
        </Flex>
      </Modal>

      {/* 单条 / 批量派单改派弹窗 */}
      <Modal
        centered
        destroyOnHidden
        title={`派发高价值账号给供应商（共 ${assignIds.length} 个）`}
        open={assignIds.length > 0}
        confirmLoading={assigning}
        onCancel={() => setAssignIds([])}
        okText="确认派单"
        onOk={async () => {
          if (!assignOrgId) {
            message.warning('请选择接收派单的供应商机构');
            return;
          }
          setAssigning(true);
          try {
            const targetOrg = supplierOrgs.find((o) => o.id === assignOrgId);
            await quarkApi.assignQuarkHighValue({
              ids: assignIds,
              orgId: assignOrgId,
              supplierName: targetOrg?.name,
              note: assignNote,
            });
            message.success('派单已完成，供应商登录后即可看到该名单');
            setAssignIds([]);
            setSelectedRowKeys([]);
            await refreshAll();
          } finally {
            setAssigning(false);
          }
        }}
      >
        <Flex vertical gap={14}>
          <div>
            <div style={{ marginBottom: 4, fontSize: 13 }}>目标供应商机构</div>
            <Select
              style={{ width: '100%' }}
              value={assignOrgId}
              onChange={setAssignOrgId}
              options={supplierOrgs.map((o) => ({
                label: o.name,
                value: o.id,
              }))}
            />
          </div>
          <Space.Compact style={{ width: '100%' }}>
            <Space.Addon>建联要求备注</Space.Addon>
            <Input
              value={assignNote}
              onChange={(e) => setAssignNote(e.target.value)}
            />
          </Space.Compact>
        </Flex>
      </Modal>

      {/* 流转轨迹抽屉 */}
      <Drawer
        title={detailItem ? `派单流转记录：${detailItem.nickname}` : '流转记录'}
        size={460}
        open={Boolean(detailItem)}
        onClose={() => setDetailItem(null)}
      >
        {events.length === 0 ? (
          <Empty description="暂无流转记录" />
        ) : (
          <Timeline
            items={events.map((ev) => ({
              key: ev.id,
              children: (
                <div>
                  <Text strong>{ev.action}</Text> ·{' '}
                  <Text type="secondary">
                    {ev.actorName} ({dayjs(ev.createdAt).format('MM-DD HH:mm')})
                  </Text>
                  <div
                    style={{ fontSize: 12, color: token.colorTextSecondary }}
                  >
                    {ev.fromOrg || '未分配'} → {ev.toOrg || '待派单池'}
                    {ev.note ? `（${ev.note}）` : ''}
                  </div>
                </div>
              ),
            }))}
          />
        )}
      </Drawer>

      {/* 高价值导入历史批次抽屉 */}
      <Drawer
        title="高价值导入历史批次与异常记录"
        size="large"
        open={batchesDrawerOpen}
        onClose={() => setBatchesDrawerOpen(false)}
      >
        <Table<QuarkBatchItem>
          rowKey="id"
          size="small"
          loading={hvBatchesLoading}
          dataSource={hvBatches}
          pagination={{ pageSize: 12 }}
          locale={{ emptyText: <Empty description="暂无高价值导入批次" /> }}
          columns={[
            {
              title: '批次',
              width: 72,
              render: (_, r) => <Text strong>#{r.id}</Text>,
            },
            {
              title: '文件名 / 机构',
              ellipsis: true,
              render: (_, r) => (
                <div>
                  <Text strong>{r.filename}</Text>
                  <div
                    style={{ fontSize: 12, color: token.colorTextSecondary }}
                  >
                    {r.supplierName || '未预设派单'} · {r.operatorName || '-'} ·{' '}
                    {dayjs(r.createdAt).format('MM-DD HH:mm')}
                  </div>
                </div>
              ),
            },
            {
              title: '更新 / 新增 / 异常',
              width: 145,
              align: 'right',
              render: (_, r) => (
                <Space size={4}>
                  <Tag color="blue" style={{ margin: 0 }}>
                    {r.matched}
                  </Tag>
                  <Tag color="success" style={{ margin: 0 }}>
                    {r.createdCount}
                  </Tag>
                  <Tag
                    color={r.rejected > 0 ? 'error' : 'default'}
                    style={{ margin: 0 }}
                  >
                    {r.rejected}
                  </Tag>
                </Space>
              ),
            },
            {
              title: '操作',
              width: 90,
              render: (_, r) =>
                r.rejected > 0 ? (
                  <a
                    style={{ color: token.red8 }}
                    onClick={() =>
                      void downloadWithAuth(
                        `/api/quark/batches/${r.id}/exceptions.xlsx`,
                        `高价值异常明细_${r.id}.xlsx`,
                      )
                    }
                  >
                    异常明细
                  </a>
                ) : (
                  <Text type="secondary">全部入库</Text>
                ),
            },
          ]}
        />
      </Drawer>
    </PageContainer>
  );
};

export default QuarkHighValuePage;
