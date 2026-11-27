import type { ProColumns } from '@ant-design/pro-components';
import {
  DrawerForm,
  PageContainer,
  ProFormDependency,
  ProFormDigit,
  ProFormRadio,
  ProFormSelect,
  ProFormSwitch,
  ProFormText,
  ProFormTextArea,
  ProTable,
} from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history, useAccess } from '@umijs/max';
import {
  App,
  Avatar,
  Button,
  Col,
  Popconfirm,
  Row,
  Space,
  Switch,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useState } from 'react';
import { KpiMetricCard } from '@/components';
import { novelApi } from '@/services/novel/api';
import type { BookItem } from '@/services/novel/types';
import { exportBooksToCsv } from '@/utils/exportExcel';

const { Text } = Typography;

interface BookFormValues extends Omit<BookItem, 'price'> {
  priceYuan?: number;
}

const STATUS_ENUM = {
  1: { text: '连载', status: 'Processing' as const },
  2: { text: '暂停', status: 'Warning' as const },
  3: { text: '完本', status: 'Success' as const },
};

const GRADE_COLORS: Record<string, string> = {
  S: 'gold',
  A: 'blue',
  B: 'green',
  C: 'default',
};

const BooksPage: React.FC = () => {
  const { message } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [editingBook, setEditingBook] = useState<BookItem | null>(null);

  const { data: books = [], isLoading } = useQuery({
    queryKey: ['novel-books'],
    queryFn: () => novelApi.listBooks(),
  });

  const refreshAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['novel-books'] }),
      queryClient.invalidateQueries({ queryKey: ['novel-dashboard-stats'] }),
    ]);
  };

  const columns: ProColumns<BookItem>[] = [
    {
      title: '书籍信息',
      dataIndex: 'bookName',
      width: 270,
      render: (_, record) => (
        <Space align="start" size={12}>
          <Avatar
            shape="square"
            size={50}
            src={record.coverImageUrl || undefined}
            style={{
              flexShrink: 0,
              borderRadius: 6,
              background: '#e6f4ff',
              color: '#1677ff',
            }}
          >
            {record.bookName.slice(0, 1)}
          </Avatar>
          <div style={{ minWidth: 0 }}>
            <div style={{ fontWeight: 600, marginBottom: 3 }}>
              {record.bookName}
            </div>
            <Space size={6} wrap>
              <Text type="secondary" style={{ fontSize: 12 }}>
                ID: {record.bookId}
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
      title: '一级类目',
      dataIndex: 'cate1Name',
      width: 95,
      valueType: 'select',
      valueEnum: {
        男频: { text: '男频' },
        女频: { text: '女频' },
        出版: { text: '出版' },
      },
      render: (_, record) => <Tag color="blue">{record.cate1Name}</Tag>,
    },
    {
      title: '二 / 三级类目',
      dataIndex: 'cate2Name',
      search: false,
      width: 150,
      render: (_, record) => (
        <div>
          <div>{record.cate2Name}</div>
          {record.cate3Name && (
            <Text type="secondary" style={{ fontSize: 12 }}>
              {record.cate3Name}
            </Text>
          )}
        </div>
      ),
    },
    {
      title: '连载状态',
      dataIndex: 'bookStatus',
      width: 95,
      valueEnum: STATUS_ENUM,
    },
    {
      title: '篇幅 / 等级',
      dataIndex: 'grade',
      search: false,
      width: 115,
      render: (_, record) => (
        <Space size={4}>
          <Tag color={GRADE_COLORS[record.grade] ?? 'default'}>
            {record.grade}级
          </Tag>
          <Tag>{record.isShort ? '短篇' : '长篇'}</Tag>
        </Space>
      ),
    },
    {
      title: '计费模式',
      dataIndex: 'isPaid',
      search: false,
      width: 135,
      render: (_, record) => {
        if (!record.isPaid) {
          return <Tag color="green">免费</Tag>;
        }
        if (record.priceType === 2) {
          const yuan =
            record.price !== undefined ? (record.price / 100).toFixed(2) : '-';
          return (
            <Space direction="vertical" size={0}>
              <Tag color="orange">整本付费</Tag>
              <Text type="secondary" style={{ fontSize: 12 }}>
                ¥{yuan}（{record.price ?? 0}分）
              </Text>
            </Space>
          );
        }
        return <Tag color="purple">分章付费</Tag>;
      },
    },
    {
      title: '章节 / 字数',
      dataIndex: 'wordCount',
      search: false,
      width: 120,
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
      title: '排序',
      dataIndex: 'rank',
      search: false,
      width: 70,
      sorter: (a, b) => a.rank - b.rank,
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
                  ? `《${record.bookName}》已开放给美团 /sign/book/list 拉取`
                  : `《${record.bookName}》已从美团拉取列表下架`,
              );
              await refreshAll();
            }}
          />
        ) : (
          <Tag color={record.publishedToMeituan ? 'success' : 'default'}>
            {record.publishedToMeituan ? '已上架' : '待运营上架'}
          </Tag>
        ),
    },
    {
      title: '最近更新',
      dataIndex: 'lastChapterUpdateTime',
      search: false,
      width: 145,
      render: (_, record) => (
        <Text type="secondary" style={{ fontSize: 12 }}>
          {dayjs(record.lastChapterUpdateTime).format('YYYY-MM-DD HH:mm')}
        </Text>
      ),
    },
    {
      title: '操作',
      valueType: 'option',
      width: 190,
      fixed: 'right',
      render: (_, record) =>
        [
          <a
            key="chapters"
            onClick={() =>
              history.push(
                `/meituan/novel/chapters?bookId=${encodeURIComponent(record.bookId)}`,
              )
            }
          >
            卷与章节
          </a>,
          access.canAuditData && record.auditStatus !== 'approved' ? (
            <a
              key="approve"
              onClick={async () => {
                await novelApi.auditBook(record.bookId, 'approved');
                message.success(`《${record.bookName}》已通过运营审核`);
                await refreshAll();
              }}
            >
              通过审核
            </a>
          ) : null,
          access.canEditBook ? (
            <a
              key="edit"
              onClick={() => {
                setEditingBook(record);
                setDrawerOpen(true);
              }}
            >
              编辑
            </a>
          ) : null,
          access.canDeleteBook ? (
            <Popconfirm
              key="delete"
              title="确认删除该书籍？"
              description="将同步删除该书籍关联的所有卷与章节。"
              onConfirm={async () => {
                await novelApi.deleteBook(record.bookId);
                message.success('书籍已删除');
                await refreshAll();
              }}
            >
              <a style={{ color: '#ff4d4f' }}>删除</a>
            </Popconfirm>
          ) : null,
        ].filter(Boolean),
    },
  ];

  const initialFormValues: Partial<BookFormValues> = editingBook
    ? {
        ...editingBook,
        priceYuan:
          editingBook.price !== undefined
            ? Number((editingBook.price / 100).toFixed(2))
            : undefined,
      }
    : {
        bookId: `BK${Date.now().toString().slice(-6)}`,
        cate1Name: '男频',
        bookStatus: 1,
        rank: books.length + 1,
        grade: 'A',
        isShort: false,
        isPaid: false,
        wordCount: 0,
        publishedToMeituan: access.canPublishBook,
        coverImageUrl: '',
      };

  const totalBooks = books.length;
  const serialBooks = books.filter((b) => b.bookStatus === 1).length;
  const finishedBooks = books.filter((b) => b.bookStatus === 3).length;
  const onlineBooks = books.filter((b) => b.publishedToMeituan).length;

  return (
    <PageContainer
      header={{
        title: false,
        breadcrumb: {},
      }}
    >
      <Row gutter={[14, 14]} style={{ marginBottom: 16 }} align="stretch">
        <Col xs={12} md={6}>
          <KpiMetricCard
            title="总签约书目"
            value={totalBooks}
            tone="blue"
            loading={isLoading}
            footerText="美团小说在库合作书籍"
          />
        </Col>
        <Col xs={12} md={6}>
          <KpiMetricCard
            title="连载更新中"
            value={serialBooks}
            tone="indigo"
            loading={isLoading}
            footerText="持续连载供稿书目"
          />
        </Col>
        <Col xs={12} md={6}>
          <KpiMetricCard
            title="已完结书目"
            value={finishedBooks}
            tone="purple"
            loading={isLoading}
            footerText="全本完结可整本同步"
          />
        </Col>
        <Col xs={12} md={6}>
          <KpiMetricCard
            title="已上架美团"
            value={onlineBooks}
            suffixText={
              totalBooks > 0
                ? `${Math.round((onlineBooks / totalBooks) * 1000) / 10}%`
                : undefined
            }
            tone="green"
            loading={isLoading}
            footerText="开放美团拉取接口书单"
          />
        </Col>
      </Row>

      <ProTable<BookItem>
        rowKey="bookId"
        loading={isLoading}
        columns={columns}
        dataSource={books}
        search={{ labelWidth: 'auto' }}
        scroll={{ x: 1320 }}
        pagination={{ pageSize: 10, showSizeChanger: true }}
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
                `${b.bookId}:${b.publishedToMeituan}:${b.wordCount}:${b.bookName}`,
            )
            .join(','),
        }}
        toolBarRender={() =>
          [
            access.canExportBookList ? (
              <Button
                key="export"
                onClick={() => {
                  exportBooksToCsv(books, '贝壳AIGC内容管理平台');
                  message.success('已导出美团合作书单 CSV');
                }}
              >
                导出美团书单
              </Button>
            ) : null,
            access.canEditBook ? (
              <Button
                key="create"
                type="primary"
                onClick={() => {
                  setEditingBook(null);
                  setDrawerOpen(true);
                }}
              >
                新增书籍
              </Button>
            ) : null,
          ].filter(Boolean)
        }
      />

      <DrawerForm<BookFormValues>
        key={editingBook ? editingBook.bookId : `create-${drawerOpen}`}
        title={
          editingBook
            ? `编辑书籍：${editingBook.bookName}`
            : '新增书籍（对齐美团 2.2 详情字段）'
        }
        open={drawerOpen}
        onOpenChange={setDrawerOpen}
        width={640}
        initialValues={initialFormValues}
        drawerProps={{ destroyOnHidden: true }}
        onFinish={async (values) => {
          const isPaid = Boolean(values.isPaid);
          const priceType = isPaid ? values.priceType : undefined;
          const priceFen =
            isPaid && priceType === 2 && values.priceYuan !== undefined
              ? Math.round(values.priceYuan * 100)
              : undefined;

          const payload: BookItem = {
            bookId: values.bookId.trim(),
            bookName: values.bookName.trim(),
            authorName: values.authorName.trim(),
            coverImageUrl: (values.coverImageUrl || '').trim(),
            introduction: values.introduction.trim(),
            cate1Name: values.cate1Name,
            cate2Name: values.cate2Name.trim(),
            cate3Name: (values.cate3Name || '').trim(),
            wordCount: Number(values.wordCount || 0),
            keyword: (values.keyword || '').replace(/，/g, ',').trim(),
            bookTag: (values.bookTag || '').replace(/，/g, ',').trim(),
            bookStatus: values.bookStatus,
            rank: Number(values.rank || 1),
            grade: values.grade,
            isShort: Boolean(values.isShort),
            isPaid,
            priceType,
            price: priceFen,
            lastChapterUpdateTime:
              editingBook?.lastChapterUpdateTime ?? Date.now(),
            publishedToMeituan: Boolean(values.publishedToMeituan),
          };

          if (editingBook) {
            await novelApi.updateBook(payload.bookId, payload);
          } else {
            await novelApi.createBook(payload);
          }
          message.success(
            editingBook ? '书籍信息已更新' : '书籍创建成功，已初始化默认卷',
          );
          await refreshAll();
          return true;
        }}
      >
        <ProFormText
          name="bookId"
          label="书籍 ID（bookId）"
          disabled={Boolean(editingBook)}
          tooltip="三方业务唯一书籍 ID，创建后不可修改"
          rules={[{ required: true, message: '请输入书籍 ID' }]}
        />
        <ProFormText
          name="bookName"
          label="书籍名称（bookName）"
          rules={[{ required: true, message: '请输入书籍名称' }]}
        />
        <ProFormText
          name="authorName"
          label="作者名（authorName）"
          rules={[{ required: true, message: '请输入作者名' }]}
        />
        <ProFormText
          name="coverImageUrl"
          label="封面图片链接（coverImageUrl）"
        />

        <Space style={{ display: 'flex' }} size={12} align="start">
          <ProFormSelect
            name="cate1Name"
            label="一级类目（cate1Name）"
            width="sm"
            tooltip="美团规定必为 男频 / 女频 / 出版 三选一"
            options={[
              { label: '男频', value: '男频' },
              { label: '女频', value: '女频' },
              { label: '出版', value: '出版' },
            ]}
            rules={[{ required: true, message: '请选择一级类目' }]}
          />
          <ProFormText
            name="cate2Name"
            label="二级类目（cate2Name）"
            width="sm"
            rules={[{ required: true, message: '请输入二级类目' }]}
          />
          <ProFormText
            name="cate3Name"
            label="三级类目（cate3Name，选填）"
            width="sm"
          />
        </Space>

        <Space style={{ display: 'flex' }} size={12} align="start">
          <ProFormSelect
            name="bookStatus"
            label="连载状态（bookStatus）"
            width="sm"
            options={[
              { label: '1 - 连载', value: 1 },
              { label: '2 - 暂停', value: 2 },
              { label: '3 - 完本', value: 3 },
            ]}
            rules={[{ required: true }]}
          />
          <ProFormSelect
            name="grade"
            label="书籍等级（grade）"
            width="xs"
            options={['S', 'A', 'B', 'C'].map((g) => ({ label: g, value: g }))}
            rules={[{ required: true }]}
          />
          <ProFormDigit
            name="rank"
            label="排序（rank）"
            width="xs"
            min={1}
            tooltip="数字越小，排名越靠前"
            fieldProps={{ precision: 0 }}
            rules={[{ required: true }]}
          />
          <ProFormDigit
            name="wordCount"
            label="当前字数"
            width="sm"
            min={0}
            tooltip="录入章节后会自动汇总更新"
            fieldProps={{ precision: 0 }}
          />
        </Space>

        <Space size={32}>
          <ProFormSwitch name="isShort" label="是否短篇小说（isShort）" />
          {access.canPublishBook && (
            <ProFormSwitch name="publishedToMeituan" label="开放给美团拉取" />
          )}
        </Space>

        <ProFormSwitch
          name="isPaid"
          label="是否付费（isPaid）"
          tooltip="开启后需选择分章或整本付费模式"
        />

        <ProFormDependency name={['isPaid', 'priceType']}>
          {({ isPaid, priceType }) => {
            if (!isPaid) return null;
            return (
              <div
                style={{
                  padding: '12px 16px',
                  borderRadius: 8,
                  marginBottom: 16,
                  border: '1px solid rgba(0,0,0,0.08)',
                }}
              >
                <ProFormRadio.Group
                  name="priceType"
                  label="付费类型（priceType）"
                  rules={[
                    { required: true, message: '付费书籍必须选择付费类型' },
                  ]}
                  options={[
                    { label: '1 - 分章购买（章节单独设价）', value: 1 },
                    { label: '2 - 整本购买（填写整本价格）', value: 2 },
                  ]}
                />
                {priceType === 2 && (
                  <ProFormDigit
                    name="priceYuan"
                    label="整本价格（元，提交时自动换算为分）"
                    min={0.01}
                    fieldProps={{ precision: 2, addonAfter: '元' }}
                    extra="美团接口 price 字段单位为分，保存时自动按 1 元 = 100 分换算"
                    rules={[{ required: true, message: '整本购买时价格必填' }]}
                  />
                )}
              </div>
            );
          }}
        </ProFormDependency>

        <ProFormText
          name="keyword"
          label="关键字（keyword，多个用英文逗号隔开）"
        />
        <ProFormText
          name="bookTag"
          label="书籍标签（bookTag，多个用英文逗号隔开）"
        />
        <ProFormTextArea
          name="introduction"
          label="书籍简介（introduction）"
          fieldProps={{ rows: 4, showCount: true, maxLength: 1000 }}
          rules={[{ required: true, message: '请输入书籍简介' }]}
        />
      </DrawerForm>
    </PageContainer>
  );
};

export default BooksPage;
