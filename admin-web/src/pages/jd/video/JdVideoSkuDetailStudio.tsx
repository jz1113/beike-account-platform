import {
  ArrowLeftOutlined,
  CheckOutlined,
  FilterOutlined,
  LeftOutlined,
  LinkOutlined,
  PictureOutlined,
  PlayCircleOutlined,
  ReloadOutlined,
  RightOutlined,
  UploadOutlined,
  VideoCameraAddOutlined,
} from '@ant-design/icons';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history, useSearchParams } from '@umijs/max';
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
  Radio,
  Row,
  Select,
  Space,
  Spin,
  Switch,
  Tag,
  Typography,
  Upload,
} from 'antd';
import React, { useEffect, useRef, useState } from 'react';
import { buildJdImageUrl, jdApi } from '@/services/manage/jd';
import type {
  JdContentItem,
  JdFilteredImageEntry,
  JdSkuPoolDetailResponse,
  JdVideoJobItem,
} from '@/services/manage/types';
import { partitionCollectedImages } from '../graphic/JdGraphicSplitView';
import { JD_IMAGE_FALLBACK_DATA_URI } from '../graphic/JdSafeImage';
import { buildCleanJdSpecRows } from '../graphic/jdSkuSpecCleaner';
import JdVideoPreviewRemuxDrawer from './JdVideoPreviewRemuxDrawer';

const { Text, Title } = Typography;

export const JdVideoSkuDetailStudio: React.FC = () => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();

  const idParam = searchParams.get('id') || '';
  const assignDateParam = searchParams.get('assignDate') || '';
  const fromSalvage = searchParams.get('from') === 'salvage';

  const [filtering, setFiltering] = useState(false);
  const [savingFilter, setSavingFilter] = useState(false);
  const [genMvLoading, setGenMvLoading] = useState(false);
  const [collecting, setCollecting] = useState(false);
  const [genVideoSlot, setGenVideoSlot] = useState<number>(0);
  const [resumingJobId, setResumingJobId] = useState<number>(0);

  const [audioMode, setAudioMode] = useState<'voiceover' | 'ambient_bgm'>(
    'voiceover',
  );
  const [voicePoolId, setVoicePoolId] = useState<string>('');
  const [autoMultiview, setAutoMultiview] = useState<boolean>(true);
  const [selectedKeptUrls, setSelectedKeptUrls] = useState<Set<string>>(
    new Set(),
  );
  const [previewItem, setPreviewItem] = useState<JdContentItem | null>(null);

  const {
    data: detail,
    isLoading,
    refetch,
  } = useQuery<JdSkuPoolDetailResponse>({
    queryKey: ['jd-video-sku-detail', idParam, assignDateParam],
    queryFn: () =>
      jdApi.getJdVideoSkuDetail(idParam, {
        assignDate: assignDateParam || undefined,
      }),
    enabled: Boolean(idParam),
  });

  const { data: voicePoolRes } = useQuery({
    queryKey: ['jd-video-voice-pool'],
    queryFn: () => jdApi.getJdVideoVoicePool(),
  });

  const { data: skuJobs = [] } = useQuery<JdVideoJobItem[]>({
    queryKey: ['jd-video-jobs', 'sku', detail?.item?.id ?? 0],
    queryFn: () =>
      jdApi.listJdVideoJobs({ skuPoolId: detail?.item?.id, limit: 20 }),
    enabled: Boolean(detail?.item?.id),
    refetchInterval: (q) => {
      const list = q.state.data || [];
      return list.some(
        (j) => j.status !== 'SUCCEEDED' && j.status !== 'FAILED',
      )
        ? 3000
        : 12000;
    },
  });

  const sku = detail?.item;
  const personas = voicePoolRes?.personas || [];
  const lastInitSkuIdRef = useRef<number>(0);

  useEffect(() => {
    if (!sku) {
      lastInitSkuIdRef.current = 0;
      return;
    }
    if (lastInitSkuIdRef.current === sku.id) return;
    lastInitSkuIdRef.current = sku.id;
    const part = partitionCollectedImages(sku);
    setSelectedKeptUrls(new Set(part.kept.map((it) => it.url)));
  }, [sku]);

  const navigateSku = (targetId: number) => {
    if (!targetId) return;
    const next = new URLSearchParams(searchParams);
    next.set('id', String(targetId));
    setSearchParams(next);
  };

  const refreshDetail = async () => {
    await Promise.all([
      refetch(),
      queryClient.invalidateQueries({ queryKey: ['jd-video-skus'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-video-production-skus'] }),
      queryClient.invalidateQueries({ queryKey: ['jd-video-salvage-skus'] }),
    ]);
  };

  if (isLoading && !sku) {
    return (
      <Card style={{ borderRadius: 12 }}>
        <Flex justify="center" align="center" style={{ padding: 64 }}>
          <Spin size="large" />
        </Flex>
      </Card>
    );
  }

  if (!sku) {
    return (
      <Card style={{ borderRadius: 12 }}>
        <Empty description="未找到该视频 SKU 记录（请确认其归属独立视频池）">
          <Button onClick={() => history.push('/jd/video')}>
            返回京东视频工作台
          </Button>
        </Empty>
      </Card>
    );
  }

  const allCandidates = Array.from(
    new Set([
      ...(sku.mainImages || []),
      ...(sku.skuImages || []),
      ...(sku.detailImages || []),
      ...(sku.imageFilter?.entries?.map((e) => e.url) || []),
    ]),
  ).filter(Boolean);

  const specRows = buildCleanJdSpecRows(sku.props, {
    brand: sku.brand,
    skuId: sku.skuId,
    catL1: sku.catL1,
    catL2: sku.catL2,
    catL3: sku.catL3,
  }).rows.slice(0, 12);

  const handleToggleImg = (url: string) => {
    setSelectedKeptUrls((prev) => {
      const next = new Set(prev);
      if (next.has(url)) next.delete(url);
      else next.add(url);
      return next;
    });
  };

  const handleSaveManualImages = async () => {
    if (selectedKeptUrls.size === 0) {
      message.warning('请至少勾选 1 张有效商品图');
      return;
    }
    setSavingFilter(true);
    try {
      const entries: JdFilteredImageEntry[] = allCandidates.map((u) => ({
        url: u,
        status: selectedKeptUrls.has(u) ? 'kept' : 'rejected',
      }));
      await jdApi.updateJdVideoSkuImageFilter(sku.id, { entries });
      message.success('已保存选图并放行进入视频制作池');
      await refreshDetail();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '保存选图失败');
    } finally {
      setSavingFilter(false);
    }
  };

  const handleAiFilter = async () => {
    setFiltering(true);
    try {
      const res = await jdApi.filterJdVideoSkuImages(sku.id, { mode: 'ai' });
      message.success(
        `AI 筛图完成：保留 ${res.keptCount} 张，清理 ${res.rejectedCount} 张杂图`,
      );
      await refreshDetail();
    } catch (err) {
      message.error(err instanceof Error ? err.message : 'AI 筛图失败');
    } finally {
      setFiltering(false);
    }
  };

  const handleGenerateMultiview = async () => {
    setGenMvLoading(true);
    try {
      await jdApi.generateJdVideoSkuMultiview(sku.id, { labelMode: 'none' });
      message.success('16:9 无字多视图净板生成成功');
      await refreshDetail();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '生成多视图失败');
    } finally {
      setGenMvLoading(false);
    }
  };

  const handleGenerateSlotVideo = async (slotIndex: number) => {
    setGenVideoSlot(slotIndex);
    try {
      const job = await jdApi.generateJdSkuVideo(sku.id, {
        slotIndex,
        audioMode,
        voicePoolId: voicePoolId || undefined,
        autoMultiview,
      });
      message.success(
        `已提交槽位 ${slotIndex} 的 15s 种草视频任务（${job.jobCode}）`,
      );
      void queryClient.invalidateQueries({ queryKey: ['jd-video-jobs'] });
      await refreshDetail();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '提交视频生成失败');
    } finally {
      setGenVideoSlot(0);
    }
  };

  const handleResumeSlotJob = async (job: JdVideoJobItem) => {
    setResumingJobId(job.id);
    try {
      const resumed = await jdApi.generateJdSkuVideo(sku.id, {
        slotIndex: job.slotIndex || 1,
        audioMode:
          job.audioMode === 'ambient_bgm' ? 'ambient_bgm' : audioMode,
        voicePoolId: job.voicePoolId || voicePoolId || undefined,
        autoMultiview,
        resumeJobId: job.id,
      });
      message.success(
        `已发起槽位 ${job.slotIndex} 断点续跑（${resumed.jobCode || job.jobCode}，免重复扣费）`,
      );
      void queryClient.invalidateQueries({ queryKey: ['jd-video-jobs'] });
      await refreshDetail();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '断点续跑提交失败');
    } finally {
      setResumingJobId(0);
    }
  };

  const slotsArray = Array.from(
    { length: Math.max(1, sku.maxCount || 5) },
    (_, i) => i + 1,
  );

  return (
    <Flex vertical gap={14}>
      {/* 顶部导航条（对称图文详情页） */}
      <Card
        size="small"
        variant="outlined"
        style={{ borderRadius: 12 }}
        styles={{ body: { padding: '10px 16px' } }}
      >
        <Flex justify="space-between" align="center" wrap="wrap" gap={10}>
          <Space size={10} wrap>
            <Button
              icon={<ArrowLeftOutlined />}
              onClick={() =>
                history.push(
                  fromSalvage ? '/jd/video?tab=salvage' : '/jd/video?tab=production',
                )
              }
            >
              返回列表
            </Button>
            <Title level={5} style={{ margin: 0 }}>
              {sku.collectedTitle || sku.skuName}
            </Title>
            <Tag>{sku.skuId}</Tag>
            <Tag color="blue">视频独立 SKU</Tag>
            {sku.catL3 && <Tag color="geekblue">{sku.catL3}</Tag>}
          </Space>
          <Space size={8}>
            <Text type="secondary" style={{ fontSize: 12.5 }}>
              {detail?.position} / {detail?.total}
            </Text>
            <Button
              size="small"
              icon={<LeftOutlined />}
              disabled={!detail?.prevId}
              onClick={() => navigateSku(detail?.prevId ?? 0)}
            >
              上一款
            </Button>
            <Button
              size="small"
              icon={<RightOutlined />}
              disabled={!detail?.nextId}
              onClick={() => navigateSku(detail?.nextId ?? 0)}
            >
              下一款
            </Button>
            <Button
              size="small"
              icon={<ReloadOutlined />}
              onClick={() => void refreshDetail()}
            />
          </Space>
        </Flex>
      </Card>

      <Row gutter={14}>
        {/* 左栏：商详锚点 + 选图回捞画廊 + 16:9 无字多视图净板 */}
        <Col xs={24} lg={13}>
          <Flex vertical gap={14}>
            <Card
              size="small"
              variant="outlined"
              style={{ borderRadius: 12 }}
              title="商品参考图画廊与 AI 同款筛图"
              extra={
                <Space wrap size={6}>
                  <Button
                    size="small"
                    loading={collecting}
                    onClick={async () => {
                      setCollecting(true);
                      try {
                        await jdApi.collectJdVideoSku(sku.id, true);
                        message.success('商详重采完成');
                        await refreshDetail();
                      } catch (err) {
                        message.error(
                          err instanceof Error ? err.message : '采集失败',
                        );
                      } finally {
                        setCollecting(false);
                      }
                    }}
                  >
                    重采商详
                  </Button>
                  <Upload
                    showUploadList={false}
                    accept=".jpg,.jpeg,.png,.webp"
                    multiple
                    beforeUpload={async (file) => {
                      try {
                        await jdApi.uploadJdVideoSkuRefImages(sku.id, [file]);
                        message.success(`已上传参考图 ${file.name}`);
                        await refreshDetail();
                      } catch (err) {
                        message.error(
                          err instanceof Error ? err.message : '上传失败',
                        );
                      }
                      return false;
                    }}
                  >
                    <Button size="small" icon={<UploadOutlined />}>
                      上传参考图
                    </Button>
                  </Upload>
                  <Button
                    size="small"
                    icon={<FilterOutlined />}
                    loading={filtering}
                    onClick={() => void handleAiFilter()}
                  >
                    AI 智能筛图
                  </Button>
                  <Button
                    size="small"
                    type="primary"
                    icon={<CheckOutlined />}
                    loading={savingFilter}
                    onClick={() => void handleSaveManualImages()}
                  >
                    保存选图 ({selectedKeptUrls.size})
                  </Button>
                </Space>
              }
            >
              {allCandidates.length === 0 ? (
                <Empty description="暂无商品参考图，可点击「重采商详」或「上传参考图」" />
              ) : (
                <Row gutter={[8, 8]}>
                  {allCandidates.map((url) => {
                    const checked = selectedKeptUrls.has(url);
                    return (
                      <Col span={6} key={url}>
                        <div
                          onClick={() => handleToggleImg(url)}
                          style={{
                            cursor: 'pointer',
                            borderRadius: 8,
                            padding: 4,
                            border: checked
                              ? '2px solid #2563eb'
                              : '1px solid #e2e8f0',
                            background: checked ? '#eff6ff' : '#fff',
                          }}
                        >
                          <img
                            src={buildJdImageUrl(url, { thumb: true })}
                            alt=""
                            style={{
                              width: '100%',
                              height: 86,
                              objectFit: 'contain',
                              display: 'block',
                            }}
                          />
                          <div
                            style={{
                              textAlign: 'center',
                              fontSize: 11,
                              marginTop: 4,
                              color: checked ? '#1d4ed8' : '#64748b',
                            }}
                          >
                            {checked ? '已保留' : '点击勾选'}
                          </div>
                        </div>
                      </Col>
                    );
                  })}
                </Row>
              )}
            </Card>

            <Card
              size="small"
              variant="outlined"
              style={{ borderRadius: 12 }}
              title="16:9 无字多视图净锚点（MAGI-2 @图1）"
              extra={
                <Button
                  size="small"
                  type="primary"
                  icon={<PictureOutlined />}
                  loading={genMvLoading}
                  onClick={() => void handleGenerateMultiview()}
                >
                  {sku.multiview?.status === 'ready'
                    ? '重新生成 16:9 多视图'
                    : '生成 16:9 多视图'}
                </Button>
              }
            >
              {sku.multiview?.url ? (
                <Flex vertical gap={8}>
                  <Image
                    src={buildJdImageUrl(sku.multiview.url)}
                    alt=""
                    fallback={JD_IMAGE_FALLBACK_DATA_URI}
                    style={{
                      width: '100%',
                      maxHeight: 280,
                      objectFit: 'contain',
                      borderRadius: 8,
                      border: '1px solid #e2e8f0',
                    }}
                  />
                  <Space size={6} wrap>
                    <Tag color={sku.multiview.hasBack ? 'green' : 'orange'}>
                      {sku.multiview.hasBack
                        ? '含背面实证（允许转身）'
                        : '无背面实证（已锁正面/45°）'}
                    </Tag>
                    {sku.multiview.summary && (
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        {sku.multiview.summary}
                      </Text>
                    )}
                  </Space>
                </Flex>
              ) : (
                <Empty description="尚未生成 16:9 无字多视图，可点击右上角生成，或在右侧开启自动补齐" />
              )}
            </Card>

            {specRows.length > 0 && (
              <Card
                size="small"
                variant="outlined"
                style={{ borderRadius: 12 }}
                title="商详核心规格参数（防参数幻觉事实锚点）"
                extra={
                  <a
                    href={sku.productUrl || `https://item.jd.com/${sku.skuId}.html`}
                    target="_blank"
                    rel="noreferrer"
                  >
                    <LinkOutlined /> 京东原页
                  </a>
                }
              >
                <Descriptions size="small" column={2} bordered>
                  {specRows.map((row) => (
                    <Descriptions.Item key={row.key} label={row.key}>
                      {row.value}
                    </Descriptions.Item>
                  ))}
                </Descriptions>
              </Card>
            )}
          </Flex>
        </Col>

        {/* 右栏：1~5 槽位 15s 种草视频制作工坊 */}
        <Col xs={24} lg={11}>
          <Flex vertical gap={14}>
            <Card
              size="small"
              variant="outlined"
              style={{ borderRadius: 12 }}
              title="15s 种草短视频制片控制台（9:16 1080P · MAGI-2）"
            >
              <Flex vertical gap={12}>
                <Radio.Group
                  value={audioMode}
                  onChange={(e) => setAudioMode(e.target.value)}
                >
                  <Radio.Button value="voiceover">
                    真人口播 + 字幕 + BGM
                  </Radio.Button>
                  <Radio.Button value="ambient_bgm">
                    无口播同期声 + 配乐花字
                  </Radio.Button>
                </Radio.Group>

                {audioMode === 'voiceover' && (
                  <Select
                    style={{ width: '100%' }}
                    value={voicePoolId}
                    onChange={setVoicePoolId}
                    options={[
                      {
                        value: '',
                        label: '14 人音色池自动匹配并同品防重（推荐）',
                      },
                      ...personas.map((p) => ({
                        value: p.id,
                        label: `${p.id} ${p.name}（${p.gender === 'male' ? '男' : '女'}）`,
                      })),
                    ]}
                  />
                )}

                <Flex justify="space-between" align="center">
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    缺 16:9 多视图时自动筛图并补齐
                  </Text>
                  <Switch
                    size="small"
                    checked={autoMultiview}
                    onChange={setAutoMultiview}
                  />
                </Flex>

                <Alert
                  type="info"
                  showIcon
                  title="单 SKU 1~5 槽位自动执行场景组、数字人与素人音色防雷同轮转"
                />
              </Flex>
            </Card>

            <Card
              size="small"
              variant="outlined"
              style={{ borderRadius: 12 }}
              title={`成片槽位工坊（已产 ${sku.producedCount} / 上限 ${sku.maxCount}）`}
            >
              <Flex vertical gap={10}>
                {slotsArray.map((slotIdx) => {
                  const produced = (sku.items || []).find(
                    (it) => it.slotIndex === slotIdx,
                  );
                  const latestSlotJob = skuJobs.find(
                    (j) => j.slotIndex === slotIdx,
                  );
                  const isSlotRunning =
                    Boolean(latestSlotJob) &&
                    latestSlotJob?.status !== 'SUCCEEDED' &&
                    latestSlotJob?.status !== 'FAILED';
                  const isSlotFailed =
                    !produced && latestSlotJob?.status === 'FAILED';
                  return (
                    <Card
                      key={slotIdx}
                      size="small"
                      style={{
                        borderRadius: 10,
                        background: produced ? '#f8fafc' : '#fff',
                      }}
                    >
                      <Flex
                        justify="space-between"
                        align="center"
                        wrap="wrap"
                        gap={8}
                      >
                        <Space>
                          <Tag color="geekblue">槽位 {slotIdx}</Tag>
                          {produced ? (
                            <div>
                              <Text strong style={{ fontSize: 13 }}>
                                {produced.title}
                              </Text>
                              <div>
                                <Text
                                  type="secondary"
                                  style={{ fontSize: 11.5 }}
                                >
                                  {produced.durationSec || 15}s · 9:16 ·{' '}
                                  {produced.auditStatus === 'approved'
                                    ? '已过审'
                                    : produced.auditStatus === 'rejected'
                                      ? '已驳回'
                                      : '待审核'}
                                </Text>
                              </div>
                            </div>
                          ) : isSlotFailed && latestSlotJob ? (
                            <div>
                              <Tag color="error" style={{ margin: 0 }}>
                                任务中断/失败 · {latestSlotJob.jobCode}
                              </Tag>
                              {latestSlotJob.errorMsg && (
                                <div>
                                  <Text
                                    type="danger"
                                    style={{ fontSize: 11.5 }}
                                  >
                                    {latestSlotJob.errorMsg}
                                  </Text>
                                </div>
                              )}
                            </div>
                          ) : isSlotRunning && latestSlotJob ? (
                            <div>
                              <Tag color="processing" style={{ margin: 0 }}>
                                执行中（{latestSlotJob.status}）·{' '}
                                {latestSlotJob.jobCode}
                              </Tag>
                            </div>
                          ) : (
                            <Text type="secondary" style={{ fontSize: 12.5 }}>
                              空槽位（待生成 15s 种草短视频）
                            </Text>
                          )}
                        </Space>
                        <Space size={6}>
                          {produced ? (
                            <>
                              <Button
                                type="primary"
                                size="small"
                                icon={<PlayCircleOutlined />}
                                onClick={() => setPreviewItem(produced)}
                              >
                                预览 / 5秒重混
                              </Button>
                              {produced.auditStatus === 'rejected' && (
                                <Button
                                  danger
                                  size="small"
                                  icon={<VideoCameraAddOutlined />}
                                  loading={genVideoSlot === slotIdx}
                                  disabled={isSlotRunning}
                                  onClick={() =>
                                    void handleGenerateSlotVideo(slotIdx)
                                  }
                                >
                                  {isSlotRunning ? '重跑中' : '驳回重生成'}
                                </Button>
                              )}
                            </>
                          ) : isSlotFailed && latestSlotJob ? (
                            <>
                              <Button
                                type="primary"
                                size="small"
                                icon={<ReloadOutlined />}
                                loading={resumingJobId === latestSlotJob.id}
                                onClick={() =>
                                  void handleResumeSlotJob(latestSlotJob)
                                }
                              >
                                断点续跑
                              </Button>
                              <Button
                                size="small"
                                icon={<VideoCameraAddOutlined />}
                                loading={genVideoSlot === slotIdx}
                                onClick={() =>
                                  void handleGenerateSlotVideo(slotIdx)
                                }
                              >
                                重跑该槽位
                              </Button>
                            </>
                          ) : (
                            <Button
                              type="primary"
                              size="small"
                              icon={<VideoCameraAddOutlined />}
                              loading={genVideoSlot === slotIdx}
                              disabled={isSlotRunning}
                              onClick={() =>
                                void handleGenerateSlotVideo(slotIdx)
                              }
                            >
                              {isSlotRunning ? '任务执行中' : '生成该槽位'}
                            </Button>
                          )}
                        </Space>
                      </Flex>
                    </Card>
                  );
                })}
              </Flex>
            </Card>
          </Flex>
        </Col>
      </Row>

      <JdVideoPreviewRemuxDrawer
        open={Boolean(previewItem)}
        item={previewItem}
        personas={personas}
        onClose={() => setPreviewItem(null)}
        onUpdated={(updated) => {
          setPreviewItem(updated);
          void refreshDetail();
        }}
      />
    </Flex>
  );
};
