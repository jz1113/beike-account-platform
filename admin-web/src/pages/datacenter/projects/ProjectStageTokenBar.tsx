import {
  ApiOutlined,
  DeleteOutlined,
  EditOutlined,
  KeyOutlined,
  PlusOutlined,
} from '@ant-design/icons';
import {
  App,
  Button,
  Card,
  Checkbox,
  Flex,
  Form,
  Input,
  Modal,
  Popconfirm,
  Select,
  Space,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { platformApi } from '@/services/manage/platform';
import type {
  AiModelCatalogItem,
  AiProviderSite,
  ProjectAiMediaConfig,
} from '@/services/manage/types';

const { Text } = Typography;

export type ProjectStageKey =
  | 'chat'
  | 'imageFilter'
  | 'copywriting'
  | 'promptGen'
  | 'multiview'
  | 'image'
  | 'video';

export const STAGE_SITE_FIELD_MAP: Record<
  ProjectStageKey,
  keyof Pick<
    ProjectAiMediaConfig,
    | 'chatSiteId'
    | 'imageFilterSiteId'
    | 'copywritingSiteId'
    | 'promptGenSiteId'
    | 'multiviewSiteId'
    | 'imageSiteId'
    | 'videoSiteId'
  >
> = {
  chat: 'chatSiteId',
  imageFilter: 'imageFilterSiteId',
  copywriting: 'copywritingSiteId',
  promptGen: 'promptGenSiteId',
  multiview: 'multiviewSiteId',
  image: 'imageSiteId',
  video: 'videoSiteId',
};

export function inferModelGroupFamily(modelId?: string): string {
  const low = (modelId || '').trim().toLowerCase();
  if (!low) return 'other';
  if (
    low.includes('gpt') ||
    low.startsWith('o1') ||
    low.startsWith('o3') ||
    low.startsWith('o4')
  ) {
    return 'gpt';
  }
  if (low.includes('gemini') || low.includes('nano-banana')) return 'gemini';
  if (low.includes('claude')) return 'claude';
  if (low.includes('glm')) return 'glm';
  if (low.includes('qwen') || low.includes('wan')) return 'qwen';
  if (
    low.includes('doubao') ||
    low.startsWith('seedream') ||
    low.includes('seedance')
  ) {
    return 'doubao';
  }
  if (low.includes('deepseek')) return 'deepseek';
  if (low.includes('minimax')) return 'minimax';
  if (low.includes('magi')) return 'sandai';
  return 'other';
}

export function getRecommendedGroupPreset(modelId?: string): {
  groupName: string;
  models: string[];
  family: string;
} {
  const fam = inferModelGroupFamily(modelId);
  const ensureCurrent = (list: string[]) => {
    const trimmed = (modelId || '').trim();
    if (
      trimmed &&
      !list.some((item) => item.toLowerCase() === trimmed.toLowerCase())
    ) {
      return [trimmed, ...list];
    }
    return list;
  };
  switch (fam) {
    case 'gpt':
      return {
        family: fam,
        groupName: 'GPT多视图组',
        models: ensureCurrent([
          'gpt-image-2',
          'gpt-image-2.6-sunburst',
          'gpt-image-2.6-flare',
          'gpt-image-2.5-sunburst',
          'gpt-6.2-sol',
        ]),
      };
    case 'gemini':
      return {
        family: fam,
        groupName: 'Gemini生图组',
        models: ensureCurrent([
          'gemini-nano-banana-3-4k',
          'gemini-nano-banana-3-2k',
          'gemini-nano-banana-3',
          'gemini-nano-banana-2.1-4k',
          'gemini-nano-banana-2.1-2k',
          'gemini-nano-banana-2.1',
          'gemini-3.1-flash-image-preview',
          'gemini-4-argon',
        ]),
      };
    case 'glm':
      return {
        family: fam,
        groupName: 'GLM多模态组',
        models: ensureCurrent(['glm-5.3-flash', 'glm-5.3']),
      };
    case 'sandai':
      return {
        family: fam,
        groupName: 'MAGI视频组',
        models: ensureCurrent(['magi-2']),
      };
    case 'claude':
      return {
        family: fam,
        groupName: 'Claude组',
        models: ensureCurrent(['claude-fable-5-2', 'claude-haiku-5-5']),
      };
    case 'qwen':
      return {
        family: fam,
        groupName: '通义千问组',
        models: ensureCurrent(['qwen3.8-max', 'wan3.0-video']),
      };
    default:
      return {
        family: fam,
        groupName: `${fam === 'other' ? '模型' : fam.toUpperCase()}专属组`,
        models: ensureCurrent([]),
      };
  }
}

export function previewProjectModelRoute(
  sites: AiProviderSite[],
  allModels: AiModelCatalogItem[],
  modelId: string | undefined,
  projectKey: string,
  isolationMode: ProjectAiMediaConfig['tokenIsolationMode'],
  preferredSiteId?: number,
): { site?: AiProviderSite; isDedicated: boolean } | null {
  const target = (modelId || '').trim().toLowerCase();
  if (!target || sites.length === 0) return null;
  const modelMeta = allModels.find(
    (m) =>
      m.modelId.toLowerCase() === target ||
      (m.aliases || []).some((a) => a.toLowerCase() === target),
  );
  const canonical = (modelMeta?.modelId || modelId || '').trim().toLowerCase();
  const aliases = (modelMeta?.aliases || []).map((a) => a.toLowerCase());
  const targets = [canonical, target, ...aliases].filter(Boolean);
  const prefIds = modelMeta?.preferredSiteIds || [];

  const candidates: {
    site: AiProviderSite;
    dedicated: boolean;
    exact: boolean;
    healthy: boolean;
    prefIdx: number;
  }[] = [];

  for (const s of sites) {
    if (!s.enabled) continue;
    const isDedicated =
      s.scopeType === 'project' &&
      (s.projectKeys || []).some(
        (k) => k.toLowerCase() === projectKey.toLowerCase(),
      );
    if (s.scopeType === 'project' && !isDedicated) continue;
    if (!isDedicated && isolationMode === 'strict') continue;

    const proto = (s.protocolMode || '').toLowerCase();
    const isH3 = proto === 'minimax_h3';
    if (!isH3 && !s.hasApiKey) continue;
    if (proto === 'sandai_cn' && !canonical.includes('magi')) continue;

    const explicitMatch =
      (s.supportedModels || []).some((m) =>
        targets.includes(m.trim().toLowerCase()),
      ) ||
      Object.keys(s.modelMapping || {}).some((k) =>
        targets.includes(k.trim().toLowerCase()),
      );
    const allowWildcard =
      s.allowAnyModel &&
      !s.lockModels &&
      !(!isDedicated && isolationMode === 'fallback_same_group') &&
      !(canonical.includes('magi') && proto === 'openai_relay');

    if (isH3) {
      if (!explicitMatch && (s.supportedModels || []).length > 0) continue;
    } else if (!explicitMatch && !allowWildcard) {
      continue;
    }

    const pIdx = prefIds.indexOf(s.id);
    candidates.push({
      site: s,
      dedicated: isDedicated,
      exact: explicitMatch || isH3,
      healthy: (s.lastCheckStatus || '').toLowerCase() !== 'error',
      prefIdx: pIdx >= 0 ? pIdx : prefIds.length + 1000,
    });
  }

  candidates.sort((a, b) => {
    if (preferredSiteId && preferredSiteId > 0) {
      const aReq = a.site.id === preferredSiteId;
      const bReq = b.site.id === preferredSiteId;
      if (aReq !== bReq) return aReq ? -1 : 1;
    }
    if (a.healthy !== b.healthy) return a.healthy ? -1 : 1;
    if (a.dedicated !== b.dedicated) return a.dedicated ? -1 : 1;
    if (a.prefIdx !== b.prefIdx) return a.prefIdx - b.prefIdx;
    if (a.exact !== b.exact) return a.exact ? -1 : 1;
    return (b.site.priority || 0) - (a.site.priority || 0);
  });

  if (candidates.length === 0) return { isDedicated: false };
  return { site: candidates[0].site, isDedicated: candidates[0].dedicated };
}

export function getProjectDedicatedSites(
  sites: AiProviderSite[],
  projectKey: string,
): AiProviderSite[] {
  const pk = projectKey.toLowerCase();
  return sites.filter(
    (s) =>
      s.scopeType === 'project' &&
      (s.projectKeys || []).some((k) => k.toLowerCase() === pk),
  );
}

export const ProjectStageTokenSelector: React.FC<{
  projectKey: string;
  stageKey: ProjectStageKey;
  modelId?: string;
  boundSiteId?: number;
  isolationMode?: ProjectAiMediaConfig['tokenIsolationMode'];
  allSites: AiProviderSite[];
  allModels: AiModelCatalogItem[];
  disabled?: boolean;
  onSelectSiteId: (siteId: number) => void | Promise<void>;
  onOpenCreate: (stageKey: ProjectStageKey, modelId?: string) => void;
  onOpenEdit: (
    site: AiProviderSite,
    stageKey: ProjectStageKey,
    modelId?: string,
  ) => void;
}> = ({
  projectKey,
  stageKey,
  modelId,
  boundSiteId,
  isolationMode,
  allSites,
  allModels,
  disabled,
  onSelectSiteId,
  onOpenCreate,
  onOpenEdit,
}) => {
  const projectSites = useMemo(
    () => getProjectDedicatedSites(allSites, projectKey),
    [allSites, projectKey],
  );
  const selectedSite = useMemo(
    () =>
      boundSiteId && boundSiteId > 0
        ? projectSites.find((s) => s.id === boundSiteId)
        : undefined,
    [boundSiteId, projectSites],
  );
  const autoRoute = useMemo(
    () =>
      previewProjectModelRoute(
        allSites,
        allModels,
        modelId,
        projectKey,
        isolationMode,
      ),
    [allSites, allModels, modelId, projectKey, isolationMode],
  );

  const autoLabel = useMemo(() => {
    if (!autoRoute?.site) {
      return isolationMode === 'strict'
        ? '未配专属令牌（严格隔离下将阻断）'
        : '跟随全局默认（未匹配可用渠道）';
    }
    const mask = autoRoute.site.apiKeyMasked
      ? ` (${autoRoute.site.apiKeyMasked})`
      : '';
    if (autoRoute.isDedicated) {
      const label = autoRoute.site.groupName || autoRoute.site.name;
      return `自动匹配专享：${label}${mask}`;
    }
    return `跟随全局默认：${autoRoute.site.name}${mask}`;
  }, [autoRoute, isolationMode]);

  const selectValue = selectedSite ? selectedSite.id : 0;

  return (
    <Flex
      align="center"
      gap={6}
      style={{
        marginTop: 6,
        padding: '4px 8px',
        borderRadius: 6,
        background: 'var(--ant-color-fill-quaternary)',
        border: '1px solid var(--ant-color-border-secondary)',
      }}
    >
      <KeyOutlined
        style={{
          fontSize: 12,
          color:
            selectedSite || autoRoute?.isDedicated
              ? 'var(--ant-color-success)'
              : 'var(--ant-color-text-secondary)',
          flexShrink: 0,
        }}
      />
      <Text
        type="secondary"
        style={{ fontSize: 11.5, flexShrink: 0, userSelect: 'none' }}
      >
        令牌
      </Text>
      <Select<number>
        size="small"
        variant="borderless"
        disabled={disabled}
        style={{ flex: 1, minWidth: 0, fontSize: 12 }}
        value={selectValue}
        popupMatchSelectWidth={false}
        onChange={(val) => {
          void onSelectSiteId(val || 0);
        }}
        options={[
          {
            value: 0,
            label: autoLabel,
          },
          ...projectSites.map((s) => {
            const label = s.groupName
              ? `${s.groupName} · ${s.name.split('·')[0].trim()}`
              : s.name;
            const mask = s.apiKeyMasked ? ` (${s.apiKeyMasked})` : '';
            const statusHint = s.enabled ? '' : ' [已停用]';
            return {
              value: s.id,
              label: `专享 · ${label}${mask}${statusHint}`,
            };
          }),
        ]}
      />
      {selectedSite ? (
        <Space size={2} style={{ flexShrink: 0 }}>
          <Tooltip title="更换此专属分组令牌的 API Key 或修改适用模型">
            <Button
              size="small"
              type="link"
              icon={<EditOutlined />}
              disabled={disabled}
              style={{ paddingInline: 4, fontSize: 12, height: 22 }}
              onClick={() => onOpenEdit(selectedSite, stageKey, modelId)}
            >
              换密钥
            </Button>
          </Tooltip>
          <Tooltip title="新建另一把独立分组令牌">
            <Button
              size="small"
              type="text"
              icon={<PlusOutlined />}
              disabled={disabled}
              aria-label="新增分组令牌"
              style={{ paddingInline: 4, fontSize: 12, height: 22 }}
              onClick={() => onOpenCreate(stageKey, modelId)}
            />
          </Tooltip>
        </Space>
      ) : (
        <Button
          size="small"
          type="link"
          icon={<PlusOutlined />}
          disabled={disabled}
          style={{
            paddingInline: 4,
            fontSize: 12,
            height: 22,
            flexShrink: 0,
          }}
          onClick={() => onOpenCreate(stageKey, modelId)}
        >
          配专属令牌
        </Button>
      )}
    </Flex>
  );
};

export const ProjectDedicatedTokensSummary: React.FC<{
  projectKey: string;
  projectLabel: string;
  allSites: AiProviderSite[];
  disabled?: boolean;
  onAddToken: () => void;
  onEditToken: (site: AiProviderSite) => void;
  onProbeToken: (site: AiProviderSite) => Promise<void>;
  onDeleteToken: (site: AiProviderSite) => Promise<void>;
}> = ({
  projectKey,
  projectLabel,
  allSites,
  disabled,
  onAddToken,
  onEditToken,
  onProbeToken,
  onDeleteToken,
}) => {
  const [probingIds, setProbingIds] = useState<Set<number>>(() => new Set());
  const projectSites = useMemo(
    () => getProjectDedicatedSites(allSites, projectKey),
    [allSites, projectKey],
  );

  return (
    <Card
      size="small"
      title={
        <Space size={6}>
          <KeyOutlined />
          <Text style={{ fontSize: 13 }}>
            「{projectLabel}」专属分组令牌池 ({projectSites.length})
          </Text>
        </Space>
      }
      extra={
        <Button
          size="small"
          type="primary"
          ghost
          icon={<PlusOutlined />}
          disabled={disabled}
          onClick={onAddToken}
        >
          新增分组令牌
        </Button>
      }
      style={{
        background: 'var(--ant-color-fill-tertiary)',
        borderRadius: 10,
      }}
    >
      {projectSites.length === 0 ? (
        <Text type="secondary" style={{ fontSize: 12 }}>
          暂未配置项目专属令牌，当前各环节默认回退「渠道与定价」中的全局渠道。点击下方模型旁的「配专属令牌」或右上角按钮即可直接添加。
        </Text>
      ) : (
        <Flex vertical gap={8}>
          {projectSites.map((site) => (
            <Flex
              key={site.id}
              justify="space-between"
              align="center"
              gap={8}
              style={{
                padding: '6px 10px',
                borderRadius: 8,
                background: 'var(--ant-color-bg-container)',
                border: '1px solid var(--ant-color-border-secondary)',
              }}
            >
              <div style={{ minWidth: 0, flex: 1 }}>
                <Space size={6} wrap>
                  <Text strong style={{ fontSize: 12.5 }}>
                    {site.groupName || site.name}
                  </Text>
                  <Tag style={{ margin: 0, fontSize: 11 }}>
                    {site.apiKeyMasked || '无密钥'}
                  </Tag>
                  <Tag
                    color={
                      site.lastCheckStatus === 'ok'
                        ? 'success'
                        : site.lastCheckStatus === 'error'
                          ? 'error'
                          : 'default'
                    }
                    style={{ margin: 0, fontSize: 11 }}
                  >
                    {site.lastCheckStatus === 'ok'
                      ? '连通正常'
                      : site.lastCheckStatus === 'error'
                        ? '探测异常'
                        : '待探测'}
                  </Tag>
                </Space>
                <div>
                  <Text
                    type="secondary"
                    ellipsis={{
                      tooltip: (site.supportedModels || []).join(', '),
                    }}
                    style={{ fontSize: 11.5, display: 'block', maxWidth: 360 }}
                  >
                    绑定模型 ({site.supportedModels?.length || 0})：
                    {(site.supportedModels || []).join(', ') || '未指定'}
                  </Text>
                </div>
              </div>
              <Space size={4} style={{ flexShrink: 0 }}>
                <Tooltip title="探测连通性">
                  <Button
                    size="small"
                    icon={<ApiOutlined />}
                    loading={probingIds.has(site.id)}
                    disabled={disabled}
                    onClick={async () => {
                      if (probingIds.has(site.id)) return;
                      setProbingIds((prev) => {
                        const next = new Set(prev);
                        next.add(site.id);
                        return next;
                      });
                      try {
                        await onProbeToken(site);
                      } finally {
                        setProbingIds((prev) => {
                          const next = new Set(prev);
                          next.delete(site.id);
                          return next;
                        });
                      }
                    }}
                  />
                </Tooltip>
                <Tooltip title="更换密钥或调整模型">
                  <Button
                    size="small"
                    icon={<EditOutlined />}
                    disabled={disabled}
                    onClick={() => onEditToken(site)}
                  />
                </Tooltip>
                <Popconfirm
                  title={`删除专属令牌「${site.groupName || site.name}」？`}
                  description="删除后已绑定该令牌的环节将自动切回默认匹配。"
                  okText="确认删除"
                  onConfirm={() => onDeleteToken(site)}
                >
                  <Button
                    size="small"
                    danger
                    icon={<DeleteOutlined />}
                    disabled={disabled}
                  />
                </Popconfirm>
              </Space>
            </Flex>
          ))}
        </Flex>
      )}
    </Card>
  );
};

export interface ProjectTokenModalTarget {
  mode: 'create' | 'edit';
  projectKey: string;
  projectLabel: string;
  stageKey?: ProjectStageKey;
  modelId?: string;
  site?: AiProviderSite;
}

export const ProjectTokenModal: React.FC<{
  target: ProjectTokenModalTarget | null;
  allSites: AiProviderSite[];
  allModels: AiModelCatalogItem[];
  onClose: () => void;
  onSaved: (
    savedSite: AiProviderSite,
    options: {
      applySameFamilyStages: boolean;
      targetStageKey?: ProjectStageKey;
      family: string;
    },
  ) => Promise<void>;
}> = ({ target, allSites, allModels, onClose, onSaved }) => {
  const { message } = App.useApp();
  const [saving, setSaving] = useState(false);

  const globalSites = useMemo(
    () =>
      allSites.filter(
        (s) =>
          s.scopeType !== 'project' &&
          (s.protocolMode || '').toLowerCase() !== 'minimax_h3',
      ),
    [allSites],
  );

  const preset = useMemo(
    () => getRecommendedGroupPreset(target?.modelId),
    [target?.modelId],
  );

  const [baseSiteId, setBaseSiteId] = useState<number>(0);
  const [customBaseUrl, setCustomBaseUrl] = useState('');
  const [groupName, setGroupName] = useState('');
  const [apiKey, setApiKey] = useState('');
  const [selectedModels, setSelectedModels] = useState<string[]>([]);
  const [applySameFamilyStages, setApplySameFamilyStages] = useState(true);
  const [shareAcrossJdProjects, setShareAcrossJdProjects] = useState(true);

  const isJdProject =
    target?.projectKey === 'jd_graphic' || target?.projectKey === 'jd_video';
  const initializedTargetKeyRef = useRef<string | null>(null);
  const targetKey = target
    ? `${target.mode}:${target.projectKey}:${target.stageKey || ''}:${target.modelId || ''}:${target.site?.id ?? 'new'}`
    : null;

  useEffect(() => {
    if (!target || !targetKey) {
      initializedTargetKeyRef.current = null;
      return;
    }
    if (initializedTargetKeyRef.current === targetKey) {
      return;
    }
    initializedTargetKeyRef.current = targetKey;
    if (target.mode === 'edit' && target.site) {
      const s = target.site;
      const matchedGlobal = globalSites.find(
        (g) =>
          g.baseUrl.replace(/\/+$/, '').toLowerCase() ===
          s.baseUrl.replace(/\/+$/, '').toLowerCase(),
      );
      setBaseSiteId(matchedGlobal?.id || 0);
      setCustomBaseUrl(s.baseUrl);
      setGroupName(s.groupName || s.name);
      setApiKey('');
      const initialModels = [...(s.supportedModels || [])];
      if (
        target.modelId &&
        !initialModels.some(
          (m) => m.toLowerCase() === target.modelId?.toLowerCase(),
        )
      ) {
        initialModels.unshift(target.modelId);
      }
      setSelectedModels(initialModels);
      setApplySameFamilyStages(true);
      setShareAcrossJdProjects(
        (s.projectKeys || []).includes('jd_graphic') &&
          (s.projectKeys || []).includes('jd_video'),
      );
      return;
    }

    const routedGlobal = previewProjectModelRoute(
      globalSites,
      allModels,
      target.modelId,
      target.projectKey,
      '',
    );
    const defaultGlobal = routedGlobal?.site || globalSites[0];
    setBaseSiteId(defaultGlobal?.id || 0);
    setCustomBaseUrl(defaultGlobal?.baseUrl || 'https://ai.comfly.org');
    setGroupName(preset.groupName);
    setApiKey('');
    setSelectedModels(preset.models);
    setApplySameFamilyStages(true);
    setShareAcrossJdProjects(isJdProject);
  }, [target, targetKey, globalSites, allModels, preset, isJdProject]);

  const modelSelectOptions = useMemo(() => {
    const map = new Map<string, string>();
    for (const m of allModels) {
      if (m.enabled) {
        map.set(m.modelId, `${m.displayName} (${m.modelId})`);
      }
    }
    for (const m of selectedModels) {
      if (!map.has(m)) map.set(m, m);
    }
    return Array.from(map.entries()).map(([value, label]) => ({
      value,
      label,
    }));
  }, [allModels, selectedModels]);

  const selectedGlobalSite = globalSites.find((g) => g.id === baseSiteId);

  const handleSubmit = async () => {
    if (!target || saving) return;
    const trimmedGroup = groupName.trim();
    if (!trimmedGroup) {
      message.warning('请填写上游分组名称（如 GPT多视图组）');
      return;
    }
    const baseUrl = (selectedGlobalSite?.baseUrl || customBaseUrl).trim();
    if (!baseUrl) {
      message.warning('请选择所属上游平台或填写接口地址');
      return;
    }
    if (target.mode === 'create' && !apiKey.trim()) {
      message.warning('请粘贴该分组的 API 令牌');
      return;
    }
    if (selectedModels.length === 0) {
      message.warning('请至少选择一个该分组令牌支持的模型');
      return;
    }

    let projectKeys = [target.projectKey];
    if (target.mode === 'edit' && target.site?.projectKeys?.length) {
      projectKeys = Array.from(
        new Set([...target.site.projectKeys, target.projectKey]),
      );
    }
    if (isJdProject) {
      if (shareAcrossJdProjects) {
        projectKeys = Array.from(
          new Set([...projectKeys, 'jd_graphic', 'jd_video']),
        );
      } else {
        const otherJdKey =
          target.projectKey === 'jd_graphic' ? 'jd_video' : 'jd_graphic';
        projectKeys = projectKeys.filter((k) => k !== otherJdKey);
        if (!projectKeys.includes(target.projectKey)) {
          projectKeys.push(target.projectKey);
        }
      }
    }

    const platformPrefix = selectedGlobalSite?.name || '自定义渠道';
    const siteName =
      target.mode === 'edit' && target.site
        ? target.site.name
        : `${platformPrefix} · ${trimmedGroup}`;

    setSaving(true);
    try {
      const savedSite = await platformApi.saveAiSite({
        id: target.site?.id,
        name: siteName,
        baseUrl,
        apiKey: apiKey.trim() || undefined,
        protocolMode:
          target.site?.protocolMode ||
          selectedGlobalSite?.protocolMode ||
          'openai_relay',
        region: target.site?.region || selectedGlobalSite?.region || 'relay',
        scopeType: 'project',
        projectKeys,
        groupName: trimmedGroup,
        lockModels: true,
        allowAnyModel: false,
        priority: target.site?.priority || 120,
        enabled: true,
        supportedModels: selectedModels,
        modelMapping:
          target.site?.modelMapping || selectedGlobalSite?.modelMapping || {},
        source: target.site?.source || 'manual',
        remark: `${target.projectLabel}专享 · ${trimmedGroup}`,
      });
      await onSaved(savedSite, {
        applySameFamilyStages,
        targetStageKey: target.stageKey,
        family: preset.family,
      });
      message.success(
        target.mode === 'edit'
          ? '专属令牌已更新并绑定'
          : '专属令牌已创建并绑定',
      );
      onClose();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '保存令牌失败');
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      open={Boolean(target)}
      centered
      destroyOnHidden
      width={540}
      title={
        target?.mode === 'edit'
          ? `更换专属令牌 · ${target.site?.groupName || target.site?.name}`
          : `配置「${target?.projectLabel || ''}」专属分组令牌`
      }
      okText={target?.mode === 'edit' ? '保存更换' : '保存并立即绑定'}
      cancelText="取消"
      confirmLoading={saving}
      onOk={() => void handleSubmit()}
      onCancel={() => {
        if (!saving) onClose();
      }}
    >
      {target && (
        <Form layout="vertical" style={{ marginTop: 8 }}>
          <Form.Item label="所属上游平台（复用接口地址与协议映射）">
            <Select<number>
              value={baseSiteId}
              disabled={target.mode === 'edit'}
              onChange={(val) => {
                setBaseSiteId(val);
                const hit = globalSites.find((g) => g.id === val);
                if (hit) setCustomBaseUrl(hit.baseUrl);
              }}
              options={[
                ...globalSites.map((g) => ({
                  value: g.id,
                  label: `${g.name} (${g.baseUrl})`,
                })),
                ...(globalSites.length === 0 || baseSiteId === 0
                  ? [{ value: 0, label: '自定义接口地址 (OpenAI Relay)' }]
                  : []),
              ]}
            />
          </Form.Item>

          {baseSiteId === 0 && (
            <Form.Item label="接口地址 (Base URL)">
              <Input
                value={customBaseUrl}
                disabled={target.mode === 'edit'}
                onChange={(e) => setCustomBaseUrl(e.target.value)}
                placeholder="https://ai.comfly.org"
              />
            </Form.Item>
          )}

          <Form.Item label="上游置顶分组名称">
            <Input
              value={groupName}
              onChange={(e) => setGroupName(e.target.value)}
              placeholder="例如：GPT多视图组 / Gemini生图组 / GLM多模态组"
            />
          </Form.Item>

          <Form.Item
            label={
              target.mode === 'edit' && target.site?.apiKeyMasked
                ? `专属 API 令牌（留空保留 ${target.site.apiKeyMasked}）`
                : '专属 API 令牌（仅限该置顶分组专用）'
            }
          >
            <Input.Password
              autoComplete="new-password"
              value={apiKey}
              onChange={(e) => setApiKey(e.target.value)}
              placeholder={
                target.mode === 'edit'
                  ? '如需更换密钥请粘贴新 sk-...，不改可留空'
                  : '粘贴上方平台置顶了对应分组的 sk-... 令牌'
              }
            />
          </Form.Item>

          <Form.Item
            label="锁定适用模型白名单（仅允许调用所选模型，防止随机跳组）"
            style={{ marginBottom: 12 }}
          >
            <Select<string[]>
              mode="multiple"
              showSearch
              value={selectedModels}
              onChange={setSelectedModels}
              options={modelSelectOptions}
              placeholder="请选择该分组令牌专属服务的模型"
            />
          </Form.Item>

          <Space orientation="vertical" size={6}>
            {target.stageKey && (
              <Checkbox
                checked={applySameFamilyStages}
                onChange={(e) => setApplySameFamilyStages(e.target.checked)}
              >
                自动绑定到本项目使用同分组（{preset.family.toUpperCase()}
                ）模型的其他环节
              </Checkbox>
            )}
            {isJdProject && (
              <Checkbox
                checked={shareAcrossJdProjects}
                onChange={(e) => setShareAcrossJdProjects(e.target.checked)}
              >
                京东图文与京东视频共享此分组令牌（无需重复录入）
              </Checkbox>
            )}
          </Space>
        </Form>
      )}
    </Modal>
  );
};
