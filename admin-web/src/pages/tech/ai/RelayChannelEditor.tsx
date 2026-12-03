import { App, Checkbox, Form, Input, Modal } from 'antd';
import React, { useState } from 'react';
import { requestCreatorAdminJson } from '@/services/creatorAdminApi';
import { channelOrigin } from './channelOrigin';

export type RelayChannel = {
  bindings?: {
    id: string;
    canonicalModelId: string;
    upstreamModelId: string;
    modality: string;
    enabled: boolean;
    verifiedStatus: string;
    lastProbeError?: string;
  }[];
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
  hasSystemToken: boolean;
};

export function RelayChannelEditor({
  channel,
  close,
  refresh,
}: {
  channel: RelayChannel;
  close(): void;
  refresh(): void;
}) {
  const { message } = App.useApp();
  const [address, setAddress] = useState(channel.baseUrl);
  const [keys, setKeys] = useState('');
  const [systemToken, setSystemToken] = useState('');
  const [clearToken, setClearToken] = useState(false);
  const [saving, setSaving] = useState(false);
  const origin = channelOrigin(address);
  const changedOrigin = origin !== channelOrigin(channel.baseUrl);
  const apiKeys = keys
    .split(/\r?\n/)
    .map((key) => key.trim())
    .filter(Boolean);
  const ready =
    origin &&
    (apiKeys.length || (!changedOrigin && channel.keyCount)) &&
    (!changedOrigin ||
      !channel.hasSystemToken ||
      systemToken.trim() ||
      clearToken);
  async function save() {
    if (!ready || saving) return;
    setSaving(true);
    try {
      const {
        name,
        protocol,
        billingCurrency,
        quotaPerUsd,
        customFxRate,
        costFactor,
        balanceQueryMode,
        upstreamUserId,
        priority,
        weight,
        status,
      } = channel;
      await requestCreatorAdminJson(
        `/api/admin/channels/${encodeURIComponent(channel.id)}`,
        {
          method: 'PUT',
          body: JSON.stringify({
            name,
            protocol,
            billingCurrency,
            quotaPerUsd,
            customFxRate,
            costFactor,
            balanceQueryMode,
            upstreamUserId,
            priority,
            weight,
            status,
            baseUrl: address.trim(),
            apiKeys,
            systemToken: systemToken.trim(),
            clearSystemToken: clearToken,
          }),
        },
      );
      close();
      message.success('渠道凭据已更新');
      refresh();
    } catch (error) {
      message.error(error instanceof Error ? error.message : '保存失败');
    } finally {
      setSaving(false);
    }
  }
  return (
    <Modal
      open
      centered
      title={`编辑渠道 · ${channel.name}`}
      okText="保存修改"
      cancelText="取消"
      okButtonProps={{ disabled: !ready }}
      confirmLoading={saving}
      onOk={save}
      onCancel={close}
    >
      <Form layout="vertical">
        <Form.Item label="上游接口地址" htmlFor="relay-address">
          <Input
            id="relay-address"
            value={address}
            placeholder="https://ai.comfly.org"
            onChange={(event) => {
              const next = event.target.value;
              if (channelOrigin(next) !== origin) {
                setKeys('');
                setSystemToken('');
                setClearToken(false);
              }
              setAddress(next);
            }}
          />
        </Form.Item>
        <Form.Item
          label="上游 API Key 池"
          htmlFor="relay-keys"
          extra="每行填写一把新密钥；保存新密钥后将全量替换并从凭据库彻底销毁原密钥池，留空则保留原地址现有密钥。"
        >
          <Input.TextArea
            id="relay-keys"
            value={keys}
            autoComplete="off"
            onChange={(event) => setKeys(event.target.value)}
          />
        </Form.Item>
        <Form.Item label="余额查询系统令牌" htmlFor="relay-token">
          <Input.Password
            id="relay-token"
            autoComplete="new-password"
            value={systemToken}
            disabled={clearToken}
            onChange={(event) => setSystemToken(event.target.value)}
          />
        </Form.Item>
        {channel.hasSystemToken && (
          <Checkbox
            checked={clearToken}
            onChange={(event) => {
              setClearToken(event.target.checked);
              if (event.target.checked) setSystemToken('');
            }}
          >
            保存时清除旧地址的系统令牌
          </Checkbox>
        )}
      </Form>
    </Modal>
  );
}
