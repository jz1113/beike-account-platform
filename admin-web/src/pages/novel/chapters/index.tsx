import {
  BookOutlined,
  DollarOutlined,
  EditOutlined,
  ReadOutlined,
  TableOutlined,
  UploadOutlined,
} from '@ant-design/icons';
import type { ProColumns } from '@ant-design/pro-components';
import {
  ModalForm,
  PageContainer,
  ProCard,
  ProFormDigit,
  ProFormText,
  ProTable,
} from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { history, useAccess, useSearchParams } from '@umijs/max';
import {
  App,
  Button,
  Empty,
  Flex,
  Modal,
  Popconfirm,
  Radio,
  Segmented,
  Select,
  Space,
  Tag,
  Typography,
  Upload,
} from 'antd';
import dayjs from 'dayjs';
import React, { useMemo, useState } from 'react';
import { novelApi } from '@/services/manage/novels';
import type { ChapterItem, VolumeItem } from '@/services/manage/types';
import {
  countChapterWords,
  normalizeChapterContent,
} from '@/utils/meituanSign';
import { PricingNodeModal } from '../books/PricingNodeModal';
import { ChapterWriterStudio } from './ChapterWriterStudio';

const { Text } = Typography;

function parseTxtToChapters(
  rawText: string,
): Array<{ key: string; chapterName: string; content: string }> {
  const lines = rawText.replace(/\r\n/g, '\n').split('\n');
  const headingRegex =
    /^\s*(第[0-9一二三四五六七八九十百千万零两〇]+[章节回卷集篇].*|Chapter\s+\d+.*|序章.*|楔子.*|0?[1-9]|[1-9]\d{1,2})$/i;

  const result: Array<{ key: string; chapterName: string; content: string }> =
    [];
  let currentTitle = '';
  let buffer: string[] = [];

  const flush = () => {
    const content = normalizeChapterContent(buffer.join('\n'));
    if (currentTitle && content) {
      result.push({
        key: `preview-${result.length + 1}-${currentTitle.trim()}`,
        chapterName: currentTitle.trim(),
        content,
      });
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
      key: 'preview-1-default',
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
  const [searchParams, setSearchParams] = useSearchParams();

  const { data: books = [] } = useQuery({
    queryKey: ['novel-books'],
    queryFn: () => novelApi.listBooks(),
  });

  const urlBookId = searchParams.get('bookId') || '';
  const urlChapterId = searchParams.get('chapterId') || '';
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

  const [workMode, setWorkMode] = useState<'studio' | 'directory'>('studio');
  const [selectedVolumeId, setSelectedVolumeId] = useState<string>('ALL');
  const [volumeModalOpen, setVolumeModalOpen] = useState(false);
  const [editingVolume, setEditingVolume] = useState<VolumeItem | null>(null);

  const [importModalOpen, setImportModalOpen] = useState(false);
  const [importing, setImporting] = useState(false);
  const [importStrategy, setImportStrategy] = useState<'replace' | 'append'>(
    'replace',
  );
  const [importFile, setImportFile] = useState<File | null>(null);
  const [importPreview, setImportPreview] = useState<
    Array<{ key: string; chapterName: string; content: string }>
  >([]);
  const [importTargetVolume, setImportTargetVolume] = useState<string>('-1');
  const [pricingModalOpen, setPricingModalOpen] = useState(false);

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

  const sortedChapters = useMemo(
    () => [...chapters].sort((a, b) => a.chapterIndex - b.chapterIndex),
    [chapters],
  );

  const activeChapterId = useMemo(() => {
    if (
      urlChapterId &&
      sortedChapters.some((c) => c.chapterId === urlChapterId)
    ) {
      return urlChapterId;
    }
    return sortedChapters[0]?.chapterId || '';
  }, [sortedChapters, urlChapterId]);

  const filteredChapters = useMemo(() => {
    return sortedChapters.filter(
      (c) => selectedVolumeId === 'ALL' || c.volumeId === selectedVolumeId,
    );
  }, [sortedChapters, selectedVolumeId]);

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

  const selectBook = (nextBookId: string) => {
    setSelectedVolumeId('ALL');
    setSearchParams({ bookId: nextBookId });
  };

  const selectChapterInUrl = (chapterId: string) => {
    if (!currentBookId) return;
    setSearchParams({ bookId: currentBookId, chapterId });
  };

  const openChapterInStudio = (chapterId: string) => {
    selectChapterInUrl(chapterId);
    setWorkMode('studio');
  };

  const handleDeleteVolume = async (volumeId: string) => {
    await novelApi.deleteVolume(currentBookId, volumeId);
    if (selectedVolumeId === volumeId) {
      setSelectedVolumeId('ALL');
    }
    message.success('分卷已删除，卷内章节已移入正文卷');
    await syncAll();
  };

  const handleDeleteChapter = async (chapterId: string) => {
    await novelApi.deleteChapter(currentBookId, chapterId);
    message.success('章节已删除');
    await syncAll();
  };

  const directoryColumns: ProColumns<ChapterItem>[] = [
    {
      title: '章序',
      dataIndex: 'chapterIndex',
      width: 90,
      render: (_, record) => {
        const order =
          sortedChapters.findIndex((c) => c.chapterId === record.chapterId) + 1;
        return `第 ${order > 0 ? order : record.chapterIndex + 1} 章`;
      },
    },
    {
      title: '章节标题',
      dataIndex: 'chapterName',
      width: 260,
      render: (_, record) => (
        <a
          style={{ fontWeight: 500 }}
          onClick={() => openChapterInStudio(record.chapterId)}
        >
          {record.chapterName}
        </a>
      ),
    },
    {
      title: '所属分卷',
      dataIndex: 'volumeId',
      width: 130,
      render: (_, record) => (
        <Tag>{volumeNameMap.get(record.volumeId) || '正文'}</Tag>
      ),
    },
    {
      title: '净字数',
      dataIndex: 'wordCount',
      width: 105,
      render: (_, record) => `${record.wordCount.toLocaleString()} 字`,
    },
    {
      title: '计费状态',
      dataIndex: 'isPaid',
      width: 175,
      render: (_, record) => {
        if (!currentBook?.isPaid || !record.isPaid) {
          return <Tag color="green">免费阅读</Tag>;
        }
        return (
          <Space size={4} wrap>
            <Tag color="orange">VIP 收费</Tag>
            {currentBook.priceType === 1 && record.price !== undefined && (
              <Tag color="purple">{record.price} 分</Tag>
            )}
            {record.freeViewRate !== undefined && record.freeViewRate > 0 && (
              <Tag color="blue">试读 {record.freeViewRate}%</Tag>
            )}
          </Space>
        );
      },
    },
    {
      title: '最后修改',
      dataIndex: 'updateTime',
      width: 150,
      render: (_, record) => (
        <Text type="secondary" style={{ fontSize: 12 }}>
          {dayjs(record.updateTime).format('YYYY-MM-DD HH:mm')}
        </Text>
      ),
    },
    {
      title: '操作',
      valueType: 'option',
      width: 195,
      fixed: 'right',
      render: (_, record) =>
        [
          <a key="write" onClick={() => openChapterInStudio(record.chapterId)}>
            {access.canEditChapter ? '修改正文' : '查看正文'}
          </a>,
          <a
            key="read"
            onClick={() =>
              history.push(
                `/novel/reader?bookId=${encodeURIComponent(record.bookId)}&chapterId=${encodeURIComponent(record.chapterId)}`,
              )
            }
          >
            阅读预览
          </a>,
          access.canDeleteBook ? (
            <Popconfirm
              key="del"
              title="确认删除该章节？"
              onConfirm={() => void handleDeleteChapter(record.chapterId)}
            >
              <a style={{ color: 'var(--ant-red-7)' }}>删除</a>
            </Popconfirm>
          ) : null,
        ].filter(Boolean),
    },
  ];

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      {/* 顶部紧凑作家工作台栏 */}
      <ProCard
        variant="outlined"
        size="small"
        style={{ borderRadius: 12, marginBottom: 12 }}
      >
        <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
          <Space wrap size={10}>
            {currentBook &&
              (currentBook.coverImageUrl ? (
                <img
                  src={currentBook.coverImageUrl}
                  alt={currentBook.bookName}
                  referrerPolicy="no-referrer"
                  style={{
                    width: 28,
                    height: 37,
                    objectFit: 'cover',
                    borderRadius: 4,
                    flexShrink: 0,
                  }}
                />
              ) : (
                <BookOutlined
                  style={{ fontSize: 18, color: 'var(--ant-blue-7)' }}
                />
              ))}

            <Select
              showSearch={{
                filterOption: (input, option) => {
                  const q = input.trim().toLowerCase();
                  if (!q) return true;
                  const target = String(option?.searchKey || '').toLowerCase();
                  return target.includes(q);
                },
              }}
              style={{ width: 250 }}
              placeholder="选择正在编辑的作品"
              value={currentBookId || undefined}
              onChange={selectBook}
              options={books.map((b) => ({
                label: b.bookName,
                value: b.bookId,
                searchKey: `${b.bookName} ${b.authorName} ${b.bookId}`,
              }))}
            />

            {currentBook && (
              <Space size={6} wrap>
                <Tag color="blue" style={{ margin: 0 }}>
                  {currentBook.cate1Name}
                </Tag>
                <Tag
                  color={currentBook.bookStatus === 3 ? 'green' : 'processing'}
                  style={{ margin: 0 }}
                >
                  {currentBook.bookStatus === 3
                    ? '已完本'
                    : currentBook.bookStatus === 2
                      ? '暂停'
                      : '连载中'}
                </Tag>
                {currentBook.isPaid ? (
                  <Tag color="orange" style={{ margin: 0 }}>
                    {currentBook.priceType === 2
                      ? `整本 ¥${((currentBook.price || 0) / 100).toFixed(2)}`
                      : '分章付费'}
                  </Tag>
                ) : (
                  <Tag color="green" style={{ margin: 0 }}>
                    免费阅读
                  </Tag>
                )}
                <Text type="secondary" style={{ fontSize: 12.5 }}>
                  共 {chapters.length} 章 ·{' '}
                  {currentBook.wordCount.toLocaleString()} 字
                </Text>
              </Space>
            )}
          </Space>

          <Space wrap size={8}>
            <Segmented
              value={workMode}
              onChange={(v) => setWorkMode(v as 'studio' | 'directory')}
              options={[
                {
                  label: '正文修改',
                  value: 'studio',
                  icon: <EditOutlined />,
                },
                {
                  label: '章节目录',
                  value: 'directory',
                  icon: <TableOutlined />,
                },
              ]}
            />

            {currentBook && (
              <>
                {access.canEditChapter && (
                  <Button
                    icon={<UploadOutlined />}
                    onClick={() => {
                      setImportFile(null);
                      setImportPreview([]);
                      setImportTargetVolume(
                        selectedVolumeId !== 'ALL'
                          ? selectedVolumeId
                          : bookVolumes[0]?.volumeId || '-1',
                      );
                      setImportModalOpen(true);
                    }}
                  >
                    导入 TXT
                  </Button>
                )}
                {access.canEditBook && (
                  <Button
                    icon={<DollarOutlined />}
                    onClick={() => setPricingModalOpen(true)}
                  >
                    付费节点
                  </Button>
                )}
                <Button
                  icon={<ReadOutlined />}
                  onClick={() =>
                    history.push(
                      `/novel/reader?bookId=${encodeURIComponent(currentBook.bookId)}${activeChapterId ? `&chapterId=${encodeURIComponent(activeChapterId)}` : ''}`,
                    )
                  }
                >
                  阅读预览
                </Button>
              </>
            )}
          </Space>
        </Flex>
      </ProCard>

      {!currentBook ? (
        <ProCard variant="outlined" style={{ borderRadius: 12 }}>
          <Empty description="暂无作品，请先在「书籍管理」中创建或导入作品" />
        </ProCard>
      ) : workMode === 'studio' ? (
        <ChapterWriterStudio
          key={currentBook.bookId}
          book={currentBook}
          volumes={bookVolumes}
          chapters={sortedChapters}
          activeChapterId={activeChapterId}
          canEdit={Boolean(access.canEditChapter)}
          canDelete={Boolean(access.canDeleteBook)}
          onSelectChapter={selectChapterInUrl}
          onOpenVolumeModal={(vol) => {
            setEditingVolume(vol ?? null);
            setVolumeModalOpen(true);
          }}
          onDeleteVolume={handleDeleteVolume}
          onDeleteChapter={handleDeleteChapter}
          onPreviewReader={(chId) =>
            history.push(
              `/novel/reader?bookId=${encodeURIComponent(currentBook.bookId)}${chId ? `&chapterId=${encodeURIComponent(chId)}` : ''}`,
            )
          }
          onSaved={async (savedChapterId) => {
            selectChapterInUrl(savedChapterId);
            await syncAll();
          }}
        />
      ) : (
        <ProCard variant="outlined" style={{ borderRadius: 12 }}>
          <Flex
            justify="space-between"
            align="center"
            wrap="wrap"
            gap={10}
            style={{ marginBottom: 12 }}
          >
            <Space wrap size={8}>
              <Text type="secondary">按分卷筛选：</Text>
              <Tag.CheckableTag
                checked={selectedVolumeId === 'ALL'}
                onChange={() => setSelectedVolumeId('ALL')}
                style={{ padding: '2px 10px', borderRadius: 14 }}
              >
                全部分卷（{chapters.length}）
              </Tag.CheckableTag>
              {bookVolumes.map((vol) => (
                <Tag.CheckableTag
                  key={vol.volumeId}
                  checked={selectedVolumeId === vol.volumeId}
                  onChange={() => setSelectedVolumeId(vol.volumeId)}
                  style={{ padding: '2px 10px', borderRadius: 14 }}
                >
                  {vol.volumeName}
                </Tag.CheckableTag>
              ))}
            </Space>

            {access.canEditChapter && (
              <Button
                size="small"
                onClick={() => {
                  setEditingVolume(null);
                  setVolumeModalOpen(true);
                }}
              >
                新建分卷
              </Button>
            )}
          </Flex>

          <ProTable<ChapterItem>
            rowKey="chapterId"
            loading={isLoading}
            columns={directoryColumns}
            dataSource={filteredChapters}
            search={false}
            options={{
              reload: () => void syncAll(),
              density: true,
              setting: true,
            }}
            scroll={{ x: 920 }}
            pagination={{ pageSize: 15, showSizeChanger: true }}
          />
        </ProCard>
      )}

      {/* 清洁版分卷新建 / 编辑弹窗 */}
      <ModalForm<VolumeItem>
        key={
          editingVolume ? editingVolume.volumeId : `new-vol-${volumeModalOpen}`
        }
        title={editingVolume ? '重命名分卷' : '新建分卷'}
        open={volumeModalOpen}
        onOpenChange={setVolumeModalOpen}
        width={420}
        initialValues={
          editingVolume ?? {
            bookId: currentBookId,
            volumeId: `VOL${Date.now().toString().slice(-6)}`,
            volumeName: `第${bookVolumes.length + 1}卷 `,
            volumeIndex: bookVolumes.length + 1,
          }
        }
        modalProps={{ centered: true, destroyOnHidden: true }}
        onFinish={async (values) => {
          const volumeId =
            editingVolume?.volumeId ||
            values.volumeId?.trim() ||
            `VOL${Date.now().toString().slice(-6)}`;
          await novelApi.saveVolume(currentBookId, {
            bookId: currentBookId,
            volumeId,
            volumeName: values.volumeName.trim(),
            volumeIndex: Number(values.volumeIndex),
          });
          message.success('分卷信息已保存');
          await syncAll();
          return true;
        }}
      >
        <ProFormText
          name="volumeName"
          label="分卷名称"
          placeholder="例如：第一卷 风起青萍 / 番外篇"
          rules={[{ required: true, message: '请输入分卷名称' }]}
        />
        <ProFormDigit
          name="volumeIndex"
          label="分卷排序"
          min={1}
          tooltip="数字越小在目录中越靠前展示"
          fieldProps={{ precision: 0 }}
          rules={[{ required: true, message: '请输入分卷排序序号' }]}
        />
      </ModalForm>

      {/* 导入 TXT 文稿弹窗（支持全本覆盖替换或追加） */}
      <Modal
        centered
        destroyOnHidden
        title="导入 TXT 正文文稿"
        open={importModalOpen}
        onCancel={() => setImportModalOpen(false)}
        width={620}
        confirmLoading={importing}
        okText={
          importStrategy === 'replace'
            ? `确认覆盖替换（约 ${importPreview.length} 章）`
            : `确认追加导入（${importPreview.length} 章）`
        }
        okButtonProps={{
          disabled: importPreview.length === 0 || !importFile,
        }}
        onOk={async () => {
          if (!importFile) return;
          setImporting(true);
          try {
            if (importStrategy === 'replace') {
              const res = await novelApi.importBookTxt(
                currentBookId,
                importFile,
                { volumeId: importTargetVolume, replaceAll: true },
              );
              message.success(
                `已全本替换正稿：共 ${res.imported} 章（${res.book?.wordCount.toLocaleString()} 字）`,
              );
            } else {
              const res = await novelApi.batchImportChapters(
                currentBookId,
                importTargetVolume,
                importPreview,
              );
              message.success(`已追加导入 ${res.imported} 个章节`);
            }
            setImportModalOpen(false);
            await syncAll();
          } finally {
            setImporting(false);
          }
        }}
      >
        <Flex vertical gap={14}>
          <Flex justify="space-between" align="center" wrap="wrap" gap={10}>
            <Radio.Group
              value={importStrategy}
              onChange={(e) => setImportStrategy(e.target.value)}
              optionType="button"
              buttonStyle="solid"
              size="small"
              options={[
                { label: '全本覆盖替换正稿', value: 'replace' },
                { label: '按章追加至末尾', value: 'append' },
              ]}
            />
            <Space>
              <Text>归属分卷：</Text>
              <Select
                size="small"
                style={{ width: 160 }}
                value={importTargetVolume}
                onChange={setImportTargetVolume}
                options={bookVolumes.map((v) => ({
                  label: v.volumeName,
                  value: v.volumeId,
                }))}
              />
            </Space>
          </Flex>

          <Upload.Dragger
            accept=".txt"
            maxCount={1}
            beforeUpload={(file) => {
              if (file.size > 32 * 1024 * 1024) {
                message.error('TXT 文稿体积不能超过 32MB');
                return Upload.LIST_IGNORE;
              }
              setImportFile(file);
              void file.arrayBuffer().then((buf) => {
                let text = '';
                try {
                  text = new TextDecoder('utf-8', { fatal: true }).decode(buf);
                } catch {
                  text = new TextDecoder('gb18030').decode(buf);
                }
                const parsed = parseTxtToChapters(text);
                setImportPreview(parsed);
                message.success(`已自动切分出 ${parsed.length} 个章节`);
              });
              return false;
            }}
          >
            <p className="ant-upload-drag-icon">
              <UploadOutlined />
            </p>
            <p className="ant-upload-text">
              点击或拖拽 UTF-8 / GBK 编码的 .txt 小说文稿到此处
            </p>
            <p className="ant-upload-hint">
              自动识别「第X章 / 第X回 / Chapter X」切分章节，并自动清理冗余空行
            </p>
          </Upload.Dragger>

          {importPreview.length > 0 && (
            <div
              style={{
                maxHeight: 220,
                overflowY: 'auto',
                border: '1px solid var(--ant-color-border-secondary)',
                borderRadius: 8,
                padding: '6px 10px',
              }}
            >
              <Flex vertical gap={6}>
                {importPreview.slice(0, 30).map((item, idx) => (
                  <Flex
                    key={item.key}
                    justify="space-between"
                    align="center"
                    style={{
                      padding: '4px 2px',
                      borderBottom:
                        '1px solid var(--ant-color-border-secondary)',
                    }}
                  >
                    <Text ellipsis style={{ maxWidth: 390 }}>
                      第{' '}
                      {importStrategy === 'replace'
                        ? idx + 1
                        : sortedChapters.length + idx + 1}{' '}
                      章 · {item.chapterName}
                    </Text>
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      {countChapterWords(item.content).toLocaleString()} 字
                    </Text>
                  </Flex>
                ))}
              </Flex>
            </div>
          )}
        </Flex>
      </Modal>

      <PricingNodeModal
        open={pricingModalOpen}
        book={currentBook}
        onClose={() => setPricingModalOpen(false)}
        onSuccess={syncAll}
      />
    </PageContainer>
  );
};

export default ChaptersPage;
