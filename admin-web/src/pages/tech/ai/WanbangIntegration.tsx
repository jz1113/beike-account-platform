import { App, Button, Form, Input, Modal } from 'antd';
import React, { useEffect, useState } from 'react';
import { requestCreatorAdminJson } from '@/services/creatorAdminApi';
import { credentialSetBatch } from '../../../../../creator/src/client/shared/api/credentialClient';

function savedKeys() {
  return {
    key: localStorage.getItem('wanbang_api_key')?.trim() || '',
    secret: localStorage.getItem('wanbang_api_secret')?.trim() || '',
  };
}

function hasKeys() {
  try {
    const { key, secret } = savedKeys();
    return Boolean(key && secret);
  } catch {
    return false;
  }
}

function WanbangEditor({
  configured,
  onClose,
  onSaved,
}: {
  configured: boolean;
  onClose: () => void;
  onSaved: () => void;
}) {
  const { message } = App.useApp();
  const [key, setKey] = useState('');
  const [secret, setSecret] = useState('');
  const [busy, setBusy] = useState<'save' | 'probe'>();
  const newPair = Boolean(key.trim() && secret.trim());
  const canProbe = newPair || (configured && !key && !secret);

  async function save() {
    if (!newPair || busy) return;
    setBusy('save');
    try {
      await credentialSetBatch(
        [
          ['wanbang_api_key', key],
          ['wanbang_api_secret', secret],
        ],
        { wanbang_enabled: 'true' },
      );
      message.success('万邦采集凭据已保存');
      onSaved();
    } catch {
      message.error('保存失败，请检查浏览器的存储权限后重试');
    } finally {
      setBusy(undefined);
    }
  }

  async function test() {
    if (!canProbe || busy) return;
    setBusy('probe');
    try {
      const pair = newPair
        ? { key: key.trim(), secret: secret.trim() }
        : savedKeys();
      await requestCreatorAdminJson('/api/system/config', {
        method: 'POST',
        body: JSON.stringify({
          type: 'wanbang',
          wanbangKey: pair.key,
          wanbangSecret: pair.secret,
        }),
      });
      message.success('万邦商品采集接口连通正常');
    } catch (error) {
      message.error(
        error instanceof Error ? error.message : '万邦接口测试失败',
      );
    } finally {
      setBusy(undefined);
    }
  }

  return (
    <Modal
      open
      centered
      title="万邦电商凭据"
      onCancel={onClose}
      closable={!busy}
      mask={{ closable: !busy }}
      keyboard={!busy}
      footer={[
        <Button
          key="test"
          onClick={test}
          disabled={!canProbe || Boolean(busy)}
          loading={busy === 'probe'}
        >
          测试连接
        </Button>,
        <Button key="cancel" onClick={onClose} disabled={Boolean(busy)}>
          取消
        </Button>,
        <Button
          key="save"
          type="primary"
          onClick={save}
          disabled={!newPair || Boolean(busy)}
          loading={busy === 'save'}
        >
          保存凭据
        </Button>,
      ]}
    >
      <p>
        凭据保存在当前浏览器，供同一站点的创作端采集商品详情。
        {configured ? '已保存一组凭据，填入新的 Key 和 Secret 即可替换。' : ''}
      </p>
      <Form layout="vertical" autoComplete="off" disabled={Boolean(busy)}>
        <Form.Item label="API Key" htmlFor="onebound-key">
          <Input.Password
            id="onebound-key"
            autoComplete="new-password"
            value={key}
            onChange={(event) => setKey(event.target.value)}
          />
        </Form.Item>
        <Form.Item label="API Secret" htmlFor="onebound-secret">
          <Input.Password
            id="onebound-secret"
            autoComplete="new-password"
            value={secret}
            onChange={(event) => setSecret(event.target.value)}
          />
        </Form.Item>
      </Form>
    </Modal>
  );
}

export function useWanbangIntegration() {
  const [configured, setConfigured] = useState(hasKeys);
  const [editing, setEditing] = useState(false);
  useEffect(() => {
    const refresh = () => setConfigured(hasKeys());
    window.addEventListener('storage', refresh);
    window.addEventListener('focus', refresh);
    return () => {
      window.removeEventListener('storage', refresh);
      window.removeEventListener('focus', refresh);
    };
  }, []);
  return {
    configured,
    open: () => {
      setConfigured(hasKeys());
      setEditing(true);
    },
    editor: editing && (
      <WanbangEditor
        configured={configured}
        onClose={() => setEditing(false)}
        onSaved={() => {
          setConfigured(hasKeys());
          setEditing(false);
        }}
      />
    ),
  };
}
