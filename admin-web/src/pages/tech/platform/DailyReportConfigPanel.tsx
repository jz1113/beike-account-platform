import {
  BellOutlined,
  CheckCircleOutlined,
  ClockCircleOutlined,
  CopyOutlined,
  EyeInvisibleOutlined,
  EyeOutlined,
  FileTextOutlined,
  ReloadOutlined,
  SendOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  App,
  Button,
  Card,
  Col,
  Flex,
  Form,
  Input,
  Modal,
  Popconfirm,
  Row,
  Segmented,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import dayjs from 'dayjs';
import React, { useEffect, useRef, useState } from 'react';
import { platformApi } from '@/services/manage/platform';
import type {
  DailyReportChannelType,
  DailyReportConfig,
  DailyReportSendLog,
} from '@/services/manage/types';
import { PLATFORM_BIZ_META, type PlatformPullBizKey } from './platformMeta';

const { Text } = Typography;

const CHANNEL_OPTIONS: Array<{
  label: string;
  value: DailyReportChannelType;
  hint: string;
}> = [
  {
    label: '企业微信群机器人（推荐）',
    value: 'wecom',
    hint: 'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...',
  },
  {
    label: '飞书群机器人',
    value: 'feishu',
    hint: 'https://open.feishu.cn/open-apis/bot/v2/hook/...',
  },
  {
    label: '钉钉群机器人',
    value: 'dingtalk',
    hint: 'https://oapi.dingtalk.com/robot/send?access_token=...',
  },
];

const QUICK_DEADLINES = ['17:30', '18:00', '18:30', '19:00', '20:00'];
const BEIJING_OFFSET_MS = 8 * 60 * 60 * 1000;

function detectChannelFromUrl(url: string): DailyReportChannelType | null {
  const lower = url.trim().toLowerCase();
  if (lower.includes('qyapi.weixin.qq.com')) return 'wecom';
  if (
    lower.includes('open.feishu.cn') ||
    lower.includes('open.larksuite.com')
  ) {
    return 'feishu';
  }
  if (lower.includes('oapi.dingtalk.com')) return 'dingtalk';
  return null;
}

export interface DailyReportConfigPanelProps {
  bizLine: PlatformPullBizKey;
  config: DailyReportConfig;
  sends: DailyReportSendLog[];
  loading?: boolean;
  onUpdated: () => Promise<void>;
}

export const DailyReportConfigPanel: React.FC<DailyReportConfigPanelProps> = ({
  bizLine,
  config,
  sends,
  loading,
  onUpdated,
}) => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [form] = Form.useForm<DailyReportConfig>();
  const [showWebhook, setShowWebhook] = useState(false);
  const [saving, setSaving] = useState(false);
  const [sendingMode, setSendingMode] = useState<'test' | 'manual' | null>(
    null,
  );
  const [previewMode, setPreviewMode] = useState<'realtime' | 'deadline'>(
    'realtime',
  );
  const [detailLog, setDetailLog] = useState<DailyReportSendLog | null>(null);

  const meta = PLATFORM_BIZ_META[bizLine];
  const enabledWatch = Form.useWatch('enabled', form) ?? config.enabled;
  const deadlineWatch = Form.useWatch('deadline', form) ?? config.deadline;
  const channelWatch =
    Form.useWatch('channelType', form) ?? config.channelType ?? 'wecom';

  const lastConfigSignatureRef = useRef<string | null>(null);
  const configSignature = `${bizLine}:${config.updatedAt ?? ''}`;

  useEffect(() => {
    const versionChanged = lastConfigSignatureRef.current !== configSignature;
    if (!versionChanged && form.isFieldsTouched()) {
      return;
    }
    lastConfigSignatureRef.current = configSignature;
    form.setFieldsValue(config);
    setShowWebhook(false);
  }, [config, configSignature, form]);

  const {
    data: preview,
    isFetching: previewLoading,
    refetch: refetchPreview,
  } = useQuery({
    queryKey: ['daily-report-preview', bizLine, previewMode],
    queryFn: () => platformApi.previewDailyReport(bizLine, previewMode),
  });

  const bizSends = sends.filter((item) => item.bizLine === bizLine);
  const todayStr = new Date(Date.now() + BEIJING_OFFSET_MS)
    .toISOString()
    .slice(0, 10);
  const sentToday = config.lastOfficialSentDate === todayStr;

  const currentChannelMeta =
    CHANNEL_OPTIONS.find((opt) => opt.value === channelWatch) ||
    CHANNEL_OPTIONS[0];

  const handleSave = async (values: DailyReportConfig) => {
    if (saving) return;
    setSaving(true);
    try {
      const saved = await platformApi.saveDailyReportConfig(bizLine, {
        ...config,
        ...values,
        bizLine,
      });
      lastConfigSignatureRef.current = `${bizLine}:${saved.updatedAt ?? ''}`;
      form.setFieldsValue(saved);
      message.success(`「${meta.title}」每日日报配置已保存`);
      await Promise.all([
        onUpdated(),
        queryClient.invalidateQueries({
          queryKey: ['daily-report-preview', bizLine],
        }),
      ]);
    } catch (err) {
      message.error(
        err instanceof Error ? err.message : '保存每日日报配置失败',
      );
    } finally {
      setSaving(false);
    }
  };

  const handleSend = async (triggerType: 'test' | 'manual') => {
    if (sendingMode !== null) return;
    const vals = form.getFieldsValue();
    const webhook = (vals.webhookUrl ?? config.webhookUrl ?? '').trim();
    if (!webhook) {
      message.warning('请先填写群机器人 Webhook 地址再发送');
      return;
    }
    setSendingMode(triggerType);
    try {
      const res = await platformApi.sendDailyReport(bizLine, {
        triggerType,
        channelType: vals.channelType || config.channelType,
        webhookUrl: webhook,
        deadline: vals.deadline || config.deadline,
      });
      message.success(
        triggerType === 'test'
          ? `测试日报已推送至群机器人（共 ${res.chunks.length} 段，不影响今日定时自动任务）`
          : `今日正式日报已推送至群机器人（${res.reportDate}）`,
      );
      await onUpdated();
    } catch (err) {
      message.error(
        err instanceof Error ? err.message : '推送日报失败，请稍后重试',
      );
    } finally {
      setSendingMode(null);
    }
  };

  const logColumns: ColumnsType<DailyReportSendLog> = [
    {
      title: '推送时间',
      dataIndex: 'createdAt',
      width: 165,
      render: (val: number) =>
        val ? dayjs(val).format('YYYY-MM-DD HH:mm:ss') : '-',
    },
    {
      title: '报表日期',
      dataIndex: 'reportDate',
      width: 120,
      render: (val: string, row) => (
        <Space size={4}>
          <Text>{val}</Text>
          <Text type="secondary" style={{ fontSize: 12 }}>
            {row.deadline}
          </Text>
        </Space>
      ),
    },
    {
      title: '触发方式',
      dataIndex: 'triggerType',
      width: 110,
      render: (val: string) => {
        if (val === 'auto') return <Tag color="blue">定时自动</Tag>;
        if (val === 'manual') return <Tag color="purple">手动正式</Tag>;
        return <Tag color="cyan">测试验证</Tag>;
      },
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 100,
      render: (val: string) =>
        val === 'ok' ? (
          <Tag color="success">推送成功</Tag>
        ) : (
          <Tag color="error">推送失败</Tag>
        ),
    },
    {
      title: '耗时',
      dataIndex: 'durationMs',
      width: 90,
      render: (val: number) => <Text type="secondary">{val || 1} ms</Text>,
    },
    {
      title: '操作 / 触发来源',
      dataIndex: 'actorName',
      width: 125,
      render: (val: string) => val || '系统定时任务',
    },
    {
      title: '说明 / 失败详情',
      dataIndex: 'errorMsg',
      ellipsis: true,
      render: (val: string, row) =>
        val ? (
          <Text type="danger">{val}</Text>
        ) : (
          <Text type="secondary">
            {row.contentPreview?.split('\n')[0] || '推送正常完成'}
          </Text>
        ),
    },
    {
      title: '报文',
      key: 'preview',
      width: 85,
      align: 'right',
      render: (_, row) => (
        <Button
          type="link"
          size="small"
          style={{ padding: 0 }}
          onClick={() => setDetailLog(row)}
        >
          查看原文
        </Button>
      ),
    },
  ];

  return (
    <Flex vertical gap={14}>
      {/* 区块 1：每日群机器人日报配置（纯单栏上下布局） */}
      <Card
        variant="outlined"
        loading={loading}
        style={{
          borderRadius: 12,
          borderColor: 'var(--ant-color-border-secondary)',
        }}
        title={
          <Space size={8} wrap>
            <BellOutlined style={{ color: 'var(--ant-blue-7)' }} />
            <Text strong style={{ fontSize: 15 }}>
              {meta.title} · 每日日报群机器人推送
            </Text>
            <Tag color={enabledWatch ? 'success' : 'default'}>
              {enabledWatch
                ? `已开启 · 每日 ${deadlineWatch || '18:00'} 自动推送`
                : '未开启定时推送'}
            </Tag>
            {sentToday && (
              <Tag icon={<CheckCircleOutlined />} color="processing">
                今日 ({todayStr}) 正式日报已推送
              </Tag>
            )}
          </Space>
        }
        extra={
          config.updatedAt ? (
            <Text type="secondary" style={{ fontSize: 12 }}>
              最近保存：{dayjs(config.updatedAt).format('YYYY-MM-DD HH:mm')}
            </Text>
          ) : null
        }
      >
        <Form
          form={form}
          layout="vertical"
          initialValues={config}
          onFinish={handleSave}
        >
          <Row gutter={16}>
            <Col xs={24} md={10}>
              <Form.Item
                name="channelType"
                label="群机器人平台"
                rules={[{ required: true }]}
              >
                <Select
                  options={CHANNEL_OPTIONS.map((o) => ({
                    label: o.label,
                    value: o.value,
                  }))}
                />
              </Form.Item>
            </Col>
            <Col xs={24} md={14}>
              <Form.Item
                label={
                  <Space size={8}>
                    <span>每日统计截止与推送时间（北京时间 HH:MM）</span>
                    <ClockCircleOutlined
                      style={{ color: 'var(--ant-color-text-secondary)' }}
                    />
                  </Space>
                }
                required
              >
                <Flex gap={8} align="center" wrap>
                  <Form.Item
                    name="deadline"
                    noStyle
                    rules={[
                      { required: true, message: '请输入 HH:MM 格式时间' },
                      {
                        pattern: /^([01]\d|2[0-3]):[0-5]\d$/,
                        message: '时间格式须为 HH:MM（如 18:00）',
                      },
                    ]}
                  >
                    <Input
                      placeholder="18:00"
                      style={{
                        width: 120,
                        fontFamily:
                          'ui-monospace, SFMono-Regular, Menlo, monospace',
                      }}
                    />
                  </Form.Item>
                  <Space size={4} wrap>
                    {QUICK_DEADLINES.map((t) => (
                      <Button
                        key={t}
                        size="small"
                        type={deadlineWatch === t ? 'primary' : 'default'}
                        ghost={deadlineWatch === t}
                        onClick={() => form.setFieldValue('deadline', t)}
                      >
                        {t}
                      </Button>
                    ))}
                  </Space>
                </Flex>
              </Form.Item>
            </Col>
          </Row>

          <Form.Item
            label="群机器人 Webhook 地址"
            extra={
              <Text type="secondary" style={{ fontSize: 12 }}>
                示例格式：{currentChannelMeta.hint}（到达设定时间后统计当天
                00:00 至截止点数据自动推送，同日仅自动发一次不重复）
              </Text>
            }
          >
            <Form.Item name="webhookUrl" noStyle>
              <Input
                type={showWebhook ? 'text' : 'password'}
                placeholder={currentChannelMeta.hint}
                style={{
                  fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace',
                }}
                onChange={(e) => {
                  const detected = detectChannelFromUrl(e.target.value);
                  if (detected && detected !== channelWatch) {
                    form.setFieldValue('channelType', detected);
                  }
                }}
                suffix={
                  <Space size={8}>
                    <Tooltip title={showWebhook ? '隐藏密钥' : '显示完整地址'}>
                      <span
                        style={{
                          cursor: 'pointer',
                          color: 'var(--ant-color-text-secondary)',
                        }}
                        onClick={() => setShowWebhook((v) => !v)}
                      >
                        {showWebhook ? (
                          <EyeInvisibleOutlined />
                        ) : (
                          <EyeOutlined />
                        )}
                      </span>
                    </Tooltip>
                    <Tooltip title="复制 Webhook 地址">
                      <CopyOutlined
                        style={{
                          cursor: 'pointer',
                          color: 'var(--ant-color-text-secondary)',
                        }}
                        onClick={async () => {
                          const val = form.getFieldValue('webhookUrl') || '';
                          if (!val) {
                            message.warning('当前地址为空');
                            return;
                          }
                          try {
                            await navigator.clipboard.writeText(val);
                            message.success('Webhook 地址已复制');
                          } catch {
                            message.warning('剪贴板受限，请手动选择复制');
                          }
                        }}
                      />
                    </Tooltip>
                  </Space>
                }
              />
            </Form.Item>
          </Form.Item>

          <Flex
            justify="space-between"
            align="center"
            wrap
            gap={12}
            style={{
              borderTop: '1px solid var(--ant-color-border-secondary)',
              paddingTop: 14,
              marginTop: 4,
            }}
          >
            <Space size={24} wrap>
              <Space size={8}>
                <Form.Item name="enabled" valuePropName="checked" noStyle>
                  <Switch checkedChildren="开启" unCheckedChildren="停用" />
                </Form.Item>
                <Text>启用每日定时自动推送</Text>
              </Space>
              <Space size={8}>
                <Form.Item name="skipWeekend" valuePropName="checked" noStyle>
                  <Switch checkedChildren="跳过" unCheckedChildren="照常" />
                </Form.Item>
                <Text type="secondary">周末免打扰（周六日不自动推送）</Text>
              </Space>
            </Space>

            <Space size={8} wrap>
              <Button
                icon={<ThunderboltOutlined />}
                loading={sendingMode === 'test'}
                disabled={sendingMode === 'manual'}
                onClick={() => void handleSend('test')}
              >
                测试「{meta.title}」日报
              </Button>
              <Popconfirm
                title={`确认立即发送「${meta.title}」今日正式日报？`}
                description="发送后将标记今日已完成正式推送，到达定时点时不再重复补发。"
                onConfirm={() => void handleSend('manual')}
              >
                <Button
                  icon={<SendOutlined />}
                  loading={sendingMode === 'manual'}
                  disabled={sendingMode === 'test'}
                >
                  立即推送今日正式日报
                </Button>
              </Popconfirm>
              <Button
                type="primary"
                loading={saving}
                onClick={() => form.submit()}
              >
                保存「{meta.title}」日报配置
              </Button>
            </Space>
          </Flex>
        </Form>
      </Card>

      {/* 区块 2：全宽实时日报内容预览 */}
      <Card
        variant="outlined"
        style={{
          borderRadius: 12,
          borderColor: 'var(--ant-color-border-secondary)',
        }}
        title={
          <Space size={8} wrap>
            <FileTextOutlined style={{ color: 'var(--ant-blue-7)' }} />
            <Text strong style={{ fontSize: 15 }}>
              日报正文实时预览
            </Text>
            {preview?.windowLabel && (
              <Tag color="blue" style={{ margin: 0 }}>
                {preview.reportDate} · {preview.windowLabel}
              </Tag>
            )}
          </Space>
        }
        extra={
          <Space size={8} wrap>
            <Segmented<'realtime' | 'deadline'>
              size="small"
              value={previewMode}
              onChange={(val) => setPreviewMode(val)}
              options={[
                { label: '当前实时数据', value: 'realtime' },
                { label: '按今日截止口径', value: 'deadline' },
              ]}
            />
            <Button
              size="small"
              icon={<ReloadOutlined />}
              loading={previewLoading}
              onClick={() => void refetchPreview()}
            >
              刷新
            </Button>
            <Button
              size="small"
              icon={<CopyOutlined />}
              onClick={async () => {
                if (!preview?.content) return;
                try {
                  await navigator.clipboard.writeText(preview.content);
                  message.success('已复制日报全文');
                } catch {
                  message.warning('剪贴板受限，请手动选择复制');
                }
              }}
            >
              复制正文
            </Button>
          </Space>
        }
      >
        <pre
          style={{
            margin: 0,
            padding: 16,
            borderRadius: 8,
            background: 'var(--ant-color-fill-tertiary)',
            border: '1px solid var(--ant-color-border-secondary)',
            color: 'var(--ant-color-text-heading)',
            fontSize: 13,
            lineHeight: 1.7,
            fontFamily:
              'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
            whiteSpace: 'pre-wrap',
            wordBreak: 'break-word',
            maxHeight: 360,
            overflow: 'auto',
          }}
        >
          {preview?.content || '正在加载当日实时统计预览...'}
        </pre>
      </Card>

      {/* 区块 3：全宽最近推送记录 */}
      <Card
        variant="outlined"
        style={{
          borderRadius: 12,
          borderColor: 'var(--ant-color-border-secondary)',
        }}
        styles={{ body: { padding: 0 } }}
        title={
          <Space size={8}>
            <ClockCircleOutlined style={{ color: 'var(--ant-blue-7)' }} />
            <Text strong style={{ fontSize: 15 }}>
              最近推送记录
            </Text>
            <Tag>{`${bizSends.length} 条`}</Tag>
          </Space>
        }
      >
        <Table<DailyReportSendLog>
          rowKey="id"
          size="middle"
          columns={logColumns}
          dataSource={bizSends}
          pagination={{ pageSize: 6, hideOnSinglePage: true }}
          scroll={{ x: 960 }}
          locale={{
            emptyText: '暂无历史推送记录，配置后可点击「发送测试推送」验证',
          }}
        />
      </Card>

      <Modal
        centered
        destroyOnHidden
        open={Boolean(detailLog)}
        onCancel={() => setDetailLog(null)}
        footer={null}
        width={680}
        title={
          detailLog
            ? `推送正文存档 · ${detailLog.reportDate} (${detailLog.triggerType === 'auto' ? '定时自动' : detailLog.triggerType === 'manual' ? '手动正式' : '测试验证'})`
            : '推送正文存档'
        }
      >
        <pre
          style={{
            margin: 0,
            padding: 14,
            borderRadius: 8,
            background: 'var(--ant-color-fill-tertiary)',
            color: 'var(--ant-color-text)',
            fontSize: 12.5,
            lineHeight: 1.65,
            whiteSpace: 'pre-wrap',
            wordBreak: 'break-word',
            maxHeight: 460,
            overflow: 'auto',
          }}
        >
          {detailLog?.contentPreview || '无内容记录'}
        </pre>
      </Modal>
    </Flex>
  );
};
