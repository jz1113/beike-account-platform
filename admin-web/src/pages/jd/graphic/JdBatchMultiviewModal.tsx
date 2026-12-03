import {
  AppstoreOutlined,
  ReloadOutlined,
  StopOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Flex,
  Form,
  InputNumber,
  Modal,
  Progress,
  Radio,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
} from 'antd';
import React, { useEffect, useState } from 'react';
import { jdApi } from '@/services/manage/jd';
import type {
  JdMultiviewJobStatus,
  JdMultiviewPlan,
  JdMultiviewPlanCategory,
} from '@/services/manage/types';

const { Text } = Typography;

const CONCURRENCY_TOOLTIP =
  '默认 50 并发全速生成；遇到网关频控或超时会自动阶梯降速，恢复稳定后自动回升';

function renderConcurrencyTag(job: JdMultiviewJobStatus): React.ReactNode {
  const configured = job.concurrency;
  const effective = job.effectiveConcurrency;
  if (
    effective !== undefined &&
    configured !== undefined &&
    effective < configured
  ) {
    return (
      <Tag color="orange" style={{ margin: 0 }}>
        动态并发 {effective} / {configured}
      </Tag>
    );
  }
  const shown = effective ?? configured;
  if (shown !== undefined && shown > 0) {
    return (
      <Tag color="geekblue" style={{ margin: 0 }}>
        并发 {shown}
      </Tag>
    );
  }
  return null;
}

function isThrottledDown(job: JdMultiviewJobStatus): boolean {
  return (
    job.effectiveConcurrency !== undefined &&
    job.concurrency !== undefined &&
    job.effectiveConcurrency < job.concurrency
  );
}

export interface JdBatchMultiviewScope {
  ids?: number[];
  assignDate?: string;
  startDate?: string;
  endDate?: string;
  nodeKey?: string;
  catL1?: string;
  catL2?: string;
  catL3?: string;
  skillCluster?: string;
  keyword?: string;
}

interface JdBatchMultiviewModalProps {
  open: boolean;
  onClose: () => void;
  scope: JdBatchMultiviewScope;
  selectedCount: number;
  job?: JdMultiviewJobStatus;
  onStarted: () => void;
  onStop: () => void;
}

export const JdBatchMultiviewModal: React.FC<JdBatchMultiviewModalProps> = ({
  open,
  onClose,
  scope,
  selectedCount,
  job,
  onStarted,
  onStop,
}) => {
  const { message } = App.useApp();
  const [categoryLevel, setCategoryLevel] = useState<
    'cat_l2' | 'cat_l3' | 'all'
  >('cat_l2');
  const [perCategoryLimit, setPerCategoryLimit] = useState<number>(50);
  const [onlyFiltered, setOnlyFiltered] = useState<boolean>(true);
  const [labelMode, setLabelMode] = useState<'none' | 'zh'>('none');
  const [concurrency, setConcurrency] = useState<number>(50);
  const [submitting, setSubmitting] = useState<boolean>(false);

  const effectiveLimit = categoryLevel === 'all' ? 5000 : perCategoryLimit;
  const isSelectedMode = selectedCount > 0;
  const isJobRunning = Boolean(job?.running);

  const {
    data: plan,
    isLoading: planLoading,
    isFetching: planFetching,
    refetch: refetchPlan,
  } = useQuery<JdMultiviewPlan>({
    queryKey: [
      'jd-graphic-multiview-plan',
      categoryLevel,
      effectiveLimit,
      onlyFiltered,
      scope.assignDate,
      scope.startDate,
      scope.endDate,
      scope.nodeKey,
      scope.catL1,
      scope.catL2,
      scope.catL3,
      scope.skillCluster,
      scope.keyword,
    ],
    queryFn: () =>
      jdApi.getJdMultiviewPlan({
        categoryLevel,
        perCategoryLimit: effectiveLimit,
        onlyFiltered,
        assignDate: scope.assignDate,
        startDate: scope.startDate,
        endDate: scope.endDate,
        nodeKey: scope.nodeKey,
        catL1: scope.catL1,
        catL2: scope.catL2,
        catL3: scope.catL3,
        skillCluster: scope.skillCluster,
        keyword: scope.keyword,
      }),
    enabled: open && !isSelectedMode,
  });

  const handleSubmit = async () => {
    setSubmitting(true);
    try {
      const res = await jdApi.startJdMultiviewJob({
        ...scope,
        ids: isSelectedMode ? scope.ids : undefined,
        categoryLevel,
        perCategoryLimit: effectiveLimit,
        onlyFiltered,
        labelMode,
        keepWearer: false,
        concurrency,
      });
      message.success(
        `已启动 16:9 多视图批量生成：共计划 ${res.total} 个 SKU（并发 ${res.concurrency || concurrency}）`,
      );
      onStarted();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '启动批量生成多视图失败');
    } finally {
      setSubmitting(false);
    }
  };

  const plannedTotal = isSelectedMode
    ? selectedCount
    : (plan?.totalPlanned ?? 0);

  return (
    <Modal
      open={open}
      destroyOnHidden
      width={720}
      title={
        <Space size={8}>
          <AppstoreOutlined />
          <span>
            {isSelectedMode
              ? `批量生成 16:9 多视图（已选 ${selectedCount} 个商品）`
              : '批量生成 16:9 多视图档案板（类目限额调度器）'}
          </span>
        </Space>
      }
      onCancel={onClose}
      footer={
        <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
          <Text type="secondary" style={{ fontSize: 12 }}>
            无背面参考图自动锁定禁造背面 · 默认输出 4K 无字净板以防下游展板串字
          </Text>
          <Space>
            <Button onClick={onClose}>关闭</Button>
            {isJobRunning ? (
              <Button danger icon={<StopOutlined />} onClick={onStop}>
                停止当前调度任务
              </Button>
            ) : (
              <Button
                type="primary"
                loading={submitting}
                disabled={
                  submitting ||
                  (!isSelectedMode && (planLoading || plannedTotal <= 0))
                }
                onClick={() => void handleSubmit()}
              >
                {plannedTotal > 0
                  ? `立即生成多视图（${plannedTotal} 条）`
                  : '当前无可生成 SKU'}
              </Button>
            )}
          </Space>
        </Flex>
      }
    >
      <Flex vertical gap={14} style={{ paddingTop: 6 }}>
        <Alert
          type="info"
          showIcon
          title="16:9 唯一视觉锚点规范：只用同色净图、缺背不造背、无字防串字"
          description="系统仅读取已筛保留的同色 SKU 图片编译 4K 16:9 多视图 PNG 并本地持久化，供下游单图四镜头并发直出唯一锚定。"
        />

        {job && job.total > 0 && (
          <Alert
            type={
              job.running
                ? 'info'
                : job.failed > 0 || job.stopReason
                  ? 'warning'
                  : 'success'
            }
            showIcon
            title={
              <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
                <Space wrap size={8}>
                  <span>
                    {job.running
                      ? `后台批量调度进行中（${job.done} / ${job.total} · 成功 ${job.succeeded} · 失败 ${job.failed}）`
                      : `最近一次批量多视图任务：成功 ${job.succeeded} / ${job.total}${job.failed > 0 ? `，失败 ${job.failed}` : ''}${job.stopReason ? `（${job.stopReason}）` : ''}`}
                  </span>
                  {job.model && (
                    <Tag color="blue" style={{ margin: 0 }}>
                      {job.model}
                    </Tag>
                  )}
                  {renderConcurrencyTag(job)}
                </Space>
              </Flex>
            }
            description={
              <Flex vertical gap={6}>
                <Progress
                  percent={Math.round(
                    ((job.done || 0) / Math.max(1, job.total)) * 100,
                  )}
                  size="small"
                  status={job.running ? 'active' : 'normal'}
                />
                {job.throttleNote && (
                  <Text
                    type={isThrottledDown(job) ? 'warning' : 'secondary'}
                    style={{ fontSize: 12 }}
                  >
                    {job.throttleNote}
                  </Text>
                )}
                {job.running && (job.currentSkus?.length ?? 0) > 0 && (
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    正在生成：{job.currentSkus.join('、')}
                  </Text>
                )}
                {job.failures && job.failures.length > 0 && (
                  <Text type="danger" style={{ fontSize: 12 }}>
                    失败样例：{job.failures[0].skuId} — {job.failures[0].error}
                  </Text>
                )}
              </Flex>
            }
          />
        )}

        <Form layout="vertical" size="middle">
          {!isSelectedMode ? (
            <>
              <Form.Item label="调度限额模式">
                <Radio.Group
                  value={categoryLevel}
                  onChange={(e) =>
                    setCategoryLevel(
                      e.target.value as 'cat_l2' | 'cat_l3' | 'all',
                    )
                  }
                  style={{ width: '100%' }}
                >
                  <Flex vertical gap={8}>
                    <Radio value="cat_l2">
                      按二级类目每类 {perCategoryLimit} 条（推荐 ·
                      兼顾全品类覆盖与成本）
                    </Radio>
                    <Radio value="cat_l3">
                      按三级类目每类 {perCategoryLimit} 条（精细补齐小类目）
                    </Radio>
                    <Radio value="all">
                      当前筛选范围全量（不设单类目限额，补齐全部待生成商品）
                    </Radio>
                  </Flex>
                </Radio.Group>
              </Form.Item>

              <Flex
                gap={16}
                align="center"
                wrap="wrap"
                style={{ marginBottom: 14 }}
              >
                {categoryLevel !== 'all' && (
                  <Form.Item
                    label="每类目上限（含已生成）"
                    style={{ marginBottom: 0 }}
                  >
                    <InputNumber
                      min={1}
                      max={500}
                      value={perCategoryLimit}
                      onChange={(v) => setPerCategoryLimit(Number(v) || 50)}
                      style={{ width: 112 }}
                    />
                  </Form.Item>
                )}

                <Form.Item
                  label="前置筛图门禁"
                  style={{ marginBottom: 0 }}
                  tooltip="推荐仅对已完成 AI 筛图或人工核验的 SKU 生成多视图，防止异色图污染"
                >
                  <Switch
                    checked={onlyFiltered}
                    onChange={setOnlyFiltered}
                    checkedChildren="仅已筛净图"
                    unCheckedChildren="含未筛商品"
                  />
                </Form.Item>

                <Form.Item label="展板标签" style={{ marginBottom: 0 }}>
                  <Radio.Group
                    size="small"
                    optionType="button"
                    value={labelMode}
                    onChange={(e) =>
                      setLabelMode(e.target.value as 'none' | 'zh')
                    }
                    options={[
                      { label: '无字净板（推荐）', value: 'none' },
                      { label: '纯汉字短标', value: 'zh' },
                    ]}
                  />
                </Form.Item>

                <Form.Item
                  label="并发数"
                  style={{ marginBottom: 0 }}
                  tooltip={CONCURRENCY_TOOLTIP}
                >
                  <InputNumber
                    min={1}
                    max={50}
                    value={concurrency}
                    onChange={(v) => setConcurrency(Number(v) || 50)}
                    style={{ width: 88 }}
                  />
                </Form.Item>
              </Flex>

              <Flex
                justify="space-between"
                align="center"
                wrap="wrap"
                gap={8}
                style={{ marginBottom: 8 }}
              >
                <Space size={8} wrap>
                  <Text strong style={{ fontSize: 13 }}>
                    类目配额实时测算（零扣费）
                  </Text>
                  {plan && (
                    <>
                      <Tag style={{ margin: 0 }}>
                        类目 {plan.categoriesCount} 个
                      </Tag>
                      <Tag color="green" style={{ margin: 0 }}>
                        可用 {plan.totalReady}
                      </Tag>
                      <Tag color="blue" style={{ margin: 0 }}>
                        已生 {plan.alreadyMultiview}
                      </Tag>
                      <Tag color="gold" style={{ margin: 0 }}>
                        本次拟生成 {plan.totalPlanned}
                      </Tag>
                    </>
                  )}
                </Space>
                <Button
                  size="small"
                  icon={<ReloadOutlined />}
                  loading={planFetching}
                  onClick={() => void refetchPlan()}
                >
                  刷新测算
                </Button>
              </Flex>

              <Table<JdMultiviewPlanCategory>
                rowKey="category"
                size="small"
                loading={planLoading}
                dataSource={plan?.categories || []}
                pagination={false}
                scroll={{ y: 220 }}
                locale={{ emptyText: '当前筛选条件下暂无符合条件的商品' }}
                columns={[
                  {
                    title:
                      categoryLevel === 'cat_l3'
                        ? '三级类目'
                        : categoryLevel === 'cat_l2'
                          ? '二级类目'
                          : '统计范围',
                    dataIndex: 'category',
                    ellipsis: true,
                  },
                  {
                    title: '已筛可用',
                    dataIndex: 'totalReady',
                    width: 86,
                    align: 'right',
                  },
                  {
                    title: '已有多视图',
                    dataIndex: 'alreadyMultiview',
                    width: 96,
                    align: 'right',
                  },
                  {
                    title: '待补全',
                    dataIndex: 'pendingCount',
                    width: 82,
                    align: 'right',
                  },
                  {
                    title: '本次拟生成',
                    dataIndex: 'plannedCount',
                    width: 102,
                    align: 'right',
                    render: (v: number) => (
                      <Tag
                        color={v > 0 ? 'blue' : 'default'}
                        style={{ margin: 0 }}
                      >
                        {v} 条
                      </Tag>
                    ),
                  },
                ]}
              />
            </>
          ) : (
            <Flex gap={16} align="center" wrap="wrap">
              <Form.Item label="展板标签" style={{ marginBottom: 0 }}>
                <Radio.Group
                  size="small"
                  optionType="button"
                  value={labelMode}
                  onChange={(e) =>
                    setLabelMode(e.target.value as 'none' | 'zh')
                  }
                  options={[
                    { label: '无字净板（推荐）', value: 'none' },
                    { label: '纯汉字短标', value: 'zh' },
                  ]}
                />
              </Form.Item>
              <Form.Item
                label="并发数"
                style={{ marginBottom: 0 }}
                tooltip={CONCURRENCY_TOOLTIP}
              >
                <InputNumber
                  min={1}
                  max={50}
                  value={concurrency}
                  onChange={(v) => setConcurrency(Number(v) || 50)}
                  style={{ width: 88 }}
                />
              </Form.Item>
            </Flex>
          )}
        </Form>
      </Flex>
    </Modal>
  );
};

interface JdMultiviewJobBannerProps {
  job?: JdMultiviewJobStatus;
  onStop: () => void;
}

export const JdMultiviewJobBanner: React.FC<JdMultiviewJobBannerProps> = ({
  job,
  onStop,
}) => {
  const [dismissed, setDismissed] = useState(false);

  useEffect(() => {
    if (job?.running) {
      setDismissed(false);
    }
  }, [job?.running, job?.jobId]);

  if (!job || job.total <= 0 || (dismissed && !job.running)) {
    return null;
  }

  return (
    <Alert
      type={
        job.running
          ? 'info'
          : job.failed > 0 || job.stopReason
            ? 'warning'
            : 'success'
      }
      showIcon
      closable={job.running ? false : { onClose: () => setDismissed(true) }}
      title={
        <Flex justify="space-between" align="center" wrap="wrap" gap={10}>
          <Space wrap size={8}>
            <span>
              {job.running
                ? `16:9 多视图批量调度「${job.scopeLabel}」进行中（${job.done} / ${job.total} · 成功 ${job.succeeded} · 失败 ${job.failed}）`
                : `16:9 多视图批量调度「${job.scopeLabel}」已完成：成功 ${job.succeeded} / ${job.total}${job.failed > 0 ? `，失败 ${job.failed} 条` : ''}${job.stopReason ? `（${job.stopReason}）` : ''}`}
            </span>
            {job.model && (
              <Tag color="blue" style={{ margin: 0 }}>
                {job.model}
              </Tag>
            )}
            {renderConcurrencyTag(job)}
          </Space>
          {job.running && (
            <a style={{ color: '#cf1322', fontSize: 13 }} onClick={onStop}>
              <StopOutlined /> 停止生成
            </a>
          )}
        </Flex>
      }
      description={
        <Flex vertical gap={4}>
          <Progress
            percent={Math.round(
              ((job.done || 0) / Math.max(1, job.total)) * 100,
            )}
            size="small"
            status={job.running ? 'active' : 'normal'}
          />
          {job.throttleNote && (
            <Text
              type={isThrottledDown(job) ? 'warning' : 'secondary'}
              style={{ fontSize: 12 }}
            >
              {job.throttleNote}
            </Text>
          )}
          {job.running && (job.currentSkus?.length ?? 0) > 0 && (
            <Text type="secondary" style={{ fontSize: 12 }}>
              正在编译：{job.currentSkus.join('、')}
            </Text>
          )}
          {job.failures && job.failures.length > 0 && (
            <Text type="secondary" style={{ fontSize: 12 }}>
              失败样例：{job.failures[0].skuId} — {job.failures[0].error}
            </Text>
          )}
        </Flex>
      }
    />
  );
};
