import { useModel } from '@umijs/max';
import {
  Button,
  Card,
  Col,
  Empty,
  Flex,
  Modal,
  Row,
  Segmented,
  Select,
  Spin,
  Statistic,
  Table,
  Tag,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import React, { useEffect, useMemo, useState } from 'react';
import { resolveUnifiedRootUrl } from '@/requestErrorConfig';

const { Text } = Typography;

type UsageRange = 'today' | '30d' | '90d' | '1y' | 'all';
type FootprintMetric = 'all' | 'image' | 'video' | 'token';

interface LocalUsageLog {
  timestamp?: number;
  type?: string;
  mediaCount?: number;
  billableCount?: number;
  promptTokens?: number;
  completionTokens?: number;
  totalTokens?: number;
}

interface RelayUsageLogRecord {
  id: string;
  model: string;
  modality: string;
  points: number;
  status: string;
  createdAt: string;
}

interface RelayAccountData {
  hasActiveKey?: boolean;
  activeKey?: {
    keyPrefix?: string;
    pointsTotal?: number;
    pointsUsed?: number;
    pointsAvailable?: number;
  } | null;
  recentLogs?: RelayUsageLogRecord[];
}

const USAGE_PREFIX = 'beike.usage-receipt.v1:';
const USAGE_EPOCH_KEY = 'beike.usage-clear.v1';
const LEGACY_USAGE_KEY = 'app_real_usage_logs';

function readLocalUsageLogs(): LocalUsageLog[] {
  if (typeof window === 'undefined') return [];
  try {
    const epoch = window.localStorage.getItem(USAGE_EPOCH_KEY) || 'initial';
    const rows: LocalUsageLog[] = [];
    if (epoch === 'initial') {
      try {
        const legacy = JSON.parse(
          window.localStorage.getItem(LEGACY_USAGE_KEY) || '[]',
        );
        if (Array.isArray(legacy)) {
          for (const row of legacy) {
            if (row && typeof row === 'object') rows.push(row as LocalUsageLog);
          }
        }
      } catch {
        // 忽略损坏缓存
      }
    }
    for (let i = 0; i < window.localStorage.length; i += 1) {
      const key = window.localStorage.key(i);
      if (!key?.startsWith(USAGE_PREFIX)) continue;
      try {
        const row = JSON.parse(window.localStorage.getItem(key) || 'null') as
          | (LocalUsageLog & {
              usageEpoch?: string;
              scope?: { epoch?: string };
            })
          | null;
        if (
          row &&
          (row.usageEpoch || 'initial') === epoch &&
          (row.scope?.epoch || 'initial') === epoch
        ) {
          rows.push(row);
        }
      } catch {
        // 忽略损坏缓存
      }
    }
    return rows;
  } catch {
    return [];
  }
}

function dateKeyOf(ts: number): string {
  const d = new Date(ts);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

function computeStats(logs: LocalUsageLog[], range: UsageRange) {
  const now = Date.now();
  let cutoff = Number.NEGATIVE_INFINITY;
  if (range === 'today') {
    const d = new Date(now);
    cutoff = new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  } else if (range === '30d') {
    cutoff = now - 30 * 86_400_000;
  } else if (range === '90d') {
    cutoff = now - 90 * 86_400_000;
  } else if (range === '1y') {
    cutoff = now - 365 * 86_400_000;
  }

  const allDaySet = new Set<string>();
  const dayStats: Record<
    string,
    { count: number; images: number; videos: number; tokens: number }
  > = {};
  let imageCount = 0;
  let videoCount = 0;
  let totalTokens = 0;

  for (const item of logs) {
    if (
      typeof item.timestamp !== 'number' ||
      !Number.isFinite(item.timestamp) ||
      item.timestamp > now
    ) {
      continue;
    }
    const key = dateKeyOf(item.timestamp);
    allDaySet.add(key);

    const media = Math.max(
      0,
      Number(item.billableCount ?? item.mediaCount ?? 1),
    );
    const tokens = Math.max(
      Number(item.totalTokens || 0),
      Number(item.promptTokens || 0) + Number(item.completionTokens || 0),
    );
    const isImg = item.type === 'image';
    const isVid = item.type === 'video';

    if (!dayStats[key]) {
      dayStats[key] = { count: 0, images: 0, videos: 0, tokens: 0 };
    }
    dayStats[key].count += 1;
    if (isImg) dayStats[key].images += media;
    if (isVid) dayStats[key].videos += media;
    dayStats[key].tokens += tokens;

    if (item.timestamp >= cutoff) {
      if (isImg) imageCount += media;
      if (isVid) videoCount += media;
      totalTokens += tokens;
    }
  }

  const hasDay = (offset: number) => {
    const d = new Date(now);
    d.setHours(0, 0, 0, 0);
    d.setDate(d.getDate() - offset);
    return allDaySet.has(dateKeyOf(d.getTime()));
  };
  let currentStreak = 0;
  const start = hasDay(0) ? 0 : hasDay(1) ? 1 : -1;
  if (start >= 0) {
    for (let offset = start; hasDay(offset); offset += 1) currentStreak += 1;
  }
  let longestStreak = 0;
  let run = 0;
  let prev: number | null = null;
  for (const key of [...allDaySet].sort()) {
    const [y, m, day] = key.split('-').map(Number);
    const t = new Date(y, m - 1, day).getTime();
    run = prev !== null && t - prev === 86_400_000 ? run + 1 : 1;
    longestStreak = Math.max(longestStreak, run);
    prev = t;
  }

  return {
    imageCount,
    videoCount,
    totalTokens,
    currentStreak,
    longestStreak,
    dayStats,
    activeDays: allDaySet.size,
  };
}

export const AccountUsagePanel: React.FC = () => {
  const { token } = theme.useToken();
  const { initialState } = useModel('@@initialState');
  const cu = initialState?.currentUser as
    | (API.CurrentUser & {
        yuntuEnabled?: boolean;
        aiQuotaPoints?: number;
        aiUsedPoints?: number;
        aiAvailablePoints?: number;
      })
    | undefined;

  const [range, setRange] = useState<UsageRange>('30d');
  const [metric, setMetric] = useState<FootprintMetric>('all');
  const [relay, setRelay] = useState<RelayAccountData | null>(null);
  const [loading, setLoading] = useState(false);
  const [logsOpen, setLogsOpen] = useState(false);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    void fetch('/api/relay/account', { credentials: 'include' })
      .then((res) => (res.ok ? res.json() : null))
      .then((data: RelayAccountData | null) => {
        if (!cancelled) setRelay(data);
      })
      .catch(() => {
        if (!cancelled) setRelay(null);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const logs = useMemo(() => readLocalUsageLogs(), []);
  const stats = useMemo(() => computeStats(logs, range), [logs, range]);

  const pointsTotal =
    relay?.activeKey?.pointsTotal ?? Number(cu?.aiQuotaPoints || 0);
  const pointsUsed =
    relay?.activeKey?.pointsUsed ?? Number(cu?.aiUsedPoints || 0);
  const pointsAvailable =
    relay?.activeKey?.pointsAvailable ?? Number(cu?.aiAvailablePoints || 0);

  const heatmapWeeks = useMemo(() => {
    const today = new Date();
    today.setHours(0, 0, 0, 0);
    const dayOfWeek = today.getDay() === 0 ? 6 : today.getDay() - 1;
    const end = new Date(today);
    end.setDate(today.getDate() + (6 - dayOfWeek));
    const start = new Date(end);
    start.setDate(end.getDate() - (26 * 7 - 1));
    const weeks: Array<Array<{ key: string; value: number; future: boolean }>> =
      [];
    const cursor = new Date(start);
    for (let w = 0; w < 26; w += 1) {
      const col: Array<{ key: string; value: number; future: boolean }> = [];
      for (let d = 0; d < 7; d += 1) {
        const key = dateKeyOf(cursor.getTime());
        const future = cursor > today;
        const st = stats.dayStats[key];
        const value =
          future || !st
            ? 0
            : metric === 'image'
              ? st.images
              : metric === 'video'
                ? st.videos
                : metric === 'token'
                  ? st.tokens
                  : st.count;
        col.push({ key, value, future });
        cursor.setDate(cursor.getDate() + 1);
      }
      weeks.push(col);
    }
    return weeks;
  }, [stats.dayStats, metric]);

  const maxCellValue = useMemo(
    () => Math.max(0, ...heatmapWeeks.flatMap((w) => w.map((c) => c.value))),
    [heatmapWeeks],
  );

  const cellColor = (value: number, future: boolean) => {
    if (future) return token.colorFillQuaternary;
    if (value <= 0 || maxCellValue <= 0) return token.colorFillSecondary;
    const ratio = value / maxCellValue;
    if (ratio > 0.75) return token.green7;
    if (ratio > 0.4) return token.green5;
    if (ratio > 0.15) return token.green4;
    return token.green3;
  };

  return (
    <Flex vertical gap={14}>
      <Card
        size="small"
        style={{
          borderRadius: 12,
        }}
      >
        {loading && !relay ? (
          <Flex justify="center" style={{ padding: 12 }}>
            <Spin size="small" />
          </Flex>
        ) : (
          <Flex align="center" justify="space-between" gap={16} wrap>
            <Row gutter={16} style={{ flex: 1, minWidth: 260 }}>
              <Col span={8}>
                <Statistic
                  title="可用积分"
                  value={pointsAvailable}
                  precision={2}
                  styles={{ content: { fontSize: 18, color: token.blue8 } }}
                />
              </Col>
              <Col span={8}>
                <Statistic
                  title="已消耗积分"
                  value={pointsUsed}
                  precision={2}
                  styles={{ content: { fontSize: 18 } }}
                />
              </Col>
              <Col span={8}>
                <Statistic
                  title="总额度配额"
                  value={pointsTotal}
                  precision={2}
                  styles={{ content: { fontSize: 18 } }}
                />
              </Col>
            </Row>
            <Flex align="center" gap={8}>
              <Button size="small" onClick={() => setLogsOpen(true)}>
                调用明细
              </Button>
              {cu?.yuntuEnabled && (
                <Button
                  size="small"
                  onClick={() => {
                    window.location.assign(resolveUnifiedRootUrl('/home'));
                  }}
                >
                  进入创作空间
                </Button>
              )}
            </Flex>
          </Flex>
        )}
      </Card>

      <Card size="small" style={{ borderRadius: 12 }}>
        <Flex
          align="center"
          justify="space-between"
          style={{ marginBottom: 10 }}
        >
          <Text strong>我的创作里程</Text>
          <Select<UsageRange>
            size="small"
            value={range}
            onChange={setRange}
            style={{ width: 110 }}
            options={[
              { value: 'today', label: '今日' },
              { value: '30d', label: '最近 30 天' },
              { value: '90d', label: '最近 90 天' },
              { value: '1y', label: '最近 1 年' },
              { value: 'all', label: '全部时间' },
            ]}
          />
        </Flex>
        <Row gutter={8}>
          <Col span={4}>
            <Statistic
              title="生成图片"
              value={stats.imageCount}
              suffix="张"
              styles={{ content: { fontSize: 16 } }}
            />
          </Col>
          <Col span={4}>
            <Statistic
              title="生成视频"
              value={stats.videoCount}
              suffix="支"
              styles={{ content: { fontSize: 16 } }}
            />
          </Col>
          <Col span={6}>
            <Statistic
              title="已记录 Token"
              value={stats.totalTokens}
              styles={{ content: { fontSize: 16 } }}
            />
          </Col>
          <Col span={5}>
            <Statistic
              title="当前连续创作"
              value={stats.currentStreak}
              suffix="天"
              styles={{ content: { fontSize: 16 } }}
            />
          </Col>
          <Col span={5}>
            <Statistic
              title="最长连续创作"
              value={stats.longestStreak}
              suffix="天"
              styles={{ content: { fontSize: 16 } }}
            />
          </Col>
        </Row>
      </Card>

      <Card size="small" style={{ borderRadius: 12 }}>
        <Flex
          align="center"
          justify="space-between"
          wrap
          gap={8}
          style={{ marginBottom: 10 }}
        >
          <div>
            <Text strong>灵感足迹</Text>
            <Text type="secondary" style={{ fontSize: 12, marginLeft: 8 }}>
              近半年累计活跃 {stats.activeDays} 天
            </Text>
          </div>
          <Segmented<FootprintMetric>
            size="small"
            value={metric}
            onChange={setMetric}
            options={[
              { value: 'all', label: '创作' },
              { value: 'image', label: '图片' },
              { value: 'video', label: '视频' },
              { value: 'token', label: 'Token' },
            ]}
          />
        </Flex>
        {logs.length === 0 ? (
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description="暂无本地创作足迹，在创作空间生成作品后将实时统计"
          />
        ) : (
          <div
            style={{
              display: 'grid',
              gridTemplateColumns: 'repeat(26, minmax(0, 1fr))',
              gap: 4,
              padding: '4px 0',
            }}
          >
            {heatmapWeeks.map((week) => (
              <div
                key={week[0]?.key || 'week'}
                style={{
                  display: 'grid',
                  gridTemplateRows: 'repeat(7, minmax(0, 1fr))',
                  gap: 4,
                }}
              >
                {week.map((cell) => (
                  <Tooltip
                    key={cell.key}
                    title={
                      cell.future ? cell.key : `${cell.key}：${cell.value}`
                    }
                  >
                    <div
                      style={{
                        width: '100%',
                        aspectRatio: '1 / 1',
                        borderRadius: 2,
                        background: cellColor(cell.value, cell.future),
                      }}
                    />
                  </Tooltip>
                ))}
              </div>
            ))}
          </div>
        )}
      </Card>

      <Modal
        open={logsOpen}
        title="算力调用明细"
        onCancel={() => setLogsOpen(false)}
        footer={null}
        width={620}
        centered
        destroyOnHidden
      >
        <Table<RelayUsageLogRecord>
          size="small"
          rowKey="id"
          pagination={false}
          dataSource={relay?.recentLogs || []}
          locale={{ emptyText: '暂无算力调用记录' }}
          columns={[
            {
              title: '模型',
              dataIndex: 'model',
              key: 'model',
              ellipsis: true,
            },
            {
              title: '类型',
              dataIndex: 'modality',
              key: 'modality',
              width: 90,
            },
            {
              title: '状态',
              dataIndex: 'status',
              key: 'status',
              width: 90,
              render: (st: string) => (
                <Tag
                  color={
                    st === 'refunded'
                      ? 'green'
                      : st === 'failed'
                        ? 'red'
                        : st === 'reserved'
                          ? 'blue'
                          : 'default'
                  }
                >
                  {st === 'refunded'
                    ? '已退回'
                    : st === 'failed'
                      ? '失败'
                      : st === 'reserved'
                        ? '预冻'
                        : '已消耗'}
                </Tag>
              ),
            },
            {
              title: '积分变动',
              dataIndex: 'points',
              key: 'points',
              width: 100,
              align: 'right',
              render: (pts: number, row) => {
                const numeric = Number(pts);
                const safePts = Number.isFinite(numeric)
                  ? Math.abs(numeric)
                  : 0;
                if (row.status === 'refunded') return `+${safePts.toFixed(2)}`;
                if (row.status === 'failed') return '0.00';
                return `-${safePts.toFixed(2)}`;
              },
            },
            {
              title: '时间',
              dataIndex: 'createdAt',
              key: 'createdAt',
              width: 160,
              render: (ts: string) =>
                ts ? new Date(ts).toLocaleString('zh-CN') : '-',
            },
          ]}
        />
      </Modal>
    </Flex>
  );
};
