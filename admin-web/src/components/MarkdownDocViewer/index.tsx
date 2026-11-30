import { XMarkdown } from '@ant-design/x-markdown';
import { Empty } from 'antd';
import { createStyles } from 'antd-style';
import React, { useMemo } from 'react';

export type DocViewMode = 'preview' | 'raw';

export interface FrontmatterItem {
  key: string;
  value: string;
}

export interface ParsedSkillDocument {
  isMarkdown: boolean;
  language: string;
  frontmatterItems: FrontmatterItem[];
  body: string;
  renderedMarkdown: string;
}

const CODE_LANG_BY_EXT: Record<string, string> = {
  '.py': 'python',
  '.json': 'json',
  '.js': 'javascript',
  '.mjs': 'javascript',
  '.cjs': 'javascript',
  '.ts': 'typescript',
  '.tsx': 'tsx',
  '.jsx': 'jsx',
  '.sh': 'bash',
  '.zsh': 'bash',
  '.yaml': 'yaml',
  '.yml': 'yaml',
  '.go': 'go',
  '.sql': 'sql',
  '.css': 'css',
  '.html': 'html',
  '.xml': 'xml',
  '.toml': 'toml',
  '.txt': 'text',
};

const FRONTMATTER_LABEL_MAP: Record<string, string> = {
  name: '技能标识',
  description: '触发说明',
  version: '版本',
  author: '作者',
};

function getFileExtension(filePath?: string): string {
  if (!filePath) return '';
  const clean = filePath.split(/[?#]/)[0].trim().toLowerCase();
  const lastSlash = clean.lastIndexOf('/');
  const base = lastSlash >= 0 ? clean.slice(lastSlash + 1) : clean;
  const dot = base.lastIndexOf('.');
  return dot >= 0 ? base.slice(dot) : '';
}

function buildSafeCodeFence(content: string, language: string): string {
  let maxBackticks = 2;
  const matches = content.match(/`+/g);
  if (matches) {
    for (const m of matches) {
      if (m.length > maxBackticks) {
        maxBackticks = m.length;
      }
    }
  }
  const fence = '`'.repeat(maxBackticks + 1);
  return `${fence}${language}\n${content}\n${fence}`;
}

function parseFrontmatterLines(rawBlock: string): FrontmatterItem[] {
  const items: FrontmatterItem[] = [];
  const lines = rawBlock.split(/\r?\n/);
  let currentKey = '';
  let currentParts: string[] = [];

  const flush = () => {
    if (!currentKey) return;
    const joined = currentParts
      .join(' ')
      .replace(/\s+/g, ' ')
      .trim()
      .replace(/^["']|["']$/g, '');
    if (joined) {
      items.push({
        key: FRONTMATTER_LABEL_MAP[currentKey.toLowerCase()] || currentKey,
        value: joined,
      });
    }
    currentKey = '';
    currentParts = [];
  };

  for (const line of lines) {
    const kvMatch = line.match(/^([A-Za-z0-9_-]+)\s*:\s*(.*)$/);
    if (kvMatch && !/^\s/.test(line)) {
      flush();
      currentKey = kvMatch[1].trim();
      const val = kvMatch[2].trim();
      if (val !== '>-' && val !== '>' && val !== '|' && val !== '|-') {
        currentParts.push(val);
      }
    } else if (currentKey && /^\s+/.test(line)) {
      const trimmed = line.trim();
      if (trimmed) {
        currentParts.push(trimmed);
      }
    }
  }
  flush();
  return items;
}

/**
 * 解析技能/文档原文：剥离 Markdown 顶部 YAML Frontmatter，或将脚本/JSON 自动包装为安全代码块。
 */
export function parseSkillDocument(
  rawContent: string,
  filePath?: string,
): ParsedSkillDocument {
  const content = rawContent ?? '';
  const ext = getFileExtension(filePath);
  const isMarkdown =
    ext === '' || ext === '.md' || ext === '.markdown' || ext === '.mdx';

  if (!isMarkdown) {
    const language = CODE_LANG_BY_EXT[ext] || 'text';
    return {
      isMarkdown: false,
      language,
      frontmatterItems: [],
      body: content,
      renderedMarkdown: content.trim()
        ? buildSafeCodeFence(content, language)
        : '',
    };
  }

  const fmMatch = content.match(/^---\r?\n([\s\S]*?)\r?\n---\r?\n?/);
  let frontmatterItems: FrontmatterItem[] = [];
  let body = content;
  if (fmMatch) {
    frontmatterItems = parseFrontmatterLines(fmMatch[1]);
    body = content.slice(fmMatch[0].length);
  }

  return {
    isMarkdown: true,
    language: 'markdown',
    frontmatterItems,
    body,
    renderedMarkdown: body.trim(),
  };
}

/**
 * 触发浏览器下载纯文本内容为本地文件。
 */
export function downloadTextAsFile(content: string, filename: string): void {
  const blob = new Blob([content], { type: 'text/plain;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  setTimeout(() => {
    URL.revokeObjectURL(url);
  }, 1000);
}

const useStyles = createStyles(() => ({
  metaBanner: {
    margin: '0 0 18px',
    padding: '10px 14px',
    borderRadius: 8,
    background: 'var(--ant-color-fill-tertiary)',
    border: '1px solid var(--ant-color-border-secondary)',
    color: 'var(--ant-color-text-secondary)',
    fontSize: 13,
    lineHeight: 1.65,
  },
  metaRow: {
    display: 'flex',
    flexWrap: 'wrap',
    gap: '6px 14px',
    alignItems: 'baseline',
  },
  metaBadge: {
    display: 'inline-block',
    fontFamily:
      'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
    fontSize: 12,
    padding: '1px 6px',
    borderRadius: 4,
    background: 'var(--ant-color-fill-secondary)',
    color: 'var(--ant-color-text-heading)',
    border: '1px solid var(--ant-color-border-secondary)',
    marginRight: 6,
  },
  rawBox: {
    margin: 0,
    padding: '14px 16px',
    borderRadius: 8,
    background: 'var(--ant-color-fill-tertiary)',
    border: '1px solid var(--ant-color-border-secondary)',
    color: 'var(--ant-color-text)',
    fontFamily:
      'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
    fontSize: 12.5,
    lineHeight: 1.65,
    whiteSpace: 'pre-wrap',
    wordBreak: 'break-word',
    overflowX: 'auto',
  },
  docBody: {
    color: 'var(--ant-color-text)',
    fontSize: 14,
    lineHeight: 1.7,
    wordBreak: 'break-word',
    '& h1': {
      fontSize: 22,
      fontWeight: 700,
      lineHeight: 1.4,
      margin: '0 0 14px',
      color: 'var(--ant-color-text-heading)',
    },
    '& h2': {
      fontSize: 17,
      fontWeight: 600,
      lineHeight: 1.5,
      margin: '26px 0 12px',
      paddingBottom: 8,
      borderBottom: '1px solid var(--ant-color-border-secondary)',
      color: 'var(--ant-color-text-heading)',
    },
    '& h3': {
      fontSize: 15,
      fontWeight: 600,
      margin: '18px 0 10px',
      color: 'var(--ant-color-text-heading)',
    },
    '& h4': {
      fontSize: 14,
      fontWeight: 600,
      margin: '14px 0 8px',
      color: 'var(--ant-color-text-heading)',
    },
    '& p': {
      margin: '0 0 12px',
    },
    '& blockquote': {
      margin: '0 0 18px',
      padding: '10px 14px',
      borderLeft: '3px solid var(--ant-color-border)',
      background: 'var(--ant-color-fill-tertiary)',
      borderRadius: '0 6px 6px 0',
      color: 'var(--ant-color-text-secondary)',
      fontSize: 13,
      '& p:last-child': {
        marginBottom: 0,
      },
    },
    '& table': {
      width: '100%',
      borderCollapse: 'collapse',
      margin: '8px 0 20px',
      fontSize: 13.5,
      display: 'block',
      overflowX: 'auto',
    },
    '& th': {
      textAlign: 'left',
      fontWeight: 600,
      color: 'var(--ant-color-text-heading)',
      padding: '10px 12px',
      borderBottom: '1.5px solid var(--ant-color-border)',
      background: 'transparent',
      whiteSpace: 'nowrap',
    },
    '& td': {
      padding: '10px 12px',
      borderBottom: '1px solid var(--ant-color-border-secondary)',
      verticalAlign: 'top',
      color: 'var(--ant-color-text)',
    },
    '& ul, & ol': {
      paddingLeft: 22,
      margin: '0 0 14px',
    },
    '& li': {
      marginBottom: 6,
    },
    '& code': {
      fontFamily:
        'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
      fontSize: 12.5,
      padding: '2px 6px',
      borderRadius: 4,
      background: 'var(--ant-color-fill-secondary)',
      color: 'var(--ant-color-text-heading)',
      border: '1px solid var(--ant-color-border-secondary)',
    },
    '& pre': {
      margin: '8px 0 18px',
      padding: '14px 16px',
      borderRadius: 8,
      background: 'var(--ant-color-fill-tertiary)',
      border: '1px solid var(--ant-color-border-secondary)',
      overflowX: 'auto',
    },
    '& pre code': {
      background: 'transparent',
      border: 'none',
      padding: 0,
      fontSize: 12.5,
      lineHeight: 1.65,
      color: 'var(--ant-color-text)',
      whiteSpace: 'pre-wrap',
      wordBreak: 'break-word',
    },
    '& hr': {
      border: 0,
      borderTop: '1px solid var(--ant-color-border-secondary)',
      margin: '20px 0',
    },
  },
}));

export interface MarkdownDocViewerProps {
  content?: string;
  filePath?: string;
  viewMode?: DocViewMode;
  emptyText?: string;
}

export const MarkdownDocViewer: React.FC<MarkdownDocViewerProps> = ({
  content,
  filePath,
  viewMode = 'preview',
  emptyText = '暂无文档内容',
}) => {
  const { styles } = useStyles();
  const parsed = useMemo(
    () => parseSkillDocument(content || '', filePath),
    [content, filePath],
  );

  if (!content?.trim()) {
    return <Empty description={emptyText} style={{ padding: '40px 0' }} />;
  }

  if (viewMode === 'raw') {
    return <pre className={styles.rawBox}>{content}</pre>;
  }

  return (
    <div>
      {parsed.frontmatterItems.length > 0 && (
        <div className={styles.metaBanner}>
          <div className={styles.metaRow}>
            {parsed.frontmatterItems.map((item) => (
              <span key={`${item.key}-${item.value}`}>
                <span className={styles.metaBadge}>{item.key}</span>
                <span>{item.value}</span>
              </span>
            ))}
          </div>
        </div>
      )}
      {parsed.renderedMarkdown ? (
        <XMarkdown
          disableDefaultStyles
          className={styles.docBody}
          content={parsed.renderedMarkdown}
        />
      ) : (
        <Empty description={emptyText} />
      )}
    </div>
  );
};

export default MarkdownDocViewer;
