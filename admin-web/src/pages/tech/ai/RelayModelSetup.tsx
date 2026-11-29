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
import React, { useRef, useState } from 'react';
import { requestCreatorAdminJson } from '@/services/creatorAdminApi';
import type { RELAY_PRESETS } from './channelDirectory';
import type { RelayChannel } from './RelayChannelEditor';

type Binding = NonNullable<RelayChannel['bindings']>[number];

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
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const working = useRef(false);
  const existing = new Set(
    saved?.bindings?.map((binding) => binding.upstreamModelId),
  );
  async function submit(verify: boolean) {
    if (working.current) return;
    working.current = true;
    setBusy(true);
    setError('');
    try {
      let record = saved;
      if (!record) {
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
        record = created;
        setSaved(record);
        setKey('');
        refresh();
      }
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
      for (const model of preset.models.filter(
        (item) => models.includes(item.id) && !existing.has(item.id),
      )) {
        const { binding }: { binding: Binding } =
          await requestCreatorAdminJson<{ binding: Binding }>(
            '/api/admin/channels/' +
              encodeURIComponent(record.id) +
              '/bindings',
            {
              method: 'POST',
              body: JSON.stringify({
                canonicalModelId: model.id,
                upstreamModelId: model.id,
                modality: model.modality,
              }),
            },
          );
        record = { ...record, bindings: [...(record.bindings || []), binding] };
        setSaved(record);
        setModels((previous) => previous.filter((id) => id !== model.id));
      }
      refresh();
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
          <Typography.Text code>{preset.baseUrl}</Typography.Text>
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
        <Form.Item label="可绑定模型" htmlFor="native-relay-models">
          <Select
            id="native-relay-models"
            mode="multiple"
            value={models}
            onChange={setModels}
            options={preset.models.map((model) => ({
              value: model.id,
              label: model.id,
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
