import { CopyOutlined } from '@ant-design/icons';
import { ProCard } from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  App,
  Button,
  Col,
  Flex,
  Input,
  Row,
  Select,
  Space,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useState } from 'react';
import { novelApi } from '@/services/novel/api';
import type { PlatformPullConfig } from '@/services/novel/types';
import { generateMeituanSign } from '@/utils/meituanSign';
import { MEITUAN_STANDARD_ENDPOINTS } from './platformMeta';

const { Text } = Typography;

export interface PullLiveDebugPanelProps {
  config: PlatformPullConfig;
  initialEndpointKey?: string;
}

export const PullLiveDebugPanel: React.FC<PullLiveDebugPanelProps> = ({
  config,
  initialEndpointKey,
}) => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();

  const [endpointKey, setEndpointKey] = useState<string>(
    initialEndpointKey &&
      MEITUAN_STANDARD_ENDPOINTS.some((e) => e.key === initialEndpointKey)
      ? initialEndpointKey
      : MEITUAN_STANDARD_ENDPOINTS[0].key,
  );
  const [selectedBookId, setSelectedBookId] = useState<string>('');
  const [selectedChapterId, setSelectedChapterId] = useState<string>('');
  const [dateParamKey, setDateParamKey] = useState<string>(
    config.requiredDateParam || '',
  );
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
    setEndpointKey(
      initialEndpointKey &&
        MEITUAN_STANDARD_ENDPOINTS.some((e) => e.key === initialEndpointKey)
        ? initialEndpointKey
        : MEITUAN_STANDARD_ENDPOINTS[0].key,
    );
    setDateParamKey(config.requiredDateParam || '');
    setLiveResult(null);
  }, [config.requiredDateParam, initialEndpointKey]);

  const { data: books = [] } = useQuery({
    queryKey: ['novel-books-for-pull-debug'],
    queryFn: () => novelApi.listBooks(),
  });

  const currentBook =
    books.find((b) => b.bookId === selectedBookId) || books[0];

  const { data: bookChapters = [] } = useQuery({
    queryKey: ['novel-chapters-for-pull-debug', currentBook?.bookId],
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

  const currentEndpoint =
    MEITUAN_STANDARD_ENDPOINTS.find((ep) => ep.key === endpointKey) ||
    MEITUAN_STANDARD_ENDPOINTS[0];

  const {
    externalUrl,
    relativePathWithQuery,
    signParams,
    computedSign,
    signStepsRows,
  } = useMemo(() => {
    const baseUrl = config.host
      ? `${config.protocol}://${config.host}`
      : window.location.origin;
    const path = currentEndpoint.path;
    const params: Record<string, string> = {};

    if (dateParamKey.trim() && dateParamVal.trim()) {
      params[dateParamKey.trim()] = dateParamVal.trim();
    }
    if (currentEndpoint.key !== 'book_list' && currentBook) {
      params.bookId = currentBook.bookId;
    }
    if (currentEndpoint.key === 'chapter_content' && selectedChapterId) {
      params.chapterId = selectedChapterId;
    }

    const steps = generateMeituanSign(
      params,
      config.appSecret,
      config.appSeverAuthStaticKey,
    );
    const qs = new URLSearchParams({
      ...params,
      sign: steps.sign,
    }).toString();

    return {
      externalUrl: `${baseUrl}${path}?${qs}`,
      relativePathWithQuery: `${path}?${qs}`,
      signParams: params,
      computedSign: steps.sign,
      signStepsRows: [
        {
          label: '1. TreeMap 拼接',
          value: steps.joinedStr || '(无业务参数，空串)',
        },
        {
          label: '2. UTF-8 Base64',
          value: steps.base64EncodedStr || '(空串)',
        },
        { label: '3. sha1Key', value: steps.sha1Key },
        { label: '4. HMAC-SHA1', value: steps.hmacSha1Hex },
        { label: '5. 最终 sign', value: steps.sign, highlight: true },
      ],
    };
  }, [
    config,
    currentEndpoint,
    currentBook,
    selectedChapterId,
    dateParamKey,
    dateParamVal,
  ]);

  const copyText = async (text: string, tip: string) => {
    await navigator.clipboard.writeText(text);
    message.success(tip);
  };

  const runLiveRequest = async (tamperSign: boolean) => {
    setLiveLoading(true);
    const start = performance.now();
    try {
      const finalSign = tamperSign
        ? '0000000000000000deadbeef00000000'
        : computedSign;
      const qs = new URLSearchParams({
        ...signParams,
        sign: finalSign,
      }).toString();
      const targetUrl = `${currentEndpoint.path}?${qs}`;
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

  return (
    <Row gutter={[16, 16]}>
      <Col xs={24} lg={11}>
        <ProCard
          title="参数构造与 Java/Go 同源签名拆解"
          variant="outlined"
          size="small"
          style={{ borderRadius: 12, borderColor: '#e2e8f0' }}
        >
          <Flex vertical gap={12}>
            <div>
              <Text
                type="secondary"
                style={{ display: 'block', marginBottom: 4 }}
              >
                选择美团拉取接口
              </Text>
              <Select
                style={{ width: '100%' }}
                value={currentEndpoint.key}
                onChange={setEndpointKey}
                options={MEITUAN_STANDARD_ENDPOINTS.map((ep) => ({
                  label: `${ep.code} ${ep.name} (${ep.path})`,
                  value: ep.key,
                }))}
              />
            </div>

            {currentEndpoint.key !== 'book_list' && (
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

            {currentEndpoint.key === 'chapter_content' && (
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
                    placeholder="选填"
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
              {signStepsRows.map((row, idx, arr) => (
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
                      width: 122,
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
                    {row.highlight ? (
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
                          {row.value}
                        </Tag>
                        <Button
                          type="link"
                          size="small"
                          icon={<CopyOutlined />}
                          onClick={() =>
                            void copyText(row.value, '已复制 sign')
                          }
                        />
                      </Flex>
                    ) : (
                      <Text code style={{ wordBreak: 'break-all' }}>
                        {row.value}
                      </Text>
                    )}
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
                  fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace',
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
          style={{ borderRadius: 12, borderColor: '#e2e8f0' }}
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
              maxHeight: 560,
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
              : `// 准备就绪：GET ${relativePathWithQuery}\n// 点击左侧「向 Go 后端发起真实拉取」查看服务端实时验签与数据库响应`}
          </pre>
        </ProCard>
      </Col>
    </Row>
  );
};
