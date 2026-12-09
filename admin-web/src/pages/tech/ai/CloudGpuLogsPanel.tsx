import {
  ClearOutlined,
  CodeOutlined,
  DownOutlined,
  PauseCircleOutlined,
  PlayCircleOutlined,
  ReloadOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import {
  App,
  Badge,
  Button,
  Card,
  Empty,
  Flex,
  Popconfirm,
  Progress,
  Select,
  Space,
  Switch,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { platformApi } from '@/services/manage/platform';
import type {
  CloudGpuActiveBatch,
  CloudGpuJob,
  CloudGpuLogEntry,
  CloudGpuNodeStatus,
} from '@/services/manage/types';

const { Text } = Typography;

const MAX_LOG_BUFFER = 500;

const timeFormatter = new Intl.DateTimeFormat('zh-CN', {
  timeZone: 'Asia/Shanghai',
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  hour12: false,
});

function formatTimeSec(ts?: number): string {
  if (!ts) return '--:--:--';
  const d = new Date(ts);
  if (Number.isNaN(d.getTime())) return '--:--:--';
  return timeFormatter.format(d);
}

function formatDuration(sec?: number): string {
  const s = Math.max(0, Math.round(Number(sec || 0)));
  if (s <= 0) return '—';
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const rem = s % 60;
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m ${rem}s`;
  return `${rem}s`;
}

function formatGib(mib?: number): string {
  const v = Number(mib || 0);
  if (v <= 0) return '0.0';
  return (v / 1024).toFixed(1);
}

function batchStageLabel(stage?: string): { text: string; color: string } {
  switch (stage) {
    case 'queue_wait':
      return { text: '队列聚合中', color: 'cyan' };
    case 'text_encode':
      return { text: '文本与视觉编码', color: 'geekblue' };
    case 'dit_denoise':
      return { text: 'DiT 扩散去噪中', color: 'processing' };
    case 'vae_decode':
      return { text: 'VAE 解码落盘', color: 'purple' };
    default:
      return { text: '空闲待命', color: 'default' };
  }
}

function jobStatusMeta(status?: string): { text: string; color: string } {
  switch ((status || '').toUpperCase()) {
    case 'RUNNING':
      return { text: '运行中', color: 'processing' };
    case 'QUEUED':
      return { text: '排队中', color: 'cyan' };
    case 'SUCCEEDED':
      return { text: '已完成', color: 'success' };
    case 'FAILED':
      return { text: '异常终止', color: 'error' };
    case 'STOPPED':
      return { text: '已停止', color: 'warning' };
    default:
      return { text: status || '未知', color: 'default' };
  }
}

function logLevelColor(level?: string): string {
  switch ((level || '').toUpperCase()) {
    case 'STEP':
      return '#60a5fa';
    case 'SUCCESS':
      return '#34d399';
    case 'WARN':
      return '#fbbf24';
    case 'ERROR':
      return '#f87171';
    default:
      return '#94a3b8';
  }
}

function logSourceLabel(source?: string): string {
  switch (source) {
    case 'cloud_gpu':
      return '云卡推理';
    case 'distiller':
      return '清洗任务';
    default:
      return '系统监控';
  }
}

function ActiveBatchBanner({ batch }: { batch: CloudGpuActiveBatch }) {
  const stageMeta = batchStageLabel(batch.stage);
  const total = Math.max(0, Number(batch.stepTotal || 0));
  const current = Math.max(
    0,
    Math.min(total || 999, Number(batch.stepCurrent || 0)),
  );
  const stepPct = total > 0 ? Math.round((current / total) * 100) : 0;

  return (
    <div
      style={{
        marginTop: 10,
        padding: '10px 12px',
        borderRadius: 8,
        background: 'var(--ant-color-fill-alter)',
        border: '1px solid var(--ant-color-border-secondary)',
      }}
    >
      <Flex justify="space-between" align="center" wrap gap={8}>
        <Space size={8} wrap>
          <Tag color={stageMeta.color} icon={<ThunderboltOutlined />}>
            {stageMeta.text}
          </Tag>
          <Text strong style={{ fontSize: 12.5 }}>
            批次 B={batch.batchSize || 1}
          </Text>
          {batch.canvas && (
            <Tag variant="outlined" style={{ marginInlineEnd: 0 }}>
              {batch.canvas}
            </Tag>
          )}
          {batch.kind && (
            <Text type="secondary" style={{ fontSize: 12 }}>
              ({batch.kind})
            </Text>
          )}
          {batch.activeLora && batch.activeLora !== 'none' && (
            <Tag color="purple">LoRA: {batch.activeLora}</Tag>
          )}
        </Space>
        <Space size={12}>
          <Text type="secondary" style={{ fontSize: 12 }}>
            已耗时 {formatDuration(batch.elapsedSec)}
          </Text>
          {batch.etaSec > 0 && (
            <Text style={{ fontSize: 12, color: 'var(--ant-color-primary)' }}>
              本批预计剩余 {formatDuration(batch.etaSec)}
            </Text>
          )}
        </Space>
      </Flex>
      {total > 0 && (
        <Flex align="center" gap={10} style={{ marginTop: 8 }}>
          <Text type="secondary" style={{ fontSize: 12, whiteSpace: 'nowrap' }}>
            去噪步进 Step {current}/{total}
          </Text>
          <Progress
            percent={stepPct}
            size="small"
            status="active"
            style={{ flex: 1, marginBottom: 0 }}
          />
        </Flex>
      )}
    </div>
  );
}

export const CloudGpuLogsPanel: React.FC = () => {
  const { message } = App.useApp();
  const [autoRefresh, setAutoRefresh] = useState(true);
  const [sourceFilter, setSourceFilter] = useState<string>('ALL');
  const [levelFilter, setLevelFilter] = useState<string>('ALL');
  const [selectedJobId, setSelectedJobId] = useState<string>('');
  const [loading, setLoading] = useState(false);

  const [nodes, setNodes] = useState<CloudGpuNodeStatus[]>([]);
  const [jobs, setJobs] = useState<CloudGpuJob[]>([]);
  const [logs, setLogs] = useState<CloudGpuLogEntry[]>([]);
  const [lastUpdatedAt, setLastUpdatedAt] = useState<number>(0);

  const latestLogIdRef = useRef<number>(0);
  const logBoxRef = useRef<HTMLDivElement | null>(null);
  const requestSeqRef = useRef<number>(0);
  const inFlightRef = useRef<boolean>(false);
  const mountedRef = useRef<boolean>(true);
  const [autoFollow, setAutoFollow] = useState(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const fetchOverview = useCallback(
    async (fullReload: boolean) => {
      if (!fullReload && inFlightRef.current) return;
      const reqSeq = ++requestSeqRef.current;
      inFlightRef.current = true;
      try {
        if (fullReload) setLoading(true);
        const afterId = fullReload ? 0 : latestLogIdRef.current;
        const data = await platformApi.getCloudGpuOverview({
          afterLogId: afterId,
          jobId: selectedJobId || undefined,
          source: sourceFilter,
          level: levelFilter,
          limit: fullReload ? 240 : 120,
        });
        if (!mountedRef.current || reqSeq !== requestSeqRef.current) {
          return;
        }
        setNodes(data.nodes || []);
        setJobs(data.jobs || []);
        setLastUpdatedAt(data.serverTime || Date.now());
        if (data.latestLogId > latestLogIdRef.current || fullReload) {
          latestLogIdRef.current = data.latestLogId || 0;
        }
        const incoming = data.logs || [];
        if (fullReload) {
          setLogs(incoming.slice(-MAX_LOG_BUFFER));
        } else if (incoming.length > 0) {
          setLogs((prev) => {
            const seen = new Set(prev.map((item) => item.id));
            const merged = [...prev];
            for (const item of incoming) {
              if (!seen.has(item.id)) {
                merged.push(item);
                seen.add(item.id);
              }
            }
            return merged.slice(-MAX_LOG_BUFFER);
          });
        }
      } catch (err) {
        if (
          fullReload &&
          mountedRef.current &&
          reqSeq === requestSeqRef.current
        ) {
          message.error(
            err instanceof Error ? err.message : '拉取云卡异步日志失败',
          );
        }
      } finally {
        if (reqSeq === requestSeqRef.current) {
          inFlightRef.current = false;
          if (fullReload && mountedRef.current) setLoading(false);
        }
      }
    },
    [levelFilter, message, selectedJobId, sourceFilter],
  );

  // 切换过滤条件时触发一次全量重拉
  useEffect(() => {
    latestLogIdRef.current = 0;
    void fetchOverview(true);
  }, [fetchOverview]);

  // 开启自动刷新时每 2.5s 拉取增量状态与日志
  useEffect(() => {
    if (!autoRefresh) return undefined;
    const timer = window.setInterval(() => {
      void fetchOverview(false);
    }, 2500);
    return () => window.clearInterval(timer);
  }, [autoRefresh, fetchOverview]);

  // 日志自动滚动到底部（若用户向上回看则暂停自动滚动）
  useEffect(() => {
    if (!autoFollow || !logBoxRef.current) return;
    logBoxRef.current.scrollTop = logBoxRef.current.scrollHeight;
  }, [autoFollow, logs]);

  const handleLogScroll = () => {
    const el = logBoxRef.current;
    if (!el) return;
    const distToBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
    setAutoFollow(distToBottom <= 60);
  };

  const scrollToBottom = () => {
    setAutoFollow(true);
    if (logBoxRef.current) {
      logBoxRef.current.scrollTop = logBoxRef.current.scrollHeight;
    }
  };

  const selectedJob = useMemo(
    () => jobs.find((j) => j.jobId === selectedJobId) || null,
    [jobs, selectedJobId],
  );

  return (
    <section aria-label="云卡任务日志">
      <Flex vertical gap={14}>
        {/* 顶部控制栏 */}
        <Flex justify="space-between" align="center" wrap gap={10}>
          <Space size={10} wrap>
            <Space size={6}>
              <CodeOutlined />
              <Text strong>云卡算力与异步任务日志</Text>
            </Space>
            <Tag
              color={autoRefresh ? 'processing' : 'default'}
              icon={
                autoRefresh ? <PlayCircleOutlined /> : <PauseCircleOutlined />
              }
            >
              {autoRefresh ? '实时增量追踪中 (2.5s)' : '已暂停自动刷新'}
            </Tag>
            {lastUpdatedAt > 0 && (
              <Text type="secondary" style={{ fontSize: 12 }}>
                最近同步 {formatTimeSec(lastUpdatedAt)}
              </Text>
            )}
          </Space>

          <Space size={8} wrap>
            <Space size={4}>
              <Text type="secondary" style={{ fontSize: 12.5 }}>
                自动刷新
              </Text>
              <Switch
                size="small"
                aria-label="自动刷新云卡日志"
                checked={autoRefresh}
                onChange={setAutoRefresh}
              />
            </Space>
            <Select
              size="small"
              aria-label="日志来源筛选"
              style={{ width: 128 }}
              value={sourceFilter}
              onChange={setSourceFilter}
              options={[
                { label: '全部来源', value: 'ALL' },
                { label: '云卡推理引擎', value: 'cloud_gpu' },
                { label: '清洗/压测任务', value: 'distiller' },
                { label: '系统事件', value: 'system' },
              ]}
            />
            <Select
              size="small"
              aria-label="日志级别筛选"
              style={{ width: 118 }}
              value={levelFilter}
              onChange={setLevelFilter}
              options={[
                { label: '全部级别', value: 'ALL' },
                { label: 'STEP 步进', value: 'STEP' },
                { label: 'INFO 信息', value: 'INFO' },
                { label: 'SUCCESS 完成', value: 'SUCCESS' },
                { label: 'WARN 告警', value: 'WARN' },
                { label: 'ERROR 错误', value: 'ERROR' },
              ]}
            />
            <Button
              size="small"
              icon={<ReloadOutlined />}
              loading={loading}
              onClick={() => void fetchOverview(true)}
            >
              刷新
            </Button>
            <Popconfirm
              title="确定清空历史云卡异步日志？"
              onConfirm={async () => {
                await platformApi.clearCloudGpuLogs(false);
                latestLogIdRef.current = 0;
                setLogs([]);
                message.success('已清理历史日志');
                void fetchOverview(true);
              }}
            >
              <Button size="small" icon={<ClearOutlined />}>
                清空日志
              </Button>
            </Popconfirm>
          </Space>
        </Flex>

        {/* 云卡实时节点卡 */}
        {nodes.length === 0 ? (
          <Card size="small" variant="outlined">
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description="暂未检测到在线云卡节点或活跃任务（启动 AutoDL SSH 隧道或本地清洗采集器后自动显示）"
            />
          </Card>
        ) : (
          <Flex vertical gap={10}>
            {nodes.map((node) => {
              const vramPct =
                node.vramTotalMiB > 0
                  ? Math.min(
                      100,
                      Math.round((node.vramUsedMiB / node.vramTotalMiB) * 100),
                    )
                  : 0;
              const badgeStatus = !node.online
                ? 'default'
                : node.status === 'running'
                  ? 'processing'
                  : node.status === 'error'
                    ? 'error'
                    : 'success';
              const badgeText = !node.online
                ? '离线'
                : node.status === 'running'
                  ? '推理忙碌中'
                  : node.status === 'error'
                    ? '异常'
                    : '在线空闲';

              const rawStats = (node.stats || {}) as Record<string, unknown>;
              const rawWorkers = Array.isArray(rawStats.workers)
                ? (rawStats.workers as Array<Record<string, unknown>>)
                : [];
              const sortedWorkers = [...rawWorkers].sort((a, b) =>
                String(a.name || a.url || '').localeCompare(
                  String(b.name || b.url || ''),
                ),
              );
              const totalWorkers =
                typeof rawStats.totalWorkers === 'number'
                  ? rawStats.totalWorkers
                  : sortedWorkers.length;
              const onlineWorkers =
                typeof rawStats.onlineWorkers === 'number'
                  ? rawStats.onlineWorkers
                  : sortedWorkers.filter((w) => {
                      const st = String(w.status || '').toLowerCase();
                      return st === 'ok' || st === 'mock_ok';
                    }).length;
              const deployedModels = Array.isArray(rawStats.models)
                ? rawStats.models
                    .map((item) => String(item || '').trim())
                    .filter(Boolean)
                : [];

              return (
                <Card
                  key={node.nodeId}
                  size="small"
                  variant="outlined"
                  style={{ borderRadius: 10 }}
                >
                  <Flex justify="space-between" align="center" wrap gap={10}>
                    <Space size={10} wrap>
                      <Badge
                        status={badgeStatus}
                        text={<b>{node.nodeName}</b>}
                      />
                      {node.gpuName && <Tag color="blue">{node.gpuName}</Tag>}
                      <Tag variant="outlined">{badgeText}</Tag>
                      {totalWorkers > 0 && (
                        <Tag
                          variant="outlined"
                          color={onlineWorkers === 0 ? 'error' : 'cyan'}
                        >
                          集群 {onlineWorkers}/{totalWorkers} 卡在线
                        </Tag>
                      )}
                      {node.endpoint && (
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          {node.endpoint}
                        </Text>
                      )}
                    </Space>
                    <Space size={14} wrap>
                      <Text style={{ fontSize: 12.5 }}>
                        排队请求: <b>{node.queuedJobs}</b>
                      </Text>
                      {node.gpuUtilPct > 0 && (
                        <Text style={{ fontSize: 12.5 }}>
                          GPU 利用率: <b>{Math.round(node.gpuUtilPct)}%</b>
                        </Text>
                      )}
                      {node.tempC > 0 && (
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          {Math.round(node.tempC)}°C
                          {node.powerW > 0
                            ? ` · ${Math.round(node.powerW)}W`
                            : ''}
                        </Text>
                      )}
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        心跳 {formatTimeSec(node.heartbeatAt)}
                      </Text>
                    </Space>
                  </Flex>

                  <Flex align="center" gap={12} style={{ marginTop: 10 }} wrap>
                    <Text
                      type="secondary"
                      style={{ fontSize: 12, whiteSpace: 'nowrap' }}
                    >
                      显存 {formatGib(node.vramUsedMiB)} /{' '}
                      {formatGib(node.vramTotalMiB)} GiB
                      {node.peakVramMiB > 0
                        ? ` (峰值 ${formatGib(node.peakVramMiB)} GiB)`
                        : ''}
                    </Text>
                    <Progress
                      percent={vramPct}
                      size="small"
                      strokeColor={vramPct > 88 ? '#faad14' : undefined}
                      style={{ flex: 1, minWidth: 180, marginBottom: 0 }}
                    />
                  </Flex>

                  {(deployedModels.length > 0 || sortedWorkers.length > 0) && (
                    <Flex vertical gap={6} style={{ marginTop: 10 }}>
                      {deployedModels.length > 0 && (
                        <Flex align="center" gap={6} wrap>
                          <Text type="secondary" style={{ fontSize: 12 }}>
                            已部署模型:
                          </Text>
                          {deployedModels.map((modelId) => (
                            <Tag
                              key={modelId}
                              variant="outlined"
                              style={{ marginInlineEnd: 0, fontSize: 11 }}
                            >
                              {modelId}
                            </Tag>
                          ))}
                        </Flex>
                      )}
                      {sortedWorkers.length > 0 && (
                        <Flex gap={8} wrap>
                          {sortedWorkers.map((w, idx) => {
                            const wLabel = String(
                              w.name || w.url || `worker-${idx + 1}`,
                            );
                            const wStatus = String(
                              w.status || '',
                            ).toLowerCase();
                            const wOnline =
                              wStatus === 'ok' || wStatus === 'mock_ok';
                            const wGpu = String(w.gpu || '').trim();
                            const wLoaded = Array.isArray(w.loadedModels)
                              ? w.loadedModels
                                  .map((m) => String(m || '').trim())
                                  .filter(Boolean)
                              : [];
                            const wUsed = Number(w.vramUsedMb || 0);
                            const wTotal = Number(w.vramTotalMb || 0);
                            return (
                              <Tag
                                key={wLabel}
                                variant="outlined"
                                color={wOnline ? 'default' : 'error'}
                                style={{
                                  marginInlineEnd: 0,
                                  padding: '2px 8px',
                                  fontSize: 11.5,
                                }}
                              >
                                <Space size={6}>
                                  <Badge
                                    status={wOnline ? 'success' : 'error'}
                                  />
                                  <span>{wLabel}</span>
                                  {wGpu && (
                                    <Text
                                      type="secondary"
                                      style={{ fontSize: 11 }}
                                    >
                                      {wGpu}
                                    </Text>
                                  )}
                                  {wLoaded.length > 0 && (
                                    <Text
                                      type="secondary"
                                      style={{ fontSize: 11 }}
                                    >
                                      [{wLoaded.join(', ')}]
                                    </Text>
                                  )}
                                  {wTotal > 0 && (
                                    <Text
                                      type="secondary"
                                      style={{ fontSize: 11 }}
                                    >
                                      {formatGib(wUsed)}/{formatGib(wTotal)} GiB
                                    </Text>
                                  )}
                                </Space>
                              </Tag>
                            );
                          })}
                        </Flex>
                      )}
                    </Flex>
                  )}

                  {node.activeBatch && (
                    <ActiveBatchBanner batch={node.activeBatch} />
                  )}
                </Card>
              );
            })}
          </Flex>
        )}

        {/* 异步任务进度列表 */}
        {jobs.length > 0 && (
          <Card
            size="small"
            variant="outlined"
            title={
              <Flex justify="space-between" align="center">
                <span>异步任务进度 ({jobs.length})</span>
                {selectedJob && (
                  <Button
                    size="small"
                    type="link"
                    onClick={() => setSelectedJobId('')}
                  >
                    取消任务筛选（当前：{selectedJob.title}）
                  </Button>
                )}
              </Flex>
            }
            style={{ borderRadius: 10 }}
          >
            <Flex vertical gap={10}>
              {jobs.map((job) => {
                const sm = jobStatusMeta(job.status);
                const pct =
                  job.totalCount > 0
                    ? Math.min(
                        100,
                        Math.round((job.doneCount / job.totalCount) * 100),
                      )
                    : 0;
                const isSelected = selectedJobId === job.jobId;
                return (
                  <div
                    key={job.jobId}
                    style={{
                      padding: '10px 12px',
                      borderRadius: 8,
                      border: isSelected
                        ? '1px solid var(--ant-color-primary)'
                        : '1px solid var(--ant-color-border-secondary)',
                      background: isSelected
                        ? 'var(--ant-color-primary-bg)'
                        : 'transparent',
                    }}
                  >
                    <Flex justify="space-between" align="center" wrap gap={8}>
                      <Space size={8} wrap>
                        <Tag color={sm.color}>{sm.text}</Tag>
                        <Text strong>{job.title || job.jobId}</Text>
                        {job.stage && (
                          <Tag variant="outlined">阶段: {job.stage}</Tag>
                        )}
                        {job.concurrency > 0 && (
                          <Text type="secondary" style={{ fontSize: 12 }}>
                            并发 {job.concurrency}
                          </Text>
                        )}
                      </Space>
                      <Space size={10} wrap>
                        <Text style={{ fontSize: 12.5 }}>
                          进度{' '}
                          <b>
                            {job.doneCount}/{job.totalCount || '?'}
                          </b>
                        </Text>
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          缓存 {job.cachedCount} · 云卡实算 {job.gpuCount}
                          {job.failedCount > 0
                            ? ` · 失败 ${job.failedCount}`
                            : ''}
                        </Text>
                        {job.ratePerMin > 0 && (
                          <Text type="secondary" style={{ fontSize: 12 }}>
                            {job.ratePerMin.toFixed(1)} 张/分
                          </Text>
                        )}
                        {job.status === 'RUNNING' && job.etaSec > 0 && (
                          <Text
                            style={{
                              fontSize: 12,
                              color: 'var(--ant-color-primary)',
                            }}
                          >
                            预计剩余 {formatDuration(job.etaSec)}
                          </Text>
                        )}
                        <Button
                          size="small"
                          type={isSelected ? 'primary' : 'default'}
                          onClick={() =>
                            setSelectedJobId(isSelected ? '' : job.jobId)
                          }
                        >
                          {isSelected ? '全部日志' : '仅看此任务'}
                        </Button>
                      </Space>
                    </Flex>
                    {job.totalCount > 0 && (
                      <Progress
                        percent={pct}
                        size="small"
                        status={
                          job.status === 'FAILED'
                            ? 'exception'
                            : job.status === 'SUCCEEDED'
                              ? 'success'
                              : 'active'
                        }
                        style={{ marginTop: 6, marginBottom: 0 }}
                      />
                    )}
                    {job.errorMsg && (
                      <Text
                        type="danger"
                        style={{ fontSize: 12, display: 'block', marginTop: 4 }}
                      >
                        {job.errorMsg}
                      </Text>
                    )}
                  </div>
                );
              })}
            </Flex>
          </Card>
        )}

        {/* 实时异步日志流控制台 */}
        <Card
          size="small"
          variant="outlined"
          title={
            <Flex justify="space-between" align="center" wrap gap={8}>
              <span>
                实时异步日志流（显示 {logs.length} 条
                {selectedJob ? ` · ${selectedJob.title}` : ''}）
              </span>
              {!autoFollow && (
                <Tooltip title="日志流已暂停自动滚底，点击恢复跟随">
                  <Button
                    size="small"
                    type="primary"
                    icon={<DownOutlined />}
                    onClick={scrollToBottom}
                  >
                    回到底部查看最新日志
                  </Button>
                </Tooltip>
              )}
            </Flex>
          }
          styles={{ body: { padding: 0 } }}
          style={{ borderRadius: 10, overflow: 'hidden' }}
        >
          <div
            ref={logBoxRef}
            onScroll={handleLogScroll}
            style={{
              background: '#0f172a',
              color: '#e2e8f0',
              fontFamily:
                'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
              fontSize: 12,
              lineHeight: 1.65,
              padding: '12px 14px',
              maxHeight: 460,
              minHeight: 220,
              overflowY: 'auto',
            }}
          >
            {logs.length === 0 ? (
              <div
                style={{
                  color: '#64748b',
                  padding: '24px 0',
                  textAlign: 'center',
                }}
              >
                暂无异步日志记录，等待云卡批次或清洗任务上报...
              </div>
            ) : (
              logs.map((item) => (
                <div
                  key={item.id}
                  style={{
                    display: 'flex',
                    gap: 8,
                    alignItems: 'baseline',
                    borderBottom: '1px solid rgba(148, 163, 184, 0.08)',
                    padding: '2px 0',
                    wordBreak: 'break-all',
                  }}
                >
                  <span style={{ color: '#64748b', flexShrink: 0 }}>
                    {formatTimeSec(item.createdAt)}
                  </span>
                  <span
                    style={{
                      color: logLevelColor(item.level),
                      fontWeight: 600,
                      width: 56,
                      flexShrink: 0,
                    }}
                  >
                    [{item.level}]
                  </span>
                  <span style={{ color: '#38bdf8', flexShrink: 0 }}>
                    [{logSourceLabel(item.source)}]
                  </span>
                  {item.stage && (
                    <span style={{ color: '#a78bfa', flexShrink: 0 }}>
                      ({item.stage})
                    </span>
                  )}
                  <span style={{ color: '#f1f5f9', flex: 1 }}>
                    {item.message}
                  </span>
                </div>
              ))
            )}
          </div>
        </Card>
      </Flex>
    </section>
  );
};
