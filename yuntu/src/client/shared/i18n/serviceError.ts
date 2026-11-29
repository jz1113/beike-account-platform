import { unwrapJsonErrorMessage } from '@shared/domain/models/upstreamErrors';
import { t, translate, type TranslationKey, type TranslationParams, type Translator } from './index';

export interface ServiceMessage {
  key: TranslationKey;
  params?: TranslationParams;
  status?: number;
  titleKey?: TranslationKey;
}

export class LocalizedServiceError extends Error {
  constructor(readonly localized: ServiceMessage) {
    super(translate('zh-CN', localized.key, localized.params));
  }
}

const byCode = new Map<string, TranslationKey>([
  ['gateway_base_url', 'serviceErrors.routeMismatch'],
  ['operation_not_found', 'serviceErrors.receiptMissing'],
  ['operation_receipt_unavailable', 'serviceErrors.receiptPending'],
  ['task_route_changed', 'serviceErrors.receiptRoute'],
  ['task_route_unavailable', 'serviceErrors.receiptRoute'],
  ['invalid_api_key', 'serviceErrors.unauthorized'],
  ['insufficient_quota', 'serviceErrors.quota'],
  ['rate_limit_exceeded', 'serviceErrors.rateLimit'],
  ['content_policy_violation', 'serviceErrors.contentPolicy'],
  ['authentication_unavailable', 'serviceErrors.authUnavailable'],
  ['storage_zone_mismatch', 'serviceErrors.storageZoneMismatch'],
  ['storage_bucket_missing', 'serviceErrors.storageBucketMissing'],
  ['storage_public_read_denied', 'serviceErrors.storagePublicReadDenied'],
  ['storage_domain_unreachable', 'serviceErrors.storageDomainUnreachable'],
  ['storage_invalid_credentials', 'serviceErrors.storageInvalidCredentials'],
  ['storage_qiniu_domain_missing', 'serviceErrors.qiniuDomain'],
  ['storage_incomplete', 'serviceErrors.incompleteStorage'],
]);

const byMessage: readonly [RegExp, TranslationKey][] = [
  [/\b(insufficient[_ ]quota|not enough credits|insufficient balance)\b|余额不足|配额不足|欠费/, 'serviceErrors.quota'],
  [/请(?:先)?(?:填写|配置).{0,25}API ?Key|未检测到自定义 API Key|\bmissing api key\b/i, 'serviceErrors.missingKey'],
  [/无效的?密钥|密钥(?:无效|错误)|API ?Key\s*(?:无效|不正确)|拒绝了 API Key|\b(?:invalid|incorrect|expired) api key\b|unauthorized/i, 'serviceErrors.unauthorized'],
  [/^分镜模型渠道要求验证上游账号/, 'serviceErrors.storyboardAccountVerification'],
  [/^分镜素材未通过模型渠道的内容审核/, 'serviceErrors.contentPolicy'],
  [/^分镜模型渠道拒绝了请求|^05逐镜观察被上游拒绝（HTTP 403）/, 'serviceErrors.storyboardChannelDenied'],
  [/需要管理员权限|无权限|权限不足|拒绝访问|access.?denied|forbidden/i, 'serviceErrors.forbidden'],
  [/^分镜模型渠道额度不足/, 'serviceErrors.storyboardChannelQuota'],
  [/^分镜模型渠道限流|^05逐镜观察被上游拒绝（HTTP 429）/, 'serviceErrors.storyboardChannelRateLimit'],
  [/请求过于频繁|限流|rate.?limit|too many requests/i, 'serviceErrors.rateLimit'],
  [/安全(?:检测|审核)|内容审核|content.?policy|safety system|appear to be unsafe|input.*sensitive/i, 'serviceErrors.contentPolicy'],
  [/格式不兼容|unsupported image mode|invalid image file or mode|cannot identify image file/i, 'serviceErrors.imageFormat'],
  [/未返回图片数据|no image data/i, 'serviceErrors.noImage'],
  [/undefined mention|@引用名与参考图不匹配/i, 'serviceErrors.mention'],
  [/旧记录缺少原线路标识/, 'serviceErrors.legacyAgentRoute'],
  [/^原任务已删除，本次未提交$/, 'serviceErrors.agentSourceDeleted'],
  [/^无法保存生成任务与回执，已阻止提交/, 'serviceErrors.agentReceiptWrite'],
  [/^原参考文档已删除或无法恢复/, 'serviceErrors.documentReferenceUnavailable'],
  [/^原对话模型线路已停用或不可用/, 'serviceErrors.agentRouteUnavailable'],
  [/^原生成线路已停用、移除或变更/, 'serviceErrors.generationRouteUnavailable'],
  [/^原参考图片或视频已删除或无法恢复/, 'serviceErrors.visualReferenceUnavailable'],
  [/模型分组.*(?:没可用|无可用|没有可用)源站/, 'serviceErrors.modelGroupUnavailable'],
  [/No fal API key is available in the pool/i, 'serviceErrors.falPoolUnavailable'],
  [/^对话已中断，可重试$/, 'serviceErrors.agentInterrupted'],
  [/no available compatible accounts|通道暂无可用账号|\bpool upstream unavailable\b/i, 'serviceErrors.busy'],
  [/不支持 size 参数|argument not supported.{0,40}size/i, 'serviceErrors.sizeUnsupported'],
  [/^此部署仅允许 HTTPS|only https urls allowed/i, 'serviceErrors.httpsOnly'],
  [/^Fal 队列地址应使用/i, 'serviceErrors.falEndpoint'],
  [/^当前模型、清晰度与生成方式不支持所选时长|^所选模型不支持当前分镜时长/, 'videoSettings.validation.duration'],
  [/^当前模型不支持所选清晰度/, 'videoSettings.validation.resolution'],
  [/^当前模型不支持所选比例/, 'videoSettings.validation.aspect'],
  [/^当前模型尚未接入这种生成方式|^所选模型缺少已验证的全能参考能力|^当前模型或线路不支持全能参考模式/, 'videoSettings.validation.modeUnavailable'],
  [/^首尾帧模式需要两张图片/, 'videoSettings.validation.firstLast'],
  [/^首帧模式需要一张图片/, 'videoSettings.validation.firstFrame'],
  [/^尾帧模式需要一张图片/, 'videoSettings.validation.lastFrame'],
  [/该网关未提供模型目录接口/, 'serviceErrors.catalogUnsupported'],
  [/模型目录返回空列表|远端没有返回模型目录|未发现可用模型|Fal 目录暂未返回/, 'serviceErrors.catalogUnavailable'],
  [/配置不完整.{0,30}(?:Access Key|存储桶)/i, 'serviceErrors.incompleteStorage'],
  [/请先配置并选择.{0,8}模型|未配置.{0,14}模型|请先在渠道管理中启用|请在模型设置中启用|请在贝壳(?:云图|AGI)的模型设置中启用|贝壳(?:云图|AGI)暂无可用的/, 'serviceErrors.missingModel'],
  [/^原请求已结束，但模型没有返回完整正文/, 'canvasNodes.promptNode.empty'],
  [/原操作正在执行|原操作回执暂时无法读取|结果待核对/, 'serviceErrors.receiptPending'],
  [/尚未找到原操作回执/, 'serviceErrors.receiptMissing'],
  [/^无法读取原操作，请稍后重试$/, 'resultTools.inlineCanvas.operationUnavailable'],
  [/与原任务不一致|缺少可验证的渠道记录|原视频渠道暂时无法核对/, 'serviceErrors.receiptRoute'],
  [/超时|timeout|timed out|deadline exceeded/i, 'serviceErrors.timeout'],
  [/网络连接失败|网络请求失败|网络中断|无法连接后台|failed to fetch|network.?error|network request failed|load failed|econnrefused|econnreset|enotfound|dns lookup failed/i, 'serviceErrors.network'],
  [/^请选择首帧和尾帧各一张不同的图片/, 'canvasNodes.drawing.connectBothFrames'],
  [/请先运行 05 分镜分析|请连接一份已完成的05分镜结果|请先运行分镜分析并检查结果/, 'serviceErrors.w3StoryboardRequired'],
  [/^05分镜尚无可执行视频片段$/, 'serviceErrors.storyboardExecutableSegmentRequired'],
  [/分镜片段 \d+ 缺失|所选分镜片段缺失|所选分镜缺少|秘塔 H3 每个分镜片段需要|分镜时长必须为正整数秒|分镜时间轴|05所选片段必须只有一套|请在(?:全片一致性|05全片一致性)中明确|请重新运行05，确保|05的.+标记顺序错误|05缺少|请在08明确且只填写一个/, 'serviceErrors.w3SegmentInvalid'],
  [/07提示词尚未确认|07确认稿已修改|07提示词优化节点已断开|08只能连接一个07|08参考素材须与07一致/, 'serviceErrors.w3CompilerPending'],
  [/请连接02商品图|请连接01原片视频|请连接05分镜分析结果|请等待01原片的遮脸分镜图|原视频已更换|目标人物参考图已更新|分镜图已更新|新视频分镜图尚未完成|打码分镜图未就绪|全能参考复刻需要|全能参考复刻只连接一张|请先生成并连接本片段的目标关键帧/, 'serviceErrors.w3UpstreamMissing'],
  [/05逐镜分析只接受01原片|提示词优化支持文本和图片参考|分镜复刻生成不接收视频或音频|图片生成只支持图片和文字参考|分析素材与画布连线不一致|含第二套分镜脚本或素材职责|请连接场景参考后再使用所选抽帧|此参考节点尚未接入生成/, 'serviceErrors.w3ReferenceConflict'],
  [/07时长必须与所选分镜片段一致|05尚未确认生成声音的台词/, 'serviceErrors.w3SoundOrDurationMismatch'],
  [/请先完成上游节点：|上游节点生成失败|请先填写上游文字节点：|上游素材未就绪|连线中的上游节点已不存在|请输入视频提示词，或连接一个文本节点|视频时长必须为正整数秒|生成节点已不存在/, 'serviceErrors.canvasUpstreamPending'],
  [/请先完成并连接本张封面的|缺少已生成的封面设计正文|请连接撰写提示词时使用的同一张商品图|缺少批量封面版式|版式素材库已更新|封面提示词缺少有效的版式编号|提示词引用的.+已失效/, 'serviceErrors.coverWorkflowMissing'],
  [/authentication service is temporarily unavailable|\bauthentication_unavailable\b/i, 'serviceErrors.authUnavailable'],
  [/^素材流程已改为单张试穿三视图/, 'serviceErrors.wardrobeAnalysisStale'],
  [/^06 试穿三视图尚未生成或已失效/, 'serviceErrors.wardrobeImageRequired'],
  [/^02商品或03人物参考已变更/, 'serviceErrors.wardrobeImageStale'],
  [/^07需要05文字分镜和一张/, 'serviceErrors.wardrobeVideoReferences'],
  [/^提示词优化需要文本模型|^所选优化模型已不可用/, 'serviceErrors.optimizerTextModel'],
  [/^当前模型没有对应的提示词优化技能|^所选视频模型和生成模式没有对应的提示词优化规则/, 'canvasNodes.optimizer.skillUnavailable'],
];

/** Resolve transport or upstream details to an interface message. Old receipts may only contain text. */
export function describeServiceError(
  cause: unknown,
  fallback: TranslationKey = 'serviceErrors.generic',
): ServiceMessage {
  if (cause instanceof LocalizedServiceError) return cause.localized;
  const details = cause && typeof cause === 'object' ? cause as Record<string, unknown> : {};
  const nested = details.error && typeof details.error === 'object' ? details.error as Record<string, unknown> : {};
  const raw = typeof cause === 'string' ? cause : details.error ?? details.message;
  const message = unwrapJsonErrorMessage(typeof raw === 'string' ? raw : String(nested.message ?? ''));
  const status = [
    Number(details.gatewayStatus),
    Number(message.match(/\bHTTP\s*(?:error!?\s*status:\s*)?(\d{3})\b/i)?.[1]),
    Number(details.status),
  ].find(value => Number.isInteger(value) && value >= 400 && value <= 599);
  const result = (key: TranslationKey, params?: TranslationParams): ServiceMessage => ({
    key, ...(params ? { params } : {}), ...(status ? { status } : {}),
  });
  const code = byCode.get(String(details.code ?? nested.code ?? ''));
  if (code) return result(code);
  if (details.recoveryRequired === true || details.submissionUnknown === true) {
    const gatewayStatus = Number(details.gatewayStatus);
    return gatewayStatus >= 500 && gatewayStatus <= 599
      ? result('serviceErrors.unavailable', { status: gatewayStatus })
      : result('serviceErrors.receiptPending');
  }

  const recognized = byMessage.find(([pattern]) => pattern.test(message));
  if (recognized) return result(recognized[1]);
  if (details.name === 'TimeoutError') return result('serviceErrors.timeout');

  if (status === 401) return result('serviceErrors.unauthorized');
  if (status === 403) return result('serviceErrors.forbidden');
  if (status === 404) return result('serviceErrors.notFound');
  if (status === 429) return result('serviceErrors.rateLimit');
  if (status === 408 || status === 504) return result('serviceErrors.timeout');
  if (status && status >= 500) return result('serviceErrors.unavailable', { status });
  if (status) return result('serviceErrors.http', { status });
  return result(fallback);
}

export function formatServiceError(cause: unknown, translateMessage: Translator = t, fallback?: TranslationKey): string {
  const { key, params } = describeServiceError(cause, fallback);
  return translateMessage(key, params);
}
