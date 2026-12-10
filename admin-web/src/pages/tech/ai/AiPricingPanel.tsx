import {
  EditOutlined,
  RiseOutlined,
  SearchOutlined,
  SettingOutlined,
} from '@ant-design/icons';
import {
  ModalForm,
  ProFormDigit,
  ProFormSelect,
  ProFormSwitch,
} from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Card,
  Descriptions,
  Flex,
  Input,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import React, { useMemo, useState } from 'react';
import { AiVendorLogo } from '@/components';
import { requestCreatorAdminJson } from '@/services/creatorAdminApi';

interface PricingSettingDTO {
  pointsPerYuan: number;
  usdToCnyRate: number;
  minMarginBp: number;
  strategy: string;
  costAveragingMode: string;
  lowBalanceCents: number;
}

interface PricingModelItemDTO {
  modelId: string;
  name: string;
  vendor: string;
  modality: string;
  billing: string;
  unit: string;
  pricePoints: number;
  priceInPoints: number;
  priceOutPoints: number;
  priceCnyYuan: number;
  avgCostCnyYuan: number;
  avgMarginPercent: number;
  suggestedPoints?: number;
  boundChannelCount: number;
  status: string;
  enabled: boolean;
  archived?: boolean;
}

const { Text } = Typography;

const MODALITY_LABELS: Record<string, { label: string; color: string }> = {
  multimodal: { label: '多模态对话', color: 'blue' },
  image: { label: '图像生成', color: 'purple' },
  video: { label: '视频生成', color: 'magenta' },
  voice: { label: '语音音频', color: 'cyan' },
};

const STATUS_META: Record<string, { label: string; color: string }> = {
  healthy: { label: '健康盈利', color: 'success' },
  partial_risk: { label: '部分渠道偏低', color: 'warning' },
  low_margin: { label: '毛利偏低', color: 'warning' },
  loss: { label: '存在倒挂', color: 'error' },
  unconfigured: { label: '未绑渠道', color: 'default' },
};

export const AiPricingPanel: React.FC = () => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [modality, setModality] = useState<string>('all');
  const [keyword, setKeyword] = useState('');
  const [settingModalOpen, setSettingModalOpen] = useState(false);
  const [editingModel, setEditingModel] = useState<PricingModelItemDTO | null>(
    null,
  );
  const [autoRaising, setAutoRaising] = useState(false);
  const [savingIds, setSavingIds] = useState<Set<string>>(() => new Set());

  const { data, isLoading, isError, refetch } = useQuery({
    queryKey: ['tech-ai-pricing'],
    queryFn: () =>
      requestCreatorAdminJson<{
        setting: PricingSettingDTO;
        models: PricingModelItemDTO[];
      }>('/api/admin/pricing'),
  });

  const setting = data?.setting;
  const models = data?.models || [];

  const filteredModels = useMemo(() => {
    const q = keyword.trim().toLowerCase();
    return models.filter((m) => {
      if (m.archived) return false;
      if (modality !== 'all' && m.modality !== modality) return false;
      if (!q) return true;
      return (
        m.modelId.toLowerCase().includes(q) ||
        (m.name || '').toLowerCase().includes(q) ||
        (m.vendor || '').toLowerCase().includes(q)
      );
    });
  }, [models, modality, keyword]);

  const handleToggleEnabled = async (
    row: PricingModelItemDTO,
    enabled: boolean,
  ) => {
    if (savingIds.has(row.modelId)) return;
    setSavingIds((prev) => {
      const next = new Set(prev);
      next.add(row.modelId);
      return next;
    });
    try {
      const targetUrl = row.modelId.includes('/')
        ? `/api/admin/pricing/models/_?modelId=${encodeURIComponent(row.modelId)}`
        : `/api/admin/pricing/models/${encodeURIComponent(row.modelId)}`;
      await requestCreatorAdminJson(targetUrl, {
        method: 'PUT',
        body: JSON.stringify({ modelId: row.modelId, enabled }),
      });
      message.success(
        enabled ? `已上架「${row.modelId}」` : `已下架「${row.modelId}」`,
      );
      await queryClient.invalidateQueries({ queryKey: ['tech-ai-pricing'] });
    } catch (err) {
      message.error(err instanceof Error ? err.message : '更新状态失败');
    } finally {
      setSavingIds((prev) => {
        const next = new Set(prev);
        next.delete(row.modelId);
        return next;
      });
    }
  };

  const handleAutoRaise = async () => {
    setAutoRaising(true);
    try {
      const res = await requestCreatorAdminJson<{ updatedCount: number }>(
        '/api/admin/pricing/auto-raise',
        { method: 'POST', body: '{}' },
      );
      message.success(`已自动上调 ${res.updatedCount || 0} 个低毛利/倒挂模型`);
      await queryClient.invalidateQueries({ queryKey: ['tech-ai-pricing'] });
    } catch (err) {
      message.error(err instanceof Error ? err.message : '自动提价失败');
    } finally {
      setAutoRaising(false);
    }
  };

  const columns: ColumnsType<PricingModelItemDTO> = [
    {
      title: '模型 ID / 名称',
      dataIndex: 'modelId',
      width: 240,
      render: (_, r) => (
        <Space size={8}>
          <AiVendorLogo
            vendor={r.vendor || r.modelId}
            modelId={r.modelId}
            size={24}
            useModelLogo
          />
          <div>
            <Text strong style={{ fontSize: 13 }}>
              {r.modelId}
            </Text>
            {r.name && r.name !== r.modelId && (
              <div
                style={{
                  fontSize: 11.5,
                  color: 'var(--ant-color-text-secondary)',
                }}
              >
                {r.name}
              </div>
            )}
          </div>
        </Space>
      ),
    },
    {
      title: '模态',
      dataIndex: 'modality',
      width: 110,
      render: (val: string) => {
        const meta = MODALITY_LABELS[val] || { label: val, color: 'default' };
        return (
          <Tag color={meta.color} style={{ margin: 0 }}>
            {meta.label}
          </Tag>
        );
      },
    },
    {
      title: '积分售价（内部/用户扣费）',
      key: 'price',
      width: 220,
      render: (_, r) =>
        r.billing === 'token' ? (
          <Text style={{ fontSize: 12.5 }}>
            输入 <b>{r.priceInPoints}</b> · 输出 <b>{r.priceOutPoints}</b> 积分/
            {r.unit || '1M tokens'}
          </Text>
        ) : (
          <Text style={{ fontSize: 12.5 }}>
            <b>{r.pricePoints}</b> 积分 / {r.unit || '次'}
          </Text>
        ),
    },
    {
      title: '均成本 / 毛利率',
      key: 'margin',
      width: 165,
      render: (_, r) => {
        const st = STATUS_META[r.status] || STATUS_META.unconfigured;
        const avgCost = Number(r.avgCostCnyYuan);
        const avgMargin = Number(r.avgMarginPercent);
        return (
          <Space size={6} wrap>
            <Tag color={st.color} style={{ margin: 0 }}>
              {st.label}
            </Tag>
            {r.boundChannelCount > 0 && (
              <Text type="secondary" style={{ fontSize: 12 }}>
                {Number.isFinite(avgCost) ? `¥${avgCost.toFixed(3)}` : '—'} ·{' '}
                {Number.isFinite(avgMargin) ? `${avgMargin.toFixed(1)}%` : '—'}
              </Text>
            )}
          </Space>
        );
      },
    },
    {
      title: '广场启用',
      dataIndex: 'enabled',
      width: 90,
      align: 'center',
      render: (enabled: boolean, r) => (
        <Switch
          size="small"
          checked={enabled}
          loading={savingIds.has(r.modelId)}
          onChange={(checked) => handleToggleEnabled(r, checked)}
        />
      ),
    },
    {
      title: '操作',
      key: 'actions',
      width: 90,
      render: (_, r) => (
        <Button
          type="link"
          size="small"
          icon={<EditOutlined />}
          onClick={() => setEditingModel(r)}
        >
          调价
        </Button>
      ),
    },
  ];

  return (
    <Flex vertical gap={12}>
      {isError && (
        <Alert
          showIcon
          type="error"
          title="算力积分定价数据读取失败"
          action={
            <Button size="small" onClick={() => void refetch()}>
              重试
            </Button>
          }
        />
      )}
      <Card
        size="small"
        variant="outlined"
        style={{ borderRadius: 10 }}
        title="全站积分折算与毛利保护规则"
        extra={
          <Space size={8}>
            <Popconfirm
              title="自动按最低保护毛利率上调倒挂模型售价？"
              onConfirm={handleAutoRaise}
            >
              <Button
                size="small"
                icon={<RiseOutlined />}
                loading={autoRaising}
              >
                一键修复倒挂
              </Button>
            </Popconfirm>
            <Button
              size="small"
              type="primary"
              ghost
              icon={<SettingOutlined />}
              disabled={!setting}
              onClick={() => setSettingModalOpen(true)}
            >
              修改汇率与倍率
            </Button>
          </Space>
        }
      >
        <Descriptions size="small" column={{ xs: 1, sm: 2, md: 4 }}>
          <Descriptions.Item label="积分折算倍率">
            ¥1.00 = {setting?.pointsPerYuan ?? '-'} 积分
          </Descriptions.Item>
          <Descriptions.Item label="USD 参考汇率">
            1 USD = ¥{setting?.usdToCnyRate ?? '-'}
          </Descriptions.Item>
          <Descriptions.Item label="最低保护毛利">
            {setting ? `${(setting.minMarginBp / 100).toFixed(1)}%` : '-'}
          </Descriptions.Item>
          <Descriptions.Item label="低余额告警阈值">
            ¥{setting ? (setting.lowBalanceCents / 100).toFixed(0) : '-'}
          </Descriptions.Item>
        </Descriptions>
      </Card>

      <Flex justify="space-between" align="center" wrap gap={10}>
        <Space wrap size={10}>
          <Select
            value={modality}
            style={{ width: 140 }}
            onChange={setModality}
            options={[
              { value: 'all', label: '全部模态' },
              { value: 'multimodal', label: '多模态对话' },
              { value: 'image', label: '图像生成' },
              { value: 'video', label: '视频生成' },
              { value: 'voice', label: '语音音频' },
            ]}
          />
          <Input
            allowClear
            style={{ width: 240 }}
            prefix={
              <SearchOutlined
                style={{ color: 'var(--ant-color-text-secondary)' }}
              />
            }
            placeholder="搜索模型 ID / 名称 / 厂商"
            value={keyword}
            onChange={(e) => setKeyword(e.target.value)}
          />
        </Space>
        <Text type="secondary" style={{ fontSize: 12 }}>
          共 {filteredModels.length} 个模型定价项
        </Text>
      </Flex>

      <Table
        rowKey="modelId"
        size="middle"
        loading={isLoading}
        columns={columns}
        dataSource={filteredModels}
        scroll={{ x: 860 }}
        pagination={{ pageSize: 12, showSizeChanger: false }}
      />

      <ModalForm<{
        pointsPerYuan: number;
        usdToCnyRate: number;
        minMarginPercent: number;
        strategy: string;
        lowBalanceYuan: number;
      }>
        key={`setting-${settingModalOpen}`}
        title="修改全站积分折算与保护规则"
        open={settingModalOpen}
        onOpenChange={setSettingModalOpen}
        modalProps={{ centered: true, destroyOnHidden: true }}
        width={460}
        initialValues={
          setting
            ? {
                pointsPerYuan: setting.pointsPerYuan,
                usdToCnyRate: setting.usdToCnyRate,
                minMarginPercent: Number(
                  (setting.minMarginBp / 100).toFixed(1),
                ),
                strategy: setting.strategy || 'cost_first',
                lowBalanceYuan: Math.round(
                  (setting.lowBalanceCents ?? 5000) / 100,
                ),
              }
            : undefined
        }
        onFinish={async (vals) => {
          try {
            await requestCreatorAdminJson('/api/admin/pricing/setting', {
              method: 'PUT',
              body: JSON.stringify({
                pointsPerYuan: Number(vals.pointsPerYuan),
                usdToCnyRate: Number(vals.usdToCnyRate),
                minMarginBp: Math.round(Number(vals.minMarginPercent) * 100),
                strategy: vals.strategy || 'cost_first',
                costAveragingMode: setting?.costAveragingMode || 'weighted',
                lowBalanceCents: Math.round(Number(vals.lowBalanceYuan) * 100),
              }),
            });
            message.success('全局算力汇率规则已保存');
            await queryClient.invalidateQueries({
              queryKey: ['tech-ai-pricing'],
            });
            return true;
          } catch (err) {
            message.error(err instanceof Error ? err.message : '保存失败');
            return false;
          }
        }}
      >
        <ProFormDigit
          name="pointsPerYuan"
          label="¥1 人民币折算积分"
          min={1}
          max={100000}
          rules={[{ required: true }]}
        />
        <ProFormDigit
          name="usdToCnyRate"
          label="美元汇率（1 USD = ? CNY）"
          min={1}
          max={20}
          fieldProps={{ precision: 2 }}
          rules={[{ required: true }]}
        />
        <ProFormDigit
          name="minMarginPercent"
          label="最低保护毛利率（%）"
          min={0}
          max={90}
          fieldProps={{ precision: 1, addonAfter: '%' }}
          rules={[{ required: true }]}
        />
        <ProFormSelect
          name="strategy"
          label="多渠道路由偏好"
          options={[
            { value: 'cost_first', label: '成本优先（优先最低采购价渠道）' },
            { value: 'priority_first', label: '权重优先（按渠道顺位调度）' },
          ]}
        />
        <ProFormDigit
          name="lowBalanceYuan"
          label="渠道低余额告警阈值（元）"
          min={0}
          max={1000000}
        />
      </ModalForm>

      <ModalForm<{
        pricePoints?: number;
        priceInPoints?: number;
        priceOutPoints?: number;
        enabled?: boolean;
      }>
        key={editingModel?.modelId || 'edit-model-none'}
        title={`调整积分售价 · ${editingModel?.modelId || ''}`}
        open={Boolean(editingModel)}
        onOpenChange={(open) => {
          if (!open) setEditingModel(null);
        }}
        modalProps={{ centered: true, destroyOnHidden: true }}
        width={420}
        initialValues={
          editingModel
            ? {
                pricePoints: editingModel.pricePoints,
                priceInPoints: editingModel.priceInPoints,
                priceOutPoints: editingModel.priceOutPoints,
                enabled: editingModel.enabled,
              }
            : undefined
        }
        onFinish={async (vals) => {
          if (!editingModel) return true;
          try {
            const targetUrl = editingModel.modelId.includes('/')
              ? `/api/admin/pricing/models/_?modelId=${encodeURIComponent(editingModel.modelId)}`
              : `/api/admin/pricing/models/${encodeURIComponent(editingModel.modelId)}`;
            await requestCreatorAdminJson(targetUrl, {
              method: 'PUT',
              body: JSON.stringify({
                modelId: editingModel.modelId,
                ...(editingModel.billing === 'token'
                  ? {
                      priceInPoints: Number(vals.priceInPoints || 0),
                      priceOutPoints: Number(vals.priceOutPoints || 0),
                    }
                  : { pricePoints: Number(vals.pricePoints || 0) }),
                enabled: Boolean(vals.enabled),
              }),
            });
            message.success(`已更新「${editingModel.modelId}」售价`);
            setEditingModel(null);
            await queryClient.invalidateQueries({
              queryKey: ['tech-ai-pricing'],
            });
            return true;
          } catch (err) {
            message.error(err instanceof Error ? err.message : '保存调价失败');
            return false;
          }
        }}
      >
        {editingModel?.billing === 'token' ? (
          <>
            <ProFormDigit
              name="priceInPoints"
              label={`输入单价（积分 / ${editingModel.unit || '1M tokens'}）`}
              min={0}
              fieldProps={{ precision: 2 }}
              rules={[{ required: true }]}
            />
            <ProFormDigit
              name="priceOutPoints"
              label={`输出单价（积分 / ${editingModel.unit || '1M tokens'}）`}
              min={0}
              fieldProps={{ precision: 2 }}
              rules={[{ required: true }]}
            />
          </>
        ) : (
          <ProFormDigit
            name="pricePoints"
            label={`单价（积分 / ${editingModel?.unit || '次'}）`}
            min={0}
            fieldProps={{ precision: 2 }}
            rules={[{ required: true }]}
          />
        )}
        <ProFormSwitch name="enabled" label="启用并对外展示此模型" />
      </ModalForm>
    </Flex>
  );
};
