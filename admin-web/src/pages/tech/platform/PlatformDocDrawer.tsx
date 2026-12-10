import {
  CopyOutlined,
  DownloadOutlined,
  FileMarkdownOutlined,
} from '@ant-design/icons';
import { XMarkdown } from '@ant-design/x-markdown';
import { useQuery } from '@tanstack/react-query';
import {
  App,
  Button,
  Drawer,
  Empty,
  Flex,
  Select,
  Space,
  Spin,
  Tag,
} from 'antd';
import { createStyles } from 'antd-style';
import React, { useState } from 'react';
import { platformApi } from '@/services/manage/platform';
import { PLATFORM_BIZ_META, type PlatformPullBizKey } from './platformMeta';

const useStyles = createStyles(() => ({
  docBody: {
    color: 'var(--ant-color-text)',
    fontSize: 14,
    lineHeight: 1.7,
    wordBreak: 'break-word',
    '& h1': {
      fontSize: 22,
      fontWeight: 700,
      lineHeight: 1.4,
      margin: '0 0 14px',
      color: 'var(--ant-color-text-heading)',
    },
    '& h2': {
      fontSize: 17,
      fontWeight: 600,
      lineHeight: 1.5,
      margin: '26px 0 12px',
      paddingBottom: 8,
      borderBottom: '1px solid var(--ant-color-border-secondary)',
      color: 'var(--ant-color-text-heading)',
    },
    '& h3': {
      fontSize: 15,
      fontWeight: 600,
      margin: '18px 0 10px',
      color: 'var(--ant-color-text-heading)',
    },
    '& h4': {
      fontSize: 14,
      fontWeight: 600,
      margin: '14px 0 8px',
      color: 'var(--ant-color-text-heading)',
    },
    '& p': {
      margin: '0 0 12px',
    },
    '& blockquote': {
      margin: '0 0 18px',
      padding: '10px 14px',
      borderLeft: '3px solid var(--ant-color-border)',
      background: 'var(--ant-color-fill-tertiary)',
      borderRadius: '0 6px 6px 0',
      color: 'var(--ant-color-text-secondary)',
      fontSize: 13,
      '& p:last-child': {
        marginBottom: 0,
      },
    },
    '& table': {
      width: '100%',
      borderCollapse: 'collapse',
      margin: '8px 0 20px',
      fontSize: 13.5,
    },
    '& th': {
      textAlign: 'left',
      fontWeight: 600,
      color: 'var(--ant-color-text-heading)',
      padding: '10px 12px',
      borderBottom: '1.5px solid var(--ant-color-border)',
      background: 'transparent',
    },
    '& td': {
      padding: '10px 12px',
      borderBottom: '1px solid var(--ant-color-border-secondary)',
      verticalAlign: 'top',
      color: 'var(--ant-color-text)',
    },
    '& ul, & ol': {
      paddingLeft: 22,
      margin: '0 0 14px',
    },
    '& li': {
      marginBottom: 6,
    },
    '& code': {
      fontFamily:
        'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
      fontSize: 12.5,
      padding: '2px 6px',
      borderRadius: 4,
      background: 'var(--ant-color-fill-secondary)',
      color: 'var(--ant-color-text-heading)',
      border: '1px solid var(--ant-color-border-secondary)',
    },
    '& pre': {
      margin: '8px 0 18px',
      padding: '14px 16px',
      borderRadius: 8,
      background: 'var(--ant-color-fill-tertiary)',
      border: '1px solid var(--ant-color-border-secondary)',
      overflowX: 'auto',
    },
    '& pre code': {
      background: 'transparent',
      border: 'none',
      padding: 0,
      fontSize: 12.5,
      lineHeight: 1.65,
      color: 'var(--ant-color-text)',
      whiteSpace: 'pre-wrap',
      wordBreak: 'break-word',
    },
    '& hr': {
      border: 0,
      borderTop: '1px solid var(--ant-color-border-secondary)',
      margin: '20px 0',
    },
  },
}));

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
  const { styles } = useStyles();
  const [masked, setMasked] = useState<boolean>(false);
  const [downloading, setDownloading] = useState<boolean>(false);

  const meta = PLATFORM_BIZ_META[bizLine];

  const { data: docPreview, isLoading } = useQuery({
    queryKey: ['platform-pull-doc', bizLine, masked],
    queryFn: () => platformApi.getPlatformPullDoc(bizLine, masked),
    enabled: open,
  });

  const handleCopy = async () => {
    if (!docPreview?.markdown) return;
    try {
      await navigator.clipboard.writeText(docPreview.markdown);
      message.success('已复制完整 Markdown 对接文档到剪贴板');
    } catch {
      message.warning('剪贴板受限，请手动选择复制');
    }
  };

  const handleDownload = async () => {
    setDownloading(true);
    try {
      const fname =
        docPreview?.filename ||
        `贝壳AGI_${meta.title.replace(/[·\s]/g, '')}_对接文档${masked ? '_脱敏版' : ''}.md`;
      await platformApi.downloadPlatformPullDoc(bizLine, fname, masked);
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
          <FileMarkdownOutlined style={{ color: 'var(--ant-blue-7)' }} />
          <span>对接文档预览</span>
          <Tag color="geekblue">{meta.title}</Tag>
        </Space>
      }
      extra={
        <Space size={8}>
          <Select<'full' | 'masked'>
            value={masked ? 'masked' : 'full'}
            onChange={(val) => setMasked(val === 'masked')}
            style={{ width: 108 }}
            options={[
              { label: '完整版', value: 'full' },
              { label: '脱敏版', value: 'masked' },
            ]}
          />
          <Button icon={<CopyOutlined />} onClick={() => void handleCopy()}>
            复制全文
          </Button>
          <Button
            type="primary"
            icon={<DownloadOutlined />}
            loading={downloading}
            onClick={() => void handleDownload()}
          >
            下载 .md
          </Button>
        </Space>
      }
    >
      {isLoading ? (
        <Flex justify="center" style={{ padding: 64 }}>
          <Spin />
        </Flex>
      ) : docPreview?.markdown ? (
        <XMarkdown
          disableDefaultStyles
          className={styles.docBody}
          content={docPreview.markdown}
        />
      ) : (
        <Empty description="暂无文档内容" />
      )}
    </Drawer>
  );
};
