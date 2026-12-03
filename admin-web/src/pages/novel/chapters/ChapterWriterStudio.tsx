import {
  ArrowDownOutlined,
  ArrowUpOutlined,
  CheckCircleFilled,
  DeleteOutlined,
  EditOutlined,
  EyeOutlined,
  FolderAddOutlined,
  FormatPainterOutlined,
  LeftOutlined,
  MenuFoldOutlined,
  MenuUnfoldOutlined,
  PlusOutlined,
  RightOutlined,
  SaveOutlined,
  SearchOutlined,
} from '@ant-design/icons';
import {
  App,
  Button,
  Empty,
  Flex,
  Input,
  InputNumber,
  Popconfirm,
  Select,
  Space,
  Switch,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { novelApi } from '@/services/manage/novels';
import type {
  BookItem,
  ChapterItem,
  VolumeItem,
} from '@/services/manage/types';
import {
  countChapterWords,
  normalizeChapterContent,
} from '@/utils/meituanSign';
import {
  NovelPaperSurface,
  platformPaper,
} from '../components/NovelPaperSurface';

const { Text } = Typography;

type PaperThemeKey = 'platform' | 'white' | 'parchment' | 'green';

interface PaperThemeConfig {
  label: string;
  swatch: string;
  canvasBg: string;
  paperBg: string;
  border: string;
  text: string;
  subText: string;
}

const PAPER_THEMES: Record<PaperThemeKey, PaperThemeConfig> = {
  platform: {
    ...platformPaper,
    canvasBg: 'var(--shell-page-bg)',
    paperBg: 'var(--ant-color-bg-container)',
  },
  white: {
    label: '纯白稿纸',
    swatch: '#FFFFFF',
    canvasBg: '#F4F5F7',
    paperBg: '#FFFFFF',
    border: 'rgba(15, 23, 42, 0.08)',
    text: '#1F2329',
    subText: '#646A73',
  },
  parchment: {
    label: '起点羊皮',
    swatch: '#FAF6ED',
    canvasBg: '#EFE7D6',
    paperBg: '#FAF6ED',
    border: 'rgba(138, 118, 86, 0.22)',
    text: '#26221E',
    subText: '#756A5C',
  },
  green: {
    label: '护眼青绿',
    swatch: '#E8F3E6',
    canvasBg: '#D8E7D4',
    paperBg: '#E8F3E6',
    border: 'rgba(56, 108, 60, 0.2)',
    text: '#1E2D1E',
    subText: '#536A53',
  },
};

const WRITER_PREF_KEY = 'beike_novel_writer_prefs_v1';

interface WriterPrefs {
  paperTheme: PaperThemeKey;
  fontSize: 16 | 18 | 20;
  sidebarCollapsed: boolean;
}

function loadWriterPrefs(): WriterPrefs {
  try {
    const raw = localStorage.getItem(WRITER_PREF_KEY);
    if (raw) {
      const parsed = JSON.parse(raw) as Partial<WriterPrefs>;
      return {
        paperTheme:
          parsed.paperTheme && parsed.paperTheme in PAPER_THEMES
            ? parsed.paperTheme
            : 'platform',
        fontSize:
          parsed.fontSize === 16 ||
          parsed.fontSize === 18 ||
          parsed.fontSize === 20
            ? parsed.fontSize
            : 18,
        sidebarCollapsed: Boolean(parsed.sidebarCollapsed),
      };
    }
  } catch {
    // 忽略本地存储异常
  }
  return { paperTheme: 'platform', fontSize: 18, sidebarCollapsed: false };
}

/**
 * 网文一键排版：清理段首尾全角/半角空白、过滤多余空行、转换英文直引号为中文弯引号、规范自然段间距
 */
export function formatNovelManuscript(
  rawTitle: string,
  rawBody: string,
): { title: string; body: string } {
  const title = rawTitle.replace(/\s+/g, ' ').trim();
  const lines = rawBody
    .replace(/\r\n/g, '\n')
    .split(/\n+/)
    .map((line) => line.replace(/^[\s\u3000]+|[\s\u3000]+$/g, ''))
    .filter(Boolean)
    .map((line) => {
      // 成对英文双引号转中文弯引号
      let formatted = line.replace(/"([^"]*)"/g, '“$1”');
      // 非英文单词内部缩写的成对英文单引号转中文弯引号
      formatted = formatted.replace(
        /(^|[^A-Za-z0-9])'([^'\n]+?)'(?=[^A-Za-z0-9]|$)/g,
        '$1‘$2’',
      );
      return formatted;
    });

  return {
    title,
    body: lines.join('\n\n'),
  };
}

function countParagraphs(content: string): number {
  if (!content.trim()) return 0;
  return content
    .replace(/\r\n/g, '\n')
    .split(/\n+/)
    .map((line) => line.trim())
    .filter(Boolean).length;
}

interface DraftState {
  isNew: boolean;
  chapterId: string;
  volumeId: string;
  chapterIndex: number;
  chapterName: string;
  isPaid: boolean;
  price: number;
  freeViewRate: number;
  content: string;
}

export interface ChapterWriterStudioProps {
  book: BookItem;
  volumes: VolumeItem[];
  chapters: ChapterItem[];
  activeChapterId: string;
  canEdit: boolean;
  canDelete?: boolean;
  onSelectChapter: (chapterId: string) => void;
  onOpenVolumeModal: (volume?: VolumeItem) => void;
  onDeleteVolume: (volumeId: string) => Promise<void>;
  onDeleteChapter: (chapterId: string) => Promise<void>;
  onPreviewReader: (chapterId?: string) => void;
  onSaved: (savedChapterId: string) => Promise<void>;
}

export const ChapterWriterStudio: React.FC<ChapterWriterStudioProps> = ({
  book,
  volumes,
  chapters,
  activeChapterId,
  canEdit,
  canDelete = false,
  onSelectChapter,
  onOpenVolumeModal,
  onDeleteVolume,
  onDeleteChapter,
  onPreviewReader,
  onSaved,
}) => {
  const { message, modal } = App.useApp();
  const [prefs, setPrefs] = useState<WriterPrefs>(() => loadWriterPrefs());
  const [chapterSearch, setChapterSearch] = useState('');
  const [saving, setSaving] = useState(false);
  const [reorderingId, setReorderingId] = useState('');

  const [findOpen, setFindOpen] = useState(false);
  const [findText, setFindText] = useState('');
  const [replaceText, setReplaceText] = useState('');

  useEffect(() => {
    try {
      localStorage.setItem(WRITER_PREF_KEY, JSON.stringify(prefs));
    } catch {
      // 忽略本地存储异常
    }
  }, [prefs]);

  const sortedChapters = useMemo(
    () => [...chapters].sort((a, b) => a.chapterIndex - b.chapterIndex),
    [chapters],
  );

  const nextChapterIndex = useMemo(
    () =>
      sortedChapters.length > 0
        ? Math.max(...sortedChapters.map((c) => c.chapterIndex)) + 1
        : 0,
    [sortedChapters],
  );

  const activeChapter = useMemo(() => {
    if (sortedChapters.length === 0) return undefined;
    return (
      sortedChapters.find((c) => c.chapterId === activeChapterId) ||
      sortedChapters[0]
    );
  }, [sortedChapters, activeChapterId]);

  const makeDraftFromChapter = useCallback(
    (ch: ChapterItem): DraftState => ({
      isNew: false,
      chapterId: ch.chapterId,
      volumeId: ch.volumeId || volumes[0]?.volumeId || '-1',
      chapterIndex: ch.chapterIndex,
      chapterName: ch.chapterName,
      isPaid: Boolean(ch.isPaid),
      price: ch.price ?? 10,
      freeViewRate: ch.freeViewRate ?? 0,
      content: ch.content || '',
    }),
    [volumes],
  );

  const makeNewChapterDraft = useCallback(
    (volId?: string): DraftState => ({
      isNew: true,
      chapterId: `CH_${book.bookId}_${Date.now()}`,
      volumeId: volId || volumes[0]?.volumeId || '-1',
      chapterIndex: nextChapterIndex,
      chapterName: `第${sortedChapters.length + 1}章 `,
      isPaid: false,
      price: 10,
      freeViewRate: 0,
      content: '',
    }),
    [book.bookId, nextChapterIndex, sortedChapters.length, volumes],
  );

  const [draft, setDraft] = useState<DraftState>(() =>
    activeChapter ? makeDraftFromChapter(activeChapter) : makeNewChapterDraft(),
  );
  const lastSyncedKeyRef = useRef<string>(
    `${book.bookId}|${activeChapter?.chapterId || ''}`,
  );

  // 仅当切换书籍或外部主动传入新的章节 ID 时，同步编辑器状态
  useEffect(() => {
    const syncKey = `${book.bookId}|${activeChapter?.chapterId || ''}`;
    if (lastSyncedKeyRef.current === syncKey) {
      return;
    }
    lastSyncedKeyRef.current = syncKey;
    if (activeChapter) {
      setDraft(makeDraftFromChapter(activeChapter));
    } else {
      setDraft(makeNewChapterDraft());
    }
  }, [activeChapter, book.bookId, makeDraftFromChapter, makeNewChapterDraft]);

  const isDirty = useMemo(() => {
    if (draft.isNew) {
      return Boolean(draft.content.trim());
    }
    if (!activeChapter) return false;
    return (
      draft.chapterName !== activeChapter.chapterName ||
      draft.volumeId !== (activeChapter.volumeId || '-1') ||
      draft.content !== (activeChapter.content || '') ||
      Boolean(draft.isPaid) !== Boolean(activeChapter.isPaid) ||
      (draft.isPaid &&
        book.isPaid &&
        book.priceType === 1 &&
        Number(draft.price) !== Number(activeChapter.price ?? 10)) ||
      (draft.isPaid &&
        Number(draft.freeViewRate) !== Number(activeChapter.freeViewRate ?? 0))
    );
  }, [activeChapter, book.isPaid, book.priceType, draft]);

  const confirmLeaveIfDirty = useCallback(
    (proceed: () => void) => {
      if (!isDirty || !canEdit) {
        proceed();
        return;
      }
      modal.confirm({
        title: '当前章节有未保存内容',
        content: '切换后未保存的修改将会丢失，建议先保存章节再继续。',
        okText: '放弃修改并切换',
        cancelText: '留在本章继续写',
        okButtonProps: { danger: true },
        onOk: () => proceed(),
      });
    },
    [canEdit, isDirty, modal],
  );

  const handleSave = useCallback(async () => {
    if (!canEdit) return;
    const cleanTitle = draft.chapterName.trim();
    const normalizedBody = normalizeChapterContent(draft.content);
    if (!cleanTitle) {
      message.warning('请先填写章节标题');
      return;
    }
    if (!normalizedBody) {
      message.warning('请先输入章节正文内容');
      return;
    }
    if (
      draft.isPaid &&
      book.isPaid &&
      book.priceType === 1 &&
      (!draft.price || draft.price < 1)
    ) {
      message.warning('按章付费且本章开启收费时，请填写有效单章价格');
      return;
    }

    setSaving(true);
    try {
      const payload: ChapterItem = {
        bookId: book.bookId,
        chapterId: draft.chapterId,
        volumeId: draft.volumeId || '-1',
        chapterName: cleanTitle,
        chapterIndex: draft.isNew ? nextChapterIndex : draft.chapterIndex,
        wordCount: countChapterWords(normalizedBody),
        updateTime: Date.now(),
        isPaid: Boolean(book.isPaid && draft.isPaid),
        price:
          book.isPaid && draft.isPaid && book.priceType === 1
            ? Number(draft.price)
            : undefined,
        freeViewRate:
          book.isPaid && draft.isPaid
            ? Number(draft.freeViewRate ?? 0)
            : undefined,
        content: normalizedBody,
      };
      await novelApi.saveChapter(book.bookId, payload);
      setDraft((prev) => ({
        ...prev,
        isNew: false,
        chapterName: cleanTitle,
        content: normalizedBody,
        chapterIndex: payload.chapterIndex,
      }));
      message.success('章节已保存，书库与标准 TXT 已同步更新');
      await onSaved(payload.chapterId);
    } finally {
      setSaving(false);
    }
  }, [book, canEdit, draft, message, nextChapterIndex, onSaved]);

  // ⌘S / Ctrl+S 快捷键保存
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 's') {
        e.preventDefault();
        void handleSave();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [handleSave]);

  const handleAutoFormat = () => {
    const formatted = formatNovelManuscript(draft.chapterName, draft.content);
    setDraft((prev) => ({
      ...prev,
      chapterName: formatted.title,
      content: formatted.body,
    }));
    message.success('已完成一键排版：段间空行与中文标点已规范');
  };

  const findMatchCount = useMemo(() => {
    if (!findText) return 0;
    const parts = draft.content.split(findText);
    return Math.max(0, parts.length - 1);
  }, [draft.content, findText]);

  const handleReplaceOne = () => {
    if (!findText || findMatchCount === 0) return;
    const idx = draft.content.indexOf(findText);
    if (idx < 0) return;
    const next =
      draft.content.slice(0, idx) +
      replaceText +
      draft.content.slice(idx + findText.length);
    setDraft((prev) => ({ ...prev, content: next }));
    message.success('已替换 1 处内容');
  };

  const handleReplaceAll = () => {
    if (!findText || findMatchCount === 0) return;
    const count = findMatchCount;
    const next = draft.content.split(findText).join(replaceText);
    setDraft((prev) => ({ ...prev, content: next }));
    message.success(`已全部替换 ${count} 处内容`);
  };

  const handleMoveChapterOrder = async (
    chapter: ChapterItem,
    direction: 'up' | 'down',
  ) => {
    const idx = sortedChapters.findIndex(
      (c) => c.chapterId === chapter.chapterId,
    );
    const swapIdx = direction === 'up' ? idx - 1 : idx + 1;
    if (idx < 0 || swapIdx < 0 || swapIdx >= sortedChapters.length) return;
    const neighbor = sortedChapters[swapIdx];

    setReorderingId(chapter.chapterId);
    try {
      // 串行更新章节序号，避免并发写回同一本标准 TXT 文件产生覆盖竞争
      await novelApi.saveChapter(book.bookId, {
        ...chapter,
        chapterIndex: neighbor.chapterIndex,
      });
      await novelApi.saveChapter(book.bookId, {
        ...neighbor,
        chapterIndex: chapter.chapterIndex,
      });
      message.success('章节顺序已调整');
      await onSaved(chapter.chapterId);
    } finally {
      setReorderingId('');
    }
  };

  const liveWordCount = useMemo(
    () => countChapterWords(draft.content),
    [draft.content],
  );
  const liveParagraphCount = useMemo(
    () => countParagraphs(draft.content),
    [draft.content],
  );
  const estReadMinutes = Math.max(1, Math.ceil(liveWordCount / 450));

  const currentChapterPos = useMemo(() => {
    if (draft.isNew) return sortedChapters.length + 1;
    const idx = sortedChapters.findIndex(
      (c) => c.chapterId === draft.chapterId,
    );
    return idx >= 0 ? idx + 1 : 1;
  }, [draft.chapterId, draft.isNew, sortedChapters]);

  const currentSortedIndex = useMemo(
    () => sortedChapters.findIndex((c) => c.chapterId === draft.chapterId),
    [draft.chapterId, sortedChapters],
  );

  const groupedVolumes = useMemo(() => {
    const q = chapterSearch.trim().toLowerCase();
    const fallbackVolId = volumes[0]?.volumeId || '-1';
    const knownVolIds = new Set(volumes.map((v) => v.volumeId));

    return volumes.map((vol) => {
      const list = sortedChapters.filter((ch) => {
        const mappedVol = knownVolIds.has(ch.volumeId)
          ? ch.volumeId
          : fallbackVolId;
        if (mappedVol !== vol.volumeId) return false;
        if (q && !ch.chapterName.toLowerCase().includes(q)) return false;
        return true;
      });
      return { volume: vol, items: list };
    });
  }, [chapterSearch, sortedChapters, volumes]);

  const paper = PAPER_THEMES[prefs.paperTheme];

  return (
    <div
      style={{
        display: 'flex',
        minHeight: 'calc(100vh - 200px)',
        borderRadius: 12,
        overflow: 'hidden',
        border: '1px solid var(--ant-color-border-secondary)',
        background: 'var(--ant-color-bg-container)',
      }}
    >
      {/* 左侧可折叠分卷与章节树 */}
      {!prefs.sidebarCollapsed && (
        <div
          style={{
            width: 276,
            flexShrink: 0,
            borderRight: '1px solid var(--ant-color-border-secondary)',
            background: 'var(--ant-color-bg-container)',
            display: 'flex',
            flexDirection: 'column',
            maxHeight: 'calc(100vh - 180px)',
          }}
        >
          <div
            style={{
              padding: '12px 12px 10px',
              borderBottom: '1px solid var(--ant-color-border-secondary)',
            }}
          >
            <Flex gap={8} style={{ marginBottom: 10 }}>
              {canEdit && (
                <Button
                  type="primary"
                  size="small"
                  icon={<PlusOutlined />}
                  style={{ flex: 1 }}
                  onClick={() =>
                    confirmLeaveIfDirty(() => {
                      setDraft(makeNewChapterDraft(draft.volumeId));
                    })
                  }
                >
                  新建章节
                </Button>
              )}
              {canEdit && (
                <Tooltip title="新建分卷">
                  <Button
                    size="small"
                    icon={<FolderAddOutlined />}
                    onClick={() => onOpenVolumeModal(undefined)}
                  >
                    新建卷
                  </Button>
                </Tooltip>
              )}
            </Flex>
            <Input
              allowClear
              size="small"
              prefix={<SearchOutlined />}
              placeholder="搜索章节名称"
              value={chapterSearch}
              onChange={(e) => setChapterSearch(e.target.value)}
            />
          </div>

          <div style={{ flex: 1, overflowY: 'auto', padding: '8px 8px 16px' }}>
            {draft.isNew && (
              <div
                style={{
                  padding: '9px 10px',
                  borderRadius: 8,
                  marginBottom: 8,
                  background: 'var(--ant-color-primary-bg)',
                  border: '1px solid var(--ant-color-primary-border)',
                }}
              >
                <Flex justify="space-between" align="center" gap={6}>
                  <Text
                    strong
                    ellipsis
                    style={{ color: 'var(--ant-blue-7)', fontSize: 13 }}
                  >
                    ● {draft.chapterName.trim() || '新建章节草稿'}
                  </Text>
                  <Tag color="blue" style={{ margin: 0, fontSize: 11 }}>
                    草稿
                  </Tag>
                </Flex>
                <Text type="secondary" style={{ fontSize: 11.5 }}>
                  未保存 · {liveWordCount.toLocaleString()} 字
                </Text>
              </div>
            )}

            {groupedVolumes.every((g) => g.items.length === 0) &&
            !draft.isNew ? (
              <Empty
                image={Empty.PRESENTED_IMAGE_SIMPLE}
                description={chapterSearch ? '未找到匹配章节' : '暂无章节'}
                style={{ marginTop: 32 }}
              />
            ) : (
              <Flex vertical gap={10}>
                {groupedVolumes.map(({ volume, items }) => (
                  <div key={volume.volumeId}>
                    <Flex
                      justify="space-between"
                      align="center"
                      style={{
                        padding: '4px 8px',
                        marginBottom: 4,
                        borderRadius: 6,
                        background: 'var(--ant-color-fill-tertiary)',
                      }}
                    >
                      <Text
                        strong
                        style={{
                          fontSize: 12.5,
                          color: 'var(--ant-color-text-secondary)',
                        }}
                      >
                        {volume.volumeName}（{items.length}）
                      </Text>
                      {canEdit && (
                        <Space size={4}>
                          <Tooltip title="重命名分卷">
                            <EditOutlined
                              style={{
                                fontSize: 12,
                                color: 'var(--ant-color-text-secondary)',
                                cursor: 'pointer',
                              }}
                              onClick={() => onOpenVolumeModal(volume)}
                            />
                          </Tooltip>
                          {canDelete && volume.volumeId !== '-1' && (
                            <Popconfirm
                              title="删除该分卷？"
                              description="卷内章节会自动移入正文默认卷"
                              onConfirm={() =>
                                void onDeleteVolume(volume.volumeId)
                              }
                            >
                              <DeleteOutlined
                                style={{
                                  fontSize: 12,
                                  color: 'var(--ant-red-7)',
                                  cursor: 'pointer',
                                }}
                              />
                            </Popconfirm>
                          )}
                        </Space>
                      )}
                    </Flex>

                    <Flex vertical gap={3}>
                      {items.map((ch) => {
                        const isSelected =
                          !draft.isNew && ch.chapterId === draft.chapterId;
                        const sortedPos = sortedChapters.findIndex(
                          (item) => item.chapterId === ch.chapterId,
                        );
                        return (
                          <div
                            key={ch.chapterId}
                            onClick={() =>
                              confirmLeaveIfDirty(() => {
                                setDraft(makeDraftFromChapter(ch));
                                onSelectChapter(ch.chapterId);
                              })
                            }
                            style={{
                              padding: '8px 10px',
                              borderRadius: 8,
                              cursor: 'pointer',
                              background: isSelected
                                ? 'var(--ant-color-primary-bg)'
                                : 'transparent',
                              border: isSelected
                                ? '1px solid var(--ant-color-primary-border)'
                                : '1px solid transparent',
                              transition: 'background 0.15s ease',
                            }}
                          >
                            <Flex
                              justify="space-between"
                              align="center"
                              gap={6}
                            >
                              <Text
                                strong={isSelected}
                                ellipsis
                                style={{
                                  fontSize: 13,
                                  color: isSelected
                                    ? 'var(--ant-blue-7)'
                                    : 'var(--ant-color-text)',
                                  flex: 1,
                                  minWidth: 0,
                                }}
                                title={ch.chapterName}
                              >
                                {isSelected && isDirty ? '● ' : ''}
                                {ch.chapterName}
                              </Text>
                              {book.isPaid && ch.isPaid && (
                                <Tag
                                  color="orange"
                                  style={{
                                    margin: 0,
                                    fontSize: 10.5,
                                    lineHeight: '16px',
                                    padding: '0 4px',
                                  }}
                                >
                                  VIP
                                </Tag>
                              )}
                            </Flex>

                            <Flex
                              justify="space-between"
                              align="center"
                              style={{ marginTop: 3 }}
                            >
                              <Text type="secondary" style={{ fontSize: 11.5 }}>
                                第 {sortedPos + 1} 章 ·{' '}
                                {ch.wordCount.toLocaleString()} 字
                              </Text>

                              {canEdit && (
                                <Space
                                  size={4}
                                  onClick={(e) => e.stopPropagation()}
                                >
                                  <Tooltip title="上移一章">
                                    <Button
                                      type="text"
                                      size="small"
                                      icon={<ArrowUpOutlined />}
                                      disabled={
                                        sortedPos <= 0 || Boolean(reorderingId)
                                      }
                                      loading={reorderingId === ch.chapterId}
                                      onClick={() =>
                                        void handleMoveChapterOrder(ch, 'up')
                                      }
                                      style={{
                                        width: 20,
                                        height: 20,
                                        padding: 0,
                                        fontSize: 11,
                                      }}
                                    />
                                  </Tooltip>
                                  <Tooltip title="下移一章">
                                    <Button
                                      type="text"
                                      size="small"
                                      icon={<ArrowDownOutlined />}
                                      disabled={
                                        sortedPos >=
                                          sortedChapters.length - 1 ||
                                        Boolean(reorderingId)
                                      }
                                      onClick={() =>
                                        void handleMoveChapterOrder(ch, 'down')
                                      }
                                      style={{
                                        width: 20,
                                        height: 20,
                                        padding: 0,
                                        fontSize: 11,
                                      }}
                                    />
                                  </Tooltip>
                                  {canDelete && (
                                    <Popconfirm
                                      title="确认删除该章节？"
                                      description="删除后将同步刷新本地 TXT 书稿。"
                                      onConfirm={() =>
                                        void onDeleteChapter(ch.chapterId)
                                      }
                                    >
                                      <Button
                                        type="text"
                                        size="small"
                                        danger
                                        icon={<DeleteOutlined />}
                                        style={{
                                          width: 20,
                                          height: 20,
                                          padding: 0,
                                          fontSize: 11,
                                        }}
                                      />
                                    </Popconfirm>
                                  )}
                                </Space>
                              )}
                            </Flex>
                          </div>
                        );
                      })}
                    </Flex>
                  </div>
                ))}
              </Flex>
            )}
          </div>
        </div>
      )}

      {/* 右侧作家稿纸编审工作区 */}
      <div
        style={{
          flex: 1,
          minWidth: 0,
          display: 'flex',
          flexDirection: 'column',
          background: paper.canvasBg,
          transition: 'background 0.2s ease',
        }}
      >
        {/* 编辑器顶部工具栏 */}
        <div
          style={{
            padding: '10px 18px',
            background: 'var(--ant-color-bg-container)',
            borderBottom: '1px solid var(--ant-color-border-secondary)',
          }}
        >
          <Flex justify="space-between" align="center" wrap="wrap" gap={10}>
            <Space wrap size={10}>
              <Tooltip
                title={
                  prefs.sidebarCollapsed
                    ? '展开章节目录'
                    : '收起目录进入专注码字'
                }
              >
                <Button
                  size="small"
                  icon={
                    prefs.sidebarCollapsed ? (
                      <MenuUnfoldOutlined />
                    ) : (
                      <MenuFoldOutlined />
                    )
                  }
                  onClick={() =>
                    setPrefs((p) => ({
                      ...p,
                      sidebarCollapsed: !p.sidebarCollapsed,
                    }))
                  }
                >
                  {prefs.sidebarCollapsed ? '展开目录' : '专注模式'}
                </Button>
              </Tooltip>

              <Space size={6}>
                <Text type="secondary" style={{ fontSize: 12.5 }}>
                  分卷：
                </Text>
                <Select
                  size="small"
                  style={{ width: 132 }}
                  disabled={!canEdit}
                  value={draft.volumeId}
                  onChange={(val) =>
                    setDraft((prev) => ({ ...prev, volumeId: val }))
                  }
                  options={volumes.map((v) => ({
                    label: v.volumeName,
                    value: v.volumeId,
                  }))}
                />
              </Space>

              {book.isPaid && (
                <Space size={8} wrap>
                  <Space size={4}>
                    <Text type="secondary" style={{ fontSize: 12.5 }}>
                      VIP 付费章：
                    </Text>
                    <Switch
                      size="small"
                      disabled={!canEdit}
                      checked={draft.isPaid}
                      checkedChildren="收费"
                      unCheckedChildren="免费"
                      onChange={(checked) =>
                        setDraft((prev) => ({ ...prev, isPaid: checked }))
                      }
                    />
                  </Space>
                  {draft.isPaid && book.priceType === 1 && (
                    <Space.Compact size="small">
                      <Space.Addon>单价</Space.Addon>
                      <InputNumber
                        min={1}
                        precision={0}
                        disabled={!canEdit}
                        value={draft.price}
                        onChange={(v) =>
                          setDraft((prev) => ({
                            ...prev,
                            price: Number(v || 1),
                          }))
                        }
                        style={{ width: 64 }}
                      />
                      <Space.Addon>分</Space.Addon>
                    </Space.Compact>
                  )}
                  {draft.isPaid && (
                    <Space.Compact size="small">
                      <Space.Addon>试读</Space.Addon>
                      <InputNumber
                        min={0}
                        max={100}
                        precision={0}
                        disabled={!canEdit}
                        value={draft.freeViewRate}
                        onChange={(v) =>
                          setDraft((prev) => ({
                            ...prev,
                            freeViewRate: Number(v ?? 0),
                          }))
                        }
                        style={{ width: 58 }}
                      />
                      <Space.Addon>%</Space.Addon>
                    </Space.Compact>
                  )}
                </Space>
              )}

              {isDirty ? (
                <Tag color="gold" style={{ margin: 0 }}>
                  ● 未保存修改
                </Tag>
              ) : (
                <Tag
                  color="success"
                  icon={<CheckCircleFilled />}
                  style={{ margin: 0 }}
                >
                  已保存
                </Tag>
              )}
            </Space>

            <Space wrap size={8}>
              {canEdit && (
                <>
                  <Tooltip title="一键清除段首杂乱空格、空行，并将英文引号规范为中文弯引号">
                    <Button
                      size="small"
                      icon={<FormatPainterOutlined />}
                      onClick={handleAutoFormat}
                    >
                      一键排版
                    </Button>
                  </Tooltip>
                  <Button
                    size="small"
                    type={findOpen ? 'primary' : 'default'}
                    ghost={findOpen}
                    icon={<SearchOutlined />}
                    onClick={() => setFindOpen((prev) => !prev)}
                  >
                    查找替换
                  </Button>
                </>
              )}

              <Space size={5}>
                {(Object.keys(PAPER_THEMES) as PaperThemeKey[]).map((key) => {
                  const item = PAPER_THEMES[key];
                  const active = prefs.paperTheme === key;
                  return (
                    <Tooltip key={key} title={item.label}>
                      <button
                        type="button"
                        aria-label={item.label}
                        aria-pressed={active}
                        onClick={() =>
                          setPrefs((p) => ({ ...p, paperTheme: key }))
                        }
                        style={{
                          width: 20,
                          height: 20,
                          borderRadius: '50%',
                          background: item.swatch,
                          border: active
                            ? '2px solid var(--ant-blue-7)'
                            : '1px solid var(--ant-color-border)',
                          cursor: 'pointer',
                          padding: 0,
                        }}
                      />
                    </Tooltip>
                  );
                })}
              </Space>

              <Select
                size="small"
                style={{ width: 80 }}
                value={prefs.fontSize}
                onChange={(fontSize: 16 | 18 | 20) =>
                  setPrefs((p) => ({ ...p, fontSize }))
                }
                options={[
                  { label: '16px', value: 16 },
                  { label: '18px', value: 18 },
                  { label: '20px', value: 20 },
                ]}
              />

              {!draft.isNew && (
                <Button
                  size="small"
                  icon={<EyeOutlined />}
                  onClick={() => onPreviewReader(draft.chapterId)}
                >
                  阅读效果
                </Button>
              )}

              {canEdit && (
                <Button
                  size="small"
                  type="primary"
                  icon={<SaveOutlined />}
                  loading={saving}
                  onClick={() => void handleSave()}
                >
                  保存章节 (⌘S)
                </Button>
              )}
            </Space>
          </Flex>

          {/* 行内查找与替换工具条 */}
          {findOpen && canEdit && (
            <Flex
              wrap="wrap"
              align="center"
              gap={8}
              style={{
                marginTop: 10,
                paddingTop: 10,
                borderTop: '1px dashed var(--ant-color-border-secondary)',
              }}
            >
              <Input
                size="small"
                allowClear
                placeholder="查找文本..."
                style={{ width: 180 }}
                value={findText}
                onChange={(e) => setFindText(e.target.value)}
              />
              <Input
                size="small"
                allowClear
                placeholder="替换为..."
                style={{ width: 180 }}
                value={replaceText}
                onChange={(e) => setReplaceText(e.target.value)}
              />
              <Text type="secondary" style={{ fontSize: 12 }}>
                匹配 {findMatchCount} 处
              </Text>
              <Button
                size="small"
                disabled={findMatchCount === 0}
                onClick={handleReplaceOne}
              >
                替换下一处
              </Button>
              <Button
                size="small"
                disabled={findMatchCount === 0}
                onClick={handleReplaceAll}
              >
                全部替换
              </Button>
            </Flex>
          )}
        </div>

        {/* 作家稿纸居中书写区 */}
        <div
          style={{
            flex: 1,
            overflowY: 'auto',
            padding: '24px clamp(16px, 3vw, 36px) 32px',
          }}
        >
          <NovelPaperSurface
            appearance={prefs.paperTheme === 'platform' ? 'platform' : 'light'}
            style={{
              maxWidth: 880,
              margin: '0 auto',
              background: paper.paperBg,
              borderRadius: 12,
              border: `1px solid ${paper.border}`,
              boxShadow: '0 6px 24px rgba(15, 23, 42, 0.05)',
              padding: '28px clamp(24px, 4vw, 48px) 36px',
              transition: 'background 0.2s ease',
            }}
          >
            {/* 无边框大字标题 */}
            <Input
              variant="borderless"
              readOnly={!canEdit}
              placeholder="请输入章节标题，例如：第1章 那道门再次打开时"
              value={draft.chapterName}
              onChange={(e) =>
                setDraft((prev) => ({ ...prev, chapterName: e.target.value }))
              }
              style={{
                fontSize: 24,
                fontWeight: 700,
                padding: '4px 0 10px',
                color: paper.text,
              }}
            />

            <Flex
              justify="space-between"
              align="center"
              wrap="wrap"
              gap={8}
              style={{
                paddingBottom: 14,
                marginBottom: 18,
                borderBottom: `1px dashed ${paper.border}`,
                fontSize: 12.5,
                color: paper.subText,
              }}
            >
              <Space size={14} wrap>
                <span>
                  第 {currentChapterPos} 章{draft.isNew ? '（新章草稿）' : ''}
                </span>
                <span>净字数 {liveWordCount.toLocaleString()} 字</span>
                <span>自然段 {liveParagraphCount} 段</span>
                <span>预计阅读 {estReadMinutes} 分钟</span>
              </Space>
              {canEdit && (
                <span>提示：支持回车换行，保存后自动生成标准书城段落排版</span>
              )}
            </Flex>

            <Input.TextArea
              variant="borderless"
              readOnly={!canEdit}
              placeholder="在此审校或修改章节正文……支持粘贴文本后点击上方「一键排版」"
              value={draft.content}
              onChange={(e) =>
                setDraft((prev) => ({ ...prev, content: e.target.value }))
              }
              autoSize={{ minRows: 18, maxRows: 120 }}
              style={{
                fontSize: prefs.fontSize,
                lineHeight: 1.95,
                padding: 0,
                color: paper.text,
                fontFamily:
                  '"PingFang SC", "Songti SC", "Microsoft YaHei", sans-serif',
                letterSpacing: '0.015em',
                resize: 'none',
              }}
            />

            {/* 底部快捷切章与续写栏 */}
            <Flex
              justify="space-between"
              align="center"
              wrap="wrap"
              gap={12}
              style={{
                marginTop: 28,
                paddingTop: 18,
                borderTop: `1px dashed ${paper.border}`,
              }}
            >
              <Space size={10}>
                <Button
                  icon={<LeftOutlined />}
                  disabled={currentSortedIndex <= 0}
                  onClick={() =>
                    confirmLeaveIfDirty(() => {
                      const prevCh = sortedChapters[currentSortedIndex - 1];
                      if (prevCh) {
                        setDraft(makeDraftFromChapter(prevCh));
                        onSelectChapter(prevCh.chapterId);
                      }
                    })
                  }
                >
                  上一章
                </Button>
                <Button
                  disabled={
                    draft.isNew ||
                    currentSortedIndex < 0 ||
                    currentSortedIndex >= sortedChapters.length - 1
                  }
                  onClick={() =>
                    confirmLeaveIfDirty(() => {
                      const nextCh = sortedChapters[currentSortedIndex + 1];
                      if (nextCh) {
                        setDraft(makeDraftFromChapter(nextCh));
                        onSelectChapter(nextCh.chapterId);
                      }
                    })
                  }
                >
                  下一章 <RightOutlined />
                </Button>
              </Space>

              {canEdit && (
                <Space size={10}>
                  <Button
                    icon={<PlusOutlined />}
                    onClick={() =>
                      confirmLeaveIfDirty(() => {
                        setDraft(makeNewChapterDraft(draft.volumeId));
                      })
                    }
                  >
                    新增章节
                  </Button>
                  <Button
                    type="primary"
                    icon={<SaveOutlined />}
                    loading={saving}
                    onClick={() => void handleSave()}
                  >
                    保存本章 (⌘S)
                  </Button>
                </Space>
              )}
            </Flex>
          </NovelPaperSurface>
        </div>
      </div>
    </div>
  );
};
