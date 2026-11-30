import { ApiOutlined, SyncOutlined } from '@ant-design/icons';
import {
  Alert,
  App,
  Button,
  Flex,
  Form,
  Input,
  Modal,
  Space,
  Tag,
  Typography,
} from 'antd';
import React, { useMemo, useState } from 'react';
import { jdApi } from '@/services/manage/jd';
import type {
  JdWanbangProbeResult,
  JdWanbangStatus,
} from '@/services/manage/types';

const { Text } = Typography;

interface JdWanbangModalProps {
  open: boolean;
  status?: JdWanbangStatus;
  defaultTestSku?: string;
  onClose: () => void;
  onSaved: () => void;
}

function readLocalWanbangPair(): { key: string; secret: string } {
  try {
    return {
      key: localStorage.getItem('wanbang_api_key')?.trim() || '',
      secret: localStorage.getItem('wanbang_api_secret')?.trim() || '',
    };
  } catch {
    return { key: '', secret: '' };
  }
}

export const JdWanbangModal: React.FC<JdWanbangModalProps> = ({
  open,
  status,
  defaultTestSku = '100007751145',
  onClose,
  onSaved,
}) => {
  const { message } = App.useApp();
  const [apiKey, setApiKey] = useState('');
  const [apiSecret, setApiSecret] = useState('');
  const [testSku, setTestSku] = useState(defaultTestSku);
  const [saving, setSaving] = useState(false);
  const [probing, setProbing] = useState(false);
  const [probeResult, setProbeResult] = useState<JdWanbangProbeResult | null>(
    null,
  );
  const [probeError, setProbeError] = useState('');

  const browserPair = useMemo(
    () => (open ? readLocalWanbangPair() : { key: '', secret: '' }),
    [open],
  );
  const hasBrowserPair = Boolean(browserPair.key && browserPair.secret);

  const handleTest = async () => {
    setProbing(true);
    setProbeResult(null);
    setProbeError('');
    try {
      const res = await jdApi.testWanbangConfig({
        apiKey: apiKey.trim() || undefined,
        apiSecret: apiSecret.trim() || undefined,
        skuId: testSku.trim() || '100007751145',
      });
      setProbeResult(res);
      message.success('万邦商品采集接口连通测试通过');
    } catch (err) {
      setProbeError(err instanceof Error ? err.message : '万邦连通测试失败');
    } finally {
      setProbing(false);
    }
  };

  const handleSave = async () => {
    if (!apiKey.trim() || !apiSecret.trim()) {
      message.warning('请输入完整的万邦 API Key 和 Secret');
      return;
    }
    setSaving(true);
    try {
      await jdApi.saveWanbangConfig(apiKey.trim(), apiSecret.trim());
      message.success('万邦采集凭据已保存至服务端，全团队可直接复用');
      setApiKey('');
      setApiSecret('');
      onSaved();
      onClose();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '保存凭据失败');
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      centered
      width={560}
      title="万邦（OneBound）京东商品采集配置与连通测试"
      open={open}
      destroyOnHidden
      onCancel={onClose}
      footer={[
        <Button
          key="test"
          icon={<ApiOutlined />}
          loading={probing}
          onClick={() => void handleTest()}
        >
          测试采集连接
        </Button>,
        <Button key="cancel" onClick={onClose}>
          关闭
        </Button>,
        <Button
          key="save"
          type="primary"
          loading={saving}
          onClick={() => void handleSave()}
        >
          保存为团队共享凭据
        </Button>,
      ]}
    >
      <Flex vertical gap={12}>
        <Alert
          type={status?.configured || hasBrowserPair ? 'success' : 'info'}
          showIcon
          title={
            status?.configured
              ? `服务端凭据已就绪（Key: ${status.maskedKey} · 来源: ${status.source}）`
              : hasBrowserPair
                ? '检测到当前浏览器已缓存万邦凭据，可直接点击测试或一键同步到服务端供团队共用'
                : '尚未配置万邦凭据：配置后可自动抓取京东主图、价格与规格参数；未配置时也可使用「人工粘贴规格建档」推进制作'
          }
          action={
            hasBrowserPair && !status?.configured ? (
              <Button
                size="small"
                icon={<SyncOutlined />}
                onClick={() => {
                  setApiKey(browserPair.key);
                  setApiSecret(browserPair.secret);
                  message.info('已从浏览器本地缓存填入 Key 与 Secret');
                }}
              >
                同步本地凭据
              </Button>
            ) : undefined
          }
        />

        <Form layout="vertical">
          <Form.Item label="API Key" style={{ marginBottom: 10 }}>
            <Input.Password
              value={apiKey}
              onChange={(e) => setApiKey(e.target.value)}
              placeholder={
                status?.configured
                  ? `已配置（${status.maskedKey}），如需替换请输入新 Key`
                  : '输入万邦 OneBound API Key'
              }
            />
          </Form.Item>
          <Form.Item label="API Secret" style={{ marginBottom: 10 }}>
            <Input.Password
              value={apiSecret}
              onChange={(e) => setApiSecret(e.target.value)}
              placeholder={
                status?.configured
                  ? '已配置，如需替换请输入新 Secret'
                  : '输入万邦 OneBound API Secret'
              }
            />
          </Form.Item>
          <Form.Item
            label="测试用 SKU 编号（留空默认探测 100007751145）"
            style={{ marginBottom: 4 }}
          >
            <Input
              value={testSku}
              onChange={(e) => setTestSku(e.target.value)}
              placeholder="输入任意京东 SKU 编号用于验证采集"
            />
          </Form.Item>
        </Form>

        {probeError && (
          <Alert
            type="error"
            showIcon
            title={`连通性测试失败：${probeError}`}
          />
        )}

        {probeResult && (
          <Alert
            type="success"
            showIcon
            title={`测试成功：${probeResult.collectedTitle || probeResult.testedSku}`}
            description={
              <Space wrap size={6}>
                {probeResult.brand && <Tag>{probeResult.brand}</Tag>}
                {probeResult.price > 0 && (
                  <Tag color="volcano">¥{probeResult.price.toFixed(2)}</Tag>
                )}
                <Tag color="green">主图 {probeResult.mainImageCount} 张</Tag>
                <Tag color="blue">规格参数 {probeResult.propsCount} 项</Tag>
                <Text type="secondary" style={{ fontSize: 12 }}>
                  通道：{probeResult.collectSource || probeResult.source}
                </Text>
              </Space>
            }
          />
        )}
      </Flex>
    </Modal>
  );
};
