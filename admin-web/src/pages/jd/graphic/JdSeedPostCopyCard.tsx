import {
  AlignLeftOutlined,
  CheckCircleOutlined,
  CopyOutlined,
  EditOutlined,
  ExclamationCircleOutlined,
  SaveOutlined,
} from '@ant-design/icons';
import {
  App,
  Button,
  Flex,
  Input,
  Space,
  Tag,
  Tooltip,
  Typography,
  theme,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useState } from 'react';
import { jdApi } from '@/services/manage/jd';
import type { JdContentItem, JdSkuPoolItem } from '@/services/manage/types';
import {
  countJdCopyWords,
  evaluateJdGraphicPost,
  formatJdSeedBodyText,
  hasSpaceUsedAsBreakInTitle,
  parseJdSeedBodyBlocks,
  type SopWordHit,
  scanSopSensitiveWords,
} from './jdGraphicSopRules';

const { Text } = Typography;

export interface JdSeedPostCopyCardProps {
  post: JdContentItem | null;
  sku?: JdSkuPoolItem | null;
  isSalvageMode?: boolean;
  editable?: boolean;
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
  onPostSaved,
}) => {
  const { token } = theme.useToken();
  const { message } = App.useApp();

  const [editing, setEditing] = useState(false);
  const [draftTitle, setDraftTitle] = useState('');
  const [draftBody, setDraftBody] = useState('');
  const [saving, setSaving] = useState(false);

  const formattedBody = useMemo(
    () => formatJdSeedBodyText(post?.bodyText || ''),
    [post?.bodyText],
  );

  useEffect(() => {
    setEditing(false);
    setDraftTitle(post?.title || '');
    setDraftBody(formattedBody);
  }, [post?.id, post?.title, formattedBody]);

  const activeTitle = editing ? draftTitle : post?.title || '';
  const activeBody = editing ? draftBody : formattedBody;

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

  const bodyBlocks = useMemo(
    () => parseJdSeedBodyBlocks(formattedBody),
    [formattedBody],
  );

  const titleHasSpace = hasSpaceUsedAsBreakInTitle(activeTitle);
  const postDateTs = post?.updatedAt || post?.createdAt || 0;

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

  const handleSave = async () => {
    if (!post) return;
    const cleanTitle = draftTitle.trim();
    const cleanBody = formatJdSeedBodyText(draftBody);
    if (!cleanTitle) {
      message.warning('标题不能为空');
      return;
    }
    if (!cleanBody) {
      message.warning('正文不能为空');
      return;
    }
    setSaving(true);
    try {
      const updated = await jdApi.saveJdItem('graphic', {
        ...post,
        title: cleanTitle,
        bodyText: cleanBody,
      });
      message.success('文案已保存更新');
      setEditing(false);
      onPostSaved?.(updated);
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '保存文案失败');
    } finally {
      setSaving(false);
    }
  };

  if (!post) {
    return (
      <div style={{ marginTop: 20 }}>
        <div
          style={{
            fontSize: 19,
            fontWeight: 600,
            lineHeight: 1.45,
            color: token.colorTextQuaternary,
          }}
        >
          待生成种草标题
        </div>
        <div
          style={{
            marginTop: 10,
            width: '100%',
            fontSize: 15,
            lineHeight: 1.85,
            color: token.colorTextQuaternary,
          }}
        >
          {isSalvageMode
            ? '当前商品处于人工回捞池，请在左侧勾选属于本 SKU 的可用图片（支持在图片末尾点击或拖拽补充实拍图），点击右下角「确认回捞入制作池」后将自动切换下一条待回捞商品。'
            : '待 4 张 3:4 单图直出与种草文案生成后，将在此直接展示分段排版后的种草标题与正文内容。'}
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
    <div style={{ marginTop: 22 }}>
      {editing ? (
        <div
          style={{
            padding: 16,
            borderRadius: 10,
            background: token.colorFillQuaternary,
            border: `1px solid ${token.colorBorderSecondary}`,
          }}
        >
          <Flex
            justify="space-between"
            align="center"
            wrap="wrap"
            gap={8}
            style={{ marginBottom: 12 }}
          >
            <Text strong style={{ fontSize: 13.5, color: token.colorText }}>
              编修种草标题与分段正文
            </Text>
            <Space size={6}>
              <Button
                size="small"
                icon={<AlignLeftOutlined />}
                disabled={saving}
                onClick={() => setDraftBody(formatJdSeedBodyText(draftBody))}
                style={{ borderRadius: 6, fontSize: 12 }}
              >
                自动排版
              </Button>
              <Button
                size="small"
                disabled={saving}
                onClick={() => {
                  setDraftTitle(post.title || '');
                  setDraftBody(formattedBody);
                  setEditing(false);
                }}
                style={{ borderRadius: 6, fontSize: 12 }}
              >
                取消
              </Button>
              <Button
                size="small"
                type="primary"
                icon={<SaveOutlined />}
                loading={saving}
                onClick={() => void handleSave()}
                style={{ borderRadius: 6, fontSize: 12 }}
              >
                保存修改
              </Button>
            </Space>
          </Flex>

          <Flex vertical gap={12}>
            <div>
              <Flex
                justify="space-between"
                align="center"
                style={{ marginBottom: 6 }}
              >
                <Text type="secondary" style={{ fontSize: 12 }}>
                  种草标题（建议 12～20 字，禁空格断句与句尾句号）
                </Text>
                <Text
                  type={titleInRange ? 'secondary' : 'warning'}
                  style={{ fontSize: 11.5 }}
                >
                  {titleWords} 字
                </Text>
              </Flex>
              <Input
                value={draftTitle}
                onChange={(e) => setDraftTitle(e.target.value)}
                maxLength={40}
                placeholder="输入 12～20 字合规种草标题"
                style={{ fontSize: 15.5, fontWeight: 600 }}
              />
            </div>

            <div>
              <Flex
                justify="space-between"
                align="center"
                style={{ marginBottom: 6 }}
              >
                <Text type="secondary" style={{ fontSize: 12 }}>
                  种草正文（建议 80～250 字，空行分段，分点以「·
                  卖点｜细节」换行）
                </Text>
                <Text
                  type={bodyInRange ? 'secondary' : 'warning'}
                  style={{ fontSize: 11.5 }}
                >
                  {bodyWords} 字
                </Text>
              </Flex>
              <Input.TextArea
                value={draftBody}
                onChange={(e) => setDraftBody(e.target.value)}
                autoSize={{ minRows: 7, maxRows: 15 }}
                placeholder="第一段痛点切入&#10;&#10;· 核心卖点｜实测细节&#10;· 核心参数｜体感表现&#10;&#10;结尾场景或选购建议"
                style={{ fontSize: 15, lineHeight: 1.85 }}
              />
            </div>
          </Flex>
        </div>
      ) : (
        <>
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
              {(post.slotIndex || post.directionTag) && (
                <span>
                  {post.slotIndex ? `槽位 #${post.slotIndex}` : '种草稿件'}
                  {post.directionTag ? ` · ${post.directionTag}` : ''}
                </span>
              )}
              <Tag
                color={auditMeta.color}
                variant="filled"
                style={{ margin: 0, fontSize: 11.5, lineHeight: '18px' }}
              >
                {auditMeta.label}
              </Tag>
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

            <Space size={2} wrap>
              <Button
                size="small"
                type="text"
                icon={<CopyOutlined />}
                onClick={() => void handleCopy(post.title || '', '标题')}
                style={{ fontSize: 12, color: token.colorTextSecondary }}
              >
                复制标题
              </Button>
              <Button
                size="small"
                type="text"
                icon={<CopyOutlined />}
                onClick={() => void handleCopy(formattedBody, '正文')}
                style={{ fontSize: 12, color: token.colorTextSecondary }}
              >
                复制正文
              </Button>
              <Button
                size="small"
                type="text"
                icon={<CopyOutlined />}
                onClick={() =>
                  void handleCopy(
                    `${post.title || ''}\n${formattedBody}`,
                    '标题与正文',
                  )
                }
                style={{ fontSize: 12, color: token.colorPrimary }}
              >
                全文复制
              </Button>
              {editable && (
                <Button
                  size="small"
                  type="text"
                  icon={<EditOutlined />}
                  onClick={() => {
                    setDraftTitle(post.title || '');
                    setDraftBody(formattedBody);
                    setEditing(true);
                  }}
                  style={{ fontSize: 12, color: token.colorText }}
                >
                  编辑文案
                </Button>
              )}
            </Space>
          </Flex>

          {/* 标题独占一整行，不与右侧按钮抢占宽度 */}
          {post.title ? (
            <div
              style={{
                fontSize: 20,
                fontWeight: 700,
                lineHeight: 1.45,
                color: token.colorText,
                textDecoration: titleHasSpace
                  ? 'underline wavy #ef4444'
                  : undefined,
                wordBreak: 'break-word',
              }}
            >
              {post.title}
            </div>
          ) : (
            <div
              style={{
                fontSize: 19,
                fontWeight: 600,
                lineHeight: 1.45,
                color: token.colorTextQuaternary,
              }}
            >
              待生成种草标题
            </div>
          )}

          {/* 正文阅读区：每段首行缩进 2 字符，段间单换行不空行，无灰底套娃边框 */}
          <Flex
            vertical
            gap={2}
            style={{
              marginTop: 12,
              width: '100%',
            }}
          >
            {bodyBlocks.map((block) => {
              if (block.type === 'paragraph') {
                return (
                  <p
                    key={`p-${block.text}`}
                    style={{
                      margin: 0,
                      textIndent: '2em',
                      fontSize: 15.5,
                      lineHeight: 1.9,
                      color: token.colorText,
                      wordBreak: 'break-word',
                    }}
                  >
                    {renderHighlightedSegment(block.text, wordHits)}
                  </p>
                );
              }
              const blockKey = block.items.map((it) => it.raw).join('|');
              return (
                <Flex key={`b-${blockKey}`} vertical gap={8}>
                  {block.items.map((item) => (
                    <div
                      key={`bi-${item.raw}`}
                      style={{
                        fontSize: 15.5,
                        lineHeight: 1.85,
                        color: token.colorTextSecondary,
                        wordBreak: 'break-word',
                      }}
                    >
                      {item.label ? (
                        <>
                          <span
                            style={{
                              fontWeight: 600,
                              color: token.colorText,
                            }}
                          >
                            · {item.label}｜
                          </span>
                          <span>
                            {renderHighlightedSegment(item.content, wordHits)}
                          </span>
                        </>
                      ) : (
                        <span>
                          · {renderHighlightedSegment(item.content, wordHits)}
                        </span>
                      )}
                    </div>
                  ))}
                </Flex>
              );
            })}
          </Flex>
        </>
      )}

      {/* 极简底部时间与机检元信息条 */}
      {(postDateTs > 0 || post.auditNote) && (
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
          <span>{postDateTs > 0 ? dayjs(postDateTs).format('MM-DD') : ''}</span>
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
