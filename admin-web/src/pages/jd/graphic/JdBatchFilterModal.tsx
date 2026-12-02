import { RobotOutlined, StopOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import {
  Alert,
  App,
  Flex,
  Form,
  InputNumber,
  Modal,
  Progress,
  Radio,
  Space,
  Tag,
  Typography,
} from 'antd';
import React, { useEffect, useState } from 'react';
import { jdApi } from '@/services/manage/jd';
import type { JdFilterJobStatus } from '@/services/manage/types';

const { Text } = Typography;

export interface JdBatchFilterScope {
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

interface JdBatchFilterModalProps {
  open: boolean;
  onClose: () => void;
  scope: JdBatchFilterScope;
  selectedCount: number;
  onStarted: () => void;
}

export const JdBatchFilterModal: React.FC<JdBatchFilterModalProps> = ({
  open,
  onClose,
  scope,
  selectedCount,
  onStarted,
}) => {
  const { message } = App.useApp();
  const [mode, setMode] = useState<'ai' | 'rule'>('ai');
  const [onlyUnfiltered, setOnlyUnfiltered] = useState<boolean>(true);
  const [concurrency, setConcurrency] = useState<number>(50);
  const [submitting, setSubmitting] = useState<boolean>(false);

  const { data: aiStatus } = useQuery({
    queryKey: ['jd-graphic-ai-status'],
    queryFn: () => jdApi.getJdAiStatus(),
    enabled: open,
  });

  const handleSubmit = async () => {
    setSubmitting(true);
    try {
      const res = await jdApi.startJdFilterJob({
        ...scope,
        ids: selectedCount > 0 ? scope.ids : undefined,
        mode,
        onlyUnfiltered,
        concurrency,
      });
      message.success(
        `已启动后台批量筛图：共 ${res.total} 个商品（并发 ${res.concurrency || concurrency}）`,
      );
      onStarted();
      onClose();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '启动批量筛图失败');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Modal
      open={open}
      title={
        <Space size={8}>
          <RobotOutlined />
          <span>
            {selectedCount > 0
              ? `批量智能筛图（已选 ${selectedCount} 个商品）`
              : '批量智能筛图（剔除异色 / 异款 / 重复图）'}
          </span>
        </Space>
      }
      okText="立即开始筛图"
      cancelText="取消"
      confirmLoading={submitting}
      onCancel={onClose}
      onOk={() => void handleSubmit()}
      width={540}
    >
      <Flex vertical gap={14} style={{ paddingTop: 8 }}>
        <Alert
          type="info"
          showIcon
          title="无损筛选机制：原始采集图全量保留，仅将不符图标记为「已剔除」，详情页随时可恢复。"
          description="系统会先自动用 64-bit 像素指纹剔除同图异名重复图，再把剩余图拼成单张编号网格图发给视觉模型一次甄别（单商品仅 1 次请求，极省额度）。"
        />

        <Form layout="vertical" size="middle">
          <Form.Item label="筛选模式">
            <Radio.Group
              value={mode}
              onChange={(e) => setMode(e.target.value)}
              options={[
                {
                  label: 'AI 视觉拼图精准筛图（推荐 · 可剔除异色/异款/参数不符）',
                  value: 'ai',
                },
                {
                  label: '仅规则与像素去重（0 成本极速 · 仅去重复与已知兄弟款）',
                  value: 'rule',
                },
              ]}
            />
          </Form.Item>

          {mode === 'ai' && (
            <Form.Item
              label="当前锁定视觉选图模型"
              extra="已由「AI接口 → 项目AI配置 → 京东图文」统一锁定，如需更换请前往项目AI配置修改。"
            >
              <Space size={8} wrap>
                <Tag color="blue" style={{ margin: 0 }}>
                  {aiStatus?.imageFilterModel || 'glm-5.3-flash'}
                </Tag>
                <Tag
                  color={aiStatus?.imageFilterReady ? 'success' : 'warning'}
                  style={{ margin: 0 }}
                >
                  {aiStatus?.imageFilterReady ? '通道已就绪' : '待配置通道'}
                </Tag>
              </Space>
            </Form.Item>
          )}

          <Form.Item
            label="筛图范围模式"
            tooltip="存量已筛商品若残留异色串图或非商品场景海报，可切换为强制复筛全部已采商品。"
          >
            <Radio.Group
              value={onlyUnfiltered}
              onChange={(e) => setOnlyUnfiltered(Boolean(e.target.value))}
              style={{ width: '100%' }}
            >
              <Flex vertical gap={8}>
                <Radio value={true}>
                  <span>
                    仅未筛商品（默认 · 跳过已筛与人工核验 SKU，节省额度）
                  </span>
                </Radio>
                <Radio value={false}>
                  <span>
                    强制复筛全部已采商品（用 v2
                    净筛规则清理存量异色串图与非商品场景海报）
                  </span>
                </Radio>
              </Flex>
            </Radio.Group>
          </Form.Item>

          {!onlyUnfiltered && (
            <Alert
              type="warning"
              showIcon
              style={{ marginBottom: 14 }}
              title="将对当前范围内全部已采集商品重新执行 v2 净筛"
              description="会自动启用唯一同色锁并剔除夜景光束、人物背影氛围图、拼接大字报及碎布角等非商品杂图；若 0 张合格将自动转入人工回捞池。"
            />
          )}

          <Form.Item
            label="并发数"
            style={{ marginBottom: 0 }}
            tooltip="默认 50 并发全速生成；遇到网关频控或超时会自动阶梯降速，恢复稳定后自动回升"
          >
            <InputNumber
              min={1}
              max={50}
              value={concurrency}
              onChange={(v) => setConcurrency(Number(v) || 50)}
              style={{ width: 108 }}
            />
          </Form.Item>
        </Form>
      </Flex>
    </Modal>
  );
};

interface JdFilterJobBannerProps {
  job?: JdFilterJobStatus;
  onStop: () => void;
}

export const JdFilterJobBanner: React.FC<JdFilterJobBannerProps> = ({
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
        <Flex justify="space-between" align="center" wrap gap={10}>
          <Space wrap size={8}>
            <span>
              {job.running
                ? `智能筛图「${job.scopeLabel}」进行中（${job.done} / ${job.total} · 成功 ${job.succeeded}${(job.salvageCount ?? 0) > 0 ? ` · 转回捞 ${job.salvageCount}` : ''} · 失败 ${job.failed} · 已保留 ${job.keptImages} 张 / 剔除 ${job.rejectedImages} 张）`
                : `批量筛图「${job.scopeLabel}」已完成：成功 ${job.succeeded} 个商品${(job.salvageCount ?? 0) > 0 ? `（转人工回捞 ${job.salvageCount} 个）` : ''}，保留 ${job.keptImages} 张、剔除不符图 ${job.rejectedImages} 张${job.failed > 0 ? `，失败 ${job.failed} 条` : ''}${job.stopReason ? `（${job.stopReason}）` : ''}`}
            </span>
            {job.model && (
              <Tag color="blue" style={{ margin: 0 }}>
                {job.model}
              </Tag>
            )}
            {job.effectiveConcurrency !== undefined &&
            job.concurrency !== undefined &&
            job.effectiveConcurrency < job.concurrency ? (
              <Tag color="orange" style={{ margin: 0 }}>
                动态并发 {job.effectiveConcurrency} / {job.concurrency}
              </Tag>
            ) : (job.effectiveConcurrency ?? job.concurrency) !== undefined &&
              (job.effectiveConcurrency ?? job.concurrency ?? 0) > 0 ? (
              <Tag color="geekblue" style={{ margin: 0 }}>
                并发 {job.effectiveConcurrency ?? job.concurrency}
              </Tag>
            ) : null}
          </Space>
          {job.running && (
            <a
              style={{ color: '#cf1322', fontSize: 13 }}
              onClick={onStop}
            >
              <StopOutlined /> 停止筛图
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
              type={
                job.effectiveConcurrency !== undefined &&
                job.concurrency !== undefined &&
                job.effectiveConcurrency < job.concurrency
                  ? 'warning'
                  : 'secondary'
              }
              style={{ fontSize: 12 }}
            >
              {job.throttleNote}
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
