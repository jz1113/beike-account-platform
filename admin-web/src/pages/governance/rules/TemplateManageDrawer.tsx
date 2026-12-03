import {
  ArrowDownOutlined,
  ArrowLeftOutlined,
  ArrowUpOutlined,
  DeleteOutlined,
  DownloadOutlined,
  PlusOutlined,
} from '@ant-design/icons';
import {
  App,
  Button,
  Card,
  Drawer,
  Empty,
  Flex,
  Input,
  Popconfirm,
  Select,
  Space,
  Table,
  Tag,
  Typography,
  Upload,
} from 'antd';
import React, { useEffect, useState } from 'react';
import { governanceApi } from '@/services/manage/governance';
import { downloadWithAuth } from '@/services/manage/transport';
import type {
  ImportTemplateColumn,
  ImportTemplateInfo,
} from '@/services/manage/types';
import {
  BIZ_SCOPE_META,
  type ConcreteGovernanceBiz,
} from '../components/GovernanceScopeBar';

const { Text } = Typography;

type EditableTemplateColumn = ImportTemplateColumn & { _uid: string };

let tplColSeq = 1;
function withUid(c: ImportTemplateColumn): EditableTemplateColumn {
  return { ...c, _uid: `tpl-col-${tplColSeq++}` };
}

const CATEGORY_LABEL: Record<string, { label: string; color: string }> = {
  SUBMISSION: { label: '业务提报', color: 'blue' },
  DATABANK: { label: '数据底库', color: 'purple' },
  CALIBRATION: { label: '评级校准', color: 'gold' },
};

interface TemplateManageDrawerProps {
  open: boolean;
  bizLine: ConcreteGovernanceBiz | null;
  templates: ImportTemplateInfo[];
  initialTemplate?: ImportTemplateInfo | null;
  onClose: () => void;
  onSaved: () => Promise<void>;
}

export const TemplateManageDrawer: React.FC<TemplateManageDrawerProps> = ({
  open,
  bizLine,
  templates,
  initialTemplate,
  onClose,
  onSaved,
}) => {
  const { message } = App.useApp();
  const [editingTpl, setEditingTpl] = useState<ImportTemplateInfo | null>(null);
  const [tplCols, setTplCols] = useState<EditableTemplateColumn[]>([]);
  const [tplFile, setTplFile] = useState<File | null>(null);
  const [saving, setSaving] = useState(false);

  const startEdit = (tpl: ImportTemplateInfo) => {
    setEditingTpl(tpl);
    setTplCols(tpl.columns.map((c) => withUid(c)));
    setTplFile(null);
  };

  useEffect(() => {
    if (!open) {
      setEditingTpl(null);
      setTplCols([]);
      setTplFile(null);
      return;
    }
    if (initialTemplate) {
      setEditingTpl(initialTemplate);
      setTplCols(initialTemplate.columns.map((c) => withUid(c)));
      setTplFile(null);
    } else {
      setEditingTpl(null);
    }
  }, [open, initialTemplate]);

  const meta = bizLine ? BIZ_SCOPE_META[bizLine] : null;
  const projectTemplates = bizLine
    ? templates.filter((t) => (t.bizLine || 'quark_account') === bizLine)
    : templates;

  const handlePublish = async () => {
    if (!editingTpl) return;
    const targetBiz = editingTpl.bizLine || bizLine || 'quark_account';
    const trimmedCols = tplCols.map((c) => ({
      field: c.field,
      header: c.header.trim(),
    }));
    if (trimmedCols.length === 0) {
      message.error('模板至少需要保留 1 列');
      return;
    }
    const seenH = new Set<string>();
    const boundFields = new Set<string>();
    for (let i = 0; i < trimmedCols.length; i += 1) {
      const c = trimmedCols[i];
      if (!c.header) {
        message.error(`第 ${i + 1} 列表头名称不能为空`);
        return;
      }
      const lh = c.header.toLowerCase();
      if (seenH.has(lh)) {
        message.error(`列名重复：${c.header}`);
        return;
      }
      seenH.add(lh);
      if (c.field) {
        if (boundFields.has(c.field)) {
          message.error(`系统字段「${c.field}」不能重复绑定`);
          return;
        }
        boundFields.add(c.field);
      }
    }
    const missingReq = editingTpl.requiredFields.filter(
      (rf) => !boundFields.has(rf),
    );
    if (missingReq.length > 0) {
      message.error(`缺少必填系统字段：${missingReq.join('、')}`);
      return;
    }

    setSaving(true);
    try {
      const res = await governanceApi.publishGovernanceTemplate(
        targetBiz,
        editingTpl.kind,
        trimmedCols,
        tplFile,
      );
      message.success(`已发布模板新版本 v${res.version}`);
      await onSaved();
      if (initialTemplate) {
        onClose();
      } else {
        setEditingTpl(null);
      }
    } finally {
      setSaving(false);
    }
  };

  return (
    <Drawer
      size={720}
      destroyOnHidden
      open={open}
      onClose={onClose}
      title={
        editingTpl ? (
          <Space size={8} align="center">
            {!initialTemplate && (
              <Button
                type="text"
                size="small"
                icon={<ArrowLeftOutlined />}
                onClick={() => setEditingTpl(null)}
              />
            )}
            <span>配置表头映射：{editingTpl.title}</span>
            <Tag color="blue" style={{ margin: 0 }}>
              v{editingTpl.version}
            </Tag>
          </Space>
        ) : (
          <Space size={8} align="center">
            {meta?.icon}
            <span>
              {meta ? `${meta.label} · 导入模板管理` : '导入模板管理'}
            </span>
          </Space>
        )
      }
      extra={
        editingTpl ? (
          <Space size={8}>
            <Popconfirm
              title="确认恢复为系统默认表头结构？"
              onConfirm={async () => {
                const targetBiz =
                  editingTpl.bizLine || bizLine || 'quark_account';
                await governanceApi.resetGovernanceTemplate(
                  targetBiz,
                  editingTpl.kind,
                );
                message.success('已恢复默认模板');
                await onSaved();
                if (initialTemplate) {
                  onClose();
                } else {
                  setEditingTpl(null);
                }
              }}
            >
              <Button>恢复默认</Button>
            </Popconfirm>
            <Button
              type="primary"
              loading={saving}
              onClick={() => void handlePublish()}
            >
              发布新版本
            </Button>
          </Space>
        ) : (
          <Button onClick={onClose}>关闭</Button>
        )
      }
    >
      {editingTpl ? (
        <Flex vertical gap={14}>
          <Flex justify="space-between" align="center" wrap gap={8}>
            <Upload
              accept=".xlsx"
              showUploadList={false}
              beforeUpload={(f) => {
                void (async () => {
                  const targetBiz =
                    editingTpl.bizLine || bizLine || 'quark_account';
                  const res = await governanceApi.inspectGovernanceTemplate(
                    targetBiz,
                    editingTpl.kind,
                    f,
                  );
                  setTplFile(f);
                  setTplCols(res.columns.map((c) => withUid(c)));
                  message.success(`已读取工作簿首行 ${res.columns.length} 列`);
                })();
                return false;
              }}
            >
              <Button>上传空白 .xlsx 自动识别首行表头</Button>
            </Upload>
            <Space size={8}>
              <Button
                icon={<DownloadOutlined />}
                onClick={() => {
                  const targetBiz =
                    editingTpl.bizLine || bizLine || 'quark_account';
                  void downloadWithAuth(
                    `/api/governance/templates/${encodeURIComponent(targetBiz)}/${encodeURIComponent(editingTpl.kind)}/download`,
                    editingTpl.filename,
                  );
                }}
              >
                下载当前模板
              </Button>
              <Button
                icon={<PlusOutlined />}
                onClick={() => {
                  setTplFile(null);
                  setTplCols((prev) => [
                    ...prev,
                    withUid({ field: '', header: '' }),
                  ]);
                }}
              >
                添加列名
              </Button>
            </Space>
          </Flex>

          <Flex wrap gap={6} align="center">
            <Text type="secondary" style={{ fontSize: 12 }}>
              必填字段校验：
            </Text>
            {editingTpl.requiredFields.map((rf) => {
              const bound = tplCols.some((c) => c.field === rf);
              return (
                <Tag
                  key={rf}
                  color={bound ? 'success' : 'error'}
                  style={{ margin: 0 }}
                >
                  {rf}
                  {bound ? ' ✓' : ' (未绑定)'}
                </Tag>
              );
            })}
          </Flex>

          <Table<EditableTemplateColumn>
            bordered
            size="small"
            rowKey="_uid"
            pagination={false}
            dataSource={tplCols}
            columns={[
              {
                title: '序号',
                width: 56,
                align: 'center',
                render: (_, __, idx) => idx + 1,
              },
              {
                title: 'Excel 表头名称',
                render: (_, r, idx) => (
                  <Input
                    value={r.header}
                    placeholder="请输入列名"
                    onChange={(e) => {
                      const val = e.target.value;
                      setTplFile(null);
                      setTplCols((prev) =>
                        prev.map((item, i) =>
                          i === idx ? { ...item, header: val } : item,
                        ),
                      );
                    }}
                  />
                ),
              },
              {
                title: '绑定系统字段',
                width: 210,
                render: (_, r, idx) => {
                  const usedByOthers = new Set(
                    tplCols
                      .filter((_, i) => i !== idx)
                      .map((c) => c.field)
                      .filter(Boolean),
                  );
                  return (
                    <Select
                      style={{ width: '100%' }}
                      value={r.field}
                      onChange={(val) => {
                        setTplCols((prev) =>
                          prev.map((item, i) =>
                            i === idx ? { ...item, field: val } : item,
                          ),
                        );
                      }}
                      options={[
                        { label: '不绑定（忽略列）', value: '' },
                        ...editingTpl.systemFields.map((sf) => ({
                          label: editingTpl.requiredFields.includes(sf)
                            ? `${sf}（必填）`
                            : sf,
                          value: sf,
                          disabled: usedByOthers.has(sf),
                        })),
                      ]}
                    />
                  );
                },
              },
              {
                title: '列序 / 操作',
                width: 112,
                align: 'center',
                render: (_, __, idx) => (
                  <Space size={4}>
                    <Button
                      size="small"
                      type="text"
                      icon={<ArrowUpOutlined />}
                      disabled={idx === 0}
                      onClick={() => {
                        setTplFile(null);
                        setTplCols((prev) => {
                          if (idx <= 0) return prev;
                          const next = [...prev];
                          [next[idx - 1], next[idx]] = [
                            next[idx],
                            next[idx - 1],
                          ];
                          return next;
                        });
                      }}
                    />
                    <Button
                      size="small"
                      type="text"
                      icon={<ArrowDownOutlined />}
                      disabled={idx === tplCols.length - 1}
                      onClick={() => {
                        setTplFile(null);
                        setTplCols((prev) => {
                          if (idx >= prev.length - 1) return prev;
                          const next = [...prev];
                          [next[idx], next[idx + 1]] = [
                            next[idx + 1],
                            next[idx],
                          ];
                          return next;
                        });
                      }}
                    />
                    <Button
                      size="small"
                      type="text"
                      danger
                      icon={<DeleteOutlined />}
                      disabled={tplCols.length <= 1}
                      onClick={() => {
                        setTplFile(null);
                        setTplCols((prev) => prev.filter((_, i) => i !== idx));
                      }}
                    />
                  </Space>
                ),
              },
            ]}
          />
        </Flex>
      ) : projectTemplates.length === 0 ? (
        <Empty description="当前子项目暂无可配置模板" />
      ) : (
        <Flex vertical gap={12}>
          {projectTemplates.map((tpl) => {
            const cat = CATEGORY_LABEL[tpl.category || 'SUBMISSION'] || {
              label: '业务模板',
              color: 'default',
            };
            const targetBiz = tpl.bizLine || bizLine || 'quark_account';
            return (
              <Card
                key={`${targetBiz}-${tpl.kind}`}
                size="small"
                variant="outlined"
                style={{ borderRadius: 10 }}
              >
                <Flex
                  justify="space-between"
                  align="center"
                  wrap
                  gap={8}
                  style={{ marginBottom: 8 }}
                >
                  <Space size={8} align="center">
                    <Text strong style={{ fontSize: 13.5 }}>
                      {tpl.title}
                    </Text>
                    <Tag color={cat.color} style={{ margin: 0, fontSize: 11 }}>
                      {cat.label}
                    </Tag>
                    <Tag
                      color={tpl.version > 0 ? 'blue' : 'default'}
                      style={{ margin: 0, fontSize: 11 }}
                    >
                      {tpl.version > 0 ? `自定义 v${tpl.version}` : '系统默认'}
                    </Tag>
                  </Space>
                  <Space size={10}>
                    <a
                      onClick={() =>
                        void downloadWithAuth(
                          `/api/governance/templates/${encodeURIComponent(targetBiz)}/${encodeURIComponent(tpl.kind)}/download`,
                          tpl.filename,
                        )
                      }
                    >
                      下载
                    </a>
                    <a onClick={() => startEdit(tpl)}>配置映射</a>
                    {tpl.version > 0 && (
                      <Popconfirm
                        title={`确认将「${tpl.title}」恢复为默认模板？`}
                        onConfirm={async () => {
                          await governanceApi.resetGovernanceTemplate(
                            targetBiz,
                            tpl.kind,
                          );
                          message.success('已恢复默认模板');
                          await onSaved();
                        }}
                      >
                        <a>恢复默认</a>
                      </Popconfirm>
                    )}
                  </Space>
                </Flex>

                <Space size={[4, 4]} wrap>
                  {tpl.columns.map((c, idx) => (
                    <Tag
                      key={`${tpl.kind}-${c.header}-${c.field}`}
                      color={
                        tpl.requiredFields.includes(c.field)
                          ? 'geekblue'
                          : undefined
                      }
                      style={{ margin: 0, fontSize: 11.5 }}
                    >
                      {idx + 1}. {c.header}
                    </Tag>
                  ))}
                </Space>
              </Card>
            );
          })}
        </Flex>
      )}
    </Drawer>
  );
};
