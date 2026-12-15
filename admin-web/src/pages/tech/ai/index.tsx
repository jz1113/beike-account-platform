import {
  AppstoreOutlined,
  CloudServerOutlined,
  DeleteOutlined,
  DollarOutlined,
  DownOutlined,
  EditOutlined,
  FileTextOutlined,
  KeyOutlined,
  PlusOutlined,
  RightOutlined,
  TableOutlined,
} from '@ant-design/icons';
import {
  ModalForm,
  PageContainer,
  ProCard,
  ProFormCheckbox,
  ProFormDigit,
  ProFormSelect,
  ProFormSwitch,
  ProFormText,
} from '@ant-design/pro-components';
import { canonicalManageHref } from '@shell/manageNavigation';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  history,
  Navigate,
  useAccess,
  useLocation,
  useSearchParams,
} from '@umijs/max';
import {
  App,
  Badge,
  Button,
  Descriptions,
  Empty,
  Flex,
  Form,
  Input,
  Modal,
  Popconfirm,
  Segmented,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { AI_VENDOR_OPTIONS, AiVendorLogo, resolveAiVendor } from '@/components';
import { ProjectAiConfigPanel } from '@/pages/datacenter/projects';
import { platformApi } from '@/services/manage/platform';
import type {
  AiModality,
  AiModelCatalogItem,
  AiProviderSite,
} from '@/services/manage/types';
import {
  ALL_ASPECT_RATIO_OPTIONS,
  ALL_IMAGE_RESOLUTION_OPTIONS,
  ALL_VIDEO_RESOLUTION_OPTIONS,
  getModelDefaultResolution,
  getModelDurationMeta,
  getModelSupportedRatios,
  getModelSupportedResolutions,
} from '@/utils/aiModelSpecs';
import { AiChannelTable } from './AiChannelTable';
import { AiCloudStoragePanel } from './AiCloudStoragePanel';
import { AiKeysPanel } from './AiKeysPanel';
import { AiPricingPanel } from './AiPricingPanel';
import { BillingLogsPanel } from './BillingLogsPanel';
import { isSelfHostedChannel } from './channelDirectory';
import { channelOrigin } from './channelOrigin';
import { AI_CHANNEL_PRESETS, type AiChannelPreset } from './channelPresets';

const PROTOCOL_OPTIONS = [
  { label: '标准适配协议 (自动匹配)', value: 'auto' },
  { label: '全模态聚合协议 (OpenAI Relay)', value: 'openai_relay' },
  {
    label: 'AutoDL 云卡统一绘图协议 (OpenAI /v1 4模型 + LoRA)',
    value: 'minimax_h3',
  },
  { label: 'Sand AI 视频协议 (中国站)', value: 'sandai_cn' },
  { label: '火山方舟协议 (Ark)', value: 'volc_ark' },
  { label: '阿里百炼协议 (DashScope)', value: 'dashscope' },
  { label: 'MiniMax 视频协议 (中国站)', value: 'minimax_cn' },
  { label: 'Anthropic Messages 兼容协议', value: 'anthropic' },
  { label: 'Gemini generateContent 兼容协议', value: 'gemini' },
  { label: '智谱清言协议 (BigModel v4)', value: 'zhipu' },
  { label: '快手可灵视频协议 (Kling)', value: 'kling' },
  { label: '生数 Vidu 视频协议 (ent/v2)', value: 'vidu' },
];

const MODALITY_META: Record<AiModality, { label: string; color: string }> = {
  multimodal: { label: '多模态对话', color: 'blue' },
  image: { label: '图像生成', color: 'purple' },
  video: { label: '视频生成', color: 'magenta' },
};

type SiteFormValues = {
  name: string;
  baseUrl: string;
  apiKey?: string;
  clearApiKey?: boolean;
  protocolMode: string;
  region: string;
  allowAnyModel: boolean;
  priority: number;
  enabled: boolean;
  supportedModelsText?: string;
  modelMappingJson?: string;
  modelPricesJson?: string;
  remark?: string;
};

type ModelFormValues = {
  modelId: string;
  displayName: string;
  modality: AiModality;
  vendor: string;
  resolutions: string[];
  defaultResolution?: string;
  aspectRatios: string[];
  minDuration?: number;
  maxDuration?: number;
  regionNote?: string;
  peEnabled: boolean;
  aliasesText?: string;
  preferredSiteIds?: number[];
  enabled: boolean;
  sortOrder: number;
};

type VendorGroup = {
  key: string;
  label: string;
  sortRank: number;
  models: AiModelCatalogItem[];
  readyCount: number;
  modalityCounts: Partial<Record<AiModality, number>>;
};

const MODEL_EXPANDED_VENDORS_STORAGE_KEY = 'beike_ai_models_expanded_vendors';

function readSavedExpandedVendors(): string[] {
  try {
    const raw = sessionStorage.getItem(MODEL_EXPANDED_VENDORS_STORAGE_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed)
      ? parsed.filter((item): item is string => typeof item === 'string')
      : [];
  } catch {
    return [];
  }
}

function writeSavedExpandedVendors(keys: string[]): void {
  try {
    sessionStorage.setItem(
      MODEL_EXPANDED_VENDORS_STORAGE_KEY,
      JSON.stringify(keys),
    );
  } catch {
    // 忽略隐私模式存储限制
  }
}

type ChannelView =
  | 'table'
  | 'models'
  | 'pricing'
  | 'storage'
  | 'billing'
  | 'keys';

const channelViews: {
  label: string;
  value: ChannelView;
  icon: React.ReactNode;
}[] = [
  { label: '渠道列表', value: 'table', icon: <TableOutlined aria-hidden /> },
  {
    label: '模型规格目录',
    value: 'models',
    icon: <AppstoreOutlined aria-hidden />,
  },
  {
    label: '算力积分定价',
    value: 'pricing',
    icon: <DollarOutlined aria-hidden />,
  },
  {
    label: '云端存储',
    value: 'storage',
    icon: <CloudServerOutlined aria-hidden />,
  },
  {
    label: '算力账单',
    value: 'billing',
    icon: <FileTextOutlined aria-hidden />,
  },
  { label: '算力卡密', value: 'keys', icon: <KeyOutlined aria-hidden /> },
];

export default function TechAiPage() {
  const { pathname, search, hash } = useLocation();
  const href = pathname + search + hash;
  const canonical = canonicalManageHref(href);
  if (href !== canonical) return <Navigate replace to={canonical} />;

  const requestedView = new URLSearchParams(search).get('view');
  const channelView =
    channelViews.find(({ value }) => value === requestedView)?.value ?? 'table';
  const selectView = (view: ChannelView) => {
    const next = new URLSearchParams(search);
    if (view === 'table') next.delete('view');
    else next.set('view', view);
    history.push({ pathname, search: next.toString(), hash });
  };

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      <ProCard variant="outlined" style={{ borderRadius: 12 }}>
        {pathname === '/ai/projects' ? (
          <ProjectAiConfigPanel embedded />
        ) : (
          <Flex vertical gap={16} style={{ minWidth: 0 }}>
            <div style={{ overflowX: 'auto' }}>
              <Segmented<ChannelView>
                aria-label="渠道与定价功能"
                style={{ minWidth: 'max-content' }}
                value={channelView}
                onChange={selectView}
                options={channelViews}
              />
            </div>
            {channelView === 'table' && (
              <AiCatalogSettings section="channels" />
            )}
            {channelView === 'models' && <AiCatalogSettings section="models" />}
            {channelView === 'pricing' && <AiPricingPanel />}
            {channelView === 'storage' && <AiCloudStoragePanel />}
            {channelView === 'billing' && <BillingLogsPanel />}
            {channelView === 'keys' && <AiKeysPanel />}
          </Flex>
        )}
      </ProCard>
    </PageContainer>
  );
}

function AiCatalogSettings({ section }: { section: 'channels' | 'models' }) {
  const { message } = App.useApp();
  const { token } = theme.useToken();
  const access = useAccess();
  const queryClient = useQueryClient();
  const [searchParams] = useSearchParams();

  // 模型目录筛选与厂商折叠状态（默认收起全部厂商，并记忆当前会话的手动展开状态）
  const [modalityFilter, setModalityFilter] = useState<'all' | AiModality>(
    () => {
      const m = searchParams.get('modality');
      return m === 'multimodal' || m === 'image' || m === 'video' ? m : 'all';
    },
  );
  const [vendorFilter, setVendorFilter] = useState<string>('all');
  const [modelKeyword, setModelKeyword] = useState<string>('');
  const [manualExpandedVendors, setManualExpandedVendors] = useState<string[]>(
    readSavedExpandedVendors,
  );
  const [filterCollapsedVendors, setFilterCollapsedVendors] = useState<
    string[]
  >([]);
  const isFilteringModels =
    vendorFilter !== 'all' || modelKeyword.trim() !== '';

  useEffect(() => {
    const m = searchParams.get('modality');
    if (m === 'multimodal' || m === 'image' || m === 'video' || m === 'all') {
      setModalityFilter(m);
    }
  }, [searchParams]);

  // 渠道连通探测状态
  const [probingSiteId, setProbingSiteId] = useState<number | null>(null);
  const [probingAll, setProbingAll] = useState(false);
  const [savingModelIds, setSavingModelIds] = useState<Set<number>>(
    () => new Set(),
  );
  const probeSeqRef = useRef(0);
  const mountedRef = useRef(true);
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);
  const [probeResult, setProbeResult] = useState<{
    siteName: string;
    status: string;
    message: string;
    discoveredModels: string[];
  } | null>(null);

  // 弹窗表单状态
  const [siteModalOpen, setSiteModalOpen] = useState(false);
  const [editingSite, setEditingSite] = useState<AiProviderSite | null>(null);
  const [presetDraft, setPresetDraft] = useState<AiChannelPreset | null>(null);
  const [modelModalOpen, setModelModalOpen] = useState(false);
  const [editingModel, setEditingModel] = useState<AiModelCatalogItem | null>(
    null,
  );
  const [defaultModelVendor, setDefaultModelVendor] =
    useState<string>('openai');

  const {
    data: sites = [],
    isLoading: sitesLoading,
    isSuccess: sitesKnown,
    isError: sitesError,
    refetch: refetchSites,
  } = useQuery({
    queryKey: ['tech-ai-sites'],
    queryFn: () => platformApi.listAiSites(),
    enabled:
      access.canViewTechCenter &&
      (section === 'channels' || section === 'models'),
  });

  const { data: models = [], isLoading: modelsLoading } = useQuery({
    queryKey: ['tech-ai-models'],
    queryFn: () => platformApi.listAiModels(),
    enabled: access.canViewTechCenter && section === 'models',
  });

  // 按当前模态过滤后的模型，用于生成厂商下拉选项及数量
  const modalityModels = useMemo(() => {
    if (modalityFilter === 'all') return models;
    return models.filter((item) => item.modality === modalityFilter);
  }, [models, modalityFilter]);

  const modalityVendorStats = useMemo(() => {
    const map = new Map<
      string,
      { key: string; label: string; sortRank: number; count: number }
    >();
    for (const item of modalityModels) {
      const v = resolveAiVendor(item.vendor, item.modelId);
      const prev = map.get(v.key);
      if (prev) {
        prev.count += 1;
      } else {
        map.set(v.key, {
          key: v.key,
          label: v.label,
          sortRank: v.sortRank,
          count: 1,
        });
      }
    }
    return Array.from(map.values()).sort((a, b) => a.sortRank - b.sortRank);
  }, [modalityModels]);

  const allVendorCount = useMemo(() => {
    const set = new Set<string>();
    for (const item of models) {
      set.add(resolveAiVendor(item.vendor, item.modelId).key);
    }
    return set.size;
  }, [models]);

  // 按模态、厂商与关键词过滤后组装为厂商下拉分组
  const vendorGroups = useMemo<VendorGroup[]>(() => {
    const kw = modelKeyword.trim().toLowerCase();
    const map = new Map<string, VendorGroup>();

    for (const item of modalityModels) {
      const v = resolveAiVendor(item.vendor, item.modelId);
      if (vendorFilter !== 'all' && v.key !== vendorFilter) {
        continue;
      }
      if (kw) {
        const hit =
          item.modelId.toLowerCase().includes(kw) ||
          item.displayName.toLowerCase().includes(kw) ||
          v.label.toLowerCase().includes(kw) ||
          (item.aliases || []).some((a) => a.toLowerCase().includes(kw));
        if (!hit) continue;
      }
      let group = map.get(v.key);
      if (!group) {
        group = {
          key: v.key,
          label: v.label,
          sortRank: v.sortRank,
          models: [],
          readyCount: 0,
          modalityCounts: {},
        };
        map.set(v.key, group);
      }
      group.models.push(item);
      if (item.routeReady) group.readyCount += 1;
      group.modalityCounts[item.modality] =
        (group.modalityCounts[item.modality] || 0) + 1;
    }

    const list = Array.from(map.values()).sort(
      (a, b) => a.sortRank - b.sortRank,
    );
    for (const group of list) {
      group.models.sort((a, b) =>
        a.sortOrder !== b.sortOrder ? a.sortOrder - b.sortOrder : a.id - b.id,
      );
    }
    return list;
  }, [modalityModels, vendorFilter, modelKeyword]);

  const effectiveExpandedVendors = useMemo(() => {
    if (isFilteringModels) {
      return vendorGroups
        .map((g) => g.key)
        .filter((key) => !filterCollapsedVendors.includes(key));
    }
    return manualExpandedVendors;
  }, [
    isFilteringModels,
    vendorGroups,
    filterCollapsedVendors,
    manualExpandedVendors,
  ]);

  const readyModelCount = useMemo(
    () => models.filter((m) => m.routeReady).length,
    [models],
  );
  const openCreateSiteModal = (preset?: AiChannelPreset) => {
    setEditingSite(null);
    setPresetDraft(preset ?? null);
    setSiteModalOpen(true);
  };

  const expandedVisibleCount = vendorGroups.filter((g) =>
    effectiveExpandedVendors.includes(g.key),
  ).length;
  const allExpanded =
    vendorGroups.length > 0 && expandedVisibleCount === vendorGroups.length;

  const toggleVendorExpanded = (vendorKey: string) => {
    if (isFilteringModels) {
      setFilterCollapsedVendors((prev) =>
        prev.includes(vendorKey)
          ? prev.filter((k) => k !== vendorKey)
          : [...prev, vendorKey],
      );
      return;
    }
    setManualExpandedVendors((prev) => {
      const next = prev.includes(vendorKey)
        ? prev.filter((k) => k !== vendorKey)
        : [...prev, vendorKey];
      writeSavedExpandedVendors(next);
      return next;
    });
  };

  const handleExpandAllVendors = () => {
    if (isFilteringModels) {
      setFilterCollapsedVendors([]);
      return;
    }
    const visibleKeys = vendorGroups.map((g) => g.key);
    setManualExpandedVendors((prev) => {
      const next = Array.from(new Set([...prev, ...visibleKeys]));
      writeSavedExpandedVendors(next);
      return next;
    });
  };

  const handleCollapseVisibleVendors = () => {
    if (isFilteringModels) {
      setFilterCollapsedVendors(vendorGroups.map((g) => g.key));
      return;
    }
    const visibleSet = new Set(vendorGroups.map((g) => g.key));
    setManualExpandedVendors((prev) => {
      const next = prev.filter((key) => !visibleSet.has(key));
      writeSavedExpandedVendors(next);
      return next;
    });
  };

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['tech-ai-sites'] }),
      queryClient.invalidateQueries({ queryKey: ['tech-ai-models'] }),
    ]);
  };

  const openCreateModelModal = (vendorKey?: string) => {
    const presetVendor =
      vendorKey || (vendorFilter !== 'all' ? vendorFilter : 'openai');
    setDefaultModelVendor(presetVendor === 'other' ? 'openai' : presetVendor);
    setEditingModel(null);
    setModelModalOpen(true);
  };

  const handleProbeSite = async (record: AiProviderSite) => {
    const seq = ++probeSeqRef.current;
    setProbingSiteId(record.id);
    try {
      const res = await platformApi.probeAiSite(record.id);
      if (!mountedRef.current || seq !== probeSeqRef.current) return;
      setProbeResult({
        siteName: record.name,
        status: res.status,
        message: res.message,
        discoveredModels: res.discoveredModels || [],
      });
      await refreshAll();
    } catch (err) {
      if (!mountedRef.current || seq !== probeSeqRef.current) return;
      message.error(err instanceof Error ? err.message : '探测失败');
    } finally {
      if (mountedRef.current && seq === probeSeqRef.current) {
        setProbingSiteId(null);
      }
    }
  };

  const handleProbeAll = async (opts?: { silent?: boolean }) => {
    const targets = sites.filter(
      (s) =>
        s.scopeType !== 'project' &&
        s.enabled &&
        (s.hasApiKey || isSelfHostedChannel(s.baseUrl, s.protocolMode)),
    );
    if (targets.length === 0) {
      if (!opts?.silent) {
        message.info('暂无已启用且配置密钥或免密自建的渠道可供探测');
      }
      return { okCount: 0, errCount: 0 };
    }
    setProbingAll(true);
    try {
      const results = await Promise.allSettled(
        targets.map((s) => platformApi.probeAiSite(s.id)),
      );
      let okCount = 0;
      let errCount = 0;
      for (const r of results) {
        if (r.status === 'fulfilled' && r.value.status === 'ok') {
          okCount++;
        } else {
          errCount++;
        }
      }
      await refreshAll();
      if (!opts?.silent) {
        if (errCount === 0) {
          message.success(`全部 ${okCount} 个渠道连通正常`);
        } else {
          message.warning(`探测完成：正常 ${okCount} 个，异常 ${errCount} 个`);
        }
      }
      return { okCount, errCount };
    } finally {
      setProbingAll(false);
    }
  };

  const runModelInlineUpdate = async (
    modelId: number,
    task: () => Promise<void>,
    fallbackErr: string,
  ) => {
    if (savingModelIds.has(modelId)) return;
    setSavingModelIds((prev) => {
      const next = new Set(prev);
      next.add(modelId);
      return next;
    });
    try {
      await task();
    } catch (err) {
      message.error(err instanceof Error ? err.message : fallbackErr);
    } finally {
      setSavingModelIds((prev) => {
        const next = new Set(prev);
        next.delete(modelId);
        return next;
      });
    }
  };

  const renderModelSpecTags = (record: AiModelCatalogItem) => {
    const resolutions = getModelSupportedResolutions(record);
    const ratios = getModelSupportedRatios(record);
    const dur = getModelDurationMeta(record);

    if (record.modality === 'video') {
      const isOnly1080p =
        resolutions.length === 1 && resolutions[0] === '1080P';
      return (
        <Space size={4} wrap>
          {isOnly1080p ? (
            <Tag color="magenta" style={{ margin: 0 }}>
              仅支持 1080P
            </Tag>
          ) : (
            <Tag color="blue" style={{ margin: 0 }}>
              {resolutions.join(' / ')}
            </Tag>
          )}
          {ratios.length > 0 && (
            <Tag style={{ margin: 0 }}>{ratios.length} 种画幅</Tag>
          )}
          <Tag style={{ margin: 0 }}>
            {dur.min}–{dur.max} 秒
          </Tag>
          {record.regionNote && (
            <Tag color="geekblue" style={{ margin: 0 }}>
              {record.regionNote}
            </Tag>
          )}
          <Tag
            color={record.peEnabled ? 'green' : 'default'}
            style={{ margin: 0 }}
          >
            {record.peEnabled ? 'PE 开启' : 'PE 关闭'}
          </Tag>
        </Space>
      );
    }

    if (record.modality === 'image') {
      return (
        <Space size={4} wrap>
          {resolutions.length > 0 && (
            <Tag color="purple" style={{ margin: 0 }}>
              {resolutions.join(' / ')}
            </Tag>
          )}
          {ratios.length > 0 && (
            <Tag style={{ margin: 0 }}>{ratios.length} 种画幅</Tag>
          )}
          <Tag style={{ margin: 0 }}>支持参考图编辑</Tag>
          {record.peEnabled && (
            <Tag color="green" style={{ margin: 0 }}>
              提示词增强
            </Tag>
          )}
        </Space>
      );
    }

    return (
      <Space size={4} wrap>
        <Tag color="cyan" style={{ margin: 0 }}>
          图文理解 · 工具调用
        </Tag>
        {record.peEnabled && (
          <Tag color="green" style={{ margin: 0 }}>
            系统指令增强
          </Tag>
        )}
      </Space>
    );
  };

  // 按厂商归组后的模型子表列（统一字号层级 + 清晰展示多档分辨率规格）
  const vendorModelColumns: ColumnsType<AiModelCatalogItem> = [
    {
      title: '模型 ID / 展示名称',
      dataIndex: 'modelId',
      width: 270,
      render: (_, record) => (
        <Space size={10} align="center">
          <AiVendorLogo
            vendor={record.vendor}
            modelId={record.modelId}
            size={26}
            useModelLogo
          />
          <Space orientation="vertical" size={1}>
            <Space size={6}>
              <Typography.Text
                strong
                copyable={{ text: record.modelId }}
                style={{ fontSize: 13.5 }}
              >
                {record.modelId}
              </Typography.Text>
              {(record.aliases || []).length > 0 && (
                <Tooltip title={`可用别名：${record.aliases.join(', ')}`}>
                  <Tag style={{ margin: 0, fontSize: 11 }}>
                    {record.aliases.length} 别名
                  </Tag>
                </Tooltip>
              )}
            </Space>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              {record.displayName}
            </Typography.Text>
          </Space>
        </Space>
      ),
    },
    {
      title: '模态类型',
      dataIndex: 'modality',
      width: 112,
      render: (_, record) => {
        const meta = MODALITY_META[record.modality] || {
          label: record.modality,
          color: 'default',
        };
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: '支持分辨率与规格（项目可按需配置）',
      dataIndex: 'fixedResolution',
      width: 310,
      render: (_, record) => renderModelSpecTags(record),
    },
    {
      title: '优先调度渠道',
      dataIndex: 'matchedSiteName',
      width: 230,
      render: (_, record) => {
        const available =
          record.availableSites && record.availableSites.length > 0
            ? record.availableSites
            : sites
                .filter(
                  (s) =>
                    s.enabled &&
                    (s.hasApiKey ||
                      isSelfHostedChannel(s.baseUrl, s.protocolMode)),
                )
                .map((s) => ({
                  id: s.id,
                  name: s.name,
                  priority: s.priority,
                  healthy: s.lastCheckStatus !== 'error',
                }));
        if (!record.routeReady && available.length === 0) {
          return (
            <Badge
              status="warning"
              text={
                <Typography.Text type="secondary" style={{ fontSize: 12.5 }}>
                  待配置可用渠道
                </Typography.Text>
              }
            />
          );
        }
        const siteMap = new Map(available.map((s) => [s.id, s]));
        const prefIds = (record.preferredSiteIds || []).filter((id) =>
          siteMap.has(id),
        );
        const activePrefId =
          prefIds[0] ??
          (record.preferredSiteId && siteMap.has(record.preferredSiteId)
            ? record.preferredSiteId
            : 0);
        const chainNames = prefIds.map(
          (id, idx) => `${idx + 1}. ${siteMap.get(id)?.name || id}`,
        );
        const tooltipTitle =
          chainNames.length > 1
            ? `调度顺位：${chainNames.join(' → ')} → 其余按权重兜底`
            : activePrefId
              ? `优先调用：${siteMap.get(activePrefId)?.name}（故障自动顺延其余可用渠道）`
              : `自动按渠道权重调度，当前首推：${record.matchedSiteName || '—'}`;
        return (
          <Tooltip title={tooltipTitle}>
            <Select<number>
              size="small"
              aria-label={`选择 ${record.displayName} 优先渠道`}
              style={{ width: '100%' }}
              value={activePrefId}
              loading={savingModelIds.has(record.id)}
              disabled={savingModelIds.has(record.id)}
              options={[
                {
                  value: 0,
                  label: `自动调度（当前：${record.matchedSiteName || '按权重'}）`,
                },
                ...available.map((s) => ({
                  value: s.id,
                  label: `${s.healthy ? '● ' : '⚠ '}${s.name}（权重 ${s.priority}）`,
                })),
              ]}
              onChange={(val) => {
                void runModelInlineUpdate(
                  record.id,
                  async () => {
                    const nextPrefs =
                      val > 0
                        ? [
                            val,
                            ...(record.preferredSiteIds || []).filter(
                              (id) => id !== val,
                            ),
                          ]
                        : [];
                    await platformApi.saveAiModel({
                      ...record,
                      preferredSiteId: val || 0,
                      preferredSiteIds: nextPrefs,
                    });
                    message.success(
                      val > 0
                        ? `已将「${record.displayName}」设为优先调用 ${siteMap.get(val)?.name || '指定渠道'}`
                        : `已恢复「${record.displayName}」按权重自动调度`,
                    );
                    await refreshAll();
                  },
                  '更新优先调度渠道失败',
                );
              }}
            />
          </Tooltip>
        );
      },
    },
    {
      title: '启用',
      dataIndex: 'enabled',
      width: 72,
      align: 'center',
      render: (_, record) => (
        <Switch
          size="small"
          checked={record.enabled}
          loading={savingModelIds.has(record.id)}
          disabled={savingModelIds.has(record.id)}
          onChange={(checked) => {
            void runModelInlineUpdate(
              record.id,
              async () => {
                await platformApi.saveAiModel({ ...record, enabled: checked });
                message.success(
                  `${record.modelId} 已${checked ? '启用' : '停用'}`,
                );
                await refreshAll();
              },
              '更新模型启用状态失败',
            );
          }}
        />
      ),
    },
    {
      title: '操作',
      key: 'actions',
      width: 112,
      fixed: 'right',
      render: (_, record) => (
        <Space size={4}>
          <Button
            size="small"
            icon={<EditOutlined />}
            onClick={() => {
              setEditingModel(record);
              setModelModalOpen(true);
            }}
          >
            编辑
          </Button>
          <Popconfirm
            title={`确认移除模型「${record.modelId}」？`}
            onConfirm={async () => {
              await platformApi.deleteAiModel(record.id);
              message.success('模型已移除');
              await refreshAll();
            }}
          >
            <Button size="small" danger icon={<DeleteOutlined />} />
          </Popconfirm>
        </Space>
      ),
    },
  ];

  return (
    <>
      {section === 'channels' && (
        <AiChannelTable
          sites={sites}
          sitesKnown={sitesKnown}
          sitesLoading={sitesLoading}
          sitesError={sitesError}
          refetchSites={() => void refetchSites()}
          probingSiteId={probingSiteId}
          probingAll={probingAll}
          onProbeSite={handleProbeSite}
          onProbeAll={handleProbeAll}
          onRelayProbeResult={setProbeResult}
          onEdit={(site) => {
            setPresetDraft(null);
            setEditingSite(site);
            setSiteModalOpen(true);
          }}
          onCreate={openCreateSiteModal}
          onToggle={async (record, enabled) => {
            await platformApi.saveAiSite({
              id: record.id,
              name: record.name,
              baseUrl: record.baseUrl,
              protocolMode: record.protocolMode,
              region: record.region,
              scopeType: record.scopeType || 'global',
              projectKeys: record.projectKeys || [],
              groupName: record.groupName || '',
              lockModels: Boolean(record.lockModels),
              allowAnyModel: record.allowAnyModel,
              priority: record.priority,
              enabled,
              supportedModels: record.supportedModels,
              modelMapping: record.modelMapping,
              source: record.source,
              remark: record.remark,
            });
            await refreshAll();
          }}
          onRemove={async (record) => {
            await platformApi.deleteAiSite(record.id);
            await refreshAll();
          }}
        />
      )}

      {section === 'models' && (
        <Space orientation="vertical" size={12} style={{ width: '100%' }}>
          {/* 全下拉化筛选栏 + 搜索 + 状态概览 + 快捷操作 */}
          <Flex justify="space-between" align="center" wrap gap={10}>
            <Space wrap size={10}>
              <Select
                value={vendorFilter}
                style={{ width: 215 }}
                popupMatchSelectWidth={240}
                onChange={(val) => {
                  setVendorFilter(val);
                  setFilterCollapsedVendors([]);
                }}
                options={[
                  {
                    value: 'all',
                    label: `全部模型厂商（${modalityVendorStats.length} 家）`,
                  },
                  ...modalityVendorStats.map((v) => ({
                    value: v.key,
                    label: (
                      <Space size={8}>
                        <AiVendorLogo vendor={v.key} size={18} />
                        <span>{v.label}</span>
                        <Typography.Text
                          type="secondary"
                          style={{ fontSize: 12 }}
                        >
                          ({v.count})
                        </Typography.Text>
                      </Space>
                    ),
                  })),
                ]}
              />
              <Select<'all' | AiModality>
                value={modalityFilter}
                style={{ width: 155 }}
                onChange={(next) => {
                  setModalityFilter(next);
                  if (
                    next !== 'all' &&
                    vendorFilter !== 'all' &&
                    !models.some(
                      (m) =>
                        m.modality === next &&
                        resolveAiVendor(m.vendor, m.modelId).key ===
                          vendorFilter,
                    )
                  ) {
                    setVendorFilter('all');
                    setFilterCollapsedVendors([]);
                  }
                }}
                options={[
                  { label: '全部模态', value: 'all' },
                  { label: '多模态对话', value: 'multimodal' },
                  { label: '图像生成', value: 'image' },
                  { label: '视频生成', value: 'video' },
                ]}
              />
              <Input.Search
                allowClear
                placeholder="搜索模型 ID / 名称 / 别名"
                value={modelKeyword}
                onChange={(e) => {
                  setModelKeyword(e.target.value);
                  setFilterCollapsedVendors([]);
                }}
                style={{ width: 230 }}
              />
              <Tag color="processing" style={{ margin: 0 }}>
                {allVendorCount} 家厂商 · 已就绪 {readyModelCount}/
                {models.length}
              </Tag>
            </Space>
            <Space wrap size={8}>
              {vendorGroups.length > 0 && expandedVisibleCount > 0 && (
                <Button
                  size="small"
                  icon={<DownOutlined />}
                  onClick={handleCollapseVisibleVendors}
                >
                  {allExpanded
                    ? '收起全部厂商'
                    : `收起已展开 (${expandedVisibleCount})`}
                </Button>
              )}
              {vendorGroups.length > 0 && !allExpanded && (
                <Button
                  size="small"
                  icon={<RightOutlined />}
                  onClick={handleExpandAllVendors}
                >
                  展开全部厂商
                </Button>
              )}
              <Button
                icon={<FileTextOutlined />}
                onClick={() => history.push('/admin/logs?category=api_ai')}
              >
                调用日志
              </Button>
              <Button
                type="primary"
                icon={<PlusOutlined />}
                onClick={() => openCreateModelModal()}
              >
                注册模型
              </Button>
            </Space>
          </Flex>

          {/* 按模型厂商区分的下拉折叠卡片列表 */}
          {vendorGroups.length === 0 ? (
            <ProCard variant="outlined" style={{ borderRadius: 10 }}>
              <Empty
                description={
                  modelsLoading
                    ? '正在加载模型目录…'
                    : '当前筛选条件下暂无匹配模型'
                }
              />
            </ProCard>
          ) : (
            <Space orientation="vertical" size={10} style={{ width: '100%' }}>
              {vendorGroups.map((group) => {
                const isExpanded = effectiveExpandedVendors.includes(group.key);
                const modalityKeys = (
                  ['multimodal', 'image', 'video'] as AiModality[]
                ).filter((m) => (group.modalityCounts[m] || 0) > 0);
                return (
                  <div
                    key={group.key}
                    style={{
                      border: `1px solid ${token.colorBorderSecondary}`,
                      borderRadius: 10,
                      overflow: 'hidden',
                      background: token.colorBgContainer,
                    }}
                  >
                    <Flex
                      justify="space-between"
                      align="center"
                      style={{
                        padding: '10px 14px',
                        background: isExpanded
                          ? token.colorFillQuaternary
                          : token.colorBgContainer,
                        borderBottom: isExpanded
                          ? `1px solid ${token.colorBorderSecondary}`
                          : 'none',
                      }}
                    >
                      <button
                        type="button"
                        onClick={() => toggleVendorExpanded(group.key)}
                        aria-expanded={isExpanded}
                        style={{
                          flex: 1,
                          display: 'flex',
                          alignItems: 'center',
                          gap: 10,
                          background: 'transparent',
                          border: 'none',
                          padding: 0,
                          margin: 0,
                          cursor: 'pointer',
                          textAlign: 'left',
                          minWidth: 0,
                        }}
                      >
                        <span
                          style={{
                            color: 'var(--ant-color-text-secondary)',
                            fontSize: 12,
                            width: 14,
                            display: 'inline-flex',
                            justifyContent: 'center',
                          }}
                        >
                          {isExpanded ? <DownOutlined /> : <RightOutlined />}
                        </span>
                        <AiVendorLogo vendor={group.key} size={28} />
                        <Typography.Text strong style={{ fontSize: 14 }}>
                          {group.label}
                        </Typography.Text>
                        <Tag color="blue" style={{ margin: 0 }}>
                          {group.models.length} 个模型
                        </Tag>
                        <Space size={4} wrap>
                          {modalityKeys.map((mod) => (
                            <Tag
                              key={mod}
                              color={MODALITY_META[mod].color}
                              style={{ margin: 0, fontSize: 11.5 }}
                            >
                              {MODALITY_META[mod].label}{' '}
                              {group.modalityCounts[mod]}
                            </Tag>
                          ))}
                        </Space>
                      </button>
                      <Space size={8} style={{ flexShrink: 0 }}>
                        <Tag
                          color={
                            group.readyCount === group.models.length
                              ? 'success'
                              : 'warning'
                          }
                          style={{ margin: 0 }}
                        >
                          路由就绪 {group.readyCount}/{group.models.length}
                        </Tag>
                        <Button
                          type="link"
                          size="small"
                          icon={<PlusOutlined />}
                          style={{ paddingInline: 4 }}
                          onClick={() => openCreateModelModal(group.key)}
                        >
                          添加模型
                        </Button>
                      </Space>
                    </Flex>

                    {isExpanded && (
                      <Table
                        rowKey="id"
                        size="small"
                        loading={modelsLoading}
                        columns={vendorModelColumns}
                        dataSource={group.models}
                        scroll={{ x: 960 }}
                        pagination={false}
                      />
                    )}
                  </div>
                );
              })}
            </Space>
          )}
        </Space>
      )}

      {/* 新增 / 编辑 AI 渠道站点弹窗（条件挂载以隔离 Form 实例，防止切换渠道时串数据） */}
      {siteModalOpen && (
        <SiteEditorModal
          key={
            editingSite
              ? `site-${editingSite.id}`
              : `site-new-${presetDraft?.key || 'blank'}`
          }
          editingSite={editingSite}
          presetDraft={presetDraft}
          onClose={() => {
            setSiteModalOpen(false);
            setEditingSite(null);
            setPresetDraft(null);
          }}
          onSaved={refreshAll}
        />
      )}

      {/* 新增 / 编辑模型目录弹窗（条件挂载以隔离 Form 实例，防止切换模型时串数据） */}
      {modelModalOpen && (
        <ModelEditorModal
          key={
            editingModel
              ? `model-${editingModel.id}`
              : `model-new-${defaultModelVendor}`
          }
          editingModel={editingModel}
          defaultModelVendor={defaultModelVendor}
          sites={sites}
          onClose={() => {
            setModelModalOpen(false);
            setEditingModel(null);
          }}
          onSaved={refreshAll}
        />
      )}

      {/* 探测结果弹窗 */}
      <Modal
        centered
        open={Boolean(probeResult)}
        title={`站点探测结果：${probeResult?.siteName || ''}`}
        onCancel={() => setProbeResult(null)}
        onOk={() => setProbeResult(null)}
        destroyOnHidden
        width={640}
      >
        {probeResult && (
          <Descriptions column={1} bordered size="small">
            <Descriptions.Item label="探测状态">
              <Tag
                color={
                  probeResult.status === 'ok'
                    ? 'success'
                    : probeResult.status === 'warn'
                      ? 'warning'
                      : 'error'
                }
              >
                {probeResult.status === 'ok'
                  ? '连通正常'
                  : probeResult.status === 'warn'
                    ? '连通告警'
                    : '探测失败'}
              </Tag>
            </Descriptions.Item>
            <Descriptions.Item label="诊断信息">
              {probeResult.message}
            </Descriptions.Item>
            <Descriptions.Item
              label={`发现模型 (${probeResult.discoveredModels.length})`}
            >
              {probeResult.discoveredModels.length > 0 ? (
                <div style={{ maxHeight: 240, overflowY: 'auto' }}>
                  <Space size={[4, 6]} wrap>
                    {probeResult.discoveredModels.map((m) => (
                      <Tag key={m} color="blue">
                        {m}
                      </Tag>
                    ))}
                  </Space>
                </div>
              ) : (
                <Typography.Text type="secondary">
                  该站点未返回 /models
                  列表（中国站直连或专用端点仍可直接按型号调用）
                </Typography.Text>
              )}
            </Descriptions.Item>
          </Descriptions>
        )}
      </Modal>
    </>
  );
}

function SiteEditorModal({
  editingSite,
  presetDraft,
  onClose,
  onSaved,
}: {
  editingSite: AiProviderSite | null;
  presetDraft: AiChannelPreset | null;
  onClose: () => void;
  onSaved: () => Promise<void>;
}) {
  const { message } = App.useApp();
  const [siteForm] = Form.useForm<SiteFormValues>();
  const siteAddress = Form.useWatch('baseUrl', siteForm);
  const siteProtocolMode = Form.useWatch('protocolMode', siteForm);
  const clearApiKey = Boolean(Form.useWatch('clearApiKey', siteForm));
  const currentSiteOrigin = channelOrigin(
    siteAddress ?? editingSite?.baseUrl ?? presetDraft?.baseUrl ?? '',
  );
  const isSelfHostH3 = isSelfHostedChannel(
    siteAddress ?? editingSite?.baseUrl ?? presetDraft?.baseUrl ?? '',
    siteProtocolMode ??
      editingSite?.protocolMode ??
      presetDraft?.protocolMode ??
      '',
  );
  const requiresNewKey =
    !isSelfHostH3 &&
    !clearApiKey &&
    Boolean(
      editingSite?.hasApiKey &&
        currentSiteOrigin !== channelOrigin(editingSite.baseUrl),
    );

  const applyPresetToSiteForm = (preset: AiChannelPreset) => {
    if (channelOrigin(preset.baseUrl) !== currentSiteOrigin) {
      siteForm.setFieldValue('apiKey', '');
    }
    siteForm.setFieldsValue({
      name: preset.name,
      baseUrl: preset.baseUrl,
      protocolMode: preset.protocolMode,
      region: preset.region,
      allowAnyModel: preset.allowAnyModel,
      priority: preset.priority,
      enabled: true,
      supportedModelsText: preset.supportedModels.join(', '),
      remark: preset.remark,
    });
  };

  return (
    <ModalForm<SiteFormValues>
      form={siteForm}
      preserve={false}
      title={
        editingSite
          ? `编辑渠道：${editingSite.name}`
          : presetDraft
            ? `接入预设服务商：${presetDraft.name}`
            : '新增 AI 渠道'
      }
      open
      onOpenChange={(open) => {
        if (!open) {
          onClose();
        }
      }}
      modalProps={{ centered: true, destroyOnHidden: true }}
      width={700}
      initialValues={
        editingSite
          ? {
              name: editingSite.name,
              baseUrl: editingSite.baseUrl,
              apiKey: '',
              clearApiKey: false,
              protocolMode: editingSite.protocolMode || 'auto',
              region: editingSite.region || 'cn',
              allowAnyModel: editingSite.allowAnyModel,
              priority: editingSite.priority || 100,
              enabled: editingSite.enabled,
              supportedModelsText: (editingSite.supportedModels || []).join(
                ', ',
              ),
              modelMappingJson:
                editingSite.modelMapping &&
                Object.keys(editingSite.modelMapping).length > 0
                  ? JSON.stringify(editingSite.modelMapping, null, 2)
                  : '',
              modelPricesJson:
                editingSite.modelPrices &&
                Object.keys(editingSite.modelPrices).length > 0
                  ? JSON.stringify(editingSite.modelPrices, null, 2)
                  : '',
              remark: editingSite.remark,
            }
          : presetDraft
            ? {
                name: presetDraft.name,
                baseUrl: presetDraft.baseUrl,
                apiKey: '',
                protocolMode: presetDraft.protocolMode,
                region: presetDraft.region,
                allowAnyModel: presetDraft.allowAnyModel,
                priority: presetDraft.priority,
                enabled: true,
                supportedModelsText: presetDraft.supportedModels.join(', '),
                remark: presetDraft.remark,
              }
            : {
                protocolMode: 'auto',
                region: 'cn',
                allowAnyModel: true,
                priority: 100,
                enabled: true,
              }
      }
      onFinish={async (values) => {
        let parsedMapping: Record<string, string> = {};
        if (values.modelMappingJson?.trim()) {
          try {
            const parsed: unknown = JSON.parse(values.modelMappingJson.trim());
            if (
              !parsed ||
              typeof parsed !== 'object' ||
              Array.isArray(parsed)
            ) {
              message.error(
                '模型别名映射必须是 JSON 对象（如 {"别名": "目标模型"}）',
              );
              return false;
            }
            const normalized: Record<string, string> = {};
            for (const [k, v] of Object.entries(parsed)) {
              if (typeof v !== 'string' || !k.trim() || !v.trim()) {
                message.error('模型别名映射的键和值必须均为非空字符串');
                return false;
              }
              normalized[k.trim()] = v.trim();
            }
            parsedMapping = normalized;
          } catch {
            message.error('模型别名映射 JSON 格式无效');
            return false;
          }
        }
        let parsedPrices: Record<string, number> = {};
        if (values.modelPricesJson?.trim()) {
          try {
            const parsed: unknown = JSON.parse(values.modelPricesJson.trim());
            if (
              !parsed ||
              typeof parsed !== 'object' ||
              Array.isArray(parsed)
            ) {
              message.error(
                '模型单价配置必须是 JSON 对象（如 {"seedream-v5.5": 0.22, "gpt-image-2": 0.38}）',
              );
              return false;
            }
            const normalized: Record<string, number> = {};
            for (const [k, v] of Object.entries(parsed)) {
              const num = Number(v);
              if (!k.trim() || !Number.isFinite(num) || num <= 0) {
                message.error('模型单价必须为大于 0 的数字（单位：元/次）');
                return false;
              }
              normalized[k.trim()] = num;
            }
            parsedPrices = normalized;
          } catch {
            message.error('模型单价配置 JSON 格式无效');
            return false;
          }
        }
        const supportedModels = (values.supportedModelsText || '')
          .split(/[,，\n\s]+/)
          .map((s) => s.trim())
          .filter(Boolean);

        await platformApi.saveAiSite({
          id: editingSite?.id,
          name: values.name.trim(),
          baseUrl: values.baseUrl.trim(),
          apiKey: values.clearApiKey
            ? undefined
            : values.apiKey?.trim() || undefined,
          clearApiKey: Boolean(values.clearApiKey),
          protocolMode: values.protocolMode,
          region: values.region,
          scopeType: editingSite?.scopeType || 'global',
          projectKeys: editingSite?.projectKeys || [],
          groupName: editingSite?.groupName || '',
          lockModels: Boolean(editingSite?.lockModels),
          allowAnyModel: values.allowAnyModel,
          priority: Number(values.priority || 100),
          enabled: values.clearApiKey && !isSelfHostH3 ? false : values.enabled,
          supportedModels,
          modelMapping: parsedMapping,
          modelPrices: parsedPrices,
          source: editingSite?.source || 'manual',
          remark: values.remark || '',
        });
        message.success('渠道已保存');
        await onSaved();
        return true;
      }}
    >
      {!editingSite && (
        <div style={{ marginBottom: 14 }}>
          <Typography.Text
            type="secondary"
            style={{ fontSize: 12.5, display: 'block', marginBottom: 8 }}
          >
            选择供应商可填入接口地址和协议。
          </Typography.Text>
          <Space size={[6, 6]} wrap>
            {AI_CHANNEL_PRESETS.map((preset) => (
              <Button
                key={preset.key}
                size="small"
                onClick={() => applyPresetToSiteForm(preset)}
              >
                {preset.name}
              </Button>
            ))}
          </Space>
        </div>
      )}
      <ProFormText
        name="name"
        label="渠道名称"
        placeholder="如：Comfly 主站 / Sand AI 中国站"
        rules={[{ required: true, message: '请输入渠道名称' }]}
      />
      <ProFormText
        fieldProps={{
          onChange: (event) => {
            if (channelOrigin(event.target.value) !== currentSiteOrigin) {
              siteForm.setFieldValue('apiKey', '');
            }
          },
        }}
        name="baseUrl"
        label="接口地址 (Base URL)"
        placeholder="如：https://ai.comfly.org 或 https://api.sandai.cn"
        rules={[{ required: true, message: '请输入接口地址' }]}
      />
      <ProFormText.Password
        name="apiKey"
        fieldProps={{ autoComplete: 'new-password', disabled: clearApiKey }}
        rules={[
          {
            required: requiresNewKey,
            whitespace: true,
            message: '更换接口地址后请填写新来源的密钥',
          },
        ]}
        extra="填入新密钥保存后，原密钥将从数据库与加密凭据库彻底销毁，防止旧密钥残留被盗刷。"
        label={
          isSelfHostH3
            ? 'API 密钥（填云端 api_keys.env 的 Bearer Key；若服务端开启免鉴权可留空）'
            : editingSite?.hasApiKey && !requiresNewKey
              ? `API 密钥（留空保留现有密钥 ${editingSite.apiKeyMasked}）`
              : 'API 密钥'
        }
        placeholder={
          clearApiKey
            ? '已勾选清除现有密钥，保存后将彻底销毁旧密钥'
            : isSelfHostH3
              ? '填写云端 api_keys.env 中的 sk-autodl-...（开启 CLOUD_ALLOW_NO_AUTH=1 时可留空）'
              : editingSite?.hasApiKey && !requiresNewKey
                ? '留空则保留现有密钥，如需更换站点密钥请直接粘贴'
                : 'sk-... 或站点鉴权密钥'
        }
      />
      {editingSite?.hasApiKey && !requiresNewKey && (
        <ProFormCheckbox
          name="clearApiKey"
          fieldProps={{
            onChange: (event) => {
              if (event.target.checked) {
                siteForm.setFieldValue('apiKey', '');
                if (!isSelfHostH3) {
                  siteForm.setFieldValue('enabled', false);
                }
              }
            },
          }}
        >
          保存时清除现有密钥（防盗刷吊销）
        </ProFormCheckbox>
      )}
      <Space size={16} style={{ display: 'flex' }}>
        <ProFormSelect
          name="protocolMode"
          label="协议适配"
          options={PROTOCOL_OPTIONS}
          width="sm"
          rules={[{ required: true }]}
        />
        <ProFormSelect
          name="region"
          label="节点区域"
          options={[
            { label: '中国节点 (cn)', value: 'cn' },
            { label: '国际节点 (global)', value: 'global' },
          ]}
          width="xs"
        />
        <ProFormDigit
          name="priority"
          label="调度权重（越大越优先）"
          min={1}
          max={9999}
          width="xs"
        />
      </Space>
      <Space size={24}>
        <ProFormSwitch
          name="allowAnyModel"
          label="支持全量模型通配（新增模型免单独加白）"
        />
        <ProFormSwitch name="enabled" label="启用此渠道" />
      </Space>
      <ProFormText
        name="supportedModelsText"
        label="指定白名单模型（可选，英文逗号分隔）"
        placeholder="留空且开启「支持全量模型」时，任意模型名均可直接路由"
      />
      <ProFormText
        name="modelMappingJson"
        label="模型别名映射 JSON（可选）"
        placeholder='例如：{"wan3": "wan3.0-video", "seedance-2.5": "doubao-seedance-2.5"}'
      />
      <ProFormText
        name="modelPricesJson"
        label="模型真实单价配置 JSON（元/次，按单价智能路由优先读取）"
        placeholder='例如：{"seedream-v5.5": 0.22, "gpt-image-2": 0.38, "gemini-nano-banana-3-4k": 0.42}'
      />
      <ProFormText
        name="remark"
        label="备注"
        placeholder="可选说明，如速率限制、计费说明或官方节点提示"
      />
    </ModalForm>
  );
}

function ModelEditorModal({
  editingModel,
  defaultModelVendor,
  sites,
  onClose,
  onSaved,
}: {
  editingModel: AiModelCatalogItem | null;
  defaultModelVendor: string;
  sites: AiProviderSite[];
  onClose: () => void;
  onSaved: () => Promise<void>;
}) {
  const { message } = App.useApp();
  const [modelForm] = Form.useForm<ModelFormValues>();
  const watchedModality =
    Form.useWatch('modality', modelForm) || editingModel?.modality || 'video';
  const watchedResolutions = Form.useWatch('resolutions', modelForm) || [];
  const resolutionChoices =
    watchedModality === 'video'
      ? ALL_VIDEO_RESOLUTION_OPTIONS
      : ALL_IMAGE_RESOLUTION_OPTIONS;

  return (
    <ModalForm<ModelFormValues>
      form={modelForm}
      preserve={false}
      title={editingModel ? `编辑模型：${editingModel.modelId}` : '注册模型'}
      open
      onOpenChange={(open) => {
        if (!open) {
          onClose();
        }
      }}
      modalProps={{ centered: true, destroyOnHidden: true }}
      width={620}
      initialValues={
        editingModel
          ? {
              modelId: editingModel.modelId,
              displayName: editingModel.displayName,
              modality: editingModel.modality,
              vendor: resolveAiVendor(editingModel.vendor, editingModel.modelId)
                .key,
              resolutions: getModelSupportedResolutions(editingModel),
              defaultResolution: getModelDefaultResolution(editingModel),
              aspectRatios: getModelSupportedRatios(editingModel),
              minDuration: getModelDurationMeta(editingModel).min,
              maxDuration: getModelDurationMeta(editingModel).max,
              regionNote: editingModel.regionNote,
              peEnabled: editingModel.peEnabled,
              aliasesText: (editingModel.aliases || []).join(', '),
              preferredSiteIds:
                editingModel.preferredSiteIds &&
                editingModel.preferredSiteIds.length > 0
                  ? editingModel.preferredSiteIds
                  : editingModel.preferredSiteId
                    ? [editingModel.preferredSiteId]
                    : [],
              enabled: editingModel.enabled,
              sortOrder: editingModel.sortOrder,
            }
          : {
              modality: 'video',
              vendor: defaultModelVendor,
              resolutions: ['480P', '720P', '1080P'],
              defaultResolution: '720P',
              aspectRatios: ['9:16', '16:9', '1:1', '3:4', '4:3', '21:9'],
              minDuration: 4,
              maxDuration: 15,
              preferredSiteIds: [],
              peEnabled: true,
              enabled: true,
              sortOrder: 200,
            }
      }
      onFinish={async (values) => {
        const aliases = (values.aliasesText || '')
          .split(/[,，\n\s]+/)
          .map((s) => s.trim())
          .filter(Boolean);
        const normResolutions = (values.resolutions || [])
          .map((r) => r.trim().toUpperCase())
          .filter(Boolean);
        const defRes =
          values.defaultResolution &&
          normResolutions.includes(values.defaultResolution)
            ? values.defaultResolution
            : normResolutions[0] || '';
        const nextSpec: Record<string, unknown> = {
          ...(editingModel?.spec || {}),
        };
        if (values.modality === 'video' || values.modality === 'image') {
          nextSpec.resolutions = normResolutions;
          if (defRes) nextSpec.defaultResolution = defRes;
          else delete nextSpec.defaultResolution;
          const aspectRatios = (values.aspectRatios || []).filter(Boolean);
          if (aspectRatios.length > 0) {
            nextSpec.aspectRatios = aspectRatios;
          } else {
            delete nextSpec.aspectRatios;
          }
        }
        if (values.modality === 'video') {
          const minDur = Number(values.minDuration ?? 4);
          const maxDur = Number(values.maxDuration ?? 15);
          if (
            !Number.isFinite(minDur) ||
            !Number.isFinite(maxDur) ||
            minDur > maxDur
          ) {
            message.error('视频最小时长不能大于最大时长');
            return false;
          }
          nextSpec.minDuration = minDur;
          nextSpec.maxDuration = maxDur;
          const prevDefault = Number(editingModel?.spec?.defaultDuration || 5);
          nextSpec.defaultDuration = Math.min(
            maxDur,
            Math.max(minDur, Number.isFinite(prevDefault) ? prevDefault : 5),
          );
        }

        const preferredSiteIds = (values.preferredSiteIds || []).filter(
          (id) => Number(id) > 0,
        );
        await platformApi.saveAiModel({
          id: editingModel?.id,
          modelId: values.modelId.trim(),
          displayName: values.displayName.trim(),
          modality: values.modality,
          vendor: values.vendor?.trim() || '',
          scopeType: 'global',
          projectKeys: [],
          fixedResolution:
            normResolutions.length === 1 ? normResolutions[0] : '',
          fixedQuality: '',
          regionNote: values.regionNote?.trim() || '',
          peEnabled: values.peEnabled ?? true,
          aliases,
          spec: nextSpec,
          preferredSiteId: preferredSiteIds[0] || 0,
          preferredSiteIds,
          enabled: values.enabled,
          sortOrder: Number(values.sortOrder || 200),
        });
        message.success('模型规格与目录已保存');
        await onSaved();
        return true;
      }}
    >
      <ProFormText
        name="modelId"
        label="标准模型 ID"
        placeholder="如：doubao-seedance-2.5 / gpt-image-2.6-sunburst"
        rules={[{ required: true, message: '请输入标准模型 ID' }]}
      />
      <ProFormText
        name="displayName"
        label="展示名称"
        rules={[{ required: true, message: '请输入展示名称' }]}
      />
      <Space size={16} style={{ display: 'flex' }}>
        <ProFormSelect
          name="modality"
          label="模态类型"
          options={[
            { label: '多模态对话', value: 'multimodal' },
            { label: '图像生成', value: 'image' },
            { label: '视频生成', value: 'video' },
          ]}
          width="sm"
          rules={[{ required: true }]}
          fieldProps={{
            onChange: (nextMod: AiModality) => {
              if (nextMod === 'video') {
                modelForm.setFieldsValue({
                  resolutions: ['480P', '720P', '1080P'],
                  defaultResolution: '720P',
                  aspectRatios: ['9:16', '16:9', '1:1', '3:4', '4:3', '21:9'],
                  minDuration: 4,
                  maxDuration: 15,
                });
              } else if (nextMod === 'image') {
                modelForm.setFieldsValue({
                  resolutions: ['1K', '2K', '4K'],
                  defaultResolution: '2K',
                  aspectRatios: ['1:1', '3:4', '4:3', '9:16', '16:9'],
                });
              } else {
                modelForm.setFieldsValue({
                  resolutions: [],
                  defaultResolution: undefined,
                  aspectRatios: [],
                });
              }
            },
          }}
        />
        <ProFormSelect
          name="vendor"
          label="所属厂商"
          width="sm"
          rules={[{ required: true, message: '请选择所属厂商' }]}
          options={AI_VENDOR_OPTIONS.map((v) => ({
            value: v.key,
            label: (
              <Space size={6}>
                <AiVendorLogo vendor={v.key} size={18} />
                <span>{v.label}</span>
              </Space>
            ),
          }))}
        />
      </Space>

      {(watchedModality === 'video' || watchedModality === 'image') && (
        <>
          <Space size={16} style={{ display: 'flex' }}>
            <Form.Item
              name="resolutions"
              label="支持分辨率档位（可多选，单选即锁定）"
              style={{ flex: 1, minWidth: 280 }}
              rules={[{ required: true, message: '请至少选择一个分辨率档位' }]}
            >
              <Select
                mode="multiple"
                placeholder="请选择支持的分辨率档位"
                options={resolutionChoices}
              />
            </Form.Item>
            <Form.Item
              name="defaultResolution"
              label="默认推荐分辨率"
              style={{ width: 170 }}
            >
              <Select
                placeholder="默认档位"
                options={resolutionChoices.filter((c) =>
                  watchedResolutions.includes(c.value),
                )}
              />
            </Form.Item>
          </Space>
          <Form.Item name="aspectRatios" label="支持画幅比例（可多选）">
            <Select
              mode="multiple"
              placeholder="选择该模型支持的画幅比例"
              options={ALL_ASPECT_RATIO_OPTIONS}
            />
          </Form.Item>
        </>
      )}

      {watchedModality === 'video' && (
        <Space size={16} style={{ display: 'flex' }}>
          <ProFormDigit
            name="minDuration"
            label="最小时长（秒）"
            min={1}
            max={60}
            width="xs"
          />
          <ProFormDigit
            name="maxDuration"
            label="最大时长（秒）"
            min={1}
            max={60}
            width="xs"
            fieldProps={{ precision: 0 }}
            formItemProps={{
              dependencies: ['minDuration'],
              rules: [
                {
                  validator: async (_: unknown, value: unknown) => {
                    const minVal = Number(
                      modelForm.getFieldValue('minDuration'),
                    );
                    const maxVal = Number(value);
                    if (
                      value !== undefined &&
                      value !== null &&
                      value !== '' &&
                      Number.isFinite(minVal) &&
                      Number.isFinite(maxVal) &&
                      maxVal < minVal
                    ) {
                      throw new Error('最大时长不能小于最小时长');
                    }
                  },
                },
              ],
            }}
          />
          <ProFormText name="regionNote" label="节点说明" width="sm" />
        </Space>
      )}

      {watchedModality !== 'video' && (
        <ProFormText name="regionNote" label="站点说明（可选）" />
      )}

      <ProFormText
        name="aliasesText"
        label="模型别名（英文逗号分隔，调用时自动归一化匹配）"
      />
      <Form.Item
        name="preferredSiteIds"
        label="优先调用渠道顺位（按选择先后依次优先，留空则按渠道权重自动调度）"
      >
        <Select
          mode="multiple"
          allowClear
          placeholder="默认按渠道权重自动调度"
          options={(editingModel?.availableSites &&
          editingModel.availableSites.length > 0
            ? editingModel.availableSites
            : sites
                .filter((s) => s.enabled)
                .map((s) => ({
                  id: s.id,
                  name: s.name,
                  priority: s.priority,
                  healthy: s.lastCheckStatus !== 'error',
                }))
          ).map((s) => ({
            value: s.id,
            label: `${s.healthy ? '' : '[探测异常] '}${s.name}（权重 ${s.priority}）`,
          }))}
        />
      </Form.Item>
      <Space size={24}>
        <ProFormSwitch name="enabled" label="启用此模型" />
        <ProFormSwitch name="peEnabled" label="提示词增强 (PE)" />
        <ProFormDigit name="sortOrder" label="排序权重" min={1} max={9999} />
      </Space>
    </ModalForm>
  );
}
