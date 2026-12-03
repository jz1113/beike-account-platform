import {
  BookOutlined,
  EditOutlined,
  LeftOutlined,
  MenuOutlined,
  MinusOutlined,
  PlusOutlined,
  RightOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { history, useAccess, useSearchParams } from '@umijs/max';
import {
  Button,
  Divider,
  Drawer,
  Empty,
  Flex,
  Select,
  Space,
  Spin,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { novelApi } from '@/services/manage/novels';
import type { BookItem, ChapterItem } from '@/services/manage/types';
import {
  NovelPaperSurface,
  platformPaper,
} from '../components/NovelPaperSurface';

const { Text, Title, Paragraph } = Typography;

type ReaderThemeKey = 'platform' | 'parchment' | 'white' | 'green' | 'night';
type ReaderFontKey = 'serif' | 'sans' | 'kai';

interface ThemeStyle {
  label: string;
  swatch: string;
  pageBg: string;
  sheetBg: string;
  headerBg: string;
  text: string;
  subText: string;
  border: string;
}

const READER_THEMES: Record<ReaderThemeKey, ThemeStyle> = {
  platform: {
    ...platformPaper,
    pageBg: 'var(--shell-page-bg)',
    sheetBg: 'var(--ant-color-bg-container)',
    headerBg: 'var(--ant-color-bg-elevated)',
  },
  parchment: {
    label: '起点羊皮',
    swatch: '#F6F1E7',
    pageBg: '#EDE5D5',
    sheetBg: '#FAF6ED',
    headerBg: '#F4EDE0',
    text: '#26221E',
    subText: '#756A5C',
    border: 'rgba(138, 118, 86, 0.22)',
  },
  white: {
    label: '番茄纯白',
    swatch: '#FFFFFF',
    pageBg: '#F4F5F7',
    sheetBg: '#FFFFFF',
    headerBg: '#FFFFFF',
    text: '#1F2329',
    subText: '#646A73',
    border: 'rgba(0, 0, 0, 0.08)',
  },
  green: {
    label: '护眼青绿',
    swatch: '#DCE8D0',
    pageBg: '#CFE0C2',
    sheetBg: '#E6F0DC',
    headerBg: '#DCEAD0',
    text: '#1E2D1E',
    subText: '#536A53',
    border: 'rgba(65, 108, 65, 0.2)',
  },
  night: {
    label: '暗夜阅读',
    swatch: '#1B1D22',
    pageBg: '#121316',
    sheetBg: '#1B1D22',
    headerBg: '#17191E',
    text: '#C9CDD4',
    subText: '#86909C',
    border: 'rgba(255, 255, 255, 0.1)',
  },
};

const FONT_FAMILY_MAP: Record<ReaderFontKey, { label: string; css: string }> = {
  serif: {
    label: '宋体',
    css: '"Songti SC", "Noto Serif SC", "SimSun", Georgia, serif',
  },
  sans: {
    label: '黑体',
    css: '"PingFang SC", "Microsoft YaHei", -apple-system, sans-serif',
  },
  kai: {
    label: '楷体',
    css: '"Kaiti SC", "STKaiti", "KaiTi", serif',
  },
};

const STATUS_LABEL_MAP: Record<number, string> = {
  1: '连载中',
  2: '暂停',
  3: '已完本',
};

const READER_PREF_KEY = 'beike_novel_reader_prefs_v1';

interface ReaderPrefs {
  theme: ReaderThemeKey;
  font: ReaderFontKey;
  fontSize: number;
  maxWidth: number;
}

function loadPrefs(): ReaderPrefs {
  try {
    const raw = localStorage.getItem(READER_PREF_KEY);
    if (raw) {
      const parsed = JSON.parse(raw) as Partial<ReaderPrefs>;
      return {
        theme:
          parsed.theme && parsed.theme in READER_THEMES
            ? parsed.theme
            : 'platform',
        font:
          parsed.font && parsed.font in FONT_FAMILY_MAP ? parsed.font : 'serif',
        fontSize:
          typeof parsed.fontSize === 'number'
            ? Math.min(26, Math.max(16, parsed.fontSize))
            : 19,
        maxWidth: typeof parsed.maxWidth === 'number' ? parsed.maxWidth : 840,
      };
    }
  } catch {
    // 忽略本地存储异常
  }
  return { theme: 'platform', font: 'serif', fontSize: 19, maxWidth: 840 };
}

function formatReaderWords(words: number): string {
  if (!words || words <= 0) return '0 字';
  if (words >= 10000) {
    return `${(words / 10000).toFixed(2)} 万字`;
  }
  return `${words.toLocaleString()} 字`;
}

const CoverBox: React.FC<{
  book: BookItem;
  width?: number;
  height?: number;
}> = ({ book, width = 108, height = 144 }) => {
  const [imgFailed, setImgFailed] = useState(false);
  useEffect(() => {
    setImgFailed(false);
  }, [book.bookId, book.coverImageUrl]);

  if (book.coverImageUrl && !imgFailed) {
    return (
      <img
        src={book.coverImageUrl}
        alt={book.bookName}
        referrerPolicy="no-referrer"
        onError={() => setImgFailed(true)}
        style={{
          width,
          height,
          objectFit: 'cover',
          borderRadius: 8,
          boxShadow: '0 6px 16px rgba(0,0,0,0.16)',
          flexShrink: 0,
        }}
      />
    );
  }
  return (
    <div
      style={{
        width,
        height,
        borderRadius: 8,
        padding: 10,
        flexShrink: 0,
        display: 'flex',
        flexDirection: 'column',
        justifyContent: 'space-between',
        background:
          book.cate1Name === '女频'
            ? 'linear-gradient(145deg, #be185d 0%, #7c3aed 100%)'
            : 'linear-gradient(145deg, #1d4ed8 0%, #0f172a 100%)',
        color: '#fff',
        boxShadow: '0 6px 16px rgba(0,0,0,0.16)',
      }}
    >
      <span style={{ fontSize: 11, opacity: 0.85 }}>
        {book.cate2Name || book.cate1Name}
      </span>
      <span style={{ fontSize: 14, fontWeight: 700, lineHeight: 1.35 }}>
        {book.bookName}
      </span>
      <span style={{ fontSize: 11, opacity: 0.8 }}>{book.authorName}</span>
    </div>
  );
};

const NovelReaderPage: React.FC = () => {
  const access = useAccess();
  const [searchParams, setSearchParams] = useSearchParams();
  const [prefs, setPrefs] = useState<ReaderPrefs>(() => loadPrefs());
  const [tocOpen, setTocOpen] = useState(false);

  useEffect(() => {
    try {
      localStorage.setItem(READER_PREF_KEY, JSON.stringify(prefs));
    } catch {
      // 忽略本地存储异常
    }
  }, [prefs]);

  const { data: books = [], isLoading: booksLoading } = useQuery({
    queryKey: ['novel-books'],
    queryFn: () => novelApi.listBooks(),
  });

  const currentBookId = searchParams.get('bookId') || books[0]?.bookId || '';
  const currentBook = useMemo(
    () => books.find((b) => b.bookId === currentBookId) || books[0],
    [books, currentBookId],
  );

  const { data: rawChapters = [], isLoading: chaptersLoading } = useQuery({
    queryKey: ['novel-chapters', currentBook?.bookId],
    queryFn: () => novelApi.listChapters(currentBook?.bookId || ''),
    enabled: Boolean(currentBook?.bookId),
  });

  const chapters = useMemo(
    () => [...rawChapters].sort((a, b) => a.chapterIndex - b.chapterIndex),
    [rawChapters],
  );

  const urlChapterId = searchParams.get('chapterId') || '';
  const currentChapterIndex = useMemo(() => {
    if (chapters.length === 0) return -1;
    if (urlChapterId) {
      const idx = chapters.findIndex((c) => c.chapterId === urlChapterId);
      if (idx >= 0) return idx;
    }
    return 0;
  }, [chapters, urlChapterId]);

  const currentChapter: ChapterItem | undefined =
    currentChapterIndex >= 0 ? chapters[currentChapterIndex] : undefined;

  const goToChapter = useCallback(
    (ch: ChapterItem) => {
      if (!currentBook) return;
      setSearchParams({ bookId: currentBook.bookId, chapterId: ch.chapterId });
      window.scrollTo({ top: 0, behavior: 'smooth' });
    },
    [currentBook, setSearchParams],
  );

  const handlePrevChapter = useCallback(() => {
    if (currentChapterIndex > 0) {
      goToChapter(chapters[currentChapterIndex - 1]);
    }
  }, [chapters, currentChapterIndex, goToChapter]);

  const handleNextChapter = useCallback(() => {
    if (currentChapterIndex >= 0 && currentChapterIndex < chapters.length - 1) {
      goToChapter(chapters[currentChapterIndex + 1]);
    }
  }, [chapters, currentChapterIndex, goToChapter]);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return;
      if (e.key === 'ArrowLeft') {
        handlePrevChapter();
      } else if (e.key === 'ArrowRight') {
        handleNextChapter();
      } else if (e.key.toLowerCase() === 'm') {
        setTocOpen((prev) => !prev);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [handlePrevChapter, handleNextChapter]);

  const theme = READER_THEMES[prefs.theme];
  const fontCss = FONT_FAMILY_MAP[prefs.font].css;

  const paragraphs = useMemo(() => {
    if (!currentChapter?.content) return [];
    const seen = new Map<string, number>();
    return currentChapter.content
      .replace(/\r\n/g, '\n')
      .split(/\n+/)
      .map((p) => p.trim())
      .filter(Boolean)
      .map((text) => {
        const prefix = text.slice(0, 24);
        const count = (seen.get(prefix) || 0) + 1;
        seen.set(prefix, count);
        return {
          id: `${currentChapter.chapterId}-${prefix}-${count}`,
          text,
        };
      });
  }, [currentChapter?.chapterId, currentChapter?.content]);

  if (booksLoading) {
    return (
      <Flex justify="center" align="center" style={{ minHeight: 420 }}>
        <Spin size="large" />
      </Flex>
    );
  }

  if (!currentBook) {
    return (
      <div style={{ padding: 32 }}>
        <Empty description="暂无可阅读书目，请先在「书籍管理」中录入或导入书籍">
          <Button type="primary" onClick={() => history.push('/novel/books')}>
            前往书籍管理
          </Button>
        </Empty>
      </div>
    );
  }

  const paidBadgeText = !currentBook.isPaid
    ? ''
    : currentBook.priceType === 2
      ? `整本 ¥${((currentBook.price || 0) / 100).toFixed(2)}`
      : '按章付费';

  return (
    <NovelPaperSurface
      appearance={
        prefs.theme === 'platform'
          ? 'platform'
          : prefs.theme === 'night'
            ? 'dark'
            : 'light'
      }
      style={{
        minHeight: 'calc(100vh - 56px)',
        background: theme.pageBg,
        color: theme.text,
        transition: 'background 0.25s ease, color 0.25s ease',
        paddingBottom: 56,
      }}
    >
      {/* 极简单行阅读控制栏 */}
      <div
        style={{
          position: 'sticky',
          top: 0,
          zIndex: 20,
          background: theme.headerBg,
          borderBottom: `1px solid ${theme.border}`,
          backdropFilter: 'blur(8px)',
        }}
      >
        <div
          style={{
            maxWidth: 1180,
            margin: '0 auto',
            padding: '10px 20px',
            display: 'flex',
            flexWrap: 'wrap',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 12,
          }}
        >
          <Space size={10} wrap>
            <Select
              size="small"
              showSearch={{ optionFilterProp: 'label' }}
              style={{ width: 240 }}
              value={currentBook.bookId}
              onChange={(val) => {
                setSearchParams({ bookId: val });
                window.scrollTo({ top: 0 });
              }}
              options={books.map((b) => ({
                label: b.bookName,
                value: b.bookId,
              }))}
            />
            <Button
              size="small"
              icon={<MenuOutlined />}
              onClick={() => setTocOpen(true)}
            >
              目录 ({chapters.length}章)
            </Button>
          </Space>

          <Space wrap size={10}>
            <Space size={6}>
              {(Object.keys(READER_THEMES) as ReaderThemeKey[]).map((key) => {
                const t = READER_THEMES[key];
                const active = prefs.theme === key;
                return (
                  <Tooltip key={key} title={t.label}>
                    <button
                      type="button"
                      aria-label={t.label}
                      aria-pressed={active}
                      onClick={() => setPrefs((p) => ({ ...p, theme: key }))}
                      style={{
                        width: 22,
                        height: 22,
                        borderRadius: '50%',
                        background: t.swatch,
                        border: active
                          ? '2px solid var(--ant-blue-8)'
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
              style={{ width: 78 }}
              value={prefs.font}
              onChange={(font: ReaderFontKey) =>
                setPrefs((p) => ({ ...p, font }))
              }
              options={(Object.keys(FONT_FAMILY_MAP) as ReaderFontKey[]).map(
                (k) => ({
                  label: FONT_FAMILY_MAP[k].label,
                  value: k,
                }),
              )}
            />

            <Space.Compact size="small">
              <Button
                icon={<MinusOutlined />}
                disabled={prefs.fontSize <= 16}
                onClick={() =>
                  setPrefs((p) => ({
                    ...p,
                    fontSize: Math.max(16, p.fontSize - 1),
                  }))
                }
              />
              <Button disabled style={{ minWidth: 50, color: theme.text }}>
                {prefs.fontSize}px
              </Button>
              <Button
                icon={<PlusOutlined />}
                disabled={prefs.fontSize >= 26}
                onClick={() =>
                  setPrefs((p) => ({
                    ...p,
                    fontSize: Math.min(26, p.fontSize + 1),
                  }))
                }
              />
            </Space.Compact>

            <Select
              size="small"
              style={{ width: 92 }}
              value={prefs.maxWidth}
              onChange={(maxWidth: number) =>
                setPrefs((p) => ({ ...p, maxWidth }))
              }
              options={[
                { label: '窄版 720', value: 720 },
                { label: '标准 840', value: 840 },
                { label: '宽版 980', value: 980 },
              ]}
            />

            {access.canEditChapter && (
              <Button
                size="small"
                icon={<EditOutlined />}
                onClick={() =>
                  history.push(
                    `/novel/chapters?bookId=${encodeURIComponent(currentBook.bookId)}${currentChapter ? `&chapterId=${encodeURIComponent(currentChapter.chapterId)}` : ''}`,
                  )
                }
              >
                修改本章
              </Button>
            )}
          </Space>
        </div>
      </div>

      {/* 主体阅读纸张 */}
      <div
        style={{
          maxWidth: prefs.maxWidth,
          margin: '24px auto 0',
          padding: '0 16px',
        }}
      >
        <div
          style={{
            background: theme.sheetBg,
            borderRadius: 12,
            border: `1px solid ${theme.border}`,
            boxShadow:
              prefs.theme === 'night'
                ? '0 10px 30px rgba(0,0,0,0.45)'
                : '0 8px 28px rgba(45, 36, 20, 0.08)',
            padding: '36px clamp(20px, 5vw, 56px) 44px',
          }}
        >
          {/* 第一章顶部纯净扉页头卡 */}
          {currentChapterIndex <= 0 && (
            <div
              style={{
                paddingBottom: 24,
                marginBottom: 28,
                borderBottom: `1px dashed ${theme.border}`,
              }}
            >
              <Flex gap={22} align="start" wrap="wrap">
                <CoverBox book={currentBook} width={108} height={144} />
                <div style={{ flex: 1, minWidth: 260 }}>
                  <Flex align="center" gap={8} wrap="wrap">
                    <Title level={3} style={{ margin: 0, color: theme.text }}>
                      {currentBook.bookName}
                    </Title>
                    <Tag color="blue">{currentBook.cate1Name}</Tag>
                    <Tag color="cyan">{currentBook.cate2Name}</Tag>
                    {currentBook.cate3Name && (
                      <Tag>{currentBook.cate3Name}</Tag>
                    )}
                    <Tag
                      color={
                        currentBook.bookStatus === 3 ? 'green' : 'processing'
                      }
                    >
                      {STATUS_LABEL_MAP[currentBook.bookStatus] || '连载中'}
                    </Tag>
                  </Flex>

                  <Space
                    wrap
                    size={16}
                    style={{
                      marginTop: 10,
                      fontSize: 13,
                      color: theme.subText,
                    }}
                  >
                    <span>作者：{currentBook.authorName}</span>
                    <span>共 {chapters.length} 章</span>
                    <span>{formatReaderWords(currentBook.wordCount)}</span>
                    {paidBadgeText && (
                      <Tag color="orange" style={{ margin: 0 }}>
                        {paidBadgeText}
                      </Tag>
                    )}
                  </Space>

                  {(currentBook.introduction || currentBook.recommendTitle) && (
                    <Paragraph
                      style={{
                        marginTop: 14,
                        marginBottom: 0,
                        color: theme.subText,
                        fontSize: 13.5,
                        lineHeight: 1.8,
                      }}
                    >
                      <strong style={{ color: theme.text }}>作品简介：</strong>
                      {currentBook.introduction || currentBook.recommendTitle}
                    </Paragraph>
                  )}
                </div>
              </Flex>
            </div>
          )}

          {/* 章节正文 */}
          {chaptersLoading ? (
            <Flex justify="center" style={{ padding: '64px 0' }}>
              <Spin />
            </Flex>
          ) : !currentChapter ? (
            <Empty description="本书尚未录入章节内容" />
          ) : (
            <>
              <div style={{ marginBottom: 28 }}>
                <Title
                  level={2}
                  style={{
                    margin: 0,
                    color: theme.text,
                    fontFamily: fontCss,
                    fontWeight: 700,
                    fontSize: Math.min(30, prefs.fontSize + 7),
                  }}
                >
                  {currentChapter.chapterName}
                </Title>
                <Space
                  size={12}
                  style={{
                    marginTop: 10,
                    fontSize: 12.5,
                    color: theme.subText,
                  }}
                >
                  <span>
                    第 {currentChapterIndex + 1} / {chapters.length} 章
                  </span>
                  <span>·</span>
                  <span>
                    本章 {currentChapter.wordCount.toLocaleString()} 字
                  </span>
                  {currentBook.isPaid && currentChapter.isPaid && (
                    <>
                      <span>·</span>
                      <Tag color="orange" style={{ margin: 0 }}>
                        付费章节
                        {currentBook.priceType === 1 &&
                        currentChapter.price !== undefined
                          ? ` · ${currentChapter.price}分`
                          : ''}
                        {currentChapter.freeViewRate !== undefined &&
                        currentChapter.freeViewRate > 0
                          ? ` · 试读${currentChapter.freeViewRate}%`
                          : ''}
                      </Tag>
                    </>
                  )}
                </Space>
              </div>

              <div
                style={{
                  fontFamily: fontCss,
                  fontSize: prefs.fontSize,
                  lineHeight: 1.95,
                  color: theme.text,
                  letterSpacing: '0.02em',
                }}
              >
                {paragraphs.map((para) => (
                  <p
                    key={para.id}
                    style={{
                      textIndent: '2em',
                      marginTop: 0,
                      marginBottom: '1.15em',
                      wordBreak: 'break-word',
                    }}
                  >
                    {para.text}
                  </p>
                ))}
              </div>

              <Divider style={{ borderColor: theme.border, marginTop: 40 }} />

              {/* 底部翻页三联按钮 */}
              <Flex justify="center" gap={16} wrap="wrap">
                <Button
                  size="large"
                  icon={<LeftOutlined />}
                  disabled={currentChapterIndex <= 0}
                  onClick={handlePrevChapter}
                  style={{ minWidth: 140 }}
                >
                  上一章
                </Button>
                <Button
                  size="large"
                  icon={<BookOutlined />}
                  onClick={() => setTocOpen(true)}
                  style={{ minWidth: 140 }}
                >
                  章节目录 (M)
                </Button>
                <Button
                  size="large"
                  type="primary"
                  disabled={currentChapterIndex >= chapters.length - 1}
                  onClick={handleNextChapter}
                  style={{ minWidth: 140 }}
                >
                  下一章 <RightOutlined />
                </Button>
              </Flex>
            </>
          )}
        </div>
      </div>

      {/* 章节目录抽屉 */}
      <Drawer
        title={`目录 · ${currentBook.bookName}（共 ${chapters.length} 章）`}
        open={tocOpen}
        onClose={() => setTocOpen(false)}
        size={400}
        destroyOnHidden
      >
        <Flex vertical gap={6}>
          {chapters.map((ch, idx) => {
            const active = ch.chapterId === currentChapter?.chapterId;
            return (
              <button
                key={ch.chapterId}
                type="button"
                onClick={() => {
                  goToChapter(ch);
                  setTocOpen(false);
                }}
                style={{
                  textAlign: 'left',
                  padding: '10px 12px',
                  borderRadius: 8,
                  border: active
                    ? '1px solid var(--ant-blue-7)'
                    : '1px solid var(--ant-color-border-secondary)',
                  background: active
                    ? 'var(--ant-color-primary-bg)'
                    : 'transparent',
                  cursor: 'pointer',
                  display: 'flex',
                  justifyContent: 'space-between',
                  alignItems: 'center',
                  gap: 10,
                }}
              >
                <span
                  style={{
                    fontWeight: active ? 600 : 400,
                    color: active ? 'var(--ant-blue-7)' : undefined,
                    overflow: 'hidden',
                    textOverflow: 'ellipsis',
                    whiteSpace: 'nowrap',
                  }}
                >
                  {idx + 1}. {ch.chapterName}
                </span>
                <Space size={6} style={{ flexShrink: 0 }}>
                  {currentBook.isPaid && ch.isPaid && (
                    <Tag color="orange" style={{ margin: 0 }}>
                      付费
                    </Tag>
                  )}
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    {ch.wordCount.toLocaleString()} 字
                  </Text>
                </Space>
              </button>
            );
          })}
        </Flex>
      </Drawer>
    </NovelPaperSurface>
  );
};

export default NovelReaderPage;
