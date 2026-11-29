import { request } from '@umijs/max';
import { type ApiRes, unwrap, postFormData } from './transport';
import type {
  AgentRunRequest,
  AgentRunResponse,
  AiProjectConfigSummary,
  AiRuntimeInfo,
  BizProjectRegistryItem,
  BuiltinPlatformSkill,
  CenterMaterial,
  CenterSkill,
  ProjectAiMediaConfig,
} from './types';

export const aiCenterApi = {
  // 3. AI效能中心（Skill技能、AI数据库、Tools自动装配、项目AI能力矩阵与内部小Agent）
  listAiProjects: () =>
    unwrap(request<ApiRes<AiProjectConfigSummary[]>>('/api/datacenter/projects')),
  updateAiProject: (
    projectKey: string,
    data: {
      aiEnabled: boolean;
      aiCapabilities: string[];
      aiConfig?: ProjectAiMediaConfig;
      aiRemark?: string;
    },
  ) =>
    unwrap(
      request<ApiRes<BizProjectRegistryItem>>(
        `/api/datacenter/projects/${encodeURIComponent(projectKey)}`,
        { method: 'PUT', data },
      ),
    ),
  listSkills: () =>
    unwrap(request<ApiRes<CenterSkill[]>>('/api/datacenter/skills')),
  listBuiltinSkills: () =>
    unwrap(
      request<ApiRes<BuiltinPlatformSkill[]>>('/api/datacenter/builtin-skills'),
    ),
  toggleBuiltinSkill: (id: string, enabled: boolean) =>
    unwrap(
      request<ApiRes<{ id: string; enabled: boolean }>>(
        `/api/datacenter/builtin-skills/${encodeURIComponent(id)}/enabled`,
        { method: 'PUT', data: { enabled } },
      ),
    ),
  saveSkill: (
    payload: Partial<CenterSkill> & {
      pipPackages?: string[];
      npmPackages?: string[];
      systemBins?: string[];
    },
    file?: File | null,
  ) => {
    if (file) {
      const fd = new FormData();
      if (payload.skillCode) fd.append('skillCode', payload.skillCode);
      if (payload.name) fd.append('name', payload.name);
      if (payload.scopeType) fd.append('scopeType', payload.scopeType);
      if (payload.projectKeys?.length) {
        fd.append('projectKeys', JSON.stringify(payload.projectKeys));
      }
      if (payload.bizScope) fd.append('bizScope', payload.bizScope);
      if (payload.version) fd.append('version', payload.version);
      if (payload.description) fd.append('description', payload.description);
      if (payload.triggerDesc) fd.append('triggerDesc', payload.triggerDesc);
      fd.append('autoInvoke', String(payload.autoInvoke !== false));
      if (payload.promptContent) {
        fd.append('promptContent', payload.promptContent);
      }
      if (payload.linkedMaterialIds) {
        fd.append(
          'linkedMaterialIds',
          JSON.stringify(payload.linkedMaterialIds),
        );
      }
      if (payload.builtinTools) {
        fd.append('builtinTools', JSON.stringify(payload.builtinTools));
      }
      if (payload.capabilities) {
        fd.append('capabilities', JSON.stringify(payload.capabilities));
      }
      if (payload.pipPackages) {
        fd.append('pipPackages', JSON.stringify(payload.pipPackages));
      }
      if (payload.npmPackages) {
        fd.append('npmPackages', JSON.stringify(payload.npmPackages));
      }
      if (payload.systemBins) {
        fd.append('systemBins', JSON.stringify(payload.systemBins));
      }
      fd.append('enabled', String(payload.enabled !== false));
      fd.append('file', file);
      return postFormData<CenterSkill>(
        payload.id
          ? `/api/datacenter/skills/${payload.id}`
          : '/api/datacenter/skills',
        fd,
        payload.id ? 'PUT' : 'POST',
      );
    }
    return unwrap(
      request<ApiRes<CenterSkill>>(
        payload.id
          ? `/api/datacenter/skills/${payload.id}`
          : '/api/datacenter/skills',
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    );
  },
  provisionSkill: (id: number) =>
    unwrap(
      request<ApiRes<CenterSkill>>(`/api/datacenter/skills/${id}/provision`, {
        method: 'POST',
      }),
    ),
  readSkillFile: (id: number, path: string) =>
    unwrap(
      request<ApiRes<{ binary: boolean; size: number; content: string }>>(
        `/api/datacenter/skills/${id}/file`,
        { params: { path } },
      ),
    ),
  deleteSkill: (id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/datacenter/skills/${id}`, {
        method: 'DELETE',
      }),
    ),

  listMaterials: () =>
    unwrap(request<ApiRes<CenterMaterial[]>>('/api/datacenter/materials')),
  saveMaterial: (payload: Partial<CenterMaterial>, file?: File | null) => {
    if (file) {
      const fd = new FormData();
      if (payload.assetCode) fd.append('assetCode', payload.assetCode);
      if (payload.title) fd.append('title', payload.title);
      if (payload.scopeType) fd.append('scopeType', payload.scopeType);
      if (payload.projectKeys?.length) {
        fd.append('projectKeys', JSON.stringify(payload.projectKeys));
      }
      if (payload.bizScope) fd.append('bizScope', payload.bizScope);
      if (payload.category) fd.append('category', payload.category);
      if (payload.tags) fd.append('tags', payload.tags);
      if (payload.summary) fd.append('summary', payload.summary);
      if (payload.content) fd.append('content', payload.content);
      fd.append('file', file);
      return postFormData<CenterMaterial>(
        payload.id
          ? `/api/datacenter/materials/${payload.id}`
          : '/api/datacenter/materials',
        fd,
        payload.id ? 'PUT' : 'POST',
      );
    }
    return unwrap(
      request<ApiRes<CenterMaterial>>(
        payload.id
          ? `/api/datacenter/materials/${payload.id}`
          : '/api/datacenter/materials',
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    );
  },
  deleteMaterial: (id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/datacenter/materials/${id}`, {
        method: 'DELETE',
      }),
    ),

  getAiRuntimeInfo: () =>
    unwrap(request<ApiRes<AiRuntimeInfo>>('/api/datacenter/runtime-info')),
  runInternalAgent: (payload: AgentRunRequest) =>
    unwrap(
      request<ApiRes<AgentRunResponse>>('/api/datacenter/agent/run', {
        method: 'POST',
        data: payload,
      }),
    ),
};
