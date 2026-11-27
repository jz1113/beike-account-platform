import {
  DeleteOutlined,
  EditOutlined,
  UploadOutlined,
} from '@ant-design/icons';
import type { ProColumns } from '@ant-design/pro-components';
import {
  DrawerForm,
  ModalForm,
  PageContainer,
  ProCard,
  ProFormDependency,
  ProFormDigit,
  ProFormSelect,
  ProFormSwitch,
  ProFormText,
  ProFormTextArea,
  ProTable,
} from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history, useAccess, useSearchParams } from '@umijs/max';
import {
  Alert,
  App,
  Button,
  Empty,
  List,
  Modal,
  Popconfirm,
  Select,
  Space,
  Tag,
  Typography,
  Upload,
} from 'antd';
import dayjs from 'dayjs';
import React, { useMemo, useState } from 'react';
import { novelApi } from '@/services/novel/api';
import type { ChapterItem, VolumeItem } from '@/services/novel/types';
import {
  countChapterWords,
  normalizeChapterContent,
} from '@/utils/meituanSign';

const { Text } = Typography;

function parseTxtToChapters(
  rawText: string,
): Array<{ chapterName: string; content: string }> {
  const lines = rawText.replace(/\r\n/g, '\n').split('\n');
  const headingRegex =
    /^\s*(第[0-9一二三四五六七八九十百千万零两]+[章节回卷集篇].*|Chapter\s+\d+.*|序章.*|楔子.*)$/i;

  const result: Array<{ chapterName: string; content: string }> = [];
  let currentTitle = '';
  let buffer: string[] = [];

  const flush = () => {
    const content = normalizeChapterContent(buffer.join('\n'));
    if (currentTitle && content) {
      result.push({ chapterName: currentTitle.trim(), content });
    }
    buffer = [];
  };

  for (const line of lines) {
    if (headingRegex.test(line)) {
      flush();
      currentTitle = line.trim();
    } else if (currentTitle) {
      buffer.push(line);
    }
  }
  flush();

  if (result.length === 0 && rawText.trim()) {
    result.push({
      chapterName: '第1章 正文',
      content: normalizeChapterContent(rawText),
    });
  }
  return result;
}

const ChaptersPage: React.FC = () => {
  const { message } = App.useApp();
  const access = useAccess();
  const queryClient = useQueryClient();
  const [searchParams] = useSearchParams();

  const { data: books = [] } = useQuery({
    queryKey: ['novel-books'],
    queryFn: () => novelApi.listBooks(),
  });

  const urlBookId = searchParams.get('bookId') || '';
  const currentBookId = urlBookId || books[0]?.bookId || '';
  const currentBook = books.find((b) => b.bookId === currentBookId);

  const { data: volumes = [] } = useQuery({
    queryKey: ['novel-volumes', currentBookId],
    queryFn: () => novelApi.listVolumes(currentBookId),
    enabled: Boolean(currentBookId),
  });

  const { data: chapters = [], isLoading } = useQuery({
    queryKey: ['novel-chapters', currentBookId],
    queryFn: () => novelApi.listChapters(currentBookId),
    enabled: Boolean(currentBookId),
  });

  const [selectedVolumeId, setSelectedVolumeId] = useState<string>('ALL');
  const [volumeModalOpen, setVolumeModalOpen] = useState(false);
  const [editingVolume, setEditingVolume] = useState<VolumeItem | null>(null);

  const [chapterDrawerOpen, setChapterDrawerOpen] = useState(false);
  const [editingChapter, setEditingChapter] = useState<ChapterItem | null>(
    null,
  );

  const [importModalOpen, setImportModalOpen] = useState(false);
  const [importing, setImporting] = useState(false);
  const [importPreview, setImportPreview] = useState<
    Array<{ chapterName: string; content: string }>
  >([]);
  const [importTargetVolume, setImportTargetVolume] = useState<string>('-1');

  const bookVolumes = useMemo(() => {
    if (volumes.length === 0 && currentBookId) {
      return [
        {
          bookId: currentBookId,
          volumeId: '-1',
          volumeName: '正文',
          volumeIndex: 1,
        },
      ];
    }
    return [...volumes].sort((a, b) => a.volumeIndex - b.volumeIndex);
  }, [volumes, currentBookId]);

  const filteredChapters = useMemo(() => {
    return chapters
      .filter(
        (c) => selectedVolumeId === 'ALL' || c.volumeId === selectedVolumeId,
      )
      .sort((a, b) => a.chapterIndex - b.chapterIndex);
  }, [chapters, selectedVolumeId]);

  const nextChapterIndex = useMemo(() => {
    return chapters.length > 0
      ? Math.max(...chapters.map((c) => c.chapterIndex)) + 1
      : 0;
  }, [chapters]);

  const volumeNameMap = useMemo(() => {
    const map = new Map<string, string>();
    for (const v of bookVolumes) {
      map.set(v.volumeId, v.volumeName);
    }
    return map;
  }, [bookVolumes]);

  const syncAll = async () => {
    await Promise.all([
      queryClient.invalidateQueries({
        queryKey: ['novel-volumes', currentBookId],
      }),
      queryClient.invalidateQueries({
        queryKey: ['novel-chapters', currentBookId],
      }),
      queryClient.invalidateQueries({ queryKey: ['novel-books'] }),
      queryClient.invalidateQueries({ queryKey: ['novel-dashboard-stats'] }),
    ]);
  };

  const columns: ProColumns<ChapterItem>[] = [
    {
      title: '索引',
      dataIndex: 'chapterIndex',
      width: 72,
      tooltip: '美团规范要求章节索引从 0 依次递增',
    },
    {
      title: '章节名称',
      dataIndex: 'chapterName',
      width: 230,
      render: (_, record) => (
        <div>
          <div style={{ fontWeight: 500 }}>{record.chapterName}</div>
          <Text type="secondary" style={{ fontSize: 12 }}>
            ID: {record.chapterId}
          </Text>
        </div>
      ),
    },
    {
      title: '所属卷',
      dataIndex: 'volumeId',
      width: 135,
      render: (_, record) => (
        <Tag>
          {volumeNameMap.get(record.volumeId) || `卷(${record.volumeId})`}
        </Tag>
      ),
    },
    {
      title: '字数',
      dataIndex: 'wordCount',
      width: 95,
      render: (_, record) => `${record.wordCount.toLocaleString()} 字`,
    },
    {
      title: '收费策略',
      dataIndex: 'isPaid',
      width: 185,
      render: (_, record) => {
        if (!record.isPaid) {
          return <Tag color="green">免费阅读</Tag>;
        }
        return (
          <Space size={4} wrap>
            <Tag color="orange">付费</Tag>
            {currentBook?.isPaid &&
              currentBook.priceType === 1 &&
              record.price !== undefined && (
                <Tag color="purple">{record.price} 分</Tag>
              )}
            {record.freeViewRate !== undefined && (
              <Tag color="blue">试读 {record.freeViewRate}%</Tag>
            )}
          </Space>
        );
      },
    },
    {
      title: '更新时间',
      dataIndex: 'updateTime',
      width: 145,
      render: (_, record) => (
        <Text type="secondary" style={{ fontSize: 12 }}>
          {dayjs(record.updateTime).format('YYYY-MM-DD HH:mm')}
        </Text>
      ),
    },
    {
      title: '操作',
      valueType: 'option',
      width: 135,
      fixed: 'right',
      render: (_, record) =>
        [
          <a
            key="edit"
            onClick={() => {
              setEditingChapter(record);
              setChapterDrawerOpen(true);
            }}
          >
            {access.canEditChapter ? '编辑正文' : '审阅正文'}
          </a>,
          access.canEditChapter ? (
            <Popconfirm
              key="del"
              title="确认删除该章节？"
              onConfirm={async () => {
                await novelApi.deleteChapter(record.bookId, record.chapterId);
                message.success('章节已删除');
                await syncAll();
              }}
            >
              <a style={{ color: '#ff4d4f' }}>删除</a>
            </Popconfirm>
          ) : null,
        ].filter(Boolean),
    },
  ];

  return (
    <PageContainer
      header={{
        title: '卷与章节管理',
        subTitle: '维护书籍分卷、章节正文与批量拆章入库',
        extra: (
          <Space>
            <Text type="secondary">切换书籍：</Text>
            <Select
              style={{ width: 270 }}
              value={currentBookId || undefined}
              onChange={(val) => {
                setSelectedVolumeId('ALL');
                history.push(
                  `/meituan/novel/chapters?bookId=${encodeURIComponent(val)}`,
                );
              }}
              options={books.map((b) => ({
                label: `${b.bookName} (${b.bookId})`,
                value: b.bookId,
              }))}
            />
          </Space>
        ),
      }}
    >
      {!currentBook ? (
        <ProCard>
          <Empty description="暂无书籍，请先在「书籍管理」中新增书籍" />
        </ProCard>
      ) : (
        <Space direction="vertical" size={16} style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            title={
              currentBook.isPaid
                ? currentBook.priceType === 2
                  ? `当前书籍为【整本购买】（整本价 ${currentBook.price ?? 0} 分）：免费章设 isPaid=false，收费章设 isPaid=true，无需填写单章价格。`
                  : '当前书籍为【单章购买】：收费章节需设 isPaid=true 且必填单章价格（单位：分），可配置 0~100% 免费试读比例。'
                : '当前书籍为【免费书籍】：所有章节建议保持免费状态。'
            }
          />

          <ProCard split="vertical" variant="outlined">
            <ProCard
              title="卷目录（2.3）"
              colSpan={{ xs: 24, md: 7, lg: 6 }}
              extra={
                access.canEditChapter ? (
                  <Button
                    size="small"
                    type="link"
                    onClick={() => {
                      setEditingVolume(null);
                      setVolumeModalOpen(true);
                    }}
                  >
                    新增卷
                  </Button>
                ) : null
              }
            >
              <List
                size="small"
                dataSource={[
                  {
                    bookId: currentBookId,
                    volumeId: 'ALL',
                    volumeName: `全部章节（${chapters.length}）`,
                    volumeIndex: 0,
                  },
                  ...bookVolumes,
                ]}
                renderItem={(vol) => {
                  const active = selectedVolumeId === vol.volumeId;
                  const isAll = vol.volumeId === 'ALL';
                  return (
                    <List.Item
                      style={{
                        cursor: 'pointer',
                        padding: '10px 12px',
                        borderRadius: 6,
                        marginBottom: 4,
                        background: active
                          ? 'rgba(22, 119, 255, 0.1)'
                          : 'transparent',
                        color: active ? '#1677ff' : undefined,
                      }}
                      onClick={() => setSelectedVolumeId(vol.volumeId)}
                      actions={
                        isAll || !access.canEditChapter
                          ? undefined
                          : [
                              <EditOutlined
                                key="edit"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  setEditingVolume(vol);
                                  setVolumeModalOpen(true);
                                }}
                              />,
                              vol.volumeId !== '-1' ? (
                                <Popconfirm
                                  key="del"
                                  title="删除该卷？"
                                  description="卷下章节将自动归入默认卷(-1)"
                                  onConfirm={async (e) => {
                                    e?.stopPropagation();
                                    await novelApi.deleteVolume(
                                      currentBookId,
                                      vol.volumeId,
                                    );
                                    if (selectedVolumeId === vol.volumeId)
                                      setSelectedVolumeId('ALL');
                                    message.success('卷已删除');
                                    await syncAll();
                                  }}
                                >
                                  <DeleteOutlined
                                    style={{ color: '#ff4d4f' }}
                                    onClick={(e) => e.stopPropagation()}
                                  />
                                </Popconfirm>
                              ) : null,
                            ].filter(Boolean)
                      }
                    >
                      <div style={{ minWidth: 0 }}>
                        <div style={{ fontWeight: active ? 600 : 400 }}>
                          {vol.volumeName}
                        </div>
                        {!isAll && (
                          <Text type="secondary" style={{ fontSize: 11 }}>
                            ID: {vol.volumeId} · 序号 {vol.volumeIndex}
                          </Text>
                        )}
                      </div>
                    </List.Item>
                  );
                }}
              />
            </ProCard>

            <ProCard title={`章节列表（共 ${filteredChapters.length} 章）`}>
              <ProTable<ChapterItem>
                rowKey="chapterId"
                loading={isLoading}
                columns={columns}
                dataSource={filteredChapters}
                search={false}
                options={{
                  reload: () => void syncAll(),
                  density: true,
                  setting: true,
                }}
                scroll={{ x: 900 }}
                pagination={{ pageSize: 10 }}
                toolBarRender={() =>
                  access.canEditChapter
                    ? [
                        <Button
                          key="import"
                          onClick={() => {
                            setImportPreview([]);
                            setImportTargetVolume(
                              selectedVolumeId !== 'ALL'
                                ? selectedVolumeId
                                : bookVolumes[0]?.volumeId || '-1',
                            );
                            setImportModalOpen(true);
                          }}
                        >
                          TXT 批量分章导入
                        </Button>,
                        <Button
                          key="add"
                          type="primary"
                          onClick={() => {
                            setEditingChapter(null);
                            setChapterDrawerOpen(true);
                          }}
                        >
                          新增章节
                        </Button>,
                      ]
                    : []
                }
              />
            </ProCard>
          </ProCard>
        </Space>
      )}

      <ModalForm<VolumeItem>
        key={
          editingVolume ? editingVolume.volumeId : `new-vol-${volumeModalOpen}`
        }
        title={editingVolume ? '编辑卷信息' : '新增卷（对齐美团 2.3）'}
        open={volumeModalOpen}
        onOpenChange={setVolumeModalOpen}
        width={460}
        initialValues={
          editingVolume ?? {
            bookId: currentBookId,
            volumeId: `VOL${Date.now().toString().slice(-4)}`,
            volumeName: `第${bookVolumes.length + 1}卷`,
            volumeIndex: bookVolumes.length + 1,
          }
        }
        modalProps={{ destroyOnHidden: true }}
        onFinish={async (values) => {
          await novelApi.saveVolume(currentBookId, {
            bookId: currentBookId,
            volumeId: values.volumeId.trim(),
            volumeName: values.volumeName.trim(),
            volumeIndex: Number(values.volumeIndex),
          });
          message.success('卷信息已保存');
          await syncAll();
          return true;
        }}
      >
        <ProFormText
          name="volumeId"
          label="卷 ID（volumeId）"
          disabled={Boolean(editingVolume)}
          tooltip="无卷概念时默认使用 -1"
          rules={[{ required: true }]}
        />
        <ProFormText
          name="volumeName"
          label="卷名称（volumeName）"
          rules={[{ required: true }]}
        />
        <ProFormDigit
          name="volumeIndex"
          label="卷索引（volumeIndex）"
          min={1}
          tooltip="美团规定从 1 依次递增"
          fieldProps={{ precision: 0 }}
          rules={[{ required: true }]}
        />
      </ModalForm>

      <DrawerForm<ChapterItem>
        key={
          editingChapter
            ? editingChapter.chapterId
            : `new-ch-${chapterDrawerOpen}`
        }
        title={
          !access.canEditChapter
            ? `审阅章节：${editingChapter?.chapterName || ''}`
            : editingChapter
              ? `编辑章节：${editingChapter.chapterName}`
              : '新增章节（对齐美团 2.4 & 2.5）'
        }
        readonly={!access.canEditChapter}
        submitter={access.canEditChapter ? undefined : false}
        open={chapterDrawerOpen}
        onOpenChange={setChapterDrawerOpen}
        width={700}
        initialValues={
          editingChapter ?? {
            bookId: currentBookId,
            chapterId: `CH_${currentBookId}_${nextChapterIndex}`,
            volumeId:
              selectedVolumeId !== 'ALL'
                ? selectedVolumeId
                : bookVolumes[0]?.volumeId || '-1',
            chapterName: `第${nextChapterIndex + 1}章 `,
            chapterIndex: nextChapterIndex,
            isPaid: false,
            freeViewRate: 30,
            content: '',
          }
        }
        drawerProps={{ destroyOnHidden: true }}
        onFinish={async (values) => {
          const normalizedContent = normalizeChapterContent(
            values.content || '',
          );
          const isPaid = Boolean(values.isPaid);
          const payload: ChapterItem = {
            bookId: currentBookId,
            chapterId: values.chapterId.trim(),
            volumeId: values.volumeId || '-1',
            chapterName: values.chapterName.trim(),
            chapterIndex: Number(values.chapterIndex),
            wordCount: countChapterWords(normalizedContent),
            updateTime: Date.now(),
            isPaid,
            price:
              isPaid && currentBook?.isPaid && currentBook.priceType === 1
                ? Number(values.price)
                : undefined,
            freeViewRate: isPaid ? Number(values.freeViewRate ?? 0) : undefined,
            content: normalizedContent,
          };
          await novelApi.saveChapter(currentBookId, payload);
          message.success('章节已保存，段落已规范为 \\n\\n 分隔');
          await syncAll();
          return true;
        }}
      >
        <Space style={{ display: 'flex' }} size={12} align="start">
          <ProFormText
            name="chapterId"
            label="章节 ID（chapterId）"
            width="sm"
            disabled={Boolean(editingChapter)}
            rules={[{ required: true }]}
          />
          <ProFormSelect
            name="volumeId"
            label="所属卷（volumeId）"
            width="sm"
            options={bookVolumes.map((v) => ({
              label: `${v.volumeName} (${v.volumeId})`,
              value: v.volumeId,
            }))}
            rules={[{ required: true }]}
          />
          <ProFormDigit
            name="chapterIndex"
            label="章节索引（chapterIndex）"
            width="xs"
            min={0}
            tooltip="美团规范：从 0 依次递增"
            fieldProps={{ precision: 0 }}
            rules={[{ required: true }]}
          />
        </Space>

        <ProFormText
          name="chapterName"
          label="章节名称（chapterName）"
          rules={[{ required: true, message: '请输入章节名称' }]}
        />

        <ProFormSwitch name="isPaid" label="本章是否付费（isPaid）" />

        <ProFormDependency name={['isPaid']}>
          {({ isPaid }) => {
            if (!isPaid) return null;
            return (
              <Space style={{ display: 'flex' }} size={16} align="start">
                {currentBook?.isPaid && currentBook.priceType === 1 && (
                  <ProFormDigit
                    name="price"
                    label="单章价格（分，price）"
                    width="sm"
                    min={1}
                    fieldProps={{ precision: 0, addonAfter: '分' }}
                    rules={[
                      { required: true, message: '按章购买且本章收费时必传' },
                    ]}
                  />
                )}
                <ProFormDigit
                  name="freeViewRate"
                  label="免费试读比例（freeViewRate）"
                  width="sm"
                  min={0}
                  max={100}
                  tooltip="取值 0~100，表示免费试读内容比例"
                  fieldProps={{ precision: 0, addonAfter: '%' }}
                />
              </Space>
            );
          }}
        </ProFormDependency>

        <ProFormTextArea
          name="content"
          label="章节正文（content，保存时自动以 \n\n 分隔段落）"
          fieldProps={{ rows: 14, showCount: true }}
          rules={[{ required: true, message: '请输入章节正文' }]}
        />
      </DrawerForm>

      <Modal
        title="TXT 小说智能分章批量导入"
        open={importModalOpen}
        onCancel={() => setImportModalOpen(false)}
        width={620}
        confirmLoading={importing}
        okText={`确认导入（${importPreview.length} 章）`}
        okButtonProps={{ disabled: importPreview.length === 0 }}
        onOk={async () => {
          setImporting(true);
          try {
            const res = await novelApi.batchImportChapters(
              currentBookId,
              importTargetVolume,
              importPreview,
            );
            message.success(`成功导入 ${res.imported} 个章节`);
            setImportModalOpen(false);
            await syncAll();
          } finally {
            setImporting(false);
          }
        }}
      >
        <Space direction="vertical" size={14} style={{ width: '100%' }}>
          <Space>
            <Text>导入至卷：</Text>
            <Select
              style={{ width: 240 }}
              value={importTargetVolume}
              onChange={setImportTargetVolume}
              options={bookVolumes.map((v) => ({
                label: `${v.volumeName} (${v.volumeId})`,
                value: v.volumeId,
              }))}
            />
          </Space>

          <Upload.Dragger
            accept=".txt"
            maxCount={1}
            beforeUpload={(file) => {
              const reader = new FileReader();
              reader.onload = () => {
                const text = String(reader.result || '');
                const parsed = parseTxtToChapters(text);
                setImportPreview(parsed);
                message.success(`已解析出 ${parsed.length} 个章节`);
              };
              reader.readAsText(file, 'utf-8');
              return false;
            }}
          >
            <p className="ant-upload-drag-icon">
              <UploadOutlined />
            </p>
            <p className="ant-upload-text">
              点击或拖拽 UTF-8 编码的 .txt 小说文件到此处
            </p>
            <p className="ant-upload-hint">
              自动按「第X章 / 第X回 / Chapter X」切分章节，并将段落规范化为 \n\n
            </p>
          </Upload.Dragger>

          {importPreview.length > 0 && (
            <div
              style={{
                maxHeight: 220,
                overflowY: 'auto',
                border: '1px solid rgba(0,0,0,0.08)',
                borderRadius: 6,
                padding: 8,
              }}
            >
              <List
                size="small"
                dataSource={importPreview.slice(0, 30)}
                renderItem={(item, idx) => (
                  <List.Item>
                    <Text ellipsis style={{ maxWidth: 380 }}>
                      [{nextChapterIndex + idx}] {item.chapterName}
                    </Text>
                    <Text type="secondary">
                      {countChapterWords(item.content)} 字
                    </Text>
                  </List.Item>
                )}
              />
            </div>
          )}
        </Space>
      </Modal>
    </PageContainer>
  );
};

export default ChaptersPage;
