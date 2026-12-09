import {
  EyeOutlined,
  SoundOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Descriptions,
  Drawer,
  Empty,
  Flex,
  Input,
  Radio,
  Select,
  Space,
  Spin,
  Switch,
  Tag,
  Typography,
} from 'antd';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { jdApi } from '@/services/manage/jd';
import { buildAuthedDownloadUrl } from '@/services/manage/transport';
import type {
  JdContentItem,
  JdVideoVoicePersona,
} from '@/services/manage/types';

const { Text } = Typography;

interface JdVideoPreviewRemuxDrawerProps {
  open: boolean;
  item: JdContentItem | null;
  personas: JdVideoVoicePersona[];
  onClose: () => void;
  onUpdated?: (updated: JdContentItem) => void;
}

const JdVideoPreviewRemuxDrawer: React.FC<JdVideoPreviewRemuxDrawerProps> = ({
  open,
  item,
  personas,
  onClose,
  onUpdated,
}) => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();

  const [showSafeZone, setShowSafeZone] = useState(true);
  const [audioMode, setAudioMode] = useState<'voiceover' | 'ambient_bgm'>(
    'voiceover',
  );
  const [voicePoolId, setVoicePoolId] = useState<string>('');
  const [titleDraft, setTitleDraft] = useState<string>('');
  const [voiceoverDraft, setVoiceoverDraft] = useState<string>('');
  const [badgesDraft, setBadgesDraft] = useState<string>('');
  const [remuxing, setRemuxing] = useState(false);
  const [cacheBust, setCacheBust] = useState<number>(0);

  const mountedRef = useRef(true);
  const activeItemIdRef = useRef<number>(item?.id ?? 0);
  activeItemIdRef.current = item?.id ?? 0;

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const { data: recipeData, isLoading: recipeLoading } = useQuery({
    queryKey: ['jd-video-recipe', item?.id ?? 0],
    queryFn: () => jdApi.getJdVideoContentRecipe(item?.id ?? 0),
    enabled: open && Boolean(item?.id),
  });

  const itemId = item?.id ?? 0;
  const itemTitle = item?.title || '';
  const itemBodyText = item?.bodyText || '';

  useEffect(() => {
    setCacheBust(0);
    setAudioMode('voiceover');
    setVoicePoolId('');
    setBadgesDraft('');
    setTitleDraft(itemTitle);
    setVoiceoverDraft(itemBodyText);
  }, [itemId]);

  useEffect(() => {
    const rec = recipeData?.recipe;
    if (!rec) return;
    if (rec.audioMode === 'ambient_bgm' || rec.audioMode === 'voiceover') {
      setAudioMode(rec.audioMode);
    }
    if (rec.voicePoolId) {
      setVoicePoolId(rec.voicePoolId);
    }
    if (rec.title) {
      setTitleDraft(rec.title);
    }
    if (rec.voiceoverText) {
      setVoiceoverDraft(rec.voiceoverText);
    }
    if (Array.isArray(rec.overlayBadges) && rec.overlayBadges.length > 0) {
      setBadgesDraft(rec.overlayBadges.join('，'));
    }
  }, [recipeData]);

  const videoFile = useMemo(
    () =>
      (item?.mediaFiles || []).find(
        (f) =>
          f.mimeType?.startsWith('video/') ||
          f.storedName?.toLowerCase().endsWith('.mp4'),
      ),
    [item],
  );

  const videoSrc = useMemo(() => {
    if (!videoFile?.url) return '';
    const base = buildAuthedDownloadUrl(videoFile.url);
    return cacheBust > 0
      ? `${base}${base.includes('?') ? '&' : '?'}cb=${cacheBust}`
      : base;
  }, [videoFile?.url, cacheBust]);

  const hanCount = useMemo(() => {
    const clean = voiceoverDraft.replace(/\s+/g, '');
    return clean.length;
  }, [voiceoverDraft]);

  const handleQuickRemux = async () => {
    if (!item) return;
    const targetItemId = item.id;
    const badges = badgesDraft
      .split(/[,，|｜\n]/)
      .map((s) => s.trim())
      .filter(Boolean);
    setRemuxing(true);
    try {
      const res = await jdApi.remuxJdVideoItem(targetItemId, {
        audioMode,
        voicePoolId: voicePoolId || undefined,
        title: titleDraft.trim(),
        voiceoverText:
          audioMode === 'voiceover' ? voiceoverDraft.trim() : undefined,
        overlayBadges: badges.length > 0 ? badges : undefined,
      });
      if (!mountedRef.current || activeItemIdRef.current !== targetItemId) {
        return;
      }
      message.success('免算力重压完成，成片已更新');
      setCacheBust(Date.now());
      queryClient.invalidateQueries({ queryKey: ['jd-video-skus'] });
      queryClient.invalidateQueries({ queryKey: ['jd-items', 'video'] });
      queryClient.invalidateQueries({
        queryKey: ['jd-video-recipe', targetItemId],
      });
      if (res?.item && onUpdated) {
        onUpdated(res.item);
      }
    } catch (err: unknown) {
      if (!mountedRef.current || activeItemIdRef.current !== targetItemId) {
        return;
      }
      message.error(err instanceof Error ? err.message : '重压失败');
    } finally {
      if (mountedRef.current) {
        setRemuxing(false);
      }
    }
  };

  return (
    <Drawer
      title={`成片预览与 5 秒零算力重配 · ${item?.itemCode || ''}`}
      size={860}
      open={open}
      onClose={onClose}
      destroyOnHidden
    >
      {!item ? (
        <Empty description="请选择视频成片" />
      ) : (
        <Flex gap={24} align="flex-start" wrap="wrap">
          <div style={{ width: 296, flexShrink: 0 }}>
            <Flex
              justify="space-between"
              align="center"
              style={{ marginBottom: 8 }}
            >
              <Text strong>9:16 竖屏预览</Text>
              <Space size={6}>
                <EyeOutlined />
                <Text type="secondary" style={{ fontSize: 12 }}>
                  小黄车遮挡参考
                </Text>
                <Switch
                  size="small"
                  checked={showSafeZone}
                  onChange={setShowSafeZone}
                />
              </Space>
            </Flex>

            <div
              style={{
                position: 'relative',
                width: 296,
                height: 526,
                borderRadius: 12,
                overflow: 'hidden',
                background: '#0e1116',
                border: '1px solid #2a2f3a',
              }}
            >
              {videoSrc ? (
                // biome-ignore lint/a11y/useMediaCaption: 视频字幕已由后端 FFmpeg 硬烧录进成片画面，不重复挂载远程 VTT 轨道以免 TOS 跨域报错
                <video
                  key={videoSrc}
                  controls
                  playsInline
                  src={videoSrc}
                  style={{
                    width: '100%',
                    height: '100%',
                    objectFit: 'cover',
                    display: 'block',
                  }}
                />
              ) : (
                <Flex
                  align="center"
                  justify="center"
                  style={{ height: '100%', color: '#8c8c8c' }}
                >
                  暂无视频文件
                </Flex>
              )}

              {showSafeZone ? (
                <>
                  <div
                    style={{
                      position: 'absolute',
                      right: 6,
                      top: '36%',
                      width: 34,
                      height: '38%',
                      border: '1px dashed rgba(255,214,10,0.8)',
                      borderRadius: 6,
                      background: 'rgba(255,214,10,0.12)',
                      pointerEvents: 'none',
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'center',
                      color: '#ffd60a',
                      fontSize: 10,
                      writingMode: 'vertical-rl',
                    }}
                  >
                    右侧互动栏
                  </div>
                  <div
                    style={{
                      position: 'absolute',
                      left: 0,
                      right: 0,
                      bottom: 0,
                      height: '20%',
                      borderTop: '1px dashed rgba(255,77,79,0.9)',
                      background: 'rgba(255,77,79,0.22)',
                      pointerEvents: 'none',
                      padding: '6px 10px',
                      color: '#fff',
                      fontSize: 11,
                    }}
                  >
                    京东左下角小黄车 + 标题遮挡区（禁止放字幕/主品）
                  </div>
                </>
              ) : null}
            </div>
          </div>

          <div style={{ flex: 1, minWidth: 320 }}>
            <Descriptions size="small" column={2} bordered>
              <Descriptions.Item label="SKU">{item.skuId}</Descriptions.Item>
              <Descriptions.Item label="时长 / 比例">
                {item.durationSec || 15}s · {item.aspectRatio || '9:16'}
              </Descriptions.Item>
              <Descriptions.Item label="商品名称" span={2}>
                {item.productName}
              </Descriptions.Item>
              <Descriptions.Item label="槽位方向" span={2}>
                <Tag color="blue">槽位 {item.slotIndex || 1}</Tag>
                {item.directionTag ? <Tag>{item.directionTag}</Tag> : null}
                {recipeData?.recipe?.engineUsed ? (
                  <Tag color="green">
                    TTS：{recipeData.recipe.engineUsed} ·{' '}
                    {recipeData.recipe.voicePoolId}
                  </Tag>
                ) : null}
              </Descriptions.Item>
            </Descriptions>

            {recipeLoading ? (
              <div style={{ padding: 24, textAlign: 'center' }}>
                <Spin />
              </div>
            ) : (
              <div style={{ marginTop: 16 }}>
                {!recipeData?.canQuickRemux ? (
                  <Alert
                    type="info"
                    showIcon
                    title="该条记录为手工上传或未留存原始净片，暂不支持免算力重压"
                  />
                ) : (
                  <Space
                    orientation="vertical"
                    size={12}
                    style={{ width: '100%' }}
                  >
                    <Alert
                      type="success"
                      showIcon
                      icon={<ThunderboltOutlined />}
                      title="已缓存 MAGI-2 15s 原始净片：换音色、改台词或切无口播版仅需 5 秒，0 视频算力费用"
                    />

                    <div>
                      <Text
                        strong
                        style={{ display: 'block', marginBottom: 4 }}
                      >
                        声画模式
                      </Text>
                      <Radio.Group
                        value={audioMode}
                        onChange={(e) => setAudioMode(e.target.value)}
                      >
                        <Radio.Button value="voiceover">
                          真人口播 + 字幕 + BGM
                        </Radio.Button>
                        <Radio.Button value="ambient_bgm">
                          无口播 · 物理同期声 + 配乐花字
                        </Radio.Button>
                      </Radio.Group>
                    </div>

                    {audioMode === 'voiceover' ? (
                      <div>
                        <Text
                          strong
                          style={{ display: 'block', marginBottom: 4 }}
                        >
                          <SoundOutlined /> 14 人男女素人音色池
                        </Text>
                        <Select
                          style={{ width: '100%' }}
                          value={voicePoolId || undefined}
                          placeholder="自动防撞声轮转"
                          onChange={(v) => setVoicePoolId(v)}
                          options={personas.map((p) => ({
                            value: p.id,
                            label: `${p.id} · ${p.name}（${p.gender === 'male' ? '男' : '女'} · ${p.preferredEngine === 'doubao' ? '豆包' : 'MiniMax'}）— ${p.style}`,
                          }))}
                        />
                      </div>
                    ) : null}

                    <div>
                      <Text
                        strong
                        style={{ display: 'block', marginBottom: 4 }}
                      >
                        短视频标题（12～20 字）
                      </Text>
                      <Input
                        value={titleDraft}
                        onChange={(e) => setTitleDraft(e.target.value)}
                        maxLength={32}
                      />
                    </div>

                    {audioMode === 'voiceover' ? (
                      <div>
                        <Flex
                          justify="space-between"
                          style={{ marginBottom: 4 }}
                        >
                          <Text strong>15s 口播台词（甜区 52～62 字）</Text>
                          <Text
                            type={
                              hanCount >= 48 && hanCount <= 66
                                ? 'success'
                                : 'danger'
                            }
                            style={{ fontSize: 12 }}
                          >
                            当前 {hanCount} 字符
                          </Text>
                        </Flex>
                        <Input.TextArea
                          rows={3}
                          value={voiceoverDraft}
                          onChange={(e) => setVoiceoverDraft(e.target.value)}
                        />
                      </div>
                    ) : null}

                    <div>
                      <Text
                        strong
                        style={{ display: 'block', marginBottom: 4 }}
                      >
                        安全区卖点短签（逗号分隔，2～3 条）
                      </Text>
                      <Input
                        value={badgesDraft}
                        onChange={(e) => setBadgesDraft(e.target.value)}
                        placeholder="黑三合一防风，立体护颈立领"
                      />
                    </div>

                    <Button
                      type="primary"
                      icon={<ThunderboltOutlined />}
                      loading={remuxing}
                      onClick={handleQuickRemux}
                      block
                    >
                      立即 5 秒重压并更新成片（0 视频算力费）
                    </Button>
                  </Space>
                )}

                {recipeData?.recipe?.timelinePrompt ? (
                  <div style={{ marginTop: 16 }}>
                    <Text
                      type="secondary"
                      style={{
                        display: 'block',
                        marginBottom: 4,
                        fontSize: 12,
                      }}
                    >
                      MAGI-2 15s 时间轴提示词记录
                    </Text>
                    <Input.TextArea
                      readOnly
                      rows={4}
                      value={recipeData.recipe.timelinePrompt}
                      style={{ fontSize: 12, background: '#fafafa' }}
                    />
                  </div>
                ) : null}
              </div>
            )}
          </div>
        </Flex>
      )}
    </Drawer>
  );
};

export default JdVideoPreviewRemuxDrawer;
