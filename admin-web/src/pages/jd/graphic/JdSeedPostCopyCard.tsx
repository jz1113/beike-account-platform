import {
  CheckCircleOutlined,
  CopyOutlined,
  DownOutlined,
  ExclamationCircleOutlined,
  SaveOutlined,
} from '@ant-design/icons';
import {
  App,
  Button,
  Dropdown,
  Flex,
  Input,
  Space,
  Tag,
  Tooltip,
  theme,
} from 'antd';
import dayjs from 'dayjs';
import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { jdApi } from '@/services/manage/jd';
import type { JdContentItem, JdSkuPoolItem } from '@/services/manage/types';
import {
  cleanJdSeedExportBodyText,
  countJdCopyWords,
  evaluateJdGraphicPost,
  hasSpaceUsedAsBreakInTitle,
  type SopWordHit,
  scanSopSensitiveWords,
} from './jdGraphicSopRules';

interface CaretOverlayState {
  field: 'title' | 'body';
  left: number;
  top: number;
  height: number;
  pulse: number;
}

const MIRROR_STYLE_PROPS = [
  'boxSizing',
  'fontFamily',
  'fontSize',
  'fontStyle',
  'fontVariant',
  'fontWeight',
  'letterSpacing',
  'lineHeight',
  'paddingTop',
  'paddingRight',
  'paddingBottom',
  'paddingLeft',
  'textAlign',
  'textIndent',
  'textTransform',
  'wordSpacing',
  'tabSize',
] as const;

function measureTextControlCaret(
  targetEl: HTMLInputElement | HTMLTextAreaElement,
  wrapEl: HTMLElement,
  mirrorEl: HTMLDivElement,
): { left: number; top: number; height: number } | null {
  if (typeof window === 'undefined') return null;
  const selStart = targetEl.selectionStart;
  const selEnd = targetEl.selectionEnd;
  if (selStart === null || selEnd === null || selStart !== selEnd) {
    return null;
  }

  const cs = window.getComputedStyle(targetEl);
  const isTextarea = targetEl.tagName === 'TEXTAREA';
  for (const prop of MIRROR_STYLE_PROPS) {
    mirrorEl.style[prop] = cs[prop];
  }
  mirrorEl.style.border = 'none';
  mirrorEl.style.margin = '0';
  mirrorEl.style.overflow = 'hidden';
  if (isTextarea) {
    mirrorEl.style.width = `${targetEl.clientWidth}px`;
    mirrorEl.style.whiteSpace = 'pre-wrap';
    mirrorEl.style.wordWrap = 'break-word';
    mirrorEl.style.wordBreak = cs.wordBreak || 'normal';
    mirrorEl.style.overflowWrap = cs.overflowWrap || 'break-word';
  } else {
    mirrorEl.style.width = 'auto';
    mirrorEl.style.whiteSpace = 'pre';
    mirrorEl.style.wordBreak = 'normal';
    mirrorEl.style.overflowWrap = 'normal';
  }

  const val = targetEl.value || '';
  const before = val.slice(0, selStart);
  const atEndOrNewline = selStart >= val.length || val[selStart] === '\n';
  const restStart = atEndOrNewline ? selStart : selStart + 1;
  const after = val.slice(restStart);

  mirrorEl.textContent = before;
  const marker = document.createElement('span');
  marker.textContent = atEndOrNewline ? '\u200b' : val[selStart];
  mirrorEl.appendChild(marker);
  if (after) {
    mirrorEl.appendChild(document.createTextNode(after));
  }

  const fontSize = Number.parseFloat(cs.fontSize) || 16;
  const caretH = Math.round(fontSize * 1.34);
  const targetRect = targetEl.getBoundingClientRect();
  const wrapRect = wrapEl.getBoundingClientRect();
  const relLeft = targetRect.left - wrapRect.left;
  const relTop = targetRect.top - wrapRect.top;

  const rawLeft = relLeft + marker.offsetLeft - targetEl.scrollLeft;
  const rawTop = isTextarea
    ? relTop +
      marker.offsetTop -
      targetEl.scrollTop +
      Math.max(0, (marker.offsetHeight - caretH) / 2)
    : relTop + Math.max(0, (targetEl.clientHeight - caretH) / 2);

  // 水平微调 -1px 使 3px 竖条重心正好压在原生插入线位置，同时避免越界被裁剪
  const maxLeft = Math.max(0, wrapEl.clientWidth - 3);
  const left = Math.max(0, Math.min(maxLeft, Math.round(rawLeft - 1)));
  const top = Math.max(0, Math.round(rawTop));
  return { left, top, height: caretH };
}

export interface JdSeedPostCopyCardProps {
  post: JdContentItem | null;
  sku?: JdSkuPoolItem | null;
  isSalvageMode?: boolean;
  editable?: boolean;
  /** 纯净审核模式：隐藏槽位/方向/状态标签与复制全文按钮，仅保留字数合规检查与编辑入口 */
  auditMode?: boolean;
  onPostSaved?: (updated: JdContentItem) => void;
}

function renderHighlightedSegment(
  text: string,
  hits: SopWordHit[],
): React.ReactNode {
  if (!text || hits.length === 0) return text;
  const escaped = hits
    .map((h) => h.word.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
    .filter(Boolean);
  if (escaped.length === 0) return text;

  const regex = new RegExp(`(${escaped.join('|')})`, 'gi');
  const parts = text.split(regex);
  const hitMap = new Map<string, SopWordHit>();
  for (const h of hits) {
    hitMap.set(h.word.toLowerCase(), h);
  }

  let offset = 0;
  return parts.map((part) => {
    const segKey = `seg-${offset}-${part.length}`;
    offset += part.length;
    const matched = hitMap.get(part.toLowerCase());
    if (!matched) {
      return <React.Fragment key={segKey}>{part}</React.Fragment>;
    }
    const isErr = matched.severity === 'error';
    return (
      <Tooltip
        key={segKey}
        title={`${matched.category}「${matched.word}」：${matched.suggestion}`}
      >
        <mark
          style={{
            background: isErr ? '#fee2e2' : '#fef3c7',
            color: isErr ? '#b91c1c' : '#92400e',
            padding: '0 3px',
            borderRadius: 4,
            borderBottom: `2px solid ${isErr ? '#ef4444' : '#f59e0b'}`,
            cursor: 'help',
          }}
        >
          {part}
        </mark>
      </Tooltip>
    );
  });
}

function getAuditBadgeMeta(post: JdContentItem): {
  label: string;
  color: string;
} {
  if (post.auditStatus === 'approved') {
    return { label: '已通过', color: 'success' };
  }
  if (post.auditStatus === 'rejected') {
    return { label: '已驳回', color: 'error' };
  }
  return { label: '待审核', color: 'default' };
}

/**
 * 右栏「种草成稿与排版编修区」：
 * 无套娃边框、左轴严整对齐的原生图文阅读流，自动识别粘连分点与空白符号，提供快捷复制与页内编辑。
 */
export const JdSeedPostCopyCard: React.FC<JdSeedPostCopyCardProps> = ({
  post,
  sku,
  isSalvageMode = false,
  editable = false,
  auditMode = false,
  onPostSaved,
}) => {
  const { token } = theme.useToken();
  const { message } = App.useApp();

  const cardRef = useRef<HTMLDivElement | null>(null);
  const titleWrapRef = useRef<HTMLDivElement | null>(null);
  const bodyWrapRef = useRef<HTMLDivElement | null>(null);
  const mirrorRef = useRef<HTMLDivElement | null>(null);
  const prevPostIdRef = useRef<number | undefined>(undefined);
  const [focusedField, setFocusedField] = useState<'title' | 'body' | null>(
    null,
  );
  const isFocused = focusedField !== null;
  const [caretState, setCaretState] = useState<CaretOverlayState | null>(null);
  const [draftTitle, setDraftTitle] = useState('');
  const [draftBody, setDraftBody] = useState('');
  const [saving, setSaving] = useState(false);

  const syncCustomCaret = useCallback(
    (bumpPulse = true) => {
      if (!editable || !focusedField) {
        setCaretState(null);
        return;
      }
      const wrapEl =
        focusedField === 'title' ? titleWrapRef.current : bodyWrapRef.current;
      const mirrorEl = mirrorRef.current;
      const targetEl = wrapEl?.querySelector(
        focusedField === 'title' ? 'input' : 'textarea',
      ) as HTMLInputElement | HTMLTextAreaElement | null;
      if (
        !wrapEl ||
        !mirrorEl ||
        !targetEl ||
        document.activeElement !== targetEl
      ) {
        setCaretState(null);
        return;
      }
      const coords = measureTextControlCaret(targetEl, wrapEl, mirrorEl);
      if (!coords) {
        setCaretState(null);
        return;
      }
      setCaretState((prev) => ({
        field: focusedField,
        left: coords.left,
        top: coords.top,
        height: coords.height,
        pulse: bumpPulse ? (prev?.pulse ?? 0) + 1 : (prev?.pulse ?? 1),
      }));
    },
    [editable, focusedField],
  );

  useEffect(() => {
    if (!editable || !focusedField) {
      setCaretState(null);
      return;
    }
    const wrapEl =
      focusedField === 'title' ? titleWrapRef.current : bodyWrapRef.current;
    const targetEl = wrapEl?.querySelector(
      focusedField === 'title' ? 'input' : 'textarea',
    ) as HTMLInputElement | HTMLTextAreaElement | null;
    if (!targetEl) return;

    let rafId = 0;
    const scheduleSync = (bumpPulse = true) => {
      if (rafId) cancelAnimationFrame(rafId);
      rafId = requestAnimationFrame(() => syncCustomCaret(bumpPulse));
    };

    scheduleSync(true);
    const onSelectionOrInput = () => scheduleSync(true);
    const onScrollOrResize = () => scheduleSync(false);

    document.addEventListener('selectionchange', onSelectionOrInput);
    targetEl.addEventListener('input', onSelectionOrInput);
    targetEl.addEventListener('keyup', onSelectionOrInput);
    targetEl.addEventListener('keydown', onSelectionOrInput);
    targetEl.addEventListener('mouseup', onSelectionOrInput);
    targetEl.addEventListener('click', onSelectionOrInput);
    targetEl.addEventListener('compositionupdate', onSelectionOrInput);
    targetEl.addEventListener('compositionend', onSelectionOrInput);
    targetEl.addEventListener('scroll', onScrollOrResize);

    const ro =
      typeof ResizeObserver !== 'undefined'
        ? new ResizeObserver(onScrollOrResize)
        : null;
    ro?.observe(targetEl);

    return () => {
      if (rafId) cancelAnimationFrame(rafId);
      document.removeEventListener('selectionchange', onSelectionOrInput);
      targetEl.removeEventListener('input', onSelectionOrInput);
      targetEl.removeEventListener('keyup', onSelectionOrInput);
      targetEl.removeEventListener('keydown', onSelectionOrInput);
      targetEl.removeEventListener('mouseup', onSelectionOrInput);
      targetEl.removeEventListener('click', onSelectionOrInput);
      targetEl.removeEventListener('compositionupdate', onSelectionOrInput);
      targetEl.removeEventListener('compositionend', onSelectionOrInput);
      targetEl.removeEventListener('scroll', onScrollOrResize);
      ro?.disconnect();
    };
  }, [editable, focusedField, syncCustomCaret]);

  useEffect(() => {
    if (!editable || !focusedField) return;
    const rafId = requestAnimationFrame(() => syncCustomCaret(true));
    return () => cancelAnimationFrame(rafId);
  }, [editable, focusedField, draftTitle, draftBody, syncCustomCaret]);

  const formattedBody = useMemo(
    () => cleanJdSeedExportBodyText(post?.bodyText || ''),
    [post?.bodyText],
  );

  useEffect(() => {
    const postChanged = prevPostIdRef.current !== post?.id;
    prevPostIdRef.current = post?.id;
    if (postChanged || !isFocused) {
      setDraftTitle(post?.title || '');
      setDraftBody(formattedBody);
    }
  }, [post?.id, post?.title, formattedBody, isFocused]);

  const baselineTitle = (post?.title || '').trim();
  const baselineBody = formattedBody;
  const isDirty = Boolean(
    editable &&
      post &&
      (draftTitle.trim() !== baselineTitle ||
        cleanJdSeedExportBodyText(draftBody) !== baselineBody),
  );

  const activeTitle = editable ? draftTitle : post?.title || '';
  const activeBody = editable ? draftBody : formattedBody;

  const sopEval = useMemo(() => {
    if (!post) return null;
    return evaluateJdGraphicPost(
      {
        title: activeTitle,
        bodyText: activeBody,
        mediaCount: post.mediaCount || post.mediaFiles?.length || 0,
        skuId: post.skuId || sku?.skuId || '',
        productName: post.productName || sku?.skuName || '',
        catL1: post.catL1 || sku?.catL1,
        catL2: post.catL2 || sku?.catL2,
        catL3: post.catL3 || sku?.catL3,
      },
      sku,
    );
  }, [post, sku, activeTitle, activeBody]);

  const wordHits = useMemo(
    () => scanSopSensitiveWords(`${activeTitle}\n${activeBody}`),
    [activeTitle, activeBody],
  );

  const titleHasSpace = hasSpaceUsedAsBreakInTitle(activeTitle);
  const postDateTs = post?.updatedAt || post?.createdAt || 0;

  const cardContainerStyle: React.CSSProperties = {
    marginTop: auditMode ? 14 : 18,
    flex: auditMode ? '1 0 auto' : undefined,
    display: 'flex',
    flexDirection: 'column',
    padding: auditMode ? '18px 24px 22px' : '16px 20px',
    borderRadius: 12,
    border: `1px solid ${token.colorBorderSecondary}`,
    background: token.colorBgContainer,
  };

  const handleCopy = async (text: string, label: string) => {
    if (!text.trim()) {
      message.warning(`暂无可复制的${label}`);
      return;
    }
    try {
      await navigator.clipboard.writeText(text);
      message.success(`已复制${label}`);
    } catch {
      message.error(`复制${label}失败，请手动选中复制`);
    }
  };

  const handleRevert = () => {
    if (!post) return;
    setDraftTitle(post.title || '');
    setDraftBody(formattedBody);
  };

  const handleSave = async (silent = false) => {
    if (!post || saving) return;
    const cleanTitle = draftTitle.trim();
    const cleanBody = cleanJdSeedExportBodyText(draftBody);
    if (!cleanTitle) {
      if (silent) {
        setDraftTitle(post.title || '');
      } else {
        message.warning('标题不能为空');
      }
      return;
    }
    if (!cleanBody) {
      if (silent) {
        setDraftBody(formattedBody);
      } else {
        message.warning('正文不能为空');
      }
      return;
    }
    if (cleanTitle === baselineTitle && cleanBody === baselineBody) {
      return;
    }
    setSaving(true);
    try {
      const updated = await jdApi.saveJdItem('graphic', {
        ...post,
        title: cleanTitle,
        bodyText: cleanBody,
      });
      setDraftTitle(cleanTitle);
      setDraftBody(cleanBody);
      message.success('文案已保存');
      onPostSaved?.(updated);
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '保存文案失败');
    } finally {
      setSaving(false);
    }
  };

  const handleFieldKeyDown = (
    e: React.KeyboardEvent<HTMLInputElement | HTMLTextAreaElement>,
  ) => {
    if (
      (e.metaKey || e.ctrlKey) &&
      (e.key.toLowerCase() === 's' || e.key === 'Enter')
    ) {
      e.preventDefault();
      e.currentTarget.blur();
      void handleSave(false);
      return;
    }
    if (e.key === 'Escape') {
      e.preventDefault();
      e.currentTarget.blur();
    }
  };

  if (!post) {
    return (
      <div style={cardContainerStyle}>
        <div
          style={{
            fontSize: auditMode ? 20 : 19,
            fontWeight: 600,
            lineHeight: 1.45,
            color: token.colorTextQuaternary,
          }}
        >
          待生成种草标题
        </div>
        <div
          style={{
            marginTop: 12,
            flex: auditMode ? 1 : undefined,
            width: '100%',
            fontSize: auditMode ? 16 : 15,
            lineHeight: 1.95,
            color: token.colorTextQuaternary,
          }}
        >
          {isSalvageMode
            ? '当前商品处于人工回捞池，请在左侧勾选属于本 SKU 的可用图片（支持在图片末尾点击或拖拽补充实拍图），点击右下角「确认回捞入制作池」后将自动切换下一条待回捞商品。'
            : '待 4 张 3:4 单图直出与种草文案生成后，将在此直接展示种草标题与正文成稿（界面展示即导出格式）。'}
        </div>
      </div>
    );
  }

  const auditMeta = getAuditBadgeMeta(post);
  const titleWords = countJdCopyWords(activeTitle);
  const bodyWords = countJdCopyWords(activeBody);
  const titleInRange = titleWords >= 12 && titleWords <= 20 && !titleHasSpace;
  const bodyInRange = bodyWords >= 80 && bodyWords <= 250;
  const issueMessages = (sopEval?.issues || []).map((iss) => iss.message);

  return (
    <div
      ref={cardRef}
      style={cardContainerStyle}
      onBlurCapture={(e) => {
        const next = e.relatedTarget as Node | null;
        if (!next || !cardRef.current?.contains(next)) {
          setFocusedField(null);
          if (isDirty) {
            void handleSave(true);
          }
        }
      }}
    >
      {/* 轻量化顶部状态与快捷工具条（不挤占标题宽度） */}
      <Flex
        justify="space-between"
        align="center"
        wrap="wrap"
        gap={8}
        style={{
          marginBottom: 12,
          paddingBottom: 10,
          borderBottom: `1px solid ${token.colorSplit}`,
          fontSize: 12,
          color: token.colorTextTertiary,
        }}
      >
        <Space size={8} wrap align="center">
          {!auditMode && (post.slotIndex || post.directionTag) && (
            <span>
              {post.slotIndex ? `槽位 #${post.slotIndex}` : '种草稿件'}
              {post.directionTag ? ` · ${post.directionTag}` : ''}
            </span>
          )}
          {!auditMode && (
            <Tag
              color={auditMeta.color}
              variant="filled"
              style={{ margin: 0, fontSize: 11.5, lineHeight: '18px' }}
            >
              {auditMeta.label}
            </Tag>
          )}
          <span
            style={{
              fontVariantNumeric: 'tabular-nums',
              color:
                titleInRange && bodyInRange
                  ? token.colorTextTertiary
                  : token.colorWarningText,
            }}
          >
            标题 {titleWords} 字 · 正文 {bodyWords} 字
          </span>
          {issueMessages.length === 0 ? (
            <span
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                gap: 4,
                color: token.colorSuccessText,
              }}
            >
              <CheckCircleOutlined style={{ fontSize: 12 }} />
              <span>合规通过</span>
            </span>
          ) : (
            <Tooltip
              title={
                <div style={{ maxWidth: 320 }}>
                  {issueMessages.map((msg) => (
                    <div key={msg}>• {msg}</div>
                  ))}
                </div>
              }
            >
              <Tag
                icon={<ExclamationCircleOutlined />}
                color="warning"
                style={{ margin: 0, fontSize: 11.5, cursor: 'help' }}
              >
                {issueMessages.length} 项合规提示
              </Tag>
            </Tooltip>
          )}
        </Space>

        <Space size={6} wrap>
          {!auditMode && (
            <Space.Compact size="small">
              <Button
                icon={<CopyOutlined />}
                onClick={() =>
                  void handleCopy(
                    `${activeTitle}\n${cleanJdSeedExportBodyText(activeBody)}`,
                    '标题与正文',
                  )
                }
                style={{ fontSize: 12, color: token.colorPrimary }}
              >
                复制全文
              </Button>
              <Dropdown
                trigger={['click']}
                menu={{
                  items: [
                    {
                      key: 'title',
                      label: '仅复制标题',
                      onClick: () => void handleCopy(activeTitle, '标题'),
                    },
                    {
                      key: 'body',
                      label: '仅复制正文',
                      onClick: () =>
                        void handleCopy(
                          cleanJdSeedExportBodyText(activeBody),
                          '正文',
                        ),
                    },
                  ],
                }}
              >
                <Button
                  aria-label="更多复制选项"
                  icon={<DownOutlined style={{ fontSize: 10 }} />}
                />
              </Dropdown>
            </Space.Compact>
          )}
          {editable && (isDirty || saving) && (
            <>
              <Button
                size="small"
                disabled={saving}
                onMouseDown={(e) => {
                  e.preventDefault();
                  handleRevert();
                }}
                style={{ borderRadius: 6, fontSize: 12 }}
              >
                还原
              </Button>
              <Button
                size="small"
                type="primary"
                icon={<SaveOutlined />}
                loading={saving}
                onMouseDown={(e) => {
                  e.preventDefault();
                  void handleSave(false);
                }}
                style={{ borderRadius: 6, fontSize: 12 }}
              >
                保存
              </Button>
            </>
          )}
        </Space>
      </Flex>

      {/* 隐藏排版测量镜像层（与当前字段字体/断行 1:1 同步，用于定位 3px 加粗呼吸光标） */}
      <div
        ref={mirrorRef}
        aria-hidden="true"
        style={{
          position: 'fixed',
          top: -9999,
          left: -9999,
          visibility: 'hidden',
          pointerEvents: 'none',
          zIndex: -1,
        }}
      />

      {/* 标题区：图 2 独立底线分区，editable 时常态无边框就地直接可编辑 */}
      <div
        ref={titleWrapRef}
        style={{
          position: 'relative',
          padding: '2px 0 14px',
          marginBottom: 14,
          borderBottom: `1px solid ${focusedField === 'title' ? token.colorPrimaryBorder : token.colorSplit}`,
          transition: 'border-color 0.18s ease',
        }}
      >
        {editable ? (
          <>
            <Input
              className={
                caretState?.field === 'title'
                  ? 'jd-seed-doc-input jd-seed-doc-input-custom-caret'
                  : 'jd-seed-doc-input'
              }
              variant="borderless"
              value={draftTitle}
              onFocus={() => setFocusedField('title')}
              onChange={(e) => setDraftTitle(e.target.value)}
              onKeyDown={handleFieldKeyDown}
              maxLength={40}
              placeholder="输入种草标题"
              data-testid="jd-seed-copy-title"
              style={{
                width: '100%',
                padding: 0,
                border: 'none',
                outline: 'none',
                boxShadow: 'none',
                borderRadius: 0,
                caretColor:
                  caretState?.field === 'title'
                    ? 'transparent'
                    : token.colorPrimary,
                fontFamily: 'inherit',
                fontSize: auditMode ? 21 : 19.5,
                fontWeight: 700,
                lineHeight: 1.45,
                letterSpacing: '0.01em',
                color: token.colorText,
                textDecoration: titleHasSpace
                  ? 'underline wavy #ef4444'
                  : undefined,
              }}
            />
            {caretState?.field === 'title' && (
              <span
                key={`title-caret-${caretState.pulse}`}
                aria-hidden="true"
                className="jd-seed-custom-caret"
                style={{
                  position: 'absolute',
                  left: caretState.left,
                  top: caretState.top,
                  height: caretState.height,
                  pointerEvents: 'none',
                  zIndex: 2,
                }}
              />
            )}
          </>
        ) : post.title ? (
          <div
            data-testid="jd-seed-copy-title"
            style={{
              fontSize: auditMode ? 21 : 19.5,
              fontWeight: 700,
              lineHeight: 1.45,
              letterSpacing: '0.01em',
              color: token.colorText,
              textDecoration: titleHasSpace
                ? 'underline wavy #ef4444'
                : undefined,
              wordBreak: 'break-word',
            }}
          >
            {renderHighlightedSegment(post.title, wordHits)}
          </div>
        ) : (
          <div
            style={{
              fontSize: auditMode ? 20 : 19,
              fontWeight: 600,
              lineHeight: 1.45,
              color: token.colorTextQuaternary,
            }}
          >
            待生成种草标题
          </div>
        )}
      </div>

      {/* 正文区：图 2 纯白无边框顶格排版，editable 时常态就地直接可改（所见即导出） */}
      {editable ? (
        <div
          ref={bodyWrapRef}
          style={{
            position: 'relative',
            flex: auditMode ? 1 : undefined,
            display: 'flex',
            flexDirection: 'column',
            width: '100%',
          }}
        >
          <Input.TextArea
            className={
              caretState?.field === 'body'
                ? 'jd-seed-doc-input jd-seed-doc-input-custom-caret'
                : 'jd-seed-doc-input'
            }
            variant="borderless"
            value={draftBody}
            onFocus={() => setFocusedField('body')}
            onChange={(e) => setDraftBody(e.target.value)}
            onKeyDown={handleFieldKeyDown}
            autoSize={{ minRows: 6 }}
            placeholder="直接输入种草正文（当前排版即导出格式）"
            data-testid="jd-seed-copy-body"
            style={{
              flex: auditMode ? 1 : undefined,
              width: '100%',
              padding: 0,
              border: 'none',
              outline: 'none',
              boxShadow: 'none',
              borderRadius: 0,
              resize: 'none',
              caretColor:
                caretState?.field === 'body'
                  ? 'transparent'
                  : token.colorPrimary,
              fontFamily: 'inherit',
              fontSize: auditMode ? 16 : 15.5,
              fontWeight: 400,
              lineHeight: auditMode ? 2.1 : 1.95,
              letterSpacing: '0.015em',
              color: token.colorText,
            }}
          />
          {caretState?.field === 'body' && (
            <span
              key={`body-caret-${caretState.pulse}`}
              aria-hidden="true"
              className="jd-seed-custom-caret"
              style={{
                position: 'absolute',
                left: caretState.left,
                top: caretState.top,
                height: caretState.height,
                pointerEvents: 'none',
                zIndex: 2,
              }}
            />
          )}
        </div>
      ) : (
        <div
          data-testid="jd-seed-copy-body"
          style={{
            flex: auditMode ? 1 : undefined,
            width: '100%',
            whiteSpace: 'pre-wrap',
            textIndent: 0,
            fontSize: auditMode ? 16 : 15.5,
            fontWeight: 400,
            lineHeight: auditMode ? 2.1 : 1.95,
            letterSpacing: '0.015em',
            color: token.colorText,
            wordBreak: 'break-word',
          }}
        >
          {renderHighlightedSegment(formattedBody, wordHits)}
        </div>
      )}

      {/* 极简底部元信息条：审核模式下仅当有审核备注时显示，避免孤立日期与虚线割裂卡片 */}
      {((!auditMode && postDateTs > 0) || Boolean(post.auditNote?.trim())) && (
        <Flex
          justify="space-between"
          align="center"
          wrap="wrap"
          gap={10}
          style={{
            marginTop: 18,
            paddingTop: 10,
            borderTop: `1px dashed ${token.colorSplit}`,
            fontSize: 12,
            color: token.colorTextQuaternary,
          }}
        >
          {!auditMode && postDateTs > 0 ? (
            <span>{dayjs(postDateTs).format('MM-DD')}</span>
          ) : (
            <span />
          )}
          {post.auditNote && (
            <Tooltip title={post.auditNote}>
              <span
                style={{
                  maxWidth: 460,
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {post.auditNote}
              </span>
            </Tooltip>
          )}
        </Flex>
      )}
    </div>
  );
};
