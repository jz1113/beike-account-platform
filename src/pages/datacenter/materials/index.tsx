import { CloudUploadOutlined, FolderOpenOutlined } from '@ant-design/icons';
import type { ProColumns } from '@ant-design/pro-components';
import {
  DrawerForm,
  PageContainer,
  ProCard,
  ProFormSelect,
  ProFormText,
  ProFormTextArea,
  ProTable,
} from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  App,
  Button,
  Col,
  Descriptions,
  Drawer,
  Flex,
  Image,
  Popconfirm,
  Row,
  Space,
  Tag,
  Typography,
  Upload,
} from 'antd';
import dayjs from 'dayjs';
import React, { useState } from 'react';
import { buildAuthedDownloadUrl, novelApi } from '@/services/novel/api';
import type { CenterMaterial } from '@/services/novel/types';

const { Paragraph, Text } = Typography;

const SCOPE_OPTIONS = [
  '通用AIGC中台',
  '美团-小说业务',
  '夸克-账号引入业务',
  '京东-图文业务',
  '京东-视频业务',
];

const CATEGORY_OPTIONS = [
  '渠道SOP规范',
  '审核规则与词包',
  'AIGC参考语料',
  '业务培训文档',
  '视觉参考素材',
];

function formatBytes(size: number): string {
  if (!size) return '-';
  if (size < 1024) return `${size} B`;
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`;
  return `${(size / (1024 * 1024)).toFixed(2)} MB`;
}

const DataCenterMaterialsPage: React.FC = () => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();

  const [drawerOpen, setDrawerOpen] = useState(false);
  const [editing, setEditing] = useState<CenterMaterial | null>(null);
  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [preview, setPreview] = useState<CenterMaterial | null>(null);

  const { data: materials = [], isLoading } = useQuery({
    queryKey: ['datacenter-materials'],
    queryFn: () => novelApi.listMaterials(),
  });

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['datacenter-materials'] }),
      queryClient.invalidateQueries({ queryKey: ['novel-dashboard-stats'] }),
    ]);
  };

  const columns: ProColumns<CenterMaterial>[] = [
    {
      title: '资料标题 / 原始文件名',
      dataIndex: 'title',
      width: 270,
      render: (_, r) => (
        <div>
          <a style={{ fontWeight: 600 }} onClick={() => setPreview(r)}>
            <FolderOpenOutlined style={{ marginRight: 6, color: '#1677ff' }} />
            {r.title}
          </a>
          {r.fileName && (
            <div>
              <Text type="secondary" style={{ fontSize: 12 }}>
                {r.fileName} ({formatBytes(r.fileSize)})
              </Text>
            </div>
          )}
        </div>
      ),
    },
    {
      title: '所属业务域',
      dataIndex: 'bizScope',
      width: 150,
      valueType: 'select',
      valueEnum: Object.fromEntries(SCOPE_OPTIONS.map((v) => [v, { text: v }])),
      render: (_, r) => <Tag color="blue">{r.bizScope}</Tag>,
    },
    {
      title: '资料分类',
      dataIndex: 'category',
      width: 145,
      valueType: 'select',
      valueEnum: Object.fromEntries(
        CATEGORY_OPTIONS.map((v) => [v, { text: v }]),
      ),
      render: (_, r) => <Tag color="cyan">{r.category}</Tag>,
    },
    {
      title: '标签',
      dataIndex: 'tags',
      width: 190,
      search: false,
      render: (_, r) => (
        <Space size={[4, 4]} wrap>
          {(r.tags || '')
            .split(/[,，]/)
            .map((t) => t.trim())
            .filter(Boolean)
            .map((t) => (
              <Tag key={t} style={{ margin: 0, fontSize: 11 }}>
                {t}
              </Tag>
            ))}
        </Space>
      ),
    },
    {
      title: '摘要',
      dataIndex: 'summary',
      ellipsis: true,
      search: false,
    },
    {
      title: '上传时间',
      dataIndex: 'updatedAt',
      width: 155,
      search: false,
      render: (_, r) => dayjs(r.updatedAt).format('YYYY-MM-DD HH:mm'),
    },
    {
      title: '操作',
      valueType: 'option',
      width: 225,
      fixed: 'right',
      render: (_, record) => [
        <a key="view" onClick={() => setPreview(record)}>
          预览
        </a>,
        <a
          key="dl"
          onClick={() =>
            window.open(
              buildAuthedDownloadUrl(
                `/api/datacenter/materials/${record.id}/download`,
              ),
              '_blank',
            )
          }
        >
          下载原件
        </a>,
        <a
          key="edit"
          onClick={() => {
            setEditing(record);
            setSelectedFile(null);
            setDrawerOpen(true);
          }}
        >
          更新
        </a>,
        <Popconfirm
          key="del"
          title={`确认删除资料「${record.title}」及物理文件？`}
          onConfirm={async () => {
            await novelApi.deleteMaterial(record.id);
            message.success('资料已删除');
            await refreshAll();
          }}
        >
          <a style={{ color: '#ff4d4f' }}>删除</a>
        </Popconfirm>,
      ],
    },
  ];

  return (
    <PageContainer
      header={{
        title: 'AIGC 参考资料库',
        subTitle:
          '支持真实上传管理 PDF、Word、Excel、CSV、Markdown、TXT 及图片资料，提供在线预览与原件下载',
      }}
    >
      <ProTable<CenterMaterial>
        rowKey="id"
        loading={isLoading}
        columns={columns}
        dataSource={materials}
        scroll={{ x: 1200 }}
        search={{ labelWidth: 'auto' }}
        pagination={{ pageSize: 10 }}
        options={{ reload: () => void refreshAll(), density: true }}
        request={async (params) => {
          const res = materials.filter((m) => {
            if (
              params.title &&
              !m.title.includes(params.title) &&
              !m.fileName.includes(params.title) &&
              !m.tags.includes(params.title)
            ) {
              return false;
            }
            if (params.bizScope && m.bizScope !== params.bizScope) return false;
            if (params.category && m.category !== params.category) return false;
            return true;
          });
          return { data: res, success: true, total: res.length };
        }}
        params={{
          stamp: materials.map((m) => `${m.id}:${m.updatedAt}`).join(','),
        }}
        toolBarRender={() => [
          <Button
            key="add"
            type="primary"
            onClick={() => {
              setEditing(null);
              setSelectedFile(null);
              setDrawerOpen(true);
            }}
          >
            上传参考资料
          </Button>,
        ]}
      />

      <DrawerForm<Partial<CenterMaterial>>
        key={editing ? `edit-${editing.id}` : `new-${drawerOpen}`}
        title={
          editing ? `更新资料：${editing.title}` : '上传入库 AIGC 参考资料'
        }
        open={drawerOpen}
        onOpenChange={setDrawerOpen}
        width={680}
        drawerProps={{ destroyOnHidden: true }}
        initialValues={
          editing || {
            bizScope: '通用AIGC中台',
            category: '渠道SOP规范',
          }
        }
        onFinish={async (values) => {
          if (!editing && !selectedFile && !values.content?.trim()) {
            message.error('请上传资料文件或填写正文内容');
            return false;
          }
          await novelApi.saveMaterial({ ...editing, ...values }, selectedFile);
          message.success('参考资料已落盘入库');
          setSelectedFile(null);
          await refreshAll();
          return true;
        }}
      >
        <div style={{ marginBottom: 16 }}>
          <div style={{ fontWeight: 500, marginBottom: 6 }}>
            上传业务资料文件（支持 .pdf / .docx / .xlsx / .csv / .md / .txt /
            .json / 图片）
          </div>
          <Upload.Dragger
            maxCount={1}
            fileList={
              selectedFile
                ? [
                    {
                      uid: '-1',
                      name: selectedFile.name,
                      status: 'done',
                    },
                  ]
                : []
            }
            onRemove={() => setSelectedFile(null)}
            beforeUpload={(file) => {
              setSelectedFile(file);
              return false;
            }}
          >
            <p className="ant-upload-drag-icon">
              <CloudUploadOutlined />
            </p>
            <p className="ant-upload-text">
              点击或拖拽文件上传（自动提取文本或表格预览，保留原件供随时下载）
            </p>
          </Upload.Dragger>
        </div>

        <ProFormText
          name="title"
          label="资料标题（上传文件时留空将自动采用文件名）"
        />
        <Row gutter={16}>
          <Col span={12}>
            <ProFormSelect
              name="bizScope"
              label="归属业务域"
              options={SCOPE_OPTIONS.map((v) => ({ label: v, value: v }))}
              rules={[{ required: true }]}
            />
          </Col>
          <Col span={12}>
            <ProFormSelect
              name="category"
              label="资料类型"
              options={CATEGORY_OPTIONS.map((v) => ({ label: v, value: v }))}
              rules={[{ required: true }]}
            />
          </Col>
        </Row>
        <ProFormText name="tags" label="检索标签（多个以逗号分隔）" />
        <ProFormTextArea
          name="summary"
          label="资料摘要（选填）"
          fieldProps={{ rows: 2 }}
        />
        <ProFormTextArea
          name="content"
          label="补充正文或索引备注（上传文本/Excel 文件时自动提取预览）"
          fieldProps={{ rows: 9 }}
        />
      </DrawerForm>

      <Drawer
        title={preview?.title || '资料详情与在线预览'}
        open={Boolean(preview)}
        onClose={() => setPreview(null)}
        width={760}
        destroyOnHidden
        extra={
          preview && (
            <Button
              type="primary"
              onClick={() =>
                window.open(
                  buildAuthedDownloadUrl(
                    `/api/datacenter/materials/${preview.id}/download`,
                  ),
                  '_blank',
                )
              }
            >
              下载原始文件
            </Button>
          )
        }
      >
        {preview && (
          <Flex vertical gap={16}>
            <Descriptions bordered size="small" column={2}>
              <Descriptions.Item label="原始文件名">
                {preview.fileName || '-'}
              </Descriptions.Item>
              <Descriptions.Item label="大小 / SHA256">
                {formatBytes(preview.fileSize)} ·{' '}
                <Text code>{preview.fileSha256 || '-'}</Text>
              </Descriptions.Item>
              <Descriptions.Item label="业务域 / 分类">
                {preview.bizScope} · {preview.category}
              </Descriptions.Item>
              <Descriptions.Item label="标签">
                {preview.tags || '-'}
              </Descriptions.Item>
              <Descriptions.Item label="摘要" span={2}>
                {preview.summary || '-'}
              </Descriptions.Item>
            </Descriptions>

            {preview.mimeType?.startsWith('image/') && (
              <ProCard title="图片原件预览" variant="outlined" size="small">
                <Image
                  src={buildAuthedDownloadUrl(
                    `/api/datacenter/materials/${preview.id}/download?inline=1`,
                  )}
                  style={{ maxHeight: 420 }}
                />
              </ProCard>
            )}

            {preview.mimeType?.includes('pdf') && (
              <ProCard title="PDF 在线预览" variant="outlined" size="small">
                <iframe
                  title={preview.title}
                  src={buildAuthedDownloadUrl(
                    `/api/datacenter/materials/${preview.id}/download?inline=1`,
                  )}
                  style={{ width: '100%', height: 520, border: 'none' }}
                />
              </ProCard>
            )}

            {preview.content && (
              <ProCard
                title="提取文本 / 工作表预览"
                variant="outlined"
                size="small"
              >
                <Paragraph style={{ whiteSpace: 'pre-wrap', marginBottom: 0 }}>
                  {preview.content}
                </Paragraph>
              </ProCard>
            )}
          </Flex>
        )}
      </Drawer>
    </PageContainer>
  );
};

export default DataCenterMaterialsPage;
