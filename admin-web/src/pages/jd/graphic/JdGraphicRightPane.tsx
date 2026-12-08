import {
  CloseOutlined,
  ExperimentOutlined,
  LoadingOutlined,
  PictureOutlined,
  ReloadOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import {
  Button,
  Col,
  Flex,
  Popconfirm,
  Segmented,
  Select,
  Space,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import React from 'react';
import type { JdContentItem, JdSkuPoolItem } from '@/services/manage/types';
import { JdGraphicPromptWorkspaceCard } from './JdGraphicPromptWorkspaceCard';
import {
  type FinishedImageItem,
  type JdRecipeSkipState,
  PLACEHOLDER_SLOTS,
} from './jdGraphicSplitHelpers';
import { JdOutfitSelectionGallery } from './JdOutfitSelectionGallery';
import { JdGridPreviewImage, JdImagePreviewGroup } from './JdSafeImage';
import { JdSeedPostCopyCard } from './JdSeedPostCopyCard';

const { Text } = Typography;

export interface JdGraphicRightPaneProps {
  /** 纯净审核模式：顶栏切换上移、提示词收进溯源抽屉、允许微调文案 */
  auditMode?: boolean;
  /** 允许在右栏页内微调标题与正文 */
  editableCopy?: boolean;
  /** 右栏外层与内容滚动容器样式，以及底部内嵌审核条 */
  rightColStyle?: React.CSSProperties;
  rightScrollStyle?: React.CSSProperties;
  rightBottomBar?: React.ReactNode;
  sku?: JdSkuPoolItem | null;
  forcedPost?: JdContentItem | null;
  activePost: JdContentItem | null;
  sortedPosts: JdContentItem[];
  safePostIdx: number;
  onChangeActivePostIdx: (idx: number) => void;
  onSelectPost?: (post: JdContentItem) => void;
  editableImages?: boolean;
  isSalvageMode: boolean;
  rightViewMode: 'single' | 'gallery';
  onChangeRightViewMode: (mode: 'single' | 'gallery') => void;
  maxSlots: number;
  selectedSlot: number;
  onChangeSelectedSlot: (slot: number) => void;
  occupiedSlotMap: Map<number, JdContentItem>;
  postGenMode: 'single' | 'grid';
  onChangePostGenMode: (mode: 'single' | 'grid') => void;
  envMode: 'multi_angle' | 'single';
  generatingPost: boolean;
  generatingMultiview: boolean;
  savingFilter: boolean;
  filtering: boolean;
  mvReady: boolean;
  totalRawImages: number;
  recipeSkipState: JdRecipeSkipState | null;
  isRecipeOrchestrated: boolean;
  onTriggerOrchestrate: () => void;
  onOpenPromptPreview: () => void;
  onGenerateAutoPost: () => void;
  onRegenerateOccupiedSlot: (existingPost: JdContentItem) => void;
  canAuditData: boolean;
  galleryAuditingId: number | null;
  onGalleryAuditPost: (
    targetPost: JdContentItem,
    status: 'approved' | 'rejected',
  ) => Promise<void>;
  finishedImages: FinishedImageItem[];
  finishedImageUrls: string[];
  deletingMediaKey: string;
  onConfirmDeleteFinishedImage: (img: FinishedImageItem) => void;
  onSkuChange?: (next?: JdSkuPoolItem) => void;
}

export const JdGraphicRightPane: React.FC<JdGraphicRightPaneProps> = ({
  auditMode = false,
  editableCopy = false,
  rightColStyle,
  rightScrollStyle,
  rightBottomBar,
  sku,
  forcedPost,
  activePost,
  sortedPosts,
  safePostIdx,
  onChangeActivePostIdx,
  onSelectPost,
  editableImages,
  isSalvageMode,
  rightViewMode,
  onChangeRightViewMode,
  maxSlots,
  selectedSlot,
  onChangeSelectedSlot,
  occupiedSlotMap,
  postGenMode,
  onChangePostGenMode,
  envMode,
  generatingPost,
  generatingMultiview,
  savingFilter,
  filtering,
  mvReady,
  totalRawImages,
  recipeSkipState,
  isRecipeOrchestrated,
  onTriggerOrchestrate,
  onOpenPromptPreview,
  onGenerateAutoPost,
  onRegenerateOccupiedSlot,
  canAuditData,
  galleryAuditingId,
  onGalleryAuditPost,
  finishedImages,
  finishedImageUrls,
  deletingMediaKey,
  onConfirmDeleteFinishedImage,
  onSkuChange,
}) => {
  const { token } = theme.useToken();
  const occupiedSelectedPost = occupiedSlotMap.get(selectedSlot);

  return (
    <Col
      xs={24}
      lg={15}
      xl={15}
      xxl={16}
      style={{
        borderLeft: `1px solid ${token.colorSplit}`,
        display: 'flex',
        flexDirection: 'column',
        minWidth: 0,
        ...rightColStyle,
      }}
    >
      <div
        style={{
          width: '100%',
          minWidth: 0,
          paddingLeft: 4,
          flex: 1,
          display: 'flex',
          flexDirection: 'column',
          ...rightScrollStyle,
        }}
      >
        {editableImages &&
        sku?.id &&
        !isSalvageMode &&
        forcedPost === undefined ? (
          <Flex
            vertical
            gap={8}
            style={{
              marginBottom: 14,
              padding: '10px 14px',
              borderRadius: 10,
              background: token.colorFillQuaternary,
              border: `1px solid ${token.colorBorderSecondary}`,
            }}
          >
            <Flex
              justify="space-between"
              align="center"
              wrap="wrap"
              gap={10}
            >
              <Space size={8} wrap align="center">
                <Text strong style={{ fontSize: 13 }}>
                  生图槽位
                </Text>
                <Select
                  size="small"
                  style={{ width: 150 }}
                  value={selectedSlot}
                  disabled={generatingPost}
                  onChange={(val) => onChangeSelectedSlot(Number(val))}
                  options={Array.from({ length: maxSlots }, (_, idx) => {
                    const slotNo = idx + 1;
                    const existing = occupiedSlotMap.get(slotNo);
                    return {
                      value: slotNo,
                      label: existing
                        ? `槽位 ${slotNo}（已生成）`
                        : `槽位 ${slotNo}（空闲）`,
                    };
                  })}
                />
                <Tooltip title="切换「单图四镜直出」或「4K 2×2 四宫格去缝裁切」">
                  <Segmented
                    size="small"
                    value={postGenMode}
                    disabled={generatingPost}
                    onChange={(val) =>
                      onChangePostGenMode(val === 'grid' ? 'grid' : 'single')
                    }
                    options={[
                      { label: '单图直出', value: 'single' },
                      { label: '4K 四宫格', value: 'grid' },
                    ]}
                  />
                </Tooltip>
                <Tooltip title="编排 Prompt 预演">
                  <Button
                    size="small"
                    icon={<ExperimentOutlined />}
                    disabled={generatingPost}
                    onClick={() => {
                      onTriggerOrchestrate();
                      onOpenPromptPreview();
                    }}
                  />
                </Tooltip>
                {occupiedSelectedPost ? (
                  <Popconfirm
                    title={`重生成槽位 ${selectedSlot} 图文？`}
                    description={
                      postGenMode === 'grid'
                        ? '将基于最新编排重新生成 4K 2×2 四宫格母版并原子替换当前槽位稿件（保留旧配方防重），智能去缝裁切为 4 张 3:4 成图与种草文案。'
                        : '将基于最新编排重新并发直出 4 张 4K 成图并原子替换当前槽位稿件（保留旧配方防重）与种草文案。'
                    }
                    okText="确认重生成"
                    cancelText="取消"
                    disabled={
                      generatingMultiview ||
                      savingFilter ||
                      filtering ||
                      generatingPost ||
                      Boolean(
                        recipeSkipState?.key === `${sku.id}-${selectedSlot}` &&
                          recipeSkipState.skipped,
                      )
                    }
                    onConfirm={() =>
                      onRegenerateOccupiedSlot(occupiedSelectedPost)
                    }
                  >
                    <Tooltip
                      title={
                        recipeSkipState?.key === `${sku.id}-${selectedSlot}` &&
                        recipeSkipState.skipped
                          ? `已智能跳过：${recipeSkipState.reason || '缺匹配场景/资产'}`
                          : undefined
                      }
                    >
                      <Button
                        size="small"
                        icon={<ReloadOutlined />}
                        loading={generatingPost}
                        disabled={
                          generatingMultiview ||
                          savingFilter ||
                          filtering ||
                          Boolean(
                            recipeSkipState?.key ===
                              `${sku.id}-${selectedSlot}` &&
                              recipeSkipState.skipped,
                          )
                        }
                      >
                        {generatingPost
                          ? postGenMode === 'grid'
                            ? '4K 四宫格裁切中...'
                            : '单图直出生成中...'
                          : recipeSkipState?.key ===
                                `${sku.id}-${selectedSlot}` &&
                              recipeSkipState.skipped
                            ? '缺场景已跳过'
                            : '重生成本槽位'}
                      </Button>
                    </Tooltip>
                  </Popconfirm>
                ) : (
                  <Tooltip
                    title={
                      recipeSkipState?.key === `${sku.id}-${selectedSlot}` &&
                      recipeSkipState.skipped
                        ? `已智能跳过：${recipeSkipState.reason || '缺匹配场景/资产'}`
                        : undefined
                    }
                  >
                    <Button
                      type="primary"
                      size="small"
                      icon={<ThunderboltOutlined />}
                      loading={generatingPost}
                      disabled={
                        generatingMultiview ||
                        savingFilter ||
                        filtering ||
                        (!mvReady && totalRawImages === 0) ||
                        sortedPosts.length >= maxSlots ||
                        Boolean(
                          recipeSkipState?.key ===
                            `${sku.id}-${selectedSlot}` &&
                            recipeSkipState.skipped,
                        )
                      }
                      onClick={onGenerateAutoPost}
                    >
                      {generatingPost
                        ? postGenMode === 'grid'
                          ? '4K 四宫格裁切中...'
                          : '单图直出生成中...'
                        : recipeSkipState?.key ===
                              `${sku.id}-${selectedSlot}` &&
                            recipeSkipState.skipped
                          ? '缺场景已跳过'
                          : postGenMode === 'grid'
                            ? '一键 4K 四宫格直出'
                            : '一键单图直出图文'}
                    </Button>
                  </Tooltip>
                )}
                <Text type="secondary" style={{ fontSize: 12 }}>
                  已产 {sortedPosts.length}/{maxSlots} 篇
                </Text>
              </Space>

              {sortedPosts.length > 0 && (
                <Space size={8} wrap>
                  {sortedPosts.length > 1 && rightViewMode === 'single' && (
                    <Segmented
                      size="small"
                      value={safePostIdx}
                      onChange={(val) => onChangeActivePostIdx(Number(val))}
                      options={sortedPosts.map((_p, idx) => ({
                        label: `成品 ${idx + 1}`,
                        value: idx,
                      }))}
                    />
                  )}
                  <Segmented
                    size="small"
                    value={rightViewMode}
                    onChange={(val) =>
                      onChangeRightViewMode(val as 'single' | 'gallery')
                    }
                    options={[
                      { label: '单篇精审', value: 'single' },
                      {
                        label: `穿搭精选画廊 (${sortedPosts.length}/${maxSlots})`,
                        value: 'gallery',
                      },
                    ]}
                  />
                </Space>
              )}
            </Flex>
            {generatingPost && (
              <Text type="secondary" style={{ fontSize: 12 }}>
                {postGenMode === 'grid'
                  ? '正在基于 16:9 多视图生成 4K 2×2 四宫格母版，执行无损去缝裁切 4 张 3:4 成图（1440×1920）并撰写质检文案...'
                  : '正在基于唯一 16:9 多视图并发直出 4 张 3:4 4K 实拍成图（1440×1920）并撰写质检文案...'}
              </Text>
            )}
          </Flex>
        ) : (
          !auditMode &&
          sortedPosts.length > 0 && (
            <Flex
              justify="space-between"
              align="center"
              wrap="wrap"
              gap={8}
              style={{ marginBottom: 12 }}
            >
              {sortedPosts.length > 1 ? (
                <Segmented
                  size="small"
                  value={
                    forcedPost
                      ? Math.max(
                          0,
                          sortedPosts.findIndex((p) => p.id === forcedPost.id),
                        )
                      : safePostIdx
                  }
                  onChange={(val) => {
                    const targetPost = sortedPosts[Number(val)];
                    if (forcedPost !== undefined) {
                      if (targetPost) onSelectPost?.(targetPost);
                    } else {
                      onChangeActivePostIdx(Number(val));
                    }
                  }}
                  options={sortedPosts.map((p, idx) => ({
                    label: `槽位 ${p.slotIndex || idx + 1}`,
                    value: idx,
                  }))}
                />
              ) : (
                <span />
              )}
              <Segmented
                size="small"
                value={rightViewMode}
                onChange={(val) =>
                  onChangeRightViewMode(val as 'single' | 'gallery')
                }
                options={[
                  { label: '单篇精审', value: 'single' },
                  {
                    label: `穿搭精选画廊 (${sortedPosts.length}/${maxSlots})`,
                    value: 'gallery',
                  },
                ]}
              />
            </Flex>
          )
        )}

        {rightViewMode === 'gallery' && !isSalvageMode ? (
          <JdOutfitSelectionGallery
            sku={sku}
            posts={sortedPosts}
            activePostId={activePost?.id}
            maxSlots={maxSlots}
            auditMode={auditMode}
            canAudit={canAuditData}
            auditingPostId={galleryAuditingId}
            onSelectPost={(targetPost, switchToSingle) => {
              const foundIdx = sortedPosts.findIndex(
                (p) => p.id === targetPost.id,
              );
              if (forcedPost !== undefined) {
                onSelectPost?.(targetPost);
              } else if (foundIdx >= 0) {
                onChangeActivePostIdx(foundIdx);
              }
              if (switchToSingle) {
                onChangeRightViewMode('single');
              }
            }}
            onAuditPost={onGalleryAuditPost}
          />
        ) : (
          <>
            {finishedImages.length > 0 ? (
              <JdImagePreviewGroup rawUrls={finishedImageUrls}>
                <div
                  style={{
                    flexShrink: 0,
                    display: 'grid',
                    gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
                    gap: 14,
                  }}
                >
                  {finishedImages.map((img) => {
                    const canDeleteSingle =
                      !isSalvageMode &&
                      Boolean(activePost?.id && img.mediaFile) &&
                      finishedImages.length > 3;
                    return (
                      <div
                        key={img.key}
                        style={{
                          position: 'relative',
                          aspectRatio: '3 / 4',
                          borderRadius: 10,
                          overflow: 'hidden',
                          border: `1px solid ${token.colorBorderSecondary}`,
                          background: token.colorFillQuaternary,
                        }}
                      >
                        <JdGridPreviewImage rawUrl={img.url} />
                        {canDeleteSingle && (
                          <Tooltip title="删除此图（最少保留 3 张）">
                            <button
                              type="button"
                              aria-label="删除成品图"
                              disabled={Boolean(deletingMediaKey)}
                              onClick={(ev) => {
                                ev.stopPropagation();
                                onConfirmDeleteFinishedImage(img);
                              }}
                              style={{
                                position: 'absolute',
                                top: 8,
                                right: 8,
                                width: 24,
                                height: 24,
                                borderRadius: 999,
                                border: 'none',
                                background: 'rgba(15, 23, 42, 0.56)',
                                color: '#ffffff',
                                cursor: deletingMediaKey
                                  ? 'not-allowed'
                                  : 'pointer',
                                display: 'inline-flex',
                                alignItems: 'center',
                                justifyContent: 'center',
                                padding: 0,
                                zIndex: 2,
                              }}
                            >
                              {deletingMediaKey === img.key ? (
                                <LoadingOutlined style={{ fontSize: 12 }} />
                              ) : (
                                <CloseOutlined style={{ fontSize: 11 }} />
                              )}
                            </button>
                          </Tooltip>
                        )}
                      </div>
                    );
                  })}
                </div>
              </JdImagePreviewGroup>
            ) : (
              <div
                style={{
                  flexShrink: 0,
                  display: 'grid',
                  gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
                  gap: 14,
                }}
              >
                {PLACEHOLDER_SLOTS.map((slotKey) => (
                  <Flex
                    key={slotKey}
                    vertical
                    align="center"
                    justify="center"
                    gap={6}
                    style={{
                      position: 'relative',
                      aspectRatio: '3 / 4',
                      borderRadius: 10,
                      border: `1px dashed ${token.colorBorderSecondary}`,
                      background: token.colorFillQuaternary,
                      color: token.colorTextTertiary,
                      padding: 12,
                      textAlign: 'center',
                    }}
                  >
                    <PictureOutlined
                      style={{ fontSize: 22, color: token.colorTextQuaternary }}
                    />
                    <Text
                      style={{
                        fontSize: 12.5,
                        color: token.colorTextTertiary,
                      }}
                    >
                      待生成成品图
                    </Text>
                  </Flex>
                ))}
              </div>
            )}

            <JdSeedPostCopyCard
              post={activePost}
              sku={sku}
              isSalvageMode={isSalvageMode}
              auditMode={auditMode}
              editable={Boolean((editableImages || editableCopy) && !isSalvageMode)}
              onPostSaved={() => onSkuChange?.()}
            />

            {!auditMode && sku?.id && !isSalvageMode && (
              <JdGraphicPromptWorkspaceCard
                skuId={sku.id}
                contentId={activePost?.id}
                slotIndex={
                  activePost?.slotIndex ||
                  (forcedPost !== undefined ? 1 : selectedSlot)
                }
                postMode={postGenMode}
                envMode={envMode}
                orchestrateTriggered={isRecipeOrchestrated}
                onTriggerOrchestrate={onTriggerOrchestrate}
                onOpenPromptPreview={() => {
                  onTriggerOrchestrate();
                  onOpenPromptPreview();
                }}
              />
            )}
          </>
        )}
      </div>
      {rightBottomBar}
    </Col>
  );
};
