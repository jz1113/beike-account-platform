import type { PlatformPullConfig } from '@/services/novel/types';

export type PlatformPullBizKey = PlatformPullConfig['bizLine'];

export interface StandardEndpointSpec {
  key: string;
  code: string;
  method: 'GET';
  path: string;
  queryTemplate: string;
  name: string;
  requiredParams: string;
}

export interface PlatformBizDisplayMeta {
  bizLine: PlatformPullBizKey;
  title: string;
  deptLabel: string;
  channelName: string;
  hasPullGateway: boolean;
  modeDesc: string;
  authBadge: string;
  readyUnit: string;
  readyHint: string;
  workspacePath: string;
}

export const PLATFORM_BIZ_ORDER: PlatformPullBizKey[] = [
  'meituan_novel',
  'quark_account',
  'jd_graphic',
  'jd_video',
];

export const PLATFORM_BIZ_META: Record<
  PlatformPullBizKey,
  PlatformBizDisplayMeta
> = {
  meituan_novel: {
    bizLine: 'meituan_novel',
    title: '美团 · 美团小说',
    deptLabel: '美团业务',
    channelName: '美团-小说业务',
    hasPullGateway: true,
    modeDesc: '已接入美团小说三方供稿标准拉取网关（5 大 GET 接口）',
    authBadge: 'HMAC-SHA1 + MD5',
    readyUnit: '本',
    readyHint: '已开放美团拉取书籍',
    workspacePath: '/meituan/novel/books',
  },
  quark_account: {
    bizLine: 'quark_account',
    title: '阿里 · 夸克引入',
    deptLabel: '阿里业务',
    channelName: '阿里-夸克引入',
    hasPullGateway: false,
    modeDesc:
      '当前采用标准表格导入 / 导出交付流转，暂未接入三方平台自动化拉取或推送接口',
    authBadge: '表格导入导出',
    readyUnit: '个',
    readyHint: '夸克达人台账',
    workspacePath: '/ali/quark/accounts',
  },
  jd_graphic: {
    bizLine: 'jd_graphic',
    title: '京东 · 京东图文',
    deptLabel: '京东业务',
    channelName: '京东-图文业务',
    hasPullGateway: false,
    modeDesc: '当前采用标准表格台账与人工回传流转，暂未接入京东平台自动化接口',
    authBadge: '表格台账流转',
    readyUnit: '篇',
    readyHint: '京东图文台账',
    workspacePath: '/jd/graphic',
  },
  jd_video: {
    bizLine: 'jd_video',
    title: '京东 · 京东视频',
    deptLabel: '京东业务',
    channelName: '京东-视频业务',
    hasPullGateway: false,
    modeDesc: '当前采用标准表格台账与人工回传流转，暂未接入京东平台自动化接口',
    authBadge: '表格台账流转',
    readyUnit: '条',
    readyHint: '京东视频台账',
    workspacePath: '/jd/video',
  },
};

export const MEITUAN_STANDARD_ENDPOINTS: StandardEndpointSpec[] = [
  {
    key: 'book_list',
    code: '2.1',
    method: 'GET',
    path: '/sign/book/list',
    queryTemplate: 'sign={sign}',
    name: '查询供应商书籍列表',
    requiredParams: 'sign',
  },
  {
    key: 'book_info',
    code: '2.2',
    method: 'GET',
    path: '/book/info',
    queryTemplate: 'bookId={bookId}&sign={sign}',
    name: '查询书籍详情信息',
    requiredParams: 'bookId, sign',
  },
  {
    key: 'volume_list',
    code: '2.3',
    method: 'GET',
    path: '/volume/list',
    queryTemplate: 'bookId={bookId}&sign={sign}',
    name: '查询书籍关联卷列表',
    requiredParams: 'bookId, sign',
  },
  {
    key: 'chapter_list',
    code: '2.4',
    method: 'GET',
    path: '/chapter/list',
    queryTemplate: 'bookId={bookId}&sign={sign}',
    name: '查询书籍关联章节列表',
    requiredParams: 'bookId, sign',
  },
  {
    key: 'chapter_content',
    code: '2.5',
    method: 'GET',
    path: '/chapter/content',
    queryTemplate: 'bookId={bookId}&chapterId={chapterId}&sign={sign}',
    name: '查询章节正文内容',
    requiredParams: 'bookId, chapterId, sign',
  },
];
