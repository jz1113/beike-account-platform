import { z } from 'zod';

const ImageTaskStatusSchema = z.enum([
  'PENDING',
  'IN_PROGRESS',
  'SUBMISSION_UNKNOWN',
  'SUCCESS',
  'FAILURE',
]);

const ImageTaskSchema = z.object({
  id: z.string(),
  productId: z.string().nullable().optional(),
  canvasProjectId: z.string().nullable().optional(),
  prompt: z.string(),
  taskId: z.string().nullable().optional(),
  status: ImageTaskStatusSchema,
  resultUrl: z.string().nullable().optional(),
  failReason: z.string().nullable().optional(),
  model: z.string().nullable().optional(),
  mediaType: z.string().nullable().optional(),
  size: z.string().nullable().optional(),
  quality: z.string().nullable().optional(),
  createdAt: z.union([z.string(), z.number(), z.date()]).optional(),
  updatedAt: z.union([z.string(), z.number(), z.date()]).optional(),
}).passthrough();

export const AssetTasksListResponseSchema = z.object({
  success: z.boolean().optional(),
  tasks: z.array(ImageTaskSchema).optional(),
  items: z.array(ImageTaskSchema).optional(),
  total: z.number().optional(),
  page: z.number().optional(),
  pageSize: z.number().optional(),
});

const GenerationMediaTypeSchema = z.enum(['image', 'video', 'depth-image', 'depth-video', 'agent', 'audio']);
export const GenerationTaskSchema = z.object({
  id: z.string(),
  batchId: z.string().optional(),
  canvasProjectId: z.string().optional(),
  shotNo: z.number().optional(),
  title: z.string(),
  prompt: z.string(),
  scene: z.string().optional(),
  camera_focal_length: z.string().optional(),
  angle: z.string().optional(),
  lighting_type: z.string().optional(),
  expression: z.string().optional(),
  action: z.string().optional(),
  model: z.string(),
  size: z.string(),
  quality: z.string(),
  imageQuality: z.string().optional(),
  imageBackground: z.literal('transparent').optional(),
  inferenceStrength: z.string().optional(),
  lora: z.string().optional(),
  loraScale: z.number().optional(),
  seed: z.number().optional(),
  has_human: z.boolean().optional(),
  shot_type: z.enum(['model_shot', 'hand_held_only', 'pure_product']).optional(),
  mediaType: GenerationMediaTypeSchema.optional(),
  depthStyle: z.string().optional(),
  videoDuration: z.number().optional(),
  videoResolution: z.string().optional(),
  videoRefMode: z.string().optional(),
  generateAudio: z.boolean().optional(),
  audioFormat: z.enum(['mp3', 'wav', 'aac', 'flac']).optional(),
  audioVoice: z.string().optional(),
  audioSpeed: z.number().optional(),
  videoContextIrEnabled: z.boolean().optional(),
  videoPreservePrompt: z.boolean().optional(),
  productImageUrl: z.string().optional(),
  referenceImageUrl: z.string().optional(),
  referenceImages: z.array(z.string()).optional(),
  referenceVideoUrls: z.array(z.string()).optional(),
  referenceAudioUrls: z.array(z.string()).optional(),
  images: z.array(z.string()).optional(),
  useReferenceImage: z.boolean(),
  taskType: z.enum(['multi_angle', 'smart_edit', 'outpaint', 'generation']).optional(),
  angleName: z.string().optional(),
  sourceImageUrl: z.string().optional(),
  status: z.enum(['IDLE', 'IN_PROGRESS', 'SUCCESS', 'FAILURE']),
  progress: z.string(),
  taskId: z.string().optional(),
  dbId: z.string().optional(),
  resultUrl: z.string().optional(),
  failReason: z.string().optional(),
  createdAt: z.number().optional(),
  sessionId: z.string().optional(),
  sessionTitle: z.string().optional(),
});
export type GenerationTask = z.infer<typeof GenerationTaskSchema>;

export type ImageRequestTemplate = {
  submit: {
    method?: string;
    url: string;
    headers?: Record<string, string>;
    body?: string;
  };
  result: {
    imageUrlPath?: string;
    taskIdPath?: string;
  };
  poll?: {
    url: string;
    statusPath?: string;
    imageUrlPath?: string;
    successValues?: string[];
    failureValues?: string[];
    errorPath?: string;
  };
};
