import { CheckCircleFilled } from '@ant-design/icons';
import { PageContainer, ProCard } from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history, useAccess, useModel } from '@umijs/max';
import {
  Badge,
  Button,
  Card,
  Col,
  Empty,
  Flex,
  Progress,
  Row,
  Segmented,
  Skeleton,
  Space,
  Statistic,
  Table,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { type FC, useMemo, useState } from 'react';
import { type BrandKey, BrandLogo } from '@/components';
import { BizDashboardView } from '@/pages/biz/components/BizDashboardView';
import { QuarkPillTrack } from '@/pages/quark/components/QuarkPillTrack';
import QuarkDashboardPage from '@/pages/quark/dashboard';
import { novelApi } from '@/services/novel/api';
import type {
  AdminBizSupplierSummary,
  GovernanceBizLine,
  SystemServiceItem,
} from '@/services/novel/types';
import { BaotaMonitorChart, formatKBps } from './BaotaMonitorChart';
import useStyles from './style.style';

const { Text } = Typography;

function getGreeting(): string {
  const h = new Date().getHours();
  if (h < 12) return '早安';
  if (h < 18) return '下午好';
  return '晚上好';
}

function formatUptime(sec: number): string {
  if (!sec || sec < 0) return '0 秒';
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = sec % 60;
  if (d > 0) return `${d}天 ${h}小时 ${m}分`;
  if (h > 0) return `${h}小时 ${m}分`;
  if (m > 0) return `${m}分 ${s}秒`;
  return `${s}秒`;
}

function formatMB(mb: number): string {
  if (!mb || mb <= 0) return '0 MB';
  if (mb >= 1024) return `${(mb / 1024).toFixed(2)} GB`;
  return `${mb.toFixed(0)} MB`;
}

/** 宝塔面板三色警戒阈值：<70% 翠绿、70~85% 琥珀橙、>=85% 红 */
function getBaotaRingColor(pct: number): string {
  if (pct >= 85) return '#ef4444';
  if (pct >= 70) return '#f59e0b';
  return '#20a53a';
}

function getBaotaLoadTag(pct: number): { color: string; text: string } {
  if (pct >= 85) return { color: 'error', text: '负载过高' };
  if (pct >= 70) return { color: 'warning', text: '略微拥堵' };
  return { color: 'success', text: '运行流畅' };
}

type BizBoardKey = 'quark_account' | GovernanceBizLine;
type AdminBizSubView = 'summary' | BizBoardKey;

const BIZ_BOARD_META: {
  key: BizBoardKey;
  label: string;
  brand: BrandKey;
}[] = [
  { key: 'quark_account', label: '阿里 · 夸克引入', brand: 'quark' },
  { key: 'meituan_novel', label: '美团 · 美团小说', brand: 'meituan' },
  { key: 'jd_graphic', label: '京东 · 京东图文', brand: 'jd' },
  { key: 'jd_video', label: '京东 · 京东视频', brand: 'jd' },
];

const TABLE_BIZ_TAG: Record<string, { text: string; color: string }> = {
  quark_accounts: { text: '夸克引入', color: 'cyan' },
  quark_account_reviews: { text: '夸克终审', color: 'blue' },
  quark_authorizations: { text: '夸克授权', color: 'geekblue' },
  quark_dedup_keys: { text: '查重索引', color: 'purple' },
  books: { text: '美团小说', color: 'magenta' },
  chapters: { text: '美团章节', color: 'magenta' },
  jd_contents: { text: '京东内容', color: 'red' },
  biz_operation_logs: { text: '系统审计', color: 'default' },
};

const Workplace: FC = () => {
  const { styles } = useStyles();
  const access = useAccess();
  const queryClient = useQueryClient();
  const { initialState } = useModel('@@initialState');
  const currentUser = initialState?.currentUser as
    | (API.CurrentUser & {
        bizLine?: string;
        role?: string;
        deptCode?: string;
        orgId?: number;
        orgName?: string;
      })
    | undefined;

  const [adminMode, setAdminMode] = useState<'system' | 'business'>('system');
  const [adminBizView, setAdminBizView] = useState<AdminBizSubView>('summary');
  const [chartTab, setChartTab] = useState<'net' | 'sys'>('net');

  // 系统与服务器监控每 5 秒同步一次，驱动宝塔折线图平滑滚动（切后台自动暂停轮询）
  const { data: sysStatus, isLoading: sysLoading } = useQuery({
    queryKey: ['admin-system-status'],
    queryFn: () => novelApi.getAdminSystemStatus(),
    enabled: access.isPlatformAdmin,
    refetchInterval: adminMode === 'system' ? 5000 : false,
    refetchIntervalInBackground: false,
  });

  const { data: dashStats, isLoading: bizOverviewLoading } = useQuery({
    queryKey: ['novel-dashboard-stats', currentUser?.userid],
    queryFn: () => novelApi.getDashboardStats(),
    enabled: access.isPlatformAdmin && adminMode === 'business',
  });

  const { data: supplierOverview, isLoading: supplierOverviewLoading } =
    useQuery({
      queryKey: ['admin-suppliers-overview'],
      queryFn: () => novelApi.getAdminSuppliersOverview(),
      enabled: access.isPlatformAdmin && adminMode === 'business',
    });

  const { data: recentLogsPage, isLoading: recentLogsLoading } = useQuery({
    queryKey: ['admin-workplace-recent-logs'],
    queryFn: () => novelApi.listAdminOperationLogs({ page: 1, pageSize: 7 }),
    enabled: access.isPlatformAdmin && adminMode === 'business',
  });

  const visibleBizBoards = useMemo(() => {
    if (access.isPlatformAdmin) return BIZ_BOARD_META;
    return BIZ_BOARD_META.filter((b) => {
      if (b.key === 'quark_account') return access.canViewQuark;
      if (b.key === 'meituan_novel') return access.canViewMeituan;
      if (b.key === 'jd_graphic') return access.canViewJdGraphic;
      if (b.key === 'jd_video') return access.canViewJdVideo;
      return false;
    });
  }, [access]);

  const [selectedBizBoard, setSelectedBizBoard] = useState<BizBoardKey>(
    () => visibleBizBoards[0]?.key || 'quark_account',
  );

  const activeBizBoard: BizBoardKey = visibleBizBoards.some(
    (b) => b.key === selectedBizBoard,
  )
    ? selectedBizBoard
    : visibleBizBoards[0]?.key || 'quark_account';

  const activeTables = useMemo(() => {
    const all = sysStatus?.tables || [];
    return all.filter((t) => t.rows > 0);
  }, [sysStatus?.tables]);

  const maxTableRows = useMemo(() => {
    return activeTables.reduce((m, t) => Math.max(m, t.rows), 1);
  }, [activeTables]);

  // ==================== 视图 A：超级管理员（宝塔面板风格主机监控 & 全平台业务总览） ====================
  if (access.isPlatformAdmin) {
    const loadPct = Math.round(sysStatus?.loadUsedPct ?? 0);
    const cpuPct = Math.round(sysStatus?.cpuUsedPct ?? 0);
    const memPct = Math.round(sysStatus?.hostMemUsedPct ?? 0);
    const diskPct = Math.round(sysStatus?.diskUsedPct ?? 0);
    const loadTag = getBaotaLoadTag(loadPct);
    const metricHistory = sysStatus?.history || [];

    return (
      <PageContainer header={{ title: false, breadcrumb: {} }}>
        <Flex vertical gap={16}>
          {/* 1. 单行紧凑主机状态顶栏（左右严格单行水平对齐，绝不折行） */}
          <div className={styles.topStatusBar}>
            <Flex justify="space-between" align="center" wrap gap={12}>
              {!currentUser?.name ? (
                <Skeleton.Input active size="small" style={{ width: 320 }} />
              ) : (
                <Space size={10} wrap>
                  <Badge status="processing" />
                  <Text strong style={{ fontSize: 15 }}>
                    {sysStatus?.osPretty || sysStatus?.osArch || '服务器监控'}
                  </Text>
                  <Tag color="blue" style={{ margin: 0 }}>
                    平台超级管理员 · {currentUser.name}
                  </Tag>
                  <Text type="secondary" style={{ fontSize: 12.5 }}>
                    主机 {sysStatus?.hostname || '-'} · 已稳定运行{' '}
                    <b>{formatUptime(sysStatus?.uptimeSec ?? 0)}</b> · PID{' '}
                    {sysStatus?.pid || '-'}
                  </Text>
                </Space>
              )}

              <Flex align="center" gap={10} style={{ flexShrink: 0 }}>
                <QuarkPillTrack<'system' | 'business'>
                  nowrap
                  value={adminMode}
                  showCounts={false}
                  items={[
                    { key: 'system', label: '服务器与系统监控' },
                    { key: 'business', label: '全平台业务汇总' },
                  ]}
                  onChange={setAdminMode}
                />
                <Button
                  style={{ height: 36, borderRadius: 9 }}
                  onClick={() =>
                    void Promise.all([
                      queryClient.invalidateQueries({
                        queryKey: ['admin-system-status'],
                      }),
                      queryClient.invalidateQueries({
                        queryKey: ['novel-dashboard-stats'],
                      }),
                      queryClient.invalidateQueries({
                        queryKey: ['admin-suppliers-overview'],
                      }),
                      queryClient.invalidateQueries({
                        queryKey: ['admin-workplace-recent-logs'],
                      }),
                    ])
                  }
                >
                  刷新
                </Button>
              </Flex>
            </Flex>
          </div>

          {adminMode === 'system' ? (
            <>
              {/* 2. 宝塔经典 4 联圆环状态仪表盘 */}
              <Row gutter={[16, 16]} align="stretch">
                <Col xs={24} sm={12} xl={6} className={styles.stretchCol}>
                  <ProCard
                    variant="outlined"
                    loading={sysLoading}
                    className={styles.ringCard}
                  >
                    <Flex justify="space-between" align="center">
                      <Text strong>负载状态</Text>
                      <Tag color={loadTag.color} style={{ margin: 0 }}>
                        {loadTag.text}
                      </Tag>
                    </Flex>
                    <Flex
                      vertical
                      align="center"
                      gap={8}
                      style={{ margin: '14px 0' }}
                    >
                      <Progress
                        type="circle"
                        percent={loadPct}
                        size={112}
                        strokeWidth={9}
                        strokeColor={getBaotaRingColor(loadPct)}
                        railColor="#f1f5f9"
                        format={(p) => (
                          <span
                            style={{
                              fontSize: 22,
                              fontWeight: 700,
                              color: '#0f172a',
                            }}
                          >
                            {p}%
                          </span>
                        )}
                      />
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        1分钟负载 {sysStatus?.load1 ?? 0}
                      </Text>
                    </Flex>
                    <Flex
                      justify="space-between"
                      style={{
                        fontSize: 12,
                        color: '#64748b',
                        borderTop: '1px solid #f1f5f9',
                        paddingTop: 10,
                      }}
                    >
                      <span>5m：{sysStatus?.load5 ?? 0}</span>
                      <span>15m：{sysStatus?.load15 ?? 0}</span>
                    </Flex>
                  </ProCard>
                </Col>

                <Col xs={24} sm={12} xl={6} className={styles.stretchCol}>
                  <ProCard
                    variant="outlined"
                    loading={sysLoading}
                    className={styles.ringCard}
                  >
                    <Flex justify="space-between" align="center">
                      <Text strong>CPU 使用率</Text>
                      <Tag color="blue" style={{ margin: 0 }}>
                        {sysStatus?.cpuCores ?? 0} 核心
                      </Tag>
                    </Flex>
                    <Flex
                      vertical
                      align="center"
                      gap={8}
                      style={{ margin: '14px 0' }}
                    >
                      <Progress
                        type="circle"
                        percent={cpuPct}
                        size={112}
                        strokeWidth={9}
                        strokeColor={getBaotaRingColor(cpuPct)}
                        railColor="#f1f5f9"
                        format={(p) => (
                          <span
                            style={{
                              fontSize: 22,
                              fontWeight: 700,
                              color: '#0f172a',
                            }}
                          >
                            {p}%
                          </span>
                        )}
                      />
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        {sysStatus?.cpuCores ?? 0} 核心处理单元
                      </Text>
                    </Flex>
                    <Flex
                      justify="space-between"
                      style={{
                        fontSize: 12,
                        color: '#64748b',
                        borderTop: '1px solid #f1f5f9',
                        paddingTop: 10,
                      }}
                    >
                      <span>协程：{sysStatus?.goroutines ?? 0}</span>
                      <span>{sysStatus?.goVersion || 'Go'}</span>
                    </Flex>
                  </ProCard>
                </Col>

                <Col xs={24} sm={12} xl={6} className={styles.stretchCol}>
                  <ProCard
                    variant="outlined"
                    loading={sysLoading}
                    className={styles.ringCard}
                  >
                    <Flex justify="space-between" align="center">
                      <Text strong>内存使用率</Text>
                      <Tag color="geekblue" style={{ margin: 0 }}>
                        Go 堆 {sysStatus?.goMemAllocMB ?? 0} MB
                      </Tag>
                    </Flex>
                    <Flex
                      vertical
                      align="center"
                      gap={8}
                      style={{ margin: '14px 0' }}
                    >
                      <Progress
                        type="circle"
                        percent={memPct}
                        size={112}
                        strokeWidth={9}
                        strokeColor={getBaotaRingColor(memPct)}
                        railColor="#f1f5f9"
                        format={(p) => (
                          <span
                            style={{
                              fontSize: 22,
                              fontWeight: 700,
                              color: '#0f172a',
                            }}
                          >
                            {p}%
                          </span>
                        )}
                      />
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        {formatMB(sysStatus?.hostMemUsedMB ?? 0)} /{' '}
                        {formatMB(sysStatus?.hostMemTotalMB ?? 0)}
                      </Text>
                    </Flex>
                    <Flex
                      justify="space-between"
                      style={{
                        fontSize: 12,
                        color: '#64748b',
                        borderTop: '1px solid #f1f5f9',
                        paddingTop: 10,
                      }}
                    >
                      <span>Go Sys：{sysStatus?.goMemSysMB ?? 0} MB</span>
                      <span>实时同步中</span>
                    </Flex>
                  </ProCard>
                </Col>

                <Col xs={24} sm={12} xl={6} className={styles.stretchCol}>
                  <ProCard
                    variant="outlined"
                    loading={sysLoading}
                    className={styles.ringCard}
                  >
                    <Flex justify="space-between" align="center">
                      <Text strong>磁盘空间 (/)</Text>
                      <Tag
                        color={diskPct >= 85 ? 'error' : 'purple'}
                        style={{ margin: 0 }}
                      >
                        余 {sysStatus?.diskFreeGB ?? 0} GB
                      </Tag>
                    </Flex>
                    <Flex
                      vertical
                      align="center"
                      gap={8}
                      style={{ margin: '14px 0' }}
                    >
                      <Progress
                        type="circle"
                        percent={diskPct}
                        size={112}
                        strokeWidth={9}
                        strokeColor={getBaotaRingColor(diskPct)}
                        railColor="#f1f5f9"
                        format={(p) => (
                          <span
                            style={{
                              fontSize: 22,
                              fontWeight: 700,
                              color: '#0f172a',
                            }}
                          >
                            {p}%
                          </span>
                        )}
                      />
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        {sysStatus?.diskUsedGB ?? 0} GB /{' '}
                        {sysStatus?.diskTotalGB ?? 0} GB
                      </Text>
                    </Flex>
                    <Flex
                      justify="space-between"
                      style={{
                        fontSize: 12,
                        color: '#64748b',
                        borderTop: '1px solid #f1f5f9',
                        paddingTop: 10,
                      }}
                    >
                      <span>主库：{sysStatus?.dbSizeMB ?? 0} MB</span>
                      <span>WAL：{sysStatus?.walSizeMB ?? 0} MB</span>
                    </Flex>
                  </ProCard>
                </Col>
              </Row>

              {/* 3. 宝塔概览 4 宫格资产卡（横向等高铺满，点击直达对应模块） */}
              <Row gutter={[16, 16]} align="stretch">
                <Col xs={12} xl={6} className={styles.stretchCol}>
                  <Card
                    variant="outlined"
                    className={styles.overviewTile}
                    style={{ width: '100%' }}
                    onClick={() => setAdminMode('business')}
                  >
                    <Flex justify="space-between" align="center">
                      <div>
                        <Text type="secondary" style={{ fontSize: 12.5 }}>
                          大厂业务项目
                        </Text>
                        <div
                          style={{
                            fontSize: 24,
                            fontWeight: 700,
                            lineHeight: '34px',
                            color: '#0f172a',
                          }}
                        >
                          4 <span style={{ fontSize: 13 }}>个</span>
                        </div>
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          夸克 · 小说 · 图文 · 视频
                        </Text>
                      </div>
                    </Flex>
                  </Card>
                </Col>

                <Col xs={12} xl={6} className={styles.stretchCol}>
                  <Card
                    variant="outlined"
                    className={styles.overviewTile}
                    style={{ width: '100%' }}
                    onClick={() => history.push('/suppliers')}
                  >
                    <Flex justify="space-between" align="center">
                      <div>
                        <Text type="secondary" style={{ fontSize: 12.5 }}>
                          合作供应商与成员
                        </Text>
                        <div
                          style={{
                            fontSize: 24,
                            fontWeight: 700,
                            lineHeight: '34px',
                            color: '#0f172a',
                          }}
                        >
                          {sysStatus?.activeSupplierOrgs ?? 0}{' '}
                          <span style={{ fontSize: 13 }}>家</span>
                        </div>
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          内部 {sysStatus?.internalUsers ?? 0} 人 · 供应商{' '}
                          {sysStatus?.supplierUsers ?? 0} 人
                        </Text>
                      </div>
                    </Flex>
                  </Card>
                </Col>

                <Col xs={12} xl={6} className={styles.stretchCol}>
                  <Card
                    variant="outlined"
                    className={styles.overviewTile}
                    style={{ width: '100%' }}
                    onClick={() => history.push('/admin/logs')}
                  >
                    <Flex justify="space-between" align="center">
                      <div>
                        <Text type="secondary" style={{ fontSize: 12.5 }}>
                          SQLite 主库引擎
                        </Text>
                        <div
                          style={{
                            fontSize: 24,
                            fontWeight: 700,
                            lineHeight: '34px',
                            color: '#0f172a',
                          }}
                        >
                          {sysStatus?.dbSizeMB ?? 0}{' '}
                          <span style={{ fontSize: 13 }}>MB</span>
                        </div>
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          {sysStatus?.journalMode || 'WAL'} · 延迟{' '}
                          <b style={{ color: '#20a53a' }}>
                            {sysStatus?.dbPingMs ?? 0} ms
                          </b>
                        </Text>
                      </div>
                    </Flex>
                  </Card>
                </Col>

                <Col xs={12} xl={6} className={styles.stretchCol}>
                  <Card
                    variant="outlined"
                    className={styles.overviewTile}
                    style={{ width: '100%' }}
                    onClick={() => history.push('/tech/ai')}
                  >
                    <Flex justify="space-between" align="center">
                      <div>
                        <Text type="secondary" style={{ fontSize: 12.5 }}>
                          API 网关与中台资产
                        </Text>
                        <div
                          style={{
                            fontSize: 24,
                            fontWeight: 700,
                            lineHeight: '34px',
                            color: '#059669',
                          }}
                        >
                          {sysStatus?.pullSuccessRate ?? 100}%
                        </div>
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          接口凭证 {sysStatus?.techKeyCount ?? 0} · Skill{' '}
                          {sysStatus?.skillCount ?? 0} · 资料{' '}
                          {sysStatus?.materialCount ?? 0}
                        </Text>
                      </div>
                    </Flex>
                  </Card>
                </Col>
              </Row>

              {/* 4. 下半屏等高双栏：宝塔流量/负载实时曲线 + 服务运行状态与数据存储分布 */}
              <Row gutter={[16, 16]} align="stretch">
                <Col xs={24} xl={14} className={styles.stretchCol}>
                  <Card
                    variant="outlined"
                    className={styles.stretchCard}
                    title={
                      <Flex align="center" gap={12}>
                        <Text strong>实时监控</Text>
                        <Segmented
                          size="small"
                          value={chartTab}
                          onChange={(v) => setChartTab(v as 'net' | 'sys')}
                          options={[
                            { label: '网络流量', value: 'net' },
                            { label: 'CPU / 内存趋势', value: 'sys' },
                          ]}
                        />
                      </Flex>
                    }
                    extra={
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        5s 实时采样 · 最近 {metricHistory.length} 个监控点
                      </Text>
                    }
                  >
                    {chartTab === 'net' ? (
                      <Row gutter={[12, 12]} style={{ marginBottom: 12 }}>
                        <Col xs={12} sm={6}>
                          <div className={styles.chartMetricBox}>
                            <Text type="secondary" style={{ fontSize: 12 }}>
                              <span style={{ color: '#1677ff' }}>●</span>{' '}
                              上行速率
                            </Text>
                            <div style={{ fontSize: 16, fontWeight: 700 }}>
                              {formatKBps(sysStatus?.netTxKBps ?? 0)}
                            </div>
                          </div>
                        </Col>
                        <Col xs={12} sm={6}>
                          <div className={styles.chartMetricBox}>
                            <Text type="secondary" style={{ fontSize: 12 }}>
                              <span style={{ color: '#20a53a' }}>●</span>{' '}
                              下行速率
                            </Text>
                            <div style={{ fontSize: 16, fontWeight: 700 }}>
                              {formatKBps(sysStatus?.netRxKBps ?? 0)}
                            </div>
                          </div>
                        </Col>
                        <Col xs={12} sm={6}>
                          <div className={styles.chartMetricBox}>
                            <Text type="secondary" style={{ fontSize: 12 }}>
                              总发送流量
                            </Text>
                            <div style={{ fontSize: 16, fontWeight: 700 }}>
                              {sysStatus?.netTotalTxGB ?? 0} GB
                            </div>
                          </div>
                        </Col>
                        <Col xs={12} sm={6}>
                          <div className={styles.chartMetricBox}>
                            <Text type="secondary" style={{ fontSize: 12 }}>
                              总接收流量
                            </Text>
                            <div style={{ fontSize: 16, fontWeight: 700 }}>
                              {sysStatus?.netTotalRxGB ?? 0} GB
                            </div>
                          </div>
                        </Col>
                      </Row>
                    ) : (
                      <Row gutter={[12, 12]} style={{ marginBottom: 12 }}>
                        <Col xs={12} sm={6}>
                          <div className={styles.chartMetricBox}>
                            <Text type="secondary" style={{ fontSize: 12 }}>
                              <span style={{ color: '#2563eb' }}>●</span> CPU
                              使用率
                            </Text>
                            <div style={{ fontSize: 16, fontWeight: 700 }}>
                              {sysStatus?.cpuUsedPct ?? 0}%
                            </div>
                          </div>
                        </Col>
                        <Col xs={12} sm={6}>
                          <div className={styles.chartMetricBox}>
                            <Text type="secondary" style={{ fontSize: 12 }}>
                              <span style={{ color: '#20a53a' }}>●</span>{' '}
                              内存使用率
                            </Text>
                            <div style={{ fontSize: 16, fontWeight: 700 }}>
                              {sysStatus?.hostMemUsedPct ?? 0}%
                            </div>
                          </div>
                        </Col>
                        <Col xs={12} sm={6}>
                          <div className={styles.chartMetricBox}>
                            <Text type="secondary" style={{ fontSize: 12 }}>
                              1m 系统负载
                            </Text>
                            <div style={{ fontSize: 16, fontWeight: 700 }}>
                              {sysStatus?.load1 ?? 0}
                            </div>
                          </div>
                        </Col>
                        <Col xs={12} sm={6}>
                          <div className={styles.chartMetricBox}>
                            <Text type="secondary" style={{ fontSize: 12 }}>
                              Go 运行时协程
                            </Text>
                            <div style={{ fontSize: 16, fontWeight: 700 }}>
                              {sysStatus?.goroutines ?? 0}
                            </div>
                          </div>
                        </Col>
                      </Row>
                    )}

                    <BaotaMonitorChart data={metricHistory} mode={chartTab} />
                  </Card>
                </Col>

                <Col xs={24} xl={10} className={styles.stretchCol}>
                  <Flex vertical gap={16} style={{ width: '100%' }}>
                    <Card
                      variant="outlined"
                      size="small"
                      style={{ borderRadius: 12 }}
                      title="核心服务运行状态"
                      extra={
                        <Tag color="success" style={{ margin: 0 }}>
                          全部正常
                        </Tag>
                      }
                    >
                      <Flex vertical gap={8}>
                        {(sysStatus?.services || []).map(
                          (svc: SystemServiceItem) => (
                            <div key={svc.key} className={styles.serviceRow}>
                              <div>
                                <Space size={6}>
                                  <CheckCircleFilled
                                    style={{ color: '#20a53a', fontSize: 14 }}
                                  />
                                  <Text strong style={{ fontSize: 13 }}>
                                    {svc.name}
                                  </Text>
                                  <Tag style={{ margin: 0, fontSize: 11 }}>
                                    {svc.endpoint}
                                  </Tag>
                                </Space>
                                <div
                                  style={{
                                    fontSize: 12,
                                    color: '#64748b',
                                    marginLeft: 20,
                                    marginTop: 2,
                                  }}
                                >
                                  {svc.detail}
                                </div>
                              </div>
                              <Tag color="success" style={{ margin: 0 }}>
                                运行中
                              </Tag>
                            </div>
                          ),
                        )}
                      </Flex>
                    </Card>

                    <Card
                      variant="outlined"
                      size="small"
                      className={styles.stretchCard}
                      title="核心业务数据存储分布"
                      extra={
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          共 {activeTables.length} 个活跃数据域
                        </Text>
                      }
                    >
                      <Flex vertical gap={10}>
                        {activeTables.map((tb) => {
                          const meta = TABLE_BIZ_TAG[tb.name] || {
                            text: '平台',
                            color: 'default',
                          };
                          const ratio = Math.max(
                            4,
                            Math.round((tb.rows / maxTableRows) * 100),
                          );
                          return (
                            <div key={tb.name}>
                              <Flex
                                justify="space-between"
                                align="center"
                                style={{ marginBottom: 4 }}
                              >
                                <Space size={6}>
                                  <Tag color={meta.color} style={{ margin: 0 }}>
                                    {meta.text}
                                  </Tag>
                                  <Text style={{ fontSize: 13 }}>
                                    {tb.label}
                                  </Text>
                                </Space>
                                <Text strong style={{ fontSize: 13 }}>
                                  {tb.rows.toLocaleString()} 条
                                </Text>
                              </Flex>
                              <Progress
                                percent={ratio}
                                showInfo={false}
                                size="small"
                                railColor="#f1f5f9"
                                strokeColor="#1677ff"
                              />
                            </div>
                          );
                        })}
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          美团小说与京东图文/视频业务库均已就绪，接入数据后自动在此统计分布。
                        </Text>
                      </Flex>
                    </Card>
                  </Flex>
                </Col>
              </Row>
            </>
          ) : (
            /* ==================== 超级管理员副屏：全平台业务汇总与分线指标看板 ==================== */
            <>
              <Card
                size="small"
                variant="outlined"
                style={{ borderRadius: 12 }}
                styles={{ body: { padding: '10px 14px' } }}
              >
                <Flex justify="space-between" align="center" wrap gap={10}>
                  <QuarkPillTrack<AdminBizSubView>
                    nowrap
                    value={adminBizView}
                    showCounts={false}
                    items={[
                      { key: 'summary', label: '全平台业务总览' },
                      ...BIZ_BOARD_META.map((b) => ({
                        key: b.key,
                        label: b.label,
                        icon: <BrandLogo brand={b.brand} size={14} />,
                      })),
                    ]}
                    onChange={setAdminBizView}
                  />
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    可点击任意业务线直接预览该线独立数据指标看板
                  </Text>
                </Flex>
              </Card>

              {adminBizView === 'quark_account' ? (
                <QuarkDashboardPage embedded />
              ) : adminBizView !== 'summary' ? (
                <BizDashboardView
                  key={adminBizView}
                  bizLine={adminBizView}
                  embedded
                />
              ) : (
                <>
                  <Row gutter={[16, 16]} align="stretch">
                    {[
                      {
                        title: '阿里业务 · 夸克引入',
                        brand: 'quark' as BrandKey,
                        color: '#0D53FF',
                        path: '/ali/quark/accounts',
                        mainLabel: '提报总数 / 授权成功',
                        mainVal: `${(dashStats?.quarkAccountTotal ?? 0).toLocaleString()} / ${(dashStats?.quarkAuthSuccess ?? 0).toLocaleString()}`,
                        pending: dashStats?.quarkAccountPending ?? 0,
                        rateLabel: '交付转化率',
                        rate:
                          (dashStats?.quarkAccountTotal ?? 0) > 0
                            ? Math.round(
                                ((dashStats?.quarkAccountExported ?? 0) /
                                  (dashStats?.quarkAccountTotal ?? 1)) *
                                  100,
                              )
                            : 0,
                      },
                      {
                        title: '美团业务 · 美团小说',
                        brand: 'meituan' as BrandKey,
                        color: '#722ed1',
                        path: '/meituan/novel/books',
                        mainLabel: '已上架 / 总书目',
                        mainVal: `${dashStats?.publishedBooks ?? 0} / ${dashStats?.totalBooks ?? 0} 本`,
                        pending: dashStats?.meituanPendingAudit ?? 0,
                        rateLabel: '书目上架率',
                        rate:
                          (dashStats?.totalBooks ?? 0) > 0
                            ? Math.round(
                                ((dashStats?.publishedBooks ?? 0) /
                                  (dashStats?.totalBooks ?? 1)) *
                                  100,
                              )
                            : 0,
                      },
                      {
                        title: '京东业务 · 京东图文',
                        brand: 'jd' as BrandKey,
                        color: '#e1251b',
                        path: '/jd/graphic',
                        mainLabel: '已外投 / 图文总稿件',
                        mainVal: `${dashStats?.jdGraphicOnline ?? 0} / ${dashStats?.jdGraphicTotal ?? 0} 篇`,
                        pending: dashStats?.jdGraphicPendingAudit ?? 0,
                        rateLabel: '图文外投率',
                        rate:
                          (dashStats?.jdGraphicTotal ?? 0) > 0
                            ? Math.round(
                                ((dashStats?.jdGraphicOnline ?? 0) /
                                  (dashStats?.jdGraphicTotal ?? 1)) *
                                  100,
                              )
                            : 0,
                      },
                      {
                        title: '京东业务 · 京东视频',
                        brand: 'jd' as BrandKey,
                        color: '#fa541c',
                        path: '/jd/video',
                        mainLabel: '已外投 / 短视频成片',
                        mainVal: `${dashStats?.jdVideoOnline ?? 0} / ${dashStats?.jdVideoTotal ?? 0} 条`,
                        pending: dashStats?.jdVideoPendingAudit ?? 0,
                        rateLabel: '视频外投率',
                        rate:
                          (dashStats?.jdVideoTotal ?? 0) > 0
                            ? Math.round(
                                ((dashStats?.jdVideoOnline ?? 0) /
                                  (dashStats?.jdVideoTotal ?? 1)) *
                                  100,
                              )
                            : 0,
                      },
                    ].map((item) => (
                      <Col
                        xs={24}
                        sm={12}
                        xl={6}
                        key={item.title}
                        className={styles.stretchCol}
                      >
                        <ProCard
                          variant="outlined"
                          hoverable
                          loading={bizOverviewLoading}
                          onClick={() => history.push(item.path)}
                          className={styles.ringCard}
                          style={{
                            borderTop: `3px solid ${item.color}`,
                          }}
                        >
                          <Flex
                            justify="space-between"
                            align="center"
                            style={{ marginBottom: 12 }}
                          >
                            <Space size={8} align="center">
                              <BrandLogo brand={item.brand} size={20} />
                              <Text strong style={{ fontSize: 14.5 }}>
                                {item.title}
                              </Text>
                            </Space>
                            <Tag
                              color={item.pending > 0 ? 'warning' : 'success'}
                              style={{ margin: 0 }}
                            >
                              待审 {item.pending}
                            </Tag>
                          </Flex>
                          <Statistic
                            title={item.mainLabel}
                            value={item.mainVal}
                          />
                          <div style={{ marginTop: 12 }}>
                            <Flex
                              justify="space-between"
                              style={{
                                fontSize: 12,
                                color: '#64748b',
                                marginBottom: 4,
                              }}
                            >
                              <span>{item.rateLabel}</span>
                              <span>{item.rate}%</span>
                            </Flex>
                            <Progress
                              percent={item.rate}
                              showInfo={false}
                              size="small"
                              strokeColor={item.color}
                              railColor="#f1f5f9"
                            />
                            <Flex
                              justify="flex-end"
                              style={{ marginTop: 10, fontSize: 12 }}
                            >
                              <Text type="secondary">进入作业台</Text>
                            </Flex>
                          </div>
                        </ProCard>
                      </Col>
                    ))}
                  </Row>

                  <Row gutter={[16, 16]} align="stretch">
                    <Col xs={24} xl={14} className={styles.stretchCol}>
                      <Card
                        variant="outlined"
                        className={styles.stretchCard}
                        title="四大业务产能与供应商贡献总览"
                        extra={
                          <Button
                            type="link"
                            size="small"
                            onClick={() => history.push('/suppliers')}
                          >
                            管理全部供应商
                          </Button>
                        }
                      >
                        <Table<AdminBizSupplierSummary>
                          rowKey="bizLine"
                          size="middle"
                          pagination={false}
                          loading={supplierOverviewLoading}
                          dataSource={supplierOverview?.byBiz || []}
                          columns={[
                            {
                              title: '业务项目',
                              dataIndex: 'projectLabel',
                              render: (v: string, r) => {
                                const brandMap: Record<string, BrandKey> = {
                                  quark_account: 'quark',
                                  meituan_novel: 'meituan',
                                  jd_graphic: 'jd',
                                  jd_video: 'jd',
                                };
                                return (
                                  <Space size={8}>
                                    <BrandLogo
                                      brand={brandMap[r.bizLine] || 'quark'}
                                      size={16}
                                    />
                                    <Tag style={{ margin: 0 }}>
                                      {r.deptLabel}
                                    </Tag>
                                    <Text strong>{v}</Text>
                                  </Space>
                                );
                              },
                            },
                            {
                              title: '合作机构',
                              dataIndex: 'activeOrgCount',
                              align: 'right',
                              render: (v: number, r) =>
                                `${v} / ${r.orgCount} 家`,
                            },
                            {
                              title: '累计提报',
                              dataIndex: 'totalSubmitted',
                              align: 'right',
                              render: (v: number, r) =>
                                `${v.toLocaleString()} ${r.unitLabel}`,
                            },
                            {
                              title: '审核通过',
                              dataIndex: 'totalApproved',
                              align: 'right',
                              render: (v: number) => (
                                <b style={{ color: '#16a34a' }}>
                                  {v.toLocaleString()}
                                </b>
                              ),
                            },
                            {
                              title: '通过转化率',
                              width: 140,
                              render: (_, r) => {
                                const pct =
                                  r.totalSubmitted > 0
                                    ? Math.round(
                                        (r.totalApproved / r.totalSubmitted) *
                                          1000,
                                      ) / 10
                                    : 0;
                                return (
                                  <Progress
                                    percent={pct}
                                    size="small"
                                    railColor="#f1f5f9"
                                  />
                                );
                              },
                            },
                            {
                              title: '操作',
                              width: 72,
                              align: 'center',
                              render: (_, r) => (
                                <Button
                                  type="link"
                                  size="small"
                                  onClick={() =>
                                    history.push(
                                      `/suppliers/orgs?biz=${r.bizLine}`,
                                    )
                                  }
                                >
                                  查看
                                </Button>
                              ),
                            },
                          ]}
                        />
                      </Card>
                    </Col>

                    <Col xs={24} xl={10} className={styles.stretchCol}>
                      <Card
                        variant="outlined"
                        className={styles.stretchCard}
                        title="全平台最新操作审计动态"
                        loading={recentLogsLoading}
                        extra={
                          <Button
                            type="link"
                            size="small"
                            onClick={() => history.push('/admin/logs')}
                          >
                            完整审计日志
                          </Button>
                        }
                      >
                        {!recentLogsPage?.items?.length ? (
                          <Empty
                            image={Empty.PRESENTED_IMAGE_SIMPLE}
                            description="暂无近期操作日志"
                          />
                        ) : (
                          <div>
                            {recentLogsPage.items.map((lg) => (
                              <div key={lg.id} className={styles.logRow}>
                                <div style={{ minWidth: 0, flex: 1 }}>
                                  <Space size={6} wrap>
                                    <Tag color="blue" style={{ margin: 0 }}>
                                      {lg.projectLabel}
                                    </Tag>
                                    <Text strong style={{ fontSize: 13 }}>
                                      {lg.actorName}
                                    </Text>
                                    <Tag style={{ margin: 0 }}>
                                      {lg.actionLabel}
                                    </Tag>
                                  </Space>
                                  <div
                                    style={{
                                      fontSize: 12.5,
                                      color: '#475569',
                                      marginTop: 3,
                                      overflow: 'hidden',
                                      textOverflow: 'ellipsis',
                                      whiteSpace: 'nowrap',
                                    }}
                                  >
                                    {lg.targetTitle}
                                    {lg.orgName ? ` · ${lg.orgName}` : ''}
                                  </div>
                                </div>
                                <Text
                                  type="secondary"
                                  style={{ fontSize: 11.5, flexShrink: 0 }}
                                >
                                  {dayjs
                                    .unix(lg.createdAt)
                                    .format('MM-DD HH:mm')}
                                </Text>
                              </div>
                            ))}
                          </div>
                        )}
                      </Card>
                    </Col>
                  </Row>
                </>
              )}
            </>
          )}
        </Flex>
      </PageContainer>
    );
  }

  // ==================== 视图 B：大厂业务部 / 外部供应商（紧凑单行顶栏 + 专属数据看板） ====================
  const isSupplier = access.isSupplier;
  const currentUserExt = currentUser as
    | (typeof currentUser & { allowedProjects?: string[] })
    | undefined;
  const resolvedBizKey: string =
    activeBizBoard ||
    (Array.isArray(currentUserExt?.allowedProjects) &&
    currentUserExt.allowedProjects[0]
      ? currentUserExt.allowedProjects[0]
      : currentUser?.bizLine || '');
  const deptBrand: BrandKey =
    currentUser?.deptCode === 'ali' ||
    resolvedBizKey === 'quark_account' ||
    resolvedBizKey === 'quark_supplier'
      ? currentUser?.deptCode === 'ali'
        ? 'ali'
        : 'quark'
      : currentUser?.deptCode === 'jd' ||
          resolvedBizKey === 'jd_graphic' ||
          resolvedBizKey === 'jd_video'
        ? 'jd'
        : 'meituan';
  const deptName =
    deptBrand === 'ali' || deptBrand === 'quark'
      ? '阿里业务部'
      : deptBrand === 'jd'
        ? '京东业务部'
        : '美团业务部';

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      <Flex vertical gap={16}>
        <div className={styles.topStatusBar}>
          <Flex justify="space-between" align="center" wrap gap={12}>
            {!currentUser?.name ? (
              <Skeleton.Input active size="small" style={{ width: 280 }} />
            ) : (
              <Space size={10} wrap>
                <BrandLogo brand={deptBrand} size={24} />
                <Text strong style={{ fontSize: 15 }}>
                  {getGreeting()}，{currentUser.name}
                </Text>
                <Tag
                  color={isSupplier ? 'orange' : 'blue'}
                  style={{ margin: 0 }}
                >
                  {isSupplier
                    ? access.role === 'biz_lead'
                      ? '机构管理员'
                      : access.role === 'biz_auditor'
                        ? '审核'
                        : '提报人'
                    : access.role === 'biz_lead'
                      ? '业务主管'
                      : access.role === 'biz_auditor'
                        ? '审核运营'
                        : '上传运营'}
                </Tag>
                {isSupplier && currentUser.orgName ? (
                  <Tag color="gold" style={{ margin: 0 }}>
                    {currentUser.orgName}
                  </Tag>
                ) : (
                  <Text type="secondary" style={{ fontSize: 12.5 }}>
                    {deptName} · {currentUser.title || '业务数据看板'}
                  </Text>
                )}
              </Space>
            )}

            {visibleBizBoards.length > 1 && (
              <Flex align="center" gap={10} style={{ flexShrink: 0 }}>
                <QuarkPillTrack<BizBoardKey>
                  nowrap
                  value={activeBizBoard}
                  showCounts={false}
                  items={visibleBizBoards.map((b) => ({
                    key: b.key,
                    label: b.label,
                    icon: <BrandLogo brand={b.brand} size={14} />,
                  }))}
                  onChange={setSelectedBizBoard}
                />
              </Flex>
            )}
          </Flex>
        </div>

        {visibleBizBoards.length === 0 ? (
          <Card variant="outlined" style={{ borderRadius: 12 }}>
            <Empty description="当前账号暂未分配可查看的业务数据看板" />
          </Card>
        ) : activeBizBoard === 'quark_account' ? (
          <QuarkDashboardPage embedded />
        ) : (
          <BizDashboardView
            key={activeBizBoard}
            bizLine={activeBizBoard}
            embedded
          />
        )}
      </Flex>
    </PageContainer>
  );
};

export default Workplace;
