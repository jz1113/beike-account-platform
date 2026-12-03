import {
  CloudUploadOutlined,
  DollarOutlined,
  DownloadOutlined,
  EditOutlined,
  FileExcelOutlined,
  LinkOutlined,
  PlusOutlined,
  ReadOutlined,
  SafetyCertificateOutlined,
  SearchOutlined,
  SettingOutlined,
  UnorderedListOutlined,
} from '@ant-design/icons';
import type { ProColumns } from '@ant-design/pro-components';
import {
  DrawerForm,
  PageContainer,
  ProCard,
  ProForm,
  ProFormDependency,
  ProFormDigit,
  ProFormRadio,
  ProFormSelect,
  ProFormText,
  ProFormTextArea,
  ProTable,
} from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history, useAccess } from '@umijs/max';
import {
  Alert,
  App,
  AutoComplete,
  Avatar,
  Button,
  Col,
  Divider,
  Empty,
  Flex,
  Form,
  Input,
  Modal,
  Pagination,
  Popconfirm,
  Row,
  Segmented,
  Select,
  Space,
  Switch,
  Tag,
  Typography,
  Upload,
} from 'antd';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { KpiMetricCard } from '@/components';
import { novelApi } from '@/services/manage/novels';
import type { BookItem, ExcelImportSummary } from '@/services/manage/types';
import { MeituanSopDrawer } from './MeituanSopDrawer';
import { PricingNodeModal } from './PricingNodeModal';

const { Text } = Typography;

interface BookFormValues extends Omit<BookItem, 'price'> {
  priceYuan?: number;
  tags?: string[];
  shortType?: 'short' | 'long';
  pricingMode?: 'free' | 'chapter' | 'book';
  startPaidOrder?: number;
  chapterPriceFen?: number;
  freeViewRate?: number;
}

const STATUS_ENUM = {
  1: { text: '连载', status: 'Processing' as const },
  2: { text: '暂停', status: 'Warning' as const },
  3: { text: '完本', status: 'Success' as const },
};

const GRADE_COLORS: Record<
  string,
  Pick<React.CSSProperties, 'color' | 'backgroundColor'>
> = {
  S: { color: 'var(--ant-gold-9)', backgroundColor: 'var(--ant-gold-1)' },
  A: { color: 'var(--ant-blue-8)', backgroundColor: 'var(--ant-blue-1)' },
  B: { color: 'var(--ant-green-8)', backgroundColor: 'var(--ant-green-1)' },
  C: {
    color: 'var(--ant-color-text-secondary)',
    backgroundColor: 'var(--ant-color-bg-elevated)',
  },
};

function formatWordsWan(words: number): string {
  if (!words || words <= 0) return '0字';
  if (words >= 10000) {
    return `${(words / 10000).toFixed(2)}万字`;
  }
  return `${words.toLocaleString()}字`;
}

function parseTagList(book?: BookItem | null): string[] {
  if (!book) return [];
  const raw = `${book.bookTag || ''},${book.keyword || ''}`;
  const seen = new Set<string>();
  const out: string[] = [];
  for (const part of raw.split(/[,，]/)) {
    const val = part.trim();
    if (val && !seen.has(val)) {
      seen.add(val);
      out.push(val);
    }
  }
  return out;
}

const BookCoverCard: React.FC<{
  book: BookItem;
  onClick?: () => void;
}> = ({ book, onClick }) => {
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    setFailed(false);
  }, [book.bookId, book.coverImageUrl]);

  return (
    <div
      onClick={onClick}
      style={{
        width: 102,
        height: 136,
        flexShrink: 0,
        position: 'relative',
        borderRadius: 8,
        overflow: 'hidden',
        cursor: onClick ? 'pointer' : 'default',
        boxShadow: '0 6px 14px rgba(15, 23, 42, 0.14)',
        background:
          book.cate1Name === '女频'
            ? 'linear-gradient(145deg, #db2777 0%, #6d28d9 100%)'
            : 'linear-gradient(145deg, #1d4ed8 0%, #0f172a 100%)',
      }}
    >
      {book.coverImageUrl && !failed ? (
        <img
          src={book.coverImageUrl}
          alt={book.bookName}
          referrerPolicy="no-referrer"
          onError={() => setFailed(true)}
          style={{
            width: '100%',
            height: '100%',
            objectFit: 'cover',
            display: 'block',
          }}
        />
      ) : (
        <div
          style={{
            width: '100%',
            height: '100%',
            padding: 10,
            color: '#fff',
            display: 'flex',
            flexDirection: 'column',
            justifyContent: 'space-between',
          }}
        >
          <span style={{ fontSize: 10, opacity: 0.85 }}>
            {book.cate3Name || book.cate2Name}
          </span>
          <span
            style={{
              fontSize: 13,
              fontWeight: 700,
              lineHeight: 1.35,
              display: '-webkit-box',
              WebkitLineClamp: 3,
              WebkitBoxOrient: 'vertical',
              overflow: 'hidden',
            }}
          >
            {book.bookName}
          </span>
          <span style={{ fontSize: 10, opacity: 0.8 }}>{book.authorName}</span>
        </div>
      )}
      <span
        style={{
          position: 'absolute',
          top: 6,
          left: 6,
          padding: '1px 6px',
          borderRadius: 4,
          fontSize: 11,
          fontWeight: 700,
          ...(GRADE_COLORS[book.grade] || GRADE_COLORS.A),
          boxShadow: '0 2px 6px rgba(0,0,0,0.2)',
        }}
      >
        {book.grade}
      </span>
    </div>
  );
};

const BooksPage: React.FC = () => {
  const { message } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();
  const [bookForm] = Form.useForm<BookFormValues>();

  const [viewMode, setViewMode] = useState<'bookstore' | 'table'>('bookstore');
  const [channelFilter, setChannelFilter] = useState<string>('ALL');
  const [genreFilter, setGenreFilter] = useState<string>('ALL');
  const [statusFilter, setStatusFilter] = useState<string>('ALL');
  const [sortKey, setSortKey] = useState<'rank' | 'wordCount' | 'updated'>(
    'rank',
  );
  const [keywordSearch, setKeywordSearch] = useState<string>('');
  const [storePage, setStorePage] = useState<number>(1);
  const [storePageSize, setStorePageSize] = useState<number>(12);

  const [drawerOpen, setDrawerOpen] = useState(false);
  const [editingBook, setEditingBook] = useState<BookItem | null>(null);
  const [drawerTxtUploading, setDrawerTxtUploading] = useState(false);
  const [pendingCreateTxtFile, setPendingCreateTxtFile] = useState<File | null>(
    null,
  );
  const pricingSyncedBookRef = useRef<string>('');

  // 合并「批量入库」弹窗（Excel 书单导入 + 单链接采集）
  const [importModalOpen, setImportModalOpen] = useState(false);
  const [importTab, setImportTab] = useState<'excel' | 'url'>('excel');
  const [excelScrapeSrc, setExcelScrapeSrc] = useState(true);
  const [excelAutoPublish, setExcelAutoPublish] = useState(true);
  const [excelImporting, setExcelImporting] = useState(false);
  const [excelSummary, setExcelSummary] = useState<ExcelImportSummary | null>(
    null,
  );
  const [urlScraping, setUrlScraping] = useState(false);
  const [urlForm, setUrlForm] = useState({
    sourceUrl: '',
    bookName: '',
    channel: '男频',
    rawCategory: '世情故事',
    targetWordCount: 0,
    recommendTitle: '',
    autoPublish: true,
  });

  // 运营台账多选批量配置付费弹窗
  const [pricingModalOpen, setPricingModalOpen] = useState(false);
  const [pricingBatchIds, setPricingBatchIds] = useState<string[]>([]);

  const [sopOpen, setSopOpen] = useState(false);
  const [sopTab, setSopTab] = useState<'sop' | 'check'>('sop');
  const [sopBookId, setSopBookId] = useState<string>('');

  const [selectedRowKeys, setSelectedRowKeys] = useState<React.Key[]>([]);
  const [batchLoading, setBatchLoading] = useState(false);

  const { data: books = [], isLoading } = useQuery({
    queryKey: ['novel-books'],
    queryFn: () => novelApi.listBooks(),
  });

  const { data: editingBookChapters = [], isFetched: chaptersFetched } =
    useQuery({
      queryKey: ['novel-chapters', editingBook?.bookId],
      queryFn: () => novelApi.listChapters(editingBook?.bookId || ''),
      enabled: drawerOpen && Boolean(editingBook?.bookId),
    });

  useEffect(() => {
    if (!drawerOpen) {
      pricingSyncedBookRef.current = '';
      setPendingCreateTxtFile(null);
      return;
    }
    if (!editingBook || !chaptersFetched) return;
    if (pricingSyncedBookRef.current === editingBook.bookId) return;

    pricingSyncedBookRef.current = editingBook.bookId;
    const sorted = [...editingBookChapters].sort(
      (a, b) => a.chapterIndex - b.chapterIndex,
    );
    const firstPaidIdx = sorted.findIndex((c) => c.isPaid);
    const firstPaidCh = firstPaidIdx >= 0 ? sorted[firstPaidIdx] : undefined;

    bookForm.setFieldsValue({
      pricingMode: !editingBook.isPaid
        ? 'free'
        : editingBook.priceType === 2
          ? 'book'
          : 'chapter',
      startPaidOrder: firstPaidIdx >= 0 ? firstPaidIdx + 1 : 3,
      chapterPriceFen:
        firstPaidCh?.price && firstPaidCh.price > 0 ? firstPaidCh.price : 15,
      freeViewRate:
        firstPaidCh?.freeViewRate !== undefined ? firstPaidCh.freeViewRate : 30,
    });
  }, [drawerOpen, editingBook, editingBookChapters, chaptersFetched, bookForm]);

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['novel-books'] }),
      queryClient.invalidateQueries({ queryKey: ['novel-dashboard-stats'] }),
      ...(editingBook
        ? [
            queryClient.invalidateQueries({
              queryKey: ['novel-chapters', editingBook.bookId],
            }),
          ]
        : []),
    ]);
  };

  const metrics = useMemo(() => {
    const total = books.length;
    const male = books.filter((b) => b.cate1Name === '男频').length;
    const female = books.filter((b) => b.cate1Name === '女频').length;
    const totalChapters = books.reduce((s, b) => s + (b.chapterCount ?? 0), 0);
    const actualWords = books.reduce((s, b) => s + (b.wordCount || 0), 0);
    const paidBooks = books.filter((b) => b.isPaid).length;
    const freeBooks = total - paidBooks;
    const onlineCount = books.filter((b) => b.publishedToMeituan).length;
    return {
      total,
      male,
      female,
      totalChapters,
      actualWords,
      paidBooks,
      freeBooks,
      onlineCount,
    };
  }, [books]);

  const genreCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const b of books) {
      if (channelFilter !== 'ALL' && b.cate1Name !== channelFilter) continue;
      const g = (b.cate3Name || b.cate2Name || '其他').trim();
      counts.set(g, (counts.get(g) || 0) + 1);
    }
    return Array.from(counts.entries()).sort((a, b) => b[1] - a[1]);
  }, [books, channelFilter]);

  const storeFilteredBooks = useMemo(() => {
    const q = keywordSearch.trim().toLowerCase();
    const list = books.filter((b) => {
      if (channelFilter !== 'ALL' && b.cate1Name !== channelFilter)
        return false;
      if (genreFilter !== 'ALL') {
        const g = (b.cate3Name || b.cate2Name || '其他').trim();
        if (g !== genreFilter) return false;
      }
      if (statusFilter === 'paid' && !b.isPaid) return false;
      if (statusFilter === 'free' && b.isPaid) return false;
      if (statusFilter === 'online' && !b.publishedToMeituan) return false;
      if (statusFilter === 'offline' && b.publishedToMeituan) return false;
      if (statusFilter === 'partial' && b.contentStatus !== 'partial_preview')
        return false;
      if (q) {
        const hay =
          `${b.bookId} ${b.bookName} ${b.authorName} ${b.cate2Name} ${b.cate3Name} ${b.keyword} ${b.bookTag}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
    list.sort((a, b) => {
      if (sortKey === 'wordCount') return b.wordCount - a.wordCount;
      if (sortKey === 'updated')
        return b.lastChapterUpdateTime - a.lastChapterUpdateTime;
      return a.rank - b.rank;
    });
    return list;
  }, [books, channelFilter, genreFilter, statusFilter, keywordSearch, sortKey]);

  const pagedStoreBooks = useMemo(() => {
    const start = (storePage - 1) * storePageSize;
    return storeFilteredBooks.slice(start, start + storePageSize);
  }, [storeFilteredBooks, storePage, storePageSize]);

  useEffect(() => {
    setStorePage(1);
  }, [channelFilter, genreFilter, statusFilter, keywordSearch, sortKey]);

  const openBookSettingsDrawer = (book: BookItem | null) => {
    setEditingBook(book);
    setDrawerOpen(true);
  };

  const columns: ProColumns<BookItem>[] = [
    {
      title: '序号',
      dataIndex: 'rank',
      width: 66,
      search: false,
      sorter: (a, b) => a.rank - b.rank,
    },
    {
      title: '书籍信息',
      dataIndex: 'bookName',
      width: 270,
      render: (_, record) => (
        <Space align="start" size={10}>
          <Avatar
            shape="square"
            size={48}
            src={record.coverImageUrl || undefined}
            style={{
              flexShrink: 0,
              borderRadius: 6,
              background: 'var(--ant-color-primary-bg)',
              color: 'var(--ant-blue-7)',
            }}
          >
            {record.bookName.slice(0, 1)}
          </Avatar>
          <div style={{ minWidth: 0 }}>
            <a
              style={{ fontWeight: 600, display: 'block', marginBottom: 2 }}
              onClick={() =>
                history.push(
                  `/novel/reader?bookId=${encodeURIComponent(record.bookId)}`,
                )
              }
            >
              {record.bookName}
            </a>
            <Space size={6} wrap>
              <Text type="secondary" style={{ fontSize: 12 }}>
                {record.bookId}
              </Text>
              <Text type="secondary" style={{ fontSize: 12 }}>
                · {record.authorName}
              </Text>
            </Space>
          </div>
        </Space>
      ),
    },
    {
      title: '频道 / 类目',
      dataIndex: 'cate1Name',
      width: 170,
      valueType: 'select',
      valueEnum: {
        男频: { text: '男频' },
        女频: { text: '女频' },
        出版: { text: '出版' },
      },
      render: (_, record) => (
        <div>
          <Space size={4}>
            <Tag color="blue">{record.cate1Name}</Tag>
            <Tag>{record.cate2Name}</Tag>
          </Space>
          {record.cate3Name && (
            <div
              style={{
                fontSize: 12,
                color: 'var(--ant-color-text-secondary)',
                marginTop: 2,
              }}
            >
              {record.cate3Name}
            </div>
          )}
        </div>
      ),
    },
    {
      title: '状态 / 稿件',
      dataIndex: 'bookStatus',
      width: 125,
      valueEnum: STATUS_ENUM,
      render: (_, record) => (
        <Flex vertical gap={4}>
          <Tag color={record.bookStatus === 3 ? 'success' : 'processing'}>
            {STATUS_ENUM[record.bookStatus]?.text || '连载'} · {record.grade}级
          </Tag>
          {record.contentStatus === 'partial_preview' ? (
            <Tag color="orange">待补全稿件</Tag>
          ) : record.contentStatus === 'empty' ? (
            <Tag color="red">待导入正文</Tag>
          ) : (
            <Tag color="green">正稿已齐</Tag>
          )}
        </Flex>
      ),
    },
    {
      title: '计费模式',
      dataIndex: 'isPaid',
      width: 135,
      search: false,
      render: (_, record) => {
        if (!record.isPaid) {
          return <Tag color="green">免费阅读</Tag>;
        }
        if (record.priceType === 2) {
          return (
            <Tag color="orange">
              整本 ¥{((record.price || 0) / 100).toFixed(2)}
            </Tag>
          );
        }
        return <Tag color="purple">分章付费</Tag>;
      },
    },
    {
      title: '章节 / 字数',
      dataIndex: 'wordCount',
      search: false,
      width: 135,
      sorter: (a, b) => a.wordCount - b.wordCount,
      render: (_, record) => (
        <div>
          <div>{record.chapterCount ?? 0} 章</div>
          <Text type="secondary" style={{ fontSize: 12 }}>
            {record.wordCount.toLocaleString()} 字
          </Text>
        </div>
      ),
    },
    {
      title: '审核状态',
      dataIndex: 'auditStatus',
      width: 105,
      valueType: 'select',
      valueEnum: {
        pending: { text: '待审核', status: 'Processing' },
        approved: { text: '已通过', status: 'Success' },
        rejected: { text: '已驳回', status: 'Error' },
      },
      render: (_, record) => {
        const st = record.auditStatus || 'pending';
        if (st === 'approved') return <Tag color="success">已通过</Tag>;
        if (st === 'rejected') return <Tag color="error">已驳回</Tag>;
        return <Tag color="processing">待审核</Tag>;
      },
    },
    {
      title: '开放美团拉取',
      dataIndex: 'publishedToMeituan',
      width: 115,
      valueType: 'select',
      valueEnum: {
        true: { text: '已上架' },
        false: { text: '未上架' },
      },
      render: (_, record) =>
        access.canPublishBook ? (
          <Switch
            checked={record.publishedToMeituan}
            checkedChildren="上架"
            unCheckedChildren="下架"
            onChange={async (checked) => {
              await novelApi.setBookPublish(record.bookId, checked);
              message.success(
                checked
                  ? `《${record.bookName}》已开放美团拉取`
                  : `《${record.bookName}》已下架`,
              );
              await refreshAll();
            }}
          />
        ) : (
          <Tag color={record.publishedToMeituan ? 'success' : 'default'}>
            {record.publishedToMeituan ? '已上架' : '待审核'}
          </Tag>
        ),
    },
    {
      title: '操作',
      valueType: 'option',
      width: 280,
      fixed: 'right',
      render: (_, record) =>
        [
          <a
            key="read"
            onClick={() =>
              history.push(
                `/novel/reader?bookId=${encodeURIComponent(record.bookId)}`,
              )
            }
          >
            阅读
          </a>,
          <a
            key="chapters"
            onClick={() =>
              history.push(
                `/novel/chapters?bookId=${encodeURIComponent(record.bookId)}`,
              )
            }
          >
            修改
          </a>,
          access.canEditBook ? (
            <a key="edit" onClick={() => openBookSettingsDrawer(record)}>
              设置
            </a>
          ) : null,
          access.canAuditData && record.auditStatus !== 'approved' ? (
            <a
              key="audit-pass"
              style={{ color: 'var(--ant-green-8)' }}
              onClick={async () => {
                await novelApi.auditBook(record.bookId, 'approved');
                message.success(`《${record.bookName}》已审核通过`);
                await refreshAll();
              }}
            >
              通过
            </a>
          ) : null,
          access.canAuditData && record.auditStatus !== 'rejected' ? (
            <Popconfirm
              key="audit-reject"
              title="确认驳回该书稿？"
              description="驳回后将自动下架并退回修改。"
              onConfirm={async () => {
                await novelApi.auditBook(record.bookId, 'rejected');
                message.success(`《${record.bookName}》已驳回`);
                await refreshAll();
              }}
            >
              <a style={{ color: 'var(--ant-orange-8)' }}>驳回</a>
            </Popconfirm>
          ) : null,
          <a
            key="check"
            onClick={() => {
              setSopBookId(record.bookId);
              setSopTab('check');
              setSopOpen(true);
            }}
          >
            上架核验
          </a>,
          access.canDeleteBook ? (
            <Popconfirm
              key="delete"
              title="确认删除该书籍？"
              description="将同步删除全部章节内容。"
              onConfirm={async () => {
                await novelApi.deleteBook(record.bookId);
                message.success('书籍已删除');
                await refreshAll();
              }}
            >
              <a style={{ color: 'var(--ant-red-7)' }}>删除</a>
            </Popconfirm>
          ) : null,
        ].filter(Boolean),
    },
  ];

  const nextNewBookId = useMemo(() => {
    const used = new Set(books.map((b) => b.bookId));
    let maxSeq = books.length;
    for (const b of books) {
      const m = /(\d+)$/.exec(b.bookId);
      if (m) {
        const n = Number.parseInt(m[1], 10);
        if (Number.isFinite(n) && n > maxSeq) maxSeq = n;
      }
    }
    const prefix = access.isSupplier
      ? `MTS${Number(access.orgId || 0)}_`
      : 'MT';
    let seq = maxSeq + 1;
    let cand = `${prefix}${String(seq).padStart(4, '0')}`;
    while (used.has(cand)) {
      seq += 1;
      cand = `${prefix}${String(seq).padStart(4, '0')}`;
    }
    return cand;
  }, [books, access.isSupplier, access.orgId]);

  const initialFormValues: Partial<BookFormValues> = editingBook
    ? {
        ...editingBook,
        tags: parseTagList(editingBook),
        shortType: editingBook.isShort ? 'short' : 'long',
        pricingMode: !editingBook.isPaid
          ? 'free'
          : editingBook.priceType === 2
            ? 'book'
            : 'chapter',
        priceYuan:
          editingBook.price && editingBook.price > 0
            ? Number((editingBook.price / 100).toFixed(2))
            : 9.9,
        startPaidOrder: 3,
        chapterPriceFen: 15,
        freeViewRate: 30,
      }
    : {
        bookId: nextNewBookId,
        cate1Name: '男频',
        bookStatus: 3,
        rank: books.length + 1,
        grade: 'A',
        isShort: true,
        shortType: 'short',
        tags: [],
        pricingMode: 'free',
        priceYuan: 9.9,
        startPaidOrder: 3,
        chapterPriceFen: 15,
        freeViewRate: 30,
        wordCount: 0,
        publishedToMeituan: access.canPublishBook,
        coverImageUrl: '',
      };

  const runBatch = async (
    action: 'publish' | 'unpublish' | 'approve' | 'reject' | 'delete',
  ) => {
    if (selectedRowKeys.length === 0) return;
    setBatchLoading(true);
    try {
      const res = await novelApi.batchBooksAction(
        selectedRowKeys.map(String),
        action,
      );
      message.success(`批量操作完成，共影响 ${res.affected} 本书籍`);
      setSelectedRowKeys([]);
      await refreshAll();
    } finally {
      setBatchLoading(false);
    }
  };

  // 顶部操作区精简为 3 个核心业务按钮
  const actionToolbarButtons = [
    access.canEditBook ? (
      <Button
        key="batch-import"
        icon={<FileExcelOutlined />}
        onClick={() => {
          setExcelSummary(null);
          setImportTab('excel');
          setImportModalOpen(true);
        }}
      >
        批量入库
      </Button>
    ) : null,
    access.canExportBookList ? (
      <Button
        key="export-xlsx"
        icon={<DownloadOutlined />}
        onClick={() => void novelApi.exportBooksXlsx('published')}
      >
        导出合作书单
      </Button>
    ) : null,
    access.canEditBook ? (
      <Button
        key="create"
        type="primary"
        icon={<PlusOutlined />}
        onClick={() => openBookSettingsDrawer(null)}
      >
        新增作品
      </Button>
    ) : null,
  ].filter(Boolean);

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      <Flex
        justify="space-between"
        align="center"
        wrap="wrap"
        gap={12}
        style={{ marginBottom: 14 }}
      >
        <Space size={10} wrap>
          <Text strong style={{ fontSize: 16 }}>
            美团小说书库
          </Text>
          <Text type="secondary" style={{ fontSize: 12.5 }}>
            书目管理、正文审校与合作书单供稿
          </Text>
        </Space>
        <Space size={12} wrap>
          <Button
            type="link"
            size="small"
            icon={<SafetyCertificateOutlined />}
            onClick={() => {
              setSopTab('sop');
              setSopBookId(books[0]?.bookId || '');
              setSopOpen(true);
            }}
          >
            合作提报指南
          </Button>
          <Segmented
            value={viewMode}
            onChange={(v) => setViewMode(v as 'bookstore' | 'table')}
            options={[
              {
                label: '书城视图',
                value: 'bookstore',
                icon: <ReadOutlined />,
              },
              {
                label: '运营台账',
                value: 'table',
                icon: <UnorderedListOutlined />,
              },
            ]}
          />
        </Space>
      </Flex>

      {/* 4 维核心经营 KPI */}
      <Row gutter={[14, 14]} style={{ marginBottom: 16 }} align="stretch">
        <Col xs={12} md={6}>
          <KpiMetricCard
            title="在库合作书目"
            value={metrics.total}
            suffixText="本"
            tone="blue"
            loading={isLoading}
            footerText={`男频 ${metrics.male} 本 · 女频 ${metrics.female} 本`}
          />
        </Col>
        <Col xs={12} md={6}>
          <KpiMetricCard
            title="已开放美团拉取"
            value={metrics.onlineCount}
            suffixText={
              metrics.total > 0
                ? `${Math.round((metrics.onlineCount / metrics.total) * 1000) / 10}%`
                : undefined
            }
            tone="green"
            loading={isLoading}
            footerText="已通过合规核验并供美团拉取"
          />
        </Col>
        <Col xs={12} md={6}>
          <KpiMetricCard
            title="总章节 / 在库字数"
            value={metrics.totalChapters}
            suffixText="章"
            tone="indigo"
            loading={isLoading}
            footerText={`累计正文字数 ${formatWordsWan(metrics.actualWords)}`}
          />
        </Col>
        <Col xs={12} md={6}>
          <KpiMetricCard
            title="付费节点配置"
            value={metrics.paidBooks}
            suffixText="本付费"
            tone="amber"
            loading={isLoading}
            footerText={`免费书目 ${metrics.freeBooks} 本`}
          />
        </Col>
      </Row>

      {viewMode === 'bookstore' ? (
        <Flex vertical gap={16}>
          <ProCard variant="outlined" style={{ borderRadius: 12 }}>
            <Flex vertical gap={12}>
              <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
                <Space wrap size={8}>
                  <Text strong style={{ width: 48 }}>
                    频道：
                  </Text>
                  {[
                    { label: `全部 (${books.length})`, value: 'ALL' },
                    { label: `男频 (${metrics.male})`, value: '男频' },
                    { label: `女频 (${metrics.female})`, value: '女频' },
                    { label: '出版', value: '出版' },
                  ].map((item) => (
                    <Tag.CheckableTag
                      key={item.value}
                      checked={channelFilter === item.value}
                      onChange={() => {
                        setChannelFilter(item.value);
                        setGenreFilter('ALL');
                      }}
                      style={{
                        padding: '3px 12px',
                        borderRadius: 16,
                        fontSize: 13,
                      }}
                    >
                      {item.label}
                    </Tag.CheckableTag>
                  ))}
                </Space>
                <Space wrap size={8}>
                  {actionToolbarButtons}
                </Space>
              </Flex>

              <Flex align="start" gap={8} wrap="wrap">
                <Text strong style={{ width: 48, lineHeight: '26px' }}>
                  题材：
                </Text>
                <Space wrap size={[6, 6]} style={{ flex: 1 }}>
                  <Tag.CheckableTag
                    checked={genreFilter === 'ALL'}
                    onChange={() => setGenreFilter('ALL')}
                    style={{ padding: '2px 10px', borderRadius: 14 }}
                  >
                    全部题材
                  </Tag.CheckableTag>
                  {genreCounts.map(([g, cnt]) => (
                    <Tag.CheckableTag
                      key={g}
                      checked={genreFilter === g}
                      onChange={() =>
                        setGenreFilter(genreFilter === g ? 'ALL' : g)
                      }
                      style={{ padding: '2px 10px', borderRadius: 14 }}
                    >
                      {g} ({cnt})
                    </Tag.CheckableTag>
                  ))}
                </Space>
              </Flex>

              <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
                <Space wrap size={8}>
                  <Text strong style={{ width: 48 }}>
                    筛选：
                  </Text>
                  {[
                    { label: '全部', value: 'ALL' },
                    { label: '已上架美团', value: 'online' },
                    { label: '未上架', value: 'offline' },
                    { label: '免费书目', value: 'free' },
                    { label: '付费书目', value: 'paid' },
                    { label: '待补全稿件', value: 'partial' },
                  ].map((s) => (
                    <Tag.CheckableTag
                      key={s.value}
                      checked={statusFilter === s.value}
                      onChange={() => setStatusFilter(s.value)}
                      style={{ padding: '2px 10px', borderRadius: 14 }}
                    >
                      {s.label}
                    </Tag.CheckableTag>
                  ))}
                </Space>

                <Space wrap>
                  <Input
                    allowClear
                    prefix={<SearchOutlined />}
                    placeholder="搜书名 / 作者 / 书号"
                    style={{ width: 220 }}
                    value={keywordSearch}
                    onChange={(e) => setKeywordSearch(e.target.value)}
                  />
                  <Select
                    style={{ width: 132 }}
                    value={sortKey}
                    onChange={setSortKey}
                    options={[
                      { label: '按默认排序', value: 'rank' },
                      { label: '按正文字数', value: 'wordCount' },
                      { label: '按最近更新', value: 'updated' },
                    ]}
                  />
                </Space>
              </Flex>
            </Flex>
          </ProCard>

          {pagedStoreBooks.length === 0 ? (
            <ProCard variant="outlined" style={{ borderRadius: 12 }}>
              <Empty description="没有符合筛选条件的书籍" />
            </ProCard>
          ) : (
            <Row gutter={[16, 16]}>
              {pagedStoreBooks.map((book) => {
                const payTag = !book.isPaid ? (
                  <Tag color="green" style={{ margin: 0 }}>
                    免费
                  </Tag>
                ) : book.priceType === 2 ? (
                  <Tag color="orange" style={{ margin: 0 }}>
                    整本 ¥{((book.price || 0) / 100).toFixed(2)}
                  </Tag>
                ) : (
                  <Tag color="purple" style={{ margin: 0 }}>
                    分章付费
                  </Tag>
                );

                return (
                  <Col key={book.bookId} xs={24} md={12} xxl={8}>
                    <ProCard
                      variant="outlined"
                      hoverable
                      style={{ borderRadius: 12, height: '100%' }}
                      styles={{ body: { padding: 16 } }}
                    >
                      <Flex gap={14} align="stretch">
                        <BookCoverCard
                          book={book}
                          onClick={() =>
                            history.push(
                              `/novel/reader?bookId=${encodeURIComponent(book.bookId)}`,
                            )
                          }
                        />
                        <Flex
                          vertical
                          justify="space-between"
                          style={{ flex: 1, minWidth: 0 }}
                        >
                          <div>
                            <Flex justify="space-between" align="start" gap={8}>
                              <a
                                onClick={() =>
                                  history.push(
                                    `/novel/reader?bookId=${encodeURIComponent(book.bookId)}`,
                                  )
                                }
                                style={{
                                  fontSize: 16,
                                  fontWeight: 700,
                                  color: 'var(--ant-color-text)',
                                  overflow: 'hidden',
                                  textOverflow: 'ellipsis',
                                  whiteSpace: 'nowrap',
                                }}
                                title={book.bookName}
                              >
                                {book.bookName}
                              </a>
                              <Tag
                                color="blue"
                                style={{ margin: 0, flexShrink: 0 }}
                              >
                                {book.cate1Name}
                              </Tag>
                            </Flex>

                            <Flex
                              align="center"
                              wrap="wrap"
                              gap={6}
                              style={{ marginTop: 6 }}
                            >
                              <Text type="secondary" style={{ fontSize: 12.5 }}>
                                {book.authorName}
                              </Text>
                              <Tag style={{ margin: 0 }}>
                                {book.cate3Name || book.cate2Name}
                              </Tag>
                              {payTag}
                              <Text type="secondary" style={{ fontSize: 12 }}>
                                · {formatWordsWan(book.wordCount)} ·{' '}
                                {book.chapterCount ?? 0}章
                              </Text>
                            </Flex>

                            <div
                              style={{
                                marginTop: 8,
                                fontSize: 12.5,
                                color: 'var(--ant-color-text-secondary)',
                                lineHeight: 1.55,
                                display: '-webkit-box',
                                WebkitLineClamp: 2,
                                WebkitBoxOrient: 'vertical',
                                overflow: 'hidden',
                                minHeight: 38,
                              }}
                            >
                              {book.introduction ||
                                book.recommendTitle ||
                                '暂无简介'}
                            </div>
                          </div>

                          <Flex
                            justify="space-between"
                            align="center"
                            wrap="wrap"
                            gap={6}
                            style={{
                              marginTop: 10,
                              paddingTop: 8,
                              borderTop:
                                '1px solid var(--ant-color-border-secondary)',
                            }}
                          >
                            <Space size={6}>
                              <Button
                                size="small"
                                type="primary"
                                icon={<ReadOutlined />}
                                onClick={() =>
                                  history.push(
                                    `/novel/reader?bookId=${encodeURIComponent(book.bookId)}`,
                                  )
                                }
                              >
                                阅读
                              </Button>
                              <Button
                                size="small"
                                icon={<EditOutlined />}
                                onClick={() =>
                                  history.push(
                                    `/novel/chapters?bookId=${encodeURIComponent(book.bookId)}`,
                                  )
                                }
                              >
                                修改
                              </Button>
                              {access.canEditBook && (
                                <Button
                                  size="small"
                                  icon={<SettingOutlined />}
                                  onClick={() => openBookSettingsDrawer(book)}
                                >
                                  设置
                                </Button>
                              )}
                            </Space>

                            {access.canPublishBook && (
                              <Switch
                                size="small"
                                checked={book.publishedToMeituan}
                                checkedChildren="上架"
                                unCheckedChildren="下架"
                                onChange={async (checked) => {
                                  await novelApi.setBookPublish(
                                    book.bookId,
                                    checked,
                                  );
                                  message.success(
                                    checked
                                      ? `《${book.bookName}》已开放美团拉取`
                                      : `《${book.bookName}》已下架`,
                                  );
                                  await refreshAll();
                                }}
                              />
                            )}
                          </Flex>
                        </Flex>
                      </Flex>
                    </ProCard>
                  </Col>
                );
              })}
            </Row>
          )}

          <Flex justify="end">
            <Pagination
              current={storePage}
              pageSize={storePageSize}
              total={storeFilteredBooks.length}
              showSizeChanger
              pageSizeOptions={[12, 24, 48]}
              showTotal={(t) => `共 ${t} 本书目`}
              onChange={(p, ps) => {
                setStorePage(p);
                setStorePageSize(ps);
              }}
            />
          </Flex>
        </Flex>
      ) : (
        <ProTable<BookItem>
          rowKey="bookId"
          loading={isLoading}
          columns={columns}
          dataSource={books}
          search={{ labelWidth: 'auto' }}
          scroll={{ x: 1320 }}
          pagination={{ pageSize: 15, showSizeChanger: true }}
          rowSelection={
            access.canPublishBook
              ? {
                  selectedRowKeys,
                  onChange: setSelectedRowKeys,
                }
              : undefined
          }
          tableAlertOptionRender={() => (
            <Space size={10}>
              <Button
                size="small"
                icon={<DollarOutlined />}
                onClick={() => {
                  setPricingBatchIds(selectedRowKeys.map(String));
                  setPricingModalOpen(true);
                }}
              >
                批量配置付费节点
              </Button>
              <Button
                size="small"
                loading={batchLoading}
                onClick={() => void runBatch('publish')}
              >
                批量上架美团
              </Button>
              <Button
                size="small"
                loading={batchLoading}
                onClick={() => void runBatch('unpublish')}
              >
                批量下架
              </Button>
              <Button
                size="small"
                loading={batchLoading}
                onClick={() => void runBatch('approve')}
              >
                批量审核通过
              </Button>
              <Button
                size="small"
                loading={batchLoading}
                onClick={() => void runBatch('reject')}
              >
                批量驳回
              </Button>
              {access.canDeleteBook && (
                <Popconfirm
                  title={`确认批量删除选中的 ${selectedRowKeys.length} 本书？`}
                  onConfirm={() => void runBatch('delete')}
                >
                  <Button size="small" danger loading={batchLoading}>
                    批量删除
                  </Button>
                </Popconfirm>
              )}
            </Space>
          )}
          options={{
            reload: () => void refreshAll(),
            density: true,
            setting: true,
          }}
          request={async (params) => {
            const filtered = books.filter((item) => {
              if (
                params.bookName &&
                !item.bookName.includes(params.bookName) &&
                !item.bookId.includes(params.bookName)
              ) {
                return false;
              }
              if (params.cate1Name && item.cate1Name !== params.cate1Name)
                return false;
              if (
                params.bookStatus !== undefined &&
                String(item.bookStatus) !== String(params.bookStatus)
              ) {
                return false;
              }
              if (
                params.auditStatus &&
                (item.auditStatus || 'pending') !== params.auditStatus
              ) {
                return false;
              }
              if (
                params.publishedToMeituan !== undefined &&
                String(item.publishedToMeituan) !==
                  String(params.publishedToMeituan)
              ) {
                return false;
              }
              return true;
            });
            return { data: filtered, success: true, total: filtered.length };
          }}
          params={{
            version: books
              .map(
                (b) =>
                  `${b.bookId}:${b.publishedToMeituan}:${b.auditStatus || ''}:${b.wordCount}:${b.isPaid}:${b.priceType}:${b.price}:${b.contentStatus}:${b.bookName}`,
              )
              .join(','),
          }}
          toolBarRender={() => actionToolbarButtons}
        />
      )}

      {/* 运营台账批量配置付费弹窗 */}
      <PricingNodeModal
        open={pricingModalOpen}
        book={null}
        batchBookIds={pricingBatchIds}
        onClose={() => setPricingModalOpen(false)}
        onSuccess={refreshAll}
      />

      {/* 美团合作提报指南 & 上架核验抽屉 */}
      <MeituanSopDrawer
        open={sopOpen}
        books={books}
        initialBookId={sopBookId}
        initialTab={sopTab}
        onClose={() => setSopOpen(false)}
      />

      {/* 合并后的批量入库弹窗（Excel 书单导入 + 单链接采集） */}
      <Modal
        centered
        title="批量入库授权作品"
        open={importModalOpen}
        onCancel={() => setImportModalOpen(false)}
        footer={
          importTab === 'url' ? (
            <Space>
              <Button onClick={() => setImportModalOpen(false)}>取消</Button>
              <Button
                type="primary"
                loading={urlScraping}
                onClick={async () => {
                  if (!urlForm.sourceUrl.trim()) {
                    message.warning('请填写内容链接');
                    return;
                  }
                  setUrlScraping(true);
                  try {
                    const res = await novelApi.scrapeBookUrl(urlForm);
                    message.success(
                      `已入库《${res.book.bookName}》，共 ${res.chapters} 章`,
                    );
                    setImportModalOpen(false);
                    await refreshAll();
                  } finally {
                    setUrlScraping(false);
                  }
                }}
              >
                立即采集并入库
              </Button>
            </Space>
          ) : null
        }
        width={640}
        destroyOnHidden
      >
        <Flex vertical gap={14}>
          <Segmented
            block
            value={importTab}
            onChange={(v) => setImportTab(v as 'excel' | 'url')}
            options={[
              {
                label: 'Excel / CSV 书单批量入库',
                value: 'excel',
                icon: <FileExcelOutlined />,
              },
              {
                label: '单链接采集入库',
                value: 'url',
                icon: <LinkOutlined />,
              },
            ]}
          />

          {importTab === 'excel' ? (
            <Flex vertical gap={14}>
              <Alert
                type="info"
                showIcon
                title="智能书单解析、去重与排版清洗"
                description="支持美团小说标准 7 列表格（序号、书名、故事分类、频道、字数、链接、标题）及立项模板，自动去重、规范分类并清洗正文章节。"
              />
              <Flex justify="space-between" align="center">
                <span>自动并发采集链接正文与封面</span>
                <Switch checked={excelScrapeSrc} onChange={setExcelScrapeSrc} />
              </Flex>
              {access.canPublishBook && (
                <Flex justify="space-between" align="center">
                  <span>导入后自动审核通过并开放美团拉取</span>
                  <Switch
                    checked={excelAutoPublish}
                    onChange={setExcelAutoPublish}
                  />
                </Flex>
              )}
              <Upload.Dragger
                accept=".xlsx,.csv"
                maxCount={1}
                disabled={excelImporting}
                beforeUpload={async (file) => {
                  setExcelImporting(true);
                  try {
                    const res = await novelApi.importBooksExcel(file, {
                      scrapeUc: excelScrapeSrc,
                      autoPublish: excelAutoPublish,
                    });
                    setExcelSummary(res);
                    message.success(
                      `导入完成：入库 ${res.importedBooks} 本，共 ${res.scrapedChapters} 章`,
                    );
                    await refreshAll();
                  } finally {
                    setExcelImporting(false);
                  }
                  return false;
                }}
              >
                <p className="ant-upload-drag-icon">
                  <FileExcelOutlined />
                </p>
                <p className="ant-upload-text">
                  {excelImporting
                    ? '正在并发采集清洗，请稍候...'
                    : '点击或拖拽 .xlsx / .csv 书单文件到此处'}
                </p>
              </Upload.Dragger>

              {excelSummary && (
                <ProCard variant="outlined" size="small">
                  <Space wrap size={12}>
                    <Tag color="blue">总行数 {excelSummary.totalRows}</Tag>
                    <Tag color="green">
                      入库 {excelSummary.importedBooks} 本
                    </Tag>
                    <Tag color="orange">
                      去重跳过 {excelSummary.skippedDuplicates} 本
                    </Tag>
                    <Tag color="purple">
                      入库 {excelSummary.scrapedChapters} 章
                    </Tag>
                    <Tag color="cyan">
                      正文字数 {excelSummary.totalWords.toLocaleString()} 字
                    </Tag>
                  </Space>
                  {excelSummary.anomalies?.length > 0 && (
                    <div
                      style={{
                        marginTop: 10,
                        maxHeight: 160,
                        overflowY: 'auto',
                        fontSize: 12.5,
                      }}
                    >
                      <Flex vertical gap={6}>
                        {excelSummary.anomalies.map((item) => (
                          <div
                            key={item}
                            style={{
                              padding: '6px 8px',
                              borderRadius: 6,
                              background: 'var(--ant-color-fill-tertiary)',
                            }}
                          >
                            {item}
                          </div>
                        ))}
                      </Flex>
                    </div>
                  )}
                </ProCard>
              )}
            </Flex>
          ) : (
            <Flex vertical gap={12}>
              <div>
                <Text type="secondary">内容链接（必填）</Text>
                <Input
                  placeholder="请输入书籍正文链接"
                  value={urlForm.sourceUrl}
                  onChange={(e) =>
                    setUrlForm((f) => ({ ...f, sourceUrl: e.target.value }))
                  }
                />
              </div>
              <Row gutter={12}>
                <Col span={14}>
                  <Text type="secondary">书名（留空自动提取）</Text>
                  <Input
                    value={urlForm.bookName}
                    onChange={(e) =>
                      setUrlForm((f) => ({ ...f, bookName: e.target.value }))
                    }
                  />
                </Col>
                <Col span={10}>
                  <Text type="secondary">频道</Text>
                  <Select
                    style={{ width: '100%' }}
                    value={urlForm.channel}
                    onChange={(v) => setUrlForm((f) => ({ ...f, channel: v }))}
                    options={[
                      { label: '男频', value: '男频' },
                      { label: '女频', value: '女频' },
                      { label: '出版', value: '出版' },
                    ]}
                  />
                </Col>
              </Row>
              <Row gutter={12}>
                <Col span={12}>
                  <Text type="secondary">故事分类</Text>
                  <Input
                    value={urlForm.rawCategory}
                    onChange={(e) =>
                      setUrlForm((f) => ({
                        ...f,
                        rawCategory: e.target.value,
                      }))
                    }
                  />
                </Col>
                <Col span={12}>
                  <Text type="secondary">签约字数（选填）</Text>
                  <Input
                    type="number"
                    value={urlForm.targetWordCount || ''}
                    onChange={(e) =>
                      setUrlForm((f) => ({
                        ...f,
                        targetWordCount: Number(e.target.value || 0),
                      }))
                    }
                  />
                </Col>
              </Row>
            </Flex>
          )}
        </Flex>
      </Modal>

      {/* 整合后的「作品设置 / 新增授权作品」抽屉 */}
      <DrawerForm<BookFormValues>
        key={editingBook ? editingBook.bookId : `create-${drawerOpen}`}
        form={bookForm}
        title={
          editingBook ? `作品设置 · ${editingBook.bookName}` : '新增授权作品'
        }
        open={drawerOpen}
        onOpenChange={setDrawerOpen}
        width={680}
        initialValues={initialFormValues}
        drawerProps={{ destroyOnHidden: true }}
        onFinish={async (values) => {
          const mode = values.pricingMode || 'free';
          const isPaid = mode !== 'free';
          const priceType = mode === 'book' ? 2 : 1;
          const priceYuan = values.priceYuan ?? 9.9;
          const bookPriceFen =
            mode === 'book' ? Math.max(1, Math.round(priceYuan * 100)) : 0;

          const tagsStr = (Array.isArray(values.tags) ? values.tags : [])
            .map((t) => String(t).trim())
            .filter(Boolean)
            .join(',');

          const payload: BookItem = {
            ...(editingBook ?? {}),
            bookId: (editingBook?.bookId || values.bookId || '').trim(),
            bookName: values.bookName.trim(),
            authorName: values.authorName.trim(),
            coverImageUrl: (values.coverImageUrl || '').trim(),
            introduction: values.introduction.trim(),
            recommendTitle: (values.recommendTitle || '').trim(),
            cate1Name: values.cate1Name,
            cate2Name: values.cate2Name.trim(),
            cate3Name: (values.cate3Name || '').trim(),
            wordCount: Number(editingBook?.wordCount ?? values.wordCount ?? 0),
            keyword: tagsStr,
            bookTag: tagsStr,
            bookStatus: values.bookStatus,
            rank: Number(editingBook?.rank ?? values.rank ?? 1),
            grade: values.grade,
            isShort: values.shortType !== 'long',
            isPaid,
            priceType: isPaid ? priceType : undefined,
            price: mode === 'book' ? bookPriceFen : undefined,
            lastChapterUpdateTime:
              editingBook?.lastChapterUpdateTime ?? Date.now(),
            publishedToMeituan: Boolean(
              editingBook?.publishedToMeituan ??
                values.publishedToMeituan ??
                access.canPublishBook,
            ),
          };

          if (editingBook) {
            await novelApi.updateBook(payload.bookId, payload);
          } else {
            await novelApi.createBook(payload);
            if (pendingCreateTxtFile) {
              await novelApi.importBookTxt(
                payload.bookId,
                pendingCreateTxtFile,
                { replaceAll: true },
              );
            }
          }

          const hasChapters = editingBook
            ? (editingBook.chapterCount ?? 0) > 0
            : Boolean(pendingCreateTxtFile);
          if (hasChapters) {
            await novelApi.applyBookPricingNode(payload.bookId, {
              isPaid,
              priceType,
              bookPriceFen,
              startPaidChapterOrder: Math.max(
                1,
                Number(values.startPaidOrder || 1),
              ),
              chapterPriceFen:
                mode === 'chapter'
                  ? Math.max(1, Number(values.chapterPriceFen || 15))
                  : 0,
              freeViewRate: isPaid
                ? Math.min(100, Math.max(0, Number(values.freeViewRate ?? 30)))
                : 0,
            });
          }

          message.success(
            editingBook ? '作品设置与计费策略已保存' : '授权作品已创建',
          );
          await refreshAll();
          return true;
        }}
      >
        {/* 隐藏字段：保留内部编号用于提交 */}
        <ProFormText name="bookId" hidden />

        {/* 顶部作品档案头卡：3:4 实时封面 + 书号统计 + 封面链接 + 替换正稿 TXT */}
        <ProFormDependency
          name={['coverImageUrl', 'bookName', 'authorName', 'cate1Name']}
        >
          {({ coverImageUrl, bookName, authorName, cate1Name }) => (
            <ProCard
              variant="outlined"
              size="small"
              style={{
                borderRadius: 10,
                marginBottom: 18,
                background: 'var(--ant-color-fill-quaternary)',
              }}
            >
              <Flex gap={16} align="start">
                <BookCoverCard
                  book={{
                    bookId: editingBook?.bookId || 'preview',
                    bookName: bookName || '未命名作品',
                    authorName: authorName || '作者署名',
                    coverImageUrl: coverImageUrl || '',
                    introduction: '',
                    cate1Name: cate1Name || '男频',
                    cate2Name: '预览',
                    cate3Name: '',
                    wordCount: 0,
                    keyword: '',
                    bookTag: '',
                    bookStatus: 1,
                    rank: 1,
                    grade: editingBook?.grade || 'A',
                    isShort: true,
                    isPaid: false,
                    lastChapterUpdateTime: Date.now(),
                    publishedToMeituan: false,
                  }}
                />
                <Flex vertical gap={8} style={{ flex: 1, minWidth: 0 }}>
                  <Flex
                    justify="space-between"
                    align="center"
                    wrap="wrap"
                    gap={6}
                  >
                    <Text strong style={{ fontSize: 15 }}>
                      {bookName || '作品档案预览'}
                    </Text>
                    <Space size={6}>
                      <Tag style={{ margin: 0 }}>
                        编号 {editingBook?.bookId || initialFormValues.bookId}
                      </Tag>
                      {editingBook && (
                        <Tag color="blue" style={{ margin: 0 }}>
                          {editingBook.chapterCount ?? 0} 章 ·{' '}
                          {formatWordsWan(editingBook.wordCount)}
                        </Tag>
                      )}
                    </Space>
                  </Flex>

                  <ProFormText
                    name="coverImageUrl"
                    placeholder="封面图片链接（建议 3:4 竖版高清图 URL）"
                    noStyle
                  />

                  <Flex
                    align="center"
                    justify="space-between"
                    wrap="wrap"
                    gap={8}
                  >
                    {editingBook ? (
                      <>
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          如需用完整正稿覆盖当前章节，可直接上传全本 TXT：
                        </Text>
                        <Upload
                          accept=".txt"
                          maxCount={1}
                          showUploadList={false}
                          disabled={drawerTxtUploading}
                          beforeUpload={async (file) => {
                            setDrawerTxtUploading(true);
                            try {
                              const res = await novelApi.importBookTxt(
                                editingBook.bookId,
                                file,
                                { replaceAll: true },
                              );
                              message.success(
                                `《${editingBook.bookName}》已替换正稿：共 ${res.imported} 章（${res.book?.wordCount.toLocaleString()} 字）`,
                              );
                              if (res.book) {
                                setEditingBook(res.book);
                              }
                              await refreshAll();
                            } finally {
                              setDrawerTxtUploading(false);
                            }
                            return false;
                          }}
                        >
                          <Button
                            size="small"
                            icon={<CloudUploadOutlined />}
                            loading={drawerTxtUploading}
                          >
                            替换全本 TXT 正稿
                          </Button>
                        </Upload>
                      </>
                    ) : (
                      <>
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          {pendingCreateTxtFile
                            ? `已选正稿：${pendingCreateTxtFile.name}（提交后自动拆章入库）`
                            : '可选：附带全本 UTF-8 TXT 正稿，建书同时自动分章'}
                        </Text>
                        <Upload
                          accept=".txt"
                          maxCount={1}
                          showUploadList={false}
                          beforeUpload={(file) => {
                            setPendingCreateTxtFile(file);
                            return false;
                          }}
                        >
                          <Button size="small" icon={<CloudUploadOutlined />}>
                            {pendingCreateTxtFile
                              ? '更换 TXT 正稿'
                              : '上传 TXT 正稿'}
                          </Button>
                        </Upload>
                      </>
                    )}
                  </Flex>
                </Flex>
              </Flex>
            </ProCard>
          )}
        </ProFormDependency>

        {/* 第一组：基础版权信息（统一 24 栅格对齐） */}
        <Divider
          titlePlacement="left"
          style={{ margin: '4px 0 14px', fontSize: 13 }}
        >
          基础版权信息
        </Divider>
        <Row gutter={14}>
          <Col span={14}>
            <ProFormText
              name="bookName"
              label="作品名称"
              placeholder="请输入书名"
              rules={[{ required: true, message: '请输入作品名称' }]}
            />
          </Col>
          <Col span={10}>
            <ProFormText
              name="authorName"
              label="作者署名"
              placeholder="请输入作者署名"
              rules={[{ required: true, message: '请输入作者署名' }]}
            />
          </Col>
        </Row>

        <Row gutter={14}>
          <Col span={8}>
            <ProFormSelect
              name="cate1Name"
              label="所属频道"
              options={[
                { label: '男频', value: '男频' },
                { label: '女频', value: '女频' },
                { label: '出版', value: '出版' },
              ]}
              rules={[{ required: true }]}
            />
          </Col>
          <Col span={8}>
            <ProForm.Item
              name="cate2Name"
              label="主分类"
              rules={[{ required: true, message: '请输入或选择主分类' }]}
            >
              <AutoComplete
                style={{ width: '100%' }}
                placeholder="选择或输入主分类"
                options={[
                  { value: '都市生活' },
                  { value: '现实百态' },
                  { value: '职场商战' },
                  { value: '都市逆袭' },
                  { value: '现代言情' },
                  { value: '婚姻家庭' },
                  { value: '现言逆袭' },
                  { value: '奇幻玄幻' },
                  { value: '悬疑推理' },
                ]}
              />
            </ProForm.Item>
          </Col>
          <Col span={8}>
            <ProFormText
              name="cate3Name"
              label="细分题材"
              placeholder="例如：情感伦理"
            />
          </Col>
        </Row>

        <Row gutter={14}>
          <Col span={8}>
            <ProFormSelect
              name="bookStatus"
              label="完结状态"
              options={[
                { label: '已完本', value: 3 },
                { label: '连载中', value: 1 },
                { label: '暂停更新', value: 2 },
              ]}
              rules={[{ required: true }]}
            />
          </Col>
          <Col span={8}>
            <ProFormSelect
              name="grade"
              label="作品评级"
              options={['S', 'A', 'B', 'C'].map((g) => ({
                label: `${g} 级`,
                value: g,
              }))}
              rules={[{ required: true }]}
            />
          </Col>
          <Col span={8}>
            <ProFormSelect
              name="shortType"
              label="篇幅规格"
              options={[
                { label: '短篇作品', value: 'short' },
                { label: '长篇作品', value: 'long' },
              ]}
              rules={[{ required: true }]}
            />
          </Col>
        </Row>

        {/* 第二组：推荐语、标签与简介 */}
        <Divider
          titlePlacement="left"
          style={{ margin: '4px 0 14px', fontSize: 13 }}
        >
          导语、标签与简介
        </Divider>
        <ProFormSelect
          name="tags"
          label="作品标签"
          mode="tags"
          placeholder="输入标签后按回车确认（如：情感伦理、婚姻家庭、逆袭）"
          fieldProps={{ tokenSeparators: [',', '，'] }}
        />
        <ProFormText
          name="recommendTitle"
          label="一句话导语（选填）"
          placeholder="用于书城展示的一句话亮点推荐"
        />
        <ProFormTextArea
          name="introduction"
          label="作品简介"
          placeholder="请填写故事梗概与核心看点"
          fieldProps={{ rows: 4, showCount: true, maxLength: 1000 }}
          rules={[{ required: true, message: '请输入作品简介' }]}
        />

        {/* 第三组：计费设置（内聚付费节点配置） */}
        <Divider
          titlePlacement="left"
          style={{ margin: '4px 0 14px', fontSize: 13 }}
        >
          计费设置
        </Divider>
        <ProFormRadio.Group
          name="pricingMode"
          label="计费模式"
          radioType="button"
          fieldProps={{ buttonStyle: 'solid' }}
          options={[
            { label: '全本免费', value: 'free' },
            { label: '按章付费', value: 'chapter' },
            { label: '整本买断', value: 'book' },
          ]}
        />

        <ProFormDependency name={['pricingMode']}>
          {({ pricingMode }) => {
            if (!pricingMode || pricingMode === 'free') return null;
            return (
              <Row gutter={14}>
                <Col span={8}>
                  <ProFormDigit
                    name="startPaidOrder"
                    label="起付章节"
                    min={1}
                    max={editingBook?.chapterCount || 9999}
                    fieldProps={{
                      precision: 0,
                      prefix: '第',
                      suffix: '章起',
                      style: { width: '100%' },
                    }}
                    rules={[{ required: true, message: '请输入起付章节' }]}
                  />
                </Col>
                <Col span={8}>
                  {pricingMode === 'chapter' ? (
                    <ProFormDigit
                      name="chapterPriceFen"
                      label="单章定价"
                      min={1}
                      max={10000}
                      fieldProps={{
                        precision: 0,
                        suffix: '分/章',
                        style: { width: '100%' },
                      }}
                      rules={[{ required: true, message: '请输入单章价格' }]}
                    />
                  ) : (
                    <ProFormDigit
                      name="priceYuan"
                      label="整本定价"
                      min={0.01}
                      max={999}
                      fieldProps={{
                        precision: 2,
                        suffix: '元',
                        style: { width: '100%' },
                      }}
                      rules={[{ required: true, message: '请输入整本价格' }]}
                    />
                  )}
                </Col>
                <Col span={8}>
                  <ProFormDigit
                    name="freeViewRate"
                    label="收费章试读比例"
                    min={0}
                    max={100}
                    fieldProps={{
                      precision: 0,
                      suffix: '%',
                      style: { width: '100%' },
                    }}
                  />
                </Col>
              </Row>
            );
          }}
        </ProFormDependency>
      </DrawerForm>
    </PageContainer>
  );
};

export default BooksPage;
