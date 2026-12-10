import {
  Alert,
  App,
  Button,
  Checkbox,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Space,
  Switch,
  Tag,
  Typography,
} from 'antd';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { requestCreatorAdminJson } from '@/services/creatorAdminApi';
import type { RelayPreset } from './channelDirectory';
import { channelOrigin } from './channelOrigin';

export type RelayChannelBinding = {
  id: string;
  canonicalModelId: string;
  upstreamModelId: string;
  modality: string;
  enabled: boolean;
  verifiedStatus: string;
  lastProbeAt?: string;
  lastProbeError?: string;
};

export type RelayChannel = {
  bindings?: RelayChannelBinding[];
  id: string;
  name: string;
  baseUrl: string;
  protocol: string;
  billingCurrency: string;
  quotaPerUsd: number;
  customFxRate: string;
  costFactor: number;
  balanceQueryMode: string;
  upstreamUserId: string;
  priority: number;
  weight: number;
  status: string;
  keyCount: number;
  maskedKeys?: string[];
  hasSystemToken: boolean;
  balanceRaw?: number;
  balanceCnyCents?: number;
  balanceSyncAt?: string;
  balanceSyncNote?: string;
  balanceSyncError?: string;
};

type AvailableModel = { id: string; name?: string; modality: string };
type DiscoveredModelResponse = {
  models?: Array<{
    modelId: string;
    name?: string;
    modality?: string;
  }>;
};

const RELAY_PROTOCOL_OPTIONS = [
  { label: '阿里百炼 / 千问协议 (DashScope)', value: 'dashscope' },
  { label: '全模态聚合协议 (OpenAI 兼容)', value: 'openai' },
  { label: 'Fal 生成队列协议 (Fal)', value: 'fal' },
];

function guessModelModality(
  modelId: string,
  fallback?: string,
): 'image' | 'video' | 'multimodal' {
  if (
    fallback === 'video' ||
    fallback === 'image' ||
    fallback === 'multimodal'
  ) {
    return fallback;
  }
  const low = modelId.toLowerCase();
  if (
    low.includes('video') ||
    low.includes('wan') ||
    low.includes('omni') ||
    low.includes('kling') ||
    low.includes('vidu') ||
    low.includes('seedance') ||
    low.includes('magi') ||
    low === 'minimax-h3'
  ) {
    return 'video';
  }
  return 'image';
}

export function RelayChannelEditor({
  channel,
  preset,
  close,
  refresh,
}: {
  channel?: RelayChannel;
  preset?: RelayPreset;
  close(): void;
  refresh(): void;
}) {
  const { message } = App.useApp();
  const [savedChannel, setSavedChannel] = useState<RelayChannel | undefined>(
    channel,
  );
  const [name, setName] = useState(channel?.name || preset?.name || '');
  const [address, setAddress] = useState(
    channel?.baseUrl || preset?.baseUrl || '',
  );
  const [protocol, setProtocol] = useState(
    channel?.protocol || preset?.protocol || 'openai',
  );
  const [keys, setKeys] = useState('');
  const [systemToken, setSystemToken] = useState('');
  const [clearToken, setClearToken] = useState(false);
  const [priority, setPriority] = useState<number>(
    channel?.priority || channel?.weight || 100,
  );
  const [enabled, setEnabled] = useState(
    channel ? channel.status !== 'disabled' : true,
  );
  const [selectedModels, setSelectedModels] = useState<string[]>(() => {
    if (channel) {
      return (channel.bindings || [])
        .filter((b) => b.enabled)
        .map((b) => b.upstreamModelId);
    }
    return (preset?.models || []).map((m) => m.id);
  });
  const [discoveredModels, setDiscoveredModels] = useState<AvailableModel[]>(
    [],
  );
  const [discovering, setDiscovering] = useState(false);
  const [discoveryHint, setDiscoveryHint] = useState('');
  const [saving, setSaving] = useState(false);
  const [probingBalance, setProbingBalance] = useState(false);
  const [verifying, setVerifying] = useState(false);
  const [balancePreview, setBalancePreview] = useState(
    channel?.balanceSyncNote?.replace(/^\[INFO\]\s*/i, '').trim() || '',
  );
  const [errorText, setErrorText] = useState('');
  const workingRef = useRef(false);
  const mountedRef = useRef(true);
  const discoverSeqRef = useRef(0);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      discoverSeqRef.current += 1;
    };
  }, []);

  const origin = channelOrigin(address);
  const changedOrigin = Boolean(
    savedChannel && origin !== channelOrigin(savedChannel.baseUrl),
  );
  const apiKeys = keys
    .split(/\r?\n/)
    .map((key) => key.trim())
    .filter(Boolean);
  const isFalChannel = protocol === 'fal' || preset?.key === 'fal';
  const isQianwenChannel =
    preset?.key === 'qianwen' ||
    name.includes('千问') ||
    address.toLowerCase().includes('qianwen');
  const isQianwenCreate = address
    .toLowerCase()
    .includes('open-api-create.qianwen.com');
  const maskedKeyText =
    savedChannel?.maskedKeys?.[0] ||
    (savedChannel?.keyCount ? `${savedChannel.keyCount} 把密钥` : '');
  const requiresKey = !savedChannel || changedOrigin || !savedChannel.keyCount;
  const ready =
    Boolean(name.trim()) &&
    Boolean(origin) &&
    (apiKeys.length > 0 || !requiresKey) &&
    (!changedOrigin ||
      !savedChannel?.hasSystemToken ||
      Boolean(systemToken.trim()) ||
      clearToken);

  const availableModels = useMemo(() => {
    const merged = new Map<string, AvailableModel>();
    for (const model of preset?.models || []) {
      merged.set(model.id, { id: model.id, modality: model.modality });
    }
    for (const binding of savedChannel?.bindings || []) {
      if (!merged.has(binding.upstreamModelId)) {
        merged.set(binding.upstreamModelId, {
          id: binding.upstreamModelId,
          modality: binding.modality || 'image',
        });
      }
    }
    for (const model of discoveredModels) {
      if (!merged.has(model.id)) {
        merged.set(model.id, model);
      } else if (model.name) {
        const cur = merged.get(model.id);
        if (cur) {
          merged.set(model.id, { ...cur, name: model.name });
        }
      }
    }
    return Array.from(merged.values());
  }, [preset?.models, savedChannel?.bindings, discoveredModels]);

  const availableModelMap = useMemo(
    () => new Map(availableModels.map((model) => [model.id, model])),
    [availableModels],
  );

  function invalidateDiscovery() {
    discoverSeqRef.current += 1;
    setDiscovering(false);
    setDiscoveredModels([]);
    setDiscoveryHint('');
  }

  function updateAddress(next: string) {
    if (channelOrigin(next) !== origin) {
      invalidateDiscovery();
      setKeys('');
      setSystemToken('');
      setClearToken(false);
      setErrorText('');
    }
    setAddress(next);
  }

  function updateProtocol(next: string) {
    if (next !== protocol) {
      invalidateDiscovery();
      setErrorText('');
    }
    setProtocol(next);
  }

  function applyDiscoveredModels(
    res: DiscoveredModelResponse,
    silent: boolean,
  ) {
    const list = (res.models || [])
      .filter((item) => Boolean(item.modelId?.trim()))
      .map((item) => ({
        id: item.modelId.trim(),
        name: item.name?.trim() || undefined,
        modality: item.modality?.trim() || 'image',
      }));
    setDiscoveredModels(list);
    setDiscoveryHint(`已从上游拉取 ${list.length} 个可用模型`);
    if (!silent) {
      message.success(`已拉取 ${list.length} 个可用模型`);
    }
  }

  async function discoverModels(channelId: string, silent: boolean) {
    if (isFalChannel) return;
    const seq = ++discoverSeqRef.current;
    setDiscovering(true);
    if (!silent) setErrorText('');
    try {
      const res = await requestCreatorAdminJson<DiscoveredModelResponse>(
        `/api/admin/channels/${encodeURIComponent(channelId)}/models`,
      );
      if (!mountedRef.current || discoverSeqRef.current !== seq) return;
      applyDiscoveredModels(res, silent);
    } catch (err) {
      if (!mountedRef.current || discoverSeqRef.current !== seq) return;
      if (!silent) {
        setErrorText(err instanceof Error ? err.message : '拉取可用模型失败');
      }
    } finally {
      if (mountedRef.current && discoverSeqRef.current === seq) {
        setDiscovering(false);
      }
    }
  }

  useEffect(() => {
    if (savedChannel?.id && !isFalChannel) {
      void discoverModels(savedChannel.id, true);
    }
    return () => {
      discoverSeqRef.current += 1;
    };
    // 仅在编辑已有渠道弹窗初次挂载时静默拉取一次上游可用模型
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  async function handleDiscoverClick() {
    if (discovering || isFalChannel) return;
    if (!origin) {
      setErrorText('请先填写有效的接口地址 (Base URL) 后再拉取可用模型');
      return;
    }
    if (requiresKey && !apiKeys.length) {
      setErrorText('请先填写 API 密钥后再拉取可用模型');
      return;
    }
    const seq = ++discoverSeqRef.current;
    setDiscovering(true);
    setErrorText('');
    try {
      const res = await requestCreatorAdminJson<DiscoveredModelResponse>(
        '/api/admin/channels/_probe/models/discover',
        {
          method: 'POST',
          body: JSON.stringify({
            channelId: savedChannel?.id || undefined,
            name: name.trim() || savedChannel?.name || preset?.name || '',
            protocol,
            baseUrl: address.trim(),
            keys: apiKeys.length > 0 ? apiKeys : undefined,
            dryRun: true,
          }),
        },
      );
      if (!mountedRef.current || discoverSeqRef.current !== seq) return;
      applyDiscoveredModels(res, false);
    } catch (err) {
      if (!mountedRef.current || discoverSeqRef.current !== seq) return;
      setErrorText(err instanceof Error ? err.message : '拉取可用模型失败');
    } finally {
      if (mountedRef.current && discoverSeqRef.current === seq) {
        setDiscovering(false);
      }
    }
  }

  async function probeBalance() {
    if (probingBalance || !origin) return;
    if ((!savedChannel || changedOrigin) && !apiKeys.length) {
      setErrorText('请先填写对应的 API 密钥再查询余额');
      return;
    }
    setProbingBalance(true);
    setErrorText('');
    try {
      const targetId = savedChannel?.id || '_probe';
      const useProbeBody = !savedChannel || changedOrigin || apiKeys.length > 0;
      const res = await requestCreatorAdminJson<{
        message?: string;
        probe?: { message?: string };
        channel?: RelayChannel;
      }>(`/api/admin/channels/${encodeURIComponent(targetId)}/sync-balance`, {
        method: 'POST',
        body: useProbeBody
          ? JSON.stringify({
              baseUrl: address.trim(),
              apiKeys,
            })
          : undefined,
      });
      const note =
        res.probe?.message ||
        res.channel?.balanceSyncNote?.replace(/^\[INFO\]\s*/i, '').trim() ||
        res.message ||
        '余额查询成功';
      setBalancePreview(note);
      message.success(note);
      if (savedChannel && !useProbeBody) {
        refresh();
      }
    } catch (error) {
      setErrorText(error instanceof Error ? error.message : '余额查询失败');
    } finally {
      setProbingBalance(false);
    }
  }

  async function confirmFalBinding(binding: RelayChannelBinding) {
    if (!savedChannel || workingRef.current) return;
    workingRef.current = true;
    setVerifying(true);
    setErrorText('');
    try {
      const response = await requestCreatorAdminJson<{
        binding: RelayChannelBinding;
      }>(
        `/api/admin/channels/${encodeURIComponent(savedChannel.id)}/bindings`,
        {
          method: 'POST',
          body: JSON.stringify({ ...binding, verifiedStatus: 'bypassed' }),
        },
      );
      setSavedChannel({
        ...savedChannel,
        bindings: savedChannel.bindings?.map((item) =>
          item.id === binding.id ? response.binding : item,
        ),
      });
      refresh();
      message.success('该模型已手动启用');
    } catch (err) {
      setErrorText(err instanceof Error ? err.message : '操作失败，请重试');
    } finally {
      workingRef.current = false;
      setVerifying(false);
    }
  }

  async function verifyBindingsNow() {
    if (!savedChannel || workingRef.current || isFalChannel) return;
    workingRef.current = true;
    setVerifying(true);
    setErrorText('');
    try {
      const res = await requestCreatorAdminJson<{
        checked: number;
        passed: number;
        results?: RelayChannelBinding[];
      }>(
        `/api/admin/channels/${encodeURIComponent(savedChannel.id)}/verify-all`,
        { method: 'POST' },
      );
      if (res.results) {
        const updated = new Map(res.results.map((b) => [b.id, b]));
        setSavedChannel({
          ...savedChannel,
          bindings: savedChannel.bindings?.map((b) => updated.get(b.id) || b),
        });
      }
      refresh();
      if (res.checked > 0 && res.passed === res.checked) {
        message.success(`全部 ${res.passed} 个模型校验通过`);
      } else {
        setErrorText(
          `已校验 ${res.checked} 个模型，通过 ${res.passed} 个。请核对凭据与上游模型权限。`,
        );
      }
    } catch (err) {
      setErrorText(err instanceof Error ? err.message : '探测失败');
    } finally {
      workingRef.current = false;
      setVerifying(false);
    }
  }

  async function save() {
    if (!ready || saving || workingRef.current) return;
    workingRef.current = true;
    setSaving(true);
    setErrorText('');
    let persistedChannel = false;
    try {
      const trimmedAddress = address.trim();
      const score = Number.isFinite(priority) && priority > 0 ? priority : 100;
      const isNew = !savedChannel;
      let record: RelayChannel;

      if (savedChannel) {
        const {
          billingCurrency,
          quotaPerUsd,
          customFxRate,
          costFactor,
          balanceQueryMode,
          upstreamUserId,
        } = savedChannel;
        const res = await requestCreatorAdminJson<{ channel?: RelayChannel }>(
          `/api/admin/channels/${encodeURIComponent(savedChannel.id)}`,
          {
            method: 'PUT',
            body: JSON.stringify({
              name: name.trim() || savedChannel.name,
              protocol,
              billingCurrency,
              quotaPerUsd,
              customFxRate,
              costFactor,
              balanceQueryMode,
              upstreamUserId,
              priority: score,
              weight: score,
              status: enabled ? 'enabled' : 'disabled',
              baseUrl: trimmedAddress,
              apiKeys,
              systemToken: systemToken.trim(),
              clearSystemToken: clearToken,
            }),
          },
        );
        record = res.channel || savedChannel;
        setSavedChannel(record);
        setKeys('');
        setSystemToken('');
        setClearToken(false);
        persistedChannel = true;
      } else {
        const { channel: created } = await requestCreatorAdminJson<{
          channel: RelayChannel;
        }>('/api/admin/channels', {
          method: 'POST',
          body: JSON.stringify({
            name: name.trim() || preset?.name || '自定义渠道',
            protocol,
            baseUrl: trimmedAddress,
            apiKeys,
            priority: score,
            weight: score,
            status: enabled ? 'enabled' : 'disabled',
            systemToken: systemToken.trim(),
          }),
        });
        record = created;
        setSavedChannel(created);
        setKeys('');
        setSystemToken('');
        setClearToken(false);
        persistedChannel = true;
      }

      const cleanedSelected = Array.from(
        new Set(selectedModels.map((id) => id.trim()).filter(Boolean)),
      );
      const selectedSet = new Set(cleanedSelected);
      const existingBindings = record.bindings || [];
      let latestBindings = [...existingBindings];
      const existingByUpstream = new Map(
        existingBindings.map((b) => [b.upstreamModelId, b]),
      );

      let bindingChanged = false;
      for (const existing of existingBindings) {
        if (existing.enabled && !selectedSet.has(existing.upstreamModelId)) {
          await requestCreatorAdminJson(
            `/api/admin/channels/${encodeURIComponent(record.id)}/bindings`,
            {
              method: 'POST',
              body: JSON.stringify({
                canonicalModelId: existing.canonicalModelId,
                upstreamModelId: existing.upstreamModelId,
                modality: existing.modality,
                verifiedStatus: existing.verifiedStatus,
                enabled: false,
              }),
            },
          );
          latestBindings = latestBindings.map((b) =>
            b.upstreamModelId === existing.upstreamModelId
              ? { ...b, enabled: false }
              : b,
          );
          setSavedChannel({ ...record, bindings: latestBindings });
          bindingChanged = true;
        }
      }

      for (const modelId of cleanedSelected) {
        const prev = existingByUpstream.get(modelId);
        if (prev?.enabled) continue;
        const modelMeta = availableModelMap.get(modelId);
        const bindRes = await requestCreatorAdminJson<{
          binding?: RelayChannelBinding;
        }>(`/api/admin/channels/${encodeURIComponent(record.id)}/bindings`, {
          method: 'POST',
          body: JSON.stringify({
            canonicalModelId: prev?.canonicalModelId || modelId,
            upstreamModelId: modelId,
            modality: guessModelModality(
              modelId,
              prev?.modality || modelMeta?.modality,
            ),
            enabled: true,
          }),
        });
        const nextBinding: RelayChannelBinding = bindRes.binding || {
          id: prev?.id || modelId,
          canonicalModelId: prev?.canonicalModelId || modelId,
          upstreamModelId: modelId,
          modality: guessModelModality(
            modelId,
            prev?.modality || modelMeta?.modality,
          ),
          enabled: true,
          verifiedStatus: prev?.verifiedStatus || 'unverified',
        };
        latestBindings = latestBindings.some(
          (b) => b.upstreamModelId === modelId,
        )
          ? latestBindings.map((b) =>
              b.upstreamModelId === modelId ? nextBinding : b,
            )
          : [...latestBindings, nextBinding];
        setSavedChannel({ ...record, bindings: latestBindings });
        bindingChanged = true;
      }

      if (
        trimmedAddress.toLowerCase().includes('open-api-create.qianwen.com')
      ) {
        await requestCreatorAdminJson(
          `/api/admin/channels/${encodeURIComponent(record.id)}/sync-balance`,
          { method: 'POST' },
        ).catch(() => null);
      }

      if (
        enabled &&
        !isFalChannel &&
        cleanedSelected.length > 0 &&
        (isNew || bindingChanged || apiKeys.length > 0)
      ) {
        await requestCreatorAdminJson(
          `/api/admin/channels/${encodeURIComponent(record.id)}/verify-all`,
          { method: 'POST' },
        ).catch(() => null);
      }

      message.success('渠道已保存');
      close();
      refresh();
    } catch (error) {
      if (persistedChannel) {
        refresh();
      }
      setErrorText(error instanceof Error ? error.message : '保存失败');
    } finally {
      workingRef.current = false;
      setSaving(false);
    }
  }

  const enabledBindings = (savedChannel?.bindings || []).filter(
    (b) => b.enabled,
  );
  const protocolOptions = useMemo(() => {
    if (RELAY_PROTOCOL_OPTIONS.some((opt) => opt.value === protocol)) {
      return RELAY_PROTOCOL_OPTIONS;
    }
    return [...RELAY_PROTOCOL_OPTIONS, { label: protocol, value: protocol }];
  }, [protocol]);

  return (
    <Modal
      open
      centered
      width={700}
      title={
        savedChannel
          ? `编辑渠道：${savedChannel.name}`
          : preset
            ? `接入预设服务商：${preset.name}`
            : '新增 AI 渠道'
      }
      okText="确定"
      cancelText="取消"
      okButtonProps={{ disabled: !ready || verifying }}
      confirmLoading={saving}
      onOk={() => void save()}
      onCancel={() => {
        if (!saving && !verifying) close();
      }}
      closable={!saving && !verifying}
      mask={{ closable: !saving && !verifying }}
    >
      <Form layout="vertical">
        <Form.Item label="渠道名称" required htmlFor="relay-name">
          <Input
            id="relay-name"
            placeholder="如：千问创作 / 模力方舟 / 秘塔海螺 H3"
            value={name}
            onChange={(event) => setName(event.target.value)}
          />
        </Form.Item>
        <Form.Item
          label="接口地址 (Base URL)"
          required
          htmlFor="relay-address"
          extra={
            isQianwenChannel ? (
              <Space size={8} wrap style={{ marginTop: 4 }}>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  快捷切换：
                </Typography.Text>
                <Button
                  type="link"
                  size="small"
                  style={{ padding: 0, height: 'auto', fontSize: 12 }}
                  onClick={() =>
                    updateAddress('https://open-api-create.qianwen.com')
                  }
                >
                  千问创作开放平台（支持积分余额与图/视频）
                </Button>
                <Button
                  type="link"
                  size="small"
                  style={{ padding: 0, height: 'auto', fontSize: 12 }}
                  onClick={() => updateAddress('https://maas.qianwenaiapi.com')}
                >
                  千问 MaaS
                </Button>
              </Space>
            ) : undefined
          }
        >
          <Input
            id="relay-address"
            value={address}
            placeholder="如：https://open-api-create.qianwen.com"
            onChange={(event) => updateAddress(event.target.value)}
          />
        </Form.Item>
        <Form.Item
          required={requiresKey}
          htmlFor="relay-keys"
          label={
            <Flex
              justify="space-between"
              align="center"
              style={{ width: '100%' }}
            >
              <span>
                {savedChannel && !requiresKey && maskedKeyText
                  ? `API 密钥（留空保留现有密钥 ${maskedKeyText}）`
                  : 'API 密钥'}
              </span>
              {!isFalChannel && (
                <Space size={8}>
                  {balancePreview && (
                    <Typography.Text style={{ fontSize: 12, color: '#1677ff' }}>
                      {balancePreview}
                    </Typography.Text>
                  )}
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0, height: 'auto', fontSize: 12 }}
                    loading={probingBalance}
                    disabled={
                      !origin ||
                      ((!savedChannel || changedOrigin) && !apiKeys.length)
                    }
                    onClick={() => void probeBalance()}
                  >
                    查询余额
                  </Button>
                </Space>
              )}
            </Flex>
          }
          extra="填入新密钥保存后，原密钥将从数据库与加密凭据库彻底销毁，防止旧密钥残留被盗刷。"
        >
          <Input.Password
            id="relay-keys"
            value={keys}
            autoComplete="new-password"
            placeholder={
              savedChannel && !requiresKey
                ? '留空则保留现有密钥，如需更换站点密钥请直接粘贴'
                : 'sk-... 或站点鉴权密钥'
            }
            onChange={(event) => setKeys(event.target.value)}
          />
        </Form.Item>

        <Space size={16} wrap style={{ display: 'flex', marginBottom: 4 }}>
          <Form.Item label="协议适配" required style={{ width: 250 }}>
            <Select
              value={protocol}
              options={protocolOptions}
              onChange={updateProtocol}
            />
          </Form.Item>
          <Form.Item label="调度权重（越大越优先）">
            <InputNumber
              min={1}
              max={9999}
              style={{ width: 140 }}
              value={priority}
              onChange={(val) =>
                setPriority(typeof val === 'number' ? val : 100)
              }
            />
          </Form.Item>
          <Form.Item label="启用此渠道">
            <Switch checked={enabled} onChange={setEnabled} />
          </Form.Item>
        </Space>

        <Form.Item
          htmlFor="relay-models"
          label={
            <Flex
              justify="space-between"
              align="center"
              style={{ width: '100%' }}
            >
              <span>指定白名单模型（可选择或输入模型 ID 回车）</span>
              {!isFalChannel && (
                <Space size={10}>
                  <Button
                    size="small"
                    type="link"
                    style={{ padding: 0, height: 'auto', fontSize: 12 }}
                    loading={discovering}
                    disabled={
                      saving ||
                      verifying ||
                      !origin ||
                      (requiresKey && !apiKeys.length)
                    }
                    onClick={() => void handleDiscoverClick()}
                  >
                    拉取可用模型
                  </Button>
                  {availableModels.some(
                    (model) => !selectedModels.includes(model.id),
                  ) && (
                    <Button
                      size="small"
                      type="link"
                      style={{ padding: 0, height: 'auto', fontSize: 12 }}
                      disabled={saving || discovering}
                      onClick={() =>
                        setSelectedModels(
                          Array.from(
                            new Set([
                              ...selectedModels,
                              ...availableModels.map((m) => m.id),
                            ]),
                          ),
                        )
                      }
                    >
                      全选推荐模型
                    </Button>
                  )}
                </Space>
              )}
            </Flex>
          }
          extra={discoveryHint || undefined}
        >
          <Select
            id="relay-models"
            mode="tags"
            showSearch
            placeholder="选择或输入模型 ID 后回车"
            loading={discovering}
            value={selectedModels}
            onChange={setSelectedModels}
            options={availableModels.map((model) => ({
              value: model.id,
              label:
                model.name && model.name !== model.id
                  ? `${model.id} (${model.name})`
                  : model.id,
            }))}
          />
        </Form.Item>

        {isFalChannel && (
          <Alert
            showIcon
            type="info"
            style={{ marginBottom: 12 }}
            title="Fal 的公开目录无法验证队列密钥。保存绑定后，若确认该密钥具备调用权限，可在下方手动启用对应模型。"
          />
        )}

        {enabledBindings.length > 0 && (
          <Form.Item
            label={
              <Flex
                justify="space-between"
                align="center"
                style={{ width: '100%' }}
              >
                <span>当前已绑定模型校验状态</span>
                {!isFalChannel && (
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0, height: 'auto', fontSize: 12 }}
                    loading={verifying}
                    disabled={saving}
                    onClick={() => void verifyBindingsNow()}
                  >
                    立即探测校验
                  </Button>
                )}
              </Flex>
            }
          >
            <Space size={[6, 6]} wrap>
              {enabledBindings.map((binding) => (
                <Space key={binding.id} size={4} align="center">
                  <Tag
                    style={{ margin: 0 }}
                    color={
                      binding.verifiedStatus === 'passed' ||
                      binding.verifiedStatus === 'bypassed'
                        ? 'success'
                        : binding.verifiedStatus === 'failed'
                          ? 'error'
                          : 'warning'
                    }
                  >
                    {binding.upstreamModelId} ·{' '}
                    {binding.verifiedStatus === 'passed'
                      ? '已校验'
                      : binding.verifiedStatus === 'bypassed'
                        ? '免校验'
                        : binding.verifiedStatus === 'failed'
                          ? '校验失败'
                          : '待校验'}
                  </Tag>
                  {isFalChannel &&
                    ['unverified', 'failed'].includes(
                      binding.verifiedStatus,
                    ) && (
                      <Popconfirm
                        title={`确认当前密钥可调用 ${binding.upstreamModelId}？`}
                        description="确认后将以免校验状态加入创作算力调度。"
                        okText="确认启用"
                        onConfirm={() => void confirmFalBinding(binding)}
                      >
                        <Button
                          size="small"
                          type="link"
                          style={{ padding: 0, height: 'auto', fontSize: 12 }}
                          disabled={saving || verifying}
                        >
                          手动启用
                        </Button>
                      </Popconfirm>
                    )}
                </Space>
              ))}
            </Space>
          </Form.Item>
        )}

        {savedChannel && (!isQianwenCreate || savedChannel.hasSystemToken) && (
          <Form.Item label="余额查询系统令牌（可选）" htmlFor="relay-token">
            <Input.Password
              id="relay-token"
              autoComplete="new-password"
              value={systemToken}
              disabled={clearToken}
              placeholder="仅部分支持系统令牌查额的聚合站需要填写"
              onChange={(event) => setSystemToken(event.target.value)}
            />
          </Form.Item>
        )}
        {savedChannel?.hasSystemToken && (
          <Checkbox
            style={{ marginBottom: 8 }}
            checked={clearToken}
            onChange={(event) => {
              setClearToken(event.target.checked);
              if (event.target.checked) setSystemToken('');
            }}
          >
            保存时清除旧地址的系统令牌
          </Checkbox>
        )}

        {errorText && (
          <Alert
            type="error"
            showIcon
            style={{ marginTop: 8 }}
            title={errorText}
          />
        )}
      </Form>
    </Modal>
  );
}
