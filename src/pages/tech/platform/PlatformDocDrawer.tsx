import {
  CopyOutlined,
  DownloadOutlined,
  FileMarkdownOutlined,
  LockOutlined,
  SafetyCertificateOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Drawer,
  Flex,
  Segmented,
  Space,
  Spin,
  Tag,
  Typography,
} from 'antd';
import React, { useState } from 'react';
import { novelApi } from '@/services/novel/api';
import { PLATFORM_BIZ_META, type PlatformPullBizKey } from './platformMeta';

const { Text } = Typography;

export interface PlatformDocDrawerProps {
  open: boolean;
  bizLine: PlatformPullBizKey;
  onClose: () => void;
}

export const PlatformDocDrawer: React.FC<PlatformDocDrawerProps> = ({
  open,
  bizLine,
  onClose,
}) => {
  const { message } = App.useApp();
  const [masked, setMasked] = useState<boolean>(false);
  const [downloading, setDownloading] = useState<boolean>(false);

  const meta = PLATFORM_BIZ_META[bizLine];

  const { data: docPreview, isLoading } = useQuery({
    queryKey: ['platform-pull-doc', bizLine, masked],
    queryFn: () => novelApi.getPlatformPullDoc(bizLine, masked),
    enabled: open,
  });

  const handleCopy = async () => {
    if (!docPreview?.markdown) return;
    await navigator.clipboard.writeText(docPreview.markdown);
    message.success('已复制完整 Markdown 对接文档到剪贴板');
  };

  const handleDownload = async () => {
    setDownloading(true);
    try {
      const fname =
        docPreview?.filename ||
        `贝壳AIGC_${meta.title.replace(/[·\s]/g, '')}_对接文档${masked ? '_脱敏版' : ''}.md`;
      await novelApi.downloadPlatformPullDoc(bizLine, fname, masked);
      message.success(`已下载 ${fname}`);
    } catch (err) {
      message.error(err instanceof Error ? err.message : '下载对接文档失败');
    } finally {
      setDownloading(false);
    }
  };

  return (
    <Drawer
      open={open}
      onClose={onClose}
      size={860}
      destroyOnHidden
      title={
        <Space size={8}>
          <FileMarkdownOutlined style={{ color: '#1677ff' }} />
          <span>三方对接标准 Markdown 文档预览</span>
          <Tag color="geekblue">{meta.title}</Tag>
        </Space>
      }
      extra={
        <Space size={8}>
          <Button icon={<CopyOutlined />} onClick={() => void handleCopy()}>
            复制全文
          </Button>
          <Button
            type="primary"
            icon={<DownloadOutlined />}
            loading={downloading}
            onClick={() => void handleDownload()}
          >
            下载 .md 文件
          </Button>
        </Space>
      }
    >
      <Flex vertical gap={12}>
        <Flex justify="space-between" align="center" wrap gap={10}>
          <Segmented
            value={masked ? 'masked' : 'full'}
            onChange={(val) => setMasked(val === 'masked')}
            options={[
              {
                label: (
                  <Space size={4}>
                    <SafetyCertificateOutlined />
                    <span>完整交付版（含真实密钥）</span>
                  </Space>
                ),
                value: 'full',
              },
              {
                label: (
                  <Space size={4}>
                    <LockOutlined />
                    <span>公开脱敏版（密钥打码）</span>
                  </Space>
                ),
                value: 'masked',
              },
            ]}
          />
          {docPreview?.filename && (
            <Text type="secondary" style={{ fontSize: 12 }}>
              导出文件名：<Text code>{docPreview.filename}</Text>
            </Text>
          )}
        </Flex>

        <Alert
          type={masked ? 'info' : 'warning'}
          showIcon
          title={
            masked
              ? '公开脱敏版适合直接发至多方技术对接群，AppKey / 密钥已打码，请再通过加密私信单发真实密钥。'
              : '完整交付版包含当前线上真实签名密钥与实时生成的测试向量，请仅发送给授权的合作平台研发人员。'
          }
        />

        {isLoading ? (
          <Flex justify="center" style={{ padding: 64 }}>
            <Spin />
          </Flex>
        ) : (
          <pre
            style={{
              margin: 0,
              padding: 18,
              borderRadius: 10,
              background: '#0f172a',
              color: '#e2e8f0',
              fontSize: 12.5,
              lineHeight: 1.65,
              fontFamily:
                'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
              whiteSpace: 'pre-wrap',
              wordBreak: 'break-word',
              maxHeight: 'calc(100vh - 260px)',
              overflow: 'auto',
            }}
          >
            {docPreview?.markdown || '暂无文档内容'}
          </pre>
        )}
      </Flex>
    </Drawer>
  );
};
