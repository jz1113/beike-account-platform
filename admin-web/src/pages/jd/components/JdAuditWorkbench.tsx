import {
  FileImageOutlined,
  SearchOutlined,
  ThunderboltOutlined,
  VideoCameraOutlined,
} from '@ant-design/icons';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history, useAccess } from '@umijs/max';
import {
  Alert,
  App,
  Button,
  Card,
  Col,
  Descriptions,
  Empty,
  Flex,
  Image,
  Input,
  Modal,
  Popconfirm,
  Row,
  Segmented,
  Select,
  Space,
  Spin,
  Switch,
  Table,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useState } from 'react';
import { governanceApi } from '@/services/manage/governance';
import { jdApi } from '@/services/manage/jd';
import { buildAuthedDownloadUrl } from '@/services/manage/transport';
import type { JdBizType, JdContentItem } from '@/services/manage/types';
import { toSafeHttpUrl } from '@/utils/safeUrl';
import { countJdCopyWords } from '../graphic/jdGraphicSopRules';
import JdVideoPreviewRemuxDrawer from '../video/JdVideoPreviewRemuxDrawer';

const { Text } = Typography;

const GRAPHIC_CHANNELS = ['京东逛', '种草秀', '发现好货', '买家秀评测'];
const VIDEO_CHANNELS = ['京东短视频', '竖版带货流', '商详主图视频', '逛逛视频'];

const GRAPHIC_REJECT_REASONS = [
  '含广告法违禁极限词',
  '实拍图清晰度或构图不达标',
  '图文卖点与绑定SKU不符',
  '缺少真实使用场景描述',
  '含外链导流或违规敏感词',
  '图片张数未达到准入要求',
];

const VIDEO_REJECT_REASONS = [
  '前3秒完播钩子不足',
  '画面模糊或音画不同步',
  '口播含违禁词或虚假承诺',
  '商品核心卖点露出不足',
  '成片画幅比例与阵地不符',
  '成片时长未达到准入要求',
];

interface JdAuditWorkbenchProps {
  bizType: JdBizType;
}

const JdAuditWorkbench: React.FC<JdAuditWorkbenchProps> = ({ bizType }) => {
  const isVideo = bizType === 'video';
  const bizLine = isVideo ? 'jd_video' : 'jd_graphic';
  const backRoute = isVideo ? '/jd/video' : '/jd/graphic';
  const channelOptions = isVideo ? VIDEO_CHANNELS : GRAPHIC_CHANNELS;
  const quickReasons = isVideo ? VIDEO_REJECT_REASONS : GRAPHIC_REJECT_REASONS;

  const { message } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();

  // 顶栏内联筛选状态
  const [orgId, setOrgId] = useState<number>(0);
  const [channelFilter, setChannelFilter] = useState<string>('');
  const [keywordInput, setKeywordInput] = useState<string>('');
  const [keyword, setKeyword] = useState<string>('');

  // 审阅游标与会话统计
  const [cursor, setCursor] = useState(0);
  const [submitting, setSubmitting] = useState(false);
  const [lastResult, setLastResult] = useState('');
  const [sessionStats, setSessionStats] = useState({
    approved: 0,
    rejected: 0,
  });

  // 抽查模式（默认关闭，保护批量通过/驳回不误触）
  const [samplingEnabled, setSamplingEnabled] = useState(false);
  const [samplingStats, setSamplingStats] = useState({
    reviewed: 0,
    approved: 0,
    rejected: 0,
  });

  // 快捷驳回原因网格与批注
  const [rejectReasons, setRejectReasons] = useState<string[]>([]);
  const [rejectCustom, setRejectCustom] = useState('');
  const [rejectHint, setRejectHint] = useState(false);

  // 两步确认批量质检弹窗
  const [batchModal, setBatchModal] = useState<{
    status: 'approved' | 'rejected';
    ids: number[];
  } | null>(null);
  const [batchReasons, setBatchReasons] = useState<string[]>([]);
  const [batchCustom, setBatchCustom] = useState('');

  // 下半屏近期质检记录筛选与撤回状态
  const [logStatus, setLogStatus] = useState<string>('');
  const [logKeyword, setLogKeyword] = useState<string>('');
  const [logPage, setLogPage] = useState<number>(1);
  const [revertingId, setRevertingId] = useState<number>(0);
  const [remuxDrawerOpen, setRemuxDrawerOpen] = useState(false);

  const { data: voicePoolRes } = useQuery({
    queryKey: ['jd-video-voice-pool'],
    queryFn: () => jdApi.getJdVideoVoicePool(),
    enabled: isVideo,
  });

  const { data: orgs = [] } = useQuery({
    queryKey: ['biz-suppliers', bizLine],
    queryFn: () => governanceApi.listBizSuppliers(bizLine),
    enabled: !access.isSupplier,
  });

  const { data: rules } = useQuery({
    queryKey: ['biz-rules', bizLine],
    queryFn: () => governanceApi.getBizRules(bizLine),
  });

  const { data: pendingList = [], isLoading } = useQuery({
    queryKey: [
      'jd-items',
      bizType,
      {
        orgId: orgId > 0 ? orgId : undefined,
        auditStatus: 'pending',
        channel: channelFilter || undefined,
        keyword: keyword.trim() || undefined,
      },
    ],
    queryFn: () =>
      jdApi.listJdItems(bizType, {
        orgId: orgId > 0 ? orgId : undefined,
        auditStatus: 'pending',
        channel: channelFilter || undefined,
        keyword: keyword.trim() || undefined,
      }),
  });

  const { data: allScopedItems = [], isLoading: logsLoading } = useQuery({
    queryKey: [
      'jd-items',
      bizType,
      { orgId: orgId > 0 ? orgId : undefined, scope: 'audit_logs' },
    ],
    queryFn: () =>
      jdApi.listJdItems(bizType, {
        orgId: orgId > 0 ? orgId : undefined,
      }),
  });

  useEffect(() => {
    if (cursor >= pendingList.length && pendingList.length > 0) {
      setCursor(pendingList.length - 1);
    } else if (pendingList.length === 0) {
      setCursor(0);
    }
  }, [cursor, pendingList.length]);

  const current: JdContentItem | null = pendingList[cursor] || null;

  // 系统准入规则实时核验
  const ruleIssues = useMemo(() => {
    if (!current || !rules) return [];
    const issues: string[] = [];
    if (rules.requireSkuId && !current.skuId?.trim()) {
      issues.push('缺少绑定京东 SKU');
    }
    const words = (rules.forbiddenWords || '')
      .split(/[,，\n\r；;]+/)
      .map((w) => w.trim())
      .filter(Boolean);
    const titleRaw = (current.title || '').trim();
    const bodyRaw = (current.bodyText || '').trim();
    const joined = `${titleRaw}\n${bodyRaw}`.toLowerCase();
    const compactJoined = rules.enableCrossWordScan
      ? [titleRaw, bodyRaw]
          .map((seg) =>
            seg.toLowerCase().replace(/[^\p{Script=Han}a-z0-9]/gu, ''),
          )
          .join('\n')
      : '';
    const hitWord = words.find((w) => {
      const lw = w.toLowerCase();
      if (joined.includes(lw)) return true;
      return (
        Boolean(rules.enableCrossWordScan) &&
        Array.from(lw).length >= 2 &&
        compactJoined.includes(lw)
      );
    });
    if (hitWord) {
      issues.push(`命中违禁词「${hitWord}」`);
    }
    if (!isVideo) {
      const titleLen = countJdCopyWords(titleRaw);
      if (
        rules.minTitleWords &&
        rules.minTitleWords > 0 &&
        titleLen < rules.minTitleWords
      ) {
        issues.push(
          `标题不足 ${rules.minTitleWords} 字（当前 ${titleLen} 字）`,
        );
      }
      if (
        rules.maxTitleWords &&
        rules.maxTitleWords > 0 &&
        titleLen > rules.maxTitleWords
      ) {
        issues.push(
          `标题超出 ${rules.maxTitleWords} 字（当前 ${titleLen} 字）`,
        );
      }
      if (
        rules.forbidTitleSpaceBreak &&
        /\p{Script=Han}\s+\p{Script=Han}/u.test(titleRaw)
      ) {
        issues.push('标题禁止用空格充当断句');
      }
      const bodyLen = countJdCopyWords(bodyRaw);
      if (rules.minBodyWords > 0 && bodyLen < rules.minBodyWords) {
        issues.push(`正文不足 ${rules.minBodyWords} 字（当前 ${bodyLen} 字）`);
      }
      if (
        rules.maxBodyWords &&
        rules.maxBodyWords > 0 &&
        bodyLen > rules.maxBodyWords
      ) {
        issues.push(`正文超出 ${rules.maxBodyWords} 字（当前 ${bodyLen} 字）`);
      }
      if (
        rules.requireBodyPunctuation &&
        bodyRaw.length > 0 &&
        !/[，。！？、；：,.!?;:]/.test(bodyRaw)
      ) {
        issues.push('正文未加标点符号');
      }
      if (rules.minImageCount > 0 && current.mediaCount < rules.minImageCount) {
        issues.push(`实拍图不足 ${rules.minImageCount} 张`);
      }
      if (
        rules.maxImageCount &&
        rules.maxImageCount > 0 &&
        current.mediaCount > rules.maxImageCount
      ) {
        issues.push(`实拍图超出 ${rules.maxImageCount} 张`);
      }
    } else {
      if (
        rules.minDurationSec > 0 &&
        current.durationSec < rules.minDurationSec
      ) {
        issues.push(`时长不足 ${rules.minDurationSec} 秒`);
      }
      if (
        rules.maxDurationSec > 0 &&
        current.durationSec > rules.maxDurationSec
      ) {
        issues.push(`时长超出 ${rules.maxDurationSec} 秒`);
      }
    }
    return issues;
  }, [current, rules, isVideo]);

  const composedRejectNote = useMemo(
    () => [...rejectReasons, rejectCustom.trim()].filter(Boolean).join('；'),
    [rejectReasons, rejectCustom],
  );

  const composedBatchNote = useMemo(
    () => [...batchReasons, batchCustom.trim()].filter(Boolean).join('；'),
    [batchReasons, batchCustom],
  );

  const recentReviewed = useMemo(() => {
    const q = logKeyword.trim().toLowerCase();
    return allScopedItems
      .filter((it) => {
        if (it.auditStatus !== 'approved' && it.auditStatus !== 'rejected') {
          return false;
        }
        if (logStatus && it.auditStatus !== logStatus) return false;
        if (
          q &&
          !`${it.title} ${it.itemCode} ${it.skuId} ${it.auditorName} ${it.orgName}`
            .toLowerCase()
            .includes(q)
        ) {
          return false;
        }
        return true;
      })
      .sort(
        (a, b) => (b.auditedAt || b.updatedAt) - (a.auditedAt || a.updatedAt),
      );
  }, [allScopedItems, logStatus, logKeyword]);

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['jd-summary', bizType] }),
      queryClient.invalidateQueries({ queryKey: ['jd-items', bizType] }),
      queryClient.invalidateQueries({ queryKey: ['bizDashboard'] }),
      queryClient.invalidateQueries({ queryKey: ['novel-dashboard-stats'] }),
    ]);
  };

  const toggleReason = (r: string) => {
    setRejectHint(false);
    setRejectReasons((prev) =>
      prev.includes(r) ? prev.filter((x) => x !== r) : [...prev, r],
    );
  };

  const submitAudit = async (status: 'approved' | 'rejected') => {
    if (!current || submitting) return;
    if (status === 'rejected' && !composedRejectNote) {
      setRejectHint(true);
      message.warning('请先点选快捷驳回原因或填写具体质检批注');
      return;
    }
    setSubmitting(true);
    try {
      await jdApi.auditJdItem(
        bizType,
        current.id,
        status,
        status === 'rejected' ? composedRejectNote : '质检通过',
      );
      setSessionStats((prev) => ({
        approved: prev.approved + (status === 'approved' ? 1 : 0),
        rejected: prev.rejected + (status === 'rejected' ? 1 : 0),
      }));
      if (samplingEnabled) {
        setSamplingStats((prev) => ({
          reviewed: prev.reviewed + 1,
          approved: prev.approved + (status === 'approved' ? 1 : 0),
          rejected: prev.rejected + (status === 'rejected' ? 1 : 0),
        }));
      }
      setLastResult(
        `刚处理：${current.itemCode} · ${status === 'approved' ? '已通过' : '已驳回'}`,
      );
      setRejectReasons([]);
      setRejectCustom('');
      setRejectHint(false);
      message.success(
        status === 'approved' ? '质检通过，已自动切换下一条' : '已驳回返修',
      );
      await refreshAll();
    } finally {
      setSubmitting(false);
    }
  };

  const handleRevertAudit = async (id: number) => {
    setRevertingId(id);
    try {
      await jdApi.auditJdItem(bizType, id, 'pending', '撤回重检');
      message.success('已撤回至待质检队列');
      await refreshAll();
    } finally {
      setRevertingId(0);
    }
  };

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (batchModal || submitting || !current) return;
      const tag = (document.activeElement?.tagName || '').toUpperCase();
      if (tag === 'INPUT' || tag === 'TEXTAREA') return;
      if (e.key === 'ArrowLeft' && cursor > 0) {
        e.preventDefault();
        setCursor((c) => Math.max(0, c - 1));
        setRejectReasons([]);
        setRejectCustom('');
      } else if (e.key === 'ArrowRight' && cursor < pendingList.length - 1) {
        e.preventDefault();
        setCursor((c) => Math.min(pendingList.length - 1, c + 1));
        setRejectReasons([]);
        setRejectCustom('');
      } else if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
        e.preventDefault();
        void submitAudit('approved');
      } else if (
        !e.metaKey &&
        !e.ctrlKey &&
        !e.altKey &&
        e.key.toLowerCase() === 'r'
      ) {
        e.preventDefault();
        void submitAudit('rejected');
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  });

  const hasFilters = Boolean(orgId || channelFilter || keyword);
  const samplingDone = samplingStats.approved + samplingStats.rejected;
  const samplingPassRate =
    samplingDone > 0
      ? Math.round((samplingStats.approved / samplingDone) * 100)
      : 0;

  return (
    <div style={{ padding: '4px 0 24px' }}>
      <Flex vertical gap={14}>
        {/* 1. 单行内联表单式筛选与抽查保护控制栏 */}
        <Card
          size="small"
          variant="outlined"
          style={{ borderRadius: 12 }}
          styles={{ body: { padding: '12px 18px' } }}
        >
          <Flex justify="space-between" align="center" wrap gap={10}>
            <Space wrap size={8}>
              <Button onClick={() => history.push(backRoute)}>
                返回{isVideo ? '短视频库' : '图文库'}
              </Button>

              {!access.isSupplier && (
                <Select
                  style={{ width: 150 }}
                  value={orgId}
                  onChange={(v) => {
                    setOrgId(v);
                    setCursor(0);
                    setLogPage(1);
                  }}
                  options={[
                    { label: '全部合作机构', value: 0 },
                    ...orgs.map((o) => ({ label: o.name, value: o.id })),
                  ]}
                />
              )}

              <Select
                style={{ width: 136 }}
                value={channelFilter}
                onChange={(v) => {
                  setChannelFilter(v);
                  setCursor(0);
                }}
                options={[
                  { label: '全部投放阵地', value: '' },
                  ...channelOptions.map((c) => ({ label: c, value: c })),
                ]}
              />

              <Input
                allowClear
                style={{ width: 190 }}
                prefix={
                  <SearchOutlined
                    style={{ color: 'var(--ant-color-text-secondary)' }}
                  />
                }
                placeholder="搜编号 / SKU / 标题"
                value={keywordInput}
                onChange={(e) => {
                  const val = e.target.value;
                  setKeywordInput(val);
                  if (!val) {
                    setKeyword('');
                    setCursor(0);
                  }
                }}
                onPressEnter={() => {
                  setKeyword(keywordInput.trim());
                  setCursor(0);
                }}
              />

              {hasFilters && (
                <Button
                  onClick={() => {
                    setOrgId(0);
                    setChannelFilter('');
                    setKeywordInput('');
                    setKeyword('');
                    setCursor(0);
                  }}
                >
                  重置
                </Button>
              )}
            </Space>

            <Space wrap size={8}>
              <Tag
                color="blue"
                style={{
                  margin: 0,
                  padding: '4px 10px',
                  borderRadius: 999,
                  fontSize: 12.5,
                }}
              >
                待质检 <b>{pendingList.length}</b> 条
              </Tag>

              {sessionStats.approved + sessionStats.rejected > 0 && (
                <Tag
                  color="cyan"
                  style={{
                    margin: 0,
                    padding: '4px 10px',
                    borderRadius: 999,
                    fontSize: 12.5,
                  }}
                >
                  本轮已审 {sessionStats.approved + sessionStats.rejected}
                  （通过 {sessionStats.approved} / 驳回 {sessionStats.rejected}
                  ）
                </Tag>
              )}

              <Flex
                align="center"
                gap={8}
                style={{
                  padding: '4px 10px',
                  borderRadius: 999,
                  background: samplingEnabled
                    ? 'var(--ant-color-primary-bg)'
                    : 'var(--ant-color-fill-tertiary)',
                  border: `1px solid ${samplingEnabled ? 'var(--ant-color-primary-border-hover)' : 'var(--ant-color-border-secondary)'}`,
                }}
              >
                <Text
                  style={{
                    fontSize: 12.5,
                    fontWeight: samplingEnabled ? 600 : 500,
                    color: samplingEnabled
                      ? 'var(--ant-blue-8)'
                      : 'var(--ant-color-text-secondary)',
                  }}
                >
                  抽查模式
                </Text>
                <Switch
                  size="small"
                  checked={samplingEnabled}
                  onChange={(checked) => {
                    setSamplingEnabled(checked);
                    if (checked) {
                      setSamplingStats({
                        reviewed: 0,
                        approved: 0,
                        rejected: 0,
                      });
                    }
                  }}
                />
              </Flex>
            </Space>
          </Flex>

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
                background: 'var(--ant-color-primary-bg)',
                border: '1px solid var(--ant-color-primary-border)',
              }}
            >
              <Space wrap size={12}>
                <Tag color="blue" style={{ margin: 0, fontWeight: 600 }}>
                  抽查中
                </Tag>
                <Text style={{ fontSize: 13, color: 'var(--ant-blue-8)' }}>
                  已抽检 <b>{samplingStats.reviewed}</b> 条（通过{' '}
                  <b>{samplingStats.approved}</b> · 驳回{' '}
                  <b>{samplingStats.rejected}</b>）· 抽检通过率{' '}
                  <b>{samplingPassRate}%</b> · 当前范围剩余{' '}
                  <b>{pendingList.length}</b> 条待检
                </Text>
              </Space>

              <Space wrap size={8}>
                <Button
                  size="small"
                  onClick={() =>
                    setSamplingStats({ reviewed: 0, approved: 0, rejected: 0 })
                  }
                >
                  清零计数
                </Button>
                <Button
                  size="small"
                  danger
                  disabled={!pendingList.length || submitting}
                  onClick={() => {
                    setBatchReasons([]);
                    setBatchCustom('');
                    setBatchModal({
                      status: 'rejected',
                      ids: pendingList.map((i) => i.id),
                    });
                  }}
                >
                  剩余全驳回 ({pendingList.length})
                </Button>
                <Button
                  size="small"
                  type="primary"
                  disabled={!pendingList.length || submitting}
                  onClick={() => {
                    setBatchReasons([]);
                    setBatchCustom('');
                    setBatchModal({
                      status: 'approved',
                      ids: pendingList.map((i) => i.id),
                    });
                  }}
                >
                  剩余全通过 ({pendingList.length})
                </Button>
              </Space>
            </Flex>
          )}
        </Card>

        {/* 2. 双栏等高主质检工作区 */}
        {isLoading ? (
          <Card variant="outlined" style={{ borderRadius: 14 }}>
            <Flex justify="center" align="center" style={{ padding: 80 }}>
              <Spin size="large" />
            </Flex>
          </Card>
        ) : !current ? (
          <Card variant="outlined" style={{ borderRadius: 14 }}>
            <Empty
              style={{ padding: '48px 0' }}
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description="当前筛选范围内待质检队列已全部清零"
            >
              <Space>
                {hasFilters && (
                  <Button
                    onClick={() => {
                      setOrgId(0);
                      setChannelFilter('');
                      setKeywordInput('');
                      setKeyword('');
                      setCursor(0);
                    }}
                  >
                    查看全部待检内容
                  </Button>
                )}
                <Button type="primary" onClick={() => history.push(backRoute)}>
                  返回{isVideo ? '短视频库' : '图文库'}
                </Button>
              </Space>
            </Empty>
          </Card>
        ) : (
          <Row gutter={[16, 16]} align="stretch">
            <Col xs={24} lg={14} xl={15} style={{ display: 'flex' }}>
              <Card
                variant="outlined"
                style={{ width: '100%', borderRadius: 14 }}
                styles={{
                  body: {
                    padding: '20px 22px',
                    height: '100%',
                    display: 'flex',
                    flexDirection: 'column',
                    gap: 16,
                  },
                }}
              >
                <Flex justify="space-between" align="flex-start" wrap gap={10}>
                  <Space wrap size={8} align="center">
                    {isVideo ? (
                      <VideoCameraOutlined style={{ fontSize: 18 }} />
                    ) : (
                      <FileImageOutlined style={{ fontSize: 18 }} />
                    )}
                    <Text
                      strong
                      style={{
                        fontSize: 18,
                        color: 'var(--ant-color-text-heading)',
                      }}
                    >
                      {current.title}
                    </Text>
                    <Tag style={{ margin: 0 }}>{current.itemCode}</Tag>
                    <Tag
                      color={ruleIssues.length === 0 ? 'success' : 'error'}
                      style={{ margin: 0, fontWeight: 600 }}
                    >
                      {ruleIssues.length === 0
                        ? '符合系统准入规则'
                        : `未达规则：${ruleIssues.join('；')}`}
                    </Tag>
                  </Space>

                  <Space size={8} align="center" wrap>
                    {isVideo && (
                      <Button
                        size="small"
                        type="primary"
                        ghost
                        icon={<ThunderboltOutlined />}
                        onClick={() => setRemuxDrawerOpen(true)}
                      >
                        免算力重压 / 调口播音色
                      </Button>
                    )}
                    <Text type="secondary" style={{ fontSize: 12.5 }}>
                      {current.orgName ? `${current.orgName} · ` : ''}
                      {current.uploaderName || '-'} ·{' '}
                      {dayjs(current.updatedAt).format('YYYY-MM-DD HH:mm')}
                    </Text>
                  </Space>
                </Flex>

                {current.mediaCount === 0 && (
                  <Alert
                    type="warning"
                    showIcon
                    title={
                      isVideo
                        ? '自动合规提醒：该记录尚未上传视频成片文件，请核实是否仅审脚本或驳回补充成片。'
                        : '自动合规提醒：该记录尚未上传商品实拍图，请核实后决定是否驳回补充图片。'
                    }
                  />
                )}

                {isVideo ? (
                  (() => {
                    const vid = (current.mediaFiles || []).find(
                      (f) =>
                        f.mimeType?.startsWith('video/') ||
                        f.storedName?.toLowerCase().endsWith('.mp4'),
                    );
                    if (!vid) {
                      return (
                        <Empty
                          image={Empty.PRESENTED_IMAGE_SIMPLE}
                          description="未上传视频成片文件"
                        />
                      );
                    }
                    return (
                      <video
                        key={vid.url}
                        controls
                        preload="metadata"
                        poster={
                          current.coverUrl
                            ? buildAuthedDownloadUrl(current.coverUrl)
                            : undefined
                        }
                        src={buildAuthedDownloadUrl(vid.url)}
                        style={{
                          width: '100%',
                          maxHeight: 380,
                          background: '#000',
                          borderRadius: 8,
                        }}
                      >
                        <track
                          kind="captions"
                          src="data:text/vtt;charset=utf-8,WEBVTT"
                          label="中文口播"
                        />
                      </video>
                    );
                  })()
                ) : current.mediaFiles?.length ? (
                  <Image.PreviewGroup>
                    <Space size={10} wrap>
                      {current.mediaFiles.map((mf) => (
                        <Image
                          key={mf.storedName}
                          width={136}
                          height={136}
                          src={buildAuthedDownloadUrl(mf.url)}
                          alt={mf.name}
                          style={{ objectFit: 'cover', borderRadius: 8 }}
                        />
                      ))}
                    </Space>
                  </Image.PreviewGroup>
                ) : null}

                <Descriptions bordered size="small" column={2}>
                  <Descriptions.Item label="绑定京东 SKU">
                    {current.skuId || '-'}
                  </Descriptions.Item>
                  <Descriptions.Item label="阵地 / 类目">
                    {current.channel || '-'} · {current.category || '-'}
                  </Descriptions.Item>
                  <Descriptions.Item label="商品名称" span={2}>
                    {(() => {
                      const safeProductUrl = toSafeHttpUrl(current.productUrl);
                      return safeProductUrl ? (
                        <a
                          href={safeProductUrl}
                          target="_blank"
                          rel="noopener noreferrer"
                        >
                          {current.productName || safeProductUrl}
                        </a>
                      ) : (
                        current.productName || '-'
                      );
                    })()}
                  </Descriptions.Item>
                  {isVideo && (
                    <>
                      <Descriptions.Item label="视频时长">
                        {current.durationSec
                          ? `${current.durationSec} 秒`
                          : '-'}
                      </Descriptions.Item>
                      <Descriptions.Item label="画幅比例">
                        {current.aspectRatio || '-'}
                      </Descriptions.Item>
                    </>
                  )}
                  <Descriptions.Item label="媒体附件数">
                    {current.mediaCount} 个
                  </Descriptions.Item>
                  <Descriptions.Item label="正文字数">
                    {(current.bodyText || '').length} 字
                  </Descriptions.Item>
                </Descriptions>

                <Card
                  size="small"
                  variant="outlined"
                  title={isVideo ? '分镜与口播脚本文本' : '种草图文正文'}
                >
                  <div
                    style={{
                      whiteSpace: 'pre-wrap',
                      lineHeight: 1.75,
                      fontSize: 13.5,
                      maxHeight: 240,
                      overflowY: 'auto',
                    }}
                  >
                    {current.bodyText || '暂无正文内容'}
                  </div>
                </Card>
              </Card>
            </Col>

            <Col xs={24} lg={10} xl={9} style={{ display: 'flex' }}>
              <Card
                variant="outlined"
                style={{ width: '100%', borderRadius: 14 }}
                styles={{
                  body: {
                    padding: '20px 22px',
                    height: '100%',
                    display: 'flex',
                    flexDirection: 'column',
                    justifyContent: 'space-between',
                    gap: 16,
                  },
                }}
              >
                <Flex vertical gap={14}>
                  <Flex justify="space-between" align="center" wrap gap={8}>
                    <Space size={8} wrap>
                      <Text strong style={{ fontSize: 15.5 }}>
                        质检决断
                      </Text>
                      {lastResult && (
                        <Tag
                          color="processing"
                          style={{ margin: 0, borderRadius: 999, fontSize: 12 }}
                        >
                          {lastResult}
                        </Tag>
                      )}
                    </Space>

                    <Space
                      style={{
                        background: 'var(--ant-color-fill-secondary)',
                        padding: '3px 6px',
                        borderRadius: 999,
                      }}
                    >
                      <Button
                        size="small"
                        shape="round"
                        disabled={submitting || cursor <= 0}
                        onClick={() => {
                          setCursor((c) => Math.max(0, c - 1));
                          setRejectReasons([]);
                          setRejectCustom('');
                        }}
                      >
                        上一条
                      </Button>
                      <Text
                        strong
                        style={{
                          paddingInline: 8,
                          fontSize: 12.5,
                          fontVariantNumeric: 'tabular-nums',
                        }}
                      >
                        {cursor + 1} / {pendingList.length}
                      </Text>
                      <Button
                        size="small"
                        shape="round"
                        disabled={
                          submitting || cursor >= pendingList.length - 1
                        }
                        onClick={() => {
                          setCursor((c) =>
                            Math.min(pendingList.length - 1, c + 1),
                          );
                          setRejectReasons([]);
                          setRejectCustom('');
                        }}
                      >
                        下一条
                      </Button>
                    </Space>
                  </Flex>

                  <div
                    style={{
                      padding: '14px 16px',
                      borderRadius: 12,
                      background: rejectHint
                        ? 'var(--ant-color-error-bg)'
                        : 'var(--ant-color-fill-tertiary)',
                      border: `1px solid ${rejectHint ? 'var(--ant-color-error-border-hover)' : 'var(--ant-color-border-secondary)'}`,
                    }}
                  >
                    <Flex
                      justify="space-between"
                      align="center"
                      wrap
                      gap={6}
                      style={{ marginBottom: 10 }}
                    >
                      <Text
                        strong
                        style={{ fontSize: 13, color: 'var(--ant-color-text)' }}
                      >
                        快捷驳回原因（可多选）
                      </Text>
                      <Text type="secondary" style={{ fontSize: 11.5 }}>
                        驳回时必选或填写说明
                      </Text>
                    </Flex>

                    <div
                      style={{
                        display: 'grid',
                        gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
                        gap: 8,
                        marginBottom: 12,
                      }}
                    >
                      {quickReasons.map((reason) => {
                        const active = rejectReasons.includes(reason);
                        return (
                          <Button
                            key={reason}
                            size="middle"
                            danger={active}
                            type={active ? 'primary' : 'default'}
                            onClick={() => toggleReason(reason)}
                            style={{
                              height: 36,
                              borderRadius: 8,
                              fontSize: 12.5,
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                            }}
                          >
                            {reason}
                          </Button>
                        );
                      })}
                    </div>

                    <Space.Compact style={{ width: '100%' }}>
                      <Space.Addon>补充说明</Space.Addon>
                      <Input
                        placeholder="选填补充质检批注..."
                        value={rejectCustom}
                        onChange={(e) => {
                          setRejectHint(false);
                          setRejectCustom(e.target.value);
                        }}
                        maxLength={300}
                      />
                    </Space.Compact>

                    {composedRejectNote && (
                      <div
                        style={{
                          marginTop: 8,
                          fontSize: 12,
                          color: 'var(--ant-red-7)',
                          fontWeight: 500,
                        }}
                      >
                        已组合驳回原因：{composedRejectNote}
                      </div>
                    )}
                  </div>
                </Flex>

                <Flex
                  vertical
                  gap={10}
                  style={{
                    paddingTop: 14,
                    borderTop: '1px solid var(--ant-color-border-secondary)',
                  }}
                >
                  <Row gutter={12}>
                    <Col span={11}>
                      <Button
                        block
                        danger
                        loading={submitting}
                        style={{
                          height: 44,
                          fontWeight: 600,
                          borderRadius: 10,
                          fontSize: 14,
                        }}
                        onClick={() => void submitAudit('rejected')}
                      >
                        质检驳回
                      </Button>
                    </Col>
                    <Col span={13}>
                      <Button
                        block
                        color="green"
                        variant="solid"
                        loading={submitting}
                        style={{
                          height: 44,
                          fontWeight: 600,
                          borderRadius: 10,
                          fontSize: 14,
                        }}
                        onClick={() => void submitAudit('approved')}
                      >
                        质检通过
                      </Button>
                    </Col>
                  </Row>

                  <Text
                    type="secondary"
                    style={{ fontSize: 12, textAlign: 'center' }}
                  >
                    快捷键：← / → 切换上下条 · Ctrl/⌘ + Enter 快速通过 · R
                    快捷驳回
                  </Text>
                </Flex>
              </Card>
            </Col>
          </Row>
        )}

        {/* 3. 下半屏：近期质检记录与外投前一键撤回重检 */}
        <Card
          variant="outlined"
          style={{
            borderRadius: 14,
            borderColor: 'var(--ant-color-border-secondary)',
          }}
          styles={{ body: { padding: '14px 18px' } }}
        >
          <Flex
            justify="space-between"
            align="center"
            wrap
            gap={12}
            style={{ marginBottom: 12 }}
          >
            <Flex align="center" gap={10} wrap>
              <Text
                strong
                style={{
                  fontSize: 14.5,
                  color: 'var(--ant-color-text-heading)',
                }}
              >
                近期质检记录
              </Text>
              <Text type="secondary" style={{ fontSize: 12 }}>
                标记外投上线前，支持将误审内容一键撤回至待质检队列（共{' '}
                {recentReviewed.length.toLocaleString()} 条）
              </Text>
            </Flex>

            <Flex align="center" gap={8} wrap>
              <Segmented
                size="small"
                value={logStatus}
                onChange={(v) => {
                  setLogStatus(String(v));
                  setLogPage(1);
                }}
                options={[
                  { label: '全部', value: '' },
                  { label: '已通过', value: 'approved' },
                  { label: '已驳回', value: 'rejected' },
                ]}
              />
              <Input.Search
                allowClear
                size="small"
                style={{ width: 210 }}
                placeholder="搜标题 / 编号 / 质检人"
                value={logKeyword}
                onChange={(e) => {
                  setLogKeyword(e.target.value);
                  setLogPage(1);
                }}
              />
            </Flex>
          </Flex>

          <Table<JdContentItem>
            rowKey="id"
            size="small"
            loading={logsLoading}
            dataSource={recentReviewed}
            locale={{ emptyText: <Empty description="暂无近期质检记录" /> }}
            pagination={{
              current: logPage,
              pageSize: 8,
              showSizeChanger: false,
              onChange: (p) => setLogPage(p),
            }}
            columns={[
              {
                title: '内容标题 / 编号',
                width: 260,
                render: (_, r) => (
                  <div>
                    <Text strong ellipsis style={{ maxWidth: 240 }}>
                      {r.title}
                    </Text>
                    <div
                      style={{
                        fontSize: 11.5,
                        color: 'var(--ant-color-text-secondary)',
                      }}
                    >
                      {r.itemCode}
                      {r.channel ? ` · ${r.channel}` : ''}
                    </div>
                  </div>
                ),
              },
              {
                title: '合作机构 / 提报人',
                width: 150,
                render: (_, r) =>
                  `${r.orgName ? `${r.orgName} · ` : ''}${r.uploaderName || '-'}`,
              },
              {
                title: '质检结论',
                dataIndex: 'auditStatus',
                width: 95,
                render: (st: string) =>
                  st === 'approved' ? (
                    <Tag color="success">质检通过</Tag>
                  ) : (
                    <Tag color="error">已驳回</Tag>
                  ),
              },
              {
                title: '质检意见',
                dataIndex: 'auditNote',
                ellipsis: true,
                render: (v: string) => v || '—',
              },
              {
                title: '质检人 / 时间',
                width: 170,
                render: (_, r) =>
                  `${r.auditorName || '-'} · ${dayjs(r.auditedAt || r.updatedAt).format('MM-DD HH:mm')}`,
              },
              {
                title: '当前状态与操作',
                width: 135,
                align: 'right',
                render: (_, r) =>
                  r.publishedOnline ? (
                    <Tag color="red">已外投锁定</Tag>
                  ) : (
                    <Popconfirm
                      title="确认将该内容撤回至待质检队列？"
                      onConfirm={() => void handleRevertAudit(r.id)}
                    >
                      <Button
                        size="small"
                        type="link"
                        loading={revertingId === r.id}
                      >
                        撤回重检
                      </Button>
                    </Popconfirm>
                  ),
              },
            ]}
          />
        </Card>
      </Flex>

      {/* 两步确认批量质检弹窗 */}
      <Modal
        centered
        destroyOnHidden
        width={520}
        title={
          batchModal?.status === 'approved'
            ? `确认批量质检通过（共 ${batchModal.ids.length} 条）`
            : `确认批量质检驳回（共 ${batchModal?.ids.length ?? 0} 条）`
        }
        open={Boolean(batchModal)}
        confirmLoading={submitting}
        onCancel={() => setBatchModal(null)}
        okText={
          batchModal?.status === 'approved' ? '确认全部通过' : '确认全部驳回'
        }
        okButtonProps={{ danger: batchModal?.status === 'rejected' }}
        onOk={async () => {
          if (!batchModal) return;
          if (batchModal.status === 'rejected' && !composedBatchNote) {
            message.warning('请至少选择一项驳回原因或填写说明');
            return;
          }
          setSubmitting(true);
          try {
            const res = await jdApi.batchAuditJdItems(
              bizType,
              batchModal.ids,
              batchModal.status,
              batchModal.status === 'rejected'
                ? composedBatchNote
                : '抽查达标批量质检通过',
            );
            message.success(`已完成批量质检：共处理 ${res.updated} 条`);
            setBatchModal(null);
            await refreshAll();
          } finally {
            setSubmitting(false);
          }
        }}
      >
        {batchModal?.status === 'approved' ? (
          <p>
            将把当前筛选范围内的 <b>{batchModal.ids.length}</b>{' '}
            条待质检内容统一标记为「质检通过」。
          </p>
        ) : (
          <Flex vertical gap={12}>
            <Text type="secondary">
              将对当前范围内的 <b>{batchModal?.ids.length ?? 0}</b>{' '}
              条待检内容统一驳回返修：
            </Text>
            <Space size={[6, 6]} wrap>
              {quickReasons.map((r) => {
                const active = batchReasons.includes(r);
                return (
                  <Button
                    key={r}
                    size="small"
                    shape="round"
                    danger={active}
                    type={active ? 'primary' : 'default'}
                    onClick={() =>
                      setBatchReasons((prev) =>
                        prev.includes(r)
                          ? prev.filter((x) => x !== r)
                          : [...prev, r],
                      )
                    }
                  >
                    {r}
                  </Button>
                );
              })}
            </Space>
            <Space.Compact style={{ width: '100%' }}>
              <Space.Addon>补充说明</Space.Addon>
              <Input
                value={batchCustom}
                onChange={(e) => setBatchCustom(e.target.value)}
              />
            </Space.Compact>
          </Flex>
        )}
      </Modal>

      {isVideo && (
        <JdVideoPreviewRemuxDrawer
          open={remuxDrawerOpen}
          item={current}
          personas={voicePoolRes?.personas || []}
          onClose={() => setRemuxDrawerOpen(false)}
          onUpdated={() => {
            void refreshAll();
          }}
        />
      )}
    </div>
  );
};

export default JdAuditWorkbench;
