import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';

vi.mock('@ant-design/x-markdown', () => ({
  XMarkdown: ({
    content,
    className,
  }: {
    content?: string;
    className?: string;
  }) => (
    <div data-testid="x-markdown" className={className}>
      {content}
    </div>
  ),
}));

import {
  buildSkillFileTree,
  collectFolderPaths,
  SkillFileExplorer,
} from './SkillFileExplorer';

describe('SkillFileExplorer', () => {
  it('将 SKILL.md 置顶并正确按目录树分组与统计文件数', () => {
    const tree = buildSkillFileTree([
      { path: 'scripts/jd_copy_lint.py', size: 33612 },
      { path: 'references/category-copy-playbook.md', size: 11436 },
      { path: 'references/banned-words-and-compliance.md', size: 7976 },
      { path: 'SKILL.md', size: 8340 },
      { path: 'resources/jd_banned_lexicon.json', size: 18063 },
    ]);

    expect(tree.map((node) => node.name)).toEqual([
      'SKILL.md',
      'references',
      'resources',
      'scripts',
    ]);
    expect(tree[0]).toMatchObject({
      type: 'file',
      path: 'SKILL.md',
      isMainSkill: true,
    });
    expect(tree[1]).toMatchObject({
      type: 'folder',
      path: 'references',
      fileCount: 2,
    });
    expect(collectFolderPaths(tree)).toEqual([
      'references',
      'resources',
      'scripts',
    ]);
  });

  it('同时渲染左侧目录树文件夹结构与右侧选中文件内容', () => {
    const html = renderToStaticMarkup(
      <SkillFileExplorer
        files={[
          { path: 'SKILL.md', size: 8340 },
          { path: 'references/banned-words-and-compliance.md', size: 7976 },
          { path: 'scripts/jd_copy_lint.py', size: 33612 },
        ]}
        activePath="references/banned-words-and-compliance.md"
        onSelectPath={() => {}}
        content={'# 合规规范\n\n禁用夸大医疗功效表述。'}
        viewMode="preview"
        onViewModeChange={() => {}}
        onCopy={() => {}}
        onDownload={() => {}}
      />,
    );

    expect(html).toContain('文件目录');
    expect(html).toContain('references');
    expect(html).toContain('scripts');
    expect(html).toContain('banned-words-and-compliance.md');
    expect(html).toContain('jd_copy_lint.py');
    expect(html).toContain('主指令');
    expect(html).toContain('禁用夸大医疗功效表述。');
  });
});
