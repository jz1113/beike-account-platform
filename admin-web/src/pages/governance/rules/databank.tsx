import {
  CloudUploadOutlined,
  DownloadOutlined,
  FileSearchOutlined,
  SearchOutlined,
} from '@ant-design/icons';
import { PageContainer } from '@ant-design/pro-components';
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { useAccess, useSearchParams } from '@umijs/max';
import {
  App,
  Button,
  Card,
  DatePicker,
  Empty,
  Flex,
  Input,
  Popconfirm,
  Select,
  Space,
  Table,
  Tag,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import dayjs, { type Dayjs } from 'dayjs';
import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { BrandLogo, PlatformLogo } from '@/components';
import { governanceApi } from '@/services/manage/governance';
import { downloadWithAuth } from '@/services/manage/transport';
import type {
  ImportTemplateInfo,
  UnifiedDatabankItem,
} from '@/services/manage/types';
import {
  BIZ_SCOPE_META,
  BIZ_SCOPE_ORDER,
  type ConcreteGovernanceBiz,
  SUPPLIER_DEPT_META,
  SUPPLIER_DEPT_ORDER,
  type SupplierDeptKey,
} from '../components/GovernanceScopeBar';
import { DatabankDedupModal, DatabankImportModal } from './DatabankModals';

const { Text } = Typography;

const BIZ_TEMPLATE_KIND_MAP: Record<
  ConcreteGovernanceBiz,
  { historyKind: string; whitelistKind?: string }
> = {
  quark_account: {
    historyKind: 'HISTORY',
    whitelistKind: 'QUARK_CUSTOMER',
  },
  meituan_novel: {
    historyKind: 'MEITUAN_DATABANK',
  },
  jd_graphic: {
    historyKind: 'JD_GRAPHIC_DATABANK',
  },
  jd_video: {
    historyKind: 'JD_VIDEO_DATABANK',
  },
};

function resolveAuthTagColor(status?: string): string {
  if (!status) return 'default';
  if (status.includes('成功')) return 'success';
  if (status.includes('失败')) return 'error';
  if (status.includes('解除')) return 'warning';
  if (status.includes('授权中')) return 'processing';
  return 'default';
}

function getKindOptions(biz: ConcreteGovernanceBiz) {
  if (biz === 'quark_account') {
    return [
      { label: '历史查重底库', value: 'HISTORY' as const },
      { label: '官方客户授权库', value: 'WHITELIST' as const },
    ];
  }
  if (biz === 'meituan_novel') {
    return [
      { label: '历史版权查重库', value: 'HISTORY' as const },
      { label: '官方授权/白名单库', value: 'WHITELIST' as const },
    ];
  }
  return [
    { label: '历史SKU与稿件库', value: 'HISTORY' as const },
    { label: '官方授权/白名单库', value: 'WHITELIST' as const },
  ];
}

function getSearchPlaceholder(
  biz: ConcreteGovernanceBiz,
  kind: 'HISTORY' | 'WHITELIST',
): string {
  if (biz === 'quark_account') {
    return kind === 'WHITELIST'
      ? '搜索夸克名称 / 外站作者 / 领域 / 主页'
      : '搜索账号昵称 / 账号 ID / 主页链接';
  }
  if (biz === 'meituan_novel') {
    return '搜索书名 / 外部书号 / 作者 / 版权方';
  }
  if (biz === 'jd_graphic') {
    return '搜索图文标题 / SKU编号 / 商品 / 线上ID';
  }
  return '搜索短视频标题 / SKU编号 / 商品 / 线上ID';
}

function renderLinkCell(v?: string) {
  if (v?.startsWith('http')) {
    return (
      <a href={v} target="_blank" rel="noreferrer">
        {v}
      </a>
    );
  }
  return v || <Text type="secondary">-</Text>;
}

function getDedupRuleHint(biz: ConcreteGovernanceBiz): string {
  if (biz === 'quark_account') {
    return '按平台、账号 ID、规范主页链接三级强排重';
  }
  if (biz === 'meituan_novel') {
    return '按外部书号、书名+作者、源站链接自动拦截重复立项';
  }
  if (biz === 'jd_graphic') {
    return '按京东 SKU 编号、种草图文标题、线上内容 ID 自动排重';
  }
  return '按京东 SKU 编号、短视频标题、线上内容 ID 自动排重';
}

const GovernanceRulesDatabankPage: React.FC = () => {
  const { message } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();

  const isAdmin = Boolean(access.isPlatformAdmin);

  const allowedProjects = useMemo<ConcreteGovernanceBiz[]>(() => {
    if (isAdmin) return BIZ_SCOPE_ORDER;
    return BIZ_SCOPE_ORDER.filter((pk) => {
      if (pk === 'quark_account') return access.canQuarkInternalAudit;
      if (pk === 'meituan_novel') return access.canViewMeituan;
      if (pk === 'jd_graphic') return access.canViewJdGraphic;
      if (pk === 'jd_video') return access.canViewJdVideo;
      return false;
    });
  }, [isAdmin, access]);

  const allowedDepts = useMemo<SupplierDeptKey[]>(() => {
    const set = new Set(allowedProjects.map((p) => BIZ_SCOPE_META[p].deptKey));
    return SUPPLIER_DEPT_ORDER.filter((d) => set.has(d));
  }, [allowedProjects]);

  const urlBiz = searchParams.get('biz') as ConcreteGovernanceBiz | null;
  const initialBiz: ConcreteGovernanceBiz =
    urlBiz && allowedProjects.includes(urlBiz)
      ? urlBiz
      : allowedProjects[0] || 'quark_account';
  const initialKind: 'HISTORY' | 'WHITELIST' =
    searchParams.get('tab') === 'library' ? 'WHITELIST' : 'HISTORY';

  const [activeBiz, setActiveBiz] = useState<ConcreteGovernanceBiz>(initialBiz);
  const [lastBizByDept, setLastBizByDept] = useState<
    Partial<Record<SupplierDeptKey, ConcreteGovernanceBiz>>
  >({});
  const [databankKind, setDatabankKind] = useState<'HISTORY' | 'WHITELIST'>(
    initialKind,
  );
  const [channelFilter, setChannelFilter] = useState<string>('ALL');
  const [keywordInput, setKeywordInput] = useState('');
  const [appliedKeyword, setAppliedKeyword] = useState('');
  const [page, setPage] = useState(1);

  // 夸克官方客户授权库扩展筛选（仅选中夸克引入 + WHITELIST 时展示）
  const [libLinked, setLibLinked] = useState('');
  const [libChannelResult, setLibChannelResult] = useState('');
  const [libSubmitRange, setLibSubmitRange] = useState<
    [Dayjs | null, Dayjs | null] | null
  >(null);
  const [libLinkedRange, setLibLinkedRange] = useState<
    [Dayjs | null, Dayjs | null] | null
  >(null);

  const [importModalOpen, setImportModalOpen] = useState(false);
  const [dedupModalOpen, setDedupModalOpen] = useState(
    searchParams.get('dedup') === '1',
  );

  // URL ?biz= 变更时同步业务线（例如从「规则与模板」跳转携带参数）
  useEffect(() => {
    if (urlBiz && allowedProjects.includes(urlBiz) && urlBiz !== activeBiz) {
      setActiveBiz(urlBiz);
      setChannelFilter('ALL');
      setLibLinked('');
      setLibChannelResult('');
      setLibSubmitRange(null);
      setLibLinkedRange(null);
      setPage(1);
    } else if (
      allowedProjects.length > 0 &&
      !allowedProjects.includes(activeBiz)
    ) {
      setActiveBiz(allowedProjects[0]);
    }
  }, [urlBiz, allowedProjects, activeBiz]);

  const activeDept = BIZ_SCOPE_META[activeBiz].deptKey;
  const activeDeptMeta = SUPPLIER_DEPT_META[activeDept];
  const currentDeptProjects = useMemo(
    () => activeDeptMeta.projects.filter((pk) => allowedProjects.includes(pk)),
    [activeDeptMeta, allowedProjects],
  );

  const handleSwitchBiz = useCallback(
    (nextBiz: ConcreteGovernanceBiz) => {
      const dept = BIZ_SCOPE_META[nextBiz].deptKey;
      setLastBizByDept((prev) => ({ ...prev, [dept]: nextBiz }));
      if (nextBiz === activeBiz) return;
      setActiveBiz(nextBiz);
      setChannelFilter('ALL');
      setKeywordInput('');
      setAppliedKeyword('');
      setLibLinked('');
      setLibChannelResult('');
      setLibSubmitRange(null);
      setLibLinkedRange(null);
      setPage(1);
      const nextParams = new URLSearchParams(searchParams);
      nextParams.set('biz', nextBiz);
      setSearchParams(nextParams, { replace: true });
    },
    [activeBiz, searchParams, setSearchParams],
  );

  const handleSwitchDept = useCallback(
    (nextDept: SupplierDeptKey) => {
      const deptProjs = SUPPLIER_DEPT_META[nextDept].projects.filter((p) =>
        allowedProjects.includes(p),
      );
      if (deptProjs.length === 0) return;
      const remembered = lastBizByDept[nextDept];
      const targetBiz =
        remembered && deptProjs.includes(remembered)
          ? remembered
          : deptProjs[0];
      handleSwitchBiz(targetBiz);
    },
    [allowedProjects, lastBizByDept, handleSwitchBiz],
  );

  const isQuarkWhitelistMode =
    activeBiz === 'quark_account' && databankKind === 'WHITELIST';

  const libSubmitStart = libSubmitRange?.[0]
    ? libSubmitRange[0].format('YYYY-MM-DD')
    : undefined;
  const libSubmitEnd = libSubmitRange?.[1]
    ? libSubmitRange[1].format('YYYY-MM-DD')
    : undefined;
  const libLinkedStart = libLinkedRange?.[0]
    ? libLinkedRange[0].format('YYYY-MM-DD')
    : undefined;
  const libLinkedEnd = libLinkedRange?.[1]
    ? libLinkedRange[1].format('YYYY-MM-DD')
    : undefined;

  const { data: summary } = useQuery({
    queryKey: ['governance-databank-summary'],
    queryFn: () => governanceApi.getGovernanceDatabankSummary(),
    enabled: allowedProjects.length > 0,
  });

  const { data: rulesOverview } = useQuery({
    queryKey: ['governance-rules-overview'],
    queryFn: () => governanceApi.getGovernanceRulesOverview(),
    enabled: allowedProjects.length > 0,
  });

  const { data: itemsPage, isLoading } = useQuery({
    queryKey: [
      'governance-databank-items',
      activeBiz,
      databankKind,
      channelFilter,
      appliedKeyword,
      libLinked,
      libChannelResult,
      libSubmitStart,
      libSubmitEnd,
      libLinkedStart,
      libLinkedEnd,
      page,
    ],
    queryFn: () =>
      governanceApi.listGovernanceDatabankItems({
        bizLine: activeBiz,
        databankKind,
        channel: channelFilter === 'ALL' ? '' : channelFilter,
        keyword: appliedKeyword || undefined,
        linked: isQuarkWhitelistMode ? libLinked || undefined : undefined,
        channelResult: isQuarkWhitelistMode
          ? libChannelResult || undefined
          : undefined,
        submitStart: isQuarkWhitelistMode ? libSubmitStart : undefined,
        submitEnd: isQuarkWhitelistMode ? libSubmitEnd : undefined,
        linkedStart: isQuarkWhitelistMode ? libLinkedStart : undefined,
        linkedEnd: isQuarkWhitelistMode ? libLinkedEnd : undefined,
        page,
        pageSize: 50,
      }),
    enabled: allowedProjects.length > 0,
    placeholderData: keepPreviousData,
  });

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({
        queryKey: ['governance-databank-summary'],
      }),
      queryClient.invalidateQueries({
        queryKey: ['governance-databank-items'],
      }),
      queryClient.invalidateQueries({
        queryKey: ['governance-rules-overview'],
      }),
      queryClient.invalidateQueries({ queryKey: ['quark-accounts-summary'] }),
    ]);
  };

  const activeStat = useMemo(
    () => summary?.byBiz.find((b) => b.bizLine === activeBiz),
    [summary, activeBiz],
  );

  // 联动「规则与模板」中自定义过的底库表头列名
  const getColTitle = useCallback(
    (
      tplKind: string,
      systemField: string,
      fallback: string,
      defaultSystemRaw?: string,
    ): string => {
      const templates: ImportTemplateInfo[] = rulesOverview?.templates || [];
      const tpl = templates.find(
        (t) => t.kind === tplKind && (!t.bizLine || t.bizLine === activeBiz),
      );
      const col = tpl?.columns?.find((c) => c.field === systemField);
      const hdr = col?.header?.replace(/\*+$/, '').trim();
      if (!hdr) return fallback;
      if (defaultSystemRaw && hdr === defaultSystemRaw) return fallback;
      return hdr;
    },
    [rulesOverview?.templates, activeBiz],
  );

  const channelOptions = useMemo(() => {
    if (activeBiz === 'quark_account') {
      return [
        { label: '全部平台', value: 'ALL' },
        { label: '抖音', value: '抖音' },
        { label: '小红书', value: '小红书' },
        ...(databankKind === 'HISTORY'
          ? [{ label: '哔哩哔哩', value: 'B站' }]
          : []),
      ];
    }
    const dynamic = activeStat?.channels || [];
    if (activeBiz === 'meituan_novel') {
      const merged = Array.from(new Set(['男频', '女频', ...dynamic]));
      return [
        { label: '全部频道', value: 'ALL' },
        ...merged.map((c) => ({ label: c, value: c })),
      ];
    }
    if (dynamic.length === 0) return [];
    return [
      { label: '全部投放阵地', value: 'ALL' },
      ...dynamic.map((c) => ({ label: c, value: c })),
    ];
  }, [activeBiz, databankKind, activeStat?.channels]);

  const deleteColumn = useMemo<ColumnsType<UnifiedDatabankItem>[number]>(
    () => ({
      title: '操作',
      width: 85,
      align: 'center',
      fixed: 'right',
      render: (_, r) => (
        <Popconfirm
          title="确认删除该条底库记录？删除后将释放对应的查重主键。"
          onConfirm={async () => {
            await governanceApi.deleteGovernanceDatabankItem(r.bizLine, r.id);
            message.success('底库记录已删除并释放排重键');
            await refreshAll();
          }}
        >
          <a style={{ color: 'var(--ant-red-7)' }}>删除</a>
        </Popconfirm>
      ),
    }),
    [message],
  );

  const columns: ColumnsType<UnifiedDatabankItem> = useMemo(() => {
    if (activeBiz === 'quark_account' && databankKind === 'HISTORY') {
      return [
        {
          title: getColTitle('HISTORY', '平台', '平台'),
          dataIndex: 'channel',
          width: 115,
          render: (v: string) =>
            v ? (
              <Space size={6} align="center">
                <PlatformLogo platform={v} size={18} />
                <span>{v}</span>
              </Space>
            ) : (
              <Text type="secondary">-</Text>
            ),
        },
        {
          title: getColTitle('HISTORY', '账号昵称', '账号昵称'),
          dataIndex: 'title',
          width: 205,
          ellipsis: true,
          render: (v: string) => <Text strong>{v || '-'}</Text>,
        },
        {
          title: getColTitle('HISTORY', 'id', '账号 ID', 'id'),
          dataIndex: 'primaryCode',
          width: 185,
          ellipsis: true,
          render: (v: string) => (
            <Text style={{ fontVariantNumeric: 'tabular-nums' }}>
              {v || '-'}
            </Text>
          ),
        },
        {
          title: getColTitle('HISTORY', '主页链接', '规范主页链接'),
          dataIndex: 'url',
          ellipsis: true,
          render: (v: string) => renderLinkCell(v),
        },
        {
          title: '排重状态',
          dataIndex: 'statusTag',
          width: 145,
          render: (v: string) => (
            <Tag color="blue" style={{ margin: 0, fontSize: 11.5 }}>
              {v || '历史查重键已锁定'}
            </Tag>
          ),
        },
        {
          title: '导入批次文件',
          dataIndex: 'filename',
          width: 195,
          ellipsis: true,
          render: (v: string) => v || '-',
        },
        {
          title: '入库时间',
          dataIndex: 'createdAt',
          width: 150,
          align: 'center',
          render: (v: number) =>
            v ? (
              <Text
                style={{ fontSize: 12, fontVariantNumeric: 'tabular-nums' }}
              >
                {dayjs(v).format('YYYY-MM-DD HH:mm')}
              </Text>
            ) : (
              '-'
            ),
        },
      ];
    }

    if (activeBiz === 'quark_account' && databankKind === 'WHITELIST') {
      return [
        {
          title: getColTitle('QUARK_CUSTOMER', '平台', '平台'),
          dataIndex: 'channel',
          width: 105,
          render: (v: string) =>
            v ? (
              <Space size={6} align="center">
                <PlatformLogo platform={v} size={18} />
                <span>{v}</span>
              </Space>
            ) : (
              <Text type="secondary">-</Text>
            ),
        },
        {
          title: getColTitle('QUARK_CUSTOMER', '账号名称', '夸克账号名称'),
          dataIndex: 'title',
          width: 165,
          ellipsis: true,
          render: (v: string) => <Text strong>{v || '-'}</Text>,
        },
        {
          title: getColTitle('QUARK_CUSTOMER', '作者名称', '外站作者名称'),
          dataIndex: 'authorName',
          width: 165,
          ellipsis: true,
          render: (v: string) => v || <Text type="secondary">-</Text>,
        },
        {
          title: getColTitle('QUARK_CUSTOMER', '领域', '领域'),
          dataIndex: 'domain',
          width: 105,
          ellipsis: true,
          render: (v: string) =>
            v ? (
              <Tag style={{ margin: 0 }}>{v}</Tag>
            ) : (
              <Text type="secondary">-</Text>
            ),
        },
        {
          title: getColTitle('QUARK_CUSTOMER', '作者等级', '作者等级'),
          dataIndex: 'customerLevel',
          width: 95,
          align: 'center',
          render: (v: string) =>
            v ? (
              <Tag color="gold" style={{ margin: 0 }}>
                {v}
              </Tag>
            ) : (
              <Text type="secondary">-</Text>
            ),
        },
        {
          title: getColTitle('QUARK_CUSTOMER', '主页链接', '主页链接'),
          dataIndex: 'url',
          width: 230,
          ellipsis: true,
          render: (v: string) => renderLinkCell(v),
        },
        {
          title: '渠道授权状态',
          width: 195,
          render: (_, r) => (
            <Space size={[4, 4]} wrap>
              <Tag
                color={resolveAuthTagColor(r.statusTag)}
                style={{ margin: 0, fontSize: 11.5 }}
              >
                {r.statusTag || '授权中'}
              </Tag>
              {r.authDianping && (
                <Tag style={{ margin: 0, fontSize: 11 }}>
                  点评:{r.authDianping}
                </Tag>
              )}
              {r.authCtrip && (
                <Tag style={{ margin: 0, fontSize: 11 }}>
                  携程:{r.authCtrip}
                </Tag>
              )}
            </Space>
          ),
        },
        {
          title: getColTitle('QUARK_CUSTOMER', '操作时间', '提交授权时间'),
          dataIndex: 'submitAuthAt',
          width: 160,
          render: (v: string) =>
            v ? (
              <Text
                style={{ fontSize: 12, fontVariantNumeric: 'tabular-nums' }}
              >
                {v}
              </Text>
            ) : (
              <Text type="secondary">-</Text>
            ),
        },
        {
          title: getColTitle('QUARK_CUSTOMER', '关联时间', '后台关联时间'),
          dataIndex: 'linkedAt',
          width: 160,
          render: (v: string) =>
            v ? (
              <Text
                style={{ fontSize: 12, fontVariantNumeric: 'tabular-nums' }}
              >
                {v}
              </Text>
            ) : (
              <Tag style={{ margin: 0, fontSize: 11.5 }}>待关联</Tag>
            ),
        },
        {
          title: '来源批次文件',
          dataIndex: 'filename',
          width: 180,
          ellipsis: true,
          render: (v: string) => v || '-',
        },
        {
          title: '同步时间',
          dataIndex: 'createdAt',
          width: 148,
          align: 'center',
          render: (v: number) =>
            v ? (
              <Text
                style={{ fontSize: 12, fontVariantNumeric: 'tabular-nums' }}
              >
                {dayjs(v).format('YYYY-MM-DD HH:mm')}
              </Text>
            ) : (
              '-'
            ),
        },
      ];
    }

    if (activeBiz === 'meituan_novel') {
      return [
        {
          title: getColTitle('MEITUAN_DATABANK', '外部书号', '外部书号'),
          dataIndex: 'primaryCode',
          width: 155,
          ellipsis: true,
          render: (v: string) => (
            <Text style={{ fontVariantNumeric: 'tabular-nums' }}>
              {v || '-'}
            </Text>
          ),
        },
        {
          title: getColTitle('MEITUAN_DATABANK', '书名', '书名'),
          dataIndex: 'title',
          width: 220,
          ellipsis: true,
          render: (v: string) => <Text strong>{v || '-'}</Text>,
        },
        {
          title: getColTitle('MEITUAN_DATABANK', '作者名', '作者名'),
          width: 140,
          ellipsis: true,
          render: (_, r) =>
            r.authorName || r.subTitle || <Text type="secondary">-</Text>,
        },
        {
          title: getColTitle('MEITUAN_DATABANK', '分类频道', '分类频道'),
          dataIndex: 'channel',
          width: 120,
          render: (v: string) =>
            v ? (
              <Tag style={{ margin: 0 }}>{v}</Tag>
            ) : (
              <Text type="secondary">-</Text>
            ),
        },
        {
          title: getColTitle('MEITUAN_DATABANK', '版权方', '版权方'),
          dataIndex: 'copyrightHolder',
          width: 155,
          ellipsis: true,
          render: (v: string) =>
            v ? (
              <Tag color="gold" style={{ margin: 0 }}>
                {v}
              </Tag>
            ) : (
              <Text type="secondary">-</Text>
            ),
        },
        {
          title: getColTitle('MEITUAN_DATABANK', '源站链接', '源站链接'),
          dataIndex: 'url',
          width: 220,
          ellipsis: true,
          render: (v: string) => renderLinkCell(v),
        },
        {
          title: getColTitle('MEITUAN_DATABANK', '备注', '备注'),
          dataIndex: 'note',
          width: 170,
          ellipsis: true,
          render: (v: string) => v || <Text type="secondary">-</Text>,
        },
        {
          title: '导入批次文件',
          dataIndex: 'filename',
          width: 175,
          ellipsis: true,
          render: (v: string) => v || '-',
        },
        {
          title: '入库时间',
          dataIndex: 'createdAt',
          width: 148,
          align: 'center',
          render: (v: number) =>
            v ? (
              <Text
                style={{ fontSize: 12, fontVariantNumeric: 'tabular-nums' }}
              >
                {dayjs(v).format('YYYY-MM-DD HH:mm')}
              </Text>
            ) : (
              '-'
            ),
        },
        deleteColumn,
      ];
    }

    // 京东图文 / 京东视频专属表头
    const tplKind = BIZ_TEMPLATE_KIND_MAP[activeBiz].historyKind;
    const titleField = activeBiz === 'jd_video' ? '短视频标题' : '种草图文标题';

    return [
      {
        title: getColTitle(tplKind, '京东SKU编号', '京东SKU编号'),
        dataIndex: 'primaryCode',
        width: 160,
        ellipsis: true,
        render: (v: string) => (
          <Text style={{ fontVariantNumeric: 'tabular-nums' }}>{v || '-'}</Text>
        ),
      },
      {
        title: getColTitle(tplKind, titleField, titleField),
        dataIndex: 'title',
        width: 235,
        ellipsis: true,
        render: (v: string) => <Text strong>{v || '-'}</Text>,
      },
      {
        title: getColTitle(tplKind, '关联商品名称', '关联商品名称'),
        dataIndex: 'subTitle',
        width: 185,
        ellipsis: true,
        render: (v: string) => v || <Text type="secondary">-</Text>,
      },
      {
        title: getColTitle(tplKind, '投放阵地', '投放阵地'),
        dataIndex: 'channel',
        width: 130,
        render: (v: string) =>
          v ? (
            <Tag style={{ margin: 0 }}>{v}</Tag>
          ) : (
            <Text type="secondary">-</Text>
          ),
      },
      {
        title: getColTitle(tplKind, '线上内容ID', '线上内容ID'),
        dataIndex: 'onlineId',
        width: 160,
        ellipsis: true,
        render: (v: string) => (
          <Text style={{ fontVariantNumeric: 'tabular-nums' }}>{v || '-'}</Text>
        ),
      },
      {
        title: getColTitle(tplKind, '商品链接', '商品链接'),
        dataIndex: 'url',
        width: 210,
        ellipsis: true,
        render: (v: string) => renderLinkCell(v),
      },
      {
        title: getColTitle(tplKind, '备注', '备注'),
        dataIndex: 'note',
        width: 160,
        ellipsis: true,
        render: (v: string) => v || <Text type="secondary">-</Text>,
      },
      {
        title: '导入批次文件',
        dataIndex: 'filename',
        width: 175,
        ellipsis: true,
        render: (v: string) => v || '-',
      },
      {
        title: '入库时间',
        dataIndex: 'createdAt',
        width: 148,
        align: 'center',
        render: (v: number) =>
          v ? (
            <Text style={{ fontSize: 12, fontVariantNumeric: 'tabular-nums' }}>
              {dayjs(v).format('YYYY-MM-DD HH:mm')}
            </Text>
          ) : (
            '-'
          ),
      },
      deleteColumn,
    ];
  }, [activeBiz, databankKind, getColTitle, deleteColumn]);

  const kindOptions = useMemo(() => getKindOptions(activeBiz), [activeBiz]);
  const activeKindLabel =
    kindOptions.find((k) => k.value === databankKind)?.label || '数据底库';
  const activeBizMeta = BIZ_SCOPE_META[activeBiz];

  const handleExport = () => {
    const p = new URLSearchParams();
    p.set('bizLine', activeBiz);
    p.set('databankKind', databankKind);
    if (channelFilter !== 'ALL') {
      p.set('channel', channelFilter);
      if (activeBiz === 'quark_account') {
        p.set('platform', channelFilter);
      }
    }
    if (appliedKeyword) p.set('keyword', appliedKeyword);
    if (isQuarkWhitelistMode) {
      if (libLinked) p.set('linked', libLinked);
      if (libChannelResult) p.set('channelResult', libChannelResult);
      if (libSubmitStart) p.set('submitStart', libSubmitStart);
      if (libSubmitEnd) p.set('submitEnd', libSubmitEnd);
      if (libLinkedStart) p.set('linkedStart', libLinkedStart);
      if (libLinkedEnd) p.set('linkedEnd', libLinkedEnd);
    }
    void downloadWithAuth(
      `/api/governance/databank/export.xlsx?${p.toString()}`,
      `${activeBizMeta.shortLabel}_${activeKindLabel}_${dayjs().format('YYYYMMDD')}.xlsx`,
    );
  };

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      {allowedProjects.length === 0 ? (
        <Card variant="outlined" style={{ borderRadius: 12 }}>
          <Empty description="当前账号暂无数据底库查看权限" />
        </Card>
      ) : (
        <>
          <Card
            size="small"
            variant="outlined"
            style={{
              borderRadius: 12,
              marginBottom: 12,
              borderLeft: `3px solid ${activeBizMeta.color}`,
            }}
            styles={{ body: { padding: '12px 18px' } }}
          >
            <Flex justify="space-between" align="center" wrap gap={12}>
              <Space size={10} wrap align="center">
                <Space size={6} align="center">
                  <BrandLogo brand={activeDept} size={18} />
                  <Text type="secondary" style={{ fontSize: 13 }}>
                    {activeDeptMeta.label}
                  </Text>
                </Space>
                <Text type="secondary">/</Text>
                <Space size={6} align="center">
                  {activeBizMeta.icon}
                  <Text strong style={{ fontSize: 14.5 }}>
                    {activeBizMeta.shortLabel}
                  </Text>
                </Space>
                <Text type="secondary" style={{ fontSize: 12.5 }}>
                  {getDedupRuleHint(activeBiz)}
                </Text>
              </Space>

              <Space size={8} wrap>
                <button
                  type="button"
                  onClick={() => {
                    setDatabankKind('HISTORY');
                    setChannelFilter('ALL');
                    setPage(1);
                  }}
                  style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: 6,
                    padding: '4px 11px',
                    borderRadius: 8,
                    border:
                      databankKind === 'HISTORY'
                        ? `1px solid ${activeBizMeta.color}`
                        : '1px solid var(--ant-color-border-secondary)',
                    background:
                      databankKind === 'HISTORY'
                        ? `color-mix(in srgb, ${activeBizMeta.color} 12%, var(--ant-color-bg-container))`
                        : 'var(--ant-color-bg-container)',
                    color:
                      databankKind === 'HISTORY'
                        ? activeBizMeta.color
                        : 'var(--ant-color-text-secondary)',
                    fontSize: 12.5,
                    cursor: 'pointer',
                  }}
                >
                  <span>{kindOptions[0].label}</span>
                  <strong style={{ fontVariantNumeric: 'tabular-nums' }}>
                    {(activeStat?.historyCount || 0).toLocaleString()}
                  </strong>
                </button>

                <button
                  type="button"
                  onClick={() => {
                    setDatabankKind('WHITELIST');
                    setChannelFilter('ALL');
                    setPage(1);
                  }}
                  style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: 6,
                    padding: '4px 11px',
                    borderRadius: 8,
                    border:
                      databankKind === 'WHITELIST'
                        ? `1px solid ${activeBizMeta.color}`
                        : '1px solid var(--ant-color-border-secondary)',
                    background:
                      databankKind === 'WHITELIST'
                        ? `color-mix(in srgb, ${activeBizMeta.color} 12%, var(--ant-color-bg-container))`
                        : 'var(--ant-color-bg-container)',
                    color:
                      databankKind === 'WHITELIST'
                        ? activeBizMeta.color
                        : 'var(--ant-color-text-secondary)',
                    fontSize: 12.5,
                    cursor: 'pointer',
                  }}
                >
                  <span>{kindOptions[1].label}</span>
                  <strong style={{ fontVariantNumeric: 'tabular-nums' }}>
                    {(activeStat?.whitelistCount || 0).toLocaleString()}
                  </strong>
                </button>

                <Tag
                  style={{
                    margin: 0,
                    padding: '4px 10px',
                    borderRadius: 8,
                    fontSize: 12.5,
                    fontVariantNumeric: 'tabular-nums',
                  }}
                >
                  排重键{' '}
                  <b>{(activeStat?.dedupKeyCount || 0).toLocaleString()}</b>
                </Tag>
              </Space>
            </Flex>
          </Card>

          <Card
            size="small"
            variant="outlined"
            style={{ borderRadius: 12 }}
            styles={{ body: { padding: '14px 18px' } }}
          >
            <Flex
              justify="space-between"
              align="center"
              wrap
              gap={10}
              style={{ marginBottom: 12 }}
            >
              <Space wrap size={8}>
                {allowedDepts.length > 1 && (
                  <Select
                    style={{ width: 136 }}
                    value={activeDept}
                    onChange={(v) => handleSwitchDept(v as SupplierDeptKey)}
                    options={allowedDepts.map((dk) => {
                      const dm = SUPPLIER_DEPT_META[dk];
                      return {
                        value: dk,
                        label: (
                          <Space size={6} align="center">
                            <BrandLogo brand={dk} size={15} />
                            <span>{dm.label}</span>
                          </Space>
                        ),
                      };
                    })}
                  />
                )}

                {allowedProjects.length > 1 && (
                  <Select
                    style={{ width: 142 }}
                    value={activeBiz}
                    onChange={(v) =>
                      handleSwitchBiz(v as ConcreteGovernanceBiz)
                    }
                    options={currentDeptProjects.map((pk) => {
                      const pm = BIZ_SCOPE_META[pk];
                      return {
                        value: pk,
                        label: (
                          <Space size={6} align="center">
                            {pm.icon}
                            <span>{pm.shortLabel}</span>
                          </Space>
                        ),
                      };
                    })}
                  />
                )}

                <Select
                  style={{ width: 165 }}
                  value={databankKind}
                  onChange={(v) => {
                    setDatabankKind(v);
                    setChannelFilter('ALL');
                    setPage(1);
                  }}
                  options={kindOptions}
                />

                {channelOptions.length > 0 && (
                  <Select
                    style={{ width: 130 }}
                    value={channelFilter}
                    onChange={(v) => {
                      setChannelFilter(v);
                      setPage(1);
                    }}
                    options={channelOptions}
                  />
                )}

                {isQuarkWhitelistMode && (
                  <>
                    <Select
                      style={{ width: 110 }}
                      value={libLinked}
                      onChange={(v) => {
                        setLibLinked(v);
                        setPage(1);
                      }}
                      options={[
                        { label: '全部关联', value: '' },
                        { label: '已关联', value: 'linked' },
                        { label: '待关联', value: 'pending' },
                      ]}
                    />
                    <Select
                      style={{ width: 115 }}
                      value={libChannelResult}
                      onChange={(v) => {
                        setLibChannelResult(v);
                        setPage(1);
                      }}
                      options={[
                        { label: '全部结果', value: '' },
                        { label: '授权成功', value: '授权成功' },
                        { label: '授权中', value: '授权中' },
                        { label: '授权失败', value: '授权失败' },
                        { label: '解除授权', value: '解除授权' },
                      ]}
                    />
                    <DatePicker.RangePicker
                      placeholder={['提交授权起', '提交授权止']}
                      value={libSubmitRange}
                      onChange={(vals) => {
                        setLibSubmitRange(vals);
                        setPage(1);
                      }}
                    />
                    <DatePicker.RangePicker
                      placeholder={['关联起', '关联止']}
                      value={libLinkedRange}
                      onChange={(vals) => {
                        setLibLinkedRange(vals);
                        setPage(1);
                      }}
                    />
                  </>
                )}

                <Input
                  style={{ width: 255 }}
                  allowClear
                  prefix={
                    <SearchOutlined
                      style={{ color: 'var(--ant-color-text-secondary)' }}
                    />
                  }
                  placeholder={getSearchPlaceholder(activeBiz, databankKind)}
                  value={keywordInput}
                  onChange={(e) => {
                    setKeywordInput(e.target.value);
                    if (!e.target.value) {
                      setAppliedKeyword('');
                      setPage(1);
                    }
                  }}
                  onPressEnter={() => {
                    setAppliedKeyword(keywordInput.trim());
                    setPage(1);
                  }}
                />
                <Button
                  onClick={() => {
                    setAppliedKeyword(keywordInput.trim());
                    setPage(1);
                  }}
                >
                  查询
                </Button>
              </Space>

              <Space wrap size={8}>
                <Button
                  icon={<FileSearchOutlined />}
                  style={{ height: 32, borderRadius: 8 }}
                  onClick={() => setDedupModalOpen(true)}
                >
                  只读批量查重
                </Button>

                {activeBiz === 'quark_account' &&
                  databankKind === 'HISTORY' && (
                    <Button
                      style={{ height: 32, borderRadius: 8 }}
                      onClick={() =>
                        void downloadWithAuth(
                          '/api/quark/rejections.xlsx?kind=HISTORY',
                          '历史库导入异常明细.xlsx',
                        )
                      }
                    >
                      异常明细
                    </Button>
                  )}

                <Button
                  icon={<DownloadOutlined />}
                  style={{ height: 32, borderRadius: 8 }}
                  onClick={handleExport}
                >
                  导出底库
                </Button>

                <Button
                  type="primary"
                  icon={<CloudUploadOutlined />}
                  style={{ height: 32, borderRadius: 8 }}
                  onClick={() => setImportModalOpen(true)}
                >
                  导入底库数据
                </Button>
              </Space>
            </Flex>

            {isQuarkWhitelistMode && itemsPage?.libSummary && (
              <Flex wrap gap={8} style={{ marginBottom: 10 }}>
                <Tag color="blue" style={{ margin: 0 }}>
                  总档案 {itemsPage.libSummary.total.toLocaleString()}
                </Tag>
                <Tag color="cyan" style={{ margin: 0 }}>
                  已关联 {itemsPage.libSummary.linkedCount.toLocaleString()}
                </Tag>
                <Tag style={{ margin: 0 }}>
                  待关联 {itemsPage.libSummary.pendingLink.toLocaleString()}
                </Tag>
                <Tag color="success" style={{ margin: 0 }}>
                  授权成功 {itemsPage.libSummary.authSuccess.toLocaleString()}
                </Tag>
                <Tag color="processing" style={{ margin: 0 }}>
                  授权中 {itemsPage.libSummary.authPending.toLocaleString()}
                </Tag>
                <Tag color="error" style={{ margin: 0 }}>
                  授权失败 {itemsPage.libSummary.authFailed.toLocaleString()}
                </Tag>
                <Tag color="warning" style={{ margin: 0 }}>
                  解除授权 {itemsPage.libSummary.authRevoked.toLocaleString()}
                </Tag>
              </Flex>
            )}

            <Table<UnifiedDatabankItem>
              bordered
              size="middle"
              rowKey="uid"
              loading={isLoading}
              dataSource={itemsPage?.items || []}
              scroll={{ x: isQuarkWhitelistMode ? 1720 : 1480 }}
              pagination={{
                current: page,
                pageSize: 50,
                total: itemsPage?.total ?? 0,
                showSizeChanger: false,
                showQuickJumper: true,
                showTotal: (t) => `共 ${t.toLocaleString()} 条`,
                onChange: (p) => setPage(p),
              }}
              locale={{
                emptyText: (
                  <Empty
                    description={`当前「${activeBizMeta.shortLabel}」暂无${activeKindLabel}记录，点击右上角「导入底库数据」即可沉淀`}
                  />
                ),
              }}
              columns={columns}
            />
          </Card>

          <DatabankImportModal
            open={importModalOpen}
            allowedProjects={allowedProjects}
            defaultBizLine={activeBiz}
            defaultKind={databankKind}
            onClose={() => setImportModalOpen(false)}
            onImported={refreshAll}
          />

          <DatabankDedupModal
            open={dedupModalOpen}
            allowedProjects={allowedProjects}
            defaultBizLine={activeBiz}
            summary={summary}
            onClose={() => setDedupModalOpen(false)}
          />
        </>
      )}
    </PageContainer>
  );
};

export default GovernanceRulesDatabankPage;
