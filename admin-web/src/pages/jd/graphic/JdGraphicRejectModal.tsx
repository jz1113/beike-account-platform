import {
  CheckCircleOutlined,
  ExclamationCircleOutlined,
  SyncOutlined,
} from '@ant-design/icons';
import {
  App,
  Button,
  Flex,
  Input,
  Modal,
  Select,
  Space,
  Spin,
  Tag,
  Typography,
  theme,
} from 'antd';
import React, { useEffect, useMemo, useState } from 'react';
import { jdApi } from '@/services/manage/jd';
import type {
  JdAuditAssetDisposition,
  JdContentItem,
  JdItemRecipeAssetsResponse,
} from '@/services/manage/types';
import {
  buildJdThumbImageUrl,
  JD_IMAGE_FALLBACK_DATA_URI,
} from './JdSafeImage';

const { Text } = Typography;

/** 京东图文审核高频快捷驳回意见预设（覆盖图像真值、防盗图、AI 缺陷、动作构图与文案合规） */
export const JD_GRAPHIC_QUICK_REJECT_REASONS: string[] = [
  '商品外观/配色/Logo与主图多视图不符',
  '无背面实证却脑补生成了背面/背影',
  'AI人物假脸/手部多指畸变/穿模违和',
  '成图残留白底展板边框/拼图白线/水印',
  '主体或头部/鞋履被边缘裁切截断',
  '画面模糊/偏色严重或场景穿帮失真',
  '有效成图不足3张或4图角度高度雷同',
  '正文参数/材质/功能与商详事实不符',
  '编造未出镜穿法或含明显AI营销套话',
  '标题字数超标/空格断句或含违禁极限词',
  '动作怪异/反常不自然',
  '双脚悬空/比例构图失真',
  '季节或室内外场景与服装不搭',
  '跨格帽子/背包/配饰穿帮',
];

/** 组合快捷驳回意见与自定义驳回原因（去重去空后以全角分号连接） */
export function composeJdRejectReason(
  selectedReasons: string[],
  customReason: string,
): string {
  const seen = new Set<string>();
  const parts: string[] = [];
  for (const r of selectedReasons) {
    const trimmed = r.trim();
    if (trimmed && !seen.has(trimmed)) {
      seen.add(trimmed);
      parts.push(trimmed);
    }
  }
  const custom = customReason.trim();
  if (custom && !seen.has(custom)) {
    parts.push(custom);
  }
  return parts.join('；');
}

export interface JdGraphicRejectConfirmPayload {
  reason: string;
  reasons: string[];
  customNote: string;
  assetDispositions: JdAuditAssetDisposition[];
  regenerateNow?: boolean;
}

export interface JdGraphicRejectModalProps {
  open: boolean;
  item?: JdContentItem | null;
  loading?: boolean;
  allowRegenerate?: boolean;
  onCancel: () => void;
  onConfirm: (payload: JdGraphicRejectConfirmPayload) => void | Promise<void>;
}

const POSE_DISPOSITION_OPTIONS = [
  { label: '保留动作', value: 'keep' },
  { label: '移入待调整', value: 'needs_adjust' },
  { label: '永删该动作', value: 'delete' },
];

const ENV_DISPOSITION_OPTIONS = [
  { label: '保留空镜组', value: 'keep' },
  { label: '改3维标签', value: 'retag' },
  { label: '移入待调整', value: 'needs_adjust' },
  { label: '永删整组', value: 'delete' },
];

const SCENE_USAGE_OPTIONS = [
  { label: '人物实景', value: 'human' },
  { label: '静物微景', value: 'still' },
];

const SPACE_ENV_OPTIONS = [
  { label: '室外', value: 'outdoor' },
  { label: '室内', value: 'indoor' },
];

const SEASON_TAG_OPTIONS = [
  { label: '四季通用', value: 'all_season' },
  { label: '秋冬冷感', value: 'autumn_winter' },
  { label: '春夏绿意', value: 'spring_summer' },
];

/**
 * 京东图文居中审核驳回弹窗：
 * 支持多选高频快捷驳回意见 + 本组配方资产（空镜组/P1~P4 动作）联动处置 + 自定义原因 + 驳回并立即重生成。
 */
export const JdGraphicRejectModal: React.FC<JdGraphicRejectModalProps> = ({
  open,
  item,
  loading = false,
  allowRegenerate = true,
  onCancel,
  onConfirm,
}) => {
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const [selectedReasons, setSelectedReasons] = useState<string[]>([]);
  const [customReason, setCustomReason] = useState('');
  const [recipeLoading, setRecipeLoading] = useState(false);
  const [recipeAssets, setRecipeAssets] =
    useState<JdItemRecipeAssetsResponse | null>(null);
  const [poseDispositions, setPoseDispositions] = useState<
    Record<string, 'keep' | 'needs_adjust' | 'delete'>
  >({});
  const [envDisposition, setEnvDisposition] = useState<
    'keep' | 'retag' | 'needs_adjust' | 'delete'
  >('keep');
  const [envSceneUsage, setEnvSceneUsage] = useState<string>('human');
  const [envSpaceEnv, setEnvSpaceEnv] = useState<string>('outdoor');
  const [envSeasonTag, setEnvSeasonTag] = useState<string>('all_season');

  useEffect(() => {
    if (!open) {
      setSelectedReasons([]);
      setCustomReason('');
      setRecipeAssets(null);
      setPoseDispositions({});
      setEnvDisposition('keep');
      setEnvSceneUsage('human');
      setEnvSpaceEnv('outdoor');
      setEnvSeasonTag('all_season');
      return;
    }
    if (!item?.id) {
      setRecipeAssets(null);
      return;
    }
    let cancelled = false;
    setRecipeLoading(true);
    jdApi
      .getJdItemRecipeAssets(item.id)
      .then((res) => {
        if (cancelled) return;
        setRecipeAssets(res);
        if (res.envAsset) {
          setEnvSceneUsage(res.envAsset.sceneUsage || 'human');
          setEnvSpaceEnv(res.envAsset.spaceEnv || 'outdoor');
          setEnvSeasonTag(res.envAsset.seasonTag || 'all_season');
        }
      })
      .catch(() => {
        if (!cancelled) {
          setRecipeAssets(null);
        }
      })
      .finally(() => {
        if (!cancelled) {
          setRecipeLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [open, item?.id]);

  const composedReason = useMemo(
    () => composeJdRejectReason(selectedReasons, customReason),
    [selectedReasons, customReason],
  );

  const coverUrl = item?.coverUrl || item?.mediaFiles?.[0]?.url || '';
  const thumbUrl = coverUrl ? buildJdThumbImageUrl(coverUrl) : '';

  const toggleReason = (reason: string) => {
    setSelectedReasons((prev) =>
      prev.includes(reason)
        ? prev.filter((itemReason) => itemReason !== reason)
        : [...prev, reason],
    );
  };

  const buildAssetDispositions = (): JdAuditAssetDisposition[] => {
    const out: JdAuditAssetDisposition[] = [];
    const noteText = customReason.trim() || composedReason;
    if (
      recipeAssets?.sceneGroupId &&
      recipeAssets.envAsset &&
      envDisposition !== 'keep'
    ) {
      out.push({
        assetId: recipeAssets.envAsset.id,
        assetUid: recipeAssets.envAsset.assetUid,
        assetKind: 'env_sheet',
        sceneGroupId: recipeAssets.sceneGroupId,
        disposition: envDisposition,
        ...(envDisposition === 'needs_adjust' ? { adjustNote: noteText } : {}),
        ...(envDisposition === 'retag'
          ? {
              sceneUsage: envSceneUsage,
              spaceEnv: envSpaceEnv,
              seasonTag:
                envSpaceEnv === 'indoor' ? 'all_season' : envSeasonTag,
            }
          : {}),
      });
    }
    for (const panel of recipeAssets?.panels || []) {
      const uid = (panel.poseUid || panel.poseAsset?.assetUid || '').trim();
      if (!uid || !panel.poseAsset) continue;
      const disp = poseDispositions[uid] || 'keep';
      if (disp === 'keep') continue;
      out.push({
        assetId: panel.poseAsset.id,
        assetUid: uid,
        assetKind: 'pose_single',
        disposition: disp,
        ...(disp === 'needs_adjust' ? { adjustNote: noteText } : {}),
      });
    }
    return out;
  };

  const handleSubmit = async (regenerateNow = false) => {
    if (!composedReason) {
      message.warning('请至少选择一项驳回意见或填写自定义驳回原因');
      return;
    }
    await onConfirm({
      reason: composedReason,
      reasons: selectedReasons,
      customNote: customReason.trim(),
      assetDispositions: buildAssetDispositions(),
      regenerateNow,
    });
  };

  const hasRecipeSection = Boolean(
    recipeLoading ||
      recipeAssets?.sceneGroupId ||
      (recipeAssets?.panels || []).some((p) => p.poseUid || p.poseAsset),
  );

  return (
    <Modal
      centered
      destroyOnHidden
      width={720}
      open={open}
      title={
        <Space size={8}>
          <ExclamationCircleOutlined style={{ color: token.red6 }} />
          <span>选择审核驳回原因与资产处置</span>
        </Space>
      }
      onCancel={() => {
        if (loading) return;
        onCancel();
      }}
      footer={
        <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
          <Button
            disabled={loading}
            onClick={() => {
              if (!loading) onCancel();
            }}
            style={{ height: 36, paddingInline: 18, borderRadius: 8 }}
          >
            取消
          </Button>
          <Space size={8}>
            <Button
              danger
              type="primary"
              loading={loading}
              onClick={() => void handleSubmit(false)}
              style={{
                height: 36,
                paddingInline: 20,
                borderRadius: 8,
                fontWeight: 600,
              }}
            >
              确认驳回
            </Button>
            {allowRegenerate && item?.id && (
              <Button
                type="primary"
                icon={<SyncOutlined />}
                loading={loading}
                onClick={() => void handleSubmit(true)}
                style={{
                  height: 36,
                  paddingInline: 18,
                  borderRadius: 8,
                  fontWeight: 600,
                  background: '#d97706',
                  borderColor: '#d97706',
                }}
              >
                驳回并立即重生成
              </Button>
            )}
          </Space>
        </Flex>
      }
      styles={{
        header: { marginBottom: 14 },
        body: { paddingTop: 4, paddingBottom: 4, maxHeight: '72vh', overflowY: 'auto' },
        footer: {
          marginTop: 16,
          paddingTop: 14,
          borderTop: `1px solid ${token.colorSplit}`,
        },
      }}
    >
      <Flex vertical gap={14}>
        {item && (
          <Flex
            align="center"
            justify="space-between"
            gap={12}
            style={{
              padding: '10px 12px',
              borderRadius: 10,
              background: token.colorFillQuaternary,
              border: `1px solid ${token.colorBorderSecondary}`,
            }}
          >
            <Flex align="center" gap={10} style={{ minWidth: 0, flex: 1 }}>
              {thumbUrl && (
                <img
                  src={thumbUrl}
                  alt={item.title || item.productName || '成品封面'}
                  onError={(e) => {
                    e.currentTarget.src = JD_IMAGE_FALLBACK_DATA_URI;
                  }}
                  style={{
                    width: 40,
                    height: 52,
                    borderRadius: 6,
                    objectFit: 'cover',
                    flexShrink: 0,
                    border: `1px solid ${token.colorBorderSecondary}`,
                  }}
                />
              )}
              <div style={{ minWidth: 0, flex: 1 }}>
                <Text
                  strong
                  ellipsis
                  style={{
                    display: 'block',
                    fontSize: 13.5,
                    color: token.colorText,
                  }}
                >
                  {item.title || item.productName || '未命名种草图文'}
                </Text>
                <Text type="secondary" style={{ fontSize: 12 }}>
                  SKU: {item.skuId || '—'}
                </Text>
              </div>
            </Flex>
            {(item.directionTag || item.category) && (
              <Tag style={{ margin: 0, borderRadius: 999, flexShrink: 0 }}>
                {item.directionTag || item.category}
              </Tag>
            )}
          </Flex>
        )}

        <div>
          <Flex
            justify="space-between"
            align="center"
            wrap="wrap"
            gap={6}
            style={{ marginBottom: 8 }}
          >
            <Space size={8} align="center">
              <Text strong style={{ fontSize: 13.5, color: token.colorText }}>
                快捷驳回意见（可多选）
              </Text>
              {selectedReasons.length > 0 && (
                <Tag
                  color="error"
                  style={{
                    margin: 0,
                    borderRadius: 999,
                    fontSize: 11.5,
                    fontWeight: 600,
                  }}
                >
                  已选 {selectedReasons.length} 项
                </Tag>
              )}
            </Space>
            <Text type="secondary" style={{ fontSize: 12 }}>
              至少选择一项或填写自定义原因
            </Text>
          </Flex>

          <div
            style={{
              display: 'grid',
              gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
              gap: 8,
            }}
          >
            {JD_GRAPHIC_QUICK_REJECT_REASONS.map((reason) => {
              const active = selectedReasons.includes(reason);
              return (
                <button
                  key={reason}
                  type="button"
                  aria-pressed={active}
                  onClick={() => toggleReason(reason)}
                  style={{
                    minHeight: 38,
                    padding: '6px 12px',
                    borderRadius: 8,
                    border: `1px solid ${active ? token.red6 : token.colorBorderSecondary}`,
                    backgroundColor: active
                      ? token.red1
                      : token.colorBgContainer,
                    color: active ? token.red7 : token.colorText,
                    fontWeight: active ? 600 : 500,
                    fontSize: 12.5,
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    gap: 6,
                    cursor: 'pointer',
                    textAlign: 'left',
                    transition: 'all 0.15s ease',
                  }}
                >
                  <span
                    style={{
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                    }}
                    title={reason}
                  >
                    {reason}
                  </span>
                  {active && (
                    <CheckCircleOutlined
                      style={{
                        fontSize: 14,
                        color: token.red6,
                        flexShrink: 0,
                      }}
                    />
                  )}
                </button>
              );
            })}
          </div>
        </div>

        {hasRecipeSection && (
          <div
            style={{
              padding: '10px 12px',
              borderRadius: 10,
              background: token.colorFillQuaternary,
              border: `1px solid ${token.colorBorderSecondary}`,
            }}
          >
            <Flex
              justify="space-between"
              align="center"
              style={{ marginBottom: 8 }}
            >
              <Text strong style={{ fontSize: 13 }}>
                本组配方资产联动处置（可选，默认保留）
              </Text>
              {recipeLoading && <Spin size="small" />}
            </Flex>

            <Flex vertical gap={10}>
              {recipeAssets?.sceneGroupId && (
                <Flex
                  align="center"
                  justify="space-between"
                  gap={8}
                  wrap="wrap"
                  style={{
                    padding: '8px 10px',
                    borderRadius: 8,
                    background: token.colorBgContainer,
                    border: `1px solid ${token.colorBorderSecondary}`,
                  }}
                >
                  <Flex align="center" gap={8} style={{ minWidth: 0, flex: 1 }}>
                    {recipeAssets.envAsset?.fileUrl && (
                      <img
                        src={buildJdThumbImageUrl(
                          recipeAssets.envAsset.fileUrl,
                        )}
                        alt={recipeAssets.sceneGroupId}
                        onError={(e) => {
                          e.currentTarget.src = JD_IMAGE_FALLBACK_DATA_URI;
                        }}
                        style={{
                          width: 48,
                          height: 36,
                          borderRadius: 6,
                          objectFit: 'cover',
                          flexShrink: 0,
                          border: `1px solid ${token.colorBorderSecondary}`,
                        }}
                      />
                    )}
                    <div style={{ minWidth: 0, flex: 1 }}>
                      <Text
                        strong
                        ellipsis
                        style={{ display: 'block', fontSize: 12.5 }}
                      >
                        实景空镜组：
                        {recipeAssets.envAsset?.title ||
                          recipeAssets.sceneGroupId}
                      </Text>
                      <Text type="secondary" style={{ fontSize: 11 }}>
                        {recipeAssets.sceneGroupId}
                        {recipeAssets.envAsset?.sceneUsage
                          ? ` · ${recipeAssets.envAsset.sceneUsage === 'still' ? '静物' : '人物'}`
                          : ''}
                        {recipeAssets.envAsset?.spaceEnv
                          ? ` / ${recipeAssets.envAsset.spaceEnv === 'indoor' ? '室内' : '室外'}`
                          : ''}
                        {recipeAssets.envAsset?.seasonTag
                          ? ` / ${
                              recipeAssets.envAsset.seasonTag ===
                              'autumn_winter'
                                ? '秋冬'
                                : recipeAssets.envAsset.seasonTag ===
                                    'spring_summer'
                                  ? '春夏'
                                  : '四季'
                            }`
                          : ''}
                      </Text>
                    </div>
                  </Flex>

                  {recipeAssets.envAsset ? (
                    <Space size={6} wrap>
                      <Select
                        size="small"
                        style={{ width: 126 }}
                        value={envDisposition}
                        onChange={(val) => setEnvDisposition(val)}
                        options={ENV_DISPOSITION_OPTIONS}
                      />
                      {envDisposition === 'retag' && (
                        <>
                          <Select
                            size="small"
                            style={{ width: 92 }}
                            value={envSceneUsage}
                            onChange={setEnvSceneUsage}
                            options={SCENE_USAGE_OPTIONS}
                          />
                          <Select
                            size="small"
                            style={{ width: 74 }}
                            value={envSpaceEnv}
                            onChange={(val) => {
                              setEnvSpaceEnv(val);
                              if (val === 'indoor') {
                                setEnvSeasonTag('all_season');
                              }
                            }}
                            options={SPACE_ENV_OPTIONS}
                          />
                          <Select
                            size="small"
                            style={{ width: 92 }}
                            value={
                              envSpaceEnv === 'indoor'
                                ? 'all_season'
                                : envSeasonTag
                            }
                            disabled={envSpaceEnv === 'indoor'}
                            onChange={setEnvSeasonTag}
                            options={SEASON_TAG_OPTIONS}
                          />
                        </>
                      )}
                    </Space>
                  ) : (
                    <Tag bordered={false}>已从资产库移除</Tag>
                  )}
                </Flex>
              )}

              {(recipeAssets?.panels || []).some(
                (p) => p.poseUid || p.poseAsset,
              ) && (
                <div
                  style={{
                    display: 'grid',
                    gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
                    gap: 8,
                  }}
                >
                  {(recipeAssets?.panels || []).map((panel) => {
                    const uid = (
                      panel.poseUid ||
                      panel.poseAsset?.assetUid ||
                      ''
                    ).trim();
                    if (!uid && !panel.poseAsset) return null;
                    const curDisp = poseDispositions[uid] || 'keep';
                    return (
                      <Flex
                        key={`${panel.panelIndex}-${uid}`}
                        align="center"
                        justify="space-between"
                        gap={8}
                        style={{
                          padding: '6px 8px',
                          borderRadius: 8,
                          background: token.colorBgContainer,
                          border: `1px solid ${
                            curDisp !== 'keep'
                              ? token.colorWarningBorder
                              : token.colorBorderSecondary
                          }`,
                        }}
                      >
                        <Flex
                          align="center"
                          gap={8}
                          style={{ minWidth: 0, flex: 1 }}
                        >
                          {panel.poseAsset?.fileUrl && (
                            <img
                              src={buildJdThumbImageUrl(
                                panel.poseAsset.fileUrl,
                              )}
                              alt={uid || `P${panel.panelIndex}`}
                              onError={(e) => {
                                e.currentTarget.src =
                                  JD_IMAGE_FALLBACK_DATA_URI;
                              }}
                              style={{
                                width: 32,
                                height: 42,
                                borderRadius: 4,
                                objectFit: 'contain',
                                background: '#fff',
                                flexShrink: 0,
                                border: `1px solid ${token.colorBorderSecondary}`,
                              }}
                            />
                          )}
                          <div style={{ minWidth: 0, flex: 1 }}>
                            <Text
                              strong
                              ellipsis
                              style={{ display: 'block', fontSize: 12 }}
                            >
                              P{panel.panelIndex} ·{' '}
                              {panel.poseAsset?.title ||
                                panel.shotLabel ||
                                uid}
                            </Text>
                            <Text type="secondary" style={{ fontSize: 10.5 }}>
                              {uid || '无动作ID'}
                            </Text>
                          </div>
                        </Flex>
                        {panel.poseAsset ? (
                          <Select
                            size="small"
                            style={{ width: 112, flexShrink: 0 }}
                            value={curDisp}
                            disabled={!uid}
                            onChange={(val) =>
                              setPoseDispositions((prev) => ({
                                ...prev,
                                [uid]: val,
                              }))
                            }
                            options={POSE_DISPOSITION_OPTIONS}
                          />
                        ) : (
                          <Tag bordered={false} style={{ margin: 0, flexShrink: 0 }}>
                            已不在库
                          </Tag>
                        )}
                      </Flex>
                    );
                  })}
                </div>
              )}
            </Flex>
          </div>
        )}

        <div>
          <Flex
            justify="space-between"
            align="center"
            style={{ marginBottom: 6 }}
          >
            <Text strong style={{ fontSize: 13.5, color: token.colorText }}>
              自定义 / 补充驳回原因
            </Text>
            <Text
              type="secondary"
              style={{ fontSize: 12, fontVariantNumeric: 'tabular-nums' }}
            >
              {customReason.length} / 300
            </Text>
          </Flex>
          <Input.TextArea
            rows={3}
            maxLength={300}
            placeholder="可直接填写自定义驳回原因，或在快捷意见基础上补充具体问题（支持 Ctrl/⌘ + Enter 提交）"
            value={customReason}
            onChange={(e) => setCustomReason(e.target.value)}
            style={{ resize: 'none', borderRadius: 8, padding: '8px 12px' }}
            onKeyDown={(e) => {
              if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                e.preventDefault();
                void handleSubmit(false);
              }
            }}
          />
        </div>

        {composedReason && (
          <div
            data-testid="composed-reject-reason-preview"
            style={{
              padding: '9px 12px',
              borderRadius: 8,
              background: token.red1,
              border: `1px solid ${token.red3}`,
              fontSize: 12.5,
              color: token.red7,
              fontWeight: 500,
              lineHeight: 1.5,
            }}
          >
            将提交驳回原因：{composedReason}
          </div>
        )}
      </Flex>
    </Modal>
  );
};
