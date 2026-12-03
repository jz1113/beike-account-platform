import {
  CheckOutlined,
  ReloadOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import { useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Card,
  Checkbox,
  Col,
  Divider,
  Flex,
  InputNumber,
  Popconfirm,
  Row,
  Segmented,
  Select,
  Space,
  Statistic,
  Table,
  Tag,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import React, { useEffect, useMemo, useState } from 'react';
import { AiVendorLogo } from '@/components';
import { requestCreatorAdminJson } from '@/services/creatorAdminApi';
import {
  type BillingCurrency,
  type BillingKind,
  DEFAULT_POINTS_PER_YUAN,
  DEFAULT_QUOTA_PER_USD,
  DEFAULT_USD_TO_CNY_RATE,
  isModelSelfHostedByDefault,
  MODALITY_META,
  type ModalityKind,
  normalizeBillingCurrency,
  normalizeModality,
  type PricingModelItemDTO,
  type PricingSettingDTO,
  type SandboxChannelSimRow,
  type SandboxImageSpecRow,
  simulateSandboxPricing,
} from './aiPriceCalculator';

const { Text } = Typography;

interface AiModelMarginSandboxProps {
  models: PricingModelItemDTO[];
  setting?: PricingSettingDTO;
  focusModelId?: string;
}

const SANDBOX_STATUS_META: Record<
  'healthy' | 'low_margin' | 'loss' | 'free_self_hosted' | 'self_hosted_free',
  { label: string; color: string }
> = {
  healthy: { label: '健康盈利', color: 'success' },
  low_margin: { label: '低于保护毛利', color: 'warning' },
  loss: { label: '成本倒挂', color: 'error' },
  free_self_hosted: { label: '自建 GPU 免扣', color: 'cyan' },
  self_hosted_free: { label: '自建 GPU 免扣', color: 'cyan' },
};

const FACTOR_PRESETS = [
  { label: '自建免扣 (0)', value: 0 },
  { label: '5折 (0.5)', value: 0.5 },
  { label: '6折 (0.6)', value: 0.6 },
  { label: '8折 (0.8)', value: 0.8 },
  { label: '原价 (1.0)', value: 1.0 },
];

export const AiModelMarginSandbox: React.FC<AiModelMarginSandboxProps> = ({
  models,
  setting,
  focusModelId,
}) => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();

  const defaultPointsPerYuan =
    setting?.pointsPerYuan || DEFAULT_POINTS_PER_YUAN;
  const defaultUsdRate = setting?.usdToCnyRate || DEFAULT_USD_TO_CNY_RATE;
  const defaultMarginPct = Number(
    ((setting?.minMarginBp ?? 3000) / 100).toFixed(1),
  );

  const activeModels = useMemo(
    () => models.filter((m) => !m.archived),
    [models],
  );

  const [selectedModelId, setSelectedModelId] = useState<string>('__custom__');
  const [modality, setModality] = useState<ModalityKind>('image');
  const [billing, setBilling] = useState<BillingKind>('unit');
  const [rawCurrency, setRawCurrency] = useState<BillingCurrency>('CNY');
  const [rawCostIn, setRawCostIn] = useState<number>(0.06);
  const [rawCostOut, setRawCostOut] = useState<number>(0);
  const [costFactor, setCostFactor] = useState<number>(1.0);
  const [usdToCnyRate, setUsdToCnyRate] = useState<number>(defaultUsdRate);
  const [pointsPerYuan, setPointsPerYuan] =
    useState<number>(defaultPointsPerYuan);
  const [targetMarginPercent, setTargetMarginPercent] =
    useState<number>(defaultMarginPct);
  const [proposedPoints, setProposedPoints] = useState<number>(1);
  const [proposedInPoints, setProposedInPoints] = useState<number>(12);
  const [proposedOutPoints, setProposedOutPoints] = useState<number>(45);
  const [syncOfficialCost, setSyncOfficialCost] = useState<boolean>(false);
  const [applying, setApplying] = useState<boolean>(false);

  const selectedModel = useMemo(
    () => activeModels.find((m) => m.modelId === selectedModelId),
    [activeModels, selectedModelId],
  );

  const applyModelBaseline = (
    model: PricingModelItemDTO | undefined,
    fallbackRate: number,
    fallbackPpy: number,
    fallbackMargin: number,
  ) => {
    setUsdToCnyRate(fallbackRate);
    setPointsPerYuan(fallbackPpy);
    setTargetMarginPercent(fallbackMargin);
    if (!model) {
      return;
    }
    const mod = normalizeModality(model.modality);
    const bill: BillingKind = model.billing === 'token' ? 'token' : 'unit';
    const cur = normalizeBillingCurrency(model.officialCostCurrency || 'CNY');
    const isFree = isModelSelfHostedByDefault(model);
    const firstPaidFactor =
      model.channelMargins?.find((c) => c.costFactor > 0)?.costFactor ?? 1.0;

    setModality(mod);
    setBilling(bill);
    setRawCurrency(cur);
    setRawCostIn(Number(model.officialCostYuan || 0));
    setRawCostOut(Number(model.officialCostOutYuan || 0));
    setCostFactor(isFree ? 0 : firstPaidFactor);
    setProposedPoints(Number(model.pricePoints || 0));
    setProposedInPoints(Number(model.priceInPoints || 0));
    setProposedOutPoints(Number(model.priceOutPoints || 0));
  };

  useEffect(() => {
    if (focusModelId && activeModels.some((m) => m.modelId === focusModelId)) {
      const target = activeModels.find((m) => m.modelId === focusModelId);
      setSelectedModelId(focusModelId);
      applyModelBaseline(
        target,
        defaultUsdRate,
        defaultPointsPerYuan,
        defaultMarginPct,
      );
      return;
    }
    if (selectedModelId === '__custom__' && activeModels.length > 0) {
      const first =
        activeModels.find((m) => m.modelId === 'gpt-image-2') ||
        activeModels[0];
      setSelectedModelId(first.modelId);
      applyModelBaseline(
        first,
        defaultUsdRate,
        defaultPointsPerYuan,
        defaultMarginPct,
      );
    }
  }, [
    focusModelId,
    activeModels,
    defaultUsdRate,
    defaultPointsPerYuan,
    defaultMarginPct,
  ]);

  const simResult = useMemo(
    () =>
      simulateSandboxPricing({
        modality,
        billing,
        rawCurrency,
        rawCostIn,
        rawCostOut,
        costFactor,
        usdToCnyRate,
        quotaPerUsd: DEFAULT_QUOTA_PER_USD,
        pointsPerYuan,
        targetMarginPercent,
        proposedPoints,
        proposedInPoints,
        proposedOutPoints,
        boundChannels: selectedModel?.channelMargins,
      }),
    [
      modality,
      billing,
      rawCurrency,
      rawCostIn,
      rawCostOut,
      costFactor,
      usdToCnyRate,
      pointsPerYuan,
      targetMarginPercent,
      proposedPoints,
      proposedInPoints,
      proposedOutPoints,
      selectedModel,
    ],
  );

  const handleApplyToModel = async () => {
    if (!selectedModel) return;
    setApplying(true);
    try {
      const targetUrl = selectedModel.modelId.includes('/')
        ? `/api/admin/pricing/models/_?modelId=${encodeURIComponent(selectedModel.modelId)}`
        : `/api/admin/pricing/models/${encodeURIComponent(selectedModel.modelId)}`;
      const payload: Record<string, unknown> = {
        modelId: selectedModel.modelId,
        enabled: selectedModel.enabled,
      };
      if (billing === 'token') {
        payload.priceInPoints = Number(proposedInPoints || 0);
        payload.priceOutPoints = Number(proposedOutPoints || 0);
      } else {
        payload.pricePoints = Number(proposedPoints || 0);
      }
      if (syncOfficialCost && rawCostIn > 0) {
        payload.officialCostCurrency = rawCurrency;
        payload.officialCostAmount = Number(rawCostIn);
        if (billing === 'token' && rawCostOut > 0) {
          payload.officialCostOutAmount = Number(rawCostOut);
        }
      }
      await requestCreatorAdminJson(targetUrl, {
        method: 'PUT',
        body: JSON.stringify(payload),
      });
      message.success(`已将沙盘拟定售价应用到「${selectedModel.modelId}」`);
      await queryClient.invalidateQueries({ queryKey: ['tech-ai-pricing'] });
    } catch (err) {
      message.error(err instanceof Error ? err.message : '应用调价失败');
    } finally {
      setApplying(false);
    }
  };

  const statusMeta = SANDBOX_STATUS_META[simResult.status];

  const imageSpecColumns: ColumnsType<SandboxImageSpecRow> = [
    { title: '画质规格', dataIndex: 'label', width: 140 },
    {
      title: '单张折算成本',
      dataIndex: 'costCnyYuan',
      render: (v: number) => `¥${v.toFixed(4)}`,
    },
    {
      title: '企业实扣积分',
      dataIndex: 'enterprisePoints',
      render: (v: number) =>
        simResult.isSelfHostedFree ? (
          <Tag color="cyan" style={{ margin: 0 }}>
            0（自建免扣）
          </Tag>
        ) : (
          <Text strong>{v.toFixed(3)} 积分</Text>
        ),
    },
    {
      title: '零售定价表扣费',
      dataIndex: 'retailPoints',
      render: (v: number) => `${v.toFixed(2)} 积分`,
    },
  ];

  const channelColumns: ColumnsType<SandboxChannelSimRow> = [
    {
      title: '已绑定渠道',
      dataIndex: 'channelName',
      render: (v: string, r) => (
        <Space size={6}>
          <Text>{v}</Text>
          {r.isSelfHosted && (
            <Tag color="cyan" style={{ margin: 0 }}>
              自建免扣
            </Tag>
          )}
        </Space>
      ),
    },
    {
      title: '渠道折扣/汇率',
      key: 'fx',
      width: 130,
      render: (_, r) =>
        r.isSelfHosted
          ? '0x（本地GPU）'
          : `${r.costFactor.toFixed(2)}x · ¥${r.effectiveFxRate.toFixed(2)}`,
    },
    {
      title: '单渠道成本',
      dataIndex: 'effectiveCostYuan',
      width: 115,
      render: (v: number) => `¥${v.toFixed(4)}`,
    },
    {
      title: '模拟毛利率',
      key: 'margin',
      width: 140,
      render: (_, r) => {
        if (r.isSelfHosted) {
          return (
            <Tag color="cyan" style={{ margin: 0 }}>
              内部调用 0 成本
            </Tag>
          );
        }
        const meta = SANDBOX_STATUS_META[r.status];
        return (
          <Tag color={meta.color} style={{ margin: 0 }}>
            {r.simulatedMarginPercent.toFixed(1)}%（{meta.label}）
          </Tag>
        );
      },
    },
  ];

  return (
    <Row gutter={[14, 14]}>
      <Col xs={24} lg={11}>
        <Card
          size="small"
          variant="outlined"
          title="成本、折扣与拟定售价参数"
          extra={
            selectedModel && (
              <Button
                size="small"
                icon={<ReloadOutlined />}
                onClick={() =>
                  applyModelBaseline(
                    selectedModel,
                    defaultUsdRate,
                    defaultPointsPerYuan,
                    defaultMarginPct,
                  )
                }
              >
                重置为线上参数
              </Button>
            )
          }
        >
          <Flex vertical gap={12}>
            <div>
              <Text type="secondary" style={{ fontSize: 12 }}>
                基准模型来源（可选现有模型带入参数，或切换空白推演）
              </Text>
              <Select
                showSearch={{ optionFilterProp: 'searchText' }}
                style={{ width: '100%', marginTop: 4 }}
                value={selectedModelId}
                onChange={(val) => {
                  setSelectedModelId(val);
                  const found = activeModels.find((m) => m.modelId === val);
                  applyModelBaseline(
                    found,
                    defaultUsdRate,
                    defaultPointsPerYuan,
                    defaultMarginPct,
                  );
                }}
                options={[
                  {
                    value: '__custom__',
                    searchText: '自定义 新模型 测算',
                    label: '自定义新模型（手动录入参数）',
                  },
                  ...activeModels.map((m) => ({
                    value: m.modelId,
                    searchText: `${m.modelId} ${m.name} ${m.vendor}`,
                    label: (
                      <Space size={6}>
                        <AiVendorLogo
                          vendor={m.vendor || m.modelId}
                          modelId={m.modelId}
                          size={16}
                          useModelLogo
                        />
                        <span>{m.modelId}</span>
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          ({MODALITY_META[normalizeModality(m.modality)].label})
                        </Text>
                      </Space>
                    ),
                  })),
                ]}
              />
            </div>

            <Row gutter={10}>
              <Col span={12}>
                <Text type="secondary" style={{ fontSize: 12 }}>
                  模型模态
                </Text>
                <Select
                  style={{ width: '100%', marginTop: 4 }}
                  value={modality}
                  disabled={Boolean(selectedModel)}
                  onChange={(val: ModalityKind) => {
                    setModality(val);
                    setBilling(val === 'multimodal' ? 'token' : 'unit');
                  }}
                  options={[
                    { value: 'multimodal', label: '多模态对话' },
                    { value: 'image', label: '图像生成' },
                    { value: 'video', label: '视频生成' },
                    { value: 'voice', label: '语音音频' },
                  ]}
                />
              </Col>
              <Col span={12}>
                <Text type="secondary" style={{ fontSize: 12 }}>
                  计费方式
                </Text>
                <div style={{ marginTop: 4 }}>
                  <Segmented<BillingKind>
                    block
                    disabled={Boolean(selectedModel)}
                    value={billing}
                    onChange={setBilling}
                    options={[
                      { label: '按次/张/秒', value: 'unit' },
                      { label: '按百万 Token', value: 'token' },
                    ]}
                  />
                </div>
              </Col>
            </Row>

            <Divider style={{ margin: '4px 0' }} />

            <Row gutter={10}>
              <Col span={8}>
                <Text type="secondary" style={{ fontSize: 12 }}>
                  上游原价币种
                </Text>
                <Select<BillingCurrency>
                  style={{ width: '100%', marginTop: 4 }}
                  value={rawCurrency}
                  onChange={setRawCurrency}
                  options={[
                    { value: 'CNY', label: 'CNY (¥)' },
                    { value: 'USD', label: 'USD ($)' },
                    { value: 'QUOTA', label: 'NewAPI 配额点' },
                  ]}
                />
              </Col>
              {billing === 'token' ? (
                <>
                  <Col span={8}>
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      输入原价 (/1M)
                    </Text>
                    <InputNumber
                      style={{ width: '100%', marginTop: 4 }}
                      min={0}
                      step={0.01}
                      value={rawCostIn}
                      onChange={(v) => setRawCostIn(Number(v || 0))}
                    />
                  </Col>
                  <Col span={8}>
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      输出原价 (/1M)
                    </Text>
                    <InputNumber
                      style={{ width: '100%', marginTop: 4 }}
                      min={0}
                      step={0.01}
                      value={rawCostOut}
                      onChange={(v) => setRawCostOut(Number(v || 0))}
                    />
                  </Col>
                </>
              ) : (
                <Col span={16}>
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    单次/单张/每秒原价（
                    {rawCurrency === 'QUOTA' ? '500,000点=$1' : rawCurrency}）
                  </Text>
                  <InputNumber
                    style={{ width: '100%', marginTop: 4 }}
                    min={0}
                    step={0.01}
                    value={rawCostIn}
                    onChange={(v) => setRawCostIn(Number(v || 0))}
                  />
                </Col>
              )}
            </Row>

            <div>
              <Flex justify="space-between" align="center" wrap gap={6}>
                <Text type="secondary" style={{ fontSize: 12 }}>
                  渠道充值折扣 / 成本系数（`0` 代表自建推理免扣）
                </Text>
                <Space size={4} wrap>
                  {FACTOR_PRESETS.map((p) => (
                    <Button
                      key={p.value}
                      size="small"
                      type={costFactor === p.value ? 'primary' : 'default'}
                      ghost={costFactor === p.value}
                      onClick={() => setCostFactor(p.value)}
                    >
                      {p.label}
                    </Button>
                  ))}
                </Space>
              </Flex>
              <InputNumber
                style={{ width: '100%', marginTop: 6 }}
                min={0}
                max={5}
                step={0.05}
                precision={2}
                value={costFactor}
                onChange={(v) => setCostFactor(Number(v ?? 1))}
              />
            </div>

            <Row gutter={10}>
              <Col span={8}>
                <Text type="secondary" style={{ fontSize: 12 }}>
                  USD 参考汇率
                </Text>
                <InputNumber
                  style={{ width: '100%', marginTop: 4 }}
                  min={1}
                  max={20}
                  step={0.05}
                  value={usdToCnyRate}
                  onChange={(v) => setUsdToCnyRate(Number(v || defaultUsdRate))}
                />
              </Col>
              <Col span={8}>
                <Text type="secondary" style={{ fontSize: 12 }}>
                  ¥1 折算积分
                </Text>
                <InputNumber
                  style={{ width: '100%', marginTop: 4 }}
                  min={1}
                  max={10000}
                  value={pointsPerYuan}
                  onChange={(v) =>
                    setPointsPerYuan(Number(v || defaultPointsPerYuan))
                  }
                />
              </Col>
              <Col span={8}>
                <Text type="secondary" style={{ fontSize: 12 }}>
                  目标毛利率 (%)
                </Text>
                <InputNumber
                  style={{ width: '100%', marginTop: 4 }}
                  min={0}
                  max={95}
                  step={1}
                  value={targetMarginPercent}
                  onChange={(v) => setTargetMarginPercent(Number(v ?? 30))}
                />
              </Col>
            </Row>

            <Divider style={{ margin: '4px 0' }} />

            <div>
              <Flex justify="space-between" align="center" wrap gap={6}>
                <Text strong style={{ fontSize: 12.5 }}>
                  拟定平台积分售价（用于校验毛利或直接应用调价）
                </Text>
                <Space size={6}>
                  <Button
                    size="small"
                    onClick={() => {
                      if (billing === 'token') {
                        setProposedInPoints(simResult.breakEvenInPoints);
                        setProposedOutPoints(simResult.breakEvenOutPoints);
                      } else {
                        setProposedPoints(simResult.breakEvenPoints);
                      }
                    }}
                  >
                    填入保本价
                  </Button>
                  <Button
                    size="small"
                    type="primary"
                    ghost
                    icon={<ThunderboltOutlined />}
                    onClick={() => {
                      if (billing === 'token') {
                        setProposedInPoints(simResult.suggestedInPoints);
                        setProposedOutPoints(simResult.suggestedOutPoints);
                      } else {
                        setProposedPoints(simResult.suggestedPoints);
                      }
                    }}
                  >
                    填入建议售价
                  </Button>
                </Space>
              </Flex>

              {billing === 'token' ? (
                <Row gutter={10} style={{ marginTop: 6 }}>
                  <Col span={12}>
                    <InputNumber
                      style={{ width: '100%' }}
                      min={0}
                      step={0.5}
                      prefix="输入"
                      suffix="积分/1M"
                      value={proposedInPoints}
                      onChange={(v) => setProposedInPoints(Number(v || 0))}
                    />
                  </Col>
                  <Col span={12}>
                    <InputNumber
                      style={{ width: '100%' }}
                      min={0}
                      step={1}
                      prefix="输出"
                      suffix="积分/1M"
                      value={proposedOutPoints}
                      onChange={(v) => setProposedOutPoints(Number(v || 0))}
                    />
                  </Col>
                </Row>
              ) : (
                <InputNumber
                  style={{ width: '100%', marginTop: 6 }}
                  min={0}
                  step={0.5}
                  suffix={`积分 / ${selectedModel?.unit || MODALITY_META[modality].defaultUnit}`}
                  value={proposedPoints}
                  onChange={(v) => setProposedPoints(Number(v || 0))}
                />
              )}
            </div>
          </Flex>
        </Card>
      </Col>

      <Col xs={24} lg={13}>
        <Flex vertical gap={12}>
          <Card
            size="small"
            variant="outlined"
            title="测算结论与毛利反推结果"
            extra={
              <Tag color={statusMeta.color} style={{ margin: 0 }}>
                {statusMeta.label}
              </Tag>
            }
          >
            <Row gutter={[12, 12]}>
              <Col xs={12} sm={6}>
                <Statistic
                  title={
                    billing === 'token' ? '综合采购成本(3:1)' : '折合采购成本'
                  }
                  value={simResult.effectiveCostYuan}
                  precision={4}
                  prefix="¥"
                  styles={{ content: { fontSize: 18 } }}
                />
              </Col>
              <Col xs={12} sm={6}>
                <Statistic
                  title="保本底线"
                  value={simResult.breakEvenPoints}
                  precision={billing === 'token' ? 2 : 0}
                  suffix="积分"
                  styles={{ content: { fontSize: 18 } }}
                />
              </Col>
              <Col xs={12} sm={6}>
                <Statistic
                  title={`建议售价 (${targetMarginPercent}%)`}
                  value={simResult.suggestedPoints}
                  precision={billing === 'token' ? 2 : 0}
                  suffix="积分"
                  styles={{ content: { fontSize: 18, color: '#1677ff' } }}
                />
              </Col>
              <Col xs={12} sm={6}>
                <Statistic
                  title="拟定毛利率"
                  value={
                    simResult.isSelfHostedFree ? 100 : simResult.marginPercent
                  }
                  precision={1}
                  suffix="%"
                  styles={{
                    content: {
                      fontSize: 18,
                      color:
                        simResult.status === 'loss'
                          ? '#cf1322'
                          : simResult.status === 'low_margin'
                            ? '#d46b08'
                            : '#389e0d',
                    },
                  }}
                />
              </Col>
            </Row>

            {billing === 'token' && (
              <Alert
                style={{ marginTop: 10 }}
                type={simResult.status === 'loss' ? 'error' : 'info'}
                showIcon
                title={`输入成本 ¥${simResult.costInCnyYuan.toFixed(4)}/1M（建议 ${simResult.suggestedInPoints} 积分，当前毛利 ${simResult.inMarginPercent?.toFixed(1) ?? 0}%） · 输出成本 ¥${simResult.costOutCnyYuan.toFixed(4)}/1M（建议 ${simResult.suggestedOutPoints} 积分，当前毛利 ${simResult.outMarginPercent?.toFixed(1) ?? 0}%）`}
              />
            )}

            {selectedModel && (
              <Flex
                justify="space-between"
                align="center"
                wrap
                gap={8}
                style={{ marginTop: 12 }}
              >
                <Checkbox
                  checked={syncOfficialCost}
                  onChange={(e) => setSyncOfficialCost(e.target.checked)}
                >
                  同步将左侧上游原价与币种更新为「{selectedModel.modelId}
                  」官方参考底价
                </Checkbox>
                <Popconfirm
                  title={`确认将拟定售价应用至线上模型「${selectedModel.modelId}」？`}
                  onConfirm={handleApplyToModel}
                >
                  <Button
                    type="primary"
                    icon={<CheckOutlined />}
                    loading={applying}
                  >
                    应用为线上正式售价
                  </Button>
                </Popconfirm>
              </Flex>
            )}
          </Card>

          {simResult.imageSpecs.length > 0 && (
            <Card
              size="small"
              variant="outlined"
              title="生图四档规格成本与扣费对照（与实结算倍率一致）"
            >
              <Table
                rowKey="spec"
                size="small"
                pagination={false}
                columns={imageSpecColumns}
                dataSource={simResult.imageSpecs}
              />
            </Card>
          )}

          {selectedModel && simResult.channelSimulations.length > 0 && (
            <Card
              size="small"
              variant="outlined"
              title={`已绑定渠道在拟定售价下的毛利校验（共 ${simResult.channelSimulations.length} 条）`}
            >
              <Table
                rowKey="channelId"
                size="small"
                pagination={false}
                columns={channelColumns}
                dataSource={simResult.channelSimulations}
              />
            </Card>
          )}
        </Flex>
      </Col>
    </Row>
  );
};
