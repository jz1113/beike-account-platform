import {
  CheckOutlined,
  CloseOutlined,
  CopyOutlined,
  DownOutlined,
  LinkOutlined,
  LoadingOutlined,
  PictureOutlined,
  PlusOutlined,
  ReloadOutlined,
  RobotOutlined,
  SearchOutlined,
  StarFilled,
  StarOutlined,
  UpOutlined,
} from '@ant-design/icons';
import {
  App,
  Button,
  Col,
  Flex,
  Input,
  Space,
  Tag,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import React from 'react';
import type { JdContentItem, JdSkuPoolItem } from '@/services/manage/types';
import { toSafeHttpUrl } from '@/utils/safeUrl';
import {
  JdGridPreviewImage,
  JdImagePreviewGroup,
} from './JdSafeImage';
import { JdSkuVisualRecipeCard } from './JdSkuVisualRecipeCard';
import type { JdPartitionedImages } from './jdGraphicSplitHelpers';
import type { CleanJdSpecItem } from './jdSkuSpecCleaner';

const { Text } = Typography;

export interface JdGraphicLeftPaneProps {
  /** 纯净审核模式：精简流水线噪声，提纯商品真值核验顺序 */
  auditMode?: boolean;
  /** 左栏外层与内容滚动容器样式，以及底部固定辅助工具栏 */
  leftColStyle?: React.CSSProperties;
  leftScrollStyle?: React.CSSProperties;
  leftBottomBar?: React.ReactNode;
  sku?: JdSkuPoolItem | null;
  fallbackItem?: Partial<JdContentItem> | null;
  headerExtra?: React.ReactNode;
  displayTitle: string;
  displaySkuId: string;
  displayPrice: number;
  categoryText: string;
  rightViewMode: 'single' | 'gallery';
  onToggleRightViewMode: () => void;
  sortedPostsCount: number;
  maxSlots: number;
  cleanedSpecs: { rows: CleanJdSpecItem[]; filteredNoiseCount: number };
  specRows: CleanJdSpecItem[];
  visibleSpecRows: CleanJdSpecItem[];
  specSearch: string;
  onSpecSearchChange: (val: string) => void;
  specExpanded: boolean;
  onToggleSpecExpanded: () => void;
  partitioned: JdPartitionedImages;
  isSalvageMode: boolean;
  salvageBusy: boolean;
  salvageSelectedUrls: string[];
  salvagePrimaryUrl: string;
  onSetSalvagePrimaryUrl: (url: string) => void;
  onToggleSalvageSelect: (url: string) => void;
  salvageDragActive: boolean;
  setSalvageDragActive: (active: boolean) => void;
  uploadingSalvage: boolean;
  uploadInputRef: React.RefObject<HTMLInputElement | null>;
  onUploadSalvageRefImages: (files: FileList | File[] | null) => void;
  collectedImages: string[];
  totalRawImages: number;
  cleanFilterSummary: string;
  editableImages?: boolean;
  filtering: boolean;
  savingFilter: boolean;
  onRunAiFilter: () => void;
  onSetPrimaryImage: (url: string) => void;
  onRejectImage: (url: string) => void;
  mvReady: boolean;
  mvGenerating: boolean;
  mvFailed: boolean;
  generatingMultiview: boolean;
  acceptingMultiview?: boolean;
  generatingPost: boolean;
  cleanMvSummary: string;
  onGenerateMultiview: () => void;
  onAcceptMultiview?: () => void;
  activePostId?: number;
  activeRecipeSlot: number;
  envMode: 'multi_angle' | 'single';
  onEnvModeChange: (mode: 'multi_angle' | 'single') => void;
  onRecipeSkipStateChange: (skipped: boolean, reason?: string) => void;
  isRecipeOrchestrated: boolean;
  onTriggerOrchestrate: () => void;
  onOpenAssetLibrary: (kind?: string) => void;
}

const hasDraggedFiles = (ev: React.DragEvent) =>
  Array.from(ev.dataTransfer?.types || []).includes('Files');

export const JdGraphicLeftPane: React.FC<JdGraphicLeftPaneProps> = ({
  auditMode = false,
  leftColStyle,
  leftScrollStyle,
  leftBottomBar,
  sku,
  fallbackItem,
  headerExtra,
  displayTitle,
  displaySkuId,
  displayPrice,
  categoryText,
  rightViewMode,
  onToggleRightViewMode,
  sortedPostsCount,
  maxSlots,
  cleanedSpecs,
  specRows,
  visibleSpecRows,
  specSearch,
  onSpecSearchChange,
  specExpanded,
  onToggleSpecExpanded,
  partitioned,
  isSalvageMode,
  salvageBusy,
  salvageSelectedUrls,
  salvagePrimaryUrl,
  onSetSalvagePrimaryUrl,
  onToggleSalvageSelect,
  salvageDragActive,
  setSalvageDragActive,
  uploadingSalvage,
  uploadInputRef,
  onUploadSalvageRefImages,
  collectedImages,
  totalRawImages,
  cleanFilterSummary,
  editableImages,
  filtering,
  savingFilter,
  onRunAiFilter,
  onSetPrimaryImage,
  onRejectImage,
  mvReady,
  mvGenerating,
  mvFailed,
  generatingMultiview,
  acceptingMultiview = false,
  generatingPost,
  cleanMvSummary,
  onGenerateMultiview,
  onAcceptMultiview,
  activePostId,
  activeRecipeSlot,
  envMode,
  onEnvModeChange,
  onRecipeSkipStateChange,
  isRecipeOrchestrated,
  onTriggerOrchestrate,
  onOpenAssetLibrary,
}) => {
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const multiview = sku?.multiview;

  const multiviewCard = (editableImages || mvReady) && (
    <div
      style={{
        borderRadius: auditMode ? 10 : 8,
        padding: auditMode ? '10px 12px' : '10px 12px',
        border: `1px solid ${token.colorBorderSecondary}`,
        background: token.colorBgContainer,
      }}
    >
      <Flex
        justify="space-between"
        align="center"
        wrap="wrap"
        gap={8}
        style={{ marginBottom: 8 }}
      >
        <Space size={8} align="center">
          <Text strong style={{ fontSize: 13, color: token.colorText }}>
            {auditMode
              ? '商品多视图真值'
              : '① 商品多视图（@图1 · 16:9 实物档案板）'}
          </Text>
          <Tag
            color={
              mvReady
                ? 'green'
                : mvGenerating
                  ? 'processing'
                  : mvFailed
                    ? 'red'
                    : 'default'
            }
            style={{ margin: 0, fontSize: 11 }}
          >
            {mvReady
              ? '已就绪'
              : mvGenerating
                ? '生成中'
                : mvFailed
                  ? '生成失败'
                  : '待生成'}
          </Tag>
          {mvReady && multiview && (
            <Tag
              color={multiview.hasBack ? 'blue' : 'gold'}
              style={{ margin: 0, fontSize: 11 }}
            >
              {multiview.hasBack ? '正/背已实证' : '仅正面·禁背面'}
            </Tag>
          )}
        </Space>

        {editableImages && mvReady && (
          <Button
            size="small"
            icon={<ReloadOutlined />}
            loading={generatingMultiview}
            disabled={filtering || savingFilter || generatingPost}
            onClick={onGenerateMultiview}
            style={{ borderRadius: 6, fontSize: 12 }}
          >
            重生成
          </Button>
        )}
      </Flex>

      {mvGenerating ? (
        <Flex
          vertical
          align="center"
          justify="center"
          gap={8}
          style={{
            aspectRatio: '16 / 9',
            borderRadius: 8,
            border: `1px dashed ${token.colorPrimaryBorder}`,
            background: token.colorPrimaryBg,
            padding: 12,
            textAlign: 'center',
          }}
        >
          <LoadingOutlined
            style={{
              fontSize: 20,
              color: token.colorPrimary,
            }}
          />
          <Text
            style={{
              fontSize: 12,
              color: token.colorPrimary,
            }}
          >
            正在基于上方 SKU 净图编译 16:9 4K 多视图档案板...
          </Text>
        </Flex>
      ) : mvReady && multiview?.url ? (
        <Flex vertical gap={6}>
          <div
            style={{
              aspectRatio: '16 / 9',
              borderRadius: 8,
              overflow: 'hidden',
              border: `1px solid ${token.colorBorderSecondary}`,
              background: '#ffffff',
            }}
          >
            <JdGridPreviewImage
              rawUrl={multiview.url}
              alt="生成多视图"
              width="100%"
              height="100%"
              priority="high"
              style={{
                objectFit: 'contain',
                display: 'block',
                background: '#ffffff',
              }}
            />
          </div>
          {cleanMvSummary && multiview.summary?.includes('建议重生成') && (
            <Tooltip title={multiview.summary}>
              <div
                style={{
                  fontSize: 11.5,
                  lineHeight: 1.45,
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                  color: token.colorWarningText,
                }}
              >
                {cleanMvSummary}
              </div>
            </Tooltip>
          )}
        </Flex>
      ) : (
        <Flex
          vertical
          align="center"
          justify="center"
          gap={8}
          style={{
            borderRadius: 8,
            border: `1px dashed ${mvFailed ? token.colorErrorBorder : token.colorBorder}`,
            background: token.colorFillQuaternary,
            padding: 12,
            textAlign: 'center',
            ...(mvFailed && multiview?.url ? {} : { aspectRatio: '16 / 9' }),
          }}
        >
          {mvFailed && multiview?.url ? (
            <div
              style={{
                width: '100%',
                aspectRatio: '16 / 9',
                borderRadius: 8,
                overflow: 'hidden',
                border: `1px solid ${token.colorBorderSecondary}`,
                background: '#ffffff',
              }}
            >
              <JdGridPreviewImage
                rawUrl={multiview.url}
                alt="生成多视图"
                width="100%"
                height="100%"
                priority="high"
                style={{
                  objectFit: 'contain',
                  display: 'block',
                  background: '#ffffff',
                }}
              />
            </div>
          ) : (
            <>
              <PictureOutlined
                style={{
                  fontSize: 20,
                  color: token.colorTextTertiary,
                }}
              />
              <Text
                type="secondary"
                style={{
                  fontSize: 11.5,
                  lineHeight: 1.5,
                  maxWidth: 300,
                }}
              >
                提交上方保留的全部 SKU 图片生成唯一 16:9 多视图锚点（缺背不造背
                · 无字防串字）
              </Text>
            </>
          )}
          {mvFailed && multiview?.error && (
            <Text type="danger" style={{ fontSize: 11.5, maxWidth: 340 }}>
              {multiview.error}
            </Text>
          )}
          {editableImages && (
            <Space wrap size={8}>
              {mvFailed && multiview?.url && onAcceptMultiview && (
                <Button
                  color="green"
                  variant="solid"
                  size="small"
                  icon={<CheckOutlined />}
                  loading={acceptingMultiview}
                  disabled={
                    filtering ||
                    savingFilter ||
                    generatingMultiview ||
                    generatingPost
                  }
                  onClick={onAcceptMultiview}
                  style={{ borderRadius: 6 }}
                >
                  能用 · 返回制作池
                </Button>
              )}
              <Button
                type={mvFailed && multiview?.url ? 'default' : 'primary'}
                size="small"
                icon={<RobotOutlined />}
                loading={generatingMultiview}
                disabled={
                  totalRawImages === 0 ||
                  filtering ||
                  savingFilter ||
                  acceptingMultiview ||
                  generatingPost
                }
                onClick={onGenerateMultiview}
                style={{ borderRadius: 6 }}
              >
                {mvFailed ? '重新生成多视图' : '生成多视图'}
              </Button>
            </Space>
          )}
        </Flex>
      )}
    </div>
  );

  const rawCollectedCard = (
    <div>
      {!auditMode && (
        <Flex
          justify="space-between"
          align="center"
          style={{ marginBottom: 6, paddingInline: 2 }}
        >
          <Text
            style={{
              fontSize: 11.5,
              fontWeight: 600,
              color: token.colorTextTertiary,
              letterSpacing: 0.4,
            }}
          >
            02 采集素材源
          </Text>
          {partitioned.filterModel && (
            <Text
              style={{
                fontSize: 11,
                color: token.colorTextQuaternary,
              }}
            >
              筛选模型：{partitioned.filterModel}
            </Text>
          )}
        </Flex>
      )}

      <div
        style={{
          borderRadius: 10,
          padding: auditMode ? '10px 12px' : '12px 14px',
          border: `1px solid ${token.colorBorderSecondary}`,
          background: token.colorBgContainer,
        }}
      >
        <Flex
          justify="space-between"
          align="center"
          wrap="wrap"
          gap={8}
          style={{ marginBottom: 8 }}
        >
          <Space size={8} align="baseline">
            <Text strong style={{ fontSize: 13.5, color: token.colorText }}>
              {isSalvageMode
                ? '全部采集原图（人工回捞待选）'
                : auditMode
                  ? '商详原图'
                  : '采集后 SKU 图片'}
            </Text>
            <Text style={{ fontSize: 12, color: token.colorTextTertiary }}>
              {collectedImages.length} 张
              {isSalvageMode
                ? ` · 已勾选 ${salvageSelectedUrls.length} 张`
                : ''}
            </Text>
          </Space>

          {editableImages &&
            sku?.id &&
            !isSalvageMode &&
            totalRawImages >= 1 && (
              <Button
                size="small"
                type="primary"
                ghost
                icon={<RobotOutlined />}
                loading={filtering}
                disabled={savingFilter}
                onClick={onRunAiFilter}
                style={{ borderRadius: 6, fontSize: 12 }}
              >
                AI 筛图
              </Button>
            )}
        </Flex>

        {isSalvageMode ? (
          <>
            <div
              style={{
                marginBottom: 10,
                padding: '8px 10px',
                borderRadius: 8,
                background: token.gold1,
                color: token.colorText,
                fontSize: 12,
                lineHeight: 1.5,
              }}
            >
              <div style={{ fontWeight: 600, color: token.orange8 }}>
                AI 未找到符合当前 SKU 规格的图片 · 已保留全部原图待回捞
              </div>
              {cleanFilterSummary && (
                <div
                  style={{
                    marginTop: 2,
                    color: token.colorTextSecondary,
                  }}
                >
                  {cleanFilterSummary}
                </div>
              )}
            </div>
            <input
              ref={uploadInputRef}
              type="file"
              multiple
              accept="image/jpeg,image/png,image/webp,image/gif,image/*"
              style={{ display: 'none' }}
              onChange={(ev) => onUploadSalvageRefImages(ev.target.files)}
            />
          </>
        ) : (
          !auditMode &&
          cleanFilterSummary &&
          partitioned.filterStatus !== 'none' && (
            <Tooltip
              title={`${partitioned.summary}${
                partitioned.filterModel
                  ? `（筛选模型：${partitioned.filterModel}）`
                  : ''
              }`}
            >
              <div
                style={{
                  marginBottom: 8,
                  fontSize: 11.5,
                  color: token.colorTextSecondary,
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {cleanFilterSummary}
              </div>
            </Tooltip>
          )
        )}

        {collectedImages.length > 0 || isSalvageMode ? (
          <JdImagePreviewGroup rawUrls={collectedImages}>
            <div
              onDragEnter={(ev) => {
                if (!isSalvageMode || !hasDraggedFiles(ev)) return;
                ev.preventDefault();
                ev.stopPropagation();
                if (!salvageBusy) setSalvageDragActive(true);
              }}
              onDragOver={(ev) => {
                if (!isSalvageMode || !hasDraggedFiles(ev)) return;
                ev.preventDefault();
                ev.stopPropagation();
                if (!salvageBusy) {
                  ev.dataTransfer.dropEffect = 'copy';
                  setSalvageDragActive(true);
                }
              }}
              onDragLeave={(ev) => {
                if (!isSalvageMode) return;
                if (
                  !ev.currentTarget.contains(ev.relatedTarget as Node | null)
                ) {
                  setSalvageDragActive(false);
                }
              }}
              onDrop={(ev) => {
                if (!isSalvageMode || !hasDraggedFiles(ev)) return;
                ev.preventDefault();
                ev.stopPropagation();
                setSalvageDragActive(false);
                if (!salvageBusy) {
                  onUploadSalvageRefImages(ev.dataTransfer?.files || null);
                }
              }}
              style={{
                display: 'grid',
                gridTemplateColumns: auditMode
                  ? 'repeat(5, minmax(0, 1fr))'
                  : 'repeat(auto-fill, minmax(68px, 1fr))',
                gap: auditMode ? 6 : 8,
              }}
            >
              {partitioned.kept.map((entry, idx) => {
                const isSalvageSelected = isSalvageMode
                  ? salvageSelectedUrls.includes(entry.url)
                  : false;
                const effectiveSalvagePrimary = salvageSelectedUrls.includes(
                  salvagePrimaryUrl,
                )
                  ? salvagePrimaryUrl
                  : salvageSelectedUrls[0] || '';
                const isPrimary = isSalvageMode
                  ? isSalvageSelected && entry.url === effectiveSalvagePrimary
                  : entry.role === 'primary' ||
                    (idx === 0 &&
                      !partitioned.kept.some((k) => k.role === 'primary'));

                return (
                  <div
                    key={entry.url}
                    style={{
                      position: 'relative',
                      aspectRatio: '1 / 1',
                      borderRadius: 8,
                      overflow: 'hidden',
                      border: isSalvageMode
                        ? isSalvageSelected
                          ? `2px solid ${token.colorPrimary}`
                          : `1px solid ${token.colorBorderSecondary}`
                        : isPrimary
                          ? `1.5px solid ${token.colorPrimary}`
                          : `1px solid ${token.colorBorderSecondary}`,
                      background: token.colorFillQuaternary,
                    }}
                  >
                    <JdGridPreviewImage rawUrl={entry.url} priority="low" />
                    {isSalvageMode ? (
                      <>
                        {isSalvageSelected && (
                          <Tooltip
                            title={isPrimary ? '当前回捞主图' : '设为回捞主图'}
                          >
                            <button
                              type="button"
                              disabled={savingFilter || isPrimary}
                              onClick={(ev) => {
                                ev.stopPropagation();
                                onSetSalvagePrimaryUrl(entry.url);
                              }}
                              style={{
                                position: 'absolute',
                                top: 4,
                                left: 4,
                                height: 20,
                                padding: '0 5px',
                                borderRadius: 99,
                                border: 'none',
                                background: isPrimary
                                  ? token.colorPrimary
                                  : 'rgba(15, 23, 42, 0.56)',
                                color: '#fff',
                                fontSize: 10.5,
                                lineHeight: '20px',
                                cursor: isPrimary ? 'default' : 'pointer',
                                display: 'inline-flex',
                                alignItems: 'center',
                                gap: 2,
                              }}
                            >
                              {isPrimary ? (
                                <>
                                  <StarFilled style={{ fontSize: 10 }} />
                                  <span>主图</span>
                                </>
                              ) : (
                                <StarOutlined style={{ fontSize: 10 }} />
                              )}
                            </button>
                          </Tooltip>
                        )}
                        <button
                          type="button"
                          disabled={savingFilter}
                          onClick={(ev) => {
                            ev.stopPropagation();
                            onToggleSalvageSelect(entry.url);
                          }}
                          style={{
                            position: 'absolute',
                            left: 0,
                            right: 0,
                            bottom: 0,
                            height: 22,
                            border: 'none',
                            background: isSalvageSelected
                              ? token.colorPrimary
                              : 'rgba(15, 23, 42, 0.65)',
                            color: '#fff',
                            fontSize: 11,
                            fontWeight: isSalvageSelected ? 600 : 400,
                            cursor: 'pointer',
                            display: 'flex',
                            alignItems: 'center',
                            justifyContent: 'center',
                            gap: 3,
                          }}
                        >
                          {isSalvageSelected ? (
                            <>
                              <CheckOutlined style={{ fontSize: 10 }} />
                              <span>已选回捞</span>
                            </>
                          ) : (
                            <span>勾选回捞</span>
                          )}
                        </button>
                      </>
                    ) : (
                      editableImages &&
                      sku?.id && (
                        <>
                          <Tooltip
                            title={isPrimary ? '当前主图' : '设为当前 SKU 主图'}
                          >
                            <button
                              type="button"
                              disabled={savingFilter || isPrimary}
                              onClick={(ev) => {
                                ev.stopPropagation();
                                onSetPrimaryImage(entry.url);
                              }}
                              style={{
                                position: 'absolute',
                                top: 4,
                                left: 4,
                                height: 20,
                                padding: '0 5px',
                                borderRadius: 99,
                                border: 'none',
                                background: isPrimary
                                  ? token.colorPrimary
                                  : 'rgba(15, 23, 42, 0.56)',
                                color: '#fff',
                                fontSize: 10.5,
                                lineHeight: '20px',
                                cursor: isPrimary ? 'default' : 'pointer',
                                display: 'inline-flex',
                                alignItems: 'center',
                                gap: 2,
                              }}
                            >
                              {isPrimary ? (
                                <>
                                  <StarFilled style={{ fontSize: 10 }} />
                                  <span>主图</span>
                                </>
                              ) : (
                                <StarOutlined style={{ fontSize: 10 }} />
                              )}
                            </button>
                          </Tooltip>
                          {collectedImages.length > 1 && (
                            <Tooltip title="删除（不属于当前 SKU）">
                              <button
                                type="button"
                                disabled={savingFilter}
                                onClick={(ev) => {
                                  ev.stopPropagation();
                                  onRejectImage(entry.url);
                                }}
                                style={{
                                  position: 'absolute',
                                  top: 4,
                                  right: 4,
                                  width: 20,
                                  height: 20,
                                  borderRadius: 99,
                                  border: 'none',
                                  background: 'rgba(15, 23, 42, 0.62)',
                                  color: '#fff',
                                  cursor: 'pointer',
                                  display: 'inline-flex',
                                  alignItems: 'center',
                                  justifyContent: 'center',
                                  padding: 0,
                                }}
                              >
                                <CloseOutlined style={{ fontSize: 10 }} />
                              </button>
                            </Tooltip>
                          )}
                        </>
                      )
                    )}
                  </div>
                );
              })}
              {isSalvageMode && (
                <Tooltip title="点击选择或直接拖拽实拍图到此网格">
                  <button
                    type="button"
                    data-testid="salvage-upload-tile"
                    disabled={salvageBusy}
                    onClick={() => uploadInputRef.current?.click()}
                    style={{
                      aspectRatio: '1 / 1',
                      width: '100%',
                      padding: 6,
                      borderRadius: 8,
                      border: salvageDragActive
                        ? `1.5px dashed ${token.colorPrimary}`
                        : `1.5px dashed ${token.colorBorder}`,
                      background: salvageDragActive
                        ? token.colorPrimaryBg
                        : token.colorFillQuaternary,
                      color: salvageDragActive
                        ? token.colorPrimary
                        : token.colorTextSecondary,
                      cursor: salvageBusy ? 'not-allowed' : 'pointer',
                      opacity: salvageBusy && !uploadingSalvage ? 0.6 : 1,
                      display: 'flex',
                      flexDirection: 'column',
                      alignItems: 'center',
                      justifyContent: 'center',
                      gap: 4,
                      transition: 'all 0.15s ease',
                    }}
                  >
                    {uploadingSalvage ? (
                      <>
                        <LoadingOutlined
                          style={{
                            fontSize: 18,
                            color: token.colorPrimary,
                          }}
                        />
                        <span style={{ fontSize: 11, fontWeight: 500 }}>
                          上传中...
                        </span>
                      </>
                    ) : (
                      <>
                        <PlusOutlined style={{ fontSize: 18 }} />
                        <span
                          style={{
                            fontSize: 11.5,
                            fontWeight: 500,
                            lineHeight: 1.25,
                          }}
                        >
                          补充实拍图
                        </span>
                        <span
                          style={{
                            fontSize: 10.5,
                            color: salvageDragActive
                              ? token.colorPrimary
                              : token.colorTextTertiary,
                            lineHeight: 1.2,
                          }}
                        >
                          {salvageDragActive ? '松开上传' : '点击或拖拽'}
                        </span>
                      </>
                    )}
                  </button>
                </Tooltip>
              )}
            </div>
          </JdImagePreviewGroup>
        ) : (
          <Flex
            align="center"
            justify="center"
            gap={8}
            style={{
              padding: '20px 12px',
              borderRadius: 8,
              background: token.colorFillQuaternary,
              color: token.colorTextTertiary,
              fontSize: 12.5,
            }}
          >
            <PictureOutlined />
            <span>暂未采集到 SKU 图片</span>
          </Flex>
        )}
      </div>
    </div>
  );

  const auditRawImagesCard = (
    <div
      style={{
        borderRadius: 10,
        padding: '10px 12px',
        border: `1px solid ${token.colorBorderSecondary}`,
        background: token.colorBgContainer,
      }}
    >
      <Flex
        justify="space-between"
        align="center"
        wrap="wrap"
        gap={8}
        style={{ marginBottom: 8 }}
      >
        <Text strong style={{ fontSize: 13, color: token.colorText }}>
          商品原图
        </Text>
        <Text style={{ fontSize: 11.5, color: token.colorTextTertiary }}>
          {collectedImages.length} 张
        </Text>
      </Flex>

      {collectedImages.length > 0 ? (
        <JdImagePreviewGroup rawUrls={collectedImages}>
          <div
            style={{
              display: 'grid',
              gridTemplateColumns: 'repeat(6, minmax(0, 1fr))',
              gap: 6,
            }}
          >
            {partitioned.kept.map((entry, idx) => {
              const isPrimary =
                entry.role === 'primary' ||
                (idx === 0 &&
                  !partitioned.kept.some((k) => k.role === 'primary'));
              return (
                <div
                  key={entry.url}
                  style={{
                    position: 'relative',
                    aspectRatio: '1 / 1',
                    borderRadius: 6,
                    overflow: 'hidden',
                    border: isPrimary
                      ? `1.5px solid ${token.colorPrimary}`
                      : `1px solid ${token.colorBorderSecondary}`,
                    background: token.colorFillQuaternary,
                  }}
                >
                  <JdGridPreviewImage rawUrl={entry.url} priority="low" />
                </div>
              );
            })}
          </div>
        </JdImagePreviewGroup>
      ) : (
        <Flex
          align="center"
          justify="center"
          gap={8}
          style={{
            padding: '14px 12px',
            borderRadius: 8,
            background: token.colorFillQuaternary,
            color: token.colorTextTertiary,
            fontSize: 12,
          }}
        >
          <PictureOutlined />
          <span>暂无商品原图</span>
        </Flex>
      )}
    </div>
  );

  const auditStandaloneMultiviewCard = mvReady && multiview?.url && (
    <div
      style={{
        borderRadius: 10,
        padding: '10px 12px',
        border: `1px solid ${token.colorBorderSecondary}`,
        background: token.colorBgContainer,
      }}
    >
      <Flex
        justify="space-between"
        align="center"
        wrap="wrap"
        gap={8}
        style={{ marginBottom: 8 }}
      >
        <Space size={6} align="center">
          <Text strong style={{ fontSize: 13, color: token.colorText }}>
            生成多视图
          </Text>
          <Tag
            color={multiview.hasBack ? 'blue' : 'gold'}
            style={{ margin: 0, fontSize: 11 }}
          >
            {multiview.hasBack ? '正/背已实证' : '仅正面·禁背面'}
          </Tag>
        </Space>
      </Flex>
      <div
        style={{
          display: 'grid',
          gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
          gap: 8,
        }}
      >
        <div
          style={{
            aspectRatio: '16 / 9',
            borderRadius: 8,
            overflow: 'hidden',
            border: `1px solid ${token.colorBorderSecondary}`,
            background: '#ffffff',
          }}
        >
          <JdGridPreviewImage
            rawUrl={multiview.url}
            alt="生成多视图"
            width="100%"
            height="100%"
            priority="high"
            style={{
              objectFit: 'contain',
              display: 'block',
              background: '#ffffff',
            }}
          />
        </div>
      </div>
    </div>
  );

  return (
    <Col
      xs={24}
      lg={9}
      xl={9}
      xxl={8}
      style={{
        display: 'flex',
        flexDirection: 'column',
        ...leftColStyle,
      }}
    >
      <div
        style={{
          flex: 1,
          display: 'flex',
          flexDirection: 'column',
          ...leftScrollStyle,
        }}
      >
        <Flex
          vertical
          gap={auditMode ? 12 : 14}
          data-testid="left-split-column"
          style={{ flex: auditMode ? 'none' : 1 }}
        >
          {!auditMode && headerExtra && <div>{headerExtra}</div>}

          {/* 分区 01 · 商品基础信息 */}
          <div>
            {!auditMode && (
              <Flex
                justify="space-between"
                align="center"
                style={{ marginBottom: 6, paddingInline: 2 }}
              >
                <Text
                  style={{
                    fontSize: 11.5,
                    fontWeight: 600,
                    color: token.colorTextTertiary,
                    letterSpacing: 0.4,
                  }}
                >
                  01 商品基础信息
                </Text>
                {sku?.id && (
                  <Tooltip title="点击查看京东 App「穿搭精选」端侧画廊与多组风格对比">
                    <Button
                      size="small"
                      type={rightViewMode === 'gallery' ? 'primary' : 'text'}
                      ghost={rightViewMode === 'gallery'}
                      onClick={onToggleRightViewMode}
                      style={{
                        height: 22,
                        paddingInline: 8,
                        fontSize: 11.5,
                        borderRadius: 999,
                        color:
                          rightViewMode === 'gallery'
                            ? token.colorPrimary
                            : sortedPostsCount > 1
                              ? token.colorPrimaryText
                              : token.colorTextTertiary,
                        background:
                          rightViewMode === 'gallery'
                            ? token.colorPrimaryBg
                            : sortedPostsCount > 1
                              ? token.colorPrimaryBg
                              : token.colorFillQuaternary,
                        fontVariantNumeric: 'tabular-nums',
                      }}
                    >
                      配额 {sortedPostsCount}/{maxSlots} 篇 · 穿搭画廊
                    </Button>
                  </Tooltip>
                )}
              </Flex>
            )}

            <div
              style={{
                borderRadius: 10,
                padding: auditMode ? '11px 12px' : '13px 14px',
                border: `1px solid ${token.colorBorderSecondary}`,
                background: token.colorBgContainer,
              }}
            >
              <div
                style={{
                  fontSize: 15,
                  fontWeight: 600,
                  lineHeight: 1.5,
                  color: token.colorText,
                  wordBreak: 'break-word',
                }}
              >
                {displayTitle}
              </div>

              {(displaySkuId || sku?.brand) && (
                <Flex
                  justify="space-between"
                  align="center"
                  wrap="wrap"
                  gap={8}
                  style={{ marginTop: 8 }}
                >
                  <Space size={6} wrap align="center">
                    {displaySkuId && (
                      <Tooltip title="点击复制 SKU 编号">
                        <Tag
                          color="blue"
                          onClick={() => {
                            void navigator.clipboard.writeText(displaySkuId);
                            message.success(`已复制 SKU：${displaySkuId}`);
                          }}
                          style={{
                            margin: 0,
                            fontSize: 11.5,
                            cursor: 'pointer',
                            fontVariantNumeric: 'tabular-nums',
                            display: 'inline-flex',
                            alignItems: 'center',
                            gap: 4,
                          }}
                        >
                          <span>SKU {displaySkuId}</span>
                          <CopyOutlined style={{ fontSize: 10.5 }} />
                        </Tag>
                      </Tooltip>
                    )}
                    {sku?.brand && (
                      <Tag style={{ margin: 0, fontSize: 11.5 }}>
                        {sku.brand}
                      </Tag>
                    )}
                  </Space>

                  {(() => {
                    const safeJdHref =
                      toSafeHttpUrl(sku?.productUrl) ||
                      toSafeHttpUrl(fallbackItem?.productUrl) ||
                      (displaySkuId
                        ? `https://item.jd.com/${encodeURIComponent(displaySkuId)}.html`
                        : null);
                    if (!safeJdHref) return null;
                    return (
                      <Tooltip title="查看京东商详原页">
                        <Button
                          size="small"
                          type="link"
                          icon={<LinkOutlined />}
                          href={safeJdHref}
                          target="_blank"
                          rel="noopener noreferrer"
                          style={{
                            padding: 0,
                            height: 'auto',
                            fontSize: 11.5,
                            color: token.colorTextSecondary,
                          }}
                        >
                          商详
                        </Button>
                      </Tooltip>
                    );
                  })()}
                </Flex>
              )}

              {(categoryText || displayPrice > 0) && (
                <Flex
                  justify="space-between"
                  align="center"
                  gap={10}
                  style={{
                    marginTop: 8,
                    padding: '7px 10px',
                    borderRadius: 8,
                    background: token.colorFillQuaternary,
                  }}
                >
                  <div
                    style={{
                      minWidth: 0,
                      flex: 1,
                      fontSize: 12,
                      lineHeight: 1.4,
                      color: token.colorTextSecondary,
                      wordBreak: 'break-word',
                    }}
                  >
                    <span
                      style={{
                        color: token.colorTextTertiary,
                        marginRight: 6,
                      }}
                    >
                      类目
                    </span>
                    <span>{categoryText || '未分类'}</span>
                  </div>

                  {displayPrice > 0 && (
                    <span
                      style={{
                        flexShrink: 0,
                        color: '#e11d48',
                        fontWeight: 700,
                        fontSize: 15.5,
                        fontVariantNumeric: 'tabular-nums',
                        lineHeight: 1,
                      }}
                    >
                      ¥{displayPrice.toFixed(2)}
                    </span>
                  )}
                </Flex>
              )}

              <div
                style={{
                  marginTop: 12,
                  paddingTop: 10,
                  borderTop: `1px solid ${token.colorSplit}`,
                }}
              >
                <Flex
                  justify="space-between"
                  align="center"
                  gap={8}
                  style={{ marginBottom: 8 }}
                >
                  <Space size={6} align="baseline">
                    <Text
                      strong
                      style={{ fontSize: 12.5, color: token.colorText }}
                    >
                      商品参数
                    </Text>
                    <Tooltip
                      title={
                        cleanedSpecs.filteredNoiseCount > 0
                          ? `已自动过滤 ${cleanedSpecs.filteredNoiseCount} 项内部数字分类、零值毛重及重复品牌字段`
                          : undefined
                      }
                    >
                      <Text
                        style={{
                          fontSize: 11.5,
                          color: token.colorTextTertiary,
                        }}
                      >
                        {cleanedSpecs.rows.length} 项
                      </Text>
                    </Tooltip>
                  </Space>

                  <Space size={6}>
                    {cleanedSpecs.rows.length > 4 && (
                      <>
                        <Input
                          size="small"
                          variant="borderless"
                          allowClear
                          style={{
                            width: 108,
                            background: token.colorFillQuaternary,
                            borderRadius: 6,
                          }}
                          prefix={<SearchOutlined />}
                          placeholder="过滤"
                          value={specSearch}
                          onChange={(e) => onSpecSearchChange(e.target.value)}
                        />
                        {!specSearch.trim() && (
                          <Button
                            size="small"
                            type="link"
                            icon={
                              specExpanded ? <UpOutlined /> : <DownOutlined />
                            }
                            onClick={onToggleSpecExpanded}
                            style={{
                              padding: 0,
                              height: 'auto',
                              fontSize: 11.5,
                            }}
                          >
                            {specExpanded ? '收起' : `展开(${specRows.length})`}
                          </Button>
                        )}
                      </>
                    )}
                  </Space>
                </Flex>

                {cleanedSpecs.rows.length > 0 ? (
                  visibleSpecRows.length > 0 ? (
                    <div
                      style={{
                        display: 'grid',
                        gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
                        gap: '6px 8px',
                      }}
                    >
                      {visibleSpecRows.map((row) => (
                        <div
                          key={row.key}
                          style={{
                            gridColumn:
                              row.fullSpan || row.value.length > 10
                                ? '1 / -1'
                                : undefined,
                            padding: '5px 8px',
                            borderRadius: 6,
                            background: token.colorFillQuaternary,
                            display: 'flex',
                            alignItems: 'baseline',
                            gap: 6,
                            fontSize: 12,
                            lineHeight: 1.4,
                            minWidth: 0,
                          }}
                        >
                          <span
                            style={{
                              color: token.colorTextTertiary,
                              flexShrink: 0,
                            }}
                          >
                            {row.key}
                          </span>
                          <span
                            style={{
                              color: token.colorText,
                              fontWeight: 500,
                              wordBreak: 'break-word',
                              minWidth: 0,
                            }}
                          >
                            {row.value}
                          </span>
                        </div>
                      ))}
                    </div>
                  ) : (
                    <div
                      style={{
                        padding: '10px 0',
                        color: token.colorTextTertiary,
                        fontSize: 12,
                      }}
                    >
                      无匹配参数
                    </div>
                  )
                ) : (
                  <div
                    style={{
                      padding: '10px 12px',
                      borderRadius: 8,
                      background: token.colorFillQuaternary,
                      textAlign: 'center',
                      color: token.colorTextTertiary,
                      fontSize: 12,
                    }}
                  >
                    {cleanedSpecs.filteredNoiseCount > 0
                      ? '仅包含内部编码/零值字段，已自动精简'
                      : '暂无有效商品参数'}
                  </div>
                )}
              </div>
            </div>
          </div>

          {auditMode ? (
            <>
              {auditRawImagesCard}
              {sku?.id && !isSalvageMode ? (
                <JdSkuVisualRecipeCard
                  skuId={sku.id}
                  contentId={activePostId}
                  catL3={sku.catL3}
                  slotIndex={activeRecipeSlot}
                  envMode={envMode}
                  onEnvModeChange={onEnvModeChange}
                  onSkipStateChange={onRecipeSkipStateChange}
                  orchestrateTriggered={isRecipeOrchestrated}
                  onTriggerOrchestrate={onTriggerOrchestrate}
                  embedded
                  readonly
                  compactAudit
                  auditMultiview={{
                    url: mvReady ? multiview?.url : undefined,
                    hasBack: multiview?.hasBack,
                  }}
                  onOpenAssetLibrary={onOpenAssetLibrary}
                />
              ) : (
                auditStandaloneMultiviewCard
              )}
            </>
          ) : (
            <>
              {rawCollectedCard}

              {/* 分区 03 · AI 视觉编排与配方 */}
              {sku?.id &&
                !isSalvageMode &&
                (editableImages || mvReady || sku.id > 0) && (
                  <div
                    style={{
                      flex: 1,
                      display: 'flex',
                      flexDirection: 'column',
                    }}
                  >
                    <Flex
                      justify="space-between"
                      align="center"
                      style={{ marginBottom: 6, paddingInline: 2 }}
                    >
                      <Text
                        style={{
                          fontSize: 11.5,
                          fontWeight: 600,
                          color: token.colorTextTertiary,
                          letterSpacing: 0.4,
                        }}
                      >
                        03 AI 视觉编排与配方
                      </Text>
                      {multiview?.model && (
                        <Text
                          style={{
                            fontSize: 11,
                            color: token.colorTextQuaternary,
                          }}
                        >
                          锚点引擎：{multiview.model}
                        </Text>
                      )}
                    </Flex>

                    <div
                      style={{
                        flex: 1,
                        borderRadius: 12,
                        padding: 10,
                        background: token.colorFillQuaternary,
                        border: `1px solid ${token.colorBorderSecondary}`,
                      }}
                    >
                      <Flex vertical gap={10}>
                        {multiviewCard}

                        <JdSkuVisualRecipeCard
                          skuId={sku.id}
                          contentId={activePostId}
                          catL3={sku.catL3}
                          slotIndex={activeRecipeSlot}
                          envMode={envMode}
                          onEnvModeChange={onEnvModeChange}
                          onSkipStateChange={onRecipeSkipStateChange}
                          orchestrateTriggered={isRecipeOrchestrated}
                          onTriggerOrchestrate={onTriggerOrchestrate}
                          embedded
                          readonly={!editableImages}
                          onOpenAssetLibrary={onOpenAssetLibrary}
                        />
                      </Flex>
                    </div>
                  </div>
                )}
            </>
          )}
        </Flex>
      </div>
      {leftBottomBar}
    </Col>
  );
};
