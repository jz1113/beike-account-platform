import {
  CloudUploadOutlined,
  CopyOutlined,
  DownloadOutlined,
  FileMarkdownOutlined,
  FolderOpenOutlined,
  PlusOutlined,
  SearchOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import {
  DrawerForm,
  PageContainer,
  ProCard,
  ProFormSelect,
  ProFormText,
  ProFormTextArea,
} from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useSearchParams } from '@umijs/max';
import {
  Alert,
  App,
  Button,
  Card,
  Col,
  Descriptions,
  Drawer,
  Empty,
  Flex,
  Form,
  Image,
  Input,
  Popconfirm,
  Row,
  Select,
  Space,
  Table,
  Tag,
  Typography,
  Upload,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  type DocViewMode,
  MarkdownDocViewer,
} from '@/components/MarkdownDocViewer';
import { BizProjectTreeSelect } from '@/pages/governance/suppliers/BizProjectTreeSelect';
import { aiCenterApi } from '@/services/manage/aiCenter';
import { buildAuthedDownloadUrl } from '@/services/manage/transport';
import type { CenterMaterial } from '@/services/manage/types';
import {
  AiScopeSelect,
  AiScopeTagGroup,
  useAiCenterScope,
} from '../components/useAiCenterScope';

const { Text } = Typography;

const CATEGORY_OPTIONS = [
  'SOP作业规范',
  '审核规则与词包',
  'Few-shot参考样本',
  '业务知识语料',
  '视觉参考素材',
  '渠道SOP规范',
  '业务培训文档',
];

function formatBytes(size: number): string {
  if (!size) return '-';
  if (size < 1024) return `${size} B`;
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`;
  return `${(size / (1024 * 1024)).toFixed(2)} MB`;
}

interface MaterialFormValues extends Partial<CenterMaterial> {}

const AiDatabaseMaterialsPage: React.FC = () => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [form] = Form.useForm<MaterialFormValues>();

  const [categoryFilter, setCategoryFilter] = useState<string>('all');
  const [keyword, setKeyword] = useState('');

  const [drawerOpen, setDrawerOpen] = useState(false);
  const [editing, setEditing] = useState<CenterMaterial | null>(null);
  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [preview, setPreview] = useState<CenterMaterial | null>(null);
  const [previewMode, setPreviewMode] = useState<DocViewMode>('preview');
  const [searchParams, setSearchParams] = useSearchParams();
  const autoOpenedPreviewRef = useRef<string | null>(null);

  const watchedScopeType = Form.useWatch('scopeType', form);

  const { data: materials = [], isLoading } = useQuery({
    queryKey: ['datacenter-materials'],
    queryFn: () => aiCenterApi.listMaterials(),
  });

  const previewParam = searchParams.get('preview');
  useEffect(() => {
    if (!previewParam) {
      autoOpenedPreviewRef.current = null;
      return;
    }
    if (
      autoOpenedPreviewRef.current === previewParam ||
      materials.length === 0
    ) {
      return;
    }
    const target = materials.find(
      (m) => m.id === Number(previewParam) || m.assetCode === previewParam,
    );
    if (target) {
      autoOpenedPreviewRef.current = previewParam;
      setPreview(target);
    }
  }, [previewParam, materials]);

  const {
    isPlatformAdmin,
    canManageGlobal,
    authorizedProjectKeys,
    enabledProjectKeys,
    projectConfigMap,
    allowedDepts,
    scopeValue,
    setScopeValue,
    matchesScopeFilter,
    canEditRecord,
  } = useAiCenterScope();

  const filteredMaterials = useMemo(() => {
    const q = keyword.trim().toLowerCase();
    return materials.filter((m) => {
      if (!matchesScopeFilter(m)) return false;
      if (categoryFilter !== 'all' && m.category !== categoryFilter) {
        return false;
      }
      if (!q) return true;
      return (
        m.title.toLowerCase().includes(q) ||
        m.fileName.toLowerCase().includes(q) ||
        m.assetCode.toLowerCase().includes(q) ||
        m.tags.toLowerCase().includes(q)
      );
    });
  }, [materials, matchesScopeFilter, categoryFilter, keyword]);

  const indexedCount = useMemo(
    () => filteredMaterials.filter((m) => m.indexedChars > 0).length,
    [filteredMaterials],
  );

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['datacenter-materials'] }),
      queryClient.invalidateQueries({ queryKey: ['datacenter-skills'] }),
      queryClient.invalidateQueries({ queryKey: ['datacenter-ai-projects'] }),
      queryClient.invalidateQueries({ queryKey: ['novel-dashboard-stats'] }),
    ]);
  };

  const columns: ColumnsType<CenterMaterial> = [
    {
      title: '资产名称 / 编码',
      dataIndex: 'title',
      ellipsis: true,
      render: (_, r) => (
        <div>
          <a style={{ fontWeight: 600 }} onClick={() => setPreview(r)}>
            <FolderOpenOutlined
              style={{ marginRight: 6, color: 'var(--ant-blue-7)' }}
            />
            {r.title}
          </a>
          <div style={{ marginTop: 2 }}>
            <Text code copyable style={{ fontSize: 11 }}>
              {r.assetCode || `mat-${r.id}`}
            </Text>
            {r.fileName && (
              <Text type="secondary" style={{ fontSize: 11.5, marginLeft: 6 }}>
                {r.fileName} ({formatBytes(r.fileSize)})
              </Text>
            )}
          </div>
        </div>
      ),
    },
    {
      title: '归属范围',
      dataIndex: 'scopeType',
      width: 135,
      render: (_, r) => (
        <AiScopeTagGroup scopeType={r.scopeType} projectKeys={r.projectKeys} />
      ),
    },
    {
      title: '资产分类',
      dataIndex: 'category',
      width: 135,
      render: (_, r) => <Tag color="cyan">{r.category}</Tag>,
    },
    {
      title: '联动 Skill',
      key: 'linkedSkills',
      width: 155,
      render: (_, r) =>
        r.linkedSkillCount > 0 ? (
          <Space size={[4, 4]} wrap>
            {r.linkedSkillNames.slice(0, 1).map((name) => (
              <Tag
                key={name}
                color="purple"
                icon={<ThunderboltOutlined />}
                style={{ margin: 0 }}
              >
                {name}
              </Tag>
            ))}
            {r.linkedSkillCount > 1 && (
              <Tag style={{ margin: 0 }}>+{r.linkedSkillCount - 1}</Tag>
            )}
          </Space>
        ) : (
          <Text type="secondary" style={{ fontSize: 12 }}>
            可动态检索
          </Text>
        ),
    },
    {
      title: '索引状态',
      key: 'indexedChars',
      width: 130,
      render: (_, r) =>
        r.indexedChars > 0 ? (
          <Tag color="green">已索引 {r.indexedChars.toLocaleString()} 字</Tag>
        ) : (
          <Tag>原件/多模态</Tag>
        ),
    },
    {
      title: '更新时间',
      dataIndex: 'updatedAt',
      width: 140,
      render: (_, r) => dayjs(r.updatedAt).format('YYYY-MM-DD HH:mm'),
    },
    {
      title: '操作',
      key: 'option',
      width: 165,
      align: 'center',
      render: (_, record) => {
        const editable = canEditRecord(record);
        return (
          <Space size={10}>
            <a onClick={() => setPreview(record)}>预览</a>
            <a
              onClick={() =>
                window.open(
                  buildAuthedDownloadUrl(
                    `/api/datacenter/materials/${record.id}/download`,
                  ),
                  '_blank',
                  'noopener,noreferrer',
                )
              }
            >
              下载
            </a>
            {editable && (
              <>
                <a
                  onClick={() => {
                    setEditing(record);
                    setSelectedFile(null);
                    setDrawerOpen(true);
                  }}
                >
                  编辑
                </a>
                <Popconfirm
                  title={
                    record.linkedSkillCount > 0
                      ? `该资产正被 ${record.linkedSkillCount} 个 Skill 联动引用，确认删除「${record.title}」？`
                      : `确认删除资产「${record.title}」及物理文件？`
                  }
                  onConfirm={async () => {
                    await aiCenterApi.deleteMaterial(record.id);
                    message.success('资产已删除');
                    await refreshAll();
                  }}
                >
                  <a style={{ color: 'var(--ant-red-7)' }}>删除</a>
                </Popconfirm>
              </>
            )}
          </Space>
        );
      },
    },
  ];

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      <Card
        size="small"
        variant="outlined"
        style={{ borderRadius: 12 }}
        styles={{ body: { padding: '14px 18px' } }}
      >
        <Flex
          justify="space-between"
          align="center"
          wrap
          gap={10}
          style={{ marginBottom: 14 }}
        >
          <Space wrap size={8}>
            <AiScopeSelect
              isPlatformAdmin={isPlatformAdmin}
              allowedDepts={allowedDepts}
              authorizedProjectKeys={authorizedProjectKeys}
              projectConfigMap={projectConfigMap}
              value={scopeValue}
              onChange={setScopeValue}
            />

            <Select
              style={{ width: 150 }}
              popupMatchSelectWidth={false}
              value={categoryFilter}
              onChange={(v) => setCategoryFilter(v)}
              options={[
                { label: '全部分类', value: 'all' },
                ...CATEGORY_OPTIONS.map((c) => ({ label: c, value: c })),
              ]}
            />

            <Input
              style={{ width: 210 }}
              allowClear
              prefix={
                <SearchOutlined
                  style={{ color: 'var(--ant-color-text-secondary)' }}
                />
              }
              placeholder="搜索资产名称 / 编码 / 标签"
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
            />
          </Space>

          <Space wrap size={10}>
            <Text type="secondary" style={{ fontSize: 12.5 }}>
              共 <b>{filteredMaterials.length}</b> 份资产 · 已索引{' '}
              <b>{indexedCount}</b> 份
            </Text>

            <Button
              type="primary"
              icon={<PlusOutlined />}
              onClick={() => {
                setEditing(null);
                setSelectedFile(null);
                setDrawerOpen(true);
              }}
            >
              上传资产
            </Button>
          </Space>
        </Flex>

        <Table<CenterMaterial>
          bordered
          size="middle"
          rowKey="id"
          loading={isLoading}
          dataSource={filteredMaterials}
          pagination={filteredMaterials.length > 10 ? { pageSize: 10 } : false}
          scroll={filteredMaterials.length > 0 ? { x: 980 } : undefined}
          locale={{
            emptyText: (
              <Empty description="当前筛选范围下暂无 AI 知识库文档，支持上传 .docx / .xlsx / .md 自动建索引" />
            ),
          }}
          columns={columns}
        />
      </Card>

      <DrawerForm<MaterialFormValues>
        key={editing ? `edit-${editing.id}` : `new-${drawerOpen}`}
        form={form}
        title={
          editing
            ? `更新知识库文档：${editing.title}`
            : '上传入库 AI 知识库文档'
        }
        open={drawerOpen}
        onOpenChange={setDrawerOpen}
        width={690}
        drawerProps={{ destroyOnHidden: true }}
        initialValues={
          editing || {
            scopeType: canManageGlobal ? 'global' : 'project',
            projectKeys: canManageGlobal ? [] : enabledProjectKeys.slice(0, 1),
            category: 'SOP作业规范',
          }
        }
        onFinish={async (values) => {
          if (!editing && !selectedFile && !values.content?.trim()) {
            message.error('请上传资产文件或填写正文内容');
            return false;
          }
          const scopeType = canManageGlobal
            ? values.scopeType || 'global'
            : 'project';
          const projectKeys =
            scopeType === 'project' ? values.projectKeys || [] : [];
          if (scopeType === 'project' && projectKeys.length === 0) {
            message.error('请选择至少一个已开启 AI 的归属业务项目');
            return false;
          }
          await aiCenterApi.saveMaterial(
            {
              ...editing,
              ...values,
              scopeType,
              projectKeys,
            },
            selectedFile,
          );
          message.success('资产已入库并建立检索索引');
          setSelectedFile(null);
          await refreshAll();
          return true;
        }}
      >
        <div style={{ marginBottom: 14 }}>
          <div style={{ fontWeight: 500, marginBottom: 6 }}>
            上传参考资产文件（支持 .docx / .xlsx / .pdf / .csv / .md / .txt /
            .json / 图片）
          </div>
          <Upload.Dragger
            maxCount={1}
            fileList={
              selectedFile
                ? [{ uid: '-1', name: selectedFile.name, status: 'done' }]
                : []
            }
            onChange={() => {}}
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
              点击或拖拽文件上传（自动提取 .docx / .xlsx / 文本构建 Agent
              全文检索索引）
            </p>
          </Upload.Dragger>
        </div>

        {!canManageGlobal && (
          <Alert
            type="info"
            showIcon
            style={{ marginBottom: 14 }}
            title="业务线负责人上传的资产将严格隔离在您所负责且已开启 AI 的业务项目内，供本项目的 Skill 与 Agent 联动使用。"
          />
        )}

        <Row gutter={16}>
          <Col span={10}>
            <ProFormSelect
              name="scopeType"
              label="适用范围"
              options={[
                {
                  label: '全局通用（全项目可用）',
                  value: 'global',
                  disabled: !canManageGlobal,
                },
                { label: '指定业务项目（严格隔离）', value: 'project' },
              ]}
              rules={[{ required: true }]}
            />
          </Col>
          <Col span={14}>
            {watchedScopeType === 'project' && (
              <Form.Item
                name="projectKeys"
                label="授权归属业务项目（仅展示已开启 AI 的项目）"
                rules={[{ required: true, message: '请选择至少一个业务项目' }]}
              >
                <BizProjectTreeSelect
                  availableProjects={enabledProjectKeys}
                  placeholder="下拉展开业务线并勾选子项目（可多选）"
                />
              </Form.Item>
            )}
          </Col>
        </Row>

        <Row gutter={16}>
          <Col span={15}>
            <ProFormText
              name="title"
              label="资产标题（上传文件时留空将自动采用文件名）"
            />
          </Col>
          <Col span={9}>
            <ProFormText
              name="assetCode"
              label="资产引用编码（留空自动生成）"
              placeholder="例如：mat-jd-sop-01"
            />
          </Col>
        </Row>
        <Row gutter={16}>
          <Col span={12}>
            <ProFormSelect
              name="category"
              label="资产类型"
              options={CATEGORY_OPTIONS.map((v) => ({ label: v, value: v }))}
              rules={[{ required: true }]}
            />
          </Col>
          <Col span={12}>
            <ProFormText name="tags" label="检索标签（多个以逗号分隔）" />
          </Col>
        </Row>
        <ProFormTextArea
          name="summary"
          label="资产摘要（选填）"
          fieldProps={{ rows: 2 }}
        />
        <ProFormTextArea
          name="content"
          label="补充正文或索引备注（上传 Word/Excel/文本时自动提取预览）"
          fieldProps={{ rows: 8 }}
        />
      </DrawerForm>

      <Drawer
        title={
          preview ? (
            <Space size={8}>
              <FileMarkdownOutlined style={{ color: 'var(--ant-blue-7)' }} />
              <span>{preview.title}</span>
            </Space>
          ) : (
            'AI 知识库详情'
          )
        }
        open={Boolean(preview)}
        onClose={() => {
          setPreview(null);
          if (searchParams.has('preview')) {
            const nextParams = new URLSearchParams(searchParams);
            nextParams.delete('preview');
            autoOpenedPreviewRef.current = null;
            setSearchParams(nextParams, { replace: true });
          }
        }}
        size={860}
        destroyOnHidden
        extra={
          preview && (
            <Space size={8}>
              {preview.content && (
                <>
                  <Select<DocViewMode>
                    value={previewMode}
                    onChange={setPreviewMode}
                    style={{ width: 108 }}
                    options={[
                      { label: '排版预览', value: 'preview' },
                      { label: '原始文本', value: 'raw' },
                    ]}
                  />
                  <Button
                    icon={<CopyOutlined />}
                    onClick={async () => {
                      try {
                        await navigator.clipboard.writeText(
                          preview.content || '',
                        );
                        message.success('已复制资产正文全文');
                      } catch {
                        message.warning('剪贴板受限，请手动选择复制');
                      }
                    }}
                  >
                    复制全文
                  </Button>
                </>
              )}
              <Button
                type="primary"
                icon={<DownloadOutlined />}
                onClick={() =>
                  window.open(
                    buildAuthedDownloadUrl(
                      `/api/datacenter/materials/${preview.id}/download`,
                    ),
                    '_blank',
                    'noopener,noreferrer',
                  )
                }
              >
                下载原始文件
              </Button>
            </Space>
          )
        }
      >
        {preview && (
          <Flex vertical gap={16}>
            <Descriptions bordered size="small" column={2}>
              <Descriptions.Item label="引用编码">
                <Text code copyable>
                  {preview.assetCode || `mat-${preview.id}`}
                </Text>
              </Descriptions.Item>
              <Descriptions.Item label="适用范围">
                <AiScopeTagGroup
                  scopeType={preview.scopeType}
                  projectKeys={preview.projectKeys}
                />
              </Descriptions.Item>
              <Descriptions.Item label="原始文件名">
                {preview.fileName || '-'}
              </Descriptions.Item>
              <Descriptions.Item label="大小 / SHA256">
                {formatBytes(preview.fileSize)} ·{' '}
                <Text code>{preview.fileSha256 || '-'}</Text>
              </Descriptions.Item>
              <Descriptions.Item label="资产类型">
                <Tag color="cyan">{preview.category}</Tag>
              </Descriptions.Item>
              <Descriptions.Item label="已联动 Skill">
                {preview.linkedSkillCount > 0 ? (
                  <Space size={[4, 4]} wrap>
                    {preview.linkedSkillNames.map((n) => (
                      <Tag key={n} color="purple">
                        {n}
                      </Tag>
                    ))}
                  </Space>
                ) : (
                  '暂无显式绑定（支持动态检索）'
                )}
              </Descriptions.Item>
              <Descriptions.Item label="摘要" span={2}>
                {preview.summary || '-'}
              </Descriptions.Item>
            </Descriptions>

            {preview.mimeType?.startsWith('image/') && (
              <ProCard title="图片原件预览" variant="outlined" size="small">
                <Image
                  alt={preview.title || preview.fileName || '图片预览'}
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
                title={`正文排版预览（已索引 ${preview.indexedChars.toLocaleString()} 字）`}
                variant="outlined"
                size="small"
              >
                <MarkdownDocViewer
                  content={preview.content}
                  filePath={preview.fileName || 'document.md'}
                  viewMode={previewMode}
                />
              </ProCard>
            )}
          </Flex>
        )}
      </Drawer>
    </PageContainer>
  );
};

export default AiDatabaseMaterialsPage;
