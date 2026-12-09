import {
  CalendarOutlined,
  CheckCircleOutlined,
  DownloadOutlined,
  EyeOutlined,
  InboxOutlined,
  WarningOutlined,
} from '@ant-design/icons';
import {
  Alert,
  App,
  Button,
  Checkbox,
  DatePicker,
  Flex,
  Input,
  Modal,
  Space,
  Spin,
  Table,
  Tabs,
  Tag,
  Tooltip,
  Typography,
  Upload,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useState } from 'react';
import { jdApi } from '@/services/manage/jd';
import { downloadWithAuth } from '@/services/manage/transport';
import type {
  JdSkuImportCommitResponse,
  JdSkuImportPreviewResponse,
  JdSkuImportPreviewRow,
} from '@/services/manage/types';

const { Text } = Typography;

export interface JdSkuImportReceipt extends JdSkuImportCommitResponse {
  filename: string;
  autoCollectPending: boolean;
}

interface JdSkuImportModalProps {
  open: boolean;
  defaultAssignDate?: string;
  effectiveAnchorDate?: string;
  canAutoCollect?: boolean;
  onClose: () => void;
  onImported: (receipt: JdSkuImportReceipt) => void;
}

function extractDateFromFilename(filename: string): string {
  const full = filename.match(/(20\d{2})[-/.年](\d{1,2})[-/.月](\d{1,2})/);
  if (full) {
    const candidate = `${full[1]}-${full[2].padStart(2, '0')}-${full[3].padStart(2, '0')}`;
    if (dayjs(candidate, 'YYYY-MM-DD', true).isValid()) return candidate;
  }
  const compact = filename.match(/(20\d{2})(0[1-9]|1[0-2])([0-2]\d|3[01])/);
  if (compact) {
    const candidate = `${compact[1]}-${compact[2]}-${compact[3]}`;
    if (dayjs(candidate, 'YYYY-MM-DD', true).isValid()) return candidate;
  }
  const shortMatch = filename.match(
    /(?:^|[^\d])(0?[1-9]|1[0-2])[-/.月](0?[1-9]|[12]\d|3[01])(?:日|$|[^\d])/,
  );
  if (shortMatch) {
    const year = dayjs().year();
    const candidate = `${year}-${shortMatch[1].padStart(2, '0')}-${shortMatch[2].padStart(2, '0')}`;
    if (dayjs(candidate, 'YYYY-MM-DD', true).isValid()) return candidate;
  }
  return '';
}

function calcLocalCycleCoord(assignDate: string, anchorDate?: string) {
  const d = dayjs(assignDate, 'YYYY-MM-DD').startOf('day');
  const anchor = dayjs(anchorDate || assignDate, 'YYYY-MM-DD').startOf('day');
  const offset = d.diff(anchor, 'day');
  const bucket = Math.floor(offset / 3);
  const start = anchor.add(bucket * 3, 'day');
  const end = start.add(2, 'day');
  const nodeIndex = bucket + 1;
  const dayInNode = offset - bucket * 3 + 1;
  return {
    nodeLabel:
      nodeIndex >= 1 ? `第 ${nodeIndex} 节点` : `前置第 ${1 - nodeIndex} 节点`,
    nodeRange: `${start.format('MM.DD')} - ${end.format('MM.DD')}`,
    dayInNode,
  };
}

export const JdSkuImportModal: React.FC<JdSkuImportModalProps> = ({
  open,
  defaultAssignDate,
  effectiveAnchorDate,
  canAutoCollect = true,
  onClose,
  onImported,
}) => {
  const { message } = App.useApp();
  const [importTab, setImportTab] = useState<'file' | 'paste'>('file');
  const [assignDate, setAssignDate] = useState<string>(
    defaultAssignDate || dayjs().format('YYYY-MM-DD'),
  );
  const [dateTouched, setDateTouched] = useState(false);
  const [importFile, setImportFile] = useState<File | null>(null);
  const [importText, setImportText] = useState('');
  const [previewData, setPreviewData] =
    useState<JdSkuImportPreviewResponse | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);
  const [previewError, setPreviewError] = useState('');
  const [importing, setImporting] = useState(false);
  const [autoCollect, setAutoCollect] = useState(true);

  useEffect(() => {
    if (open) {
      setAssignDate(defaultAssignDate || dayjs().format('YYYY-MM-DD'));
      setDateTouched(false);
    }
  }, [open, defaultAssignDate]);

  const resetModal = () => {
    setImportFile(null);
    setImportText('');
    setPreviewData(null);
    setPreviewError('');
    setDateTouched(false);
  };

  const runPreviewFile = async (file: File, targetDate: string) => {
    setPreviewLoading(true);
    setPreviewError('');
    try {
      const res = await jdApi.previewJdSkusFile(file, targetDate);
      setPreviewData(res);
      if (res.totalRows > 200) {
        setAutoCollect(false);
      }
    } catch (err) {
      setPreviewData(null);
      setPreviewError(
        err instanceof Error ? err.message : '表格预解析失败，请检查表头格式',
      );
    } finally {
      setPreviewLoading(false);
    }
  };

  const runPreviewText = async (targetDate = assignDate) => {
    if (!importText.trim()) {
      message.warning('请先粘贴需要解析的 SKU 表格行');
      return;
    }
    setPreviewLoading(true);
    setPreviewError('');
    try {
      const res = await jdApi.previewJdSkusText(importText, targetDate);
      setPreviewData(res);
      if (res.totalRows > 200) {
        setAutoCollect(false);
      }
    } catch (err) {
      setPreviewData(null);
      setPreviewError(
        err instanceof Error ? err.message : '文本预解析失败，请核对格式',
      );
    } finally {
      setPreviewLoading(false);
    }
  };

  const handleDateChange = (nextDate: string) => {
    setAssignDate(nextDate);
    setDateTouched(true);
    if (importTab === 'file' && importFile) {
      void runPreviewFile(importFile, nextDate);
    } else if (importTab === 'paste' && importText.trim() && previewData) {
      void runPreviewText(nextDate);
    }
  };

  const handleConfirmImport = async () => {
    setImporting(true);
    try {
      let res: JdSkuImportCommitResponse;
      let label = `${assignDate} 粘贴导表`;
      if (importTab === 'file') {
        if (!importFile) {
          message.warning('请先选择 .xlsx 或 .csv 表格文件');
          return;
        }
        label = importFile.name;
        res = await jdApi.importJdSkusFile(importFile, assignDate);
      } else {
        if (!importText.trim()) {
          message.warning('请先粘贴 SKU 行数据');
          return;
        }
        res = await jdApi.importJdSkusText(importText, assignDate);
      }
      resetModal();
      onClose();
      onImported({
        ...res,
        filename: label,
        autoCollectPending: canAutoCollect && autoCollect,
      });
    } catch (err) {
      message.error(err instanceof Error ? err.message : '导入 SKU 分配表失败');
    } finally {
      setImporting(false);
    }
  };

  const localCoord = useMemo(
    () => calcLocalCycleCoord(assignDate, effectiveAnchorDate),
    [assignDate, effectiveAnchorDate],
  );
  const shownNodeLabel = previewData?.nodeLabel || localCoord.nodeLabel;
  const shownNodeRange = previewData?.nodeRange || localCoord.nodeRange;
  const shownDayInNode = previewData?.dayInNode || localCoord.dayInNode;

  return (
    <Modal
      centered
      width={880}
      title="按日导入京东 SKU 分配表（每个表属于一天 · 每三天一个交付节点）"
      open={open}
      confirmLoading={importing}
      okText={
        previewData
          ? `确认入库至 ${assignDate}（新增 ${previewData.willCreate} · 更新 ${previewData.willUpdate}）`
          : `确认导入至 ${assignDate}`
      }
      okButtonProps={{
        disabled:
          importing ||
          previewLoading ||
          (importTab === 'file' ? !importFile : !importText.trim()),
      }}
      destroyOnHidden
      onCancel={() => {
        resetModal();
        onClose();
      }}
      onOk={() => void handleConfirmImport()}
    >
      <Flex vertical gap={12}>
        {/* 日表归属与三天节点实时绑定条 */}
        <Flex
          justify="space-between"
          align="center"
          wrap="wrap"
          gap={10}
          style={{
            padding: '10px 14px',
            borderRadius: 10,
            background: '#f8fafc',
            border: '1px solid #e2e8f0',
          }}
        >
          <Space wrap size={8}>
            <CalendarOutlined style={{ color: '#2563eb' }} />
            <Text strong style={{ fontSize: 13 }}>
              本表所属日期（每日一表）：
            </Text>
            <DatePicker
              allowClear={false}
              value={dayjs(assignDate, 'YYYY-MM-DD')}
              onChange={(d) => {
                if (d) handleDateChange(d.format('YYYY-MM-DD'));
              }}
            />
            <Tag color="geekblue" style={{ margin: 0 }}>
              {shownNodeLabel}（{shownNodeRange} · 第 {shownDayInNode} 天 D
              {shownDayInNode}）
            </Tag>
          </Space>
          <Button
            size="small"
            icon={<DownloadOutlined />}
            onClick={() =>
              void downloadWithAuth(
                '/api/jd/graphic/skus/template.xlsx',
                '京东图文SKU分配导入模板.xlsx',
              )
            }
          >
            下载标准 6 列模板
          </Button>
        </Flex>

        <Text type="secondary" style={{ fontSize: 12 }}>
          支持 5 列或标准 6 列：一级分类 / 二级分类 / 三级分类 / 商品sku编号 /
          Sku名称 / [可选]缺口（或缺少条数 / 还缺 / 待制作 / 最大可制作，亦支持
          目标篇数+已产出篇数自动算差额；导入缺多少条即生成多少条，单日上限 5
          条，显式缺 0 条自动跳过）
        </Text>

        <Tabs
          activeKey={importTab}
          onChange={(k) => {
            setImportTab(k as 'file' | 'paste');
            setPreviewData(null);
            setPreviewError('');
          }}
          items={[
            {
              key: 'file',
              label: '上传 .xlsx / .csv 分配表（选中即预览）',
              children: (
                <Upload.Dragger
                  accept=".xlsx,.csv"
                  maxCount={1}
                  fileList={
                    importFile
                      ? [{ uid: '1', name: importFile.name, status: 'done' }]
                      : []
                  }
                  beforeUpload={(f) => {
                    let targetDate = assignDate;
                    if (!dateTouched && !defaultAssignDate) {
                      const detected = extractDateFromFilename(f.name);
                      if (detected) {
                        targetDate = detected;
                        setAssignDate(detected);
                      }
                    }
                    setImportFile(f);
                    void runPreviewFile(f, targetDate);
                    return false;
                  }}
                  onChange={(info) => {
                    if (info.fileList.length === 0) {
                      setImportFile(null);
                      setPreviewData(null);
                      setPreviewError('');
                    }
                  }}
                  onRemove={() => {
                    setImportFile(null);
                    setPreviewData(null);
                    setPreviewError('');
                  }}
                >
                  <p className="ant-upload-drag-icon">
                    <InboxOutlined />
                  </p>
                  <p className="ant-upload-text">
                    点击或拖拽每日分配表（如《12.01分配.xlsx》）到此区域
                  </p>
                  <p className="ant-upload-hint">
                    支持自动识别文件名中的日期、缺口/还缺/待制作列及目标-已产差额（缺多少条即生成多少条，0
                    缺口自动跳过）、=quot 公式编码剥离与超过 5 条上限截断
                  </p>
                </Upload.Dragger>
              ),
            },
            {
              key: 'paste',
              label: '从 Excel 复制粘贴多行',
              children: (
                <Flex vertical gap={8}>
                  <Input.TextArea
                    rows={5}
                    value={importText}
                    onChange={(e) => {
                      setImportText(e.target.value);
                      setPreviewData(null);
                      setPreviewError('');
                    }}
                    placeholder="直接从 Excel 复制粘贴多行（支持制表符或逗号分隔），例：&#10;电脑、办公	外设产品	扩展坞	100007751145	华为 MateDock 3 扩展坞	2"
                  />
                  <Flex justify="end">
                    <Button
                      size="small"
                      icon={<EyeOutlined />}
                      loading={previewLoading}
                      onClick={() => void runPreviewText(assignDate)}
                    >
                      立即预解析校验（不写库）
                    </Button>
                  </Flex>
                </Flex>
              ),
            },
          ]}
        />

        {previewError && <Alert type="error" showIcon title={previewError} />}

        {previewLoading && (
          <Flex
            vertical
            justify="center"
            align="center"
            gap={10}
            style={{ padding: 24 }}
          >
            <Spin />
            <Text type="secondary" style={{ fontSize: 12.5 }}>
              正在预解析表格并执行 SOP 校验...
            </Text>
          </Flex>
        )}

        {previewData && !previewLoading && (
          <Flex vertical gap={10}>
            <Alert
              type={previewData.riskCount > 0 ? 'warning' : 'success'}
              showIcon
              icon={
                previewData.riskCount > 0 ? (
                  <WarningOutlined />
                ) : (
                  <CheckCircleOutlined />
                )
              }
              title={
                <Space wrap size={6}>
                  <span>
                    预解析完成（{previewData.assignDate || assignDate}）：有效
                    SKU <b>{previewData.totalRows}</b> 条
                  </span>
                  <Tag color="blue" style={{ margin: 0 }}>
                    预计新增 {previewData.willCreate}
                  </Tag>
                  <Tag color="cyan" style={{ margin: 0 }}>
                    预计更新 {previewData.willUpdate}
                  </Tag>
                  <Tag color="geekblue" style={{ margin: 0 }}>
                    合计产能槽位 {previewData.totalSlots} 条
                  </Tag>
                  {previewData.clampedCount > 0 && (
                    <Tag color="orange" style={{ margin: 0 }}>
                      超 5 条限流修正 {previewData.clampedCount} 条
                    </Tag>
                  )}
                  {previewData.riskCount > 0 && (
                    <Tag color="error" style={{ margin: 0 }}>
                      SOP 禁做类目预警 {previewData.riskCount} 条
                    </Tag>
                  )}
                  {(previewData.zeroShortfallSkipped || 0) > 0 && (
                    <Tag color="default" style={{ margin: 0 }}>
                      跳过不缺稿(0条) {previewData.zeroShortfallSkipped}
                    </Tag>
                  )}
                  {previewData.skipped > 0 && (
                    <Tag style={{ margin: 0 }}>
                      跳过无效/重复行 {previewData.skipped}
                    </Tag>
                  )}
                </Space>
              }
            />

            <Table<JdSkuImportPreviewRow>
              size="small"
              rowKey="rowNo"
              pagination={false}
              scroll={{ y: 220 }}
              dataSource={previewData.preview}
              columns={[
                {
                  title: '#',
                  dataIndex: 'rowNo',
                  width: 48,
                },
                {
                  title: '入库方式',
                  width: 78,
                  render: (_, r) =>
                    r.action === 'create' ? (
                      <Tag color="blue" style={{ margin: 0 }}>
                        新增
                      </Tag>
                    ) : (
                      <Tag color="default" style={{ margin: 0 }}>
                        更新
                      </Tag>
                    ),
                },
                {
                  title: 'SKU 编号',
                  dataIndex: 'skuId',
                  width: 138,
                  render: (v: string) => <Text code>{v}</Text>,
                },
                {
                  title: '商品名称与类目',
                  render: (_, r) => (
                    <div style={{ lineHeight: 1.35 }}>
                      <div style={{ fontWeight: 500 }}>
                        {r.skuName || '（未填商品名）'}
                      </div>
                      <Text type="secondary" style={{ fontSize: 11.5 }}>
                        {[r.catL1, r.catL2, r.catL3]
                          .filter(Boolean)
                          .join(' / ') || '未指定分类'}
                      </Text>
                      {r.forbiddenRisk && (
                        <div style={{ color: '#cf1322', fontSize: 11.5 }}>
                          {r.forbiddenRisk}
                        </div>
                      )}
                    </div>
                  ),
                },
                {
                  title: '可制作数',
                  width: 96,
                  render: (_, r) =>
                    r.clamped ? (
                      <Tooltip
                        title={`表格原值 ${r.rawMaxCount}，按 SOP 上限已自动钳制为 ${r.maxCount}`}
                      >
                        <Tag color="orange" style={{ margin: 0 }}>
                          {r.rawMaxCount} → {r.maxCount} 条
                        </Tag>
                      </Tooltip>
                    ) : (
                      <Tag color="geekblue" style={{ margin: 0 }}>
                        {r.maxCount} 条
                      </Tag>
                    ),
                },
              ]}
            />
            {previewData.totalRows > previewData.preview.length && (
              <Text type="secondary" style={{ fontSize: 12 }}>
                预览展示前 {previewData.preview.length} 条，确认后将全量导入{' '}
                {previewData.totalRows} 条有效 SKU。
              </Text>
            )}
          </Flex>
        )}

        {canAutoCollect && (
          <Checkbox
            checked={autoCollect}
            onChange={(e) => setAutoCollect(e.target.checked)}
          >
            入库后自动尝试采集前 10 条「待采商详」SKU（需已配置万邦采集凭据）
          </Checkbox>
        )}
      </Flex>
    </Modal>
  );
};
