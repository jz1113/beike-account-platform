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

import { MarkdownDocViewer, parseSkillDocument } from './index';

describe('MarkdownDocViewer', () => {
  it('正确剥离 SKILL.md 的 YAML Frontmatter 并提取元信息', () => {
    const raw = `---
name: jd-seed-copywriting
description: >-
  根据商品参数与生成图生成合规标题与正文
---

# 京东种草标题与文案生成技能

## 核心铁律
1. 标题 **12～20 字**。`;

    const parsed = parseSkillDocument(raw, 'SKILL.md');
    expect(parsed.isMarkdown).toBe(true);
    expect(parsed.frontmatterItems).toEqual([
      { key: '技能标识', value: 'jd-seed-copywriting' },
      { key: '触发说明', value: '根据商品参数与生成图生成合规标题与正文' },
    ]);
    expect(parsed.body.trim().startsWith('# 京东种草标题与文案生成技能')).toBe(
      true,
    );
    expect(parsed.renderedMarkdown).not.toContain('---');
  });

  it('将 .py 和 .json 等代码文件自动包装为围栏代码块', () => {
    const py = 'def hello():\n    return "ok"\n';
    const parsedPy = parseSkillDocument(py, 'scripts/jd_copy_lint.py');
    expect(parsedPy.isMarkdown).toBe(false);
    expect(parsedPy.language).toBe('python');
    expect(parsedPy.renderedMarkdown).toContain('```python');
    expect(parsedPy.renderedMarkdown).toContain('def hello():');

    const jsonDoc = '{"a": 1}';
    const parsedJson = parseSkillDocument(
      jsonDoc,
      'resources/jd_banned_lexicon.json',
    );
    expect(parsedJson.language).toBe('json');
    expect(parsedJson.renderedMarkdown).toContain('```json');
  });

  it('preview 模式渲染 YAML 摘要条并传递正文给 XMarkdown，raw 模式输出 pre 源码', () => {
    const md = `---
name: demo-skill
description: 测试触发条件
---

# 接入概览

| 配置项 | 说明 |
| :--- | :--- |
| 标题字数 | \`12~20\` 字 |
`;
    const previewHtml = renderToStaticMarkup(
      <MarkdownDocViewer content={md} filePath="SKILL.md" viewMode="preview" />,
    );
    expect(previewHtml).toContain('data-testid="x-markdown"');
    expect(previewHtml).toContain('技能标识');
    expect(previewHtml).toContain('demo-skill');
    expect(previewHtml).toContain('触发说明');
    expect(previewHtml).toContain('测试触发条件');
    expect(previewHtml).toContain('接入概览');
    expect(previewHtml).not.toContain('name: demo-skill');

    const rawHtml = renderToStaticMarkup(
      <MarkdownDocViewer content={md} filePath="SKILL.md" viewMode="raw" />,
    );
    expect(rawHtml).toContain('<pre');
    expect(rawHtml).toContain('name: demo-skill');
    expect(rawHtml).not.toContain('data-testid="x-markdown"');
  });
});
