import { CloudUploadOutlined } from '@ant-design/icons';
import {
  DrawerForm,
  ProFormSelect,
  ProFormSwitch,
  ProFormText,
  ProFormTextArea,
} from '@ant-design/pro-components';
import { useModel } from '@umijs/max';
import { Alert, App, Col, Form, Row, Space, Tag, Upload } from 'antd';
import React, { useMemo, useState } from 'react';
import {
  BIZ_SCOPE_ORDER,
  type ConcreteGovernanceBiz,
} from '@/pages/governance/components/GovernanceScopeBar';
import { BizProjectTreeSelect } from '@/pages/governance/suppliers/BizProjectTreeSelect';
import { aiCenterApi } from '@/services/manage/aiCenter';
import type {
  AiCapabilityKey,
  AiProjectConfigSummary,
  CenterMaterial,
  CenterSkill,
} from '@/services/manage/types';
import { AI_CAPABILITY_OPTIONS } from '../components/useAiCenterScope';

export const BUILTIN_TOOL_OPTIONS = [
  {
    value: 'search_ai_database',
    label: '检索 AI 知识库（自动引用关联与匹配文档）',
  },
  {
    value: 'run_skill_script',
    label: '执行包内脚本（隔离 Python / Node 沙箱运行）',
  },
  {
    value: 'query_business_snapshot',
    label: '查询授权业务实时快照（夸克/美团/京东只读）',
  },
  {
    value: 'generate_image',
    label: '生成 AI 图像（调用平台绘图网关 · 需项目开通图像能力）',
  },
  {
    value: 'generate_video',
    label: '生成 AI 视频（调用平台视频网关 · 需项目开通视频能力）',
  },
];

interface SkillFormValues extends Partial<CenterSkill> {
  pipPackagesText?: string;
  npmPackagesText?: string;
  systemBinsText?: string;
}

interface SkillFormDrawerProps {
  open: boolean;
  editing: CenterSkill | null;
  canManageGlobal: boolean;
  authorizedProjectKeys: ConcreteGovernanceBiz[];
  enabledProjectKeys: ConcreteGovernanceBiz[];
  projectConfigMap: Record<string, AiProjectConfigSummary>;
  materials: CenterMaterial[];
  onOpenChange: (open: boolean) => void;
  onSaved: () => Promise<void>;
}

const EXECUTABLE_SCRIPT_EXTS = new Set([
  '.py',
  '.js',
  '.mjs',
  '.cjs',
  '.sh',
  '.bash',
  '.zsh',
  '.rb',
  '.pl',
  '.ps1',
  '.bat',
  '.cmd',
]);

const ADMIN_ONLY_EXEC_SKILL_TIP =
  '包含可执行脚本或第三方依赖的 Skill 仅限超级管理员上传与维护';

function isExecutableScriptFile(fileName?: string): boolean {
  const lower = (fileName || '').trim().toLowerCase();
  const dotIdx = lower.lastIndexOf('.');
  if (dotIdx < 0) return false;
  return EXECUTABLE_SCRIPT_EXTS.has(lower.slice(dotIdx));
}

function splitPkgText(raw?: string): string[] {
  if (!raw?.trim()) return [];
  return raw
    .split(/[\n,，;；]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

export const SkillFormDrawer: React.FC<SkillFormDrawerProps> = ({
  open,
  editing,
  canManageGlobal,
  authorizedProjectKeys,
  enabledProjectKeys,
  projectConfigMap,
  materials,
  onOpenChange,
  onSaved,
}) => {
  const { message } = App.useApp();
  const { initialState } = useModel('@@initialState');
  const currentUser = initialState?.currentUser as
    | (API.CurrentUser & { role?: string })
    | undefined;
  const currentRole = currentUser?.role || currentUser?.access || '';
  const isAdmin =
    currentRole !== '' ? currentRole === 'admin' : Boolean(canManageGlobal);
  const [form] = Form.useForm<SkillFormValues>();
  const [selectedFile, setSelectedFile] = useState<File | null>(null);

  const builtinToolOptions = useMemo(
    () =>
      BUILTIN_TOOL_OPTIONS.map((opt) => {
        if (opt.value === 'run_skill_script' && !isAdmin) {
          return {
            ...opt,
            disabled: true,
            label: '执行包内脚本（仅超级管理员可配置）',
          };
        }
        return opt;
      }),
    [isAdmin],
  );

  const watchedScopeType = Form.useWatch('scopeType', form);
  const watchedProjectKeys = Form.useWatch('projectKeys', form);

  const availableProjects = useMemo<ConcreteGovernanceBiz[]>(() => {
    const allowedSet = new Set<string>(authorizedProjectKeys);
    const merged = new Set<string>(enabledProjectKeys);
    for (const pk of editing?.projectKeys || []) {
      if (allowedSet.has(pk)) {
        merged.add(pk);
      }
    }
    return BIZ_SCOPE_ORDER.filter((pk) => merged.has(pk));
  }, [authorizedProjectKeys, enabledProjectKeys, editing]);

  const scopedMaterialOptions = useMemo(() => {
    const st =
      watchedScopeType ||
      editing?.scopeType ||
      (canManageGlobal ? 'global' : 'project');
    const selectedProjects = Array.isArray(watchedProjectKeys)
      ? watchedProjectKeys
      : editing?.projectKeys || [];

    return materials
      .filter((m) => {
        if (m.scopeType === 'global') return true;
        if (st === 'global') return true;
        return m.projectKeys?.some((pk) => selectedProjects.includes(pk));
      })
      .map((m) => ({
        value: m.id,
        label: `[${m.assetCode || m.id}] ${m.title} · ${m.bizScope}`,
      }));
  }, [
    materials,
    watchedScopeType,
    watchedProjectKeys,
    editing,
    canManageGlobal,
  ]);

  // 计算当前选中项目已开通的能力交集/并集提示
  const selectedProjectsCapSet = useMemo(() => {
    const selected = Array.isArray(watchedProjectKeys)
      ? watchedProjectKeys
      : editing?.projectKeys || [];
    const set = new Set<AiCapabilityKey>();
    for (const pk of selected) {
      const cfg = projectConfigMap[pk];
      if (cfg?.aiEnabled) {
        for (const cap of cfg.aiCapabilities || []) {
          set.add(cap);
        }
      }
    }
    return set;
  }, [watchedProjectKeys, editing, projectConfigMap]);

  const capabilityOptions = useMemo(() => {
    const isProj = watchedScopeType === 'project';
    const hasPickedProj =
      Array.isArray(watchedProjectKeys) && watchedProjectKeys.length > 0;
    return AI_CAPABILITY_OPTIONS.map((opt) => {
      const unlocked =
        !isProj || !hasPickedProj || selectedProjectsCapSet.has(opt.value);
      return {
        value: opt.value,
        label: (
          <Space size={6}>
            {opt.icon}
            <span>{opt.label}</span>
            {!unlocked && (
              <Tag color="warning" style={{ margin: 0, fontSize: 11 }}>
                所选项目暂未开通
              </Tag>
            )}
          </Space>
        ),
      };
    });
  }, [watchedScopeType, watchedProjectKeys, selectedProjectsCapSet]);

  const initialValues = useMemo<SkillFormValues>(() => {
    if (!editing) {
      return {
        scopeType: canManageGlobal ? 'global' : 'project',
        projectKeys: canManageGlobal ? [] : enabledProjectKeys.slice(0, 1),
        version: 'v1.0.0',
        enabled: true,
        autoInvoke: true,
        builtinTools: ['search_ai_database'],
        capabilities: ['multimodal', 'skill_agent', 'ai_databank'],
        linkedMaterialIds: [],
      };
    }
    const pip = (editing.requiredTools || [])
      .filter((t) => t.kind === 'pip')
      .map((t) => t.name)
      .join(', ');
    const npm = (editing.requiredTools || [])
      .filter((t) => t.kind === 'npm')
      .map((t) => t.name)
      .join(', ');
    const bins = (editing.requiredTools || [])
      .filter((t) => t.kind === 'bin')
      .map((t) => t.name)
      .join(', ');
    return {
      ...editing,
      capabilities: editing.capabilities?.length
        ? editing.capabilities
        : ['multimodal'],
      pipPackagesText: pip,
      npmPackagesText: npm,
      systemBinsText: bins,
    };
  }, [editing, canManageGlobal, enabledProjectKeys]);

  return (
    <DrawerForm<SkillFormValues>
      key={editing ? `edit-${editing.id}` : `new-${open}`}
      form={form}
      title={editing ? `更新 Skill：${editing.name}` : '上传或创建 Skill 技能'}
      open={open}
      onOpenChange={(v) => {
        if (!v) setSelectedFile(null);
        onOpenChange(v);
      }}
      width={720}
      drawerProps={{ destroyOnHidden: true }}
      initialValues={initialValues}
      onFinish={async (values) => {
        if (!editing && !selectedFile && !values.promptContent?.trim()) {
          message.error('请上传技能包文件（.zip / SKILL.md）或填写指令内容');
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
        if (!isAdmin) {
          const hasRunScriptTool = (values.builtinTools || []).some(
            (t) => t.trim().toLowerCase() === 'run_skill_script',
          );
          const hasPackages =
            splitPkgText(values.pipPackagesText).length > 0 ||
            splitPkgText(values.npmPackagesText).length > 0 ||
            splitPkgText(values.systemBinsText).length > 0;
          if (
            hasRunScriptTool ||
            hasPackages ||
            (selectedFile && isExecutableScriptFile(selectedFile.name))
          ) {
            message.error(ADMIN_ONLY_EXEC_SKILL_TIP);
            return false;
          }
        }
        const saved = await aiCenterApi.saveSkill(
          {
            ...editing,
            ...values,
            scopeType,
            projectKeys,
            pipPackages: isAdmin ? splitPkgText(values.pipPackagesText) : [],
            npmPackages: isAdmin ? splitPkgText(values.npmPackagesText) : [],
            systemBins: isAdmin ? splitPkgText(values.systemBinsText) : [],
          },
          selectedFile,
        );
        message.success(
          saved?.envStatus === 'installing'
            ? 'Skill 已保存，正在后台自动配置服务器隔离工具环境'
            : 'Skill 已持久化保存',
        );
        setSelectedFile(null);
        await onSaved();
        return true;
      }}
    >
      <div style={{ marginBottom: 14 }}>
        <div style={{ fontWeight: 500, marginBottom: 6 }}>
          {isAdmin
            ? '上传技能包（支持含 SKILL.md、scripts/、requirements.txt、package.json 的 .zip 压缩包或单文件）'
            : '上传技能文档包（支持 SKILL.md、纯文本/JSON 资料或不含可执行脚本与第三方依赖的 .zip 压缩包）'}
        </div>
        <Upload.Dragger
          accept={
            isAdmin
              ? '.zip,.md,.txt,.py,.js,.ts,.json,.yaml,.yml'
              : '.zip,.md,.txt,.json,.yaml,.yml'
          }
          maxCount={1}
          fileList={
            selectedFile
              ? [{ uid: '-1', name: selectedFile.name, status: 'done' }]
              : []
          }
          onChange={() => {}}
          onRemove={() => setSelectedFile(null)}
          beforeUpload={(file) => {
            if (!isAdmin && isExecutableScriptFile(file.name)) {
              message.error(ADMIN_ONLY_EXEC_SKILL_TIP);
              return Upload.LIST_IGNORE;
            }
            setSelectedFile(file);
            return false;
          }}
        >
          <p className="ant-upload-drag-icon">
            <CloudUploadOutlined />
          </p>
          <p className="ant-upload-text">
            {isAdmin
              ? '点击或拖拽 .zip 技能目录压缩包 / SKILL.md（自动识别触发条件与工具依赖并在服务器装配）'
              : '点击或拖拽纯提示词 SKILL.md / 文档型 .zip 压缩包（仅超级管理员可上传含脚本或依赖包的 Skill）'}
          </p>
        </Upload.Dragger>
      </div>

      {(!canManageGlobal || !isAdmin) && (
        <Alert
          type="info"
          showIcon
          style={{ marginBottom: 14 }}
          title="项目作用域与可执行脚本安全限制"
          description="业务线负责人可正常创建与维护本业务已开启 AI 项目的纯提示词 Markdown 类 Skill；包含可执行脚本、包内脚本执行（run_skill_script）或 Python/NPM/系统 CLI 依赖包的 Skill 仅限超级管理员上传与维护。"
        />
      )}

      <Row gutter={16}>
        <Col span={10}>
          <ProFormSelect
            name="scopeType"
            label="适用范围与 C 端开放策略"
            options={[
              {
                label: '全局开放（全员及 C 端创作工具可直接调用）',
                value: 'global',
                disabled: !canManageGlobal,
              },
              {
                label: '指定业务项目（仅授权项目成员可见）',
                value: 'project',
              },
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
                availableProjects={availableProjects}
                placeholder="下拉展开业务线并勾选子项目（可多选）"
              />
            </Form.Item>
          )}
        </Col>
      </Row>

      <Row gutter={16}>
        <Col span={11}>
          <ProFormText
            name="name"
            label="Skill 名称（上传 SKILL.md 可留空自动提取）"
          />
        </Col>
        <Col span={7}>
          <ProFormText name="skillCode" label="唯一编码（可自动生成）" />
        </Col>
        <Col span={3}>
          <ProFormText
            name="version"
            label="版本"
            rules={[{ required: true }]}
          />
        </Col>
        <Col span={3}>
          <ProFormSwitch name="enabled" label="启用" />
        </Col>
      </Row>

      <ProFormSelect
        name="capabilities"
        label="涉及的 AI 能力（可多选，需与归属项目已开通能力匹配）"
        mode="multiple"
        options={capabilityOptions}
        placeholder="请选择该 Skill 涉及的 AI 能力，例如：文本审核与改写 + AI 视频生成"
        fieldProps={{ popupMatchSelectWidth: false }}
      />

      <Row gutter={16}>
        <Col span={18}>
          <ProFormTextArea
            name="triggerDesc"
            label="自动调用触发条件（供内部小 Agent 自动意图路由识别何时启用本 Skill）"
            placeholder="例如：当需要审核京东图文内容合规性、检查违禁词或按京东规范改写标题时自动激活"
            fieldProps={{ rows: 2 }}
          />
        </Col>
        <Col span={6}>
          <ProFormSwitch
            name="autoInvoke"
            label="允许自动调用"
            tooltip="开启后，内部小 Agent 可根据用户指令自动路由并加载本 Skill"
          />
        </Col>
      </Row>

      <ProFormSelect
        name="linkedMaterialIds"
        label="联动 AI 知识库（激活本 Skill 时自动注入相关 SOP 规范与参考样本）"
        mode="multiple"
        options={scopedMaterialOptions}
        placeholder="可下拉勾选需要与本技能强联动的 AI 知识库文档"
        fieldProps={{ showSearch: true, optionFilterProp: 'label' }}
      />

      <ProFormSelect
        name="builtinTools"
        label="授权使用的平台内置 Tools（可多选）"
        mode="multiple"
        options={builtinToolOptions}
        tooltip={!isAdmin ? ADMIN_ONLY_EXEC_SKILL_TIP : undefined}
        placeholder="选择允许该 Skill 在运行中调用的内置工具"
      />

      <Row gutter={12}>
        <Col span={8}>
          <ProFormTextArea
            name="pipPackagesText"
            label="Python 依赖包（自动创建独立 venv 安装）"
            disabled={!isAdmin}
            tooltip={!isAdmin ? ADMIN_ONLY_EXEC_SKILL_TIP : undefined}
            placeholder={
              isAdmin ? '例如：openpyxl, requests' : '仅超级管理员可配置'
            }
            fieldProps={{ rows: 2 }}
          />
        </Col>
        <Col span={8}>
          <ProFormTextArea
            name="npmPackagesText"
            label="NPM 依赖包（自动安装到隔离目录）"
            disabled={!isAdmin}
            tooltip={!isAdmin ? ADMIN_ONLY_EXEC_SKILL_TIP : undefined}
            placeholder={isAdmin ? '例如：xlsx, marked' : '仅超级管理员可配置'}
            fieldProps={{ rows: 2 }}
          />
        </Col>
        <Col span={8}>
          <ProFormTextArea
            name="systemBinsText"
            label="服务器系统 CLI 工具探测"
            disabled={!isAdmin}
            tooltip={!isAdmin ? ADMIN_ONLY_EXEC_SKILL_TIP : undefined}
            placeholder={
              isAdmin ? '例如：ffmpeg, pdftoppm' : '仅超级管理员可配置'
            }
            fieldProps={{ rows: 2 }}
          />
        </Col>
      </Row>

      <ProFormTextArea
        name="description"
        label="职责说明（简短摘要，可由 SKILL.md 自动提取）"
        fieldProps={{ rows: 2 }}
      />
      <ProFormTextArea
        name="promptContent"
        label="SKILL.md 核心指令内容"
        fieldProps={{ rows: 9, style: { fontFamily: 'monospace' } }}
      />
    </DrawerForm>
  );
};
