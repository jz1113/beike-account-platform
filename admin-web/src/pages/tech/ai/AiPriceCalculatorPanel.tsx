import {
  CalculatorOutlined,
  DeleteOutlined,
  PlusOutlined,
  SwapOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Card,
  Col,
  Flex,
  Input,
  InputNumber,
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
import { AiModelMarginSandbox } from './AiModelMarginSandbox';
import {
  buildWorkflowPreset,
  compareModelsForStep,
  DEFAULT_MIN_MARGIN_BP,
  DEFAULT_POINTS_PER_YUAN,
  DEFAULT_USD_TO_CNY_RATE,
  IMAGE_RESOLUTION_SPECS,
  type ImageResolutionSpec,
  MODALITY_META,
  type ModalityKind,
  type ModelComparisonRow,
  normalizeModality,
  type PricingModelItemDTO,
  type PricingSettingDTO,
  summarizeWorkflowCost,
  type WorkflowBillingMode,
  type WorkflowPresetKey,
  type WorkflowStepInput,
} from './aiPriceCalculator';

const { Text } = Typography;

type CalculatorMode = 'workflow' | 'sandbox';

interface AiPriceCalculatorPanelProps {
  initialModelId?: string;
}

const DEFAULT_SETTING: PricingSettingDTO = {
  pointsPerYuan: DEFAULT_POINTS_PER_YUAN,
  usdToCnyRate: DEFAULT_USD_TO_CNY_RATE,
  minMarginBp: DEFAULT_MIN_MARGIN_BP,
  strategy: 'cost_first',
  costAveragingMode: 'weighted',
  lowBalanceCents: 5000,
};

const COST_SOURCE_TAG: Record<
  'self_hosted_free' | 'upstream_receipt' | 'calculated_by_usage',
  { label: string; color: string }
> = {
  self_hosted_free: { label: '自建免扣', color: 'cyan' },
  upstream_receipt: { label: '实扣折算', color: 'blue' },
  calculated_by_usage: { label: '定价核算', color: 'purple' },
};

const PRESET_BUTTONS: ReadonlyArray<{ key: WorkflowPresetKey; label: string }> =
  [
    { key: 'jd_graphic', label: '京东种草图文（单篇）' },
    { key: 'short_video', label: 'AI 短视频（15s 成片）' },
    { key: 'agent_chat', label: '多模态对话（千轮）' },
    { key: 'ecommerce_4k', label: '4K 电商主图（百张）' },
  ];

export const AiPriceCalculatorPanel: React.FC<AiPriceCalculatorPanelProps> = ({
  initialModelId,
}) => {
  const { message } = App.useApp();

  const { data, isLoading } = useQuery({
    queryKey: ['tech-ai-pricing'],
    queryFn: () =>
      requestCreatorAdminJson<{
        setting: PricingSettingDTO;
        models: PricingModelItemDTO[];
      }>('/api/admin/pricing'),
  });

  const setting = data?.setting || DEFAULT_SETTING;
  const activeModels = useMemo(
    () => (data?.models || []).filter((m) => !m.archived),
    [data?.models],
  );
  const modelsById = useMemo(
    () => new Map(activeModels.map((m) => [m.modelId, m])),
    [activeModels],
  );

  const [mode, setMode] = useState<CalculatorMode>(
    initialModelId ? 'sandbox' : 'workflow',
  );
  const [sandboxModelId, setSandboxModelId] = useState<string | undefined>(
    initialModelId,
  );

  const [billingMode, setBillingMode] =
    useState<WorkflowBillingMode>('enterprise_actual');
  const [batchCount, setBatchCount] = useState<number>(50);
  const [activeDaysPerMonth, setActiveDaysPerMonth] = useState<number>(22);
  const [steps, setSteps] = useState<WorkflowStepInput[]>([]);
  const [activeStepId, setActiveStepId] = useState<string>('');
  const [initializedPreset, setInitializedPreset] = useState<boolean>(false);

  useEffect(() => {
    if (initialModelId) {
      setSandboxModelId(initialModelId);
      setMode('sandbox');
    }
  }, [initialModelId]);

  useEffect(() => {
    if (!initializedPreset && activeModels.length > 0) {
      const preset = buildWorkflowPreset('jd_graphic', activeModels);
      setBatchCount(preset.batchCount);
      setActiveDaysPerMonth(preset.activeDaysPerMonth);
      setSteps(preset.steps);
      setActiveStepId(preset.steps[0]?.id || '');
      setInitializedPreset(true);
    }
  }, [activeModels, initializedPreset]);

  const applyPreset = (key: WorkflowPresetKey) => {
    const preset = buildWorkflowPreset(key, activeModels);
    setBatchCount(preset.batchCount);
    setActiveDaysPerMonth(preset.activeDaysPerMonth);
    setSteps(preset.steps);
    setActiveStepId(preset.steps[0]?.id || '');
  };

  const addCustomStep = () => {
    const firstChat =
      activeModels.find(
        (m) => normalizeModality(m.modality) === 'multimodal',
      ) || activeModels[0];
    const mod = normalizeModality(firstChat?.modality);
    const nextStep: WorkflowStepInput = {
      id: `step-${Date.now()}`,
      title: `新增环节 ${steps.length + 1}`,
      modality: mod,
      modelId: firstChat?.modelId || '',
      channelId: 'auto',
      callsPerBatch: 1,
      promptTokens: 2000,
      completionTokens: 800,
      imageResolution: '1K',
      imageCount: 1,
      unitCount: mod === 'video' ? 10 : 1,
    };
    setSteps((prev) => [...prev, nextStep]);
    setActiveStepId(nextStep.id);
  };

  const updateStep = (stepId: string, patch: Partial<WorkflowStepInput>) => {
    setSteps((prev) =>
      prev.map((s) => (s.id === stepId ? { ...s, ...patch } : s)),
    );
  };

  const removeStep = (stepId: string) => {
    setSteps((prev) => {
      const next = prev.filter((s) => s.id !== stepId);
      if (activeStepId === stepId) {
        setActiveStepId(next[0]?.id || '');
      }
      return next;
    });
  };

  const summary = useMemo(
    () =>
      summarizeWorkflowCost(
        steps,
        modelsById,
        setting,
        billingMode,
        batchCount,
        activeDaysPerMonth,
      ),
    [steps, modelsById, setting, billingMode, batchCount, activeDaysPerMonth],
  );

  const breakdownMap = useMemo(
    () => new Map(summary.breakdowns.map((b) => [b.stepId, b])),
    [summary.breakdowns],
  );

  const activeStep = useMemo(
    () => steps.find((s) => s.id === activeStepId) || steps[0],
    [steps, activeStepId],
  );

  const comparisonRows = useMemo(() => {
    if (!activeStep) return [];
    return compareModelsForStep(
      activeStep,
      activeModels,
      setting,
      billingMode,
      batchCount,
    );
  }, [activeStep, activeModels, setting, billingMode, batchCount]);

  const comparisonColumns: ColumnsType<ModelComparisonRow> = [
    {
      title: '候选模型',
      key: 'model',
      width: 220,
      render: (_, r) => (
        <Space size={8}>
          <AiVendorLogo
            vendor={r.vendor || r.modelId}
            modelId={r.modelId}
            size={20}
            useModelLogo
          />
          <div>
            <Space size={4}>
              <Text strong style={{ fontSize: 12.5 }}>
                {r.modelId}
              </Text>
              {r.isCurrent && (
                <Tag color="blue" style={{ margin: 0 }}>
                  当前选用
                </Tag>
              )}
              {r.isSelfHostedFree && (
                <Tag color="cyan" style={{ margin: 0 }}>
                  自建免扣
                </Tag>
              )}
            </Space>
            {r.name !== r.modelId && (
              <div
                style={{
                  fontSize: 11,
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
      title: '单次调用积分',
      dataIndex: 'perCallPoints',
      width: 120,
      render: (v: number) => `${v.toFixed(3)} 积分`,
    },
    {
      title: `整批 (${batchCount} 批) 积分`,
      dataIndex: 'totalBatchPoints',
      width: 135,
      render: (v: number) => <Text strong>{v.toFixed(2)} 积分</Text>,
    },
    {
      title: `整批采购成本`,
      dataIndex: 'totalBatchCostYuan',
      width: 125,
      render: (v: number) => `¥${v.toFixed(3)}`,
    },
    {
      title: '相对当前方案差额',
      dataIndex: 'costDeltaYuan',
      width: 150,
      render: (delta: number, r) => {
        if (r.isCurrent) return <Text type="secondary">基准方案</Text>;
        if (Math.abs(delta) < 1e-4) {
          return <Text type="secondary">成本持平</Text>;
        }
        return delta < 0 ? (
          <Text type="success">
            省 ¥{Math.abs(delta).toFixed(3)}（
            {Math.abs(r.pointsDelta).toFixed(1)} 积分）
          </Text>
        ) : (
          <Text type="warning">
            多 ¥{delta.toFixed(3)}（+{r.pointsDelta.toFixed(1)} 积分）
          </Text>
        );
      },
    },
    {
      title: '操作',
      key: 'ops',
      width: 150,
      render: (_, r) => (
        <Space size={4}>
          {!r.isCurrent && activeStep && (
            <Button
              size="small"
              type="link"
              icon={<SwapOutlined />}
              onClick={() => {
                updateStep(activeStep.id, {
                  modelId: r.modelId,
                  channelId: 'auto',
                });
                message.success(`已将该环节模型切换为「${r.modelId}」`);
              }}
            >
              换用
            </Button>
          )}
          <Button
            size="small"
            type="link"
            onClick={() => {
              setSandboxModelId(r.modelId);
              setMode('sandbox');
            }}
          >
            去沙盘调价
          </Button>
        </Space>
      ),
    },
  ];

  return (
    <Flex vertical gap={12}>
      <Card size="small" variant="outlined" style={{ borderRadius: 10 }}>
        <Flex justify="space-between" align="center" wrap gap={10}>
          <Space size={8} wrap>
            <CalculatorOutlined style={{ fontSize: 16, color: '#1677ff' }} />
            <Text strong>模型价格与算力成本测算器</Text>
            <Tag style={{ margin: 0 }}>
              全站基准：¥1 = {setting.pointsPerYuan} 积分 · USD ¥
              {setting.usdToCnyRate} · 保护毛利{' '}
              {(setting.minMarginBp / 100).toFixed(1)}%
            </Tag>
          </Space>
          <Segmented<CalculatorMode>
            value={mode}
            onChange={setMode}
            options={[
              { label: '业务用量与比价测算', value: 'workflow' },
              { label: '单模型成本与毛利沙盘', value: 'sandbox' },
            ]}
          />
        </Flex>
      </Card>

      {mode === 'sandbox' ? (
        <AiModelMarginSandbox
          models={activeModels}
          setting={setting}
          focusModelId={sandboxModelId}
        />
      ) : (
        <Flex vertical gap={12}>
          <Card size="small" variant="outlined" loading={isLoading}>
            <Flex justify="space-between" align="center" wrap gap={10}>
              <Space size={6} wrap>
                <Text type="secondary" style={{ fontSize: 12 }}>
                  快速载入业务场景：
                </Text>
                {PRESET_BUTTONS.map((p) => (
                  <Button
                    key={p.key}
                    size="small"
                    onClick={() => applyPreset(p.key)}
                  >
                    {p.label}
                  </Button>
                ))}
                <Button
                  size="small"
                  type="dashed"
                  icon={<PlusOutlined />}
                  onClick={addCustomStep}
                >
                  新增环节
                </Button>
              </Space>

              <Space size={10} wrap>
                <Segmented<WorkflowBillingMode>
                  size="small"
                  value={billingMode}
                  onChange={setBillingMode}
                  options={[
                    {
                      label: '企业实扣优先（自建免扣）',
                      value: 'enterprise_actual',
                    },
                    {
                      label: '标准零售积分（看毛利）',
                      value: 'retail_points',
                    },
                  ]}
                />
                <InputNumber
                  size="small"
                  min={1}
                  max={1000000}
                  style={{ width: 135 }}
                  prefix="规模"
                  suffix="批/天"
                  value={batchCount}
                  onChange={(v) => setBatchCount(Number(v || 1))}
                />
                <InputNumber
                  size="small"
                  min={1}
                  max={31}
                  style={{ width: 125 }}
                  prefix="月计"
                  suffix="天"
                  value={activeDaysPerMonth}
                  onChange={(v) => setActiveDaysPerMonth(Number(v || 22))}
                />
              </Space>
            </Flex>

            <Row gutter={[12, 12]} style={{ marginTop: 14 }}>
              <Col xs={12} md={6}>
                <Statistic
                  title="单批预计扣费积分"
                  value={summary.singleBatchPoints}
                  precision={2}
                  suffix="积分"
                  styles={{ content: { fontSize: 20, color: '#1677ff' } }}
                />
              </Col>
              <Col xs={12} md={6}>
                <Statistic
                  title="单批真实采购成本"
                  value={summary.singleBatchCostYuan}
                  precision={4}
                  prefix="¥"
                  styles={{ content: { fontSize: 20 } }}
                />
              </Col>
              <Col xs={12} md={6}>
                <Statistic
                  title={`日产 ${batchCount} 批总计`}
                  value={summary.totalBatchPoints}
                  precision={2}
                  suffix={`积分 (¥${summary.totalBatchCostYuan.toFixed(2)})`}
                  styles={{ content: { fontSize: 18 } }}
                />
              </Col>
              <Col xs={12} md={6}>
                {billingMode === 'retail_points' ? (
                  <Statistic
                    title={`月度预计毛利 (${activeDaysPerMonth}天)`}
                    value={summary.monthlyProfitYuan}
                    precision={2}
                    prefix="¥"
                    styles={{
                      content: {
                        fontSize: 18,
                        color:
                          summary.monthlyProfitYuan >= 0
                            ? '#389e0d'
                            : '#cf1322',
                      },
                    }}
                  />
                ) : (
                  <Statistic
                    title={`月度预算 (${activeDaysPerMonth}天 · 自建日省 ${summary.totalBatchSavedPoints.toFixed(1)} 积分)`}
                    value={summary.monthlyCostYuan}
                    precision={2}
                    prefix="¥"
                    suffix={`(${summary.monthlyPoints.toFixed(0)}分)`}
                    styles={{ content: { fontSize: 18 } }}
                  />
                )}
              </Col>
            </Row>
          </Card>

          <Card
            size="small"
            variant="outlined"
            title={`工作流调用链路拆解（共 ${steps.length} 个环节，点击任意环节可切换下方横向比价）`}
          >
            <Flex vertical gap={10}>
              {steps.map((step) => {
                const currentModel = modelsById.get(step.modelId);
                const bd = breakdownMap.get(step.id);
                const isSelected = activeStep?.id === step.id;
                const modalityModels = activeModels.filter(
                  (m) => normalizeModality(m.modality) === step.modality,
                );
                const channelOptions = [
                  { value: 'auto', label: '自动最优路由' },
                  ...(currentModel?.channelMargins || []).map((c) => ({
                    value: c.channelId,
                    label: `${c.channelName}（¥${c.effectiveCostYuan.toFixed(3)}）`,
                  })),
                ];

                return (
                  <Card
                    key={step.id}
                    size="small"
                    variant="outlined"
                    onClick={() => setActiveStepId(step.id)}
                    style={{
                      cursor: 'pointer',
                      borderColor: isSelected ? '#1677ff' : undefined,
                      background: isSelected
                        ? 'rgba(22, 119, 255, 0.03)'
                        : undefined,
                    }}
                  >
                    <Row gutter={[10, 8]} align="middle">
                      <Col xs={24} md={5}>
                        <Input
                          size="small"
                          value={step.title}
                          onClick={(e) => e.stopPropagation()}
                          onChange={(e) =>
                            updateStep(step.id, { title: e.target.value })
                          }
                        />
                      </Col>
                      <Col xs={12} md={3}>
                        <Select<ModalityKind>
                          size="small"
                          style={{ width: '100%' }}
                          value={step.modality}
                          onClick={(e) => e.stopPropagation()}
                          onChange={(val) => {
                            const firstMatch = activeModels.find(
                              (m) => normalizeModality(m.modality) === val,
                            );
                            updateStep(step.id, {
                              modality: val,
                              modelId: firstMatch?.modelId || '',
                              channelId: 'auto',
                            });
                          }}
                          options={[
                            { value: 'multimodal', label: '对话' },
                            { value: 'image', label: '生图' },
                            { value: 'video', label: '视频' },
                            { value: 'voice', label: '语音' },
                          ]}
                        />
                      </Col>
                      <Col xs={12} md={5}>
                        <Select
                          size="small"
                          showSearch
                          style={{ width: '100%' }}
                          value={step.modelId}
                          onClick={(e) => e.stopPropagation()}
                          onChange={(val) =>
                            updateStep(step.id, {
                              modelId: val,
                              channelId: 'auto',
                            })
                          }
                          options={modalityModels.map((m) => ({
                            value: m.modelId,
                            label: m.modelId,
                          }))}
                        />
                      </Col>
                      <Col xs={12} md={4}>
                        <Select
                          size="small"
                          style={{ width: '100%' }}
                          value={step.channelId}
                          onClick={(e) => e.stopPropagation()}
                          onChange={(val) =>
                            updateStep(step.id, { channelId: val })
                          }
                          options={channelOptions}
                        />
                      </Col>
                      <Col xs={12} md={7}>
                        <Flex justify="space-between" align="center" gap={6}>
                          <Space size={6} wrap>
                            {bd && (
                              <Tag
                                color={COST_SOURCE_TAG[bd.costSource].color}
                                style={{ margin: 0 }}
                              >
                                {COST_SOURCE_TAG[bd.costSource].label}
                              </Tag>
                            )}
                            <Text strong style={{ fontSize: 12.5 }}>
                              {(bd?.batchPoints || 0).toFixed(3)} 积分
                            </Text>
                            <Text type="secondary" style={{ fontSize: 12 }}>
                              / ¥{(bd?.batchCostYuan || 0).toFixed(4)}
                            </Text>
                          </Space>
                          <Button
                            size="small"
                            danger
                            type="text"
                            icon={<DeleteOutlined />}
                            disabled={steps.length <= 1}
                            onClick={(e) => {
                              e.stopPropagation();
                              removeStep(step.id);
                            }}
                          />
                        </Flex>
                      </Col>
                    </Row>

                    <Row
                      gutter={[10, 8]}
                      style={{ marginTop: 8 }}
                      onClick={(e) => e.stopPropagation()}
                    >
                      <Col xs={12} sm={6} md={4}>
                        <InputNumber
                          size="small"
                          style={{ width: '100%' }}
                          min={0}
                          max={10000}
                          prefix="次数"
                          value={step.callsPerBatch}
                          onChange={(v) =>
                            updateStep(step.id, {
                              callsPerBatch: Number(v || 0),
                            })
                          }
                        />
                      </Col>
                      {step.modality === 'multimodal' && (
                        <>
                          <Col xs={12} sm={9} md={5}>
                            <InputNumber
                              size="small"
                              style={{ width: '100%' }}
                              min={0}
                              step={500}
                              prefix="输入"
                              suffix="tok"
                              value={step.promptTokens}
                              onChange={(v) =>
                                updateStep(step.id, {
                                  promptTokens: Number(v || 0),
                                })
                              }
                            />
                          </Col>
                          <Col xs={12} sm={9} md={5}>
                            <InputNumber
                              size="small"
                              style={{ width: '100%' }}
                              min={0}
                              step={200}
                              prefix="输出"
                              suffix="tok"
                              value={step.completionTokens}
                              onChange={(v) =>
                                updateStep(step.id, {
                                  completionTokens: Number(v || 0),
                                })
                              }
                            />
                          </Col>
                        </>
                      )}
                      {step.modality === 'image' && (
                        <>
                          <Col xs={12} sm={9} md={5}>
                            <Select<ImageResolutionSpec>
                              size="small"
                              style={{ width: '100%' }}
                              value={step.imageResolution}
                              onChange={(val) =>
                                updateStep(step.id, { imageResolution: val })
                              }
                              options={IMAGE_RESOLUTION_SPECS.map((s) => ({
                                value: s.value,
                                label: s.label,
                              }))}
                            />
                          </Col>
                          <Col xs={12} sm={9} md={4}>
                            <InputNumber
                              size="small"
                              style={{ width: '100%' }}
                              min={1}
                              max={20}
                              prefix="张数"
                              value={step.imageCount}
                              onChange={(v) =>
                                updateStep(step.id, {
                                  imageCount: Number(v || 1),
                                })
                              }
                            />
                          </Col>
                        </>
                      )}
                      {(step.modality === 'video' ||
                        step.modality === 'voice') && (
                        <Col xs={12} sm={9} md={5}>
                          <InputNumber
                            size="small"
                            style={{ width: '100%' }}
                            min={1}
                            max={600}
                            prefix={step.modality === 'video' ? '时长' : '次数'}
                            suffix={step.modality === 'video' ? '秒' : '次'}
                            value={step.unitCount}
                            onChange={(v) =>
                              updateStep(step.id, {
                                unitCount: Number(v || 1),
                              })
                            }
                          />
                        </Col>
                      )}
                    </Row>
                  </Card>
                );
              })}
            </Flex>
          </Card>

          {activeStep && (
            <Card
              size="small"
              variant="outlined"
              title={`同模态模型横向比价 · ${activeStep.title}（${MODALITY_META[activeStep.modality].label}）`}
            >
              <Alert
                style={{ marginBottom: 10 }}
                type="info"
                showIcon
                title="下方按相同调用参数横向对比同模态全部可用模型，并按真实采购人民币成本从低到高排序（自建 GPU 推理渠道免扣积分）"
              />
              <Table
                rowKey="modelId"
                size="small"
                columns={comparisonColumns}
                dataSource={comparisonRows}
                scroll={{ x: 820 }}
                pagination={{ pageSize: 8, showSizeChanger: false }}
              />
            </Card>
          )}
        </Flex>
      )}
    </Flex>
  );
};
