import {
  CameraOutlined,
  DeleteOutlined,
  FileTextOutlined,
  PictureOutlined,
} from '@ant-design/icons';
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
  RECIPE_DOMAIN_LABEL_MAP,
  RECIPE_SENSOR_PRESET_LABEL_MAP,
  resolveRecipeSeasonMeta,
  resolveRecipeToneMeta,
  SCENE_CARRIER_OPTIONS,
  SEASON_TAG_OPTIONS,
  SPACE_ENV_OPTIONS,
  stripEnvViewSuffix,
} from './jdVisualAssetLibraryMeta';
import {
  formatSceneGroupShortLabel,
  readStringField,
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

export interface JdSceneRecipeDetailModalProps {
  item: JdVisualAssetItem | null;
  onClose: () => void;
}

/** 10 维自然语言摄影剧本（scene_recipe）完整结构与 4 格分镜详情弹窗 */
export const JdSceneRecipeDetailModal: React.FC<
  JdSceneRecipeDetailModalProps
> = ({ item, onClose }) => {
  const { token } = theme.useToken();
  if (!item) return null;

  let meta: Record<string, unknown> = {};
  try {
    if (item.metaJson) {
      meta = JSON.parse(item.metaJson) as Record<string, unknown>;
    }
  } catch {
    meta = {};
  }
  const resolved = resolveVisualAssetTitleAndCode(item);
  const recipeBody = (meta.recipe || {}) as Record<string, unknown>;
  const colorDna = (meta.color_dna || item.colorDna || {}) as Record<
    string,
    unknown
  >;
  const microVariants = (meta.micro_variants || {}) as Record<string, unknown>;
  const shots = Array.isArray(recipeBody.shots)
    ? (recipeBody.shots as Array<Record<string, unknown>>)
    : [];

  const domainKey = (
    item.categoryDomain ||
    readStringField(meta, 'category_domain') ||
    'apparel_outerwear'
  ).toLowerCase();
  const domainLabel = RECIPE_DOMAIN_LABEL_MAP[domainKey] || domainKey;
  const presenceKey = (
    item.presenceMode ||
    readStringField(meta, 'presence_mode') ||
    'with_person'
  ).toLowerCase();
  const presenceLabel =
    presenceKey === 'no_person'
      ? '无人静物'
      : `有人出镜 · ${resolved.genderLabel || '通用'}`;
  const sensorKey = (
    item.sensorPreset ||
    readStringField(meta, 'sensor_preset') ||
    'iphone_overcast'
  ).toLowerCase();
  const sensorMeta = RECIPE_SENSOR_PRESET_LABEL_MAP[sensorKey] || {
    label: sensorKey,
    color: 'blue',
  };
  const toneKey = (
    item.toneKey ||
    readStringField(meta, 'tone_key') ||
    readStringField(colorDna, 'tone_key') ||
    'soft_overcast'
  ).toLowerCase();
  const toneMeta = resolveRecipeToneMeta(toneKey);
  const seasonMeta = resolveRecipeSeasonMeta(
    item.seasonTag || readStringField(meta, 'season_tag'),
  );
  const sceneCategoryLabel =
    item.sceneCategory || readStringField(meta, 'scene_category') || '';
  const styleCluster =
    item.styleCluster || readStringField(meta, 'style_cluster') || '-';
  const qaPassRatePct = Math.round((item.qaPassRate ?? 0.8) * 100);

  const infoSections = [
    {
      title: 'ColorDNA 原片影调与传感器',
      content:
        readStringField(
          colorDna,
          'summary_cn',
          'color_dna_prose',
          'tone_summary',
        ) ||
        readStringField(
          recipeBody,
          'color_grading_and_film',
          'lighting_and_contrast',
          'lighting_and_color_prose',
        ) ||
        `${toneMeta.label} · ${sensorMeta.label}`,
    },
    {
      title: '氛围感与光影情绪张力',
      content:
        readStringField(
          recipeBody,
          'atmosphere_and_vibe',
          'lighting_and_contrast',
        ) || '自然真实生活氛围光影，不加棚拍滤镜',
    },
    {
      title: '成像器材与三维机位',
      content:
        readStringField(
          recipeBody,
          'camera_and_optics',
          'camera_device_and_optics',
        ) || '日常手机真实焦段平实成像',
    },
    {
      title: '实景环境材质与陈设',
      content:
        readStringField(
          recipeBody,
          'environment_world',
          'scene_environment_prose',
        ) ||
        item.promptText ||
        '-',
    },
    {
      title: '高颜值博主骨相与纯素搭配',
      content:
        [
          readStringField(
            recipeBody,
            'person_profile',
            'persona_and_styling',
            'persona_and_wardrobe',
          ),
          readStringField(recipeBody, 'styling_without_core_garment'),
        ]
          .filter(Boolean)
          .join(' · ') || '纯正商品主体自然融入生活场景',
    },
    {
      title: '交互道具与空间物理接触',
      content:
        [
          readStringField(
            recipeBody,
            'props_and_carriers',
            'props_and_interaction',
          ),
          readStringField(recipeBody, 'depth_and_contact_physics'),
        ]
          .filter(Boolean)
          .join(' · ') || '三层空间纵深与真实接触阴影',
    },
  ];

  const ageVariants = Array.isArray(microVariants.persona_ages)
    ? (microVariants.persona_ages as unknown[]).map(String).join(' / ')
    : '';
  const hairVariants = Array.isArray(microVariants.hair_variants)
    ? (microVariants.hair_variants as unknown[]).map(String).join(' / ')
    : '';

  return (
    <Modal
      centered
      destroyOnHidden
      width={880}
      open={Boolean(item)}
      onCancel={onClose}
      title={
        <Space size={8} wrap>
          <FileTextOutlined style={{ color: token.colorPrimary }} />
          <span>{resolved.title}</span>
          <Tag color={toneMeta.color} style={{ margin: 0 }}>
            {toneMeta.label}
          </Tag>
          <Tag color={sensorMeta.color} style={{ margin: 0 }}>
            {sensorMeta.label}
          </Tag>
          {item.hasBackPose && (
            <Tag color="gold" style={{ margin: 0 }}>
              含背影（缺背自动替正面）
            </Tag>
          )}
        </Space>
      }
      footer={
        <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
          <Space size={8} wrap>
            <Tag color="blue" style={{ margin: 0 }}>
              {domainLabel}
            </Tag>
            <Tag color={seasonMeta.color} style={{ margin: 0 }}>
              {seasonMeta.label}
              {sceneCategoryLabel ? ` · ${sceneCategoryLabel}` : ''}
            </Tag>
            <Tag color="cyan" style={{ margin: 0 }}>
              {presenceLabel}
            </Tag>
            <Tag style={{ margin: 0 }}>风格：{styleCluster}</Tag>
            <Tag
              color={qaPassRatePct >= 80 ? 'success' : 'warning'}
              style={{ margin: 0 }}
            >
              美学 {item.aestheticScore ?? 9} 分 · QA 过审率 {qaPassRatePct}%
              （复用 {item.usageCount ?? 0} 次）
            </Tag>
          </Space>
          <Button type="primary" onClick={onClose}>
            关闭
          </Button>
        </Flex>
      }
    >
      <Flex
        vertical
        gap={12}
        style={{ maxHeight: '68vh', overflowY: 'auto', paddingRight: 4 }}
      >
        {(item.hasEmptyScene ||
          (Array.isArray(item.emptyPanelUrls) &&
            item.emptyPanelUrls.length > 0)) && (
          <div
            style={{
              padding: '10px 12px',
              borderRadius: 8,
              border: `1px solid ${token.colorSuccessBorder}`,
              background: token.colorSuccessBg,
            }}
          >
            <Flex
              justify="space-between"
              align="center"
              style={{ marginBottom: 8 }}
            >
              <Text strong style={{ fontSize: 12.5 }}>
                已绑定实拍去人空镜资产（四宫格直出 @图2 + 单格精准补绘源图）
              </Text>
              <Tag color="green" style={{ margin: 0 }}>
                16px白缝去人 · 0原人侵权
              </Tag>
            </Flex>
            {(() => {
              const previewUrls =
                item.emptyPanelUrls && item.emptyPanelUrls.length > 0
                  ? item.emptyPanelUrls.slice(0, 4)
                  : item.fileUrl
                    ? [buildAssetVersionedUrl(item)]
                    : [];
              return (
                <JdImagePreviewGroup rawUrls={previewUrls}>
                  <Row gutter={[8, 8]}>
                    {previewUrls.map((u, idx) => (
                      <Col xs={12} sm={6} key={u}>
                        <div
                          style={{
                            borderRadius: 6,
                            overflow: 'hidden',
                            height: 150,
                            border: `1px solid ${token.colorBorderSecondary}`,
                            background: token.colorBgContainer,
                          }}
                        >
                          <JdGridPreviewImage
                            rawUrl={u}
                            alt={`空镜0${idx + 1}`}
                            style={{
                              width: '100%',
                              height: '100%',
                              objectFit: 'cover',
                            }}
                          />
                        </div>
                      </Col>
                    ))}
                  </Row>
                </JdImagePreviewGroup>
              );
            })()}
          </div>
        )}

        <Row gutter={[10, 10]}>
          {infoSections.map((sec) => (
            <Col xs={24} md={12} key={sec.title}>
              <div
                style={{
                  padding: '10px 12px',
                  borderRadius: 8,
                  border: `1px solid ${token.colorBorderSecondary}`,
                  background: token.colorFillQuaternary,
                  height: '100%',
                }}
              >
                <Text
                  strong
                  style={{
                    display: 'block',
                    fontSize: 12,
                    marginBottom: 4,
                    color: token.colorText,
                  }}
                >
                  {sec.title}
                </Text>
                <Text
                  type="secondary"
                  style={{ fontSize: 12, lineHeight: 1.55 }}
                >
                  {sec.content}
                </Text>
              </div>
            </Col>
          ))}
        </Row>

        <div>
          <Flex align="center" gap={6} style={{ marginBottom: 8 }}>
            <CameraOutlined style={{ color: token.colorPrimary }} />
            <Text strong style={{ fontSize: 12.5 }}>
              2×2 满像素四宫格自然语言分镜脚本（0 原图 · 槽位替换{' '}
              {'{CORE_PRODUCT}'}）
            </Text>
          </Flex>
          <Row gutter={[10, 10]}>
            {shots.slice(0, 4).map((s, idx) => {
              const scale = readStringField(s, 'shot_scale') || `格${idx + 1}`;
              const ratio = readStringField(s, 'product_ratio', 'frame_ratio');
              const comp = readStringField(
                s,
                'framing',
                'composition',
                'composition_anchor',
              );
              const angleTxt = readStringField(s, 'camera_angle');
              const structuredDesc = [
                angleTxt && `【机位】${angleTxt}`,
                readStringField(s, 'pose_and_hands') &&
                  `【动作】${readStringField(s, 'pose_and_hands')}`,
                readStringField(s, 'expression_and_gaze') &&
                  `【神态】${readStringField(s, 'expression_and_gaze')}`,
                readStringField(s, 'props_in_shot') &&
                  `【道具】${readStringField(s, 'props_in_shot')}`,
                readStringField(s, 'background_slice') &&
                  `【背景】${readStringField(s, 'background_slice')}`,
              ]
                .filter(Boolean)
                .join(' ');
              const desc =
                structuredDesc ||
                readStringField(
                  s,
                  'shot_prose',
                  'action_and_pose_prose',
                  'prose',
                  'prompt',
                  'description',
                ) ||
                '自然实拍分镜动作描述';
              return (
                <Col
                  xs={24}
                  md={12}
                  key={`recipe-shot-${readStringField(s, 'panel', 'slot', 'shot_index') || scale}-${desc.slice(0, 16)}`}
                >
                  <Card
                    size="small"
                    variant="outlined"
                    style={{ borderRadius: 8, height: '100%' }}
                    styles={{ body: { padding: '10px 12px' } }}
                  >
                    <Flex
                      justify="space-between"
                      align="center"
                      gap={6}
                      style={{ marginBottom: 6 }}
                    >
                      <Space size={6}>
                        <Tag color="magenta" style={{ margin: 0 }}>
                          格 {idx + 1}
                        </Tag>
                        <Text strong style={{ fontSize: 12 }}>
                          {scale}
                        </Text>
                      </Space>
                      {ratio && (
                        <Tag style={{ margin: 0, fontSize: 11 }}>
                          占比 {ratio}
                        </Tag>
                      )}
                    </Flex>
                    {comp && (
                      <Text
                        type="secondary"
                        style={{
                          display: 'block',
                          fontSize: 11.5,
                          marginBottom: 4,
                        }}
                      >
                        构图落位：{comp}
                      </Text>
                    )}
                    <Text style={{ fontSize: 12, lineHeight: 1.55 }}>
                      {desc}
                    </Text>
                  </Card>
                </Col>
              );
            })}
          </Row>
        </div>

        {(ageVariants || hairVariants) && (
          <div
            style={{
              padding: '8px 12px',
              borderRadius: 8,
              background: token.colorPrimaryBg,
              border: `1px solid ${token.colorPrimaryBorder}`,
              fontSize: 12,
            }}
          >
            <Text strong style={{ fontSize: 12 }}>
              槽位 2+ 自动微变防撞池：
            </Text>
            <Text style={{ fontSize: 12 }}>
              {[
                ageVariants && `年龄微调(${ageVariants})`,
                hairVariants && `发型微变(${hairVariants})`,
              ]
                .filter(Boolean)
                .join(' · ')}
            </Text>
          </div>
        )}
      </Flex>
    </Modal>
  );
};
