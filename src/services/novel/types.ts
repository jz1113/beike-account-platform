export type Cate1Name = '男频' | '女频' | '出版';
export type BookStatus = 1 | 2 | 3;
export type BookGrade = 'S' | 'A' | 'B' | 'C';
export type PriceType = 1 | 2;

export type UserRole = 'admin' | 'biz_lead' | 'biz_auditor' | 'biz_uploader';
export type DeptCode = 'platform' | 'ali' | 'meituan' | 'jd' | 'supplier';
export type ProjectKey =
  | 'quark_account'
  | 'meituan_novel'
  | 'jd_graphic'
  | 'jd_video';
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
  kind:
    | 'SUPPLIER'
    | 'HISTORY'
    | 'DISTRIBUTION'
    | 'QUARK_SUPPLIER'
    | 'QUARK_CUSTOMER'
    | 'HIGH_VALUE';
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
  followers?: number;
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
  followers?: number;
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
  totalRows: number;
  matchedRows: number;
  unmatchedRows: number;
  approvedRows: number;
  rejectedRows: number;
  pendingRows: number;
  conflictRows: number;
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
  approved: number;
  rejected: number;
  createdAt: number;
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
  screenshotUrl: string;
  auditStatus: 'pending' | 'approved' | 'rejected';
  auditNote: string;
  source: string;
  createdAt: number;
  updatedAt: number;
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
  kind: 'SUPPLIER' | 'CUSTOMER' | 'HIGH_VALUE';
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
  douyinSuccess: number;
  douyinFailed?: number;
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

// ==================== 京东-图文业务 & 京东-视频业务 ====================

export type JdBizType = 'graphic' | 'video';

export interface JdMediaFile {
  name: string;
  storedName: string;
  url: string;
  mimeType: string;
  size: number;
}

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

export interface JdSummary {
  total: number;
  pending: number;
  approved: number;
  rejected: number;
  online: number;
  withMedia: number;
}

// ==================== 数据中心（真实文件存储） ====================

export interface SkillFileEntry {
  path: string;
  size: number;
  sha256: string;
}

export interface CenterSkill {
  id: number;
  skillCode: string;
  name: string;
  bizScope: string;
  version: string;
  description: string;
  promptContent: string;
  files: SkillFileEntry[];
  fileCount: number;
  totalSize: number;
  enabled: boolean;
  updatedBy: string;
  updatedAt: number;
}

export interface CenterMaterial {
  id: number;
  title: string;
  bizScope: string;
  category: string;
  tags: string;
  summary: string;
  content: string;
  fileName: string;
  mimeType: string;
  fileSize: number;
  fileSha256: string;
  updatedBy: string;
  updatedAt: number;
}

export interface TechApiKey {
  id: number;
  channel: string;
  name: string;
  endpoint: string;
  appKey: string;
  appSecret: string;
  extraConfig: string;
  enabled: boolean;
  remark: string;
  updatedAt: number;
}

export interface SystemConfig {
  supplierName: string;
  protocol: 'https' | 'http';
  host: string;
  appSecret: string;
  appSeverAuthStaticKey: string;
  strictSignCheck: boolean;
  requiredDateParam: string;
}

export interface PullLogItem {
  id: number;
  channel: string;
  endpoint: string;
  query: string;
  clientIp: string;
  signValid: boolean;
  statusCode: number;
  message: string;
  durationMs: number;
  createdAt: number;
}

export interface DashboardStats {
  viewerBizLine: string;
  totalBooks: number;
  publishedBooks: number;
  meituanPendingAudit: number;
  paidBooks: number;
  serialBooks: number;
  finishedBooks: number;
  totalChapters: number;
  totalWords: number;
  cate1Counts: Record<string, number>;
  quarkAccountTotal: number;
  quarkAccountPending: number;
  quarkAccountExported: number;
  quarkTotal: number;
  quarkAuthSuccess: number;
  quarkHighValue: number;
  quarkPendingAudit: number;
  jdGraphicTotal: number;
  jdGraphicPendingAudit: number;
  jdGraphicApproved: number;
  jdGraphicOnline: number;
  jdVideoTotal: number;
  jdVideoPendingAudit: number;
  jdVideoApproved: number;
  jdVideoOnline: number;
  skillCount: number;
  materialCount: number;
  techKeyCount: number;
  userCount: number;
  totalPullCount: number;
  successPullRate: number;
  avgLatencyMs: number;
  recentLogs: PullLogItem[];
  recentBooks: BookItem[];
  recentQuarkAccounts: QuarkAccount[];
  recentQuark: QuarkAuthItem[];
  recentJdGraphic: JdContentItem[];
  recentJdVideo: JdContentItem[];
}

// ==================== 6. 通用子业务治理（供应商、作业日志、业务规则、业务看板） ====================

export type GovernanceBizLine = 'meituan_novel' | 'jd_graphic' | 'jd_video';

export interface BizOperationLog {
  id: number;
  bizLine: string;
  orgId: number;
  orgName: string;
  actorId: number;
  actorName: string;
  actionType: string;
  targetTitle: string;
  detail: string;
  createdAt: number;
}

export interface BizRuleConfig {
  bizLine: string;
  minChapterWords: number;
  minPublishChapters: number;
  requireCoverOnPublish: boolean;
  minImageCount: number;
  minBodyWords: number;
  minDurationSec: number;
  maxDurationSec: number;
  requireSkuId: boolean;
  forbiddenWords: string;
  updatedBy: string;
  updatedAt: number;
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
