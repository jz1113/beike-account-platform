import { BugOutlined, CopyOutlined, KeyOutlined } from '@ant-design/icons';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  App,
  Button,
  Card,
  Col,
  Collapse,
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
import { novelApi } from '@/services/manage/novels';
import type { ChapterItem, PlatformPullConfig } from '@/services/manage/types';
import { generateMeituanSign } from '@/utils/meituanSign';
import { MEITUAN_STANDARD_ENDPOINTS } from './platformMeta';

const { Text } = Typography;
const EMPTY_CHAPTERS: ChapterItem[] = [];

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

  const { data: bookChapters = EMPTY_CHAPTERS } = useQuery({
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
    try {
      await navigator.clipboard.writeText(text);
      message.success(tip);
    } catch {
      message.warning('剪贴板受限，请手动选择复制');
    }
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
    <Flex vertical gap={14}>
      {/* 第 1 段（全宽单栏）：顶部请求参数构造与触发条 */}
      <Card
        variant="outlined"
        style={{
          borderRadius: 12,
          borderColor: 'var(--ant-color-border-secondary)',
        }}
        title={
          <Space size={8}>
            <BugOutlined style={{ color: 'var(--ant-blue-7)' }} />
            <Text strong style={{ fontSize: 15 }}>
              在线签名请求构造
            </Text>
          </Space>
        }
        extra={
          <Space size={8} wrap>
            <Button
              danger
              loading={liveLoading}
              onClick={() => void runLiveRequest(true)}
            >
              模拟错误签名拦截
            </Button>
            <Button
              type="primary"
              loading={liveLoading}
              onClick={() => void runLiveRequest(false)}
            >
              向 Go 后端发起真实拉取
            </Button>
          </Space>
        }
      >
        <Flex vertical gap={12}>
          <Row gutter={[12, 12]}>
            <Col xs={24} md={8}>
              <Text
                type="secondary"
                style={{ display: 'block', marginBottom: 4, fontSize: 12.5 }}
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
            </Col>

            {currentEndpoint.key !== 'book_list' && (
              <Col xs={24} md={8}>
                <Text
                  type="secondary"
                  style={{ display: 'block', marginBottom: 4, fontSize: 12.5 }}
                >
                  选择测试书籍（bookId）
                </Text>
                <Select
                  showSearch={{ optionFilterProp: 'label' }}
                  style={{ width: '100%' }}
                  value={currentBook?.bookId}
                  onChange={setSelectedBookId}
                  options={books.map((b) => ({
                    label: `${b.bookName} (${b.bookId})`,
                    value: b.bookId,
                  }))}
                />
              </Col>
            )}

            {currentEndpoint.key === 'chapter_content' && (
              <Col xs={24} md={8}>
                <Text
                  type="secondary"
                  style={{ display: 'block', marginBottom: 4, fontSize: 12.5 }}
                >
                  选择测试章节（chapterId）
                </Text>
                <Select
                  showSearch={{ optionFilterProp: 'label' }}
                  style={{ width: '100%' }}
                  value={selectedChapterId || undefined}
                  onChange={setSelectedChapterId}
                  options={bookChapters.map((c) => ({
                    label: `[${c.chapterIndex}] ${c.chapterName} (${c.chapterId})`,
                    value: c.chapterId,
                  }))}
                />
              </Col>
            )}

            <Col xs={24} md={currentEndpoint.key === 'book_list' ? 16 : 8}>
              <Text
                type="secondary"
                style={{ display: 'block', marginBottom: 4, fontSize: 12.5 }}
              >
                附加日期参数（选填，留空则不参与签名）
              </Text>
              <Row gutter={8}>
                <Col span={10}>
                  <Input
                    placeholder="参数名，如 date"
                    value={dateParamKey}
                    onChange={(e) => setDateParamKey(e.target.value)}
                  />
                </Col>
                <Col span={14}>
                  <Input
                    value={dateParamVal}
                    disabled={!dateParamKey.trim()}
                    onChange={(e) => setDateParamVal(e.target.value)}
                  />
                </Col>
              </Row>
            </Col>
          </Row>

          {/* 实时拼接 URL 展示条 */}
          <Flex
            justify="space-between"
            align="center"
            gap={10}
            style={{
              background: 'var(--ant-color-fill-tertiary)',
              border: '1px solid var(--ant-color-border-secondary)',
              borderRadius: 8,
              padding: '8px 12px',
            }}
          >
            <Text
              code
              style={{
                fontSize: 12.5,
                wordBreak: 'break-all',
                background: 'transparent',
                border: 'none',
              }}
            >
              {externalUrl}
            </Text>
            <Button
              size="small"
              icon={<CopyOutlined />}
              style={{ flexShrink: 0 }}
              onClick={() =>
                void copyText(externalUrl, '已复制完整公网请求 URL')
              }
            >
              复制 URL
            </Button>
          </Flex>
        </Flex>
      </Card>

      {/* 第 2 段（全宽可折叠）：Java/Go 同源 5 步签名过程拆解 */}
      <Collapse
        style={{
          borderRadius: 12,
          border: '1px solid var(--ant-color-border-secondary)',
          background: 'var(--ant-color-bg-container)',
        }}
        items={[
          {
            key: 'sign-steps',
            label: (
              <Flex justify="space-between" align="center" wrap gap={8}>
                <Space size={8}>
                  <KeyOutlined style={{ color: 'var(--ant-blue-7)' }} />
                  <Text strong>Java / Go 同源 5 步签名拆解</Text>
                </Space>
                <Space size={6} onClick={(e) => e.stopPropagation()}>
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    当前 sign：
                  </Text>
                  <Tag
                    color="blue"
                    style={{
                      fontFamily: 'monospace',
                      margin: 0,
                    }}
                  >
                    {computedSign}
                  </Tag>
                  <Button
                    type="link"
                    size="small"
                    icon={<CopyOutlined />}
                    onClick={() => void copyText(computedSign, '已复制 sign')}
                  />
                </Space>
              </Flex>
            ),
            children: (
              <div
                style={{
                  border: '1px solid var(--ant-color-border-secondary)',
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
                        idx < arr.length - 1
                          ? '1px solid var(--ant-color-border-secondary)'
                          : 'none',
                    }}
                  >
                    <div
                      style={{
                        width: 150,
                        flexShrink: 0,
                        background: 'var(--ant-color-fill-quaternary)',
                        padding: '8px 12px',
                        fontSize: 12.5,
                        color: 'var(--ant-color-text-secondary)',
                        borderRight:
                          '1px solid var(--ant-color-border-secondary)',
                      }}
                    >
                      {row.label}
                    </div>
                    <div
                      style={{
                        flex: 1,
                        minWidth: 0,
                        padding: '8px 12px',
                        wordBreak: 'break-all',
                      }}
                    >
                      <Text code style={{ wordBreak: 'break-all' }}>
                        {row.value}
                      </Text>
                    </div>
                  </Flex>
                ))}
              </div>
            ),
          },
        ]}
      />

      {/* 第 3 段（全宽单栏）：Go 服务端真实返回报文 */}
      <Card
        variant="outlined"
        style={{
          borderRadius: 12,
          borderColor: 'var(--ant-color-border-secondary)',
        }}
        title={
          liveResult ? (
            <Space>
              <Text strong style={{ fontSize: 15 }}>
                Go 服务端真实返回报文
              </Text>
              <Tag color={liveResult.tampered ? 'red' : 'green'}>
                {liveResult.tampered
                  ? '篡改签名验证（预期拦截）'
                  : `耗时 ${liveResult.latencyMs} ms`}
              </Tag>
            </Space>
          ) : (
            <Text strong style={{ fontSize: 15 }}>
              Go 服务端真实返回报文
            </Text>
          )
        }
        extra={
          liveResult && (
            <Button
              size="small"
              icon={<CopyOutlined />}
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
            minHeight: 280,
            maxHeight: 520,
            overflow: 'auto',
            whiteSpace: 'pre-wrap',
            wordBreak: 'break-word',
            background: 'var(--ant-color-fill-tertiary)',
            color: 'var(--ant-color-text)',
            padding: 16,
            borderRadius: 8,
            fontSize: 12.5,
            lineHeight: 1.6,
          }}
        >
          {liveResult
            ? JSON.stringify(liveResult.body, null, 2)
            : `// 准备就绪：GET ${relativePathWithQuery}\n// 点击上方「向 Go 后端发起真实拉取」查看服务端实时验签与数据库响应`}
        </pre>
      </Card>
    </Flex>
  );
};
