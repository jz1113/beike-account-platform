import { SearchOutlined, SettingOutlined } from '@ant-design/icons';
import { PageContainer } from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history, useAccess, useModel } from '@umijs/max';
import {
  Alert,
  App,
  Button,
  Card,
  Col,
  Drawer,
  Empty,
  Flex,
  Input,
  Row,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import React, { useMemo, useState } from 'react';
import { AiVendorLogo } from '@/components';
import {
  BIZ_SCOPE_META,
  BizProjectTag,
  type ConcreteGovernanceBiz,
  SUPPLIER_DEPT_META,
  SUPPLIER_DEPT_ORDER,
  type SupplierDeptKey,
} from '@/pages/governance/components/GovernanceScopeBar';
import { aiCenterApi } from '@/services/manage/aiCenter';
import { platformApi } from '@/services/manage/platform';
import type {
  AiCapabilityKey,
  AiModelCatalogItem,
  AiProjectConfigSummary,
  ProjectAiMediaConfig,
} from '@/services/manage/types';
import {
  formatAspectRatioLabel,
  formatResolutionLabel,
  getModelDefaultResolution,
  getModelDurationMeta,
  getModelSupportedRatios,
  getModelSupportedResolutions,
  IMAGE_QUALITY_OPTIONS,
  resolveImagePixelPreview,
} from '@/utils/aiModelSpecs';
import {
  AI_CAPABILITY_META,
  AI_CAPABILITY_OPTIONS,
  AiCapabilityTags,
} from '../components/useAiCenterScope';
import {
  getProjectDedicatedSites,
  inferModelGroupFamily,
  ProjectDedicatedTokensSummary,
  type ProjectStageKey,
  ProjectStageTokenSelector,
  ProjectTokenModal,
  type ProjectTokenModalTarget,
  previewProjectModelRoute,
  STAGE_SITE_FIELD_MAP,
} from './ProjectStageTokenBar';

const { Text } = Typography;

const TOKEN_ISOLATION_OPTIONS: {
  value: NonNullable<ProjectAiMediaConfig['tokenIsolationMode']>;
  label: string;
}[] = [
  {
    value: '',
    label: '默认兼容（优先本项目专享令牌，未配时允许回退全局站点）',
  },
  {
    value: 'fallback_same_group',
    label:
      '柔性同组回退（优先本项目令牌；未覆盖模型仅回退显式白名单站点，禁通配）',
  },
  {
    value: 'strict',
    label: '严格项目隔离（仅允许本项目专属分组令牌，未覆盖直接阻断报错）',
  },
];

interface CapabilityPreset {
  label: string;
  capabilities: AiCapabilityKey[];
  remarkHint: string;
  aiConfig: ProjectAiMediaConfig;
}

const CAPABILITY_PRESETS: CapabilityPreset[] = [
  {
    label: '纯文本合规审核',
    capabilities: ['multimodal', 'skill_agent', 'ai_databank'],
    remarkHint: '适用于标题违禁词预审、账号评级辅助与规则检索',
    aiConfig: {
      chatModel: 'glm-5.3-flash',
    },
  },
  {
    label: '图文生成 + 合规审核',
    capabilities: ['multimodal', 'image', 'skill_agent', 'ai_databank'],
    remarkHint: '适用于图文内容改写、商品配图/封面生成与图文质检',
    aiConfig: {
      chatModel: 'glm-5.3-flash',
      imageModel: 'gpt-image-2',
      imageResolution: '4K',
      imageAspectRatio: '3:4',
      imageQuality: 'high',
    },
  },
  {
    label: '短视频生成 + 全套 AI',
    capabilities: [
      'multimodal',
      'image',
      'video',
      'skill_agent',
      'ai_databank',
    ],
    remarkHint: '适用于分镜脚本、AI 视频生成、首尾帧素材与成片质检',
    aiConfig: {
      chatModel: 'glm-5.3-flash',
      imageModel: 'gpt-image-2',
      imageResolution: '2K',
      imageAspectRatio: '9:16',
      imageQuality: 'high',
      videoModel: 'magi-2',
      videoResolution: '1080P',
      videoAspectRatio: '9:16',
      videoDuration: 15,
      videoAudio: true,
    },
  },
];

export const ProjectAiConfigPanel: React.FC<{ embedded?: boolean }> = ({
  embedded = false,
}) => {
  const { message } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();
  const { initialState, setInitialState } = useModel('@@initialState');
  const isPlatformAdmin = Boolean(access.isPlatformAdmin);

  const [deptFilter, setDeptFilter] = useState<SupplierDeptKey | 'all'>('all');
  const [statusFilter, setStatusFilter] = useState<
    'all' | 'enabled' | 'disabled'
  >('all');
  const [capFilter, setCapFilter] = useState<AiCapabilityKey | 'all'>('all');
  const [keyword, setKeyword] = useState('');
  const [savingProjectKey, setSavingProjectKey] = useState<string>('');

  const [editingRow, setEditingRow] = useState<AiProjectConfigSummary | null>(
    null,
  );
  const [draftEnabled, setDraftEnabled] = useState(true);
  const [draftCaps, setDraftCaps] = useState<AiCapabilityKey[]>([]);
  const [draftConfig, setDraftConfig] = useState<ProjectAiMediaConfig>({});
  const [draftRemark, setDraftRemark] = useState('');
  const [tokenModalTarget, setTokenModalTarget] =
    useState<ProjectTokenModalTarget | null>(null);

  const { data: projects = [], isLoading } = useQuery({
    queryKey: ['datacenter-ai-projects'],
    queryFn: () => aiCenterApi.listAiProjects(),
  });

  const { data: allModels = [] } = useQuery({
    queryKey: ['datacenter-project-ai-models'],
    queryFn: () => platformApi.listAiModels(),
    enabled: isPlatformAdmin,
  });

  const { data: allSites = [] } = useQuery({
    queryKey: ['datacenter-project-ai-sites'],
    queryFn: () => platformApi.listAiSites(),
    enabled: isPlatformAdmin,
  });

  const enabledModels = useMemo(
    () => allModels.filter((m) => m.enabled),
    [allModels],
  );
  const chatModels = useMemo(
    () => enabledModels.filter((m) => m.modality === 'multimodal'),
    [enabledModels],
  );
  const imageModels = useMemo(
    () => enabledModels.filter((m) => m.modality === 'image'),
    [enabledModels],
  );
  const videoModels = useMemo(
    () => enabledModels.filter((m) => m.modality === 'video'),
    [enabledModels],
  );

  const findModelById = (
    list: AiModelCatalogItem[],
    modelId?: string,
  ): AiModelCatalogItem | undefined => {
    if (!list.length) return undefined;
    if (modelId) {
      const hit = list.find(
        (m) => m.modelId.toLowerCase() === modelId.toLowerCase(),
      );
      if (hit) return hit;
    }
    return list[0];
  };

  const allowedDepts = useMemo<SupplierDeptKey[]>(() => {
    const set = new Set(projects.map((p) => p.deptCode as SupplierDeptKey));
    return SUPPLIER_DEPT_ORDER.filter((d) => set.has(d));
  }, [projects]);

  const syncUserAiContext = async () => {
    if (initialState?.fetchUserInfo) {
      const nextUser = await initialState.fetchUserInfo();
      if (nextUser) {
        setInitialState((prev) => ({ ...prev, currentUser: nextUser }));
      }
    }
  };

  const handleSaveProject = async (
    row: AiProjectConfigSummary,
    nextEnabled: boolean,
    nextCaps: AiCapabilityKey[],
    nextRemark: string,
    nextConfig: ProjectAiMediaConfig | undefined,
    successText: string,
  ) => {
    setSavingProjectKey(row.projectKey);
    try {
      await aiCenterApi.updateAiProject(row.projectKey, {
        aiEnabled: nextEnabled,
        aiCapabilities: nextCaps,
        aiConfig: nextConfig,
        aiRemark: nextRemark,
      });
      message.success(successText);
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['datacenter-ai-projects'] }),
        syncUserAiContext(),
      ]);
    } finally {
      setSavingProjectKey('');
    }
  };

  const filteredProjects = useMemo(() => {
    const q = keyword.trim().toLowerCase();
    return projects.filter((p) => {
      if (deptFilter !== 'all' && p.deptCode !== deptFilter) return false;
      if (statusFilter === 'enabled' && !p.aiEnabled) return false;
      if (statusFilter === 'disabled' && p.aiEnabled) return false;
      if (
        capFilter !== 'all' &&
        !(p.aiEnabled && p.aiCapabilities?.includes(capFilter))
      ) {
        return false;
      }
      if (!q) return true;
      const hay = [p.deptLabel, p.projectLabel, p.projectKey, p.aiRemark]
        .join(' ')
        .toLowerCase();
      return hay.includes(q);
    });
  }, [projects, deptFilter, statusFilter, capFilter, keyword]);

  const stats = useMemo(() => {
    const enabledCount = projects.filter((p) => p.aiEnabled).length;
    const videoCount = projects.filter(
      (p) => p.aiEnabled && p.aiCapabilities?.includes('video'),
    ).length;
    const imageCount = projects.filter(
      (p) => p.aiEnabled && p.aiCapabilities?.includes('image'),
    ).length;
    return { total: projects.length, enabledCount, videoCount, imageCount };
  }, [projects]);

  const openPresetDrawer = (row: AiProjectConfigSummary) => {
    const cur = row.aiConfig || {};
    const imgModel = findModelById(imageModels, cur.imageModel);
    const vidModel = findModelById(videoModels, cur.videoModel);
    const imgResOpts = getModelSupportedResolutions(imgModel);
    const imgRatioOpts = getModelSupportedRatios(imgModel);
    const vidResOpts = getModelSupportedResolutions(vidModel);
    const vidRatioOpts = getModelSupportedRatios(vidModel);
    const vidDurMeta = getModelDurationMeta(vidModel);

    const baseChat =
      cur.chatModel ||
      findModelById(chatModels, 'glm-5.3-flash')?.modelId ||
      'glm-5.3-flash';
    const defaultFilterModel =
      findModelById(chatModels, 'glm-5.3-flash')?.modelId || baseChat;
    const defaultCopyModel = cur.copywritingModel || baseChat;
    const defaultPromptModel =
      row.projectKey === 'jd_graphic'
        ? findModelById(chatModels, 'glm-5.3-flash')?.modelId || 'glm-5.3-flash'
        : defaultCopyModel;
    const isJdMultiviewProject =
      row.projectKey === 'jd_graphic' || row.projectKey === 'jd_video';
    const defaultMultiviewModel =
      findModelById(imageModels, 'gpt-image-2')?.modelId || 'gpt-image-2';
    const defaultImageModel =
      row.projectKey === 'jd_graphic'
        ? findModelById(imageModels, 'gemini-nano-banana-2.1-4k')?.modelId ||
          'gemini-nano-banana-2.1-4k'
        : imgModel?.modelId || 'gpt-image-2';

    setEditingRow(row);
    setDraftEnabled(row.aiEnabled);
    setDraftCaps(row.aiCapabilities || []);
    setDraftRemark(row.aiRemark || '');
    setDraftConfig({
      chatModel: baseChat,
      imageFilterModel: cur.imageFilterModel || defaultFilterModel,
      copywritingModel: defaultCopyModel,
      promptGenModel: cur.promptGenModel || defaultPromptModel,
      multiviewModel: isJdMultiviewProject
        ? cur.multiviewModel || defaultMultiviewModel
        : cur.multiviewModel,
      imageModel: cur.imageModel || defaultImageModel,
      imageResolution:
        cur.imageResolution && imgResOpts.includes(cur.imageResolution)
          ? cur.imageResolution
          : getModelDefaultResolution(imgModel) || '2K',
      imageAspectRatio:
        cur.imageAspectRatio && imgRatioOpts.includes(cur.imageAspectRatio)
          ? cur.imageAspectRatio
          : '3:4',
      imageCustomSize: cur.imageCustomSize || '',
      imageQuality: cur.imageQuality || 'high',
      videoModel:
        cur.videoModel ||
        vidModel?.modelId ||
        (row.projectKey === 'jd_video' ? 'magi-2' : 'doubao-seedance-2.5'),
      videoResolution:
        cur.videoResolution && vidResOpts.includes(cur.videoResolution)
          ? cur.videoResolution
          : getModelDefaultResolution(vidModel) || '720P',
      videoAspectRatio:
        cur.videoAspectRatio && vidRatioOpts.includes(cur.videoAspectRatio)
          ? cur.videoAspectRatio
          : '9:16',
      videoDuration: cur.videoDuration || vidDurMeta.defaultDuration || 5,
      videoAudio: cur.videoAudio ?? true,
      creativeStudioEnabled: cur.creativeStudioEnabled ?? true,
      tokenIsolationMode: cur.tokenIsolationMode || '',
      chatSiteId: cur.chatSiteId || 0,
      imageFilterSiteId: cur.imageFilterSiteId || 0,
      copywritingSiteId: cur.copywritingSiteId || 0,
      promptGenSiteId: cur.promptGenSiteId || 0,
      multiviewSiteId: cur.multiviewSiteId || 0,
      imageSiteId: cur.imageSiteId || 0,
      videoSiteId: cur.videoSiteId || 0,
      graphicPipelineMode: cur.graphicPipelineMode || 'hybrid_scene_grid',
      costRoutingMode: cur.costRoutingMode || 'primary_failover',
      candidateImageModels: cur.candidateImageModels?.length
        ? cur.candidateImageModels
        : ['gpt-image-2', 'seedream-v5.5', 'doubao-seedream-5-0-flash-260915'],
      enableSensorSoften: cur.enableSensorSoften ?? true,
      enableClientQa: cur.enableClientQa ?? true,
      qaRetryLimit: cur.qaRetryLimit ?? 1,
      enableSinglePanelRepair: cur.enableSinglePanelRepair ?? true,
      maxPanelRepairsPerPost: cur.maxPanelRepairsPerPost ?? 1,
    });
  };

  // 切换默认图像模型时，自动同步合法的分辨率档位与画幅比例
  const handleChangeDraftImageModel = (nextModelId: string) => {
    const model = findModelById(imageModels, nextModelId);
    const resOpts = getModelSupportedResolutions(model);
    const ratioOpts = getModelSupportedRatios(model);
    setDraftConfig((prev) => ({
      ...prev,
      imageModel: nextModelId,
      imageResolution:
        prev.imageResolution && resOpts.includes(prev.imageResolution)
          ? prev.imageResolution
          : getModelDefaultResolution(model) || resOpts[0] || '2K',
      imageAspectRatio:
        prev.imageAspectRatio && ratioOpts.includes(prev.imageAspectRatio)
          ? prev.imageAspectRatio
          : ratioOpts[0] || '3:4',
    }));
  };

  // 切换默认视频模型时，严格同步合法分辨率（如切换 magi-2 时强制 1080P，切 Fast/Mini 时回退 720P）
  const handleChangeDraftVideoModel = (nextModelId: string) => {
    const model = findModelById(videoModels, nextModelId);
    const resOpts = getModelSupportedResolutions(model);
    const ratioOpts = getModelSupportedRatios(model);
    const durMeta = getModelDurationMeta(model);
    setDraftConfig((prev) => ({
      ...prev,
      videoModel: nextModelId,
      videoResolution:
        prev.videoResolution && resOpts.includes(prev.videoResolution)
          ? prev.videoResolution
          : getModelDefaultResolution(model) || resOpts[0] || '720P',
      videoAspectRatio:
        prev.videoAspectRatio && ratioOpts.includes(prev.videoAspectRatio)
          ? prev.videoAspectRatio
          : ratioOpts[0] || '9:16',
      videoDuration:
        prev.videoDuration && durMeta.options.includes(prev.videoDuration)
          ? prev.videoDuration
          : durMeta.defaultDuration,
    }));
  };

  const renderProjectSpecSummary = (r: AiProjectConfigSummary) => {
    if (!r.aiEnabled) {
      return (
        <Text type="secondary" style={{ fontSize: 12.5 }}>
          -
        </Text>
      );
    }
    const cfg = r.aiConfig || {};
    const caps = new Set(r.aiCapabilities || []);
    const items: React.ReactNode[] = [];

    if (caps.has('multimodal')) {
      if (r.projectKey === 'jd_graphic') {
        const filterId = cfg.imageFilterModel || 'glm-5.3-flash';
        const copyId = cfg.copywritingModel || cfg.chatModel || 'glm-5.3-flash';
        const promptId = cfg.promptGenModel || 'glm-5.3-flash';
        const labelOf = (mId: string) =>
          findModelById(allModels, mId)?.displayName || mId;
        items.push(
          <div
            key="jd-multimodal"
            style={{ fontSize: 12.5, lineHeight: '20px' }}
          >
            <div>
              <Text type="secondary">选图：</Text>
              <Text strong>{labelOf(filterId)}</Text>
            </div>
            <div>
              <Text type="secondary">文案：</Text>
              <Text strong>{labelOf(copyId)}</Text>
            </div>
            <div>
              <Text type="secondary">提示词：</Text>
              <Text strong>{labelOf(promptId)}</Text>
            </div>
          </div>,
        );
      } else {
        const labelOf = (mId: string) =>
          findModelById(allModels, mId)?.displayName || mId;
        items.push(
          <div key="chat" style={{ fontSize: 12.5, lineHeight: '20px' }}>
            <div>
              <Text type="secondary">对话：</Text>
              <Text strong>{labelOf(cfg.chatModel || 'glm-5.3-flash')}</Text>
            </div>
            {r.projectKey === 'jd_video' && (
              <div>
                <Text type="secondary">选图：</Text>
                <Text strong>
                  {labelOf(cfg.imageFilterModel || 'glm-5.3-flash')}
                </Text>
              </div>
            )}
          </div>,
        );
      }
    }
    if (caps.has('image')) {
      const mId = cfg.imageModel || 'gpt-image-2';
      const res = cfg.imageResolution || '2K';
      const ratio = cfg.imageAspectRatio || '3:4';
      const px =
        cfg.imageCustomSize || resolveImagePixelPreview(mId, res, ratio);
      const mLabel = findModelById(allModels, mId)?.displayName || mId;
      if (r.projectKey === 'jd_graphic' || r.projectKey === 'jd_video') {
        const mvId = cfg.multiviewModel || 'gpt-image-2';
        const mvLabel = findModelById(allModels, mvId)?.displayName || mvId;
        items.push(
          <div key="multiview" style={{ fontSize: 12.5, lineHeight: '20px' }}>
            <Text type="secondary">多视图：</Text>
            <Tag color="cyan" style={{ marginInlineEnd: 4 }}>
              {mvLabel}
            </Tag>
            <Text type="secondary">16:9</Text>
          </div>,
        );
      }
      items.push(
        <div key="image" style={{ fontSize: 12.5, lineHeight: '20px' }}>
          <Text type="secondary">
            {r.projectKey === 'jd_graphic' ? '绘图：' : '图像：'}
          </Text>
          <Tag color="purple" style={{ marginInlineEnd: 4 }}>
            {mLabel}
          </Tag>
          <Text>
            {res} · {ratio}（{px}）
          </Text>
        </div>,
      );
    }
    if (caps.has('video')) {
      const mId =
        cfg.videoModel ||
        (r.projectKey === 'jd_video' ? 'magi-2' : 'doubao-seedance-2.5');
      const res = cfg.videoResolution || '720P';
      const ratio = cfg.videoAspectRatio || '9:16';
      const dur = cfg.videoDuration || 5;
      const mLabel = findModelById(allModels, mId)?.displayName || mId;
      items.push(
        <div key="video" style={{ fontSize: 12.5, lineHeight: '20px' }}>
          <Text type="secondary">视频：</Text>
          <Tag color="magenta" style={{ marginInlineEnd: 4 }}>
            {mLabel}
          </Tag>
          <Text>
            {res} · {ratio} · {dur}秒
          </Text>
        </div>,
      );
    }

    return items.length > 0 ? (
      <Flex vertical gap={3}>
        {items}
      </Flex>
    ) : (
      <Text type="secondary" style={{ fontSize: 12.5 }}>
        按全局默认
      </Text>
    );
  };

  const columns: ColumnsType<AiProjectConfigSummary> = [
    {
      title: '业务线 / 子项目',
      dataIndex: 'projectLabel',
      width: 210,
      render: (_, r) => {
        const deptMeta = SUPPLIER_DEPT_META[r.deptCode as SupplierDeptKey];
        const projMeta = BIZ_SCOPE_META[r.projectKey as ConcreteGovernanceBiz];
        return (
          <Flex vertical gap={4}>
            <Space size={6} align="center">
              {deptMeta?.icon}
              <Text type="secondary" style={{ fontSize: 12 }}>
                {r.deptLabel}
              </Text>
            </Space>
            <Space size={6} align="center" wrap>
              {projMeta ? (
                <BizProjectTag
                  bizLine={r.projectKey as ConcreteGovernanceBiz}
                  showDept={false}
                />
              ) : (
                <Tag style={{ margin: 0 }}>{r.projectLabel}</Tag>
              )}
              <Text code style={{ fontSize: 11.5 }}>
                {r.projectKey}
              </Text>
              {isPlatformAdmin &&
                getProjectDedicatedSites(allSites, r.projectKey).length > 0 && (
                  <Tag color="success" style={{ margin: 0, fontSize: 11 }}>
                    专享令牌{' '}
                    {getProjectDedicatedSites(allSites, r.projectKey).length} 把
                  </Tag>
                )}
            </Space>
          </Flex>
        );
      },
    },
    {
      title: 'AI 开关',
      dataIndex: 'aiEnabled',
      width: 108,
      align: 'center',
      render: (_, r) =>
        isPlatformAdmin ? (
          <Switch
            checked={r.aiEnabled}
            loading={savingProjectKey === r.projectKey}
            checkedChildren="已开启"
            unCheckedChildren="已关闭"
            onChange={(checked) => {
              const nextCaps =
                checked && (!r.aiCapabilities || r.aiCapabilities.length === 0)
                  ? ([
                      'multimodal',
                      'skill_agent',
                      'ai_databank',
                    ] as AiCapabilityKey[])
                  : r.aiCapabilities || [];
              void handleSaveProject(
                r,
                checked,
                nextCaps,
                r.aiRemark || '',
                r.aiConfig,
                checked
                  ? `已为「${r.projectLabel}」开启 AI 服务`
                  : `已为「${r.projectLabel}」关闭 AI 服务`,
              );
            }}
          />
        ) : (
          <Tag
            color={r.aiEnabled ? 'success' : 'default'}
            style={{ margin: 0 }}
          >
            {r.aiEnabled ? '已开启' : '未开启'}
          </Tag>
        ),
    },
    {
      title: '开放创作工具',
      key: 'creativeStudioEnabled',
      width: 118,
      align: 'center',
      render: (_, r) => {
        const studioOpen = Boolean(
          r.aiEnabled &&
            !r.creativeStudioLocked &&
            (r.aiConfig?.creativeStudioEnabled ?? true),
        );
        return isPlatformAdmin ? (
          <Switch
            checked={studioOpen}
            disabled={!r.aiEnabled || r.creativeStudioLocked}
            loading={savingProjectKey === r.projectKey}
            checkedChildren="开放"
            unCheckedChildren="关闭"
            onChange={(checked) => {
              const nextCfg: ProjectAiMediaConfig = {
                ...(r.aiConfig || {}),
                creativeStudioEnabled: checked,
              };
              void handleSaveProject(
                r,
                r.aiEnabled,
                r.aiCapabilities || [],
                r.aiRemark || '',
                nextCfg,
                checked
                  ? `已向「${r.projectLabel}」成员开放创作工具`
                  : `已关闭「${r.projectLabel}」成员创作工具入口`,
              );
            }}
          />
        ) : (
          <Tag
            color={r.aiEnabled && studioOpen ? 'blue' : 'default'}
            style={{ margin: 0 }}
          >
            {r.aiEnabled && studioOpen ? '已开放' : '未开放'}
          </Tag>
        );
      },
    },
    {
      title: '开通的 AI 能力（可多选）',
      dataIndex: 'aiCapabilities',
      width: 310,
      render: (_, r) => {
        if (!r.aiEnabled) {
          return (
            <Text type="secondary" style={{ fontSize: 12.5 }}>
              已关闭（业务侧自动隐藏）
            </Text>
          );
        }
        if (!isPlatformAdmin) {
          return <AiCapabilityTags capabilities={r.aiCapabilities} />;
        }
        return (
          <Select<AiCapabilityKey[]>
            mode="multiple"
            style={{ width: '100%' }}
            popupMatchSelectWidth={false}
            placeholder="请多选该项目开通的 AI 能力"
            loading={savingProjectKey === r.projectKey}
            value={r.aiCapabilities || []}
            onChange={(vals) => {
              if (!vals.length) {
                message.warning(
                  '请至少保留一项 AI 能力，或直接关闭左侧 AI 开关',
                );
                return;
              }
              void handleSaveProject(
                r,
                r.aiEnabled,
                vals,
                r.aiRemark || '',
                r.aiConfig,
                `已更新「${r.projectLabel}」AI 能力组合`,
              );
            }}
            tagRender={(props) => {
              const meta = AI_CAPABILITY_META[props.value as AiCapabilityKey];
              return (
                <Tag
                  color={meta?.color || 'blue'}
                  closable={props.closable}
                  onClose={props.onClose}
                  style={{ marginInlineEnd: 4, marginBlock: 2 }}
                >
                  {meta?.shortLabel || props.label}
                </Tag>
              );
            }}
            options={AI_CAPABILITY_OPTIONS.map((opt) => ({
              value: opt.value,
              label: (
                <Space size={6}>
                  {opt.icon}
                  <span>{opt.label}</span>
                  <Text type="secondary" style={{ fontSize: 11.5 }}>
                    ({opt.description})
                  </Text>
                </Space>
              ),
            }))}
          />
        );
      },
    },
    {
      title: '默认模型与输出规格（分辨率 / 尺寸）',
      key: 'aiConfig',
      width: 330,
      render: (_, r) => renderProjectSpecSummary(r),
    },
    {
      title: '已沉淀资产',
      key: 'assets',
      width: 155,
      render: (_, r) => (
        <Space size={6} wrap>
          <a
            onClick={() =>
              history.push(`/datacenter/skills?project=${r.projectKey}`)
            }
          >
            {r.skillCount} 个 Skill
          </a>
          <Text type="secondary">·</Text>
          <a
            onClick={() =>
              history.push(`/datacenter/materials?project=${r.projectKey}`)
            }
          >
            {r.materialCount} 份资产
          </a>
        </Space>
      ),
    },
    {
      title: '场景说明',
      dataIndex: 'aiRemark',
      width: 210,
      ellipsis: true,
      render: (_, r) => (
        <Text
          type="secondary"
          ellipsis={{ tooltip: r.aiRemark || '-' }}
          style={{ fontSize: 12.5 }}
        >
          {r.aiRemark || '-'}
        </Text>
      ),
    },
    ...(isPlatformAdmin
      ? [
          {
            title: '操作',
            key: 'action',
            width: 120,
            fixed: 'right' as const,
            render: (_: unknown, r: AiProjectConfigSummary) => (
              <Button
                type="link"
                size="small"
                icon={<SettingOutlined />}
                onClick={() => openPresetDrawer(r)}
              >
                规格配置
              </Button>
            ),
          },
        ]
      : []),
  ];

  const activeImgModel = findModelById(imageModels, draftConfig.imageModel);
  const activeVidModel = findModelById(videoModels, draftConfig.videoModel);
  const activeImgResolutions = getModelSupportedResolutions(activeImgModel);
  const activeImgRatios = getModelSupportedRatios(activeImgModel);
  const activeVidResolutions = getModelSupportedResolutions(activeVidModel);
  const activeVidRatios = getModelSupportedRatios(activeVidModel);
  const activeVidDurMeta = getModelDurationMeta(activeVidModel);
  const isMagiSelected =
    (activeVidModel?.modelId || '').toLowerCase() === 'magi-2';

  const refreshSitesAndProjects = async () => {
    await Promise.all([
      queryClient.invalidateQueries({
        queryKey: ['datacenter-project-ai-sites'],
      }),
      queryClient.invalidateQueries({ queryKey: ['datacenter-ai-projects'] }),
      queryClient.invalidateQueries({ queryKey: ['tech-ai-sites'] }),
    ]);
  };

  const handleSelectStageSiteId = async (
    stageKey: ProjectStageKey,
    modelId: string | undefined,
    nextSiteId: number,
  ) => {
    const field = STAGE_SITE_FIELD_MAP[stageKey];
    const nextConfig: ProjectAiMediaConfig = {
      ...draftConfig,
      [field]: nextSiteId,
    };
    setDraftConfig(nextConfig);

    if (nextSiteId > 0 && modelId) {
      const targetSite = allSites.find((s) => s.id === nextSiteId);
      const alreadySupports = (targetSite?.supportedModels || []).some(
        (m) => m.trim().toLowerCase() === modelId.trim().toLowerCase(),
      );
      if (targetSite && !alreadySupports) {
        try {
          await platformApi.saveAiSite({
            id: targetSite.id,
            name: targetSite.name,
            baseUrl: targetSite.baseUrl,
            protocolMode: targetSite.protocolMode,
            region: targetSite.region,
            scopeType: targetSite.scopeType || 'project',
            projectKeys: targetSite.projectKeys || [],
            groupName: targetSite.groupName || '',
            lockModels: Boolean(targetSite.lockModels),
            allowAnyModel: targetSite.allowAnyModel,
            priority: targetSite.priority,
            enabled: targetSite.enabled,
            supportedModels: [...(targetSite.supportedModels || []), modelId],
            modelMapping: targetSite.modelMapping,
            source: targetSite.source,
            remark: targetSite.remark,
          });
          await refreshSitesAndProjects();
        } catch (err) {
          message.error(
            err instanceof Error ? err.message : '追加模型白名单失败',
          );
        }
      }
    }
  };

  const renderStageTokenBar = (stageKey: ProjectStageKey, modelId?: string) => {
    if (!isPlatformAdmin || !editingRow || !modelId) return null;
    const field = STAGE_SITE_FIELD_MAP[stageKey];
    return (
      <ProjectStageTokenSelector
        projectKey={editingRow.projectKey}
        stageKey={stageKey}
        modelId={modelId}
        boundSiteId={draftConfig[field]}
        isolationMode={draftConfig.tokenIsolationMode}
        allSites={allSites}
        allModels={allModels}
        disabled={!draftEnabled}
        onSelectSiteId={(sid) =>
          handleSelectStageSiteId(stageKey, modelId, sid)
        }
        onOpenCreate={(sk, mid) =>
          setTokenModalTarget({
            mode: 'create',
            projectKey: editingRow.projectKey,
            projectLabel: editingRow.projectLabel,
            stageKey: sk,
            modelId: mid,
          })
        }
        onOpenEdit={(site, sk, mid) =>
          setTokenModalTarget({
            mode: 'edit',
            projectKey: editingRow.projectKey,
            projectLabel: editingRow.projectLabel,
            stageKey: sk,
            modelId: mid,
            site,
          })
        }
      />
    );
  };

  const draftGroupMixWarnings = useMemo(() => {
    if (
      !isPlatformAdmin ||
      !editingRow ||
      !draftEnabled ||
      allSites.length === 0
    ) {
      return [];
    }
    const pk = editingRow.projectKey;
    const stages: { label: string; modelId?: string; siteId?: number }[] = [];
    const caps = new Set(draftCaps);
    if (caps.has('multimodal')) {
      if (pk === 'jd_graphic') {
        stages.push(
          {
            label: '视觉选图',
            modelId: draftConfig.imageFilterModel,
            siteId: draftConfig.imageFilterSiteId,
          },
          {
            label: '标题文案',
            modelId: draftConfig.copywritingModel,
            siteId: draftConfig.copywritingSiteId,
          },
          {
            label: '提示词生成',
            modelId: draftConfig.promptGenModel,
            siteId: draftConfig.promptGenSiteId,
          },
        );
      } else {
        stages.push({
          label: '对话模型',
          modelId: draftConfig.chatModel,
          siteId: draftConfig.chatSiteId,
        });
        if (pk === 'jd_video') {
          stages.push({
            label: '视觉选图',
            modelId: draftConfig.imageFilterModel,
            siteId: draftConfig.imageFilterSiteId,
          });
        }
      }
    }
    if (caps.has('image')) {
      if (pk === 'jd_graphic' || pk === 'jd_video') {
        stages.push({
          label: '16:9多视图',
          modelId: draftConfig.multiviewModel,
          siteId: draftConfig.multiviewSiteId,
        });
      }
      stages.push({
        label: '生图模型',
        modelId: draftConfig.imageModel,
        siteId: draftConfig.imageSiteId,
      });
    }
    if (caps.has('video')) {
      stages.push({
        label: '视频模型',
        modelId: draftConfig.videoModel,
        siteId: draftConfig.videoSiteId,
      });
    }

    const bySite = new Map<
      number,
      { siteName: string; families: Map<string, string[]> }
    >();
    for (const st of stages) {
      if (!st.modelId) continue;
      const route = previewProjectModelRoute(
        allSites,
        allModels,
        st.modelId,
        pk,
        draftConfig.tokenIsolationMode,
        st.siteId,
      );
      if (
        !route?.site ||
        (route.site.protocolMode || '').toLowerCase() === 'minimax_h3'
      ) {
        continue;
      }
      const fam = inferModelGroupFamily(st.modelId);
      let entry = bySite.get(route.site.id);
      if (!entry) {
        entry = { siteName: route.site.name, families: new Map() };
        bySite.set(route.site.id, entry);
      }
      const list = entry.families.get(fam) || [];
      list.push(`${st.label}(${st.modelId})`);
      entry.families.set(fam, list);
    }

    const warnings: string[] = [];
    for (const [, entry] of bySite) {
      if (entry.families.size <= 1) continue;
      const desc = Array.from(entry.families.entries())
        .map(([fam, items]) => `${fam.toUpperCase()}组[${items.join('、')}]`)
        .join(' + ');
      warnings.push(
        `渠道「${entry.siteName}」当前混用了多个不同模型分组：${desc}。建议点击对应模型下方的「配专属令牌」按分组拆牌。`,
      );
    }
    return warnings;
  }, [
    isPlatformAdmin,
    editingRow,
    draftEnabled,
    allSites,
    allModels,
    draftCaps,
    draftConfig,
  ]);

  const panelContent = (
    <>
      <Card
        size="small"
        variant={embedded ? 'borderless' : 'outlined'}
        style={{ borderRadius: 12 }}
        styles={{ body: { padding: embedded ? '4px 0' : '14px 18px' } }}
      >
        <Flex
          justify="space-between"
          align="center"
          wrap
          gap={10}
          style={{ marginBottom: 14 }}
        >
          <Space wrap size={8}>
            {allowedDepts.length > 1 && (
              <Select
                style={{ width: 140 }}
                popupMatchSelectWidth={false}
                value={deptFilter}
                onChange={(v) => setDeptFilter(v)}
                options={[
                  { label: '全部业务线', value: 'all' },
                  ...allowedDepts.map((dk) => ({
                    value: dk,
                    label: (
                      <Space size={6} align="center">
                        {SUPPLIER_DEPT_META[dk].icon}
                        <span>{SUPPLIER_DEPT_META[dk].label}</span>
                      </Space>
                    ),
                  })),
                ]}
              />
            )}

            <Select
              style={{ width: 140 }}
              popupMatchSelectWidth={false}
              value={statusFilter}
              onChange={(v) => setStatusFilter(v)}
              options={[
                { label: '全部开通状态', value: 'all' },
                { label: '已开启 AI', value: 'enabled' },
                { label: '未开启 AI', value: 'disabled' },
              ]}
            />

            <Select
              style={{ width: 165 }}
              popupMatchSelectWidth={false}
              value={capFilter}
              onChange={(v) => setCapFilter(v)}
              options={[
                { label: '全部 AI 能力', value: 'all' },
                ...AI_CAPABILITY_OPTIONS.map((c) => ({
                  value: c.value,
                  label: (
                    <Space size={6}>
                      {c.icon}
                      <span>{c.label}</span>
                    </Space>
                  ),
                })),
              ]}
            />

            <Input
              style={{ width: 230 }}
              allowClear
              prefix={
                <SearchOutlined
                  style={{ color: 'var(--ant-color-text-secondary)' }}
                />
              }
              placeholder="搜索项目名称 / 编码 / 场景说明"
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
            />
          </Space>

          <Text type="secondary" style={{ fontSize: 12.5 }}>
            已开启 AI <b>{stats.enabledCount}</b> / {stats.total} 个项目 ·
            图像能力 <b>{stats.imageCount}</b> 个 · 视频能力{' '}
            <b>{stats.videoCount}</b> 个
          </Text>
        </Flex>

        <Table<AiProjectConfigSummary>
          bordered
          size="middle"
          rowKey="projectKey"
          loading={isLoading}
          dataSource={filteredProjects}
          pagination={false}
          scroll={{ x: 'max-content' }}
          locale={{
            emptyText: <Empty description="暂无匹配的项目 AI 配置" />,
          }}
          columns={columns}
        />
      </Card>

      <Drawer
        title={
          editingRow
            ? `项目 AI 能力与输出规格配置 · ${editingRow.projectLabel}`
            : '项目 AI 规格配置'
        }
        open={Boolean(editingRow)}
        onClose={() => setEditingRow(null)}
        size={620}
        destroyOnHidden
        extra={
          editingRow && (
            <Button
              type="primary"
              loading={savingProjectKey === editingRow.projectKey}
              onClick={async () => {
                if (draftEnabled && draftCaps.length === 0) {
                  message.warning('开启 AI 时请至少勾选一项 AI 能力');
                  return;
                }
                await handleSaveProject(
                  editingRow,
                  draftEnabled,
                  draftCaps,
                  draftRemark,
                  draftConfig,
                  `已保存「${editingRow.projectLabel}」能力与规格配置`,
                );
                setEditingRow(null);
              }}
            >
              保存配置
            </Button>
          )
        }
      >
        {editingRow && (
          <Flex vertical gap={16}>
            <Flex justify="space-between" align="center">
              <div>
                <Text strong style={{ fontSize: 14 }}>
                  开启本项目 AI 服务
                </Text>
                <div>
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    关闭后，对应业务线将自动隐藏 AGI 中心入口与模型调用能力
                  </Text>
                </div>
              </div>
              <Switch
                checked={draftEnabled}
                checkedChildren="已开启"
                unCheckedChildren="已关闭"
                onChange={setDraftEnabled}
              />
            </Flex>

            <Flex justify="space-between" align="center">
              <div>
                <Text strong style={{ fontSize: 14 }}>
                  向项目业务成员开放「创作工具」
                </Text>
                <div>
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    {editingRow.creativeStudioLocked
                      ? '夸克引入不向成员授予创作权限。'
                      : '关闭后，仅归属该项目的员工与供应商只能使用业务管理后台。'}
                  </Text>
                </div>
              </div>
              <Switch
                checked={Boolean(
                  draftEnabled &&
                    !editingRow.creativeStudioLocked &&
                    (draftConfig.creativeStudioEnabled ?? true),
                )}
                disabled={!draftEnabled || editingRow.creativeStudioLocked}
                checkedChildren="开放"
                unCheckedChildren="关闭"
                onChange={(checked) =>
                  setDraftConfig((prev) => ({
                    ...prev,
                    creativeStudioEnabled: checked,
                  }))
                }
              />
            </Flex>

            {draftGroupMixWarnings.length > 0 && (
              <Alert
                type="warning"
                showIcon
                title="检测到跨模型分组共用同一把令牌（可能触发上游随机漂移分组）"
                description={draftGroupMixWarnings.join('；')}
              />
            )}

            <div>
              <Text strong style={{ display: 'block', marginBottom: 6 }}>
                项目令牌隔离策略
              </Text>
              <Select<NonNullable<ProjectAiMediaConfig['tokenIsolationMode']>>
                style={{ width: '100%' }}
                disabled={!draftEnabled}
                value={draftConfig.tokenIsolationMode || ''}
                onChange={(val) =>
                  setDraftConfig((prev) => ({
                    ...prev,
                    tokenIsolationMode: val,
                  }))
                }
                options={TOKEN_ISOLATION_OPTIONS}
              />
            </div>

            {isPlatformAdmin && (
              <ProjectDedicatedTokensSummary
                projectKey={editingRow.projectKey}
                projectLabel={editingRow.projectLabel}
                allSites={allSites}
                disabled={!draftEnabled}
                onAddToken={() =>
                  setTokenModalTarget({
                    mode: 'create',
                    projectKey: editingRow.projectKey,
                    projectLabel: editingRow.projectLabel,
                  })
                }
                onEditToken={(site) =>
                  setTokenModalTarget({
                    mode: 'edit',
                    projectKey: editingRow.projectKey,
                    projectLabel: editingRow.projectLabel,
                    site,
                  })
                }
                onProbeToken={async (site) => {
                  const res = await platformApi.probeAiSite(site.id);
                  if (res.status === 'ok') {
                    message.success(res.message || '令牌连通正常');
                  } else {
                    message.warning(res.message || '探测异常');
                  }
                  await refreshSitesAndProjects();
                }}
                onDeleteToken={async (site) => {
                  await platformApi.deleteAiSite(site.id);
                  const cleanedConfig: ProjectAiMediaConfig = {
                    ...draftConfig,
                    chatSiteId:
                      draftConfig.chatSiteId === site.id
                        ? 0
                        : draftConfig.chatSiteId,
                    imageFilterSiteId:
                      draftConfig.imageFilterSiteId === site.id
                        ? 0
                        : draftConfig.imageFilterSiteId,
                    copywritingSiteId:
                      draftConfig.copywritingSiteId === site.id
                        ? 0
                        : draftConfig.copywritingSiteId,
                    promptGenSiteId:
                      draftConfig.promptGenSiteId === site.id
                        ? 0
                        : draftConfig.promptGenSiteId,
                    multiviewSiteId:
                      draftConfig.multiviewSiteId === site.id
                        ? 0
                        : draftConfig.multiviewSiteId,
                    imageSiteId:
                      draftConfig.imageSiteId === site.id
                        ? 0
                        : draftConfig.imageSiteId,
                    videoSiteId:
                      draftConfig.videoSiteId === site.id
                        ? 0
                        : draftConfig.videoSiteId,
                  };
                  setDraftConfig(cleanedConfig);
                  await handleSaveProject(
                    editingRow,
                    draftEnabled,
                    draftCaps,
                    draftRemark,
                    cleanedConfig,
                    '专属令牌已移除并更新项目绑定',
                  );
                  await refreshSitesAndProjects();
                }}
              />
            )}

            <div>
              <Text strong style={{ display: 'block', marginBottom: 8 }}>
                一键场景预设（自动填充能力与建议规格）
              </Text>
              <Space wrap size={8}>
                {CAPABILITY_PRESETS.map((preset) => (
                  <Button
                    key={preset.label}
                    size="small"
                    onClick={() => {
                      setDraftEnabled(true);
                      setDraftCaps(preset.capabilities);
                      const isJdGraphic =
                        editingRow.projectKey === 'jd_graphic';
                      const presetChat =
                        preset.aiConfig.chatModel || 'glm-5.3-flash';
                      setDraftConfig((prev) => ({
                        ...prev,
                        ...preset.aiConfig,
                        ...(isJdGraphic
                          ? {
                              imageFilterModel: 'glm-5.3-flash',
                              copywritingModel: presetChat,
                              promptGenModel: 'glm-5.3-flash',
                              multiviewModel: 'gpt-image-2',
                              imageModel: 'gemini-nano-banana-2.1-4k',
                              imageResolution: '4K',
                            }
                          : editingRow.projectKey === 'jd_video'
                            ? {
                                multiviewModel: 'gpt-image-2',
                              }
                            : {}),
                      }));
                      if (!draftRemark.trim()) {
                        setDraftRemark(preset.remarkHint);
                      }
                    }}
                  >
                    {preset.label}
                  </Button>
                ))}
              </Space>
            </div>

            <div>
              <Text strong style={{ display: 'block', marginBottom: 8 }}>
                开通的 AI 能力（可多选）
              </Text>
              <Select<AiCapabilityKey[]>
                mode="multiple"
                style={{ width: '100%' }}
                disabled={!draftEnabled}
                value={draftCaps}
                onChange={setDraftCaps}
                placeholder="请选择本项目需要开通的 AI 能力"
                options={AI_CAPABILITY_OPTIONS.map((opt) => ({
                  value: opt.value,
                  label: `${opt.label}（${opt.description}）`,
                }))}
              />
            </div>

            {draftEnabled && draftCaps.includes('multimodal') && (
              <Card
                size="small"
                title={
                  <Text style={{ fontSize: 13.5 }}>
                    {editingRow.projectKey === 'jd_graphic'
                      ? '多模态分环节模型配置（工作台统一锁定）'
                      : '多模态对话配置'}
                  </Text>
                }
                style={{
                  background: 'var(--ant-color-fill-tertiary)',
                  borderRadius: 10,
                }}
              >
                {editingRow.projectKey === 'jd_graphic' ? (
                  <Flex vertical gap={12}>
                    <div>
                      <Text
                        type="secondary"
                        style={{
                          display: 'block',
                          marginBottom: 4,
                          fontSize: 12,
                        }}
                      >
                        1. 视觉选图模型（用于采集图去重后的 AI
                        视觉筛图与设主图）
                      </Text>
                      <Select
                        style={{ width: '100%' }}
                        value={draftConfig.imageFilterModel}
                        onChange={(val) =>
                          setDraftConfig((prev) => ({
                            ...prev,
                            imageFilterModel: val,
                          }))
                        }
                        options={chatModels.map((m) => ({
                          value: m.modelId,
                          label: (
                            <Space size={8}>
                              <AiVendorLogo
                                vendor={m.vendor}
                                modelId={m.modelId}
                                size={18}
                                useModelLogo
                              />
                              <span>{m.displayName}</span>
                              <Text type="secondary" style={{ fontSize: 12 }}>
                                ({m.modelId})
                              </Text>
                            </Space>
                          ),
                        }))}
                      />
                      {renderStageTokenBar(
                        'imageFilter',
                        draftConfig.imageFilterModel,
                      )}
                    </div>
                    <div>
                      <Text
                        type="secondary"
                        style={{
                          display: 'block',
                          marginBottom: 4,
                          fontSize: 12,
                        }}
                      >
                        2.
                        标题文案模型（用于选题策划、合规标题与三段式正文生成、质检预审）
                      </Text>
                      <Select
                        style={{ width: '100%' }}
                        value={draftConfig.copywritingModel}
                        onChange={(val) =>
                          setDraftConfig((prev) => ({
                            ...prev,
                            copywritingModel: val,
                            chatModel: val,
                          }))
                        }
                        options={chatModels.map((m) => ({
                          value: m.modelId,
                          label: (
                            <Space size={8}>
                              <AiVendorLogo
                                vendor={m.vendor}
                                modelId={m.modelId}
                                size={18}
                                useModelLogo
                              />
                              <span>{m.displayName}</span>
                              <Text type="secondary" style={{ fontSize: 12 }}>
                                ({m.modelId})
                              </Text>
                            </Space>
                          ),
                        }))}
                      />
                      {renderStageTokenBar(
                        'copywriting',
                        draftConfig.copywritingModel,
                      )}
                    </div>
                    <div>
                      <Text
                        type="secondary"
                        style={{
                          display: 'block',
                          marginBottom: 4,
                          fontSize: 12,
                        }}
                      >
                        3. 提示词生成模型（用于编写 3:4
                        竖版生图提示词；与标题文案模型相同时自动合并单次请求省额度）
                      </Text>
                      <Select
                        style={{ width: '100%' }}
                        value={draftConfig.promptGenModel}
                        onChange={(val) =>
                          setDraftConfig((prev) => ({
                            ...prev,
                            promptGenModel: val,
                          }))
                        }
                        options={chatModels.map((m) => ({
                          value: m.modelId,
                          label: (
                            <Space size={8}>
                              <AiVendorLogo
                                vendor={m.vendor}
                                modelId={m.modelId}
                                size={18}
                                useModelLogo
                              />
                              <span>{m.displayName}</span>
                              <Text type="secondary" style={{ fontSize: 12 }}>
                                ({m.modelId})
                              </Text>
                            </Space>
                          ),
                        }))}
                      />
                      {renderStageTokenBar(
                        'promptGen',
                        draftConfig.promptGenModel,
                      )}
                    </div>
                  </Flex>
                ) : (
                  <Flex vertical gap={12}>
                    <div>
                      <Text
                        type="secondary"
                        style={{
                          display: 'block',
                          marginBottom: 6,
                          fontSize: 12,
                        }}
                      >
                        默认对话推理模型（项目内小 Agent 与文本审核默认调用）
                      </Text>
                      <Select
                        style={{ width: '100%' }}
                        value={draftConfig.chatModel}
                        onChange={(val) =>
                          setDraftConfig((prev) => ({
                            ...prev,
                            chatModel: val,
                          }))
                        }
                        options={chatModels.map((m) => ({
                          value: m.modelId,
                          label: (
                            <Space size={8}>
                              <AiVendorLogo
                                vendor={m.vendor}
                                modelId={m.modelId}
                                size={18}
                                useModelLogo
                              />
                              <span>{m.displayName}</span>
                              <Text type="secondary" style={{ fontSize: 12 }}>
                                ({m.modelId})
                              </Text>
                            </Space>
                          ),
                        }))}
                      />
                      {renderStageTokenBar('chat', draftConfig.chatModel)}
                    </div>
                    {editingRow.projectKey === 'jd_video' && (
                      <div>
                        <Text
                          type="secondary"
                          style={{
                            display: 'block',
                            marginBottom: 4,
                            fontSize: 12,
                          }}
                        >
                          视觉选图模型（用于「智能筛图」Skill 甄别同款与设主图）
                        </Text>
                        <Select
                          style={{ width: '100%' }}
                          value={draftConfig.imageFilterModel}
                          onChange={(val) =>
                            setDraftConfig((prev) => ({
                              ...prev,
                              imageFilterModel: val,
                            }))
                          }
                          options={chatModels.map((m) => ({
                            value: m.modelId,
                            label: (
                              <Space size={8}>
                                <AiVendorLogo
                                  vendor={m.vendor}
                                  modelId={m.modelId}
                                  size={18}
                                  useModelLogo
                                />
                                <span>{m.displayName}</span>
                                <Text type="secondary" style={{ fontSize: 12 }}>
                                  ({m.modelId})
                                </Text>
                              </Space>
                            ),
                          }))}
                        />
                        {renderStageTokenBar(
                          'imageFilter',
                          draftConfig.imageFilterModel,
                        )}
                      </div>
                    )}
                  </Flex>
                )}
              </Card>
            )}

            {draftEnabled && draftCaps.includes('image') && (
              <Card
                size="small"
                title={
                  <Text style={{ fontSize: 13.5 }}>
                    {editingRow.projectKey === 'jd_graphic'
                      ? '最终绘图模型与输出规格（分辨率 / 尺寸自主配置）'
                      : '图像生成默认规格（分辨率 / 尺寸自主配置）'}
                  </Text>
                }
                style={{
                  background: 'var(--ant-color-fill-tertiary)',
                  borderRadius: 10,
                }}
              >
                <Row gutter={[12, 12]}>
                  {(editingRow.projectKey === 'jd_graphic' ||
                    editingRow.projectKey === 'jd_video') && (
                    <Col span={24}>
                      <Text
                        type="secondary"
                        style={{
                          display: 'block',
                          marginBottom: 4,
                          fontSize: 12,
                        }}
                      >
                        商品多视图锚点模型（16:9 实物档案板，推荐 GPT-Image-2）
                      </Text>
                      <Select
                        style={{ width: '100%' }}
                        value={
                          findModelById(
                            imageModels,
                            draftConfig.multiviewModel || 'gpt-image-2',
                          )?.modelId ||
                          draftConfig.multiviewModel ||
                          'gpt-image-2'
                        }
                        onChange={(val) =>
                          setDraftConfig((prev) => ({
                            ...prev,
                            multiviewModel: val,
                          }))
                        }
                        options={imageModels.map((m) => ({
                          value: m.modelId,
                          label: (
                            <Space size={6}>
                              <AiVendorLogo
                                vendor={m.vendor}
                                modelId={m.modelId}
                                size={16}
                                useModelLogo
                              />
                              <span>{m.displayName}</span>
                            </Space>
                          ),
                        }))}
                      />
                      {renderStageTokenBar(
                        'multiview',
                        draftConfig.multiviewModel || 'gpt-image-2',
                      )}
                    </Col>
                  )}
                  <Col span={14}>
                    <Text
                      type="secondary"
                      style={{
                        display: 'block',
                        marginBottom: 4,
                        fontSize: 12,
                      }}
                    >
                      {editingRow.projectKey === 'jd_graphic'
                        ? '最终正式生图模型（3:4 种草成图，推荐 Nano Banana 2.1 4K）'
                        : '默认图像模型'}
                    </Text>
                    <Select
                      style={{ width: '100%' }}
                      value={activeImgModel?.modelId || draftConfig.imageModel}
                      onChange={handleChangeDraftImageModel}
                      options={imageModels.map((m) => ({
                        value: m.modelId,
                        label: (
                          <Space size={6}>
                            <AiVendorLogo
                              vendor={m.vendor}
                              modelId={m.modelId}
                              size={16}
                              useModelLogo
                            />
                            <span>{m.displayName}</span>
                          </Space>
                        ),
                      }))}
                    />
                    {renderStageTokenBar(
                      'image',
                      activeImgModel?.modelId || draftConfig.imageModel,
                    )}
                  </Col>
                  {editingRow.projectKey === 'jd_graphic' && (
                    <Col span={24}>
                      <Card
                        size="small"
                        variant="outlined"
                        style={{ borderRadius: 8, marginTop: 4 }}
                        title="种草图文剧本直出、按单价智能路由与甲方终检飞轮"
                      >
                        <Row gutter={[12, 12]}>
                          <Col span={12}>
                            <Text
                              type="secondary"
                              style={{
                                display: 'block',
                                marginBottom: 4,
                                fontSize: 12,
                              }}
                            >
                              图文核心生图路线
                            </Text>
                            <Select
                              style={{ width: '100%' }}
                              value={
                                draftConfig.graphicPipelineMode ||
                                'hybrid_scene_grid'
                              }
                              onChange={(val) =>
                                setDraftConfig((prev) => ({
                                  ...prev,
                                  graphicPipelineMode: val,
                                }))
                              }
                              options={[
                                {
                                  label:
                                    '实拍空镜四宫格 + 16:9人物资产池（推荐 · ¥0.10/篇）',
                                  value: 'hybrid_scene_grid',
                                },
                                {
                                  label:
                                    '实拍空镜单张满画质 + 16:9人物池（2480×3312 · ¥0.40/篇）',
                                  value: 'hybrid_single',
                                },
                                {
                                  label:
                                    '反商业化纯文本摄影剧本 + 0原图四宫格（兼容模式）',
                                  value: 'recipe_grid',
                                },
                                {
                                  label: '旧版空镜线稿编排（历史回退）',
                                  value: 'legacy',
                                },
                              ]}
                            />
                          </Col>
                          <Col span={12}>
                            <Text
                              type="secondary"
                              style={{
                                display: 'block',
                                marginBottom: 4,
                                fontSize: 12,
                              }}
                            >
                              四宫格成本路由策略
                            </Text>
                            <Select
                              style={{ width: '100%' }}
                              value={
                                draftConfig.costRoutingMode ||
                                'primary_failover'
                              }
                              onChange={(val) =>
                                setDraftConfig((prev) => ({
                                  ...prev,
                                  costRoutingMode: val,
                                }))
                              }
                              options={[
                                {
                                  label:
                                    '主力优先 + 三级容灾（推荐：gpt-image-2 → seedream-v5.5 → v5-flash）',
                                  value: 'primary_failover',
                                },
                                {
                                  label:
                                    '按渠道单价自动选最便宜就绪模型（省钱优先）',
                                  value: 'cheapest_ready',
                                },
                                {
                                  label: '锁定上方指定正式生图模型',
                                  value: 'fixed_model',
                                },
                              ]}
                            />
                          </Col>
                          <Col span={8}>
                            <Space>
                              <Switch
                                checked={draftConfig.enableSensorSoften ?? true}
                                onChange={(checked) =>
                                  setDraftConfig((prev) => ({
                                    ...prev,
                                    enableSensorSoften: checked,
                                  }))
                                }
                              />
                              <Text style={{ fontSize: 12.5 }}>
                                0元手机传感器微柔化
                              </Text>
                            </Space>
                          </Col>
                          <Col span={8}>
                            <Space>
                              <Switch
                                checked={draftConfig.enableClientQa ?? true}
                                onChange={(checked) =>
                                  setDraftConfig((prev) => ({
                                    ...prev,
                                    enableClientQa: checked,
                                  }))
                                }
                              />
                              <Text style={{ fontSize: 12.5 }}>
                                glm-5.3-flash 7项终检
                              </Text>
                            </Space>
                          </Col>
                          <Col span={8}>
                            <Space>
                              <Text type="secondary" style={{ fontSize: 12 }}>
                                FAIL重抽上限
                              </Text>
                              <Select
                                size="small"
                                style={{ width: 88 }}
                                value={draftConfig.qaRetryLimit ?? 1}
                                onChange={(val) =>
                                  setDraftConfig((prev) => ({
                                    ...prev,
                                    qaRetryLimit: val,
                                  }))
                                }
                                options={[
                                  { label: '不重抽 (0)', value: 0 },
                                  { label: '重抽 1 次', value: 1 },
                                  { label: '重抽 2 次', value: 2 },
                                ]}
                              />
                            </Space>
                          </Col>
                          <Col span={12}>
                            <Space>
                              <Switch
                                checked={
                                  draftConfig.enableSinglePanelRepair ?? true
                                }
                                onChange={(checked) =>
                                  setDraftConfig((prev) => ({
                                    ...prev,
                                    enableSinglePanelRepair: checked,
                                  }))
                                }
                              />
                              <Text style={{ fontSize: 12.5 }}>
                                QA 异常单格精准补绘（仅重画问题格 ¥0.10/格）
                              </Text>
                            </Space>
                          </Col>
                          <Col span={12}>
                            <Space>
                              <Text type="secondary" style={{ fontSize: 12 }}>
                                单篇单格补绘上限
                              </Text>
                              <Select
                                size="small"
                                style={{ width: 150 }}
                                value={draftConfig.maxPanelRepairsPerPost ?? 1}
                                onChange={(val) =>
                                  setDraftConfig((prev) => ({
                                    ...prev,
                                    maxPanelRepairsPerPost: val,
                                  }))
                                }
                                options={[
                                  { label: '最多 1 格（¥0.20 封顶）', value: 1 },
                                  { label: '最多 2 格（¥0.30 封顶）', value: 2 },
                                ]}
                              />
                            </Space>
                          </Col>
                        </Row>
                      </Card>
                    </Col>
                  )}
                  <Col span={10}>
                    <Text
                      type="secondary"
                      style={{
                        display: 'block',
                        marginBottom: 4,
                        fontSize: 12,
                      }}
                    >
                      输出分辨率档位
                    </Text>
                    <Select
                      style={{ width: '100%' }}
                      value={draftConfig.imageResolution}
                      onChange={(val) =>
                        setDraftConfig((prev) => ({
                          ...prev,
                          imageResolution: val,
                        }))
                      }
                      options={activeImgResolutions.map((r) => ({
                        value: r,
                        label: formatResolutionLabel(r),
                      }))}
                    />
                  </Col>
                  <Col span={14}>
                    <Text
                      type="secondary"
                      style={{
                        display: 'block',
                        marginBottom: 4,
                        fontSize: 12,
                      }}
                    >
                      画幅比例与目标尺寸
                    </Text>
                    <Select
                      style={{ width: '100%' }}
                      value={draftConfig.imageAspectRatio}
                      onChange={(val) =>
                        setDraftConfig((prev) => ({
                          ...prev,
                          imageAspectRatio: val,
                        }))
                      }
                      options={activeImgRatios.map((ar) => {
                        const px = resolveImagePixelPreview(
                          activeImgModel?.modelId,
                          draftConfig.imageResolution,
                          ar,
                        );
                        return {
                          value: ar,
                          label: `${formatAspectRatioLabel(ar)} · ${px}`,
                        };
                      })}
                    />
                  </Col>
                  <Col span={10}>
                    <Text
                      type="secondary"
                      style={{
                        display: 'block',
                        marginBottom: 4,
                        fontSize: 12,
                      }}
                    >
                      出图画质档位
                    </Text>
                    <Select
                      style={{ width: '100%' }}
                      value={draftConfig.imageQuality || 'high'}
                      onChange={(val) =>
                        setDraftConfig((prev) => ({
                          ...prev,
                          imageQuality: val,
                        }))
                      }
                      options={IMAGE_QUALITY_OPTIONS}
                    />
                  </Col>
                  <Col span={24}>
                    <Text
                      type="secondary"
                      style={{
                        display: 'block',
                        marginBottom: 4,
                        fontSize: 12,
                      }}
                    >
                      自定义固定像素尺寸（可选，如
                      1080x1440；留空按上方比例与档位自动计算）
                    </Text>
                    <Input
                      allowClear
                      value={draftConfig.imageCustomSize}
                      onChange={(e) =>
                        setDraftConfig((prev) => ({
                          ...prev,
                          imageCustomSize: e.target.value,
                        }))
                      }
                      placeholder={`留空默认输出 ${resolveImagePixelPreview(
                        activeImgModel?.modelId,
                        draftConfig.imageResolution,
                        draftConfig.imageAspectRatio,
                      )}`}
                    />
                  </Col>
                </Row>
              </Card>
            )}

            {draftEnabled && draftCaps.includes('video') && (
              <Card
                size="small"
                title={
                  <Text style={{ fontSize: 13.5 }}>
                    视频生成默认规格（分辨率 / 比例 / 时长自主配置）
                  </Text>
                }
                style={{
                  background: 'var(--ant-color-fill-tertiary)',
                  borderRadius: 10,
                }}
              >
                <Row gutter={[12, 12]}>
                  <Col span={14}>
                    <Text
                      type="secondary"
                      style={{
                        display: 'block',
                        marginBottom: 4,
                        fontSize: 12,
                      }}
                    >
                      默认视频模型
                    </Text>
                    <Select
                      style={{ width: '100%' }}
                      value={activeVidModel?.modelId || draftConfig.videoModel}
                      onChange={handleChangeDraftVideoModel}
                      options={videoModels.map((m) => ({
                        value: m.modelId,
                        label: (
                          <Space size={6}>
                            <AiVendorLogo
                              vendor={m.vendor}
                              modelId={m.modelId}
                              size={16}
                              useModelLogo
                            />
                            <span>{m.displayName}</span>
                            <Text type="secondary" style={{ fontSize: 11.5 }}>
                              ({getModelSupportedResolutions(m).join('/')})
                            </Text>
                          </Space>
                        ),
                      }))}
                    />
                    {renderStageTokenBar(
                      'video',
                      activeVidModel?.modelId || draftConfig.videoModel,
                    )}
                  </Col>
                  <Col span={10}>
                    <Text
                      type="secondary"
                      style={{
                        display: 'block',
                        marginBottom: 4,
                        fontSize: 12,
                      }}
                    >
                      视频分辨率
                    </Text>
                    <Select
                      style={{ width: '100%' }}
                      value={draftConfig.videoResolution}
                      onChange={(val) =>
                        setDraftConfig((prev) => ({
                          ...prev,
                          videoResolution: val,
                        }))
                      }
                      options={activeVidResolutions.map((r) => ({
                        value: r,
                        label: isMagiSelected
                          ? `${formatResolutionLabel(r)}（唯一支持）`
                          : formatResolutionLabel(r),
                      }))}
                    />
                  </Col>

                  {isMagiSelected && (
                    <Col span={24}>
                      <Alert
                        type="info"
                        showIcon
                        title="MAGI-2（Sand AI）仅支持固定 1080P 全高清输出；如需使用 480P / 720P 分辨率降本提速，可切换上方模型为 Seedance 或通义万相。"
                      />
                    </Col>
                  )}

                  <Col span={12}>
                    <Text
                      type="secondary"
                      style={{
                        display: 'block',
                        marginBottom: 4,
                        fontSize: 12,
                      }}
                    >
                      视频画幅比例
                    </Text>
                    <Select
                      style={{ width: '100%' }}
                      value={draftConfig.videoAspectRatio}
                      onChange={(val) =>
                        setDraftConfig((prev) => ({
                          ...prev,
                          videoAspectRatio: val,
                        }))
                      }
                      options={activeVidRatios.map((ar) => ({
                        value: ar,
                        label: formatAspectRatioLabel(ar),
                      }))}
                    />
                  </Col>
                  <Col span={7}>
                    <Text
                      type="secondary"
                      style={{
                        display: 'block',
                        marginBottom: 4,
                        fontSize: 12,
                      }}
                    >
                      默认生成时长
                    </Text>
                    <Select
                      style={{ width: '100%' }}
                      value={draftConfig.videoDuration}
                      onChange={(val) =>
                        setDraftConfig((prev) => ({
                          ...prev,
                          videoDuration: val,
                        }))
                      }
                      options={activeVidDurMeta.options.map((sec) => ({
                        value: sec,
                        label: `${sec} 秒`,
                      }))}
                    />
                  </Col>
                  <Col span={5}>
                    <Text
                      type="secondary"
                      style={{
                        display: 'block',
                        marginBottom: 6,
                        fontSize: 12,
                      }}
                    >
                      原生音效
                    </Text>
                    <Switch
                      checked={draftConfig.videoAudio ?? true}
                      checkedChildren="开启"
                      unCheckedChildren="静音"
                      onChange={(checked) =>
                        setDraftConfig((prev) => ({
                          ...prev,
                          videoAudio: checked,
                        }))
                      }
                    />
                  </Col>
                </Row>
              </Card>
            )}

            <div>
              <Text strong style={{ display: 'block', marginBottom: 8 }}>
                业务应用场景说明
              </Text>
              <Input.TextArea
                rows={2}
                value={draftRemark}
                onChange={(e) => setDraftRemark(e.target.value)}
                placeholder="简述本项目使用 AI 的核心场景，例如：短视频生成、图文改写、违禁词检测"
              />
            </div>
          </Flex>
        )}
      </Drawer>

      <ProjectTokenModal
        target={tokenModalTarget}
        allSites={allSites}
        allModels={allModels}
        onClose={() => setTokenModalTarget(null)}
        onSaved={async (savedSite, opts) => {
          if (!editingRow) {
            await refreshSitesAndProjects();
            return;
          }
          const nextConfig: ProjectAiMediaConfig = { ...draftConfig };
          if (opts.targetStageKey) {
            nextConfig[STAGE_SITE_FIELD_MAP[opts.targetStageKey]] =
              savedSite.id;
          }
          if (opts.applySameFamilyStages) {
            const stageModels: [ProjectStageKey, string | undefined][] = [
              ['chat', nextConfig.chatModel],
              ['imageFilter', nextConfig.imageFilterModel],
              ['copywriting', nextConfig.copywritingModel],
              ['promptGen', nextConfig.promptGenModel],
              ['multiview', nextConfig.multiviewModel],
              ['image', nextConfig.imageModel],
              ['video', nextConfig.videoModel],
            ];
            for (const [sk, mid] of stageModels) {
              if (mid && inferModelGroupFamily(mid) === opts.family) {
                nextConfig[STAGE_SITE_FIELD_MAP[sk]] = savedSite.id;
              }
            }
          }
          setDraftConfig(nextConfig);
          await handleSaveProject(
            editingRow,
            draftEnabled,
            draftCaps,
            draftRemark,
            nextConfig,
            `已保存「${editingRow.projectLabel}」专属令牌并立即绑定`,
          );
          await refreshSitesAndProjects();
        }}
      />
    </>
  );

  if (embedded) return panelContent;

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      {panelContent}
    </PageContainer>
  );
};

const AiCenterProjectsPage: React.FC = () => <ProjectAiConfigPanel />;

export default AiCenterProjectsPage;
