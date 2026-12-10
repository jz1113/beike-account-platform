import {
  Alert,
  App,
  Button,
  Flex,
  Form,
  Input,
  Modal,
  Popconfirm,
  Select,
  Space,
  Typography,
} from 'antd';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { requestCreatorAdminJson } from '@/services/creatorAdminApi';
import type { RELAY_PRESETS } from './channelDirectory';
import type { RelayChannel } from './RelayChannelEditor';

type Binding = NonNullable<RelayChannel['bindings']>[number];
type AvailableModel = { id: string; name?: string; modality: string };
type DiscoveredModelResponse = {
  models?: Array<{
    modelId: string;
    name?: string;
    modality?: string;
  }>;
};

type Props = {
  preset: (typeof RELAY_PRESETS)[number];
  channel?: RelayChannel;
  onClose(): void;
  refresh(): void;
};

export function RelayModelSetup({ preset, channel, onClose, refresh }: Props) {
  const { message } = App.useApp();
  const [saved, setSaved] = useState(channel);
  const [key, setKey] = useState('');
  const [models, setModels] = useState<string[]>(() =>
    preset.models
      .filter(
        (model) =>
          !channel?.bindings?.some(
            (binding) => binding.upstreamModelId === model.id,
          ),
      )
      .map((model) => model.id),
  );
  const [discoveredModels, setDiscoveredModels] = useState<AvailableModel[]>(
    [],
  );
  const [discovering, setDiscovering] = useState(false);
  const [discoveryHint, setDiscoveryHint] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const working = useRef(false);
  const existing = useMemo(
    () => new Set(saved?.bindings?.map((binding) => binding.upstreamModelId)),
    [saved?.bindings],
  );
  const availableModels = useMemo(() => {
    const merged = new Map<string, AvailableModel>();
    for (const model of preset.models) {
      merged.set(model.id, { id: model.id, modality: model.modality });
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
  }, [preset.models, discoveredModels]);
  const availableModelMap = useMemo(
    () => new Map(availableModels.map((model) => [model.id, model])),
    [availableModels],
  );

  async function ensureChannelCreated(): Promise<RelayChannel> {
    if (saved) return saved;
    const { channel: created } = await requestCreatorAdminJson<{
      channel: RelayChannel;
    }>('/api/admin/channels', {
      method: 'POST',
      body: JSON.stringify({
        name: preset.name,
        protocol: preset.protocol,
        baseUrl: preset.baseUrl,
        apiKeys: [key.trim()],
        status: 'enabled',
      }),
    });
    setSaved(created);
    setKey('');
    refresh();
    return created;
  }

  async function discoverModels(channelId: string, silent: boolean) {
    if (preset.key === 'fal') return;
    setDiscovering(true);
    if (!silent) setError('');
    try {
      const res = await requestCreatorAdminJson<DiscoveredModelResponse>(
        `/api/admin/channels/${encodeURIComponent(channelId)}/models`,
      );
      const list = (res.models || [])
        .filter((item) => !!item.modelId?.trim())
        .map((item) => ({
          id: item.modelId.trim(),
          name: item.name?.trim() || undefined,
          modality: item.modality?.trim() || 'image',
        }));
      setDiscoveredModels(list);
      setDiscoveryHint(`已从上游拉取 ${list.length} 个可用模型`);
      refresh();
      if (!silent) {
        message.success(`已拉取 ${list.length} 个可用模型`);
      }
    } catch (err) {
      if (!silent) {
        setError(err instanceof Error ? err.message : '拉取可用模型失败');
      }
    } finally {
      setDiscovering(false);
    }
  }

  useEffect(() => {
    if (saved?.id && preset.key !== 'fal') {
      void discoverModels(saved.id, true);
    }
    // 仅在弹窗打开时若已存在渠道自动拉取一次上游模型列表
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  async function handleDiscoverClick() {
    if (working.current || discovering) return;
    working.current = true;
    setError('');
    try {
      const record = await ensureChannelCreated();
      await discoverModels(record.id, false);
    } catch (err) {
      setError(err instanceof Error ? err.message : '拉取可用模型失败');
    } finally {
      working.current = false;
    }
  }

  async function submit(verify: boolean) {
    if (working.current) return;
    working.current = true;
    setBusy(true);
    setError('');
    try {
      let record = await ensureChannelCreated();
      if (verify) {
        const res = await requestCreatorAdminJson<{
          checked: number;
          passed: number;
          results?: Binding[];
        }>(
          '/api/admin/channels/' +
            encodeURIComponent(record.id) +
            '/verify-all',
          { method: 'POST' },
        );
        if (res.results) {
          const updated = new Map(
            res.results.map((binding) => [binding.id, binding]),
          );
          setSaved({
            ...record,
            bindings: record.bindings?.map(
              (binding) => updated.get(binding.id) || binding,
            ),
          });
        }
        refresh();
        if (res.checked === 0 || res.passed !== res.checked) {
          setError(
            '已检查 ' +
              res.checked +
              ' 个绑定，通过 ' +
              res.passed +
              ' 个。请核对凭据与上游模型权限。',
          );
          return;
        }
        message.success('模型绑定已校验');
        onClose();
        return;
      }
      for (const modelId of models.filter((id) => !existing.has(id))) {
        const model = availableModelMap.get(modelId);
        const { binding }: { binding: Binding } =
          await requestCreatorAdminJson<{ binding: Binding }>(
            '/api/admin/channels/' +
              encodeURIComponent(record.id) +
              '/bindings',
            {
              method: 'POST',
              body: JSON.stringify({
                canonicalModelId: modelId,
                upstreamModelId: modelId,
                modality: model?.modality || 'image',
              }),
            },
          );
        record = { ...record, bindings: [...(record.bindings || []), binding] };
        setSaved(record);
        setModels((previous) => previous.filter((id) => id !== modelId));
      }
      refresh();
      if (preset.key !== 'fal' && !discoveredModels.length) {
        void discoverModels(record.id, true);
      }
      message.success('模型绑定已保存');
    } catch (err) {
      refresh();
      setError(err instanceof Error ? err.message : '保存失败，请重试');
    } finally {
      working.current = false;
      setBusy(false);
    }
  }
  async function confirmFalBinding(binding: Binding) {
    if (!saved || working.current) return;
    working.current = true;
    setBusy(true);
    setError('');
    try {
      const response = await requestCreatorAdminJson<{ binding: Binding }>(
        `/api/admin/channels/${encodeURIComponent(saved.id)}/bindings`,
        {
          method: 'POST',
          body: JSON.stringify({ ...binding, verifiedStatus: 'bypassed' }),
        },
      );
      setSaved({
        ...saved,
        bindings: saved.bindings?.map((item) =>
          item.id === binding.id ? response.binding : item,
        ),
      });
      refresh();
      message.success('该模型绑定已手动启用');
    } catch (err) {
      setError(err instanceof Error ? err.message : '保存失败，请重试');
    } finally {
      working.current = false;
      setBusy(false);
    }
  }

  const bindings = saved?.bindings || [];
  const canSave =
    (!saved ? !!key.trim() : true) && models.some((id) => !existing.has(id));
  return (
    <Modal
      open
      centered
      title={`${preset.name} · 创作算力`}
      onCancel={() => {
        if (!busy) onClose();
      }}
      closable={!busy}
      mask={{ closable: !busy }}
      footer={
        <Flex justify="end" wrap gap={8}>
          <Button onClick={onClose} disabled={busy}>
            关闭
          </Button>
          {preset.key !== 'fal' &&
            bindings.some(
              (binding) =>
                binding.enabled && binding.verifiedStatus !== 'bypassed',
            ) && (
              <Button disabled={busy} onClick={() => void submit(true)}>
                校验已绑定模型
              </Button>
            )}
          {canSave || !bindings.length || models.length ? (
            <Button
              type="primary"
              loading={busy}
              disabled={!canSave}
              onClick={() => void submit(false)}
            >
              保存绑定
            </Button>
          ) : null}
        </Flex>
      }
    >
      <Form layout="vertical">
        <Form.Item label="接口地址">
          <Space wrap size={8}>
            <Typography.Text code>
              {saved?.baseUrl || preset.baseUrl}
            </Typography.Text>
            {saved?.balanceSyncNote && (
              <Typography.Text style={{ fontSize: 12, color: '#1677ff' }}>
                {saved.balanceSyncNote.replace(/^\[INFO\]\s*/i, '')}
              </Typography.Text>
            )}
          </Space>
        </Form.Item>
        {!saved && (
          <Form.Item label="API 密钥" htmlFor="native-relay-key">
            <Input.Password
              id="native-relay-key"
              autoComplete="new-password"
              value={key}
              onChange={(event) => setKey(event.target.value)}
            />
          </Form.Item>
        )}
        <Form.Item
          label={
            <Flex justify="space-between" align="center" style={{ width: '100%' }}>
              <span>可绑定模型</span>
              {preset.key !== 'fal' && (
                <Space size={8}>
                  <Button
                    size="small"
                    type="link"
                    style={{ padding: 0, height: 'auto' }}
                    loading={discovering}
                    disabled={busy || (!saved && !key.trim())}
                    onClick={() => void handleDiscoverClick()}
                  >
                    拉取可用模型
                  </Button>
                  {availableModels.some((model) => !existing.has(model.id)) && (
                    <Button
                      size="small"
                      type="link"
                      style={{ padding: 0, height: 'auto' }}
                      disabled={busy || discovering}
                      onClick={() =>
                        setModels(
                          availableModels
                            .filter((model) => !existing.has(model.id))
                            .map((model) => model.id),
                        )
                      }
                    >
                      全选未绑定
                    </Button>
                  )}
                </Space>
              )}
            </Flex>
          }
          htmlFor="native-relay-models"
          extra={discoveryHint || undefined}
        >
          <Select
            id="native-relay-models"
            mode="tags"
            showSearch
            placeholder="选择或输入模型 ID 后回车"
            loading={discovering}
            value={models}
            onChange={setModels}
            options={availableModels.map((model) => ({
              value: model.id,
              label:
                model.name && model.name !== model.id
                  ? `${model.id} (${model.name})`
                  : model.id,
              disabled: existing.has(model.id),
            }))}
          />
        </Form.Item>
        {preset.key === 'fal' && (
          <Alert
            showIcon
            type="info"
            title="Fal 的公开目录无法验证队列密钥。请在供应商确认该密钥可调用所选模型后，再手动启用绑定。"
          />
        )}
        {!!bindings.length && (
          <Form.Item label="已绑定模型">
            <Space orientation="vertical" size={2}>
              {bindings.map((binding) => (
                <span key={binding.id}>
                  {binding.upstreamModelId} ·{' '}
                  {binding.verifiedStatus === 'passed'
                    ? '已校验'
                    : binding.verifiedStatus === 'bypassed'
                      ? '免校验'
                      : binding.verifiedStatus === 'failed'
                        ? '校验失败'
                        : '待校验'}
                  {binding.lastProbeError && (
                    <Typography.Text type="secondary">
                      {' '}
                      · {binding.lastProbeError}
                    </Typography.Text>
                  )}
                  {preset.key === 'fal' &&
                    binding.enabled &&
                    ['unverified', 'failed'].includes(
                      binding.verifiedStatus,
                    ) && (
                      <Popconfirm
                        title={`确认当前密钥可调用 ${binding.upstreamModelId}？`}
                        description="确认后将以免校验状态加入创作算力调度。"
                        okText="确认启用"
                        onConfirm={() => confirmFalBinding(binding)}
                      >
                        <Button size="small" type="link" disabled={busy}>
                          手动启用
                        </Button>
                      </Popconfirm>
                    )}
                </span>
              ))}
            </Space>
          </Form.Item>
        )}
        {error && <Alert type="error" showIcon title={error} />}
      </Form>
    </Modal>
  );
}
