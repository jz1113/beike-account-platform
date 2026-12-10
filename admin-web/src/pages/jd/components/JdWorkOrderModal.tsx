import { useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '@umijs/max';
import {
  Alert,
  App,
  Button,
  Flex,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
  Table,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import dayjs from 'dayjs';
import React, { useMemo, useRef, useState } from 'react';
import { toSafeHttpUrl } from '@/utils/safeUrl';

const { Text } = Typography;

/** 单次批量派发上限（与后端 maxWorkOrderBatchSize 保持一致） */
const MAX_BATCH_SIZE = 200;

const ASPECT_OPTIONS = ['9:16 竖屏', '16:9 横屏', '3:4 竖版', '1:1 方版'];

export interface BizWorkOrder {
  id: number;
  bizLine: string;
  orgId: number;
  orgName: string;
  assigneeUserId: number;
  title: string;
  skuId?: string;
  productName?: string;
  productUrl?: string;
  category?: string;
  durationSec?: number;
  aspectRatio?: string;
  status: 'open' | 'delivered' | 'approved';
  deliveredRecordId?: string;
  createdBy: string;
  createdAt: number;
  updatedAt: number;
}

interface ApiEnvelope<T> {
  success: boolean;
  data: T;
  errorMessage?: string;
  msg?: string;
}

interface ParsedRow {
  line: number;
  title: string;
  skuId: string;
  productName: string;
  productUrl: string;
}

const STATUS_META: Record<string, { label: string; color: string }> = {
  open: { label: '待创作投递', color: 'processing' },
  delivered: { label: '已投递待质检', color: 'warning' },
  approved: { label: '质检通过', color: 'success' },
};

/**
 * 解析多行粘贴文本：每行「标题,SKU,商品名称,链接」，支持中英文逗号与制表符（从 Excel 复制）。
 * 链接中若含逗号，第 4 段之后会被拼回。
 */
export function parseWorkOrderLines(raw: string): {
  rows: ParsedRow[];
  errors: string[];
} {
  const rows: ParsedRow[] = [];
  const errors: string[] = [];
  raw.split(/\r?\n/).forEach((text, idx) => {
    const line = text.trim();
    if (!line) return;
    const parts = line.split(/[,，\t]/).map((p) => p.trim());
    const title = parts[0] || '';
    const skuId = parts[1] || '';
    const productName = parts[2] || '';
    const productUrl = parts.slice(3).join(',').trim();
    if (!title) {
      errors.push(`第 ${idx + 1} 行缺少标题`);
      return;
    }
    if (!skuId) {
      errors.push(`第 ${idx + 1} 行缺少商品 SKU`);
      return;
    }
    rows.push({ line: idx + 1, title, skuId, productName, productUrl });
  });
  return { rows, errors };
}

function newIdempotencyKey(): string {
  return `wo-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
}

interface JdWorkOrderModalProps {
  open: boolean;
  onClose: () => void;
  /** 当前京东业务线 */
  bizLine: 'jd_graphic' | 'jd_video';
  /** 可派发的合作供应商机构（来自业务线供应商列表） */
  orgs: Array<{ id: number; name: string }>;
}

const JdWorkOrderModal: React.FC<JdWorkOrderModalProps> = ({
  open,
  onClose,
  bizLine,
  orgs,
}) => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const isVideo = bizLine === 'jd_video';

  const [activeTab, setActiveTab] = useState<'list' | 'create'>('list');
  const [statusFilter, setStatusFilter] = useState<string>('');
  const [keyword, setKeyword] = useState<string>('');

  const [targetOrgId, setTargetOrgId] = useState<number>(0);
  const [rawText, setRawText] = useState<string>('');
  const [category, setCategory] = useState<string>('');
  const [durationSec, setDurationSec] = useState<number>(30);
  const [aspectRatio, setAspectRatio] = useState<string>(ASPECT_OPTIONS[0]);
  const [submitting, setSubmitting] = useState(false);
  // 同一份内容重试提交沿用同一幂等键，防止网络抖动导致重复派单
  const idemKeyRef = useRef<string>('');

  const { data: orders = [], isFetching } = useQuery({
    queryKey: ['biz-work-orders', bizLine, statusFilter, keyword],
    queryFn: async () => {
      const res = await request<ApiEnvelope<BizWorkOrder[]>>(
        '/api/biz/work-orders',
        {
          params: {
            bizLine,
            status: statusFilter || undefined,
            keyword: keyword.trim() || undefined,
            limit: 500,
          },
        },
      );
      return res.data || [];
    },
    enabled: open,
  });

  const parsed = useMemo(() => parseWorkOrderLines(rawText), [rawText]);

  const resetIdemKey = () => {
    idemKeyRef.current = '';
  };

  const handleSubmit = async () => {
    if (parsed.errors.length > 0) {
      message.error(parsed.errors[0]);
      return;
    }
    if (parsed.rows.length === 0) {
      message.warning('请先粘贴至少一行工单内容');
      return;
    }
    if (parsed.rows.length > MAX_BATCH_SIZE) {
      message.error(`单次最多派发 ${MAX_BATCH_SIZE} 条，请分批提交`);
      return;
    }
    if (!idemKeyRef.current) {
      idemKeyRef.current = newIdempotencyKey();
    }
    setSubmitting(true);
    try {
      const res = await request<ApiEnvelope<{ created: number }>>(
        '/api/biz/work-orders/batch',
        {
          method: 'POST',
          data: {
            bizLine,
            orgId: targetOrgId || 0,
            idempotencyKey: idemKeyRef.current,
            items: parsed.rows.map((r) => ({
              title: r.title,
              skuId: r.skuId,
              productName: r.productName,
              productUrl: r.productUrl,
              category: category.trim(),
              durationSec: isVideo ? durationSec : 0,
              aspectRatio: isVideo ? aspectRatio : '',
            })),
          },
        },
      );
      message.success(
        `已派发 ${res.data?.created ?? parsed.rows.length} 条工单`,
      );
      resetIdemKey();
      setRawText('');
      setActiveTab('list');
      await queryClient.invalidateQueries({ queryKey: ['biz-work-orders'] });
    } finally {
      setSubmitting(false);
    }
  };

  const columns: ColumnsType<BizWorkOrder> = [
    {
      title: '工单标题',
      dataIndex: 'title',
      key: 'title',
      ellipsis: true,
      render: (v: string, r) => (
        <div>
          <div style={{ fontWeight: 500 }}>{v}</div>
          <Text type="secondary" style={{ fontSize: 12 }}>
            #{r.id}
          </Text>
        </div>
      ),
    },
    {
      title: 'SKU / 商品',
      key: 'sku',
      width: 200,
      render: (_, r) => {
        const safeProductUrl = toSafeHttpUrl(r.productUrl);
        return (
          <div>
            {r.skuId ? (
              <Text code>{r.skuId}</Text>
            ) : (
              <Text type="secondary">-</Text>
            )}
            <div style={{ fontSize: 12 }}>
              {safeProductUrl ? (
                <a
                  href={safeProductUrl}
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  {r.productName || '商品链接'}
                </a>
              ) : (
                <Text type="secondary">{r.productName || '-'}</Text>
              )}
            </div>
          </div>
        );
      },
    },
    {
      title: '派发对象',
      key: 'org',
      width: 130,
      render: (_, r) =>
        r.orgName ? r.orgName : <Text type="secondary">内部创作</Text>,
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      width: 120,
      render: (v: string) => {
        const m = STATUS_META[v] || { label: v, color: 'default' };
        return <Tag color={m.color}>{m.label}</Tag>;
      },
    },
    {
      title: '回填稿件',
      dataIndex: 'deliveredRecordId',
      key: 'record',
      width: 90,
      render: (v?: string) => (v ? <Text code>#{v}</Text> : '-'),
    },
    {
      title: '派发时间',
      dataIndex: 'createdAt',
      key: 'createdAt',
      width: 140,
      render: (v: number) => dayjs(v).format('MM-DD HH:mm'),
    },
  ];

  const listTab = (
    <div>
      <Flex gap={8} wrap="wrap" style={{ marginBottom: 12 }}>
        <Select
          value={statusFilter}
          onChange={setStatusFilter}
          style={{ width: 150 }}
          options={[
            { label: '全部状态', value: '' },
            { label: '待创作投递', value: 'open' },
            { label: '已投递待质检', value: 'delivered' },
            { label: '质检通过', value: 'approved' },
          ]}
        />
        <Input.Search
          allowClear
          style={{ width: 240 }}
          placeholder="搜标题 / SKU / 商品 / 机构"
          onSearch={(v) => setKeyword(v)}
        />
      </Flex>
      <Table<BizWorkOrder>
        size="small"
        rowKey="id"
        loading={isFetching}
        columns={columns}
        dataSource={orders}
        pagination={{ pageSize: 8, showTotal: (t) => `共 ${t} 条工单` }}
      />
    </div>
  );

  const createTab = (
    <div>
      <Alert
        type="info"
        showIcon
        style={{ marginBottom: 12 }}
        title={`每行一条，格式：标题,SKU,商品名称,链接（单次最多 ${MAX_BATCH_SIZE} 条）`}
        description="可直接从 Excel 复制粘贴（制表符分隔）；派发后，创作空间会按工单自动带出 SKU 与商品信息，投递成功后工单自动回填稿件并进入待质检。"
      />
      <Flex gap={8} wrap="wrap" style={{ marginBottom: 12 }}>
        <Select
          value={targetOrgId}
          onChange={(v) => {
            setTargetOrgId(v);
            resetIdemKey();
          }}
          style={{ width: 220 }}
          options={[
            { label: '本业务线内部创作', value: 0 },
            ...orgs.map((o) => ({ label: `供应商 · ${o.name}`, value: o.id })),
          ]}
        />
        <Input
          allowClear
          style={{ width: 160 }}
          placeholder="商品类目（可选）"
          value={category}
          onChange={(e) => {
            setCategory(e.target.value);
            resetIdemKey();
          }}
        />
        {isVideo && (
          <>
            <Space size={4}>
              <InputNumber
                min={1}
                max={600}
                value={durationSec}
                onChange={(v) => {
                  setDurationSec(Number(v) || 30);
                  resetIdemKey();
                }}
              />
              <Text type="secondary">秒</Text>
            </Space>
            <Select
              value={aspectRatio}
              onChange={(v) => {
                setAspectRatio(v);
                resetIdemKey();
              }}
              style={{ width: 130 }}
              options={ASPECT_OPTIONS.map((a) => ({ label: a, value: a }))}
            />
          </>
        )}
      </Flex>
      <Input.TextArea
        rows={9}
        value={rawText}
        onChange={(e) => {
          setRawText(e.target.value);
          resetIdemKey();
        }}
        placeholder={
          '示例：\n夏季防晒霜种草,100012345678,某品牌防晒霜 50ml,https://item.jd.com/100012345678.html\n运动水杯测评,100087654321,大容量运动水杯'
        }
      />
      <Flex justify="space-between" align="center" style={{ marginTop: 12 }}>
        <Space size={12}>
          <Text type="secondary">
            已识别 <b>{parsed.rows.length}</b> 条有效工单
          </Text>
          {parsed.errors.length > 0 && (
            <Text type="danger">
              {parsed.errors[0]}
              {parsed.errors.length > 1
                ? `（另有 ${parsed.errors.length - 1} 处问题）`
                : ''}
            </Text>
          )}
        </Space>
        <Button
          type="primary"
          loading={submitting}
          disabled={parsed.rows.length === 0 || parsed.errors.length > 0}
          onClick={() => void handleSubmit()}
        >
          批量派发工单
        </Button>
      </Flex>
    </div>
  );

  return (
    <Modal
      title={`批量工单派发 · ${isVideo ? '京东视频' : '京东图文'}`}
      open={open}
      onCancel={onClose}
      footer={null}
      width={920}
      destroyOnHidden
    >
      <Tabs
        activeKey={activeTab}
        onChange={(k) => setActiveTab(k as 'list' | 'create')}
        items={[
          { key: 'list', label: '工单列表', children: listTab },
          { key: 'create', label: '批量派发', children: createTab },
        ]}
      />
    </Modal>
  );
};

export default JdWorkOrderModal;
