import {
  InboxOutlined,
  LoadingOutlined,
  SearchOutlined,
} from '@ant-design/icons';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history } from '@umijs/max';
import {
  Alert,
  Button,
  Card,
  Checkbox,
  Collapse,
  Flex,
  Input,
  Select,
  Space,
  Table,
  Typography,
  Upload,
} from 'antd';
import dayjs from 'dayjs';
import { useRef, useState } from 'react';
import { quarkApi } from '@/services/manage/quark';
import { downloadWithAuth } from '@/services/manage/transport';
import type {
  DistributionBatch,
  DistributionImportResult,
  DistributionRow,
} from '@/services/manage/types';

interface Receipt {
  file: File;
  requestKey: string;
  storageKey: string;
}

function receiptForFile(file: File, pending?: Receipt): Receipt {
  const storageKey = `quark-rating:pending:${JSON.stringify([file.name, file.size, file.lastModified])}`;
  if (pending?.storageKey === storageKey) return { ...pending, file };
  let requestKey = crypto.getRandomValues(new Uint32Array(4)).join('-');
  try {
    requestKey = window.sessionStorage.getItem(storageKey) || requestKey;
    window.sessionStorage.setItem(storageKey, requestKey);
  } catch {
    // 浏览器禁用存储时，同一页面内的重试仍沿用批次标识。
  }
  return { file, requestKey, storageKey };
}

function clearPendingReceipt(receipt: Receipt) {
  try {
    window.sessionStorage.removeItem(receipt.storageKey);
  } catch {
    // 当前回执已由服务端确认。
  }
}

function DistributionHistory() {
  const [open, setOpen] = useState(false);
  const [keyword, setKeyword] = useState('');
  const {
    data = [],
    isLoading,
    isError,
  } = useQuery({
    queryKey: ['quark-dist-batches'],
    queryFn: quarkApi.listDistributionBatches,
    enabled: open,
  });
  const q = keyword.trim().toLowerCase();
  return (
    <Collapse
      size="small"
      onChange={(keys) => setOpen(keys.length > 0)}
      items={[
        {
          key: 'history',
          label: '导入记录',
          children: (
            <Flex vertical gap={12}>
              <Input
                aria-label="搜索导入记录"
                style={{ maxWidth: 300 }}
                allowClear
                prefix={<SearchOutlined />}
                placeholder="搜索文件名、操作人或批次号"
                value={keyword}
                onChange={(e) => setKeyword(e.target.value)}
              />
              {isError && (
                <Alert type="error" showIcon title="导入记录加载失败" />
              )}
              <Table<DistributionBatch>
                size="small"
                rowKey="id"
                loading={isLoading}
                dataSource={data.filter((b) =>
                  `${b.filename} ${b.actorName} #${b.id}`
                    .toLowerCase()
                    .includes(q),
                )}
                pagination={{ pageSize: 8 }}
                scroll={{ x: 760 }}
                columns={[
                  {
                    title: '批次',
                    dataIndex: 'id',
                    render: (v: number) => `#${v}`,
                  },
                  { title: '回执文件', dataIndex: 'filename', ellipsis: true },
                  { title: '总行数', dataIndex: 'total', align: 'right' },
                  {
                    title: '匹配 / 已同步',
                    render: (_, b) => `${b.matched} / ${b.synced}`,
                    align: 'right',
                  },
                  { title: '通过', dataIndex: 'approved', align: 'right' },
                  { title: '驳回', dataIndex: 'rejected', align: 'right' },
                  { title: '操作人', dataIndex: 'actorName' },
                  {
                    title: '同步时间',
                    render: (_, b) =>
                      dayjs(b.createdAt).format('YYYY-MM-DD HH:mm'),
                  },
                ]}
              />
            </Flex>
          ),
        },
      ]}
    />
  );
}

export default function DistributionSection() {
  const queryClient = useQueryClient();
  const [receipt, setReceipt] = useState<Receipt>();
  const [result, setResult] = useState<DistributionImportResult>();
  const [overrideIds, setOverrideIds] = useState<number[]>([]);
  const [orgId, setOrgId] = useState(0);
  const [busy, setBusy] = useState<'import' | 'confirm' | 'export'>();
  const [error, setError] = useState('');
  const locked = useRef(false);
  const refreshBatches = () => {
    for (const key of [
      'quark-dist-batches',
      'quark-accounts-list',
      'quark-accounts-summary',
      'quark-rating-history',
      'quarkDashboardAnalytics',
      'quarkSummary',
    ]) {
      void queryClient.invalidateQueries({ queryKey: [key] });
    }
  };

  async function importReceipt(next: Receipt) {
    if (locked.current) return;
    locked.current = true;
    setBusy('import');
    setError('');
    setReceipt(next);
    setResult(undefined);
    setOrgId(0);
    setOverrideIds([]);
    try {
      const match = await quarkApi.importDistributionWorkbook(
        next.file,
        next.requestKey,
      );
      if (
        !Array.isArray(match.sheets) ||
        (!match.batch && !match.rows?.length)
      ) {
        throw new Error('未收到导入结果，请重试。');
      }
      setResult(match);
      if (match.batch) {
        clearPendingReceipt(next);
        refreshBatches();
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : '导入失败，请重试');
    } finally {
      locked.current = false;
      setBusy(undefined);
    }
  }

  function beforeUpload(file: File) {
    if (!locked.current) {
      void importReceipt(
        receiptForFile(file, result?.batch ? undefined : receipt),
      );
    }
    return Upload.LIST_IGNORE;
  }

  async function confirmReceipt() {
    if (!receipt || !result || result.batch || locked.current) return;
    locked.current = true;
    setBusy('confirm');
    setError('');
    try {
      const batch = await quarkApi.confirmDistributionWorkbook(
        receipt.file,
        receipt.requestKey,
        overrideIds,
      );
      setResult({ ...result, batch, summary: batch.summary || result.summary });
      clearPendingReceipt(receipt);
      refreshBatches();
    } catch (e) {
      setError(e instanceof Error ? e.message : '确认失败，请重试');
    } finally {
      locked.current = false;
      setBusy(undefined);
    }
  }

  async function exportReceipt() {
    if (!receipt || !result?.batch || locked.current) return;
    locked.current = true;
    setBusy('export');
    setError('');
    try {
      const org = result.summary.orgStats.find((o) => o.orgId === orgId);
      await quarkApi.exportDistributionWorkbook(
        receipt.file,
        receipt.requestKey,
        overrideIds,
        orgId,
        `${org?.orgName || '全机构'}_客户评级分发表_${result.summary.currentBeijingDay}.xlsx`,
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : '导出失败，请重试');
    } finally {
      locked.current = false;
      setBusy(undefined);
    }
  }

  const importedSheets =
    result?.sheets.filter((s) => s.status === 'imported') || [];
  const skippedSheets =
    result?.sheets.filter((s) => s.status !== 'imported') || [];
  const unsynced = result?.batch
    ? result.batch.matched - result.batch.synced
    : 0;
  const historyMatches = result?.summary.historyMatchedRows ?? 0;
  const unexported = result?.batch?.skippedUnexported ?? 0;
  const keptManual = unsynced - historyMatches - unexported;
  return (
    <Card
      size="small"
      title="客户评级回执导入"
      extra={
        <Space wrap>
          <Button
            type="link"
            size="small"
            onClick={() =>
              void downloadWithAuth(
                '/api/quark/import-templates/DISTRIBUTION/download',
                '客户评级校准模板.xlsx',
              ).catch(() => {})
            }
          >
            下载模板
          </Button>
          <Button size="small" onClick={() => history.push('/quark/accounts')}>
            账号提报
          </Button>
        </Space>
      }
    >
      <Flex vertical gap={16}>
        {!result && (
          <Upload.Dragger
            aria-label="导入客户评级回执"
            accept=".xlsx"
            disabled={!!busy}
            showUploadList={false}
            multiple={false}
            beforeUpload={beforeUpload}
          >
            <p className="ant-upload-drag-icon">
              {busy ? <LoadingOutlined /> : <InboxOutlined />}
            </p>
            <p className="ant-upload-text" role="status">
              {busy && receipt
                ? `正在导入 ${receipt.file.name}`
                : '点击或拖入客户评级回执（.xlsx）'}
            </p>
            <p className="ant-upload-hint">
              自动合并符合模板的可见工作表，同步已交付账号的评级。
            </p>
          </Upload.Dragger>
        )}

        {error && (
          <Alert
            showIcon
            type="error"
            title={error}
            action={
              !result &&
              receipt &&
              !busy && (
                <Button
                  size="small"
                  onClick={() => void importReceipt(receipt)}
                >
                  重试导入
                </Button>
              )
            }
          />
        )}
        {result && receipt && (
          <Flex vertical gap={12}>
            <Flex gap={8} align="center" justify="space-between" wrap>
              <Typography.Text strong role="status">
                {result.batch ? '导入完成' : '等待确认'} · {result.filename}
              </Typography.Text>
              <Upload
                accept=".xlsx"
                disabled={!!busy}
                beforeUpload={beforeUpload}
                showUploadList={false}
              >
                <Button size="small" disabled={!!busy}>
                  {result.batch ? '导入下一份' : '更换文件'}
                </Button>
              </Upload>
            </Flex>
            <div>
              {importedSheets.length} 张工作表，共{' '}
              {result.summary.totalRows.toLocaleString()} 行。 匹配{' '}
              {result.summary.matchedRows.toLocaleString()} 行，未匹配{' '}
              {result.summary.unmatchedRows.toLocaleString()} 行。
              {result.batch && (
                <>
                  已匹配的回执中，{result.batch.synced.toLocaleString()}{' '}
                  行已同步至账号库。
                  {unsynced > 0 && <>{unsynced.toLocaleString()} 行未同步。</>}
                </>
              )}
            </div>
            <details>
              <summary style={{ cursor: 'pointer' }}>
                查看工作表和导入明细
              </summary>
              <div>
                {importedSheets
                  .map((s) => `${s.name}（${s.rows.toLocaleString()} 行）`)
                  .join('、')}
              </div>
              <div>
                审核通过 {result.summary.approvedRows} 行，审核不通过{' '}
                {result.summary.rejectedRows} 行，待定{' '}
                {result.summary.pendingRows} 行。
              </div>
              {unsynced > 0 && (
                <div>
                  未同步原因：
                  {[
                    historyMatches > 0 && `仅命中历史库 ${historyMatches} 行`,
                    unexported > 0 && `账号未交付 ${unexported} 行`,
                    keptManual > 0 && `保留人工评级 ${keptManual} 行`,
                  ]
                    .filter(Boolean)
                    .join('，')}
                  。
                </div>
              )}
            </details>
            {skippedSheets.length > 0 && (
              <Alert
                type="warning"
                showIcon
                title={`已跳过工作表：${skippedSheets
                  .map(
                    (s) =>
                      `${s.name}（${s.status === 'empty' ? '无数据' : '表头不匹配'}）`,
                  )
                  .join('、')}`}
              />
            )}
            {!result.batch && (
              <>
                <Alert
                  type="warning"
                  showIcon
                  title={`有 ${result.summary.conflictRows} 行与人工评级冲突`}
                  description="默认保留人工评级。勾选账号可用本次回执覆盖其人工评级，确认后统一同步。"
                />
                <Table<DistributionRow>
                  size="small"
                  rowKey={(row) => JSON.stringify([row.sheetName, row.rowNo])}
                  dataSource={result.rows}
                  pagination={{
                    pageSize: 10,
                    hideOnSinglePage: true,
                    showSizeChanger: false,
                  }}
                  scroll={{ x: 620 }}
                  columns={[
                    {
                      title: '来源',
                      render: (_, r) => `${r.sheetName} · 第 ${r.rowNo} 行`,
                    },
                    {
                      title: '账号',
                      render: (_, r) =>
                        [r.nickname, r.platform, r.matchedOrgName]
                          .filter(Boolean)
                          .join(' · '),
                    },
                    {
                      title: '人工评级',
                      render: (_, r) =>
                        [
                          r.currentRating?.auditStatus,
                          r.currentRating?.level,
                          r.currentRating?.rejectReason,
                          r.currentRating?.note,
                        ]
                          .filter(Boolean)
                          .join(' / ') || '—',
                    },
                    {
                      title: '回执评级',
                      render: (_, r) =>
                        [r.auditStatus, r.level, r.rejectReason, r.note]
                          .filter(Boolean)
                          .join(' / ') || '—',
                    },
                    {
                      title: '覆盖',
                      render: (_, r) => (
                        <Checkbox
                          aria-label={`覆盖 ${r.nickname} 的人工评级`}
                          checked={overrideIds.includes(r.matchedInternalId)}
                          disabled={!!busy}
                          onChange={(e) =>
                            setOverrideIds((prev) =>
                              e.target.checked
                                ? [...prev, r.matchedInternalId]
                                : prev.filter(
                                    (id) => id !== r.matchedInternalId,
                                  ),
                            )
                          }
                        />
                      ),
                    },
                  ]}
                />
                <div>
                  <Button
                    type="primary"
                    loading={busy === 'confirm'}
                    onClick={() => void confirmReceipt()}
                  >
                    确认导入
                  </Button>
                </div>
              </>
            )}
            {result.batch && result.summary.matchedRows > 0 && (
              <Space wrap>
                <Select
                  aria-label="导出机构"
                  style={{ minWidth: 190 }}
                  value={orgId}
                  disabled={!!busy}
                  onChange={setOrgId}
                  options={[
                    {
                      value: 0,
                      label: `全部已匹配机构（${result.summary.matchedRows}）`,
                    },
                    ...result.summary.orgStats.map((o) => ({
                      value: o.orgId,
                      label: `${o.orgName}（${o.total}）`,
                    })),
                  ]}
                />
                <Button
                  loading={busy === 'export'}
                  onClick={() => void exportReceipt()}
                >
                  导出分发表
                </Button>
              </Space>
            )}
          </Flex>
        )}
        <DistributionHistory />
      </Flex>
    </Card>
  );
}
