import type { CanvasNode, CanvasProject } from './types';

const retiredSalesId = 'canvas-proj-70fc9c00-d162-423f-b5bf-4d6be5860b0c';
const legacyCommerceVideoId = 'canvas-proj-0ce0a1ff-d832-4e8c-bdbc-4958e0173073';
const basicFields = new Set(['id', 'title', 'nodes', 'createdAt', 'updatedAt', 'draft']);
const originalFields = new Set([...basicFields, 'thumbnail', 'subtitle']);

export function isRetiredCommerceDemoId(id: string) {
  return id === retiredSalesId || id === legacyCommerceVideoId;
}

/** 两个退役的电商占位项目只有在保留原名称且没有编辑内容时才从列表隐藏。 */
export function isUnusedCommerceDemo(project: CanvasProject) {
  if (!isRetiredCommerceDemoId(project.id)) return false;
  const originalTitle = project.title === '电商视频' ||
    (project.id === legacyCommerceVideoId && project.title === '视频复刻');
  return originalTitle && Number.isFinite(project.createdAt) && project.createdAt === project.updatedAt && project.nodes.length === 0 &&
    Object.entries(project).every(([key, value]) => value === undefined || basicFields.has(key));
}

const oldImageUrl = (photo: string) => `https://images.unsplash.com/photo-${photo}?w=800&auto=format&fit=crop&q=80`;
const legacyPresets = new Map<string, { days: number; nodes: Omit<CanvasNode, 'createdAt'>[] }>([
  ['project-preset-1', { days: 1, nodes: [
    { id: 'node-1', type: 'image', title: '魔幻角色多视角分镜', imageUrl: oldImageUrl('1618005182384-a83a8bd57fbe'),
      x: 100, y: 120, width: 320, height: 240 },
    { id: 'node-2', type: 'note', title: '分镜灵感便签', content: '主色调以深邃星光与晨曦微金为主，强调景深层级与人物表情生动度。',
      x: 460, y: 120, width: 260, height: 180 },
  ] }],
  ['project-preset-2', { days: 2, nodes: [
    { id: 'node-3', type: 'image', title: '三视图设定稿', imageUrl: oldImageUrl('1579783900882-c0d3dad7b119'),
      x: 140, y: 100, width: 380, height: 260 },
  ] }],
]);

/** 按早期模板的字段与节点布局识别原始样例，保留重新画线、更换封面或修改过节点的作品。 */
export function isUnusedLegacyPreset(project: CanvasProject) {
  const preset = legacyPresets.get(project.id);
  if (!preset || project.title !== '未命名项目' || project.nodes.length !== preset.nodes.length) return false;
  if (Object.entries(project).some(([key, value]) => value !== undefined && !originalFields.has(key))) return false;
  const ageMatches = Math.abs(project.updatedAt - project.createdAt - preset.days * 86400000) <= 1;
  if (!ageMatches || project.thumbnail !== preset.nodes[0].imageUrl || project.subtitle !== '画布 · 1天前修改') return false;
  return project.nodes.every((node, index) => {
    const fields = Object.entries(preset.nodes[index]);
    return Object.keys(node).filter(key => key !== 'createdAt').length === fields.length &&
      fields.every(([key, value]) => node[key as keyof CanvasNode] === value);
  });
}
