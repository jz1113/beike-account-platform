import { Alert, Button, Input, Modal, Space } from 'antd';
import type { InputRef } from 'antd';
import React, { useRef, useState } from 'react';

/** 完整密钥仅在当前签发结果弹窗存活，关闭即卸载。 */
export function IssuedKeyDialog({
  secret,
  onClose,
}: {
  secret: string;
  onClose(): void;
}) {
  const input = useRef<InputRef>(null);
  const [copyState, setCopyState] = useState<'idle' | 'copied' | 'manual'>(
    'idle',
  );
  async function copy() {
    try {
      await navigator.clipboard.writeText(secret);
      setCopyState('copied');
    } catch {
      input.current?.focus({ cursor: 'all' });
      setCopyState('manual');
    }
  }
  return (
    <Modal
      open
      centered
      title="保存新 API 密钥"
      closable={false}
      keyboard={false}
      mask={{ closable: false }}
      footer={
        <Space>
          <Button onClick={copy}>
            {copyState === 'copied' ? '已复制' : '复制 API 密钥'}
          </Button>
          <Button type="primary" onClick={onClose}>
            我已保存，关闭
          </Button>
        </Space>
      }
    >
      <Alert
        type="warning"
        showIcon
        title="完整密钥仅展示一次，请在关闭前保存。"
      />
      <Input
        ref={input}
        aria-label="完整 API 密钥"
        value={secret}
        readOnly
        autoComplete="off"
      />
      <span role="status">
        {copyState === 'manual' && '请手动复制已选中的完整密钥'}
      </span>
    </Modal>
  );
}
