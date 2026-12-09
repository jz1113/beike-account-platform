import { DeleteOutlined, PictureOutlined } from '@ant-design/icons';
import {
  Button,
  Card,
  Col,
  Flex,
  Input,
  Modal,
  Popconfirm,
  Row,
  Select,
  Space,
  Switch,
  Tag,
  Typography,
  theme,
} from 'antd';
import React from 'react';
import type { JdVisualAssetItem } from '@/services/manage/types';
import { JdGridPreviewImage, JdImagePreviewGroup } from './JdSafeImage';
import {
  buildAssetVersionedUrl,
  type EditTagModalState,
  type EnvSceneGroupEntry,
  POSE_CATEGORY_OPTIONS,
  parseViewIndexNumber,
  SCENE_CARRIER_OPTIONS,
  SEASON_TAG_OPTIONS,
  SPACE_ENV_OPTIONS,
  stripEnvViewSuffix,
} from './jdVisualAssetLibraryMeta';
import {
  formatSceneGroupShortLabel,
  resolveVisualAssetTitleAndCode,
} from './jdVisualRecipeHelpers';

const { Text } = Typography;

export interface JdEnvGroupDetailModalProps {
  activeGroup: EnvSceneGroupEntry | null;
  canAuditAssets: boolean;
  togglingId: number | null;
  deletingId: number | null;
  deletingGroupId: string | null;
  onClose: () => void;
  onDeleteGroup: (sceneGroupId: string) => void;
  onToggleAssetEnabled: (item: JdVisualAssetItem, checked: boolean) => void;
  onDeleteAsset: (item: JdVisualAssetItem) => void;
}

export const JdEnvGroupDetailModal: React.FC<JdEnvGroupDetailModalProps> = ({
  activeGroup,
  canAuditAssets,
  togglingId,
  deletingId,
  deletingGroupId,
  onClose,
  onDeleteGroup,
  onToggleAssetEnabled,
  onDeleteAsset,
}) => {
  const { token } = theme.useToken();

  return (
    <Modal
      centered
      width={920}
      open={Boolean(activeGroup)}
      title={
        activeGroup ? (
          <Space size={8} wrap>
            <PictureOutlined style={{ color: token.colorSuccess }} />
            <span>
              {stripEnvViewSuffix(
                resolveVisualAssetTitleAndCode(activeGroup.views[0]).title,
              ) || activeGroup.sceneGroupId}
            </span>
            <Tag color="cyan" style={{ margin: 0 }}>
              {formatSceneGroupShortLabel(activeGroup.sceneGroupId) ||
                activeGroup.sceneGroupId}
            </Tag>
            <Tag color="green" style={{ margin: 0 }}>
              共 {activeGroup.views.length} 视角（已启用{' '}
              {activeGroup.views.filter((v) => v.enabled).length} 张）
            </Tag>
          </Space>
        ) : (
          '实景空镜组视角明细'
        )
      }
      footer={
        activeGroup ? (
          <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
            <Text type="secondary" style={{ fontSize: 12 }}>
              同组同质空镜每次生图无放回抽取 4 张不重复视角；组内启用不足 4
              张时暂停入多视角池。
            </Text>
            <Space>
              {canAuditAssets && (
                <Popconfirm
                  title={`确认删除整组 ${activeGroup.sceneGroupId}？`}
                  description={`将同步删除该组全部 ${activeGroup.views.length} 张视角及组目录。`}
                  okText="删整组"
                  cancelText="取消"
                  okButtonProps={{ danger: true }}
                  onConfirm={() => onDeleteGroup(activeGroup.sceneGroupId)}
                >
                  <Button
                    danger
                    loading={deletingGroupId === activeGroup.sceneGroupId}
                    icon={<DeleteOutlined />}
                  >
                    删除整组
                  </Button>
                </Popconfirm>
              )}
              <Button onClick={onClose}>关闭</Button>
            </Space>
          </Flex>
        ) : null
      }
      onCancel={onClose}
    >
      {activeGroup && (
        <JdImagePreviewGroup
          rawUrls={activeGroup.views
            .map((v) => buildAssetVersionedUrl(v))
            .filter(Boolean)}
        >
          <Row
            gutter={[10, 10]}
            style={{ maxHeight: '62vh', overflowY: 'auto', paddingBlock: 4 }}
          >
            {activeGroup.views.map((v) => {
              const vr = resolveVisualAssetTitleAndCode(v);
              const vNum = parseViewIndexNumber(v, vr.viewIndex);
              const vUrl = buildAssetVersionedUrl(v);
              return (
                <Col key={v.id} xs={12} sm={8} md={6}>
                  <Card
                    size="small"
                    variant="outlined"
                    style={{
                      borderRadius: 8,
                      opacity: v.enabled ? 1 : 0.62,
                    }}
                    styles={{
                      body: {
                        padding: 8,
                        display: 'flex',
                        flexDirection: 'column',
                        gap: 6,
                      },
                    }}
                  >
                    <div
                      style={{
                        aspectRatio: '3 / 4',
                        borderRadius: 6,
                        overflow: 'hidden',
                        background: '#ffffff',
                        border: `1px solid ${token.colorBorderSecondary}`,
                        position: 'relative',
                      }}
                    >
                      <JdGridPreviewImage
                        rawUrl={vUrl}
                        alt={`${activeGroup.sceneGroupId}-V${vNum}`}
                        style={{ objectFit: 'cover' }}
                      />
                      <Tag
                        color="blue"
                        style={{
                          position: 'absolute',
                          top: 4,
                          left: 4,
                          margin: 0,
                          fontSize: 10.5,
                          pointerEvents: 'none',
                        }}
                      >
                        视角 {vNum}
                      </Tag>
                    </div>
                    <Text
                      ellipsis={{ tooltip: v.assetUid }}
                      style={{ fontSize: 11, fontFamily: 'monospace' }}
                    >
                      {v.assetUid}
                    </Text>
                    <Flex gap={4} align="center" wrap="wrap">
                      <Tag
                        color={(v.usageCount ?? 0) > 0 ? 'green' : 'default'}
                        style={{ margin: 0, fontSize: 10.5 }}
                      >
                        已用 {v.usageCount ?? 0} 次
                      </Tag>
                      <Tag
                        color={
                          (v.rejectCount ?? 0) + (v.singleDeleteCount ?? 0) > 0
                            ? 'error'
                            : 'default'
                        }
                        style={{ margin: 0, fontSize: 10.5 }}
                      >
                        驳回 {(v.rejectCount ?? 0) + (v.singleDeleteCount ?? 0)}{' '}
                        次
                      </Tag>
                    </Flex>
                    <Flex justify="space-between" align="center">
                      <Space size={4}>
                        <Switch
                          size="small"
                          checked={v.enabled}
                          disabled={!canAuditAssets}
                          loading={togglingId === v.id}
                          onChange={(checked) =>
                            onToggleAssetEnabled(v, checked)
                          }
                        />
                        <Text type="secondary" style={{ fontSize: 11 }}>
                          {v.enabled ? '启用' : '停用'}
                        </Text>
                      </Space>
                      {canAuditAssets && (
                        <Popconfirm
                          title="确认剔除该视角？"
                          description="若组内剩余启用视角少于 4 张将暂停入多视角池。"
                          okText="剔除"
                          cancelText="取消"
                          okButtonProps={{ danger: true }}
                          onConfirm={() => onDeleteAsset(v)}
                        >
                          <Button
                            size="small"
                            type="text"
                            danger
                            loading={deletingId === v.id}
                            icon={<DeleteOutlined />}
                          >
                            剔除
                          </Button>
                        </Popconfirm>
                      )}
                    </Flex>
                  </Card>
                </Col>
              );
            })}
          </Row>
        </JdImagePreviewGroup>
      )}
    </Modal>
  );
};

export interface JdVisualAssetEditTagModalProps {
  editTagModal: EditTagModalState | null;
  setEditTagModal: React.Dispatch<
    React.SetStateAction<EditTagModalState | null>
  >;
  onSave: () => void;
}

export const JdVisualAssetEditTagModal: React.FC<
  JdVisualAssetEditTagModalProps
> = ({ editTagModal, setEditTagModal, onSave }) => (
  <Modal
    centered
    destroyOnHidden
    width={480}
    open={Boolean(editTagModal)}
    title={
      editTagModal?.mode === 'env_group'
        ? `修改空镜组 3 维标签与状态（${editTagModal?.sceneGroupId || ''}）`
        : `调整动作池与健康状态（${editTagModal?.title || ''}）`
    }
    okText="保存并刷新快照"
    cancelText="取消"
    confirmLoading={Boolean(editTagModal?.saving)}
    onCancel={() => {
      if (!editTagModal?.saving) setEditTagModal(null);
    }}
    onOk={onSave}
  >
    {editTagModal && (
      <Flex vertical gap={12}>
        {editTagModal.mode === 'env_group' ? (
          <>
            <div>
              <Text strong style={{ display: 'block', marginBottom: 6 }}>
                场景载体（4 大外层目录）
              </Text>
              <Select
                style={{ width: '100%' }}
                value={editTagModal.carrierType}
                onChange={(v) =>
                  setEditTagModal((prev) =>
                    prev
                      ? {
                          ...prev,
                          carrierType: v,
                          sceneUsage: v === 'human_space' ? 'human' : 'still',
                        }
                      : prev,
                  )
                }
                options={SCENE_CARRIER_OPTIONS.filter((o) => o.value !== 'ALL')}
              />
            </div>
            <div>
              <Text strong style={{ display: 'block', marginBottom: 6 }}>
                室内外空间
              </Text>
              <Select
                style={{ width: '100%' }}
                value={editTagModal.spaceEnv}
                onChange={(v) =>
                  setEditTagModal((prev) =>
                    prev
                      ? {
                          ...prev,
                          spaceEnv: v,
                          seasonTag:
                            v === 'indoor' ? 'all_season' : prev.seasonTag,
                        }
                      : prev,
                  )
                }
                options={SPACE_ENV_OPTIONS.filter((o) => o.value !== 'ALL')}
              />
            </div>
            <div>
              <Text strong style={{ display: 'block', marginBottom: 6 }}>
                季节温感（室内自动锁死四季通用）
              </Text>
              <Select
                style={{ width: '100%' }}
                disabled={editTagModal.spaceEnv === 'indoor'}
                value={
                  editTagModal.spaceEnv === 'indoor'
                    ? 'all_season'
                    : editTagModal.seasonTag
                }
                onChange={(v) =>
                  setEditTagModal((prev) =>
                    prev ? { ...prev, seasonTag: v } : prev,
                  )
                }
                options={SEASON_TAG_OPTIONS.filter((o) => o.value !== 'ALL')}
              />
            </div>
          </>
        ) : (
          <div>
            <Text strong style={{ display: 'block', marginBottom: 6 }}>
              所属动作分类（7 选 1）
            </Text>
            <Select
              style={{ width: '100%' }}
              value={editTagModal.poseCategory}
              onChange={(v) =>
                setEditTagModal((prev) =>
                  prev ? { ...prev, poseCategory: v } : prev,
                )
              }
              options={POSE_CATEGORY_OPTIONS.filter((o) => o.value !== 'ALL')}
            />
          </div>
        )}

        <div>
          <Text strong style={{ display: 'block', marginBottom: 6 }}>
            资产健康状态
          </Text>
          <Select
            style={{ width: '100%' }}
            value={editTagModal.assetStatus}
            onChange={(v) =>
              setEditTagModal((prev) =>
                prev ? { ...prev, assetStatus: v } : prev,
              )
            }
            options={[
              { label: '正常启用（参与自动生图调度）', value: 'active' },
              {
                label: '待调整池（自动停用，待人工处理）',
                value: 'needs_adjust',
              },
            ]}
          />
        </div>

        <div>
          <Text strong style={{ display: 'block', marginBottom: 6 }}>
            调整/问题备注（可选）
          </Text>
          <Input
            maxLength={120}
            value={editTagModal.adjustNote}
            placeholder="例如：绿叶较多已改为春夏池 / 动作偶发悬空"
            onChange={(e) =>
              setEditTagModal((prev) =>
                prev ? { ...prev, adjustNote: e.target.value } : prev,
              )
            }
          />
        </div>
      </Flex>
    )}
  </Modal>
);
