import {
  FileImageOutlined,
  InboxOutlined,
  PlayCircleFilled,
  ReloadOutlined,
  VideoCameraOutlined,
} from '@ant-design/icons';
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { history, useAccess } from '@umijs/max';
import {
  App,
  Badge,
  Button,
  Card,
  Checkbox,
  Col,
  Descriptions,
  Drawer,
  Empty,
  Flex,
  Form,
  Image,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Row,
  Segmented,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
  Upload,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import type { UploadFile } from 'antd/es/upload/interface';
import dayjs from 'dayjs';
import React, { useMemo, useState } from 'react';
import { FilterTabs } from '@/components/FilterTabs';
import { governanceApi } from '@/services/manage/governance';
import { jdApi } from '@/services/manage/jd';
import {
  buildAuthedDownloadUrl,
  downloadWithAuth,
} from '@/services/manage/transport';
import type {
  JdBizType,
  JdContentItem,
  JdMediaFile,
} from '@/services/manage/types';
import JdWorkOrderModal from './JdWorkOrderModal';

const { Paragraph, Text } = Typography;

const CATEGORY_OPTIONS = [
  '3C数码',
  '家用电器',
  '美妆个护',
  '食品生鲜',
  '服饰内衣',
  '家居日用',
  '母婴玩具',
  '运动户外',
  '医药保健',
];

const GRAPHIC_CHANNELS = ['京东逛', '种草秀', '发现好货', '买家秀评测'];
const VIDEO_CHANNELS = ['京东短视频', '竖版带货流', '商详主图视频', '逛逛视频'];
const ASPECT_OPTIONS = ['9:16 竖屏', '16:9 横屏', '3:4 竖版', '1:1 方版'];

type StatusTrackKey = 'ALL' | 'pending' | 'approved' | 'rejected' | 'online';

function formatBytes(size: number): string {
  if (!size) return '-';
  if (size < 1024) return `${size} B`;
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`;
  return `${(size / (1024 * 1024)).toFixed(2)} MB`;
}

function formatDuration(sec: number): string {
  if (!sec || sec <= 0) return '-';
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return m > 0 ? `${m}分${s}秒` : `${s}秒`;
}

function getAuditMeta(status: string): {
  label: string;
  color: string;
} {
  if (status === 'approved') {
    return {
      label: '质检通过',
      color: 'success',
    };
  }
  if (status === 'rejected') {
    return {
      label: '已驳回',
      color: 'error',
    };
  }
  return {
    label: '待质检',
    color: 'warning',
  };
}

interface JdWorkspaceProps {
  bizType: JdBizType;
}

const JdWorkspace: React.FC<JdWorkspaceProps> = ({ bizType }) => {
  const isVideo = bizType === 'video';
  const bizLine = isVideo ? 'jd_video' : 'jd_graphic';
  const bizTitle = isVideo ? '带货短视频库' : '种草图文稿件';
  const auditRoute = isVideo ? '/jd/video/audit' : '/jd/graphic/audit';
  const channelOptions = isVideo ? VIDEO_CHANNELS : GRAPHIC_CHANNELS;

  const { message } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();

  const [track, setTrack] = useState<StatusTrackKey>('ALL');
  const [channelFilter, setChannelFilter] = useState<string>('ALL');
  const [orgFilter, setOrgFilter] = useState<number>(0);
  const [keyword, setKeyword] = useState<string>('');
  const [viewMode, setViewMode] = useState<'card' | 'table'>('table');

  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<JdContentItem | null>(null);
  const [saving, setSaving] = useState(false);
  const [mediaFileList, setMediaFileList] = useState<UploadFile[]>([]);
  const [coverFileList, setCoverFileList] = useState<UploadFile[]>([]);
  const [replaceMedia, setReplaceMedia] = useState(false);
  const [form] = Form.useForm();

  const [detailItem, setDetailItem] = useState<JdContentItem | null>(null);
  const [activeVideoUrl, setActiveVideoUrl] = useState<string>('');
  const [onlineIdDraft, setOnlineIdDraft] = useState<string>('');

  const [importOpen, setImportOpen] = useState(false);
  const [importFile, setImportFile] = useState<File | null>(null);
  const [importing, setImporting] = useState(false);
  const [workOrderOpen, setWorkOrderOpen] = useState(false);

  const { data: orgs = [] } = useQuery({
    queryKey: ['biz-suppliers', bizLine],
    queryFn: () => governanceApi.listBizSuppliers(bizLine),
    enabled: !access.isSupplier,
  });

  const scopedOrgId =
    !access.isSupplier && orgFilter > 0 ? orgFilter : undefined;

  const queryParams = useMemo(() => {
    const p: {
      orgId?: number;
      auditStatus?: string;
      online?: string;
      channel?: string;
      keyword?: string;
    } = {};
    if (scopedOrgId) {
      p.orgId = scopedOrgId;
    }
    if (track === 'online') {
      p.online = '1';
    } else if (track !== 'ALL') {
      p.auditStatus = track;
    }
    if (channelFilter !== 'ALL') {
      p.channel = channelFilter;
    }
    if (keyword.trim()) {
      p.keyword = keyword.trim();
    }
    return p;
  }, [scopedOrgId, track, channelFilter, keyword]);

  const { data: summary } = useQuery({
    queryKey: ['jd-summary', bizType, scopedOrgId ?? 0],
    queryFn: () => jdApi.getJdSummary(bizType, scopedOrgId),
    placeholderData: keepPreviousData,
  });

  const { data: items = [], isLoading } = useQuery({
    queryKey: ['jd-items', bizType, queryParams],
    queryFn: () => jdApi.listJdItems(bizType, queryParams),
    placeholderData: keepPreviousData,
  });

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['jd-summary', bizType] }),
      queryClient.invalidateQueries({ queryKey: ['jd-items', bizType] }),
      queryClient.invalidateQueries({ queryKey: ['bizDashboard'] }),
      queryClient.invalidateQueries({ queryKey: ['novel-dashboard-stats'] }),
    ]);
  };

  const openCreateDrawer = () => {
    setEditing(null);
    setMediaFileList([]);
    setCoverFileList([]);
    setReplaceMedia(false);
    form.resetFields();
    form.setFieldsValue({
      category: CATEGORY_OPTIONS[0],
      channel: channelOptions[0],
      aspectRatio: isVideo ? ASPECT_OPTIONS[0] : '',
      durationSec: isVideo ? 30 : 0,
    });
    setFormOpen(true);
  };

  const openEditDrawer = (record: JdContentItem) => {
    setEditing(record);
    setMediaFileList([]);
    setCoverFileList([]);
    setReplaceMedia(false);
    form.setFieldsValue({
      skuId: record.skuId,
      productName: record.productName,
      productUrl: record.productUrl,
      category: record.category || CATEGORY_OPTIONS[0],
      channel: record.channel || channelOptions[0],
      title: record.title,
      bodyText: record.bodyText,
      durationSec: record.durationSec || 0,
      aspectRatio: record.aspectRatio || (isVideo ? ASPECT_OPTIONS[0] : ''),
      onlineContentId: record.onlineContentId,
    });
    setFormOpen(true);
  };

  const openDetailDrawer = (record: JdContentItem) => {
    setDetailItem(record);
    setOnlineIdDraft(record.onlineContentId || '');
    const firstVid = (record.mediaFiles || []).find((f) =>
      f.mimeType.startsWith('video/'),
    );
    setActiveVideoUrl(firstVid?.url || '');
  };

  const handleSubmitForm = async () => {
    const values = await form.validateFields();
    const rawFiles: File[] = mediaFileList.flatMap((f) =>
      f.originFileObj ? [f.originFileObj as File] : [],
    );
    const coverFile = (coverFileList[0]?.originFileObj as File) || null;

    setSaving(true);
    try {
      const saved = await jdApi.saveJdItem(
        bizType,
        {
          id: editing?.id,
          ...values,
        },
        {
          files: rawFiles,
          cover: coverFile,
          replaceMedia: editing ? replaceMedia : false,
        },
      );
      message.success(
        editing ? '内容档案已更新' : '新内容已提交并进入待质检队列',
      );
      setFormOpen(false);
      if (detailItem && saved && detailItem.id === saved.id) {
        openDetailDrawer(saved);
      }
      await refreshAll();
    } finally {
      setSaving(false);
    }
  };

  const handleToggleOnline = async (
    record: JdContentItem,
    checked: boolean,
    customOnlineId?: string,
  ) => {
    const updated = await jdApi.setJdItemOnline(
      bizType,
      record.id,
      checked,
      customOnlineId !== undefined ? customOnlineId : record.onlineContentId,
    );
    message.success(checked ? '已标记为京东外投上线' : '已取消外投上线状态');
    if (detailItem && detailItem.id === record.id && updated) {
      setDetailItem(updated);
    }
    await refreshAll();
  };

  const handleExport = async () => {
    const qs = new URLSearchParams();
    if (queryParams.orgId) qs.set('orgId', String(queryParams.orgId));
    if (queryParams.auditStatus) qs.set('auditStatus', queryParams.auditStatus);
    if (queryParams.online) qs.set('online', queryParams.online);
    if (queryParams.channel) qs.set('channel', queryParams.channel);
    if (queryParams.keyword) qs.set('keyword', queryParams.keyword);
    const suffix = qs.toString() ? `?${qs.toString()}` : '';
    await downloadWithAuth(
      `/api/jd/${bizType}/export.xlsx${suffix}`,
      `京东${isVideo ? '短视频' : '图文'}台账_${dayjs().format('YYYYMMDD_HHmm')}.xlsx`,
    );
  };

  const handleExportZip = async () => {
    const qs = new URLSearchParams();
    if (queryParams.orgId) qs.set('orgId', String(queryParams.orgId));
    qs.set('auditStatus', 'approved');
    if (queryParams.online) qs.set('online', queryParams.online);
    if (queryParams.channel) qs.set('channel', queryParams.channel);
    if (queryParams.keyword) qs.set('keyword', queryParams.keyword);
    const suffix = qs.toString() ? `?${qs.toString()}` : '';
    await downloadWithAuth(
      `/api/jd/${bizType}/export-selected.zip${suffix}`,
      `京东${isVideo ? '短视频' : '图文'}过审成片打包_${dayjs().format('YYYYMMDD_HHmm')}.zip`,
    );
  };

  const statusPills: Array<{
    key: StatusTrackKey;
    label: string;
    count: number;
  }> = [
    {
      key: 'ALL',
      label: '全部内容',
      count: summary?.total ?? 0,
    },
    {
      key: 'pending',
      label: '待质检',
      count: summary?.pending ?? 0,
    },
    {
      key: 'approved',
      label: '质检通过',
      count: summary?.approved ?? 0,
    },
    {
      key: 'rejected',
      label: '已驳回',
      count: summary?.rejected ?? 0,
    },
    {
      key: 'online',
      label: '已外投上线',
      count: summary?.online ?? 0,
    },
  ];

  const getPrimaryImage = (item: JdContentItem): string => {
    if (item.coverUrl) return item.coverUrl;
    const img = (item.mediaFiles || []).find((f) =>
      f.mimeType.startsWith('image/'),
    );
    return img?.url || '';
  };

  const getPrimaryVideo = (item: JdContentItem): JdMediaFile | undefined =>
    (item.mediaFiles || []).find((f) => f.mimeType.startsWith('video/'));

  const columns: ColumnsType<JdContentItem> = [
    {
      title: isVideo ? '成片预览 / 标题' : '首图预览 / 标题',
      key: 'title',
      width: 310,
      render: (_, r) => {
        const imgUrl = getPrimaryImage(r);
        const vidFile = getPrimaryVideo(r);
        return (
          <Flex gap={10} align="center">
            <div
              onClick={() => openDetailDrawer(r)}
              style={{
                width: 64,
                height: 64,
                borderRadius: 8,
                overflow: 'hidden',
                background: 'var(--ant-color-fill-tertiary)',
                flexShrink: 0,
                cursor: 'pointer',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                position: 'relative',
              }}
            >
              {imgUrl ? (
                <img
                  src={buildAuthedDownloadUrl(imgUrl)}
                  alt={r.title}
                  style={{ width: '100%', height: '100%', objectFit: 'cover' }}
                />
              ) : vidFile ? (
                <video
                  src={buildAuthedDownloadUrl(vidFile.url)}
                  muted
                  preload="metadata"
                  style={{ width: '100%', height: '100%', objectFit: 'cover' }}
                />
              ) : isVideo ? (
                <VideoCameraOutlined
                  style={{
                    fontSize: 22,
                    color: 'var(--ant-color-text-tertiary)',
                  }}
                />
              ) : (
                <FileImageOutlined
                  style={{
                    fontSize: 22,
                    color: 'var(--ant-color-text-tertiary)',
                  }}
                />
              )}
              {isVideo && vidFile && (
                <PlayCircleFilled
                  style={{
                    position: 'absolute',
                    color: 'rgba(255,255,255,0.9)',
                    fontSize: 20,
                  }}
                />
              )}
            </div>
            <div style={{ minWidth: 0 }}>
              <a
                onClick={() => openDetailDrawer(r)}
                style={{ fontWeight: 600, display: 'block' }}
              >
                {r.title}
              </a>
              <Space size={4} wrap>
                <Text type="secondary" style={{ fontSize: 12 }}>
                  {r.itemCode}
                </Text>
                {r.channel && <Tag style={{ margin: 0 }}>{r.channel}</Tag>}
              </Space>
            </div>
          </Flex>
        );
      },
    },
    {
      title: '绑定京东 SKU / 商品',
      key: 'sku',
      width: 210,
      render: (_, r) => (
        <div>
          <div>
            {r.skuId ? (
              <Text code>{r.skuId}</Text>
            ) : (
              <Text type="secondary">-</Text>
            )}
            {r.category ? (
              <Tag color="geekblue" style={{ marginLeft: 6 }}>
                {r.category}
              </Tag>
            ) : null}
          </div>
          {r.productUrl ? (
            <a
              href={r.productUrl}
              target="_blank"
              rel="noreferrer"
              style={{ fontSize: 12 }}
            >
              {r.productName || '查看京东商品页'}
            </a>
          ) : (
            <Text type="secondary" style={{ fontSize: 12 }}>
              {r.productName || '-'}
            </Text>
          )}
        </div>
      ),
    },
    {
      title: isVideo ? '成片规格 / 体积' : '图片素材 / 体积',
      key: 'media',
      width: 155,
      render: (_, r) => (
        <div>
          <div>
            <Tag color={r.mediaCount > 0 ? 'blue' : 'default'}>
              {isVideo
                ? `${r.mediaCount} 个媒体文件`
                : `${r.mediaCount} 张实拍图`}
            </Tag>
          </div>
          <Text type="secondary" style={{ fontSize: 12 }}>
            {isVideo
              ? `${formatDuration(r.durationSec)}${r.aspectRatio ? ` · ${r.aspectRatio}` : ''}`
              : formatBytes(r.totalSize)}
          </Text>
        </div>
      ),
    },
    {
      title: '质检状态',
      key: 'audit',
      width: 150,
      render: (_, r) => {
        const m = getAuditMeta(r.auditStatus);
        return (
          <div>
            <Tag color={m.color}>{m.label}</Tag>
            {r.auditNote && (
              <div
                style={{
                  fontSize: 12,
                  color: 'var(--ant-color-text-secondary)',
                  marginTop: 2,
                }}
              >
                {r.auditNote}
              </div>
            )}
          </div>
        );
      },
    },
    {
      title: '外投上线',
      key: 'online',
      width: 150,
      render: (_, r) =>
        access.canAuditData ? (
          <Space size={6}>
            <Switch
              size="small"
              checked={r.publishedOnline}
              disabled={r.auditStatus !== 'approved'}
              checkedChildren="已外投"
              unCheckedChildren="待外投"
              onChange={(checked) => void handleToggleOnline(r, checked)}
            />
          </Space>
        ) : (
          <Badge
            status={r.publishedOnline ? 'success' : 'default'}
            text={r.publishedOnline ? '已外投上线' : '未外投'}
          />
        ),
    },
    {
      title: '归属机构 / 提报人',
      key: 'uploader',
      width: 170,
      render: (_, r) => (
        <div>
          <div style={{ fontWeight: 500 }}>
            {r.orgName ? `${r.orgName} · ` : ''}
            {r.uploaderName || '-'}
          </div>
          <Text type="secondary" style={{ fontSize: 12 }}>
            {dayjs(r.updatedAt).format('YYYY-MM-DD HH:mm')}
          </Text>
        </div>
      ),
    },
    {
      title: '操作',
      key: 'actions',
      width: 175,
      fixed: 'right',
      render: (_, r) => (
        <Space size={10}>
          <a onClick={() => openDetailDrawer(r)}>预览</a>
          {access.canUploadData && (
            <a onClick={() => openEditDrawer(r)}>编辑</a>
          )}
          {access.canDeleteData && (
            <Popconfirm
              title={`确认删除「${r.title}」及其已上传媒体文件？`}
              onConfirm={async () => {
                await jdApi.deleteJdItem(bizType, r.id);
                message.success('已删除内容及磁盘素材');
                await refreshAll();
              }}
            >
              <a style={{ color: 'var(--ant-red-7)' }}>删除</a>
            </Popconfirm>
          )}
        </Space>
      ),
    },
  ];

  return (
    <div style={{ padding: '4px 0 24px' }}>
      {!access.isSupplier && access.canAuditData && (
        <JdWorkOrderModal
          open={workOrderOpen}
          onClose={() => setWorkOrderOpen(false)}
          bizLine={bizLine}
          orgs={orgs.map((o) => ({ id: o.id, name: o.name }))}
        />
      )}
      <Card
        variant="outlined"
        style={{ marginBottom: 16, borderRadius: 12 }}
        styles={{ body: { padding: '14px 18px' } }}
      >
        <Flex
          justify="space-between"
          align="center"
          wrap="wrap"
          gap={12}
          style={{ marginBottom: 12 }}
        >
          <FilterTabs<StatusTrackKey>
            value={track}
            showCounts
            items={statusPills.map((p) => ({
              key: p.key,
              label: p.label,
              count: p.count,
            }))}
            onChange={(nextKey) => setTrack(nextKey)}
          />

          <Space wrap size={8}>
            {access.canUploadData && (
              <>
                <Button
                  type={access.isSupplier ? 'primary' : 'default'}
                  style={{ height: 36, borderRadius: 9 }}
                  onClick={openCreateDrawer}
                >
                  {isVideo ? '上传短视频成片' : '上传图文稿件'}
                </Button>
                <Button
                  style={{ height: 36, borderRadius: 9 }}
                  onClick={() => {
                    setImportFile(null);
                    setImportOpen(true);
                  }}
                >
                  批量导入
                </Button>
              </>
            )}
            {access.canAuditData && (
              <Button
                color="green"
                variant="solid"
                style={{ height: 36, borderRadius: 9 }}
                onClick={() => history.push(auditRoute)}
              >
                质检
                {summary?.pending !== undefined && (
                  <Badge
                    count={summary.pending}
                    overflowCount={9999}
                    style={{
                      marginLeft: 6,
                      backgroundColor: 'var(--ant-green-1)',
                      color: 'var(--ant-green-8)',
                      fontWeight: 700,
                    }}
                  />
                )}
              </Button>
            )}
            {!access.isSupplier && access.canAuditData && (
              <Button
                style={{ height: 36, borderRadius: 9 }}
                onClick={() => setWorkOrderOpen(true)}
              >
                批量工单派发
              </Button>
            )}
            <Button
              style={{ height: 36, borderRadius: 9 }}
              onClick={() => void handleExportZip()}
            >
              打包过审 ZIP
            </Button>
            <Button
              style={{ height: 36, borderRadius: 9 }}
              onClick={() => void handleExport()}
            >
              导出台账
            </Button>
          </Space>
        </Flex>

        <Flex
          justify="space-between"
          align="center"
          wrap="wrap"
          gap={10}
          style={{
            paddingTop: 12,
            borderTop: '1px solid var(--ant-color-border-secondary)',
          }}
        >
          <Space wrap size={8}>
            <Input.Search
              allowClear
              style={{ width: 220 }}
              placeholder="搜编号 / SKU / 标题 / 提报人"
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              onSearch={(v) => setKeyword(v)}
            />
            <Select
              value={channelFilter}
              onChange={setChannelFilter}
              style={{ width: 145 }}
              options={[
                { label: '全部投放阵地', value: 'ALL' },
                ...channelOptions.map((c) => ({ label: c, value: c })),
              ]}
            />
            {!access.isSupplier && (
              <Select
                value={orgFilter}
                onChange={setOrgFilter}
                style={{ width: 155 }}
                options={[
                  { label: '全部合作机构', value: 0 },
                  ...orgs.map((o) => ({ label: o.name, value: o.id })),
                ]}
              />
            )}
            {(track !== 'ALL' ||
              channelFilter !== 'ALL' ||
              orgFilter > 0 ||
              keyword) && (
              <Button
                onClick={() => {
                  setTrack('ALL');
                  setChannelFilter('ALL');
                  setOrgFilter(0);
                  setKeyword('');
                }}
              >
                重置
              </Button>
            )}
          </Space>

          <Space wrap size={8}>
            <Text type="secondary" style={{ fontSize: 13 }}>
              共 <b>{items.length.toLocaleString()}</b> 条（{bizTitle}）
            </Text>
            <Button
              icon={<ReloadOutlined />}
              style={{ height: 34, borderRadius: 8 }}
              onClick={() => void refreshAll()}
            />
            <Segmented
              value={viewMode}
              onChange={(v) => setViewMode(v as 'card' | 'table')}
              options={[
                {
                  value: 'table',
                  label: '台账',
                },
                {
                  value: 'card',
                  label: '卡片',
                },
              ]}
            />
          </Space>
        </Flex>
      </Card>

      <Card variant="outlined" style={{ borderRadius: 12 }}>
        {viewMode === 'table' ? (
          <Table<JdContentItem>
            rowKey="id"
            loading={isLoading}
            columns={columns}
            dataSource={items}
            scroll={{ x: 1260 }}
            pagination={{ pageSize: 10 }}
          />
        ) : items.length === 0 ? (
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description={
              isVideo
                ? '当前筛选条件下暂无短视频成片，点击右上角「上传短视频成片」开始录入'
                : '当前筛选条件下暂无种草图文稿件，点击右上角「上传图文稿件」开始录入'
            }
          />
        ) : (
          <Row gutter={[16, 16]}>
            {items.map((item) => {
              const imgUrl = getPrimaryImage(item);
              const vidFile = getPrimaryVideo(item);
              const auditMeta = getAuditMeta(item.auditStatus);
              return (
                <Col xs={24} sm={12} md={8} xl={6} key={item.id}>
                  <Card
                    hoverable
                    variant="outlined"
                    styles={{ body: { padding: 14 } }}
                    cover={
                      <div
                        onClick={() => openDetailDrawer(item)}
                        style={{
                          height: 186,
                          background: isVideo
                            ? '#141414'
                            : 'var(--ant-color-fill-tertiary)',
                          position: 'relative',
                          overflow: 'hidden',
                          display: 'flex',
                          alignItems: 'center',
                          justifyContent: 'center',
                          cursor: 'pointer',
                        }}
                      >
                        {imgUrl ? (
                          <img
                            src={buildAuthedDownloadUrl(imgUrl)}
                            alt={item.title}
                            style={{
                              width: '100%',
                              height: '100%',
                              objectFit: 'cover',
                            }}
                          />
                        ) : vidFile ? (
                          <video
                            src={buildAuthedDownloadUrl(vidFile.url)}
                            muted
                            preload="metadata"
                            style={{
                              width: '100%',
                              height: '100%',
                              objectFit: 'cover',
                            }}
                          />
                        ) : (
                          <Flex
                            vertical
                            align="center"
                            gap={6}
                            style={{
                              color: isVideo
                                ? 'rgba(255,255,255,0.55)'
                                : 'var(--ant-color-text-secondary)',
                            }}
                          >
                            {isVideo ? (
                              <VideoCameraOutlined style={{ fontSize: 30 }} />
                            ) : (
                              <FileImageOutlined style={{ fontSize: 30 }} />
                            )}
                            <span style={{ fontSize: 12 }}>
                              {isVideo ? '待上传视频成片' : '待补充实拍图片'}
                            </span>
                          </Flex>
                        )}

                        {isVideo && vidFile && (
                          <PlayCircleFilled
                            style={{
                              position: 'absolute',
                              fontSize: 38,
                              color: 'rgba(255,255,255,0.88)',
                            }}
                          />
                        )}

                        <div
                          style={{
                            position: 'absolute',
                            top: 8,
                            left: 8,
                            display: 'flex',
                            gap: 4,
                          }}
                        >
                          <Tag color={auditMeta.color} style={{ margin: 0 }}>
                            {auditMeta.label}
                          </Tag>
                          {item.publishedOnline && (
                            <Tag color="red" style={{ margin: 0 }}>
                              已外投
                            </Tag>
                          )}
                        </div>

                        <div
                          style={{
                            position: 'absolute',
                            bottom: 8,
                            right: 8,
                            background: 'rgba(0,0,0,0.65)',
                            color: '#fff',
                            padding: '2px 8px',
                            borderRadius: 6,
                            fontSize: 12,
                          }}
                        >
                          {isVideo
                            ? `${formatDuration(item.durationSec)}${item.aspectRatio ? ` · ${item.aspectRatio}` : ''}`
                            : `${item.mediaCount} 张图`}
                        </div>
                      </div>
                    }
                  >
                    <div
                      onClick={() => openDetailDrawer(item)}
                      style={{
                        fontWeight: 600,
                        fontSize: 14,
                        marginBottom: 6,
                        whiteSpace: 'nowrap',
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        cursor: 'pointer',
                      }}
                    >
                      {item.title}
                    </div>

                    <Space size={[4, 4]} wrap style={{ marginBottom: 8 }}>
                      {item.channel && (
                        <Tag color="red" style={{ margin: 0 }}>
                          {item.channel}
                        </Tag>
                      )}
                      {item.category && (
                        <Tag style={{ margin: 0 }}>{item.category}</Tag>
                      )}
                      {item.skuId && (
                        <Tag color="geekblue" style={{ margin: 0 }}>
                          SKU: {item.skuId}
                        </Tag>
                      )}
                    </Space>

                    <Paragraph
                      type="secondary"
                      ellipsis={{ rows: 2 }}
                      style={{ fontSize: 12, minHeight: 38, marginBottom: 10 }}
                    >
                      {item.bodyText || item.productName || '暂无正文描述'}
                    </Paragraph>

                    <Flex
                      justify="space-between"
                      align="center"
                      style={{
                        borderTop:
                          '1px solid var(--ant-color-border-secondary)',
                        paddingTop: 8,
                        fontSize: 12,
                      }}
                    >
                      <Text type="secondary">{item.uploaderName || '-'}</Text>
                      <Space size={10}>
                        <a onClick={() => openDetailDrawer(item)}>预览</a>
                        {access.canUploadData && (
                          <a onClick={() => openEditDrawer(item)}>编辑</a>
                        )}
                      </Space>
                    </Flex>
                  </Card>
                </Col>
              );
            })}
          </Row>
        )}
      </Card>

      {/* 新建 / 编辑抽屉 */}
      <Drawer
        title={
          editing
            ? `编辑${isVideo ? '短视频' : '图文'}档案：${editing.itemCode}`
            : isVideo
              ? '上传京东带货短视频成片'
              : '上传京东种草图文稿件'
        }
        size={680}
        open={formOpen}
        onClose={() => setFormOpen(false)}
        destroyOnHidden
        extra={
          <Space>
            <Button onClick={() => setFormOpen(false)}>取消</Button>
            <Button
              type="primary"
              loading={saving}
              onClick={() => void handleSubmitForm()}
            >
              保存提交
            </Button>
          </Space>
        }
      >
        <Form form={form} layout="vertical">
          <Row gutter={12}>
            <Col span={10}>
              <Form.Item name="skuId" label="绑定京东 SKU 编号">
                <Input allowClear />
              </Form.Item>
            </Col>
            <Col span={14}>
              <Form.Item name="productName" label="关联京东商品名称">
                <Input allowClear />
              </Form.Item>
            </Col>
          </Row>

          <Row gutter={12}>
            <Col span={12}>
              <Form.Item
                name="category"
                label="商品一级类目"
                rules={[{ required: true, message: '请选择商品类目' }]}
              >
                <Select
                  options={CATEGORY_OPTIONS.map((c) => ({
                    label: c,
                    value: c,
                  }))}
                />
              </Form.Item>
            </Col>
            <Col span={12}>
              <Form.Item
                name="channel"
                label="京东投放阵地"
                rules={[{ required: true, message: '请选择投放阵地' }]}
              >
                <Select
                  options={channelOptions.map((c) => ({
                    label: c,
                    value: c,
                  }))}
                />
              </Form.Item>
            </Col>
          </Row>

          <Form.Item name="productUrl" label="京东商详页链接（选填）">
            <Input allowClear />
          </Form.Item>

          <Form.Item
            name="title"
            label={isVideo ? '短视频标题' : '种草图文标题'}
            rules={[{ required: true, message: '请填写内容标题' }]}
          >
            <Input maxLength={100} showCount />
          </Form.Item>

          {isVideo && (
            <Row gutter={12}>
              <Col span={12}>
                <Form.Item name="durationSec" label="视频成片时长（秒）">
                  <InputNumber min={0} max={3600} style={{ width: '100%' }} />
                </Form.Item>
              </Col>
              <Col span={12}>
                <Form.Item name="aspectRatio" label="视频画幅比例">
                  <Select
                    options={ASPECT_OPTIONS.map((a) => ({
                      label: a,
                      value: a,
                    }))}
                  />
                </Form.Item>
              </Col>
            </Row>
          )}

          <Form.Item
            name="bodyText"
            label={isVideo ? '短视频分镜与口播脚本' : '种草正文内容'}
          >
            <Input.TextArea rows={6} showCount maxLength={5000} />
          </Form.Item>

          {isVideo && (
            <Form.Item label="视频封面图上传（选填，支持 JPG/PNG/WEBP）">
              <Upload
                accept=".jpg,.jpeg,.png,.webp"
                maxCount={1}
                fileList={coverFileList}
                beforeUpload={() => false}
                onChange={({ fileList }) => setCoverFileList(fileList)}
              >
                <Button>选择视频封面图</Button>
              </Upload>
            </Form.Item>
          )}

          <Form.Item
            label={
              isVideo
                ? '上传短视频成片文件（支持 MP4 / MOV / WEBM 流式预览）'
                : '上传种草实拍多图（支持多选 JPG / PNG / WEBP）'
            }
          >
            {editing && editing.mediaCount > 0 && (
              <div style={{ marginBottom: 8 }}>
                <Checkbox
                  checked={replaceMedia}
                  onChange={(e) => setReplaceMedia(e.target.checked)}
                >
                  替换当前已上传的 {editing.mediaCount}{' '}
                  个媒体文件（不勾选则追加新文件）
                </Checkbox>
              </div>
            )}
            <Upload.Dragger
              multiple
              accept={
                isVideo ? '.mp4,.mov,.webm,.m4v' : '.jpg,.jpeg,.png,.webp,.gif'
              }
              fileList={mediaFileList}
              beforeUpload={() => false}
              onChange={({ fileList }) => setMediaFileList(fileList)}
            >
              <p className="ant-upload-drag-icon">
                <InboxOutlined />
              </p>
              <p className="ant-upload-text">
                {isVideo
                  ? '点击或拖拽短视频成片文件到此区域'
                  : '点击或拖拽多张商品实拍图到此区域'}
              </p>
              <p className="ant-upload-hint">
                {isVideo
                  ? '上传后支持在线流式播放与质检审核'
                  : '上传后支持多图灯箱缩放预览与质检核验'}
              </p>
            </Upload.Dragger>
          </Form.Item>

          <Form.Item name="onlineContentId" label="京东线上内容 ID（回填选填）">
            <Input allowClear />
          </Form.Item>
        </Form>
      </Drawer>

      {/* 在线预览与外投状态抽屉 */}
      <Drawer
        title={
          detailItem
            ? `${isVideo ? '短视频成片预览' : '种草图文详情'} · ${detailItem.itemCode}`
            : '内容预览'
        }
        size={760}
        open={Boolean(detailItem)}
        onClose={() => setDetailItem(null)}
        destroyOnHidden
      >
        {detailItem && (
          <Flex vertical gap={16}>
            {/* 媒体预览区：图文多图灯箱 / 视频流式播放器 */}
            {isVideo ? (
              <Card
                size="small"
                variant="outlined"
                title="短视频成片在线流式播放"
              >
                {(() => {
                  const videos = (detailItem.mediaFiles || []).filter((f) =>
                    f.mimeType.startsWith('video/'),
                  );
                  const currentUrl = activeVideoUrl || videos[0]?.url || '';
                  if (!currentUrl) {
                    return (
                      <Empty
                        image={Empty.PRESENTED_IMAGE_SIMPLE}
                        description="该记录暂未上传视频文件"
                      />
                    );
                  }
                  return (
                    <div>
                      <video
                        key={currentUrl}
                        controls
                        preload="metadata"
                        poster={
                          detailItem.coverUrl
                            ? buildAuthedDownloadUrl(detailItem.coverUrl)
                            : undefined
                        }
                        src={buildAuthedDownloadUrl(currentUrl)}
                        style={{
                          width: '100%',
                          maxHeight: 420,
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
                      {videos.length > 1 && (
                        <Space wrap style={{ marginTop: 10 }}>
                          {videos.map((vf) => (
                            <Button
                              key={vf.storedName}
                              size="small"
                              type={
                                currentUrl === vf.url ? 'primary' : 'default'
                              }
                              onClick={() => setActiveVideoUrl(vf.url)}
                            >
                              {vf.name} ({formatBytes(vf.size)})
                            </Button>
                          ))}
                        </Space>
                      )}
                    </div>
                  );
                })()}
              </Card>
            ) : (
              <Card
                size="small"
                variant="outlined"
                title={`种草实拍图集 (${detailItem.mediaFiles?.length || 0} 张)`}
              >
                {!detailItem.mediaFiles?.length ? (
                  <Empty
                    image={Empty.PRESENTED_IMAGE_SIMPLE}
                    description="该记录暂未上传实拍图片"
                  />
                ) : (
                  <Image.PreviewGroup>
                    <Space size={10} wrap>
                      {detailItem.mediaFiles.map((mf) => (
                        <div
                          key={mf.storedName}
                          style={{ textAlign: 'center' }}
                        >
                          <Image
                            width={132}
                            height={132}
                            src={buildAuthedDownloadUrl(mf.url)}
                            alt={mf.name}
                            style={{ objectFit: 'cover', borderRadius: 8 }}
                          />
                          <div
                            style={{
                              fontSize: 11,
                              color: 'var(--ant-color-text-secondary)',
                              maxWidth: 132,
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                              whiteSpace: 'nowrap',
                            }}
                          >
                            {mf.name}
                          </div>
                        </div>
                      ))}
                    </Space>
                  </Image.PreviewGroup>
                )}
              </Card>
            )}

            {/* 基础信息与质检状态 */}
            <Descriptions bordered size="small" column={2}>
              <Descriptions.Item label="内容标题" span={2}>
                <Text strong>{detailItem.title}</Text>
              </Descriptions.Item>
              <Descriptions.Item label="京东 SKU">
                {detailItem.skuId || '-'}
              </Descriptions.Item>
              <Descriptions.Item label="投放阵地 / 类目">
                {detailItem.channel || '-'} · {detailItem.category || '-'}
              </Descriptions.Item>
              <Descriptions.Item label="商品名称" span={2}>
                {detailItem.productUrl ? (
                  <a
                    href={detailItem.productUrl}
                    target="_blank"
                    rel="noreferrer"
                  >
                    {detailItem.productName || detailItem.productUrl}
                  </a>
                ) : (
                  detailItem.productName || '-'
                )}
              </Descriptions.Item>
              {isVideo && (
                <>
                  <Descriptions.Item label="成片时长">
                    {formatDuration(detailItem.durationSec)}
                  </Descriptions.Item>
                  <Descriptions.Item label="画面比例">
                    {detailItem.aspectRatio || '-'}
                  </Descriptions.Item>
                </>
              )}
              <Descriptions.Item label="质检状态">
                <Tag color={getAuditMeta(detailItem.auditStatus).color}>
                  {getAuditMeta(detailItem.auditStatus).label}
                </Tag>
              </Descriptions.Item>
              <Descriptions.Item label="质检人 / 意见">
                {detailItem.auditorName || '-'}{' '}
                {detailItem.auditNote ? `（${detailItem.auditNote}）` : ''}
              </Descriptions.Item>
            </Descriptions>

            {/* 正文 / 脚本卡片 */}
            <Card
              size="small"
              variant="outlined"
              title={isVideo ? '短视频分镜与口播脚本' : '种草图文正文'}
              extra={
                detailItem.bodyText ? (
                  <Button
                    size="small"
                    onClick={() => {
                      void navigator.clipboard.writeText(detailItem.bodyText);
                      message.success('正文已复制到剪贴板');
                    }}
                  >
                    一键复制文本
                  </Button>
                ) : null
              }
            >
              <div
                style={{
                  whiteSpace: 'pre-wrap',
                  lineHeight: 1.75,
                  fontSize: 13.5,
                  maxHeight: 260,
                  overflowY: 'auto',
                }}
              >
                {detailItem.bodyText || '暂无文本内容'}
              </div>
            </Card>

            {/* 质检快捷操作与外投回填 */}
            {access.canAuditData && (
              <Card
                size="small"
                variant="outlined"
                title="质检快捷操作与京东外投回填"
              >
                <Flex
                  justify="space-between"
                  align="center"
                  wrap="wrap"
                  gap={12}
                >
                  <Space>
                    <Button
                      type={
                        detailItem.auditStatus === 'approved'
                          ? 'primary'
                          : 'default'
                      }
                      onClick={async () => {
                        const updated = await jdApi.auditJdItem(
                          bizType,
                          detailItem.id,
                          'approved',
                        );
                        setDetailItem(updated);
                        message.success('已标记为质检通过');
                        await refreshAll();
                      }}
                    >
                      质检通过
                    </Button>
                    <Button
                      danger
                      onClick={async () => {
                        const updated = await jdApi.auditJdItem(
                          bizType,
                          detailItem.id,
                          'rejected',
                          '素材或文案需返修重提',
                        );
                        setDetailItem(updated);
                        message.warning('已驳回该条内容');
                        await refreshAll();
                      }}
                    >
                      质检驳回
                    </Button>
                  </Space>

                  <Space>
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      线上ID：
                    </Text>
                    <Input
                      style={{ width: 155 }}
                      value={onlineIdDraft}
                      onChange={(e) => setOnlineIdDraft(e.target.value)}
                    />
                    <Switch
                      checked={detailItem.publishedOnline}
                      disabled={detailItem.auditStatus !== 'approved'}
                      checkedChildren="已外投上线"
                      unCheckedChildren="未上线"
                      onChange={(checked) =>
                        void handleToggleOnline(
                          detailItem,
                          checked,
                          onlineIdDraft,
                        )
                      }
                    />
                  </Space>
                </Flex>
              </Card>
            )}
          </Flex>
        )}
      </Drawer>

      {/* Excel 批量导入弹窗 */}
      <Modal
        centered
        width={560}
        title={`Excel 批量导入${isVideo ? '短视频脚本台账' : '种草图文稿件'}`}
        open={importOpen}
        confirmLoading={importing}
        destroyOnHidden
        onCancel={() => setImportOpen(false)}
        onOk={async () => {
          if (!importFile) {
            message.warning('请先选择需要上传的 .xlsx 文件');
            return;
          }
          setImporting(true);
          try {
            const res = await jdApi.importJdWorkbook(bizType, importFile);
            message.success(
              `批量导入完成：成功入库 ${res.imported} 条，跳过空行 ${res.skipped} 条`,
            );
            setImportOpen(false);
            await refreshAll();
          } finally {
            setImporting(false);
          }
        }}
      >
        <Flex vertical gap={12}>
          <Space>
            <Text type="secondary">请使用标准列头模板填写后导入：</Text>
            <Button
              size="small"
              onClick={() =>
                void downloadWithAuth(
                  `/api/jd/${bizType}/template.xlsx`,
                  `京东${isVideo ? '短视频' : '图文'}导入模板.xlsx`,
                )
              }
            >
              下载标准模板
            </Button>
          </Space>
          <Upload.Dragger
            accept=".xlsx"
            maxCount={1}
            beforeUpload={(file) => {
              setImportFile(file);
              return false;
            }}
            onRemove={() => setImportFile(null)}
          >
            <p className="ant-upload-drag-icon">
              <InboxOutlined />
            </p>
            <p className="ant-upload-text">点击或拖拽 .xlsx 工作簿到此区域</p>
          </Upload.Dragger>
        </Flex>
      </Modal>
    </div>
  );
};

export default JdWorkspace;
