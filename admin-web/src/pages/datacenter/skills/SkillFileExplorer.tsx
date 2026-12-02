import {
  CodeOutlined,
  CopyOutlined,
  DownloadOutlined,
  DownOutlined,
  FileMarkdownOutlined,
  FileTextOutlined,
  FolderOpenOutlined,
  FolderOutlined,
  RightOutlined,
  SearchOutlined,
} from '@ant-design/icons';
import {
  Button,
  Empty,
  Flex,
  Input,
  Segmented,
  Space,
  Spin,
  Tag,
  Typography,
} from 'antd';
import React, { useEffect, useMemo, useState } from 'react';
import {
  type DocViewMode,
  MarkdownDocViewer,
} from '@/components/MarkdownDocViewer';

const { Text } = Typography;

export interface SkillExplorerFileItem {
  path: string;
  size?: number;
}

export interface SkillTreeFolderNode {
  type: 'folder';
  name: string;
  path: string;
  fileCount: number;
  children: SkillTreeNode[];
}

export interface SkillTreeFileNode {
  type: 'file';
  name: string;
  path: string;
  size?: number;
  isMainSkill: boolean;
}

export type SkillTreeNode = SkillTreeFolderNode | SkillTreeFileNode;

const CODE_EXTENSIONS = new Set([
  '.py',
  '.js',
  '.mjs',
  '.cjs',
  '.ts',
  '.tsx',
  '.jsx',
  '.sh',
  '.zsh',
  '.go',
  '.json',
  '.yaml',
  '.yml',
  '.toml',
  '.sql',
  '.css',
  '.html',
  '.xml',
]);

const MARKDOWN_EXTENSIONS = new Set(['.md', '.markdown', '.mdx']);

/**
 * 将字节数格式化为人类可读体积字符串。
 */
export function formatSkillBytes(size?: number): string {
  if (!size || size <= 0) return '0 B';
  if (size < 1024) return `${size} B`;
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`;
  return `${(size / (1024 * 1024)).toFixed(2)} MB`;
}

function normalizePath(raw: string): string {
  return raw
    .replace(/\\/g, '/')
    .replace(/^\/+|\/+$/g, '')
    .replace(/\/{2,}/g, '/');
}

function getFileExt(name: string): string {
  const dot = name.lastIndexOf('.');
  return dot >= 0 ? name.slice(dot).toLowerCase() : '';
}

function renderFileIcon(name: string): React.ReactNode {
  const ext = getFileExt(name);
  if (MARKDOWN_EXTENSIONS.has(ext)) {
    return (
      <FileMarkdownOutlined
        style={{ color: 'var(--ant-blue-6)', flexShrink: 0 }}
      />
    );
  }
  if (CODE_EXTENSIONS.has(ext)) {
    return (
      <CodeOutlined style={{ color: 'var(--ant-purple-6)', flexShrink: 0 }} />
    );
  }
  return (
    <FileTextOutlined
      style={{ color: 'var(--ant-color-text-secondary)', flexShrink: 0 }}
    />
  );
}

interface MutableFolderBuilder {
  name: string;
  path: string;
  folders: Map<string, MutableFolderBuilder>;
  files: SkillTreeFileNode[];
}

function sortTreeNodes(builder: MutableFolderBuilder): SkillTreeNode[] {
  const folderNodes: SkillTreeFolderNode[] = Array.from(
    builder.folders.values(),
  )
    .sort((a, b) => a.name.localeCompare(b.name))
    .map((sub) => {
      const children = sortTreeNodes(sub);
      const fileCount = children.reduce(
        (acc, node) => acc + (node.type === 'folder' ? node.fileCount : 1),
        0,
      );
      return {
        type: 'folder',
        name: sub.name,
        path: sub.path,
        fileCount,
        children,
      };
    });

  const sortedFiles = [...builder.files].sort((a, b) => {
    if (a.isMainSkill !== b.isMainSkill) {
      return a.isMainSkill ? -1 : 1;
    }
    return a.name.localeCompare(b.name);
  });

  if (builder.path === '') {
    const mainFiles = sortedFiles.filter((f) => f.isMainSkill);
    const otherFiles = sortedFiles.filter((f) => !f.isMainSkill);
    return [...mainFiles, ...folderNodes, ...otherFiles];
  }

  return [...folderNodes, ...sortedFiles];
}

/**
 * 将技能包扁平文件列表构建为多层级目录树：
 * 根目录 `SKILL.md` 置顶，随后为按字母序排列的文件夹与其余文件。
 */
export function buildSkillFileTree(
  files: SkillExplorerFileItem[],
): SkillTreeNode[] {
  const root: MutableFolderBuilder = {
    name: '',
    path: '',
    folders: new Map(),
    files: [],
  };

  for (const item of files) {
    const norm = normalizePath(item.path);
    if (!norm) continue;
    const segments = norm.split('/').filter(Boolean);
    if (segments.length === 0) continue;

    let current = root;
    for (let i = 0; i < segments.length - 1; i++) {
      const folderName = segments[i];
      const folderPath = current.path
        ? `${current.path}/${folderName}`
        : folderName;
      let next = current.folders.get(folderName);
      if (!next) {
        next = {
          name: folderName,
          path: folderPath,
          folders: new Map(),
          files: [],
        };
        current.folders.set(folderName, next);
      }
      current = next;
    }

    const fileName = segments[segments.length - 1];
    const isMainSkill =
      segments.length === 1 && fileName.toLowerCase() === 'skill.md';
    current.files.push({
      type: 'file',
      name: fileName,
      path: norm,
      size: item.size,
      isMainSkill,
    });
  }

  return sortTreeNodes(root);
}

/**
 * 递归收集树内所有文件夹路径，用于默认展开目录树。
 */
export function collectFolderPaths(nodes: SkillTreeNode[]): string[] {
  const paths: string[] = [];
  for (const node of nodes) {
    if (node.type === 'folder') {
      paths.push(node.path);
      paths.push(...collectFolderPaths(node.children));
    }
  }
  return paths;
}

export interface SkillFileExplorerProps {
  files: SkillExplorerFileItem[];
  activePath: string;
  onSelectPath: (path: string) => void;
  content?: string;
  loading?: boolean;
  error?: boolean;
  binary?: boolean;
  binarySize?: number;
  viewMode: DocViewMode;
  onViewModeChange: (mode: DocViewMode) => void;
  onCopy: () => void;
  onDownload: () => void;
  emptyText?: string;
}

export const SkillFileExplorer: React.FC<SkillFileExplorerProps> = ({
  files,
  activePath,
  onSelectPath,
  content,
  loading = false,
  error = false,
  binary = false,
  binarySize = 0,
  viewMode,
  onViewModeChange,
  onCopy,
  onDownload,
  emptyText,
}) => {
  const [filterKeyword, setFilterKeyword] = useState('');

  const normalizedFiles = useMemo(
    () =>
      files
        .map((item) => ({
          path: normalizePath(item.path),
          size: item.size,
        }))
        .filter((item) => Boolean(item.path)),
    [files],
  );

  const filteredFiles = useMemo(() => {
    const q = filterKeyword.trim().toLowerCase();
    if (!q) return normalizedFiles;
    return normalizedFiles.filter((item) =>
      item.path.toLowerCase().includes(q),
    );
  }, [normalizedFiles, filterKeyword]);

  const tree = useMemo(
    () => buildSkillFileTree(filteredFiles),
    [filteredFiles],
  );

  const allFolderPaths = useMemo(() => collectFolderPaths(tree), [tree]);
  const treeSignature = useMemo(
    () => allFolderPaths.join('|'),
    [allFolderPaths],
  );

  const [expandedFolders, setExpandedFolders] = useState<Set<string>>(
    () => new Set(allFolderPaths),
  );

  useEffect(() => {
    setExpandedFolders(new Set(allFolderPaths));
  }, [treeSignature]);

  const toggleFolder = (folderPath: string) => {
    setExpandedFolders((prev) => {
      const next = new Set(prev);
      if (next.has(folderPath)) {
        next.delete(folderPath);
      } else {
        next.add(folderPath);
      }
      return next;
    });
  };

  const totalSize = useMemo(
    () => normalizedFiles.reduce((acc, item) => acc + (item.size || 0), 0),
    [normalizedFiles],
  );

  const normalizedActivePath = normalizePath(activePath);
  const activeFileItem = normalizedFiles.find(
    (item) => item.path === normalizedActivePath,
  );
  const activeParts = (normalizedActivePath || 'SKILL.md').split('/');
  const activeFileName = activeParts[activeParts.length - 1] || 'SKILL.md';
  const activeDirPrefix =
    activeParts.length > 1 ? activeParts.slice(0, -1).join(' / ') : '';
  const activeIsMainSkill =
    activeParts.length === 1 && activeFileName.toLowerCase() === 'skill.md';

  const renderTreeNodes = (nodes: SkillTreeNode[], depth: number) =>
    nodes.map((node) => {
      if (node.type === 'folder') {
        const expanded = filterKeyword.trim()
          ? true
          : expandedFolders.has(node.path);
        return (
          <div key={`folder:${node.path}`}>
            <button
              type="button"
              onClick={() => toggleFolder(node.path)}
              aria-expanded={expanded}
              title={node.path}
              style={{
                width: '100%',
                display: 'flex',
                alignItems: 'center',
                gap: 6,
                padding: '6px 10px',
                paddingLeft: 10 + depth * 16,
                border: 'none',
                borderRadius: 8,
                background: 'transparent',
                color: 'var(--ant-color-text-secondary)',
                cursor: 'pointer',
                fontSize: 12.5,
                textAlign: 'left',
              }}
            >
              <span
                style={{
                  fontSize: 10,
                  width: 12,
                  display: 'inline-flex',
                  justifyContent: 'center',
                  flexShrink: 0,
                }}
              >
                {expanded ? <DownOutlined /> : <RightOutlined />}
              </span>
              {expanded ? (
                <FolderOpenOutlined
                  style={{
                    color: 'var(--ant-amber-6, #d97706)',
                    flexShrink: 0,
                  }}
                />
              ) : (
                <FolderOutlined
                  style={{
                    color: 'var(--ant-amber-6, #d97706)',
                    flexShrink: 0,
                  }}
                />
              )}
              <span
                style={{
                  flex: 1,
                  minWidth: 0,
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                  fontWeight: 500,
                }}
              >
                {node.name}
              </span>
              <Text type="secondary" style={{ fontSize: 11, flexShrink: 0 }}>
                {node.fileCount}
              </Text>
            </button>
            {expanded && <div>{renderTreeNodes(node.children, depth + 1)}</div>}
          </div>
        );
      }

      const selected = node.path === normalizedActivePath;
      return (
        <button
          type="button"
          key={`file:${node.path}`}
          onClick={() => onSelectPath(node.path)}
          aria-pressed={selected}
          title={
            node.size
              ? `${node.path} (${formatSkillBytes(node.size)})`
              : node.path
          }
          style={{
            width: '100%',
            display: 'flex',
            alignItems: 'center',
            gap: 7,
            padding: '6px 10px',
            paddingLeft: 10 + depth * 16 + (depth > 0 ? 14 : 0),
            marginBottom: 2,
            border: 'none',
            borderRadius: 8,
            background: selected
              ? 'var(--ant-control-item-bg-active)'
              : 'transparent',
            color: selected
              ? 'var(--ant-color-primary)'
              : 'var(--ant-color-text)',
            fontWeight: selected ? 600 : 400,
            cursor: 'pointer',
            fontSize: 12.5,
            textAlign: 'left',
          }}
        >
          {renderFileIcon(node.name)}
          <span
            style={{
              flex: 1,
              minWidth: 0,
              overflow: 'hidden',
              textOverflow: 'ellipsis',
              whiteSpace: 'nowrap',
            }}
          >
            {node.name}
          </span>
          {node.isMainSkill && (
            <Tag
              color="blue"
              style={{
                margin: 0,
                fontSize: 10,
                lineHeight: '16px',
                paddingInline: 5,
                flexShrink: 0,
              }}
            >
              主指令
            </Tag>
          )}
        </button>
      );
    });

  return (
    <div
      style={{
        flex: 1,
        minHeight: 0,
        display: 'flex',
        borderRadius: 12,
        border: '1px solid var(--ant-color-border-secondary)',
        overflow: 'hidden',
        background: 'var(--ant-color-bg-container)',
      }}
    >
      <aside
        aria-label="技能文件目录"
        style={{
          width: 248,
          flexShrink: 0,
          borderRight: '1px solid var(--ant-color-border-secondary)',
          background: 'var(--ant-color-fill-quaternary)',
          display: 'flex',
          flexDirection: 'column',
          minHeight: 0,
        }}
      >
        <Flex
          align="center"
          justify="space-between"
          style={{
            height: 42,
            padding: '0 12px',
            borderBottom: '1px solid var(--ant-color-border-secondary)',
            flexShrink: 0,
          }}
        >
          <Space size={6}>
            <FolderOpenOutlined
              style={{ color: 'var(--ant-color-text-secondary)' }}
            />
            <Text strong style={{ fontSize: 12.5 }}>
              文件目录
            </Text>
          </Space>
          <Text type="secondary" style={{ fontSize: 11.5 }}>
            {normalizedFiles.length} 个文件
            {totalSize > 0 ? ` · ${formatSkillBytes(totalSize)}` : ''}
          </Text>
        </Flex>

        {normalizedFiles.length > 8 && (
          <div
            style={{
              padding: '8px 8px 4px',
              flexShrink: 0,
            }}
          >
            <Input
              size="small"
              allowClear
              prefix={
                <SearchOutlined
                  style={{ color: 'var(--ant-color-text-quaternary)' }}
                />
              }
              placeholder="过滤文件名"
              value={filterKeyword}
              onChange={(e) => setFilterKeyword(e.target.value)}
            />
          </div>
        )}

        <div
          style={{
            flex: 1,
            minHeight: 0,
            overflowY: 'auto',
            padding: '8px 6px',
          }}
        >
          {tree.length > 0 ? (
            renderTreeNodes(tree, 0)
          ) : (
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description="无匹配文件"
              style={{ marginBlock: 24 }}
            />
          )}
        </div>
      </aside>

      <section
        aria-label="文件内容预览"
        style={{
          flex: 1,
          minWidth: 0,
          minHeight: 0,
          display: 'flex',
          flexDirection: 'column',
        }}
      >
        <Flex
          align="center"
          justify="space-between"
          gap={12}
          style={{
            height: 42,
            padding: '0 16px',
            borderBottom: '1px solid var(--ant-color-border-secondary)',
            background: 'var(--ant-color-bg-container)',
            flexShrink: 0,
          }}
        >
          <Flex
            align="center"
            gap={8}
            style={{ flex: 1, minWidth: 0, overflow: 'hidden' }}
          >
            {renderFileIcon(activeFileName)}
            <div
              title={normalizedActivePath || 'SKILL.md'}
              style={{
                minWidth: 0,
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                whiteSpace: 'nowrap',
                fontSize: 13,
              }}
            >
              {activeDirPrefix && (
                <Text type="secondary" style={{ fontSize: 12.5 }}>
                  {activeDirPrefix} /{' '}
                </Text>
              )}
              <Text strong style={{ fontSize: 13 }}>
                {activeFileName}
              </Text>
            </div>
            {activeIsMainSkill && (
              <Tag color="blue" style={{ margin: 0, flexShrink: 0 }}>
                主指令
              </Tag>
            )}
            {activeFileItem?.size ? (
              <Text type="secondary" style={{ fontSize: 11.5, flexShrink: 0 }}>
                {formatSkillBytes(activeFileItem.size)}
              </Text>
            ) : null}
          </Flex>

          <Space size={8} style={{ flexShrink: 0 }}>
            <Segmented<DocViewMode>
              size="small"
              value={viewMode}
              disabled={binary}
              onChange={onViewModeChange}
              options={[
                { label: '预览', value: 'preview' },
                { label: '源码', value: 'raw' },
              ]}
            />
            <Button
              size="small"
              icon={<CopyOutlined />}
              disabled={!content || error || binary}
              onClick={onCopy}
            >
              复制
            </Button>
            <Button
              size="small"
              icon={<DownloadOutlined />}
              disabled={!content || error || binary}
              onClick={onDownload}
            >
              下载
            </Button>
          </Space>
        </Flex>

        <div
          style={{
            flex: 1,
            minHeight: 0,
            overflowY: 'auto',
            padding: '20px 24px',
          }}
        >
          {loading ? (
            <Flex justify="center" align="center" style={{ padding: 64 }}>
              <Spin />
            </Flex>
          ) : error ? (
            <Empty description="读取当前文件失败，请重新选择或刷新。" />
          ) : binary ? (
            <Empty
              description={`二进制文件（大小 ${formatSkillBytes(binarySize)}），暂不支持在线排版预览，请下载查看。`}
            />
          ) : (
            <MarkdownDocViewer
              content={content}
              filePath={normalizedActivePath || 'SKILL.md'}
              viewMode={viewMode}
              emptyText={emptyText}
            />
          )}
        </div>
      </section>
    </div>
  );
};
