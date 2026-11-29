import { z } from 'zod';

const assistantIdSchema = z.string().trim().min(1).max(255);

const assistantAttachmentSchema = z.object({
  type: z.enum(['image', 'video', 'document']),
  url: z.string().max(12_000_000).optional(),
  name: z.string().max(1024).optional(),
  extractedText: z.string().max(100_000).optional(),
}).passthrough();

export const assistantMessageSchema = z.object({
  role: z.enum(['user', 'assistant', 'system']),
  content: z.string().max(100_000),
  attachments: z.array(assistantAttachmentSchema).max(50).optional(),
}).passthrough();

const workspaceNodeSchema = z.object({
  id: assistantIdSchema.optional(),
  type: z.string().max(40),
  title: z.string().max(160).optional(),
  role: z.string().max(40).optional(),
  status: z.string().max(40).optional(),
});

const canvasWorkflowKindSchema = z.enum(['poster', 'workshop', 'sales']);
export type CanvasWorkflowKind = z.infer<typeof canvasWorkflowKindSchema>;

const canvasWorkflowStageSchema = z.enum([
  'single',
  'batch_import_and_run',
  'batch_preflight',
  'batch_generate',
  'batch_retry_failed',
  'all',
  'scene',
  'copy',
  'video',
  'spoken',
]);
export type CanvasWorkflowStage = z.infer<typeof canvasWorkflowStageSchema>;

const canvasWorkflowStagedBatchSchema = z.object({
  id: assistantIdSchema,
  name: z.string().max(200),
  sourceKind: z.enum(['folder', 'spreadsheet']),
  count: z.number().int().min(1).max(500),
  ratioMode: z.enum(['follow_sheet', '3:4', '4:3']),
});

const canvasWorkflowBatchSummarySchema = z.object({
  name: z.string().max(200),
  total: z.number().int().min(1).max(500),
  completed: z.number().int().min(0).max(500),
  failed: z.number().int().min(0).max(500),
  preflighted: z.number().int().min(0).max(500),
  running: z.boolean(),
});

const canvasWorkflowBatchRowSchema = z.object({
  row: z.number().int().min(1).max(500),
  title: z.string().max(200),
  ratio: z.enum(['3:4', '4:3']),
  status: z.enum(['pending', 'preflighted', 'generating', 'completed', 'failed']),
  layout: z.string().max(32).optional(),
  error: z.string().max(300).optional(),
});

export const workspaceSnapshotSchema = z.object({
  /** 非引用节点仅传摘要；显式引用的文本单独截取，媒体经附件通道传输。 */
  workspaceType: z.enum(['canvas', 'workshop', 'generate', 'assets', 'home', 'other']).optional(),
  projectId: assistantIdSchema.optional(),
  title: z.string().max(160).optional(),
  summary: z.string().max(1_200).optional(),
  nodeCount: z.number().int().min(0).max(10_000).optional(),
  nodeTypes: z.record(z.string(), z.number().int().min(0).max(10_000)).optional(),
  nodes: z.array(workspaceNodeSchema).max(12).optional(),
  references: z.array(workspaceNodeSchema.extend({
    id: assistantIdSchema,
    mentionName: z.string().regex(/^节点[1-9]\d{0,2}$/),
    text: z.string().max(3_000).optional(),
    mediaType: z.enum(['image', 'video']).optional(),
  })).max(8).optional(),
  connections: z.array(z.object({ from: assistantIdSchema, to: assistantIdSchema })).max(24).optional(),
  production: z.object({
    aspect: z.string().max(16).optional(),
    shotCount: z.number().int().min(0).max(1_000).optional(),
  }).optional(),
  /** 画布内置工作流的就绪状态；模型与画幅由用户在界面选择，助手只能调度。 */
  workflow: z.object({
    kind: canvasWorkflowKindSchema,
    ready: z.boolean(),
    running: z.boolean(),
    ratio: z.string().max(16).optional(),
    hasProduct: z.boolean(),
    hasStyle: z.boolean().optional(),
    hasBrief: z.boolean().optional(),
    copyReady: z.boolean().optional(),
    spokenReady: z.boolean().optional(),
    title: z.string().max(200).optional(),
    brief: z.string().max(1_000).optional(),
    textModel: z.string().max(200).optional(),
    imageModel: z.string().max(200).optional(),
    videoModel: z.string().max(200).optional(),
    speechModel: z.string().max(200).optional(),
    stagedBatch: canvasWorkflowStagedBatchSchema.optional(),
    batch: canvasWorkflowBatchSummarySchema.optional(),
    batchRows: z.array(canvasWorkflowBatchRowSchema).max(500).optional(),
  }).optional(),
}).optional();

/** 助手调度画布工作流：只传用户意图与素材序号，提示词由工作流内的技能节点撰写。 */
export const canvasWorkflowActionSchema = z.object({
  action: z.literal('run_canvas_workflow'),
  projectId: assistantIdSchema,
  operationId: assistantIdSchema,
  kind: canvasWorkflowKindSchema,
  stage: canvasWorkflowStageSchema,
  title: z.string().max(200).optional().default(''),
  brief: z.string().max(2_000).optional(),
  note: z.string().max(1_000).optional(),
  productImage: z.number().int().min(1).max(50).optional(),
  styleImage: z.number().int().min(1).max(50).optional(),
  clearStyle: z.boolean().optional(),
  ratio: z.enum(['3:4', '1:1']).optional(),
  stagedBatchId: assistantIdSchema.optional(),
  folderRatio: z.enum(['3:4', '4:3']).optional(),
});

export type CanvasWorkflowAction = z.infer<typeof canvasWorkflowActionSchema>;

const canvasFrameReferencesSchema = z.object({
  firstNodeId: assistantIdSchema,
  lastNodeId: assistantIdSchema,
}).refine(frames => frames.firstNodeId !== frames.lastNodeId, '首帧和尾帧须引用不同的图片节点');

export type CanvasFrameReferences = z.infer<typeof canvasFrameReferencesSchema>;

export const canvasDraftActionSchema = z.object({
  action: z.literal('apply_canvas_drafts'),
  projectId: assistantIdSchema,
  operationId: assistantIdSchema,
  nodes: z.array(z.object({
    kind: z.enum(['text', 'image', 'video']),
    title: z.string().trim().min(1).max(100),
    text: z.string().trim().min(1).max(8_000),
    referenceIds: z.array(assistantIdSchema).max(8).optional(),
    frameReferences: canvasFrameReferencesSchema.optional(),
  }).refine(node => !node.frameReferences || node.kind === 'video', '首尾帧只能用于视频草稿')).min(1).max(8),
});

export type CanvasDraftAction = z.infer<typeof canvasDraftActionSchema>;

const generationBatchSchema = z.object({
  sourceId: assistantIdSchema,
  entries: z.array(z.object({
    id: assistantIdSchema,
    title: z.string().max(160),
    mediaType: z.enum(['image', 'video']),
  })).max(30).refine((entries) => new Set(entries.map((entry) => entry.id)).size === entries.length, '批量条目 ID 不能重复'),
});

export const clientContextSchema = z.object({
  /** 本轮客户端可提交清单；正文中的提示词或编号不能代替此清单。 */
  generationBatches: z.array(generationBatchSchema).max(8).refine(
    (batches) => new Set(batches.map((batch) => batch.sourceId)).size === batches.length,
    '批量来源 ID 不能重复',
  ).optional(),
  currentView: z.string().optional(),
  surface: z.literal('creation').optional(),
  workshopStep: z.number().optional(),
  productTitle: z.string().optional(),
  productItemId: z.string().optional(),
  selectedArchId: z.string().optional(),
  workshopMode: z.string().optional(),
  assetLibraryTab: z.string().optional(),
  assetLibraryKeyword: z.string().optional(),
  workspaceSnapshot: workspaceSnapshotSchema,
});

export type ClientContext = z.infer<typeof clientContextSchema>;
export type WorkspaceSnapshot = z.infer<typeof workspaceSnapshotSchema>;

const skillLibraryVersionSchema = z.string().min(1);
const assistantSkillContentSchema = z.object({
  id: z.string().min(1), name: z.string().min(1), description: z.string().default(''), prompt: z.string().min(1),
  libraryVersion: skillLibraryVersionSchema, isFavorite: z.boolean().optional(),
  files: z.array(z.object({ path: z.string(), content: z.string() })).optional(),
  tools: z.array(z.string()).optional(),
}).passthrough();

const workshopSkillContentSchema = z.object({
  id: z.string().min(1), name: z.string(), category: z.string(), promptSnippet: z.string(),
  libraryVersion: skillLibraryVersionSchema, isFavorite: z.boolean().optional(), isOfficial: z.boolean().optional(),
  desc: z.string().nullable().optional(), coverUrl: z.string().nullable().optional(),
  sampleImages: z.union([z.string(), z.array(z.string())]).nullable().optional(),
}).passthrough();

export const skillLibraryResponseSchema = z.object({
  success: z.literal(true),
  skills: z.array(z.discriminatedUnion('kind', [
    z.object({ kind: z.literal('assistant'), content: assistantSkillContentSchema }),
    z.object({ kind: z.literal('workshop'), content: workshopSkillContentSchema }),
  ])),
  hiddenOfficialRecipes: z.array(z.object({ id: z.string(), name: z.string() })),
  disabledBuiltinIds: z.array(z.string()).optional(),
  canManagePlatformSkills: z.boolean().optional(),
});

export const savedSkillResponseSchema = z.object({ success: z.literal(true), skill: assistantSkillContentSchema });
