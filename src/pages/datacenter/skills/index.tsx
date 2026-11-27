import { CloudUploadOutlined, ThunderboltOutlined } from '@ant-design/icons';
import type { ProColumns } from '@ant-design/pro-components';
import {
  DrawerForm,
  PageContainer,
  ProCard,
  ProFormSelect,
  ProFormSwitch,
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
  Menu,
  Popconfirm,
  Row,
  Space,
  Switch,
  Tag,
  Typography,
  Upload,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useState } from 'react';
import { buildAuthedDownloadUrl, novelApi } from '@/services/novel/api';
import type { CenterSkill } from '@/services/novel/types';

const { Paragraph, Text } = Typography;

const SCOPE_OPTIONS = [
  '通用AIGC中台',
  '美团-小说业务',
  '夸克-账号引入业务',
  '京东-图文业务',
  '京东-视频业务',
];

function formatBytes(size: number): string {
  if (!size) return '0 B';
  if (size < 1024) return `${size} B`;
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`;
  return `${(size / (1024 * 1024)).toFixed(2)} MB`;
}

const DataCenterSkillsPage: React.FC = () => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();

  const [drawerOpen, setDrawerOpen] = useState(false);
  const [editing, setEditing] = useState<CenterSkill | null>(null);
  const [selectedFile, setSelectedFile] = useState<File | null>(null);

  const [preview, setPreview] = useState<CenterSkill | null>(null);
  const [activeFilePath, setActiveFilePath] = useState<string>('');
  const [activeFileContent, setActiveFileContent] = useState<string>('');
  const [loadingFile, setLoadingFile] = useState(false);

  const { data: skills = [], isLoading } = useQuery({
    queryKey: ['datacenter-skills'],
    queryFn: () => novelApi.listSkills(),
  });

  useEffect(() => {
    if (!preview) {
      setActiveFilePath('');
      setActiveFileContent('');
      return;
    }
    const defaultFile =
      preview.files?.find((f) => f.path.toLowerCase().endsWith('skill.md'))
        ?.path ||
      preview.files?.[0]?.path ||
      '';
    if (defaultFile) {
      setActiveFilePath(defaultFile);
      setLoadingFile(true);
      novelApi
        .readSkillFile(preview.id, defaultFile)
        .then((res) =>
          setActiveFileContent(
            res.binary
              ? `（二进制文件，大小 ${formatBytes(res.size)}）`
              : res.content,
          ),
        )
        .catch(() => setActiveFileContent(preview.promptContent))
        .finally(() => setLoadingFile(false));
    } else {
      setActiveFileContent(preview.promptContent);
    }
  }, [preview]);

  const handleSelectSkillFile = async (path: string) => {
    if (!preview) return;
    setActiveFilePath(path);
    setLoadingFile(true);
    try {
      const res = await novelApi.readSkillFile(preview.id, path);
      setActiveFileContent(
        res.binary
          ? `（二进制文件，大小 ${formatBytes(res.size)}）`
          : res.content,
      );
    } finally {
      setLoadingFile(false);
    }
  };

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['datacenter-skills'] }),
      queryClient.invalidateQueries({ queryKey: ['novel-dashboard-stats'] }),
    ]);
  };

  const columns: ProColumns<CenterSkill>[] = [
    {
      title: 'Skill 名称 / 编码',
      dataIndex: 'name',
      width: 250,
      render: (_, r) => (
        <div>
          <a style={{ fontWeight: 600 }} onClick={() => setPreview(r)}>
            <ThunderboltOutlined style={{ marginRight: 4, color: '#722ed1' }} />
            {r.name}
          </a>
          <div>
            <Text code style={{ fontSize: 11 }}>
              {r.skillCode}
            </Text>
          </div>
        </div>
      ),
    },
    {
      title: '赋能业务域',
      dataIndex: 'bizScope',
      width: 150,
      valueType: 'select',
      valueEnum: Object.fromEntries(SCOPE_OPTIONS.map((v) => [v, { text: v }])),
      render: (_, r) => <Tag color="purple">{r.bizScope}</Tag>,
    },
    {
      title: '版本 / 磁盘文件数',
      key: 'pkg',
      width: 155,
      search: false,
      render: (_, r) => (
        <Space size={4}>
          <Tag color="geekblue">{r.version}</Tag>
          <Tag>
            {r.fileCount || 1} 文件 ({formatBytes(r.totalSize)})
          </Tag>
        </Space>
      ),
    },
    {
      title: '职责说明',
      dataIndex: 'description',
      ellipsis: true,
      search: false,
    },
    {
      title: '启用',
      dataIndex: 'enabled',
      width: 95,
      search: false,
      render: (_, r) => (
        <Switch
          checked={r.enabled}
          checkedChildren="启用"
          unCheckedChildren="停用"
          onChange={async (checked) => {
            await novelApi.saveSkill({ ...r, enabled: checked });
            message.success(checked ? '已启用' : '已停用');
            await refreshAll();
          }}
        />
      ),
    },
    {
      title: '更新时间',
      dataIndex: 'updatedAt',
      width: 155,
      search: false,
      render: (_, r) => dayjs(r.updatedAt).format('YYYY-MM-DD HH:mm'),
    },
    {
      title: '操作',
      valueType: 'option',
      width: 245,
      fixed: 'right',
      render: (_, record) => [
        <a key="view" onClick={() => setPreview(record)}>
          浏览文件
        </a>,
        <a
          key="zip"
          onClick={() =>
            window.open(
              buildAuthedDownloadUrl(
                `/api/datacenter/skills/${record.id}/download`,
              ),
              '_blank',
            )
          }
        >
          下载包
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
          title={`确认删除技能「${record.name}」及磁盘文件包？`}
          onConfirm={async () => {
            await novelApi.deleteSkill(record.id);
            message.success('已删除');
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
        title: 'Skill 技能库',
        subTitle:
          '支持直接上传 .zip 技能压缩包或 SKILL.md 文件并自动解析入库，提供包内文件树浏览与整包下载',
      }}
    >
      <ProTable<CenterSkill>
        rowKey="id"
        loading={isLoading}
        columns={columns}
        dataSource={skills}
        scroll={{ x: 1200 }}
        search={{ labelWidth: 'auto' }}
        pagination={{ pageSize: 10 }}
        options={{ reload: () => void refreshAll(), density: true }}
        request={async (params) => {
          const res = skills.filter((s) => {
            if (
              params.name &&
              !s.name.includes(params.name) &&
              !s.skillCode.includes(params.name)
            ) {
              return false;
            }
            if (params.bizScope && s.bizScope !== params.bizScope) return false;
            return true;
          });
          return { data: res, success: true, total: res.length };
        }}
        params={{
          stamp: skills
            .map((s) => `${s.id}:${s.enabled}:${s.version}:${s.updatedAt}`)
            .join(','),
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
            上传 / 新建 Skill
          </Button>,
        ]}
      />

      <DrawerForm<Partial<CenterSkill>>
        key={editing ? `edit-${editing.id}` : `new-${drawerOpen}`}
        title={
          editing ? `更新 Skill：${editing.name}` : '上传或创建 AIGC Skill'
        }
        open={drawerOpen}
        onOpenChange={setDrawerOpen}
        width={680}
        drawerProps={{ destroyOnHidden: true }}
        initialValues={
          editing || {
            bizScope: '通用AIGC中台',
            version: 'v1.0.0',
            enabled: true,
          }
        }
        onFinish={async (values) => {
          if (!editing && !selectedFile && !values.promptContent?.trim()) {
            message.error('请上传技能包文件（.zip / SKILL.md）或填写指令内容');
            return false;
          }
          await novelApi.saveSkill({ ...editing, ...values }, selectedFile);
          message.success('Skill 已持久化落盘保存');
          setSelectedFile(null);
          await refreshAll();
          return true;
        }}
      >
        <div style={{ marginBottom: 16 }}>
          <div style={{ fontWeight: 500, marginBottom: 6 }}>
            上传技能包文件（支持包含 SKILL.md 与 scripts/ 的 .zip 压缩包或单个
            .md 文件）
          </div>
          <Upload.Dragger
            accept=".zip,.md,.txt,.py,.js,.ts,.json,.yaml,.yml"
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
              点击或拖拽 .zip 技能目录压缩包 / SKILL.md 到此处（自动提取 YAML
              名称与描述）
            </p>
          </Upload.Dragger>
        </div>

        <Row gutter={16}>
          <Col span={14}>
            <ProFormText
              name="name"
              label="Skill 名称（上传 SKILL.md 时可留空自动解析）"
            />
          </Col>
          <Col span={10}>
            <ProFormText
              name="skillCode"
              label="唯一编码（留空自动根据文件名生成）"
            />
          </Col>
          <Col span={12}>
            <ProFormSelect
              name="bizScope"
              label="赋能业务域"
              options={SCOPE_OPTIONS.map((v) => ({ label: v, value: v }))}
              rules={[{ required: true }]}
            />
          </Col>
          <Col span={6}>
            <ProFormText
              name="version"
              label="版本号"
              rules={[{ required: true }]}
            />
          </Col>
          <Col span={6}>
            <ProFormSwitch name="enabled" label="启用状态" />
          </Col>
        </Row>
        <ProFormTextArea
          name="description"
          label="技能说明（上传 SKILL.md 时可留空自动解析）"
          fieldProps={{ rows: 2 }}
        />
        <ProFormTextArea
          name="promptContent"
          label="SKILL.md 核心指令内容（上传压缩包或 .md 文件时自动填充）"
          fieldProps={{ rows: 11, style: { fontFamily: 'monospace' } }}
        />
      </DrawerForm>

      <Drawer
        title={preview?.name || 'Skill 包文件浏览'}
        open={Boolean(preview)}
        onClose={() => setPreview(null)}
        width={820}
        destroyOnHidden
        extra={
          preview && (
            <Space>
              <Button
                onClick={async () => {
                  await navigator.clipboard.writeText(
                    activeFileContent || preview.promptContent,
                  );
                  message.success('已复制当前文件内容');
                }}
              >
                复制内容
              </Button>
              <Button
                type="primary"
                onClick={() =>
                  window.open(
                    buildAuthedDownloadUrl(
                      `/api/datacenter/skills/${preview.id}/download`,
                    ),
                    '_blank',
                  )
                }
              >
                下载完整 .zip 技能包
              </Button>
            </Space>
          )
        }
      >
        {preview && (
          <Flex vertical gap={16}>
            <Descriptions bordered size="small" column={3}>
              <Descriptions.Item label="编码">
                <Text code>{preview.skillCode}</Text>
              </Descriptions.Item>
              <Descriptions.Item label="版本">
                <Tag color="geekblue">{preview.version}</Tag>
              </Descriptions.Item>
              <Descriptions.Item label="包内文件">
                {preview.fileCount} 个文件（共 {formatBytes(preview.totalSize)}
                ）
              </Descriptions.Item>
              <Descriptions.Item label="说明" span={3}>
                {preview.description || '-'}
              </Descriptions.Item>
            </Descriptions>

            <Row gutter={12}>
              {preview.files?.length > 0 && (
                <Col span={7}>
                  <ProCard title="包内文件清单" variant="outlined" size="small">
                    <Menu
                      mode="inline"
                      selectedKeys={[activeFilePath]}
                      onClick={({ key }) => void handleSelectSkillFile(key)}
                      items={preview.files.map((f) => ({
                        key: f.path,
                        label: `${f.path} (${formatBytes(f.size)})`,
                      }))}
                    />
                  </ProCard>
                </Col>
              )}
              <Col span={preview.files?.length > 0 ? 17 : 24}>
                <ProCard
                  title={activeFilePath || 'SKILL.md'}
                  variant="outlined"
                  size="small"
                  loading={loadingFile}
                >
                  <Paragraph
                    style={{
                      whiteSpace: 'pre-wrap',
                      fontFamily: 'monospace',
                      fontSize: 12.5,
                      marginBottom: 0,
                    }}
                  >
                    {activeFileContent}
                  </Paragraph>
                </ProCard>
              </Col>
            </Row>
          </Flex>
        )}
      </Drawer>
    </PageContainer>
  );
};

export default DataCenterSkillsPage;
