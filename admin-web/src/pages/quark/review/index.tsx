import { CheckCircleOutlined, SearchOutlined } from '@ant-design/icons';
import { PageContainer } from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history, useSearchParams } from '@umijs/max';
import {
  Alert,
  App,
  Button,
  Card,
  Col,
  Empty,
  Flex,
  Input,
  Modal,
  Row,
  Select,
  Space,
  Spin,
  Switch,
  Tag,
  Typography,
  theme,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { PlatformLogo } from '@/components';
import { quarkApi } from '@/services/manage/quark';
import type { QuarkAccount } from '@/services/manage/types';

const { Text } = Typography;

const REJECTION_OPTIONS = [
  '粉丝数不符合要求',
  '作品数不符合要求',
  '主页链接无法访问',
  '主页信息与提报不符',
  '账号内容不符合要求',
  '账号已注销或异常',
  '账号内容重复',
  '账号资料不完整',
];

const QuarkReviewWorkbenchPage: React.FC = () => {
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [searchParams] = useSearchParams();

  const initialOrgId = useMemo(() => {
    const raw = Number(searchParams.get('orgId') || 0);
    return Number.isFinite(raw) && raw > 0 ? raw : 0;
  }, [searchParams]);

  // 单行内联表单筛选状态
  const [orgId, setOrgId] = useState<number>(initialOrgId);
  const [groupId, setGroupId] = useState<number>(0);
  const [actorId, setActorId] = useState<number>(0);
  const [platform, setPlatform] = useState<string>('');
  const [selectedDate, setSelectedDate] = useState<string>('');
  const [keywordInput, setKeywordInput] = useState<string>('');
  const [keyword, setKeyword] = useState<string>('');

  // 审核交互状态（固定处理队首账号，审毕自动推进下一条）
  const [saving, setSaving] = useState(false);
  const [lastResult, setLastResult] = useState('');

  useEffect(() => {
    if (initialOrgId > 0) {
      setOrgId(initialOrgId);
      setGroupId(0);
      setActorId(0);
    }
  }, [initialOrgId]);

  // 抽查模式状态：默认关闭（逐条审核），开启后展开抽查进度与批量放行/驳回动作
  const [samplingEnabled, setSamplingEnabled] = useState(false);
  const [samplingOffset, setSamplingOffset] = useState(0);
  const [samplingStats, setSamplingStats] = useState({
    reviewed: 0,
    approved: 0,
    rejected: 0,
  });

  useEffect(() => {
    setSamplingOffset(0);
  }, [orgId, groupId, actorId, platform, selectedDate, keyword]);

  // 单条居中驳回原因弹窗状态
  const [rejectModalOpen, setRejectModalOpen] = useState(false);
  const [rejectReasons, setRejectReasons] = useState<string[]>([]);
  const [rejectCustom, setRejectCustom] = useState('');

  // 两步式批量通过 / 批量驳回弹窗（仅抽查模式可用）
  const [batchModal, setBatchModal] = useState<{
    decision: 'APPROVED' | 'REJECTED';
    ids: number[];
    batchCount: number;
    scopeTotal: number;
  } | null>(null);
  const [batchReasons, setBatchReasons] = useState<string[]>([]);
  const [batchCustom, setBatchCustom] = useState('');
  const [batchBusy, setBatchBusy] = useState(false);

  const { data: orgs = [] } = useQuery({
    queryKey: ['quark-orgs'],
    queryFn: () => quarkApi.listQuarkOrgs(),
  });

  const { data: groups = [] } = useQuery({
    queryKey: ['quark-groups'],
    queryFn: () => quarkApi.listQuarkGroups(),
  });

  const { data: rules } = useQuery({
    queryKey: ['quark-settings'],
    queryFn: () => quarkApi.getQuarkSettings(),
  });

  const { data: filterStats } = useQuery({
    queryKey: ['quark-review-filters', orgId, groupId],
    queryFn: () => quarkApi.getQuarkReviewFilters(orgId, groupId),
  });

  const {
    data: pendingData,
    isLoading,
    isError: queueError,
    error: queueErrObj,
    refetch: refetchQueue,
  } = useQuery({
    queryKey: [
      'quark-review-queue',
      orgId,
      groupId,
      actorId,
      platform,
      selectedDate,
      keyword,
    ],
    queryFn: () =>
      quarkApi.listQuarkAccounts({
        reviewFilter: 'pending',
        orgId: orgId > 0 ? orgId : undefined,
        groupId: groupId > 0 ? groupId : undefined,
        actorId: actorId !== 0 ? actorId : undefined,
        platform: platform || undefined,
        keyword: keyword.trim() || undefined,
        startDate: selectedDate || undefined,
        endDate: selectedDate || undefined,
        limit: 120,
      }),
  });

  const queue: QuarkAccount[] = pendingData?.items || [];
  const totalPending = pendingData?.total ?? queue.length;

  const current: QuarkAccount | undefined =
    queue.length > 0
      ? queue[samplingEnabled ? samplingOffset % queue.length : 0]
      : undefined;

  const followerThreshold = useMemo(() => {
    if (!current || !rules) return 0;
    if (current.platform === '抖音') return rules.minFollowersDouyin || 0;
    if (current.platform === '小红书')
      return rules.minFollowersXiaohongshu || 0;
    if (current.platform === 'B站' || current.platform === '哔哩哔哩')
      return rules.minFollowersBilibili || 0;
    return 0;
  }, [current, rules]);

  const meetsFollowers = useMemo(() => {
    if (!followerThreshold) return true;
    return Number(current?.followers || 0) >= followerThreshold;
  }, [current, followerThreshold]);

  const followerPercent = useMemo(() => {
    if (!followerThreshold) return current?.followers !== undefined ? 100 : 0;
    return Math.min(
      100,
      Math.max(
        0,
        Math.round((Number(current?.followers || 0) / followerThreshold) * 100),
      ),
    );
  }, [current, followerThreshold]);

  const meetsWorks = useMemo(() => {
    const minW = rules?.minWorks || 0;
    if (!minW) return true;
    if (!current?.works?.trim()) return false;
    return Number(current.works) >= minW;
  }, [current, rules]);

  const worksPercent = useMemo(() => {
    const minW = rules?.minWorks || 0;
    if (!minW) return current?.works?.trim() ? 100 : 0;
    return Math.min(
      100,
      Math.max(0, Math.round((Number(current?.works || 0) / minW) * 100)),
    );
  }, [current, rules]);

  const meetsAllRules = meetsFollowers && meetsWorks;

  const composedRejectNote = useMemo(
    () => [...rejectReasons, rejectCustom.trim()].filter(Boolean).join('；'),
    [rejectReasons, rejectCustom],
  );

  const composedBatchNote = useMemo(
    () => [...batchReasons, batchCustom.trim()].filter(Boolean).join('；'),
    [batchReasons, batchCustom],
  );

  const refreshQueue = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['quark-review-queue'] }),
      queryClient.invalidateQueries({ queryKey: ['quark-review-filters'] }),
      queryClient.invalidateQueries({ queryKey: ['quark-accounts-list'] }),
      queryClient.invalidateQueries({ queryKey: ['quark-accounts-summary'] }),
      queryClient.invalidateQueries({
        queryKey: ['quark-accounts-global-summary'],
      }),
      queryClient.invalidateQueries({ queryKey: ['quark-hub-review-logs'] }),
      queryClient.invalidateQueries({ queryKey: ['quarkDashboardAnalytics'] }),
      queryClient.invalidateQueries({ queryKey: ['quarkSummary'] }),
    ]);
  };

  const resetFilters = () => {
    setOrgId(0);
    setGroupId(0);
    setActorId(0);
    setPlatform('');
    setSelectedDate('');
    setKeywordInput('');
    setKeyword('');
  };

  const openRejectModal = () => {
    if (!current || saving) return;
    setRejectReasons([]);
    setRejectCustom('');
    setRejectModalOpen(true);
  };

  const toggleReason = (reason: string) => {
    setRejectReasons((prev) =>
      prev.includes(reason)
        ? prev.filter((item) => item !== reason)
        : [...prev, reason],
    );
  };

  const removeReviewedFromQueueCache = (reviewedId: number) => {
    queryClient.setQueryData<{ items: QuarkAccount[]; total: number }>(
      [
        'quark-review-queue',
        orgId,
        groupId,
        actorId,
        platform,
        selectedDate,
        keyword,
      ],
      (prev) => {
        if (!prev) return prev;
        const nextItems = prev.items.filter((it) => it.id !== reviewedId);
        return {
          items: nextItems,
          total: Math.max(0, (prev.total || nextItems.length) - 1),
        };
      },
    );
  };

  const handleApprove = async () => {
    if (!current || saving) return;
    const target = current;
    setSaving(true);
    try {
      await quarkApi.reviewSingleAccount(target.id, {
        decision: 'APPROVED',
        note: '终审通过',
      });
      if (samplingEnabled) {
        setSamplingStats((prev) => ({
          reviewed: prev.reviewed + 1,
          approved: prev.approved + 1,
          rejected: prev.rejected,
        }));
      }
      setLastResult(`刚处理：${target.nickname} · 已通过`);
      message.success(`「${target.nickname}」已终审通过，进入待交付队列`);
      removeReviewedFromQueueCache(target.id);
      void refreshQueue();
    } finally {
      setSaving(false);
    }
  };

  const handleConfirmReject = async () => {
    if (!current || saving) return;
    if (!composedRejectNote) {
      message.warning('请先点选至少一项快捷驳回原因或填写补充驳回说明');
      return;
    }
    const target = current;
    setSaving(true);
    try {
      await quarkApi.reviewSingleAccount(target.id, {
        decision: 'REJECTED',
        note: composedRejectNote,
      });
      if (samplingEnabled) {
        setSamplingStats((prev) => ({
          reviewed: prev.reviewed + 1,
          approved: prev.approved,
          rejected: prev.rejected + 1,
        }));
      }
      setLastResult(`刚处理：${target.nickname} · 已驳回`);
      setRejectModalOpen(false);
      setRejectReasons([]);
      setRejectCustom('');
      message.success(`「${target.nickname}」已驳回并释放查重键`);
      removeReviewedFromQueueCache(target.id);
      void refreshQueue();
    } finally {
      setSaving(false);
    }
  };

  // 安全键盘快捷键：Ctrl/Cmd+Enter 快速通过，R 弹出居中驳回窗
  const keyHandlerRef = useRef<(e: KeyboardEvent) => void>(() => {});
  keyHandlerRef.current = (e: KeyboardEvent) => {
    if (rejectModalOpen || batchModal || saving || !current) return;
    const tag = (document.activeElement?.tagName || '').toUpperCase();
    if (tag === 'INPUT' || tag === 'TEXTAREA') return;
    if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
      e.preventDefault();
      void handleApprove();
    } else if (
      !e.metaKey &&
      !e.ctrlKey &&
      !e.altKey &&
      e.key.toLowerCase() === 'r'
    ) {
      e.preventDefault();
      openRejectModal();
    }
  };
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => keyHandlerRef.current(e);
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const openBatchPreview = async (decision: 'APPROVED' | 'REJECTED') => {
    setBatchBusy(true);
    try {
      const preview = await quarkApi.previewBatchReview({
        orgId: orgId > 0 ? orgId : undefined,
        groupId: groupId > 0 ? groupId : undefined,
        actorId: actorId !== 0 ? actorId : undefined,
        platform: platform || undefined,
        keyword: keyword.trim() || undefined,
        startDate: selectedDate || undefined,
        endDate: selectedDate || undefined,
      });
      if (!preview.batchCount) {
        message.info('当前筛选范围内暂无待终审账号');
        return;
      }
      setBatchReasons([]);
      setBatchCustom('');
      setBatchModal({
        decision,
        ids: preview.ids,
        batchCount: preview.batchCount,
        scopeTotal: preview.scopeTotal,
      });
    } finally {
      setBatchBusy(false);
    }
  };

  const copyText = async (val: string, tip: string) => {
    if (!val) return;
    await navigator.clipboard.writeText(val);
    message.success(`${tip}已复制`);
  };

  const toggleSamplingMode = (checked: boolean) => {
    setSamplingEnabled(checked);
    setSamplingOffset(0);
    if (checked) {
      setSamplingStats({
        reviewed: 0,
        approved: 0,
        rejected: 0,
      });
    }
  };

  const hasFilters = Boolean(
    orgId || groupId || actorId || platform || selectedDate || keyword,
  );
  const samplingDone = samplingStats.approved + samplingStats.rejected;
  const samplingPassRate =
    samplingDone > 0
      ? Math.round((samplingStats.approved / samplingDone) * 100)
      : 0;

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      <Flex vertical gap={16}>
        {/* 1. 精简全宽单行筛选与抽查控制栏 */}
        <Card
          size="small"
          variant="outlined"
          style={{ borderRadius: 12 }}
          styles={{ body: { padding: '12px 18px' } }}
        >
          <Flex justify="space-between" align="center" wrap gap={8}>
            <Space wrap size={6}>
              <Select
                style={{ width: 132 }}
                value={orgId}
                onChange={(v) => {
                  setOrgId(v);
                  setGroupId(0);
                  setActorId(0);
                }}
                options={[
                  { label: '全部合作机构', value: 0 },
                  ...orgs.map((o) => ({ label: o.name, value: o.id })),
                ]}
              />

              <Select
                style={{ width: 108 }}
                value={groupId}
                onChange={(v) => {
                  setGroupId(v);
                  setActorId(0);
                }}
                options={[
                  { label: '全部小组', value: 0 },
                  ...groups
                    .filter((g) => !orgId || g.orgId === orgId)
                    .map((g) => ({ label: g.name, value: g.id })),
                ]}
              />

              <Select
                style={{ width: 132 }}
                value={actorId}
                onChange={(v) => {
                  setActorId(v);
                }}
                options={[
                  { label: '全部提报人', value: 0 },
                  ...(filterStats?.users || [])
                    .filter((u, idx, arr) => {
                      const val = u.id === 0 ? -1 : u.id;
                      return (
                        arr.findIndex(
                          (x) => (x.id === 0 ? -1 : x.id) === val,
                        ) === idx
                      );
                    })
                    .map((u) => ({
                      label: `${u.name} (${u.count})`,
                      value: u.id === 0 ? -1 : u.id,
                    })),
                ]}
              />

              <Select
                style={{ width: 98 }}
                value={platform}
                onChange={(v) => {
                  setPlatform(v);
                }}
                options={[
                  { label: '全部平台', value: '' },
                  { label: '抖音', value: '抖音' },
                  { label: '小红书', value: '小红书' },
                  { label: 'B站', value: 'B站' },
                ]}
              />

              <Select
                style={{ width: 156 }}
                value={selectedDate}
                onChange={(v) => {
                  setSelectedDate(v);
                }}
                options={[
                  {
                    label: `全部日期 (${filterStats?.total ?? totalPending} 条)`,
                    value: '',
                  },
                  ...(filterStats?.dates || []).map((d) => ({
                    label: `${d.date}（${d.count} 条）`,
                    value: d.date,
                  })),
                ]}
              />

              <Input
                allowClear
                style={{ width: 158 }}
                prefix={
                  <SearchOutlined style={{ color: token.colorTextSecondary }} />
                }
                placeholder="搜昵称 / 账号 ID"
                value={keywordInput}
                onChange={(e) => {
                  const val = e.target.value;
                  setKeywordInput(val);
                  if (!val) {
                    setKeyword('');
                  }
                }}
                onPressEnter={() => {
                  setKeyword(keywordInput.trim());
                }}
              />

              {hasFilters && <Button onClick={resetFilters}>重置</Button>}
            </Space>

            <Space wrap size={10}>
              <Tag
                color="blue"
                style={{
                  margin: 0,
                  padding: '4px 12px',
                  borderRadius: 999,
                  fontSize: 13,
                }}
              >
                待审 <b>{totalPending}</b> 条
              </Tag>

              <Flex
                align="center"
                gap={8}
                style={{
                  padding: '4px 12px',
                  borderRadius: 999,
                  background: samplingEnabled
                    ? token.blue1
                    : token.colorFillQuaternary,
                  border: `1px solid ${samplingEnabled ? token.blue4 : token.colorBorderSecondary}`,
                }}
              >
                <Text
                  style={{
                    fontSize: 13,
                    fontWeight: samplingEnabled ? 600 : 500,
                    color: samplingEnabled
                      ? token.blue8
                      : token.colorTextSecondary,
                  }}
                >
                  抽查模式
                </Text>
                <Switch
                  size="small"
                  checked={samplingEnabled}
                  onChange={toggleSamplingMode}
                />
              </Flex>
            </Space>
          </Flex>

          {/* 开启抽查模式时展开抽查统计与批量放行/驳回动作 */}
          {samplingEnabled && (
            <Flex
              justify="space-between"
              align="center"
              wrap
              gap={12}
              style={{
                marginTop: 10,
                padding: '10px 14px',
                borderRadius: 10,
                background: token.blue1,
                border: `1px solid ${token.blue3}`,
              }}
            >
              <Space wrap size={12}>
                <Tag color="blue" style={{ margin: 0, fontWeight: 600 }}>
                  抽查中
                </Tag>
                <Text style={{ fontSize: 13, color: token.blue9 }}>
                  已抽检 <b>{samplingStats.reviewed}</b> 条（通过{' '}
                  <b>{samplingStats.approved}</b> · 驳回{' '}
                  <b>{samplingStats.rejected}</b>）· 抽检通过率{' '}
                  <b>{samplingPassRate}%</b> · 当前范围剩余{' '}
                  <b>{totalPending}</b> 条待审
                </Text>
              </Space>

              <Space wrap size={8}>
                <Button
                  size="small"
                  disabled={queue.length <= 1 || saving}
                  onClick={() =>
                    setSamplingOffset(
                      (prev) =>
                        prev + Math.max(1, Math.floor(queue.length / 7)),
                    )
                  }
                >
                  换一条抽检
                </Button>
                <Button
                  size="small"
                  onClick={() =>
                    setSamplingStats({
                      reviewed: 0,
                      approved: 0,
                      rejected: 0,
                    })
                  }
                >
                  清零抽检计数
                </Button>
                <Button
                  size="small"
                  danger
                  disabled={!queue.length || saving}
                  loading={batchBusy}
                  onClick={() => void openBatchPreview('REJECTED')}
                >
                  剩余全驳回 ({totalPending})
                </Button>
                <Button
                  size="small"
                  type="primary"
                  disabled={!queue.length || saving}
                  loading={batchBusy}
                  onClick={() => void openBatchPreview('APPROVED')}
                >
                  剩余全通过 ({totalPending})
                </Button>
              </Space>
            </Flex>
          )}
        </Card>

        {/* 2. 紧凑丰满的一体化终审主卡片（无内部断层留白，右侧配齐来源溯源卡与右下角审核按钮） */}
        {queueError ? (
          <Card variant="outlined" style={{ borderRadius: 16 }}>
            <Alert
              type="error"
              showIcon
              title="待终审队列加载失败"
              description={
                queueErrObj instanceof Error
                  ? queueErrObj.message
                  : '请检查网络或重新登录后重试'
              }
              action={
                <Button size="small" onClick={() => void refetchQueue()}>
                  重试
                </Button>
              }
            />
          </Card>
        ) : isLoading ? (
          <Card
            variant="outlined"
            style={{ borderRadius: 16, padding: '80px 0', textAlign: 'center' }}
          >
            <Spin size="large" />
          </Card>
        ) : !current ? (
          <Card variant="outlined" style={{ borderRadius: 16 }}>
            <Empty
              style={{ padding: '64px 0' }}
              description="当前筛选范围内待终审账号已全部审毕！可前往「账号提报」点击「交付导出」导出客户交付包。"
            >
              <Space>
                {hasFilters && (
                  <Button onClick={resetFilters}>查看全部待审账号</Button>
                )}
                <Button
                  type="primary"
                  onClick={() =>
                    history.push('/quark/accounts?track=ready')
                  }
                >
                  前往账号提报（交付导出）
                </Button>
              </Space>
            </Empty>
          </Card>
        ) : (
          <Card
            variant="outlined"
            style={{
              borderRadius: 16,
              borderColor: token.colorBorderSecondary,
              boxShadow: token.boxShadowTertiary,
            }}
            styles={{
              body: {
                padding: '24px 28px',
                display: 'flex',
                flexDirection: 'column',
                gap: 18,
              },
            }}
          >
            {/* 头部：左侧达人档案 + 右侧来源溯源双格卡 */}
            <Flex
              justify="space-between"
              align="center"
              wrap
              gap={16}
              style={{
                paddingBottom: 18,
                borderBottom: `1px solid ${token.colorSplit}`,
              }}
            >
              <Flex align="center" gap={16} style={{ minWidth: 0, flex: 1 }}>
                <PlatformLogo platform={current.platform} size={56} />

                <div style={{ minWidth: 0 }}>
                  <Space size={10} wrap align="center">
                    <span
                      style={{
                        fontSize: 26,
                        fontWeight: 700,
                        color: token.colorText,
                        lineHeight: 1.2,
                        letterSpacing: '-0.01em',
                      }}
                    >
                      {current.nickname}
                    </span>
                    <Tag
                      style={{
                        borderRadius: 999,
                        margin: 0,
                        paddingInline: 10,
                        fontSize: 13,
                        fontWeight: 500,
                      }}
                    >
                      {current.platform}
                      {current.category ? ` · ${current.category}` : ''}
                    </Tag>
                    <Tag
                      color={meetsAllRules ? 'success' : 'error'}
                      style={{
                        borderRadius: 999,
                        fontWeight: 600,
                        margin: 0,
                        paddingInline: 10,
                        fontSize: 13,
                      }}
                    >
                      {meetsAllRules ? '系统准入初检达标' : '低于系统准入阈值'}
                    </Tag>
                  </Space>

                  <div
                    style={{
                      marginTop: 7,
                      fontSize: 13.5,
                      color: token.colorTextSecondary,
                    }}
                  >
                    记录编号：
                    <Text
                      strong
                      style={{ color: token.colorText, fontSize: 13.5 }}
                    >
                      #{current.id}
                    </Text>{' '}
                    · 当前状态：待内部终审
                  </div>
                </div>
              </Flex>

              {/* 右侧：归属机构与提报溯源双格卡片（填补原翻页区空白并平衡视觉重心） */}
              <Flex
                wrap="nowrap"
                style={{
                  borderRadius: 12,
                  background: token.colorFillQuaternary,
                  border: `1px solid ${token.colorBorderSecondary}`,
                  overflow: 'hidden',
                  flexShrink: 0,
                }}
              >
                <div
                  style={{
                    padding: '10px 18px',
                    borderRight: `1px solid ${token.colorBorderSecondary}`,
                  }}
                >
                  <div
                    style={{ fontSize: 12, color: token.colorTextSecondary }}
                  >
                    归属合作机构 / 小组
                  </div>
                  <div
                    style={{
                      marginTop: 2,
                      fontSize: 15,
                      fontWeight: 600,
                      color: token.colorText,
                    }}
                  >
                    {current.orgName || '自营'}
                    {current.groupName ? ` · ${current.groupName}` : ''}
                  </div>
                </div>
                <div style={{ padding: '10px 18px' }}>
                  <div
                    style={{ fontSize: 12, color: token.colorTextSecondary }}
                  >
                    提报人 / 提报时间
                  </div>
                  <div
                    style={{
                      marginTop: 2,
                      fontSize: 14.5,
                      fontWeight: 600,
                      color: token.colorText,
                      fontVariantNumeric: 'tabular-nums',
                    }}
                  >
                    {current.reporter || current.creatorName || '-'} ·{' '}
                    {dayjs(current.importedAt || current.createdAt).format(
                      'YYYY-MM-DD HH:mm',
                    )}
                  </div>
                </div>
              </Flex>
            </Flex>

            {/* 账号主页核验地址横幅卡 */}
            <div
              style={{
                padding: '18px 22px',
                borderRadius: 12,
                background: `linear-gradient(135deg, ${token.colorFillQuaternary} 0%, ${token.blue1} 100%)`,
                border: `1px solid ${token.blue3}`,
                borderLeft: `4px solid ${token.blue8}`,
              }}
            >
              <Flex justify="space-between" align="center" wrap gap={16}>
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div
                    style={{
                      fontSize: 13,
                      color: token.blue8,
                      fontWeight: 600,
                    }}
                  >
                    账号主页核验地址
                  </div>
                  <div
                    style={{
                      fontSize: 16.5,
                      fontWeight: 600,
                      color: token.colorText,
                      wordBreak: 'break-all',
                      marginTop: 5,
                      lineHeight: 1.45,
                    }}
                  >
                    {current.homepage || '未提供有效主页链接'}
                  </div>
                </div>
                {current.homepage?.startsWith('http') && (
                  <Space size={10}>
                    <Button
                      style={{ height: 40, borderRadius: 9, fontSize: 14 }}
                      onClick={() =>
                        void copyText(current.homepage, '主页链接')
                      }
                    >
                      复制链接
                    </Button>
                    <Button
                      type="primary"
                      href={current.homepage}
                      target="_blank"
                      style={{
                        height: 40,
                        borderRadius: 9,
                        fontSize: 14,
                        fontWeight: 600,
                      }}
                    >
                      新窗口打开主页核验
                    </Button>
                  </Space>
                )}
              </Flex>
            </div>

            {/* 三大核心准入 BI 指标卡 */}
            <Row gutter={[16, 16]}>
              <Col xs={24} md={8}>
                <Card
                  size="small"
                  variant="outlined"
                  style={{
                    height: '100%',
                    borderRadius: 14,
                    borderColor: token.colorBorderSecondary,
                    borderTop: `3px solid ${token.blue8}`,
                    boxShadow: token.boxShadowTertiary,
                  }}
                  styles={{
                    body: {
                      padding: '18px 20px',
                      height: '100%',
                      display: 'flex',
                      flexDirection: 'column',
                      justifyContent: 'space-between',
                      gap: 12,
                    },
                  }}
                >
                  <div>
                    <Flex
                      justify="space-between"
                      align="center"
                      style={{ marginBottom: 10 }}
                    >
                      <Text
                        style={{
                          fontSize: 14,
                          fontWeight: 600,
                          color: token.colorTextSecondary,
                        }}
                      >
                        平台账号 ID
                      </Text>
                      <Button
                        size="small"
                        type="primary"
                        ghost
                        style={{ borderRadius: 8, fontSize: 12.5 }}
                        onClick={() =>
                          void copyText(current.accountId, '账号 ID')
                        }
                      >
                        复制 ID
                      </Button>
                    </Flex>
                    <div
                      style={{
                        fontSize: 25,
                        fontWeight: 700,
                        color: token.colorText,
                        wordBreak: 'break-all',
                        lineHeight: 1.25,
                        fontVariantNumeric: 'tabular-nums',
                      }}
                    >
                      {current.accountId || '—'}
                    </div>
                  </div>

                  <div>
                    <div
                      style={{
                        height: 4,
                        borderRadius: 999,
                        background: token.blue8,
                        marginBottom: 10,
                      }}
                    />
                    <div
                      style={{
                        fontSize: 13,
                        fontWeight: 600,
                        color: token.green8,
                      }}
                    >
                      已通过系统全局查重校验
                    </div>
                  </div>
                </Card>
              </Col>

              <Col xs={24} md={8}>
                <Card
                  size="small"
                  variant="outlined"
                  style={{
                    height: '100%',
                    borderRadius: 14,
                    borderColor: token.colorBorderSecondary,
                    borderTop: `3px solid ${meetsFollowers ? token.green8 : token.red8}`,
                    boxShadow: token.boxShadowTertiary,
                  }}
                  styles={{
                    body: {
                      padding: '18px 20px',
                      height: '100%',
                      display: 'flex',
                      flexDirection: 'column',
                      justifyContent: 'space-between',
                      gap: 12,
                    },
                  }}
                >
                  <div>
                    <Flex
                      justify="space-between"
                      align="center"
                      style={{ marginBottom: 10 }}
                    >
                      <Text
                        style={{
                          fontSize: 14,
                          fontWeight: 600,
                          color: token.colorTextSecondary,
                        }}
                      >
                        粉丝总量
                      </Text>
                      <Tag
                        color={
                          followerThreshold <= 0
                            ? 'default'
                            : meetsFollowers
                              ? 'success'
                              : 'error'
                        }
                        style={{ margin: 0, borderRadius: 6, fontWeight: 600 }}
                      >
                        {followerThreshold <= 0
                          ? '不设门槛'
                          : meetsFollowers
                            ? '达标'
                            : '未达标'}
                      </Tag>
                    </Flex>
                    <div
                      style={{
                        fontSize: 32,
                        fontWeight: 700,
                        color: token.colorText,
                        fontVariantNumeric: 'tabular-nums',
                        lineHeight: 1.18,
                        letterSpacing: '-0.02em',
                      }}
                    >
                      {current.followers !== undefined
                        ? current.followers.toLocaleString()
                        : '未提供'}
                    </div>
                  </div>

                  <div>
                    <div
                      style={{
                        height: 4,
                        borderRadius: 999,
                        background: token.colorFillSecondary,
                        overflow: 'hidden',
                        marginBottom: 10,
                      }}
                    >
                      <div
                        style={{
                          height: '100%',
                          width: `${followerPercent > 0 ? Math.max(followerPercent, 4) : 0}%`,
                          borderRadius: 999,
                          background: meetsFollowers
                            ? token.green8
                            : token.red8,
                        }}
                      />
                    </div>
                    <div
                      style={{
                        fontSize: 13,
                        fontWeight: 600,
                        color: meetsFollowers ? token.green8 : token.red8,
                      }}
                    >
                      {followerThreshold > 0
                        ? meetsFollowers
                          ? `符合${current.platform}门槛 (≥ ${followerThreshold.toLocaleString()})`
                          : `低于${current.platform}门槛 (${followerThreshold.toLocaleString()})`
                        : '当前平台不设粉丝门槛'}
                    </div>
                  </div>
                </Card>
              </Col>

              <Col xs={24} md={8}>
                <Card
                  size="small"
                  variant="outlined"
                  style={{
                    height: '100%',
                    borderRadius: 14,
                    borderColor: token.colorBorderSecondary,
                    borderTop: `3px solid ${meetsWorks ? token.green8 : token.red8}`,
                    boxShadow: token.boxShadowTertiary,
                  }}
                  styles={{
                    body: {
                      padding: '18px 20px',
                      height: '100%',
                      display: 'flex',
                      flexDirection: 'column',
                      justifyContent: 'space-between',
                      gap: 12,
                    },
                  }}
                >
                  <div>
                    <Flex
                      justify="space-between"
                      align="center"
                      style={{ marginBottom: 10 }}
                    >
                      <Text
                        style={{
                          fontSize: 14,
                          fontWeight: 600,
                          color: token.colorTextSecondary,
                        }}
                      >
                        有效作品数
                      </Text>
                      <Tag
                        color={
                          (rules?.minWorks || 0) <= 0
                            ? 'default'
                            : meetsWorks
                              ? 'success'
                              : 'error'
                        }
                        style={{ margin: 0, borderRadius: 6, fontWeight: 600 }}
                      >
                        {(rules?.minWorks || 0) <= 0
                          ? '不设下限'
                          : meetsWorks
                            ? '达标'
                            : '未达标'}
                      </Tag>
                    </Flex>
                    <div
                      style={{
                        fontSize: 32,
                        fontWeight: 700,
                        color: token.colorText,
                        fontVariantNumeric: 'tabular-nums',
                        lineHeight: 1.18,
                        letterSpacing: '-0.02em',
                      }}
                    >
                      {current.works?.trim() || '未提供'}
                    </div>
                  </div>

                  <div>
                    <div
                      style={{
                        height: 4,
                        borderRadius: 999,
                        background: token.colorFillSecondary,
                        overflow: 'hidden',
                        marginBottom: 10,
                      }}
                    >
                      <div
                        style={{
                          height: '100%',
                          width: `${worksPercent > 0 ? Math.max(worksPercent, 4) : 0}%`,
                          borderRadius: 999,
                          background: meetsWorks ? token.green8 : token.red8,
                        }}
                      />
                    </div>
                    <div
                      style={{
                        fontSize: 13,
                        fontWeight: 600,
                        color: meetsWorks ? token.green8 : token.red8,
                      }}
                    >
                      {(rules?.minWorks || 0) > 0
                        ? meetsWorks
                          ? `符合作品下限 (≥ ${rules?.minWorks} 个)`
                          : `低于作品下限 (${rules?.minWorks} 个)`
                        : '当前不设作品下限'}
                    </div>
                  </div>
                </Card>
              </Col>
            </Row>

            {/* 两张高可读性归档说明卡 */}
            <Row gutter={[16, 12]}>
              <Col xs={24} sm={12}>
                <div
                  style={{
                    padding: '15px 20px',
                    borderRadius: 12,
                    background: token.colorFillQuaternary,
                    border: `1px solid ${token.colorBorderSecondary}`,
                  }}
                >
                  <Text
                    type="secondary"
                    style={{ fontSize: 13, fontWeight: 500 }}
                  >
                    达人内容垂类 / 唯一键标识
                  </Text>
                  <div
                    style={{
                      marginTop: 6,
                      fontSize: 15,
                      fontWeight: 600,
                      color: token.colorText,
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                    }}
                  >
                    {current.category || '未填写垂类'} ·{' '}
                    {current.urlKey || '标准账号校验'}
                  </div>
                </div>
              </Col>
              <Col xs={24} sm={12}>
                <div
                  style={{
                    padding: '15px 20px',
                    borderRadius: 12,
                    background: token.colorFillQuaternary,
                    border: `1px solid ${token.colorBorderSecondary}`,
                  }}
                >
                  <Text
                    type="secondary"
                    style={{ fontSize: 13, fontWeight: 500 }}
                  >
                    流转阶段说明 / 备注
                  </Text>
                  <div
                    style={{
                      marginTop: 6,
                      fontSize: 15,
                      fontWeight: 600,
                      color: token.colorText,
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                    }}
                  >
                    {current.reason || '终审通过后将进入客户待交付导出池'}
                  </div>
                </div>
              </Col>
            </Row>

            {/* 底栏：左下快捷键与状态回显 + 右下角审核决断按钮 */}
            <Flex
              justify="space-between"
              align="center"
              wrap
              gap={16}
              style={{
                paddingTop: 18,
                borderTop: `1px solid ${token.colorSplit}`,
              }}
            >
              <Space size={12} wrap>
                <Text type="secondary" style={{ fontSize: 13 }}>
                  快捷键：Ctrl/⌘ + Enter 快速通过 · R 弹窗驳回
                </Text>
                {lastResult && (
                  <Tag
                    color="processing"
                    style={{ margin: 0, borderRadius: 999, fontSize: 12.5 }}
                  >
                    {lastResult}
                  </Tag>
                )}
              </Space>

              <Space size={12}>
                <Button
                  danger
                  loading={saving}
                  style={{
                    minWidth: 148,
                    height: 46,
                    fontWeight: 600,
                    borderRadius: 10,
                    fontSize: 15,
                  }}
                  onClick={openRejectModal}
                >
                  审核驳回
                </Button>
                <Button
                  variant="solid"
                  color="green"
                  loading={saving}
                  style={{
                    minWidth: 168,
                    height: 46,
                    fontWeight: 600,
                    borderRadius: 10,
                    fontSize: 15,
                  }}
                  onClick={() => void handleApprove()}
                >
                  审核通过
                </Button>
              </Space>
            </Flex>
          </Card>
        )}
      </Flex>

      {/* 单条审核驳回原因居中弹窗 */}
      <Modal
        centered
        destroyOnHidden
        width={560}
        title="选择审核驳回原因"
        open={rejectModalOpen}
        confirmLoading={saving}
        onCancel={() => {
          if (saving) return;
          setRejectModalOpen(false);
        }}
        okText="确认驳回"
        cancelText="取消"
        okButtonProps={{
          danger: true,
          style: {
            height: 38,
            paddingInline: 20,
            borderRadius: 9,
            fontWeight: 600,
          },
        }}
        cancelButtonProps={{
          style: {
            height: 38,
            paddingInline: 18,
            borderRadius: 9,
          },
        }}
        styles={{
          header: { marginBottom: 14 },
          body: { paddingTop: 4, paddingBottom: 6 },
          footer: {
            marginTop: 18,
            paddingTop: 14,
            borderTop: `1px solid ${token.colorSplit}`,
          },
        }}
        onOk={() => void handleConfirmReject()}
      >
        <Flex vertical gap={16}>
          {current && (
            <Flex
              justify="space-between"
              align="center"
              gap={12}
              style={{
                padding: '12px 14px',
                borderRadius: 10,
                background: token.colorFillQuaternary,
                border: `1px solid ${token.colorBorderSecondary}`,
              }}
            >
              <Flex align="center" gap={12} style={{ minWidth: 0, flex: 1 }}>
                <PlatformLogo platform={current.platform} size={36} />
                <div style={{ minWidth: 0 }}>
                  <Text
                    strong
                    ellipsis
                    style={{
                      display: 'block',
                      color: token.colorText,
                      fontSize: 14.5,
                    }}
                  >
                    {current.nickname}
                  </Text>
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    ID: {current.accountId || '—'}
                  </Text>
                </div>
              </Flex>
              <Tag style={{ margin: 0, borderRadius: 999, flexShrink: 0 }}>
                {current.platform}
                {current.category ? ` · ${current.category}` : ''}
              </Tag>
            </Flex>
          )}

          <div>
            <Flex
              justify="space-between"
              align="center"
              style={{ marginBottom: 10 }}
            >
              <Space size={8} align="center">
                <Text strong style={{ fontSize: 13.5, color: token.colorText }}>
                  快捷驳回原因（可多选）
                </Text>
                {rejectReasons.length > 0 && (
                  <Tag
                    color="error"
                    style={{
                      margin: 0,
                      borderRadius: 999,
                      fontSize: 11.5,
                      fontWeight: 600,
                    }}
                  >
                    已选 {rejectReasons.length} 项
                  </Tag>
                )}
              </Space>
              <Text type="secondary" style={{ fontSize: 12 }}>
                至少选择一项或填写补充说明
              </Text>
            </Flex>

            <div
              style={{
                display: 'grid',
                gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
                gap: 8,
              }}
            >
              {REJECTION_OPTIONS.map((reason) => {
                const active = rejectReasons.includes(reason);
                return (
                  <button
                    key={reason}
                    type="button"
                    aria-pressed={active}
                    onClick={() => toggleReason(reason)}
                    style={{
                      height: 40,
                      paddingInline: 14,
                      borderRadius: 9,
                      border: `1px solid ${active ? token.red7 : token.colorBorderSecondary}`,
                      backgroundColor: active
                        ? token.red1
                        : token.colorBgContainer,
                      color: active ? token.red8 : token.colorText,
                      fontWeight: active ? 600 : 500,
                      fontSize: 13,
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      gap: 8,
                      cursor: 'pointer',
                      textAlign: 'left',
                    }}
                  >
                    <span
                      style={{
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                    >
                      {reason}
                    </span>
                    {active && (
                      <CheckCircleOutlined
                        style={{
                          fontSize: 14,
                          color: token.red8,
                          flexShrink: 0,
                        }}
                      />
                    )}
                  </button>
                );
              })}
            </div>
          </div>

          <div>
            <Flex
              justify="space-between"
              align="center"
              style={{ marginBottom: 6 }}
            >
              <Text strong style={{ fontSize: 13.5, color: token.colorText }}>
                补充说明（选填）
              </Text>
              <Text
                type="secondary"
                style={{
                  fontSize: 12,
                  fontVariantNumeric: 'tabular-nums',
                }}
              >
                {rejectCustom.length} / 300
              </Text>
            </Flex>
            <Input.TextArea
              rows={3}
              placeholder="选填补充驳回说明，支持 Ctrl/⌘ + Enter 确认提交..."
              value={rejectCustom}
              onChange={(e) => setRejectCustom(e.target.value)}
              maxLength={300}
              style={{
                resize: 'none',
                borderRadius: 10,
                padding: '10px 12px',
              }}
              onKeyDown={(e) => {
                if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                  e.preventDefault();
                  void handleConfirmReject();
                }
              }}
            />
          </div>

          {composedRejectNote && (
            <div
              style={{
                padding: '9px 12px',
                borderRadius: 9,
                background: token.red1,
                border: `1px solid ${token.red3}`,
                fontSize: 12.5,
                color: token.red8,
                fontWeight: 500,
                lineHeight: 1.5,
              }}
            >
              将提交驳回原因：{composedRejectNote}
            </div>
          )}
        </Flex>
      </Modal>

      {/* 两步式批量通过 / 批量驳回居中弹窗（仅在抽查模式操作时触发） */}
      <Modal
        centered
        destroyOnHidden
        width={560}
        title={
          batchModal?.decision === 'APPROVED'
            ? `确认批量终审通过（共 ${batchModal.batchCount} 条）`
            : `确认批量终审驳回（共 ${batchModal?.batchCount ?? 0} 条）`
        }
        open={Boolean(batchModal)}
        confirmLoading={batchBusy}
        onCancel={() => setBatchModal(null)}
        okText={
          batchModal?.decision === 'APPROVED' ? '确认全部通过' : '确认全部驳回'
        }
        cancelText="取消"
        okButtonProps={{
          danger: batchModal?.decision === 'REJECTED',
          style: {
            height: 38,
            paddingInline: 20,
            borderRadius: 9,
            fontWeight: 600,
          },
        }}
        cancelButtonProps={{
          style: {
            height: 38,
            paddingInline: 18,
            borderRadius: 9,
          },
        }}
        styles={{
          header: { marginBottom: 14 },
          body: { paddingTop: 4, paddingBottom: 6 },
          footer: {
            marginTop: 18,
            paddingTop: 14,
            borderTop: `1px solid ${token.colorSplit}`,
          },
        }}
        onOk={async () => {
          if (!batchModal) return;
          if (batchModal.decision === 'REJECTED' && !composedBatchNote) {
            message.warning('请至少选择一项驳回原因或输入说明');
            return;
          }
          setBatchBusy(true);
          try {
            const res = await quarkApi.executeBatchReview({
              ids: batchModal.ids,
              expectedCount: batchModal.batchCount,
              decision: batchModal.decision,
              note:
                batchModal.decision === 'REJECTED'
                  ? composedBatchNote
                  : '抽查达标批量终审通过',
            });
            if (samplingEnabled) {
              setSamplingStats((prev) => ({
                reviewed: prev.reviewed + res.reviewed,
                approved:
                  prev.approved +
                  (batchModal.decision === 'APPROVED' ? res.reviewed : 0),
                rejected:
                  prev.rejected +
                  (batchModal.decision === 'REJECTED' ? res.reviewed : 0),
              }));
            }
            message.success(`已完成批量终审：共处理 ${res.reviewed} 条账号`);
            setBatchModal(null);
            setSamplingOffset(0);
            await refreshQueue();
          } finally {
            setBatchBusy(false);
          }
        }}
      >
        <div
          style={{
            marginBottom: 12,
            padding: '8px 12px',
            borderRadius: 8,
            background: token.colorFillQuaternary,
            border: `1px solid ${token.colorBorderSecondary}`,
            fontSize: 12.5,
            color: token.colorTextSecondary,
          }}
        >
          当前锁定范围：
          {orgId > 0
            ? `机构「${orgs.find((o) => o.id === orgId)?.name || orgId}」`
            : '全部机构'}
          {platform ? ` · ${platform}` : ''}
          {selectedDate ? ` · ${selectedDate}` : ''}
          {keyword ? ` · 关键词「${keyword}」` : ''}
          {(batchModal?.scopeTotal ?? 0) > (batchModal?.batchCount ?? 0) && (
            <span style={{ color: token.gold9, marginLeft: 6 }}>
              （筛选总计 {batchModal?.scopeTotal} 条，单批最多处理前{' '}
              {batchModal?.batchCount} 条，剩余请再次批量确认）
            </span>
          )}
        </div>
        {batchModal?.decision === 'APPROVED' ? (
          <p style={{ margin: 0, lineHeight: 1.7, color: token.colorText }}>
            系统已锁定当前筛选范围内的 <b>{batchModal.batchCount}</b>{' '}
            条待审账号（单批上限 2,000
            条，新提报账号不会混入）。确认后将全部标记为「内审通过」并进入客户交付待导出池。
          </p>
        ) : (
          <Flex vertical gap={14}>
            <Text type="secondary">
              将对当前锁定的 <b>{batchModal?.batchCount ?? 0}</b>{' '}
              条账号统一执行驳回，并自动释放其占用的未导出查重键：
            </Text>
            <div
              style={{
                display: 'grid',
                gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
                gap: 8,
              }}
            >
              {REJECTION_OPTIONS.map((r) => {
                const active = batchReasons.includes(r);
                return (
                  <button
                    key={r}
                    type="button"
                    aria-pressed={active}
                    onClick={() =>
                      setBatchReasons((prev) =>
                        prev.includes(r)
                          ? prev.filter((x) => x !== r)
                          : [...prev, r],
                      )
                    }
                    style={{
                      height: 38,
                      paddingInline: 12,
                      borderRadius: 9,
                      border: `1px solid ${active ? token.red7 : token.colorBorderSecondary}`,
                      backgroundColor: active
                        ? token.red1
                        : token.colorBgContainer,
                      color: active ? token.red8 : token.colorText,
                      fontWeight: active ? 600 : 500,
                      fontSize: 12.5,
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      gap: 8,
                      cursor: 'pointer',
                      textAlign: 'left',
                    }}
                  >
                    <span
                      style={{
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                    >
                      {r}
                    </span>
                    {active && (
                      <CheckCircleOutlined
                        style={{
                          fontSize: 13.5,
                          color: token.red8,
                          flexShrink: 0,
                        }}
                      />
                    )}
                  </button>
                );
              })}
            </div>
            <Space.Compact style={{ width: '100%' }}>
              <Space.Addon>补充说明</Space.Addon>
              <Input
                value={batchCustom}
                onChange={(e) => setBatchCustom(e.target.value)}
                placeholder="选填补充批量驳回说明..."
              />
            </Space.Compact>
          </Flex>
        )}
      </Modal>
    </PageContainer>
  );
};

export default QuarkReviewWorkbenchPage;
