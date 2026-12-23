export type Cate1Name = '男频' | '女频' | '出版';
export type BookStatus = 1 | 2 | 3;
export type BookGrade = 'S' | 'A' | 'B' | 'C';
export type PriceType = 1 | 2;

export type UserRole = 'admin' | 'biz_lead' | 'biz_auditor' | 'biz_uploader';
export type DeptCode = 'platform' | 'ali' | 'meituan' | 'jd' | 'supplier';
export type BizLineKey =
  | 'ALL'
  | 'meituan_novel'
  | 'quark_account'
  | 'quark_supplier'
  | 'jd_graphic'
  | 'jd_video';

export interface UserProfile {
  id: number;
  username: string;
  nickname: string;
  email: string;
  phone: string;
  department: string;
  title: string;
  avatarColor: string;
  bio: string;
  role: UserRole;
  bizLine: BizLineKey;
  deptCode?: DeptCode;
  projectScopes?: string;
  deptAllProjects?: boolean;
  allowedProjects?: string[];
  orgId: number;
  orgName: string;
  groupId: number;
  groupName: string;
  mustChangePwd?: boolean;
  yuntuEnabled?: boolean;
  aiQuotaMicros?: number;
  aiQuotaPoints?: number;
  aiUsedPoints?: number;
  aiReservedPoints?: number;
  aiAvailablePoints?: number;
  status: number;
  lastLoginAt: number;
  createdAt: number;
}

export interface BookItem {
  bookId: string;
  bookName: string;
  authorName: string;
  coverImageUrl: string;
  introduction: string;
  cate1Name: Cate1Name;
  cate2Name: string;
  cate3Name: string;
  wordCount: number;
  keyword: string;
  bookTag: string;
  bookStatus: BookStatus;
  rank: number;
  grade: BookGrade;
  isShort: boolean;
  isPaid: boolean;
  priceType?: PriceType;
  price?: number;
  lastChapterUpdateTime: number;
  publishedToMeituan: boolean;
  auditStatus?: 'pending' | 'approved' | 'rejected';
  chapterCount?: number;
  sourceUrl?: string;
  sourceBookId?: string;
  recommendTitle?: string;
  targetWordCount?: number;
  contentStatus?: 'complete' | 'partial_preview' | 'empty';
  txtFilePath?: string;
}

export interface ExcelImportSummary {
  totalRows: number;
  importedBooks: number;
  skippedDuplicates: number;
  failedScrapes: number;
  scrapedChapters: number;
  totalWords: number;
  previewOnlyBooks: number;
  anomalies: string[];
}

export interface PricingNodePayload {
  bookIds?: string[];
  isPaid: boolean;
  priceType: 1 | 2;
  bookPriceFen: number;
  startPaidChapterOrder: number;
  chapterPriceFen: number;
  freeViewRate: number;
}

export interface MeituanBookCheckResult {
  ready: boolean;
  issues: string[];
  paidSummary: {
    isPaid: boolean;
    priceType?: number;
    price?: number;
    freeChapters: number;
    paidChapters: number;
    startPaidOrder: number;
  };
  preview: {
    bookInfo: Record<string, unknown>;
    volumeList: unknown[];
    chapterList: unknown[];
    chapterContent: Record<string, unknown> | null;
  };
}

export interface VolumeItem {
  bookId: string;
  volumeId: string;
  volumeName: string;
  volumeIndex: number;
}

export interface ChapterItem {
  bookId: string;
  chapterId: string;
  volumeId: string;
  chapterName: string;
  chapterIndex: number;
  wordCount: number;
  updateTime: number;
  isPaid: boolean;
  price?: number;
  freeViewRate?: number;
  content: string;
}

// ==================== 夸克-账号引入业务完整类型 ====================

export interface QuarkOrg {
  id: number;
  name: string;
  kind: 'BEIKE' | 'SUPPLIER';
  bizLine?: string;
  projectScopes?: string;
  allowedProjects?: string[];
  active: boolean;
  groupCount: number;
  userCount?: number;
  accountCount: number;
  createdAt: number;
}

export interface QuarkGroup {
  id: number;
  orgId: number;
  orgName: string;
  name: string;
  createdAt: number;
}

export interface QuarkAdmissionSettings {
  minFollowersDouyin: number;
  minFollowersXiaohongshu: number;
  minFollowersBilibili: number;
  minWorks: number;
}

export interface ImportTemplateColumn {
  field: string;
  header: string;
}

export interface ImportTemplateInfo {
  kind: string;
  bizLine?: string;
  category?: 'SUBMISSION' | 'DATABANK' | 'CALIBRATION' | string;
  title: string;
  filename: string;
  version: number;
  systemFields: string[];
  requiredFields: string[];
  columns: ImportTemplateColumn[];
  hasCustomFile: boolean;
  updatedAt: number;
}

export interface QuarkImportBatch {
  id: number;
  orgId: number;
  orgName: string;
  groupId: number;
  groupName: string;
  actorId: number;
  actorName: string;
  kind: 'SUPPLIER' | 'HISTORY';
  filename: string;
  fileHash: string;
  state: string;
  total: number;
  accepted: number;
  rejected: number;
  duplicates: number;
  keysAdded: number;
  minFollowersDouyin: number;
  minFollowersXiaohongshu: number;
  minFollowersBilibili: number;
  minWorks: number;
  error: string;
  createdAt: number;
}

export interface QuarkHistoryRecord {
  id: number;
  batchId: number;
  filename: string;
  platform: string;
  nickname: string;
  accountId: string;
  homepage: string;
  createdAt: number;
}

export interface QuarkDashboardOrgStat {
  orgId: number;
  orgName: string;
  total: number;
  pendingReview: number;
  approved: number;
  rejected: number;
  exported: number;
  distributed: number;
  customerApproved: number;
  customerRejected: number;
  customerSA: number;
}

export interface QuarkDashboardMakerStat {
  orgId: number;
  orgName: string;
  groupName: string;
  reporter: string;
  total: number;
  approved: number;
  rejected: number;
  distributed: number;
  customerApproved: number;
}

export interface QuarkDashboardAnalytics {
  summary: QuarkAccountSummary;
  levelStats: Record<string, number>;
  organizations: QuarkDashboardOrgStat[];
  makers: QuarkDashboardMakerStat[];
}

export interface QuarkReviewFilterOptions {
  total: number;
  users: Array<{ id: number; name: string; count: number }>;
  dates: Array<{ date: string; count: number }>;
}

export interface QuarkReviewReasonCount {
  reason: string;
  count: number;
}

export interface QuarkReviewDailyOrgStat {
  orgId: number;
  orgName: string;
  approved: number;
  rejected: number;
  total: number;
  approveRate?: number;
  rejectRate: number;
  rejectShare: number;
  approveShare: number;
  topReasons: QuarkReviewReasonCount[];
}

export interface QuarkReviewDailyStats {
  date: string;
  approvedCount: number;
  rejectedCount: number;
  reviewedCount: number;
  topRejectedOrg: QuarkReviewDailyOrgStat | null;
  topApprovedOrg: QuarkReviewDailyOrgStat | null;
  orgs: QuarkReviewDailyOrgStat[];
}

export interface QuarkSourceRow {
  id: number;
  batchId: number;
  orgId: number;
  orgName: string;
  rowNo: number;
  raw: string[];
  platform: string;
  nickname: string;
  accountId: string;
  homepage: string;
  urlKey: string;
  followers?: number | null;
  works: string;
  category: string;
  reporter: string;
  outcome: 'ACCEPTED' | 'REJECTED' | 'DUPLICATE';
  reason: string;
}

export interface QuarkAccount {
  id: number;
  orgId: number;
  orgName: string;
  groupId: number;
  groupName: string;
  actorId: number;
  creatorName: string;
  sourceRowId: number;
  platform: string;
  nickname: string;
  accountId: string;
  homepage: string;
  urlKey: string;
  followers?: number | null;
  works: string;
  category: string;
  reporter: string;
  status: 'READY' | 'REJECTED' | 'EXPORTED';
  reviewState: 'PENDING' | 'APPROVED' | 'REJECTED';
  reason: string;
  customerLevel: string;
  customerAuditStatus: string;
  distributeTime: string;
  customerRejectReason: string;
  customerNote: string;
  customerManual: boolean;
  customerManualAt: number;
  distributedAt: number;
  importedAt: number;
  createdAt: number;
}

export interface QuarkAccountSummary {
  total: number;
  pendingReview: number;
  readyExport: number;
  exported: number;
  rejected: number;
  distributed: number;
  customerApproved: number;
  customerRejected: number;
  customerPending: number;
  dedupKeyCount: number;
  historyRowCount: number;
}

export interface QuarkReviewLog {
  id: number;
  accountId: number;
  platform: string;
  nickname: string;
  extId: string;
  homepage: string;
  orgName: string;
  reviewer: string;
  decision: 'APPROVED' | 'REJECTED' | 'REVERT';
  note: string;
  accountStatus?: string;
  reviewState?: string;
  createdAt: number;
}

export interface QuarkExportBatch {
  id: number;
  actorId: number;
  actorName: string;
  requestKey: string;
  autoConfirm: boolean;
  note: string;
  accepted: number;
  rejected: number;
  orgName: string;
  batchDay: string;
  createdAt: number;
}

export interface CustomerRatingState {
  level: string;
  auditStatus: string;
  rejectReason: string;
  note: string;
}

export interface DistributionRow {
  sheetName: string;
  rowNo: number;
  platform: string;
  invalidStatus: string;
  nickname: string;
  homepage: string;
  dupAcrossPlatform: string;
  accountId: string;
  level: string;
  followers: string;
  works: string;
  auditStatus: string;
  dupStatus: string;
  submitTime: string;
  uploadStatus: string;
  rejectReason: string;
  note: string;
  distributeTime: string;
  matched: boolean;
  matchedOrgId: number;
  matchedOrgName: string;
  matchedReporter: string;
  matchedCategory: string;
  matchedInternalId: number;
  matchedFromAccounts: boolean;
  matchedExported: boolean;
  conflict: boolean;
  currentRating?: CustomerRatingState;
}

export interface OrgDistributeStat {
  orgId: number;
  orgName: string;
  total: number;
  approved: number;
  rejected: number;
  pending: number;
}

export interface DistributionSummary {
  historyMatchedRows: number;
  totalRows: number;
  matchedRows: number;
  unmatchedRows: number;
  approvedRows: number;
  rejectedRows: number;
  pendingRows: number;
  conflictRows: number;
  skippedUnexported?: number;
  levelStats: Record<string, number>;
  orgStats: OrgDistributeStat[];
  highlightColumns: string[];
  currentBeijingDay: string;
}

export interface DistributionBatch {
  id: number;
  actorName: string;
  filename: string;
  total: number;
  matched: number;
  synced: number;
  skippedUnexported?: number;
  approved: number;
  rejected: number;
  createdAt: number;
}

export interface DistributionImportResult {
  filename: string;
  summary: DistributionSummary;
  /** 只返回需要人工处理的冲突行。 */
  rows: DistributionRow[];
  sheets: {
    name: string;
    rows: number;
    status: 'imported' | 'unrecognized' | 'empty';
  }[];
  batch?: DistributionBatch | null;
}

export interface CustomerRatingEdit {
  id: number;
  accountId: number;
  source: 'MANUAL' | 'SHEET_OVERRIDE';
  before: CustomerRatingState;
  after: CustomerRatingState;
  reason: string;
  actorName: string;
  createdAt: number;
}

export interface QuarkAuthItem {
  id: number;
  orgId: number;
  supplierName: string;
  nature: string;
  reporter: string;
  quarkNickname: string;
  quarkId: string;
  domain: string;
  platform: '抖音' | '小红书';
  externalNickname: string;
  externalId: string;
  homepage: string;
  urlKey: string;
  supplierLevel: string;
  submitAuthAt: string;
  linkedAt: string;
  authDouyin: string;
  authXiaohongshu: string;
  authDianping: string;
  authCtrip: string;
  platformAuth: string;
  customerLevel: string;
  accountLevel: string;
  accountLevelManual: boolean;
  auditStatus: 'pending' | 'approved' | 'rejected';
  auditNote: string;
  source: string;
  createdAt: number;
  updatedAt: number;
}

export interface QuarkLibrarySummary {
  total: number;
  linkedCount: number;
  pendingLink: number;
  authSuccess: number;
  authPending: number;
  authFailed: number;
  authRevoked: number;
}

export interface QuarkCustomerJob {
  jobId: number;
  status: 'RUNNING' | 'COMPLETED' | 'FAILED';
  total: number;
  processed: number;
  error?: string;
  batch: QuarkBatchItem;
}

export interface QuarkAuthLibraryItem {
  id: number;
  platform: string;
  urlKey: string;
  homepage: string;
  externalId: string;
  accountName: string;
  authorName: string;
  domain: string;
  customerLevel: string;
  submitAuthAt: string;
  linkedAt: string;
  platformAuth: string;
  authDouyin: string;
  authXiaohongshu: string;
  authDianping: string;
  authCtrip: string;
  batchId: number;
  filename: string;
  updatedAt: number;
}

export interface QuarkAuthEvent {
  id: number;
  authorizationId: number;
  actorName: string;
  action: string;
  detail: string;
  createdAt: number;
}

export interface QuarkBatchException {
  sheet: string;
  rowNo: number;
  platform: string;
  homepage: string;
  reason: string;
}

export interface QuarkBatchItem {
  id: number;
  orgId: number;
  kind:
    | 'SUPPLIER'
    | 'CUSTOMER'
    | 'HIGH_VALUE'
    | 'PUBLIC_POOL'
    | 'HISTORY';
  filename: string;
  supplierName: string;
  operatorName: string;
  total: number;
  matched: number;
  createdCount: number;
  rejected: number;
  sheetIssues: number;
  exceptions: QuarkBatchException[];
  createdAt: number;
}

export interface QuarkSummary {
  total: number;
  pendingLink: number;
  linkedCount: number;
  authSuccess: number;
  authPending: number;
  authFailed: number;
  authRevoked: number;
  year2025Count: number;
  highValueCount: number;
  douyinTotal?: number;
  douyinSuccess: number;
  douyinFailed?: number;
  xhsTotal?: number;
  xhsSuccess: number;
  xhsFailed?: number;
  pendingAuditCount: number;
  libraryTotal: number;
}

export interface QuarkHighValueItem {
  id: number;
  platform: string;
  nickname: string;
  homepage: string;
  urlKey: string;
  externalId: string;
  accountLevel: string;
  assignedOrgId: number;
  assignedSupplier: string;
  assignedAt: number;
  note: string;
  updatedAt: number;
}

export interface QuarkHighValueEvent {
  id: number;
  accountId: number;
  actorName: string;
  action: string;
  fromOrg: string;
  toOrg: string;
  note: string;
  createdAt: number;
}

export interface QuarkHighValueLinkMatch {
  input: string;
  matched: boolean;
  normalizedUrl?: string;
  reason?: string;
}

export interface QuarkHighValueNoteOption {
  note: string;
  count: number;
}

export interface QuarkPublicPoolItem {
  id: number;
  serialNo: string;
  platform: string;
  invalidData: string;
  nickname: string;
  homepage: string;
  urlKey: string;
  crossPlatformDup: string;
  externalId: string;
  accountLevel: string;
  followersTotal: string;
  worksTotal: string;
  auditStatus: string;
  duplicateStatus: string;
  submitTime: string;
  uploadStatus: string;
  machineRejectReason: string;
  note: string;
  distributionStatus: 'AVAILABLE' | 'ALLOCATED' | 'OFFLINE' | string;
  assignedOrgId?: number;
  assignedSupplier?: string;
  assignedAt?: number;
  lastReviewNote?: string;
  offshelfNote?: string;
  offshelfAt?: number;
  sourceBatchId?: number;
  updatedAt: number;
  assignedToMe?: boolean;
  myRequestId?: number;
  myRequestStatus?: 'PENDING' | 'APPROVED' | 'REJECTED' | 'CANCELLED' | string;
  myRequestReviewNote?: string;
  pendingRequestCount?: number;
}

export interface QuarkPublicPoolRequest {
  id: number;
  itemId: number;
  applicantOrgId: number;
  applicantOrgName: string;
  applicantUserId: number;
  applicantUserName: string;
  requestNote: string;
  status: 'PENDING' | 'APPROVED' | 'REJECTED' | 'CANCELLED' | string;
  reviewNote: string;
  reviewerId?: number;
  reviewerName?: string;
  reviewedAt?: number;
  createdAt: number;
  updatedAt: number;
  platform: string;
  nickname: string;
  externalId: string;
  homepage: string;
  accountLevel: string;
  note: string;
}

export interface QuarkPublicPoolStats {
  available: number;
  allocated: number;
  offline: number;
  pendingRequests: number;
}

export interface QuarkPublicPoolListResult {
  items: QuarkPublicPoolItem[];
  total: number;
  stats: QuarkPublicPoolStats;
}

export interface QuarkPublicPoolImportResult {
  batchId: number;
  total: number;
  created: number;
  updated: number;
  rejected: number;
  exceptions: QuarkBatchException[];
}

// ==================== 京东-图文业务 & 京东-视频业务 ====================

export type JdBizType = 'graphic' | 'video';

export interface JdMediaFile {
  name: string;
  storedName: string;
  url: string;
  mimeType: string;
  size: number;
}

export type JdQualityGrade =
  | ''
  | 'excellent'
  | 'normal'
  | 'low_quality'
  | 'rejected';

export interface JdContentItem {
  id: number;
  bizType: JdBizType;
  itemCode: string;
  skuId: string;
  productName: string;
  productUrl: string;
  category: string;
  channel: string;
  title: string;
  bodyText: string;
  coverUrl: string;
  mediaFiles: JdMediaFile[];
  mediaCount: number;
  totalSize: number;
  durationSec: number;
  aspectRatio: string;
  slotIndex?: number;
  directionTag?: string;
  qualityGrade?: JdQualityGrade;
  catL1?: string;
  catL2?: string;
  catL3?: string;
  skuPoolId?: number;
  assignDate?: string;
  uploaderId: number;
  uploaderName: string;
  orgId?: number;
  orgName?: string;
  auditStatus: 'pending' | 'approved' | 'rejected';
  auditNote: string;
  auditorName: string;
  auditedAt: number;
  publishedOnline: boolean;
  onlineContentId: string;
  createdAt: number;
  updatedAt: number;
}

export interface JdDirectionSlot {
  slotIndex: number;
  directionTag: string;
  titleSuggestion: string;
  scenePlan: string;
  sellingPoints: string;
  complianceTip: string;
}

export interface JdFilteredImageEntry {
  url: string;
  status: 'kept' | 'rejected';
  role?: 'primary' | 'detail' | string;
  source?: 'sku' | 'main' | string;
  reason?: string;
}

export interface JdSkuImageFilter {
  status:
    | 'none'
    | 'rule_cleaned'
    | 'ai_filtered'
    | 'manual_verified'
    | 'manual_salvage'
    | string;
  model?: string;
  summary?: string;
  updatedAt?: number;
  updatedBy?: string;
  entries?: JdFilteredImageEntry[];
}

export interface JdFilterJobStatus {
  jobId: string;
  running: boolean;
  scopeLabel: string;
  mode: string;
  model: string;
  concurrency?: number;
  effectiveConcurrency?: number;
  throttleCount?: number;
  throttleNote?: string;
  total: number;
  done: number;
  succeeded: number;
  failed: number;
  keptImages: number;
  rejectedImages: number;
  salvageCount?: number;
  currentSkus: string[];
  startedAt: number;
  finishedAt: number;
  stopReason?: string;
  failures?: Array<{ id: number; skuId: string; error: string }>;
}

export interface JdSkuMultiview {
  status: 'none' | 'generating' | 'ready' | 'failed' | string;
  url?: string;
  model?: string;
  promptModel?: string;
  resolution?: string;
  labelMode?: 'none' | 'zh' | string;
  verifiedViews?: string[];
  hasSide: boolean;
  hasBack: boolean;
  hasVisibleLogo?: boolean;
  logoFact?: string;
  refCount?: number;
  prompt?: string;
  summary?: string;
  taskId?: string;
  error?: string;
  updatedAt?: number;
  updatedBy?: string;
}

export interface JdMultiviewPlanCategory {
  category: string;
  totalReady: number;
  alreadyMultiview: number;
  pendingCount: number;
  remainingQuota: number;
  plannedCount: number;
  plannedSkuIds: number[];
}

export interface JdMultiviewPlan {
  categoryLevel: 'cat_l2' | 'cat_l3' | 'all' | string;
  perCategoryLimit: number;
  onlyFiltered: boolean;
  totalReady: number;
  alreadyMultiview: number;
  totalPending: number;
  totalPlanned: number;
  categoriesCount: number;
  categories: JdMultiviewPlanCategory[];
}

export interface JdMultiviewJobFailure {
  id: number;
  skuId: string;
  error: string;
}

export interface JdMultiviewJobStatus {
  jobId: string;
  running: boolean;
  scopeLabel: string;
  categoryLevel: string;
  perCategoryLimit: number;
  labelMode: string;
  model: string;
  promptModel: string;
  concurrency?: number;
  effectiveConcurrency?: number;
  throttleCount?: number;
  throttleNote?: string;
  total: number;
  done: number;
  succeeded: number;
  failed: number;
  currentSkus: string[];
  categoriesCount: number;
  startedAt: number;
  finishedAt: number;
  stopReason?: string;
  failures?: JdMultiviewJobFailure[];
}

export interface JdAutoPostDraft {
  title: string;
  alt_titles?: string[];
  body_text: string;
  overlay_headline?: string;
  overlay_tags?: string[];
}

export interface JdAutoPostLintFix {
  location: string;
  hit: string;
  category: string;
  suggestion: string;
}

export interface JdAutoPostLintReport {
  status: 'PASS' | 'WARN' | 'FAIL' | 'SKIPPED' | string;
  passed: boolean;
  has_errors?: boolean;
  has_warnings?: boolean;
  title_length?: number;
  body_effective_length?: number;
  errors: string[];
  warnings: string[];
  fixes?: JdAutoPostLintFix[];
  auto_fix_prompt?: string;
  retryCount: number;
}

export interface JdAutoPostResponse {
  detail?: JdSkuPoolDetailResponse;
  content?: JdContentItem;
  multiview?: JdSkuMultiview;
  draft?: JdAutoPostDraft;
  lintReport?: JdAutoPostLintReport;
  imageModel?: string;
  copywritingModel?: string;
  taskId?: string;
  skipped?: boolean;
  skipReason?: string;
  skip_reason?: string;
}

export type JdVisualAssetKind =
  | 'pose_single'
  | 'env_sheet'
  | 'color_harmony'
  | 'persona_card'
  | 'camera_card'
  | 'lighting_rule'
  | 'scene_recipe';

export interface JdVisualAssetItem {
  id: number;
  assetUid: string;
  assetKind: JdVisualAssetKind | string;
  title?: string;
  slot: string;
  catL1?: string;
  catL2?: string;
  catL3: string;
  bodyZone?: string;
  body_zone?: string;
  shotScale?: string;
  shot_scale?: string;
  productMode: 'wearable' | 'object' | string;
  gender: string;
  ageGroup?: string;
  age_group?: string;
  sceneGroupId?: string;
  scene_group_id?: string;
  viewIndex?: string | number;
  view_index?: string | number;
  lightingTag?: string;
  lighting_tag?: string;
  envVariant?: 'single' | 'multi_angle' | string;
  env_variant?: string;
  suitableCategories?: string[];
  suitableTags?: string[];
  promptOnly?: boolean;
  prompt_only?: boolean;
  hasBackPose: boolean;
  hasEmptyScene?: boolean;
  emptyPanelUrls?: string[];
  personaMode?: 'multiview_16x9' | 'prompt_only' | string;
  baseOutfitCn?: string;
  seasonTags?: string[];
  promptText: string;
  metaJson?: string;
  filePath?: string;
  fileUrl: string;
  sourceBatch?: string;
  enabled: boolean;
  posePool?: string;
  poseCategory?: string;
  sceneUsage?: string;
  carrierType?: string;
  spaceEnv?: string;
  seasonTag?: string;
  aestheticTier?: string;
  sceneStyle?: string;
  assetStatus?: string;
  adjustNote?: string;
  passCount?: number;
  excellentCount?: number;
  rejectCount?: number;
  singleDeleteCount?: number;
  categoryDomain?: string;
  presenceMode?: 'with_person' | 'no_person' | string;
  subjectMode?: string;
  silhouetteFit?: string;
  collarHoodRequired?: string;
  sceneCategory?: string;
  styleCluster?: string;
  sensorPreset?: string;
  toneKey?: string;
  colorDna?: Record<string, unknown>;
  aestheticScore?: number;
  qaPassCount?: number;
  qaWarnCount?: number;
  qaFailCount?: number;
  qaPassRate?: number;
  effectiveWeight?: number;
  usageCount?: number;
  recent7dUsageCount?: number;
  groupUsageCount?: number;
  lastUsedAt?: number;
  createdAt?: number;
  updatedAt?: number;
}

export interface JdVisualAssetStats {
  total: number;
  enabledCount?: number;
  needsAdjustCount?: number;
  poseCount: number;
  poseUsedCount?: number;
  poseUnusedCount?: number;
  poseRejectedCount?: number;
  posePools?: Record<string, number>;
  envCount: number;
  envUsedCount?: number;
  envUnusedCount?: number;
  envRejectedCount?: number;
  sceneGroupCount?: number;
  sceneGroupUsedCount?: number;
  sceneGroupUnusedCount?: number;
  sceneGroupRejectedCount?: number;
  hotThreshold?: number;
  cardCount: number;
  colorCount?: number;
  personaCount?: number;
  personaMultiviewCount?: number;
  personaGenderCounts?: Record<string, number>;
  cameraCount?: number;
  lightingCount?: number;
  recipeCount?: number;
  recipeActiveCount?: number;
  recipeWithEmptySceneCount?: number;
  recipeUsedCount?: number;
  recipeUnusedCount?: number;
  recipeRejectedCount?: number;
  recipeDomains?: string[];
  recipeSceneCategories?: string[];
  recipeSeasonCounts?: Record<string, number>;
  recipeStyleClusters?: string[];
  recipeSensorPresets?: string[];
  recipeSilhouetteFits?: string[];
  recipeToneCounts?: Record<string, number>;
  recipePresenceCounts?: Record<string, number>;
  recipeAvgQaPassRate?: number;
  categories: string[];
  poseCategories?: string[];
  envCategories?: string[];
  colorCategories?: string[];
  catL1Options?: string[];
  catL2ByL1?: Record<string, string[]>;
  poseCatL1Options?: string[];
  poseCatL2ByL1?: Record<string, string[]>;
  envCatL1Options?: string[];
  envCatL2ByL1?: Record<string, string[]>;
  aestheticTiers?: string[];
  sceneTypes?: string[];
  envLightingTags?: string[];
  ruleLightingTags?: string[];
  colorBuckets?: string[];
  cameraFocalLengths?: string[];
  cameraHasBodyZones?: boolean;
  cameraHasShotScales?: boolean;
}

export interface JdAuditDeletedMedia {
  scope:
    | 'post_panel'
    | 'post_full'
    | 'visual_asset'
    | 'scene_group'
    | 'sku_image'
    | string;
  panelIndex?: number;
  shotLabel?: string;
  fileName?: string;
  originalUrl?: string;
  objectKey?: string;
  assetUid?: string;
  assetTitle?: string;
  posePool?: string;
  localDeleted: boolean;
  cloudDeleted: boolean;
  purgeConfirmed: boolean;
}

export interface JdAuditAssetDisposition {
  assetId?: number;
  assetUid?: string;
  assetKind?: string;
  sceneGroupId?: string;
  disposition:
    | 'keep'
    | 'delete'
    | 'delete_asset'
    | 'needs_adjust'
    | 'retag'
    | string;
  adjustNote?: string;
  sceneUsage?: string;
  spaceEnv?: string;
  seasonTag?: string;
  assetTitle?: string;
  posePool?: string;
  purgeConfirmed?: boolean;
}

export interface JdAuditFeedback {
  id: number;
  contentId: number;
  skuPoolId: number;
  skuId: string;
  slotIndex: number;
  actionType:
    | 'reject'
    | 'single_delete'
    | 'content_delete'
    | 'asset_delete'
    | 'sku_image_delete'
    | string;
  reasons: string[];
  customNote: string;
  sceneGroupId: string;
  affectedPoseUids: string[];
  assetDispositions?: JdAuditAssetDisposition[];
  deletedMedia?: JdAuditDeletedMedia[];
  auditorName: string;
  createdAt: number;
}

export interface JdAuditQualityStats {
  totalAudited: number;
  approvedCount: number;
  excellentCount: number;
  rejectedCount: number;
  pendingCount: number;
  passRate: number;
  excellentRate: number;
  needsAdjustCount: number;
  deletedEventCount?: number;
  recentFeedbacks?: JdAuditFeedback[];
}

export interface JdItemRecipePanelAsset {
  panelIndex: number;
  shotLabel: string;
  poseUid: string;
  poseAsset?: JdVisualAssetItem | null;
}

export interface JdItemRecipeAssetsResponse {
  contentId: number;
  sceneGroupId: string;
  envAsset?: JdVisualAssetItem | null;
  panels: JdItemRecipePanelAsset[];
}

export interface JdVisualAssetTagPatch {
  posePool?: string;
  poseCategory?: string;
  sceneUsage?: string;
  carrierType?: string;
  spaceEnv?: string;
  seasonTag?: string;
  aestheticTier?: string;
  sceneStyle?: string;
  assetStatus?: string;
  adjustNote?: string;
  title?: string;
  categoryDomain?: string;
  ageGroup?: string;
  subjectMode?: string;
  gender?: string;
  silhouetteFit?: string;
  collarHoodRequired?: string;
  sceneCategory?: string;
  styleCluster?: string;
  sensorPreset?: string;
  promptText?: string;
}

export interface JdVisualAssetListResponse {
  items: JdVisualAssetItem[];
  stats: JdVisualAssetStats;
  totalMatched?: number;
  totalViews?: number;
}

export interface JdVisualAssetImportResponse {
  imported: number;
  updated: number;
  skipped?: number;
  total: number;
  poseCount?: number;
  envCount?: number;
  cardCount?: number;
  sourceBatch?: string;
  stats?: JdVisualAssetStats;
}

export interface JdVisualAssetToggleResponse {
  item: JdVisualAssetItem;
  stats: JdVisualAssetStats;
}

export interface JdVisualAssetDeleteResponse {
  deleted: boolean;
  id: number;
  stats: JdVisualAssetStats;
}

export interface JdVisualAssetPurgeResponse {
  purged: number;
  stats: JdVisualAssetStats;
}

export interface JdVisualSceneGroupToggleResponse {
  sceneGroupId: string;
  enabled: boolean;
  updated: number;
  stats: JdVisualAssetStats;
}

export interface JdVisualSceneGroupDeleteResponse {
  deleted: boolean;
  sceneGroupId: string;
  deletedCount: number;
  stats: JdVisualAssetStats;
}

export interface JdPromptSelectedPose {
  assetUid?: string;
  pose_id?: string;
  pose_uid?: string;
  title?: string;
  slot?: string;
  body_zone?: string;
  bodyZone?: string;
  shot_scale?: string;
  shotScale?: string;
  catL3?: string;
  cate3?: string;
  gender?: string;
  age_group?: string;
  ageGroup?: string;
  fileUrl?: string;
  file_url?: string;
  promptText?: string;
  action_prompt_cn?: string;
  expression_cue?: string;
  micro_action_cue?: string;
  pose_family?: string;
  poseFamily?: string;
  gaze_mode?: string;
  gazeMode?: string;
  expression_vibe?: string;
  expressionVibe?: string;
  prop_tag?: string;
  propTag?: string;
  hasBackPose?: boolean;
  has_back_pose?: boolean;
}

export interface JdPromptSelectedEnv {
  assetUid?: string;
  post_id?: string;
  title?: string;
  scene_type?: string;
  space_type?: string;
  spaceType?: string;
  green_foliage_ratio?: number;
  greenFoliageRatio?: number;
  scene_group_id?: string;
  sceneGroupId?: string;
  view_index?: string | number;
  viewIndex?: string | number;
  lighting_tag?: string;
  lightingTag?: string;
  env_variant?: string;
  envVariant?: string;
  suitable_zones?: string[];
  catL3?: string;
  cate3?: string;
  fileUrl?: string;
  file_url?: string;
  promptText?: string;
  env_prompt_cn?: string;
}

export interface JdPromptSelectedPersonaCard {
  id?: string;
  assetUid?: string;
  title?: string;
  gender?: string;
  age?: string;
  age_group?: string;
  ageGroup?: string;
  face_bone?: string;
  hair?: string;
  expression?: string;
  accessories?: string;
  expression_management?: string;
  micro_action_rules?: string;
  distilled_appearance_cn?: string;
  distilledAppearanceCn?: string;
  skin_texture?: string;
  skinTexture?: string;
  vibe_keywords?: string | string[];
  vibeKeywords?: string | string[];
  prompt_only?: boolean;
  promptOnly?: boolean;
  multiview_prompt_cn?: string;
  multiviewPromptCn?: string;
  multiview_prompt_file?: string;
  multiviewPromptFile?: string;
  fileUrl?: string;
  file_url?: string;
  filePath?: string;
  file_path?: string;
  image_path?: string;
  [key: string]: unknown;
}

export interface JdPromptSelectedColorCard {
  id?: string;
  assetUid?: string;
  title?: string;
  label?: string;
  bucket?: string;
  fileUrl?: string;
  file_url?: string;
  filePath?: string;
  file_path?: string;
  image_path?: string;
  zone_overrides?: Record<string, Record<string, string>>;
  [key: string]: unknown;
}

export interface JdPromptSelectedCameraCard {
  id?: string;
  assetUid?: string;
  title?: string;
  body_zone?: string;
  bodyZone?: string;
  shot_scale?: string;
  shotScale?: string;
  device?: string;
  focal_length?: string;
  aperture?: string;
  dof?: string;
  light?: string;
  color_rule?: string;
  rule_text?: string;
  prompt_only?: boolean;
  fileUrl?: string;
  file_url?: string;
  filePath?: string;
  file_path?: string;
  image_path?: string;
  [key: string]: unknown;
}

export interface JdPromptSelectedLightingRule {
  id?: string;
  assetUid?: string;
  title?: string;
  lighting_tag?: string;
  lightingTag?: string;
  light?: string;
  color_temp?: string;
  colorTemp?: string;
  mood?: string;
  shadow_rule?: string;
  highlight_rule?: string;
  rule_text?: string;
  prompt_only?: boolean;
  [key: string]: unknown;
}

export interface JdPromptShotPlanItem {
  shot_index?: number;
  shotIndex?: number;
  shot_scale?: string;
  shotScale?: string;
  shot_label?: string;
  shotLabel?: string;
  camera_pitch?: string;
  cameraPitch?: string;
  camera_pitch_label?: string;
  cameraPitchLabel?: string;
  zoom_factor?: string;
  zoomFactor?: string;
  focal_equiv?: string;
  focalEquiv?: string;
  composition_rule?: string;
  compositionRule?: string;
  anti_defect_guards?: string[];
  antiDefectGuards?: string[];
  body_zone?: string;
  bodyZone?: string;
  use_pose_ref?: boolean;
  usePoseRef?: boolean;
  pose_uid?: string;
  poseUid?: string;
  pose_path?: string;
  pose_url?: string;
  poseUrl?: string;
  recomposed_pose_path?: string;
  recomposed_pose_url?: string;
  recomposedPoseUrl?: string;
  env_uid?: string;
  envUid?: string;
  env_path?: string;
  env_url?: string;
  envUrl?: string;
  zoomed_env_path?: string;
  zoomed_env_url?: string;
  zoomedEnvUrl?: string;
  viewfinder_path?: string;
  viewfinder_url?: string;
  viewfinderUrl?: string;
  scene_group_id?: string;
  sceneGroupId?: string;
  view_index?: string | number;
  viewIndex?: string | number;
  lighting_tag?: string;
  lightingTag?: string;
  env_variant?: string;
  envVariant?: string;
  camera_rule?: JdPromptSelectedCameraCard | null;
  cameraRule?: JdPromptSelectedCameraCard | null;
  lighting_rule?: JdPromptSelectedLightingRule | null;
  lightingRule?: JdPromptSelectedLightingRule | null;
  head_and_gaze?: string;
  headAndGaze?: string;
  action_and_hands?: string;
  actionAndHands?: string;
  pose_family?: string;
  poseFamily?: string;
  gaze_mode?: string;
  gazeMode?: string;
  expression_vibe?: string;
  expressionVibe?: string;
  prop_tag?: string;
  propTag?: string;
  space_type?: string;
  spaceType?: string;
  include_persona_ref?: boolean;
  includePersonaRef?: boolean;
  prompt?: string;
  shot_prompt?: string;
  refs?: string[];
}

export interface JdPromptSelectedAssets {
  poses?: JdPromptSelectedPose[];
  env_sheet?: JdPromptSelectedEnv | null;
  env_sheets?: JdPromptSelectedEnv[];
  persona_card?: JdPromptSelectedPersonaCard | null;
  color_card?: JdPromptSelectedColorCard | null;
  camera_card?: JdPromptSelectedCameraCard | null;
  camera_rule?: JdPromptSelectedCameraCard | null;
  lighting_rule?: JdPromptSelectedLightingRule | null;
  pose_uids?: string[];
  pose_urls?: string[];
  env_uid?: string;
  env_url?: string;
  used_pose_grid?: boolean;
  used_env_sheet?: boolean;
}

export interface JdRecommendedLora {
  role?: 'ootd' | 'stilllife' | string;
  trigger_word?: string;
  recommended_scale?: number;
}

export interface JdPromptColorZonePalette {
  outerwear_hex?: string;
  outerwear_desc?: string;
  inner_layer_hex?: string;
  inner_layer_desc?: string;
  secondary_garment_hex?: string;
  secondary_garment_desc?: string;
  footwear_hex?: string;
  footwear_desc?: string;
  background_hex?: string;
  background_desc?: string;
}

export interface JdPromptColorRule extends JdPromptColorZonePalette {
  title?: string;
  label?: string;
  bucket?: string;
  primary_hex?: string;
  zone_overrides?: Record<string, JdPromptColorZonePalette>;
}

export interface JdPreviewPromptResponse {
  status?: string;
  version?: string;
  skuId?: number;
  multiviewUrl?: string;
  multiview_url?: string;
  slotIndex?: number;
  slot_index?: number;
  mode?: 'single' | 'grid' | string;
  env_mode?: 'multi_angle' | 'single' | string;
  envMode?: 'multi_angle' | 'single' | string;
  fusion_mode?: string;
  fusionMode?: string;
  body_zone?: string;
  bodyZone?: string;
  target_age_group?: string;
  targetAgeGroup?: string;
  persona_image_path?: string;
  productMode?: string;
  product_mode?: string;
  routeMode?: string;
  route_mode?: string;
  usedOrchestrator?: boolean;
  used_orchestrator?: boolean;
  fallbackReason?: string;
  skipped?: boolean;
  skipReason?: string;
  skip_reason?: string;
  multimodalUsed?: boolean;
  multimodal_used?: boolean;
  promptGenModel?: string;
  prompt_gen_model?: string;
  productVisualFacts?: string;
  product_visual_facts?: string;
  envVisualFacts?: string;
  env_visual_facts?: string;
  archetype_id?: string;
  archetype_name?: string;
  orthogonal_direction?: {
    slot?: string;
    code?: string;
    name?: string;
    angle?: string;
  };
  sampled_color?: {
    hex?: string;
    bucket?: string;
  };
  sampledColor?: {
    hex?: string;
    bucket?: string;
  };
  color_rule?: JdPromptColorRule;
  colorRule?: JdPromptColorRule;
  grid_prompt?: string;
  gridPrompt?: string;
  prompt?: string;
  single_prompts?: Record<string, string>;
  singlePrompts?: Record<string, string>;
  shots_plan?: JdPromptShotPlanItem[];
  shotsPlan?: JdPromptShotPlanItem[];
  selected_assets?: JdPromptSelectedAssets;
  selectedAssets?: JdPromptSelectedAssets;
  camera_rule?: JdPromptSelectedCameraCard | null;
  cameraRule?: JdPromptSelectedCameraCard | null;
  lighting_rule?: JdPromptSelectedLightingRule | null;
  lightingRule?: JdPromptSelectedLightingRule | null;
  recommended_lora?: JdRecommendedLora;
  recommendedLora?: JdRecommendedLora;
  copywriting_input?: Record<string, unknown>;
  copywritingInput?: Record<string, unknown>;
  copywriting_prompt?: string;
  copywritingPrompt?: string;
  multiview_meta?: Record<string, unknown>;
  multiviewMeta?: Record<string, unknown>;
  persona_anchor_url?: string;
  personaAnchorUrl?: string;
  grid_master_url?: string;
  gridMasterUrl?: string;
  grid_master_size?: string;
  gridMasterSize?: string;
  stage_a_anchor_shot?: number;
  stageAAnchorShot?: number;
  image_model?: string;
  imageModel?: string;
  copywriting_model?: string;
  copywritingModel?: string;
  pose_count?: number;
  refs_count?: number;
  recipe_uid?: string;
  recipeUid?: string;
  recipe_title?: string;
  recipeTitle?: string;
  style_cluster?: string;
  styleCluster?: string;
  tone_key?: string;
  toneKey?: string;
  sensor_preset?: string;
  sensorPreset?: string;
  color_dna?: Record<string, unknown>;
  colorDna?: Record<string, unknown>;
  failover_from_model?: string;
  failoverFromModel?: string;
  actual_image_model?: string;
  qa_report?: Record<string, unknown>;
  qaReport?: Record<string, unknown>;
  cost_breakdown?: Record<string, unknown>;
  costBreakdown?: Record<string, unknown>;
  snapshotUpdatedAt?: number;
  snapshot_updated_at?: number;
  createdAt?: number;
  created_at?: number;
  skillId?: number;
  skillName?: string;
}

export type JdContentRecipeResponse = JdPreviewPromptResponse & {
  contentId?: number;
  content_id?: number;
};

export interface JdSkuPoolItem {
  id: number;
  bizType?: 'graphic' | 'video';
  skuId: string;
  skuName: string;
  catL1: string;
  catL2: string;
  catL3: string;
  skillCluster?: string;
  skillClusterLabel?: string;
  maxCount: number;
  assignDate: string;
  sourceSheet: string;
  nodeKey: string;
  nodeIndex: number;
  nodeLabel: string;
  nodeRange: string;
  dayInNode: number;
  collectedTitle: string;
  productUrl: string;
  coverUrl: string;
  price: number;
  brand: string;
  shopName: string;
  mainImages: string[];
  skuImages: string[];
  detailImages: string[];
  props: Record<string, string>;
  skuSpecs?: Record<string, Record<string, string>>;
  directions: JdDirectionSlot[];
  imageFilter?: JdSkuImageFilter;
  multiview?: JdSkuMultiview;
  collectStatus: 'pending' | 'success' | 'failed' | 'manual';
  collectAttempts?: number;
  collectSource: string;
  collectError: string;
  collectedAt: number;
  orgId: number;
  orgName: string;
  creatorId: number;
  creatorName: string;
  createdAt: number;
  updatedAt: number;
  autoProducing?: boolean;
  producedCount: number;
  approvedCount: number;
  excellentCount: number;
  pendingCount: number;
  rejectedCount: number;
  forbiddenRisk?: string;
  items: JdContentItem[];
}

export interface JdDailySheetStat {
  date: string;
  dayInNode: number;
  hasSheet: boolean;
  sourceSheet?: string;
  totalSkus: number;
  collectedSkus: number;
  totalSlots: number;
  producedPosts: number;
  approvedPosts: number;
  excellentPosts: number;
}

export interface JdCycleNodeSummary {
  nodeKey: string;
  nodeIndex: number;
  label: string;
  startDate: string;
  endDate: string;
  importedDays: number;
  totalSkus: number;
  collectedSkus: number;
  totalSlots: number;
  producedPosts: number;
  approvedPosts: number;
  excellentPosts: number;
  days: JdDailySheetStat[];
}

export interface JdScheduleInfo {
  anchorDate: string;
  effectiveAnchorDate: string;
  nodes: JdCycleNodeSummary[];
}

export interface JdSkillClusterOption {
  key: string;
  label: string;
  total: number;
  pending: number;
}

export interface JdSkuPoolListResponse {
  items: JdSkuPoolItem[];
  summary: {
    totalSkus: number;
    collectedSkus: number;
    manualSalvageSkus?: number;
    pendingCollectSkus?: number;
    failedCollectSkus?: number;
    producedSkus: number;
    partialSkus?: number;
    fullSkus?: number;
    riskOrRejectedSkus?: number;
    multiviewReadySkus?: number;
    totalSlots: number;
    producedPosts: number;
    producedVideos?: number;
    approvedPosts: number;
    approvedVideos?: number;
    excellentPosts: number;
    pendingAuditPosts?: number;
  };
  categories: {
    catL1: string[];
    catL2: string[];
    catL3: string[];
  };
  categoryCounts?: {
    catL1?: Record<string, number>;
    catL2?: Record<string, number>;
    catL3?: Record<string, number>;
    maxCount?: Record<string, number>;
  };
  skillClusters?: JdSkillClusterOption[];
  schedule?: JdScheduleInfo;
}

export interface JdCollectJobStatus {
  jobId: string;
  running: boolean;
  scopeLabel: string;
  concurrency?: number;
  maxAttempts?: number;
  total: number;
  done: number;
  succeeded: number;
  failed: number;
  firstPass?: number;
  retriedPass?: number;
  totalRetries?: number;
  rateLimitedCount?: number;
  elapsedMs?: number;
  throughputPerMin?: number;
  currentSkus: string[];
  startedAt: number;
  finishedAt: number;
  stopReason?: string;
  failures?: Array<{ id: number; skuId: string; error: string }>;
}

export interface JdSkuPoolDetailResponse {
  item: JdSkuPoolItem;
  prevId: number;
  nextId: number;
  position: number;
  total: number;
}

export interface JdSkuImportPreviewRow {
  rowNo: number;
  skuId: string;
  skuName: string;
  catL1: string;
  catL2: string;
  catL3: string;
  rawMaxCount: number;
  maxCount: number;
  action: 'create' | 'update';
  clamped: boolean;
  forbiddenRisk?: string;
}

export interface JdSkuImportPreviewResponse {
  dryRun: true;
  assignDate?: string;
  sourceSheet?: string;
  nodeKey?: string;
  nodeIndex?: number;
  nodeLabel?: string;
  nodeRange?: string;
  dayInNode?: number;
  totalRows: number;
  willCreate: number;
  willUpdate: number;
  skipped: number;
  zeroShortfallSkipped?: number;
  clampedCount: number;
  riskCount: number;
  totalSlots: number;
  preview: JdSkuImportPreviewRow[];
}

export interface JdSkuImportCommitResponse {
  created: number;
  updated: number;
  skipped: number;
  zeroShortfallSkipped?: number;
  total: number;
  clampedCount?: number;
  riskCount?: number;
  totalSlots?: number;
  assignDate?: string;
  sourceSheet?: string;
  nodeKey?: string;
  nodeIndex?: number;
  nodeLabel?: string;
  nodeRange?: string;
  dayInNode?: number;
  autoCollectStarted?: boolean;
  autoProduceEnqueued?: number;
}

export interface JdAiSkillSummary {
  id: number;
  skillCode: string;
  name: string;
  description: string;
  scopeType: string;
  bizScope: string;
}

export interface JdAiStatusInfo {
  aiEnabled: boolean;
  chatModel: string;
  chatReady: boolean;
  imageFilterModel?: string;
  imageFilterReady?: boolean;
  copywritingModel?: string;
  copywritingReady?: boolean;
  promptGenModel?: string;
  promptGenReady?: boolean;
  multiviewModel?: string;
  multiviewReady?: boolean;
  imageModel: string;
  imageReady: boolean;
  imageRatio: string;
  imageResolution: string;
  imageQuality: string;
  imageCustomSize?: string;
  engineMode: 'builtin_sop_planner' | 'skill_ready';
  engineLabel: string;
  skills: JdAiSkillSummary[];
}

export interface JdSummary {
  total: number;
  pending: number;
  approved: number;
  rejected: number;
  online: number;
  withMedia: number;
}

// ==================== AI效能中心（Skill技能 & AI数据库 & 内部小Agent） ====================

export interface SkillFileEntry {
  path: string;
  size: number;
  sha256: string;
}

export interface SkillToolSpec {
  kind: 'builtin' | 'pip' | 'npm' | 'bin';
  name: string;
  source: string;
  status: 'ready' | 'installing' | 'missing' | 'failed';
  detail?: string;
}

export type AiCapabilityKey =
  | 'multimodal'
  | 'image'
  | 'video'
  | 'skill_agent'
  | 'ai_databank';

export interface ProjectAiMediaConfig {
  chatModel?: string;
  imageFilterModel?: string;
  copywritingModel?: string;
  promptGenModel?: string;
  multiviewModel?: string;
  imageModel?: string;
  imageResolution?: string;
  imageAspectRatio?: string;
  imageCustomSize?: string;
  imageQuality?: string;
  videoModel?: string;
  videoResolution?: string;
  videoAspectRatio?: string;
  videoDuration?: number;
  videoAudio?: boolean;
  creativeStudioEnabled?: boolean;
  tokenIsolationMode?: '' | 'strict' | 'fallback_same_group';
  chatSiteId?: number;
  imageFilterSiteId?: number;
  copywritingSiteId?: number;
  promptGenSiteId?: number;
  multiviewSiteId?: number;
  imageSiteId?: number;
  videoSiteId?: number;
  graphicPipelineMode?:
    | 'hybrid_scene_grid'
    | 'hybrid_single'
    | 'recipe_grid'
    | 'legacy'
    | string;
  costRoutingMode?: 'primary_failover' | 'cheapest_ready' | 'fixed_model' | string;
  candidateImageModels?: string[];
  enableSensorSoften?: boolean;
  enableClientQa?: boolean;
  qaRetryLimit?: number;
  enableSinglePanelRepair?: boolean;
  maxPanelRepairsPerPost?: number;
}

export interface BizProjectRegistryItem {
  projectKey: string;
  deptCode: string;
  deptLabel: string;
  projectLabel: string;
  unitLabel: string;
  databankEnabled: boolean;
  sortOrder: number;
  enabled: boolean;
  aiEnabled: boolean;
  aiCapabilities: AiCapabilityKey[];
  aiConfig?: ProjectAiMediaConfig;
  creativeStudioLocked?: boolean;
  aiRemark: string;
  aiUpdatedBy: string;
  aiUpdatedAt: number;
}

export interface AiProjectConfigSummary extends BizProjectRegistryItem {
  skillCount: number;
  materialCount: number;
}

export interface CenterSkill {
  id: number;
  skillCode: string;
  name: string;
  scopeType: 'global' | 'project';
  projectKeys: string[];
  bizScope: string;
  version: string;
  description: string;
  triggerDesc: string;
  autoInvoke: boolean;
  promptContent: string;
  linkedMaterialIds: number[];
  builtinTools: string[];
  capabilities: AiCapabilityKey[];
  requiredTools: SkillToolSpec[];
  envStatus: 'none' | 'installing' | 'ready' | 'failed';
  envLog: string;
  envUpdatedAt: number;
  files: SkillFileEntry[];
  fileCount: number;
  totalSize: number;
  enabled: boolean;
  updatedBy: string;
  updatedAt: number;
}

export interface BuiltinSkillFileSummary {
  path: string;
  content: string;
}

export interface BuiltinPlatformSkill {
  id: string;
  name: string;
  displayName: string;
  description: string;
  category: string;
  author: string;
  version: string;
  kind: 'creation' | 'agent';
  genres: string[];
  tags: string[];
  tools?: string[];
  prompt: string;
  markdownDoc?: string;
  files: BuiltinSkillFileSummary[];
  enabled: boolean;
}

export interface CenterMaterial {
  id: number;
  assetCode: string;
  title: string;
  scopeType: 'global' | 'project';
  projectKeys: string[];
  bizScope: string;
  category: string;
  tags: string;
  summary: string;
  content: string;
  indexedChars: number;
  linkedSkillCount: number;
  linkedSkillNames: string[];
  fileName: string;
  mimeType: string;
  fileSize: number;
  fileSha256: string;
  updatedBy: string;
  updatedAt: number;
}

export interface RuntimeToolProbe {
  name: string;
  available: boolean;
  version: string;
  path: string;
}

export interface AiRuntimeInfo {
  os: string;
  arch: string;
  envRoot: string;
  tools: RuntimeToolProbe[];
  llmConfigured: boolean;
  llmSource: string;
  llmModel: string;
}

export interface MaterialSearchHit {
  id: number;
  assetCode: string;
  title: string;
  scopeType: string;
  bizScope: string;
  category: string;
  summary: string;
  snippet: string;
  score: number;
  matchedBy: 'linked' | 'search';
}

export interface AgentToolCallTrace {
  tool: string;
  input: string;
  output: string;
  success: boolean;
  elapsedMs: number;
}

export interface AgentActivatedSkill {
  id: number;
  skillCode: string;
  name: string;
  bizScope: string;
  envStatus: string;
  matchReason: string;
}

export interface AgentRunRequest {
  prompt: string;
  projectKey?: string;
  skillId?: number;
}

export interface AgentRunResponse {
  mode: 'llm' | 'auto_route_preview';
  projectKey: string;
  model?: string;
  answer: string;
  activatedSkills: AgentActivatedSkill[];
  referencedMaterials: MaterialSearchHit[];
  toolCalls: AgentToolCallTrace[];
}

export type ApiScopeType = 'global' | 'project';
export type ApiKeyDirection = 'inbound' | 'outbound';

export interface TechApiKey {
  id: number;
  channel: string;
  name: string;
  direction: ApiKeyDirection;
  scopeType: ApiScopeType;
  projectKeys: string[];
  endpoint: string;
  appKey: string;
  appSecret: string;
  hasSecret?: boolean;
  extraConfig: string;
  enabled: boolean;
  remark: string;
  updatedAt: number;
}

export type PlatformPullAuthMode = 'meituan_hmac_md5' | 'hmac_sha256';

export interface PlatformPullConfig {
  bizLine: 'meituan_novel' | 'quark_account' | 'jd_graphic' | 'jd_video';
  enabled: boolean;
  supplierName: string;
  supplierCode: string;
  protocol: 'https' | 'http';
  host: string;
  authMode: PlatformPullAuthMode;
  appKey: string;
  appSecret: string;
  appSeverAuthStaticKey: string;
  strictSignCheck: boolean;
  requiredDateParam: string;
  ipWhitelist: string;
  rateLimitQps: number;
  contactNote: string;
  updatedAt: number;
  readyCount: number;
}

export interface PlatformDocPreview {
  bizLine: string;
  filename: string;
  masked: boolean;
  markdown: string;
}

export type AiProtocolMode =
  | 'auto'
  | 'openai_relay'
  | 'volc_ark'
  | 'dashscope'
  | 'sandai_cn'
  | 'minimax_cn'
  | 'anthropic'
  | 'gemini';

export type AiModality = 'multimodal' | 'image' | 'video';

export interface AiProviderSite {
  id: number;
  name: string;
  baseUrl: string;
  apiKey?: string;
  clearApiKey?: boolean;
  apiKeyMasked: string;
  hasApiKey: boolean;
  protocolMode: AiProtocolMode | string;
  region: string;
  supportedModels: string[];
  modelMapping: Record<string, string>;
  modelPrices?: Record<string, number>;
  allowAnyModel: boolean;
  priority: number;
  enabled: boolean;
  source: string;
  scopeType?: 'global' | 'project' | string;
  projectKeys?: string[];
  groupName?: string;
  lockModels?: boolean;
  lastCheckStatus: string;
  lastCheckMsg: string;
  lastCheckAt: number;
  remark: string;
  updatedAt: number;
}

export interface AiModelSiteOption {
  id: number;
  name: string;
  priority: number;
  healthy: boolean;
}

export interface AiModelCatalogItem {
  id: number;
  modelId: string;
  displayName: string;
  modality: AiModality;
  vendor: string;
  scopeType: ApiScopeType;
  projectKeys: string[];
  fixedResolution: string;
  fixedQuality: string;
  regionNote: string;
  peEnabled: boolean;
  aliases: string[];
  spec: Record<string, unknown>;
  enabled: boolean;
  sortOrder: number;
  updatedAt: number;
  preferredSiteId?: number;
  preferredSiteIds?: number[];
  availableSites?: AiModelSiteOption[];
  matchedSiteId?: number;
  matchedSiteName?: string;
  routeReady: boolean;
}

export interface ProbeSiteResponse {
  status: string;
  message: string;
  discoveredModels: string[];
  site: AiProviderSite;
}

export interface WorkplaceBusinessStats {
  totalBooks: number;
  publishedBooks: number;
  meituanPendingAudit: number;
  quarkAccountTotal: number;
  quarkAccountPending: number;
  quarkAccountExported: number;
  quarkAuthSuccess: number;
  jdGraphicTotal: number;
  jdGraphicPendingAudit: number;
  jdGraphicOnline: number;
  jdGraphicSkuImported?: number;
  jdGraphicSkuSucceeded?: number;
  jdGraphicSkuFailed?: number;
  jdGraphicSkuPending?: number;
  jdVideoTotal: number;
  jdVideoPendingAudit: number;
  jdVideoOnline: number;
}

// ==================== 6. 通用子业务治理（供应商、作业日志、业务规则、业务看板） ====================

export type GovernanceBizLine = 'meituan_novel' | 'jd_graphic' | 'jd_video';

export interface BizRuleConfig {
  bizLine: string;
  minChapterWords: number;
  minPublishChapters: number;
  requireCoverOnPublish: boolean;
  minImageCount: number;
  maxImageCount?: number;
  minTitleWords?: number;
  maxTitleWords?: number;
  minBodyWords: number;
  maxBodyWords?: number;
  maxPostsPerSku?: number;
  forbidTitleSpaceBreak?: boolean;
  requireBodyPunctuation?: boolean;
  enableCrossWordScan?: boolean;
  minDurationSec: number;
  maxDurationSec: number;
  requireSkuId: boolean;
  enableDatabankDedup: boolean;
  forbiddenWords: string;
  updatedBy: string;
  updatedAt: number;
}

export interface GovernanceRuleProjectSummary {
  bizLine: string;
  deptCode: string;
  deptLabel: string;
  projectLabel: string;
  unitLabel: string;
  quarkSettings?: QuarkAdmissionSettings;
  bizRule?: BizRuleConfig;
  templateCount: number;
  customTemplateCount: number;
  databankHistoryCount: number;
  databankWhitelistCount: number;
  dedupKeyCount: number;
  updatedBy: string;
  updatedAt: number;
}

export interface GovernanceRulesOverview {
  projects: GovernanceRuleProjectSummary[];
  templates: ImportTemplateInfo[];
}

export interface BizDatabankBatch {
  id: number;
  bizLine: string;
  databankKind: 'HISTORY' | 'WHITELIST';
  filename: string;
  fileHash: string;
  total: number;
  accepted: number;
  duplicates: number;
  rejected: number;
  keysAdded: number;
  actorId: number;
  actorName: string;
  createdAt: number;
}

export interface UnifiedDatabankItem {
  uid: string;
  id: number;
  bizLine: string;
  databankKind: 'HISTORY' | 'WHITELIST';
  channel: string;
  primaryCode: string;
  title: string;
  subTitle: string;
  url: string;
  onlineId?: string;
  copyrightHolder?: string;
  note?: string;
  authorName?: string;
  domain?: string;
  customerLevel?: string;
  submitAuthAt?: string;
  linkedAt?: string;
  authDouyin?: string;
  authXiaohongshu?: string;
  authDianping?: string;
  authCtrip?: string;
  statusTag: string;
  extraNote: string;
  filename: string;
  actorName: string;
  deletable: boolean;
  createdAt: number;
}

export interface DatabankProjectStat {
  bizLine: string;
  deptCode: string;
  deptLabel: string;
  projectLabel: string;
  historyCount: number;
  whitelistCount: number;
  dedupKeyCount: number;
  channels?: string[];
}

export interface GovernanceDatabankSummary {
  totalHistory: number;
  totalWhitelist: number;
  totalDedupKeys: number;
  byBiz: DatabankProjectStat[];
}

export interface BizSupplierStat {
  orgId: number;
  orgName: string;
  total: number;
  pending: number;
  approved: number;
  rejected: number;
  online: number;
}

export interface BizCreatorStat {
  creatorName: string;
  orgName: string;
  total: number;
  approved: number;
  online: number;
}

export interface BizBucketStat {
  name: string;
  count: number;
}

export interface JdSkuDailyStat {
  assignDate: string;
  sourceSheet: string;
  imported: number;
  succeeded: number;
  failed: number;
  pending: number;
  successRate: number;
}

export interface JdSkuAbandonedItem {
  id: number;
  skuId: string;
  skuName: string;
  catL1: string;
  catL3: string;
  assignDate: string;
  sourceSheet: string;
  collectAttempts: number;
  collectError: string;
  updatedAt: number;
}

export interface BizDashboardAnalytics {
  bizLine: string;
  total: number;
  pending: number;
  approved: number;
  rejected: number;
  online: number;
  extraCount: number;
  passRate: number;
  supplierCount: number;
  skuPoolTotal?: number;
  skuPoolSucceeded?: number;
  skuPoolFailed?: number;
  skuPoolPending?: number;
  skuDailyStats?: JdSkuDailyStat[];
  skuAbandonedItems?: JdSkuAbandonedItem[];
  buckets: BizBucketStat[];
  suppliers: BizSupplierStat[];
  creators: BizCreatorStat[];
}

export interface AdminSupplierOrgItem {
  id: number;
  name: string;
  deptCode: string;
  deptLabel: string;
  bizLine: string;
  projectScopes?: string;
  allowedProjects?: string[];
  projectLabel: string;
  bizLabel: string;
  unitLabel: string;
  managePath: string;
  active: boolean;
  groupCount: number;
  userCount: number;
  totalSubmitted: number;
  totalApproved: number;
  totalOnline: number;
  pendingReview?: number;
  createdAt: number;
}

export interface AdminBizSupplierSummary {
  deptCode: string;
  deptLabel: string;
  bizLine: string;
  projectLabel: string;
  bizLabel: string;
  unitLabel: string;
  managePath: string;
  orgCount: number;
  activeOrgCount: number;
  groupCount: number;
  userCount: number;
  totalSubmitted: number;
  totalApproved: number;
  totalOnline: number;
}

export interface AdminSupplierUserItem extends UserProfile {
  supplierBizLine: string;
  supplierBizLabel: string;
  managePath: string;
}

export interface AdminSuppliersOverview {
  totalOrgs: number;
  activeOrgs: number;
  totalGroups: number;
  totalUsers: number;
  totalSubmitted: number;
  totalApproved: number;
  totalOnline: number;
  byBiz: AdminBizSupplierSummary[];
  organizations: AdminSupplierOrgItem[];
  groups?: QuarkGroup[];
  users: AdminSupplierUserItem[];
}

export interface TableRowStat {
  name: string;
  label: string;
  rows: number;
}

export interface SystemMetricPoint {
  time: string;
  cpuPct: number;
  memPct: number;
  loadPct: number;
  netRxKBps: number;
  netTxKBps: number;
}

export interface SystemServiceItem {
  key: string;
  name: string;
  version: string;
  endpoint: string;
  status: string;
  detail: string;
}

export interface AdminSystemStatus {
  hostname: string;
  osArch: string;
  osPretty: string;
  goVersion: string;
  pid: number;
  cpuCores: number;
  cpuUsedPct: number;
  load1: number;
  load5: number;
  load15: number;
  loadUsedPct: number;
  goroutines: number;
  uptimeSec: number;
  hostMemTotalMB: number;
  hostMemUsedMB: number;
  hostMemUsedPct: number;
  goMemAllocMB: number;
  goMemSysMB: number;
  diskTotalGB: number;
  diskUsedGB: number;
  diskFreeGB: number;
  diskUsedPct: number;
  netRxKBps: number;
  netTxKBps: number;
  netTotalRxGB: number;
  netTotalTxGB: number;
  dbSizeMB: number;
  walSizeMB: number;
  sqliteVersion: string;
  journalMode: string;
  dbPingMs: number;
  internalUsers: number;
  supplierUsers: number;
  activeSupplierOrgs: number;
  skillCount: number;
  materialCount: number;
  techKeyCount: number;
  pullTotal: number;
  pullSuccessRate: number;
  pullAvgMs: number;
  tables: TableRowStat[];
  services: SystemServiceItem[];
  history: SystemMetricPoint[];
}

export interface AdminOperationLogItem {
  id: string;
  deptCode: string;
  deptLabel: string;
  bizLine: string;
  projectLabel: string;
  orgName: string;
  actorName: string;
  category: string;
  actionLabel: string;
  targetTitle: string;
  detail: string;
  createdAt: number;
}

export interface AdminOperationLogPage {
  total: number;
  items: AdminOperationLogItem[];
}

export type DailyReportChannelType = 'wecom' | 'feishu' | 'dingtalk';

export interface DailyReportConfig {
  bizLine: 'quark_account' | 'meituan_novel' | 'jd_graphic' | 'jd_video';
  enabled: boolean;
  channelType: DailyReportChannelType;
  webhookUrl: string;
  webhookMasked: string;
  hasWebhook: boolean;
  deadline: string;
  skipWeekend: boolean;
  lastSentDate: string;
  lastOfficialSentDate: string;
  lastSentAt: number;
  lastStatus: string;
  lastError: string;
  updatedBy: string;
  updatedAt: number;
}

export interface DailyReportSendLog {
  id: number;
  bizLine: string;
  reportDate: string;
  triggerType: 'auto' | 'test' | 'manual' | string;
  deadline: string;
  status: 'ok' | 'error' | string;
  contentPreview: string;
  errorMsg: string;
  durationMs: number;
  actorName: string;
  createdAt: number;
}

export interface DailyReportPreview {
  bizLine: string;
  reportDate: string;
  windowLabel: string;
  content: string;
  chunks: string[];
}

export interface DailyReportsOverview {
  configs: DailyReportConfig[];
  sends: DailyReportSendLog[];
}

export interface CloudGpuActiveBatch {
  batchId: string;
  kind: string;
  batchSize: number;
  canvas: string;
  stage: 'idle' | 'queue_wait' | 'text_encode' | 'dit_denoise' | 'vae_decode' | string;
  stepCurrent: number;
  stepTotal: number;
  elapsedSec: number;
  etaSec: number;
  activeLora?: string;
}

export interface CloudGpuNodeStatus {
  nodeId: string;
  nodeName: string;
  gpuName: string;
  endpoint: string;
  status: 'idle' | 'running' | 'offline' | 'error' | string;
  online: boolean;
  vramUsedMiB: number;
  vramTotalMiB: number;
  peakVramMiB: number;
  gpuUtilPct: number;
  tempC: number;
  powerW: number;
  queuedJobs: number;
  activeBatch?: CloudGpuActiveBatch | null;
  stats?: Record<string, unknown>;
  sourceMode: string;
  heartbeatAt: number;
  updatedAt: number;
}

export interface CloudGpuJob {
  jobId: string;
  nodeId: string;
  jobType: string;
  title: string;
  stage: string;
  status: 'QUEUED' | 'RUNNING' | 'SUCCEEDED' | 'FAILED' | 'STOPPED' | string;
  doneCount: number;
  totalCount: number;
  cachedCount: number;
  gpuCount: number;
  failedCount: number;
  concurrency: number;
  ratePerMin: number;
  etaSec: number;
  detail?: Record<string, unknown>;
  errorMsg?: string;
  startedAt: number;
  finishedAt: number;
  updatedAt: number;
}

export interface CloudGpuLogEntry {
  id: number;
  jobId: string;
  nodeId: string;
  source: 'cloud_gpu' | 'distiller' | 'system' | string;
  level: 'INFO' | 'STEP' | 'SUCCESS' | 'WARN' | 'ERROR' | string;
  stage: string;
  message: string;
  meta?: Record<string, unknown>;
  createdAt: number;
}

export interface CloudGpuOverviewResponse {
  nodes: CloudGpuNodeStatus[];
  jobs: CloudGpuJob[];
  logs: CloudGpuLogEntry[];
  latestLogId: number;
  serverTime: number;
}

export interface JdVideoVoicePersona {
  id: string;
  name: string;
  gender: 'female' | 'male' | string;
  ageGroup: string;
  style: string;
  categoryHint: string;
  preferredEngine: 'minimax' | 'doubao' | string;
  minimaxVoiceId: string;
  doubaoVoiceType: string;
  defaultSpeed: number;
}

export interface JdVideoVoicePoolResponse {
  personas: JdVideoVoicePersona[];
  minimaxReady: boolean;
  doubaoReady: boolean;
  anyReady: boolean;
}

export interface JdVideoVoiceoverSegment {
  slot: string;
  text: string;
}

export interface JdVideoJobItem {
  id: number;
  jobCode: string;
  skuPoolId: number;
  skuId: string;
  orgId: number;
  slotIndex: number;
  status:
    | 'PENDING'
    | 'KEYFRAME_RUNNING'
    | 'MAGI_SUBMITTED'
    | 'RAW_VIDEO_READY'
    | 'AUDIO_MUXING'
    | 'SUCCEEDED'
    | 'FAILED'
    | string;
  audioMode: 'voiceover' | 'ambient_bgm' | string;
  voicePoolId: string;
  engineUsed: string;
  keyframeUrl: string;
  magiAiTaskId: string;
  magiUpstreamId: string;
  durationSec: number;
  title: string;
  voiceoverSegments?: JdVideoVoiceoverSegment[];
  overlayBadges?: string[];
  timelinePrompt?: string;
  contentId: number;
  errorMsg?: string;
  creatorName: string;
  createdAt: number;
  updatedAt: number;
}

export interface JdVideoBatchJobStatus {
  running: boolean;
  stopRequested: boolean;
  total: number;
  done: number;
  succeeded: number;
  failed: number;
  currentSkuIds: string[];
  recentJobIds: number[];
  lastError?: string;
  startedAt: number;
  finishedAt: number;
}

export type JdVideoSkuListResponse = JdSkuPoolListResponse;

export interface JdVideoRecipeMeta {
  jobId: number;
  jobCode: string;
  skuPoolId: number;
  skuId: string;
  slotIndex: number;
  directionTag: string;
  audioMode: 'voiceover' | 'ambient_bgm' | string;
  voicePoolId: string;
  voiceName?: string;
  engineUsed?: string;
  bodyZone?: string;
  keyframeUrl?: string;
  magiAiTaskId?: string;
  magiUpstreamId?: string;
  title: string;
  voiceoverText?: string;
  voiceoverSegments?: JdVideoVoiceoverSegment[];
  overlayBadges?: string[];
  timelinePrompt?: string;
}

export interface JdVideoRemuxReq {
  audioMode?: 'voiceover' | 'ambient_bgm';
  voicePoolId?: string;
  title?: string;
  voiceoverText?: string;
  overlayBadges?: string[];
}
