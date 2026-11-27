import { CopyOutlined } from '@ant-design/icons';
import type { ProColumns } from '@ant-design/pro-components';
import {
  PageContainer,
  ProCard,
  ProForm,
  ProFormSelect,
  ProFormSwitch,
  ProFormText,
  ProTable,
} from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useAccess } from '@umijs/max';
import {
  Alert,
  App,
  Button,
  Col,
  Flex,
  Input,
  Popconfirm,
  Row,
  Select,
  Space,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useState } from 'react';
import { novelApi } from '@/services/novel/api';
import type { PullLogItem, SystemConfig } from '@/services/novel/types';
import { generateMeituanSign } from '@/utils/meituanSign';

const { Text, Paragraph } = Typography;

type EndpointKey =
  | 'book_list'
  | 'book_info'
  | 'volume_list'
  | 'chapter_list'
  | 'chapter_content';

const ENDPOINT_PATH_MAP: Record<EndpointKey, string> = {
  book_list: '/sign/book/list',
  book_info: '/book/info',
  volume_list: '/volume/list',
  chapter_list: '/chapter/list',
  chapter_content: '/chapter/content',
};

function randomHex(length: number): string {
  const chars = '0123456789abcdef';
  let out = '';
  for (let i = 0; i < length; i++) {
    out += chars[Math.floor(Math.random() * chars.length)];
  }
  return out;
}

function randomAlphaNum(length: number): string {
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789';
  let out = '';
  for (let i = 0; i < length; i++) {
    out += chars[Math.floor(Math.random() * chars.length)];
  }
  return out;
}

export interface IntegrationPageProps {
  /** 指定单独渲染的二级模块；不传时保留三 Tab 兼容模式 */
  section?: 'logs' | 'debug' | 'gateway';
}

const IntegrationPage: React.FC<IntegrationPageProps> = ({ section }) => {
  const { message } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();
  const [logSignFilter, setLogSignFilter] = useState<
    'ALL' | 'VALID' | 'INVALID'
  >('ALL');

  const { data: books = [] } = useQuery({
    queryKey: ['novel-books'],
    queryFn: () => novelApi.listBooks(),
  });

  const { data: config } = useQuery({
    queryKey: ['novel-config'],
    queryFn: () => novelApi.getConfig(),
  });

  const { data: logs = [], isLoading: logsLoading } = useQuery({
    queryKey: ['novel-logs'],
    queryFn: () => novelApi.listLogs(),
  });

  const [endpoint, setEndpoint] = useState<EndpointKey>('book_list');
  const [selectedBookId, setSelectedBookId] = useState<string>('');
  const [selectedChapterId, setSelectedChapterId] = useState<string>('');
  const [dateParamKey, setDateParamKey] = useState<string>('');
  const [dateParamVal, setDateParamVal] = useState<string>(
    dayjs().format('YYYY-MM-DD'),
  );

  const [liveLoading, setLiveLoading] = useState(false);
  const [liveResult, setLiveResult] = useState<{
    url: string;
    latencyMs: number;
    body: unknown;
    tampered: boolean;
  } | null>(null);

  useEffect(() => {
    if (config?.requiredDateParam) {
      setDateParamKey(config.requiredDateParam);
    }
  }, [config?.requiredDateParam]);

  const currentBook =
    books.find((b) => b.bookId === selectedBookId) || books[0];

  const { data: bookChapters = [] } = useQuery({
    queryKey: ['novel-chapters', currentBook?.bookId],
    queryFn: () => novelApi.listChapters(currentBook?.bookId || ''),
    enabled: Boolean(currentBook?.bookId),
  });

  useEffect(() => {
    if (bookChapters.length > 0) {
      setSelectedChapterId((prev) =>
        bookChapters.some((c) => c.chapterId === prev)
          ? prev
          : bookChapters[0].chapterId,
      );
    } else {
      setSelectedChapterId('');
    }
  }, [bookChapters]);

  const safeCfg: SystemConfig = config || {
    supplierName: '',
    protocol: 'https',
    host: '',
    appSecret: '',
    appSeverAuthStaticKey: '',
    strictSignCheck: true,
    requiredDateParam: '',
  };

  const { externalUrl, relativePathWithQuery, signParams, signDebug } =
    useMemo(() => {
      const baseUrl = safeCfg.host
        ? `${safeCfg.protocol}://${safeCfg.host}`
        : window.location.origin;
      const path = ENDPOINT_PATH_MAP[endpoint];
      const params: Record<string, string> = {};

      if (dateParamKey.trim() && dateParamVal.trim()) {
        params[dateParamKey.trim()] = dateParamVal.trim();
      }
      if (endpoint !== 'book_list' && currentBook) {
        params.bookId = currentBook.bookId;
      }
      if (endpoint === 'chapter_content' && selectedChapterId) {
        params.chapterId = selectedChapterId;
      }

      const debug = generateMeituanSign(
        params,
        safeCfg.appSecret,
        safeCfg.appSeverAuthStaticKey,
      );
      const qs = new URLSearchParams({
        ...params,
        sign: debug.sign,
      }).toString();

      return {
        externalUrl: `${baseUrl}${path}?${qs}`,
        relativePathWithQuery: `${path}?${qs}`,
        signParams: params,
        signDebug: debug,
      };
    }, [
      endpoint,
      safeCfg,
      currentBook,
      selectedChapterId,
      dateParamKey,
      dateParamVal,
    ]);

  const runLiveRequest = async (tamperSign: boolean) => {
    setLiveLoading(true);
    const start = performance.now();
    try {
      const path = ENDPOINT_PATH_MAP[endpoint];
      const finalSign = tamperSign
        ? '0000000000000000deadbeef00000000'
        : signDebug.sign;
      const qs = new URLSearchParams({
        ...signParams,
        sign: finalSign,
      }).toString();
      const targetUrl = `${path}?${qs}`;

      const res = await fetch(targetUrl, { method: 'GET' });
      const json = (await res.json()) as { code?: number; msg?: string };
      const cost = Math.round(performance.now() - start);

      setLiveResult({
        url: targetUrl,
        latencyMs: cost,
        body: json,
        tampered: tamperSign,
      });

      if (json.code === 0) {
        message.success(`Go 后端真实响应成功（耗时 ${cost} ms）`);
      } else {
        message.warning(`Go 后端拦截返回 code=${json.code}: ${json.msg}`);
      }
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['novel-logs'] }),
        queryClient.invalidateQueries({ queryKey: ['novel-dashboard-stats'] }),
      ]);
    } catch (err) {
      message.error(err instanceof Error ? err.message : '请求后端失败');
    } finally {
      setLiveLoading(false);
    }
  };

  const copyText = async (text: string, tip: string) => {
    await navigator.clipboard.writeText(text);
    message.success(tip);
  };

  const handoffSummary = [
    `【美团小说供应商接口对接凭证清单】`,
    `供应商主体：${safeCfg.supplierName}`,
    `服务网关：${safeCfg.protocol}://${safeCfg.host}`,
    `APP_SECRET：${safeCfg.appSecret}`,
    `appSeverAuthStaticKey：${safeCfg.appSeverAuthStaticKey}`,
    safeCfg.requiredDateParam
      ? `必填日期签名字段：${safeCfg.requiredDateParam}`
      : `日期签名字段：无额外强制日期字段`,
    `标准接口路径：`,
    `  2.1 书籍列表：${safeCfg.protocol}://${safeCfg.host}/sign/book/list?sign={sign}`,
    `  2.2 书籍详情：${safeCfg.protocol}://${safeCfg.host}/book/info?bookId={bookId}&sign={sign}`,
    `  2.3 卷列表：${safeCfg.protocol}://${safeCfg.host}/volume/list?bookId={bookId}&sign={sign}`,
    `  2.4 章节列表：${safeCfg.protocol}://${safeCfg.host}/chapter/list?bookId={bookId}&sign={sign}`,
    `  2.5 章节内容：${safeCfg.protocol}://${safeCfg.host}/chapter/content?bookId={bookId}&chapterId={chapterId}&sign={sign}`,
  ].join('\n');

  const logColumns: ProColumns<PullLogItem>[] = [
    {
      title: '访问时间',
      dataIndex: 'createdAt',
      width: 155,
      render: (_, r) => dayjs(r.createdAt).format('YYYY-MM-DD HH:mm:ss'),
    },
    {
      title: '所属业务渠道',
      dataIndex: 'channel',
      width: 125,
      render: (_, r) => (
        <Tag color="geekblue">{r.channel || '美团-小说业务'}</Tag>
      ),
    },
    {
      title: '拉取接口',
      dataIndex: 'endpoint',
      width: 150,
      render: (_, r) => <Text code>{r.endpoint}</Text>,
    },
    {
      title: 'Query 参数',
      dataIndex: 'query',
      ellipsis: true,
    },
    {
      title: '验签结果',
      dataIndex: 'signValid',
      width: 95,
      render: (_, r) =>
        r.signValid ? (
          <Tag color="success">验签通过</Tag>
        ) : (
          <Tag color="error">验签失败</Tag>
        ),
    },
    {
      title: '业务状态',
      dataIndex: 'statusCode',
      width: 135,
      render: (_, r) => (
        <Space size={4}>
          <Tag color={r.statusCode === 200 ? 'blue' : 'red'}>
            {r.statusCode}
          </Tag>
          <Text type="secondary" style={{ fontSize: 12 }}>
            {r.message}
          </Text>
        </Space>
      ),
    },
    {
      title: '耗时',
      dataIndex: 'durationMs',
      width: 75,
      render: (_, r) => `${r.durationMs} ms`,
    },
  ];

  const filteredLogs = useMemo(() => {
    if (logSignFilter === 'VALID') return logs.filter((l) => l.signValid);
    if (logSignFilter === 'INVALID') return logs.filter((l) => !l.signValid);
    return logs;
  }, [logs, logSignFilter]);

  const debugPanel = (
    <Flex vertical gap={16} style={{ width: '100%' }}>
      <Alert
        type="info"
        showIcon
        title="点击「向 Go 后端发起真实拉取」，浏览器将携带计算好的 sign 真实请求本地 Go 服务 (:8080)，检验服务端验签与 SQLite 查询响应。"
      />

      <Row gutter={[16, 16]}>
        <Col xs={24} lg={11}>
          <ProCard
            title="参数构造与 Java/Go 同源签名拆解"
            variant="outlined"
            size="small"
          >
            <Flex vertical gap={12} style={{ width: '100%' }}>
              <div>
                <Text
                  type="secondary"
                  style={{ display: 'block', marginBottom: 4 }}
                >
                  选择美团拉取接口
                </Text>
                <Select
                  style={{ width: '100%' }}
                  value={endpoint}
                  onChange={(v) => setEndpoint(v)}
                  options={[
                    {
                      label: '2.1 查询书籍列表 (/sign/book/list)',
                      value: 'book_list',
                    },
                    {
                      label: '2.2 查询书籍详情 (/book/info)',
                      value: 'book_info',
                    },
                    {
                      label: '2.3 查询卷列表 (/volume/list)',
                      value: 'volume_list',
                    },
                    {
                      label: '2.4 查询章节列表 (/chapter/list)',
                      value: 'chapter_list',
                    },
                    {
                      label: '2.5 查询章节内容 (/chapter/content)',
                      value: 'chapter_content',
                    },
                  ]}
                />
              </div>

              {endpoint !== 'book_list' && (
                <div>
                  <Text
                    type="secondary"
                    style={{ display: 'block', marginBottom: 4 }}
                  >
                    选择测试书籍（bookId）
                  </Text>
                  <Select
                    style={{ width: '100%' }}
                    value={currentBook?.bookId}
                    onChange={setSelectedBookId}
                    options={books.map((b) => ({
                      label: `${b.bookName} (${b.bookId})`,
                      value: b.bookId,
                    }))}
                  />
                </div>
              )}

              {endpoint === 'chapter_content' && (
                <div>
                  <Text
                    type="secondary"
                    style={{ display: 'block', marginBottom: 4 }}
                  >
                    选择测试章节（chapterId）
                  </Text>
                  <Select
                    style={{ width: '100%' }}
                    value={selectedChapterId || undefined}
                    onChange={setSelectedChapterId}
                    options={bookChapters.map((c) => ({
                      label: `[${c.chapterIndex}] ${c.chapterName} (${c.chapterId})`,
                      value: c.chapterId,
                    }))}
                  />
                </div>
              )}

              <Row gutter={8}>
                <Col span={11}>
                  <Space.Compact block>
                    <Space.Addon>日期键</Space.Addon>
                    <Input
                      value={dateParamKey}
                      onChange={(e) => setDateParamKey(e.target.value)}
                    />
                  </Space.Compact>
                </Col>
                <Col span={13}>
                  <Space.Compact block>
                    <Space.Addon>日期值</Space.Addon>
                    <Input
                      value={dateParamVal}
                      disabled={!dateParamKey.trim()}
                      onChange={(e) => setDateParamVal(e.target.value)}
                    />
                  </Space.Compact>
                </Col>
              </Row>

              <Space wrap style={{ paddingTop: 4 }}>
                <Button
                  type="primary"
                  loading={liveLoading}
                  onClick={() => void runLiveRequest(false)}
                >
                  向 Go 后端发起真实拉取
                </Button>
                <Button
                  danger
                  loading={liveLoading}
                  onClick={() => void runLiveRequest(true)}
                >
                  模拟错误签名测试拦截
                </Button>
              </Space>

              <div
                style={{
                  border: '1px solid #f0f0f0',
                  borderRadius: 8,
                  overflow: 'hidden',
                }}
              >
                {[
                  {
                    label: '1. TreeMap 拼接',
                    content: (
                      <Text code style={{ wordBreak: 'break-all' }}>
                        {signDebug.joinedStr || '(无业务参数，空串)'}
                      </Text>
                    ),
                  },
                  {
                    label: '2. Base64',
                    content: (
                      <Text code style={{ wordBreak: 'break-all' }}>
                        {signDebug.base64EncodedStr || '(空串)'}
                      </Text>
                    ),
                  },
                  {
                    label: '3. sha1Key',
                    content: (
                      <Text code style={{ wordBreak: 'break-all' }}>
                        {signDebug.sha1Key}
                      </Text>
                    ),
                  },
                  {
                    label: '4. HMAC-SHA1',
                    content: (
                      <Text code style={{ wordBreak: 'break-all' }}>
                        {signDebug.hmacSha1Hex}
                      </Text>
                    ),
                  },
                  {
                    label: '5. 最终 sign',
                    content: (
                      <Flex align="center" gap={6} wrap>
                        <Tag
                          color="blue"
                          style={{
                            fontFamily: 'monospace',
                            whiteSpace: 'normal',
                            wordBreak: 'break-all',
                            margin: 0,
                          }}
                        >
                          {signDebug.sign}
                        </Tag>
                        <Button
                          type="link"
                          size="small"
                          icon={<CopyOutlined />}
                          onClick={() =>
                            void copyText(signDebug.sign, '已复制 sign')
                          }
                        />
                      </Flex>
                    ),
                  },
                ].map((row, idx, arr) => (
                  <Flex
                    key={row.label}
                    align="stretch"
                    style={{
                      borderBottom:
                        idx < arr.length - 1 ? '1px solid #f0f0f0' : 'none',
                    }}
                  >
                    <div
                      style={{
                        width: 118,
                        flexShrink: 0,
                        background: '#fafafa',
                        padding: '8px 10px',
                        fontSize: 12.5,
                        color: 'rgba(0, 0, 0, 0.65)',
                        borderRight: '1px solid #f0f0f0',
                      }}
                    >
                      {row.label}
                    </div>
                    <div
                      style={{
                        flex: 1,
                        minWidth: 0,
                        padding: '8px 10px',
                        wordBreak: 'break-all',
                      }}
                    >
                      {row.content}
                    </div>
                  </Flex>
                ))}
              </div>

              <div>
                <Space style={{ marginBottom: 4 }}>
                  <Text strong>公网示例请求地址</Text>
                  <Button
                    type="link"
                    size="small"
                    onClick={() => void copyText(externalUrl, '已复制公网 URL')}
                  >
                    复制 URL
                  </Button>
                </Space>
                <div
                  style={{
                    border: '1px solid rgba(0,0,0,0.08)',
                    borderRadius: 6,
                    padding: '8px 10px',
                    fontFamily:
                      'ui-monospace, SFMono-Regular, Menlo, monospace',
                    fontSize: 12,
                    wordBreak: 'break-all',
                  }}
                >
                  {externalUrl}
                </div>
              </div>
            </Flex>
          </ProCard>
        </Col>

        <Col xs={24} lg={13}>
          <ProCard
            title={
              liveResult ? (
                <Space>
                  <span>Go 服务端真实返回报文</span>
                  <Tag color={liveResult.tampered ? 'red' : 'green'}>
                    {liveResult.tampered
                      ? '篡改签名验证'
                      : `耗时 ${liveResult.latencyMs} ms`}
                  </Tag>
                </Space>
              ) : (
                'Go 服务端真实返回报文（点击左侧按钮发起请求）'
              )
            }
            variant="outlined"
            size="small"
            extra={
              liveResult && (
                <Button
                  size="small"
                  onClick={() =>
                    void copyText(
                      JSON.stringify(liveResult.body, null, 2),
                      '已复制返回 JSON',
                    )
                  }
                >
                  复制 JSON
                </Button>
              )
            }
          >
            <pre
              style={{
                margin: 0,
                minHeight: 420,
                maxHeight: 540,
                overflow: 'auto',
                whiteSpace: 'pre-wrap',
                wordBreak: 'break-word',
                background: '#0f172a',
                color: '#e2e8f0',
                padding: 16,
                borderRadius: 8,
                fontSize: 12.5,
                lineHeight: 1.6,
              }}
            >
              {liveResult
                ? JSON.stringify(liveResult.body, null, 2)
                : `// 准备就绪：GET ${relativePathWithQuery}\n// 点击左侧「向 Go 后端发起真实拉取」查看服务端实时验签与 SQLite 查询响应`}
            </pre>
          </ProCard>
        </Col>
      </Row>
    </Flex>
  );

  const logsPanel = (
    <ProTable<PullLogItem>
      rowKey="id"
      loading={logsLoading}
      columns={logColumns}
      dataSource={filteredLogs}
      search={false}
      scroll={{ x: 880 }}
      pagination={{ pageSize: 12 }}
      headerTitle={
        <Space size={8}>
          <span>渠道接口调用日志（{filteredLogs.length}）</span>
          <Select
            size="small"
            style={{ width: 130 }}
            value={logSignFilter}
            onChange={setLogSignFilter}
            options={[
              { label: '全部验签结果', value: 'ALL' },
              { label: '仅验签通过', value: 'VALID' },
              { label: '仅验签失败', value: 'INVALID' },
            ]}
          />
        </Space>
      }
      options={{
        reload: () =>
          void queryClient.invalidateQueries({
            queryKey: ['novel-logs'],
          }),
        density: true,
      }}
      toolBarRender={() =>
        access.canManageGateway
          ? [
              <Popconfirm
                key="clear"
                title="确认清空历史拉取日志？"
                onConfirm={async () => {
                  await novelApi.clearLogs();
                  message.success('日志已清空');
                  await Promise.all([
                    queryClient.invalidateQueries({
                      queryKey: ['novel-logs'],
                    }),
                    queryClient.invalidateQueries({
                      queryKey: ['novel-dashboard-stats'],
                    }),
                  ]);
                }}
              >
                <Button danger>清空日志</Button>
              </Popconfirm>,
            ]
          : []
      }
    />
  );

  const gatewayPanel = (
    <GatewayConfigSection
      safeCfg={safeCfg}
      handoffSummary={handoffSummary}
      onCopyHandoff={() => void copyText(handoffSummary, '已复制完整对接清单')}
      onSaved={async () => {
        await queryClient.invalidateQueries({ queryKey: ['novel-config'] });
        message.success('对接配置已持久化至 Go 后端');
      }}
    />
  );

  if (section === 'logs') {
    return (
      <PageContainer
        header={{
          title: '接口调用日志',
          subTitle: '查看渠道接口调用记录、验签状态与请求耗时',
        }}
      >
        <ProCard variant="outlined" style={{ borderRadius: 12 }}>
          {logsPanel}
        </ProCard>
      </PageContainer>
    );
  }

  if (section === 'debug') {
    return (
      <PageContainer
        header={{
          title: '在线签名联调',
          subTitle: '5 大接口真实压测、Java/Go 同源签名拆解与异常拦截验证',
        }}
      >
        <ProCard variant="outlined" style={{ borderRadius: 12 }}>
          {debugPanel}
        </ProCard>
      </PageContainer>
    );
  }

  if (section === 'gateway') {
    return (
      <PageContainer
        header={{
          title: '网关对接配置',
          subTitle: '维护网关公网域名、验签密钥及研发联调对接清单',
        }}
      >
        <ProCard variant="outlined" style={{ borderRadius: 12 }}>
          {gatewayPanel}
        </ProCard>
      </PageContainer>
    );
  }

  return (
    <PageContainer
      header={{
        title: '接口日志与联调',
        subTitle: '查看渠道接口调用日志、在线签名测试与网关参数配置',
      }}
    >
      <ProCard variant="outlined">
        <Tabs
          defaultActiveKey="logs"
          items={[
            {
              key: 'debug',
              label: '5 大接口真实压测 & 验签拆解',
              children: debugPanel,
            },
            {
              key: 'logs',
              label: `美团拉取审计日志（${logs.length}）`,
              children: logsPanel,
            },
            ...(access.canManageGateway
              ? [
                  {
                    key: 'config',
                    label: '网关域名与验签密钥配置',
                    children: gatewayPanel,
                  },
                ]
              : []),
          ]}
        />
      </ProCard>
    </PageContainer>
  );
};

const GatewayConfigSection: React.FC<{
  safeCfg: SystemConfig;
  handoffSummary: string;
  onCopyHandoff: () => void;
  onSaved: () => Promise<void>;
}> = ({ safeCfg, handoffSummary, onCopyHandoff, onSaved }) => {
  const [configForm] = ProForm.useForm<SystemConfig>();

  useEffect(() => {
    configForm.setFieldsValue(safeCfg);
  }, [safeCfg, configForm]);

  return (
    <Row gutter={[24, 16]}>
      <Col xs={24} lg={14}>
        <ProForm<SystemConfig>
          form={configForm}
          initialValues={safeCfg}
          onFinish={async (values) => {
            await novelApi.updateConfig({
              ...safeCfg,
              ...values,
            });
            await onSaved();
            return true;
          }}
          submitter={{
            searchConfig: {
              submitText: '保存网关配置',
              resetText: '重置',
            },
          }}
        >
          <ProFormText
            name="supplierName"
            label="供应商签约主体名称"
            rules={[{ required: true }]}
          />
          <Space style={{ display: 'flex' }} size={12} align="start">
            <ProFormSelect
              name="protocol"
              label="协议"
              width="xs"
              options={[
                { label: 'https', value: 'https' },
                { label: 'http', value: 'http' },
              ]}
              rules={[{ required: true }]}
            />
            <ProFormText
              name="host"
              label="提供给美团的公网域名（host）"
              width="md"
              rules={[{ required: true }]}
            />
          </Space>
          <ProFormText
            name="appSecret"
            label="APP_SECRET（对接方提供给美团侧）"
            rules={[{ required: true }]}
            fieldProps={{
              addonAfter: (
                <a
                  onClick={() =>
                    configForm.setFieldValue('appSecret', randomHex(32))
                  }
                >
                  随机生成
                </a>
              ),
            }}
          />
          <ProFormText
            name="appSeverAuthStaticKey"
            label="appSeverAuthStaticKey（对接方提供给美团侧）"
            rules={[{ required: true }]}
            fieldProps={{
              addonAfter: (
                <a
                  onClick={() =>
                    configForm.setFieldValue(
                      'appSeverAuthStaticKey',
                      randomAlphaNum(8),
                    )
                  }
                >
                  随机生成
                </a>
              ),
            }}
          />
          <ProFormSwitch
            name="strictSignCheck"
            label="开启严格 sign 验签校验"
            tooltip="生产环境请务必保持开启；关闭后即使 sign 不匹配也放行请求（仅用于本地调试）"
          />
          <ProFormText
            name="requiredDateParam"
            label="强制要求拼接的日期参数名（选填）"
          />
        </ProForm>
      </Col>

      <Col xs={24} lg={10}>
        <ProCard
          title="交付给美团研发的对接清单"
          variant="outlined"
          size="small"
          extra={
            <Button size="small" type="primary" onClick={onCopyHandoff}>
              一键复制
            </Button>
          }
        >
          <Paragraph
            style={{
              whiteSpace: 'pre-wrap',
              fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace',
              fontSize: 12,
              padding: 12,
              borderRadius: 6,
              border: '1px solid rgba(0,0,0,0.08)',
              marginBottom: 0,
            }}
          >
            {handoffSummary}
          </Paragraph>
        </ProCard>
      </Col>
    </Row>
  );
};

export default IntegrationPage;
