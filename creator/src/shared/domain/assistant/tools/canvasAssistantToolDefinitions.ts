import type { ToolApprovalPolicy, ToolScope } from '../types';

export const generationBatchTool = {
  type: 'function' as const,
  function: {
    name: 'trigger_generate_batch',
    description: '仅在用户明确要求生成图片或视频时，请求客户端批量提交本轮 clientContext.generationBatches 清单中的条目。sourceId 和 entryIds 必须来自同一清单，不能从模型正文或任意提示词创建条目；写提示词、整理方案不代表生成授权。每次 1–30 条，重复 ID 将去重。只返回提交请求，客户端校验后执行；不得声称已经提交成功或生成成功。仍须遵守当前技能工具权限。',
    parameters: {
      type: 'object',
      properties: {
        sourceId: { type: 'string', minLength: 1, maxLength: 255, description: '本轮客户端清单中的来源 ID' },
        entryIds: {
          type: 'array', minItems: 1, maxItems: 30,
          items: { type: 'string', minLength: 1, maxLength: 255 },
          description: '同一来源内的条目 ID，按提交顺序排列，重复项去重',
        },
      },
      required: ['sourceId', 'entryIds'],
      additionalProperties: false,
    },
  },
};

export const canvasDraftTool = {
  type: 'function' as const,
  function: {
    name: 'prepare_canvas_drafts',
    description: '用户要求画布节点、拆分镜或批量媒体时调用一次。每个镜头或媒体输出单独一项，包含完整、可独立执行的提示词，分镜默认 image，明确要求视频则用 video。referenceIds 只能填写本轮实际使用的画布节点真实 id。草稿供用户预览，可加入画布或确认并行生成，调用此工具只准备清单。',
    parameters: {
      type: 'object', additionalProperties: false,
      properties: {
        nodes: { type: 'array', minItems: 1, maxItems: 8, items: {
          type: 'object', additionalProperties: false,
          properties: {
            kind: { type: 'string', enum: ['text', 'image', 'video'] },
            title: { type: 'string', minLength: 1, maxLength: 100 },
            text: { type: 'string', minLength: 1, maxLength: 8000, description: '节点正文或完整的生成提示词。用户指定的画幅、时长写在对应项内。' },
            referenceIds: { type: 'array', maxItems: 8, items: { type: 'string', minLength: 1, maxLength: 255 } },
            frameReferences: {
              type: 'object', additionalProperties: false,
              description: '仅用于首尾帧视频。填写本轮引用的两张图片节点的真实 ID。用户指定角色时按指定角色填写；用户只说用两张图作首尾帧时，按消息中的 @ 出现顺序。其他上下文节点放在 referenceIds。',
              properties: {
                firstNodeId: { type: 'string', minLength: 1, maxLength: 255 },
                lastNodeId: { type: 'string', minLength: 1, maxLength: 255 },
              },
              required: ['firstNodeId', 'lastNodeId'],
            },
          },
          required: ['kind', 'title', 'text'],
        } },
      },
      required: ['nodes'],
    },
  },
};

export const canvasWorkflowTool = {
  type: 'function' as const,
  function: {
    name: 'run_canvas_workflow',
    description: '仅当本轮画布快照含 workflow（商品封面 poster、商品图文 workshop、商品短片 sales）且用户要求执行、重做或批量制作时调用，每轮最多一次。只转达用户意图、事实与素材序号：不要自己撰写最终绘图或分镜提示词，提示词一律由工作流内的技能/文本节点构建并自动驱动下游节点。图片用本条用户消息中的图片序号（从 1 开始，按发送顺序）；不填 productImage 则沿用工作流现有商品图。模型由用户在画布节点选择，不可指定。返回只表示已交给工作流执行，不代表已生成成功。',
    parameters: {
      type: 'object', additionalProperties: false,
      properties: {
        stage: {
          type: 'string',
          enum: [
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
          ],
          description: '执行阶段：封面(poster)用 single / batch_import_and_run / batch_preflight / batch_generate / batch_retry_failed；图文(workshop)用 all(场景图+文案) / scene / copy；短片(sales)用 video(分镜+首帧+视频，默认) / all(含独立旁白) / spoken(仅旁白)',
        },
        title: { type: 'string', maxLength: 200, description: '封面主标题（poster 单张时填写，照用户原文；要求无字封面时传空字符串）' },
        brief: { type: 'string', maxLength: 2000, description: '商品名称、已核实卖点、受众、时长或创作要求（workshop / sales 必填或沿用已有节点）' },
        note: { type: 'string', maxLength: 1000, description: '用户本次补充要求，如风格、配色、版式编号、批次统一要求；没有就省略' },
        productImage: { type: 'integer', minimum: 1, maximum: 50, description: '商品图在本条用户消息图片中的序号' },
        styleImage: { type: 'integer', minimum: 1, maximum: 50, description: '风格参考图在本条用户消息图片中的序号（仅 poster 单张可用）' },
        clearStyle: { type: 'boolean', description: '用户明确要求去掉风格参考图时为 true' },
        ratio: { type: 'string', enum: ['3:4', '1:1'], description: 'poster 单张仅在用户明确指定竖版(3:4)或方图(1:1)时填写' },
        stagedBatchId: { type: 'string', maxLength: 255, description: 'poster 批量导入时填入 workflow.stagedBatch.id' },
        folderRatio: { type: 'string', enum: ['3:4', '4:3'], description: '仅当 stagedBatch.sourceKind 为 folder 且用户口头指定整批竖版(3:4)或横版(4:3)时填写；表格批次严禁填写（画幅跟随表格各行）' },
      },
      required: [],
    },
  },
};

export const inspectCanvasWorkflowTool = {
  type: 'function' as const,
  function: {
    name: 'inspect_canvas_workflow',
    description: '读取当前画布工作流的详细状态及批量条目明细（如失败行号、标题、画幅、使用版式与报错原因）。当用户询问批量进度、哪些条目失败或需要排查原因时调用。',
    parameters: {
      type: 'object', additionalProperties: false,
      properties: {
        status: {
          type: 'string',
          enum: ['all', 'failed', 'completed', 'pending', 'preflighted', 'generating'],
          description: '按状态筛选批量条目，默认 all；排查失败原因时传 failed',
        },
        offset: { type: 'integer', minimum: 0, description: '起始条数偏移，默认 0' },
        limit: { type: 'integer', minimum: 1, maximum: 100, description: '返回条数上限，默认 50' },
      },
      required: [],
    },
  },
};

export interface ToolDefinition {
  name: string;
  scope: ToolScope;
  approval: ToolApprovalPolicy;
  openaiTool: {
    type: 'function';
    function: {
      name: string;
      description: string;
      parameters: Record<string, unknown>;
    };
  };
}
