import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';

vi.mock('antd', async () => {
  const actual = await vi.importActual<typeof import('antd')>('antd');
  return {
    ...actual,
    Modal: ({
      open,
      title,
      footer,
      children,
    }: {
      open?: boolean;
      title?: React.ReactNode;
      footer?: React.ReactNode;
      children?: React.ReactNode;
    }) =>
      open ? (
        <div data-testid="mock-modal">
          <div data-testid="modal-title">{title}</div>
          <div data-testid="modal-body">{children}</div>
          <div data-testid="modal-footer">{footer}</div>
        </div>
      ) : null,
  };
});

import { JdPersonaMultiviewModal } from './JdPersonaMultiviewModal';

function renderModalContent(
  props: React.ComponentProps<typeof JdPersonaMultiviewModal>,
): string {
  return renderToStaticMarkup(<JdPersonaMultiviewModal {...props} />);
}

describe('JdPersonaMultiviewModal', () => {
  it('纯文本素人骨相档案（multiviewPromptCn 为空）正确渲染骨相字段且不显示 Empty', () => {
    const html = renderModalContent({
      open: true,
      title: '24岁东亚女性素人',
      genderLabel: '女',
      ageLabel: '青年成人 (24岁)',
      hair: '微卷中长碎发，耳侧自然碎发',
      faceBone: '鹅蛋脸型，下颌线柔和清晰',
      skinTexture: '自然原生暖皮肌理，带微弱户外日光红润',
      vibeKeywords: ['清爽松弛', '真实路人感'],
      distilledAppearanceCn: '24岁东亚女性素人，鹅蛋脸型配自然碎发，清爽淡颜。',
      expressionManagement: '嘴角微扬松弛浅笑，视线自然望向侧前方景物',
      microActionRules: '行进间轻扶背包肩带或自然整理风衣领口',
      promptOnly: true,
      onClose: vi.fn(),
    });

    expect(html).toContain('虚拟素人骨相与神态档案（纯文本 · 零真人照片）');
    expect(html).toContain(
      '机制：Stage A 实景首镜纯文本骨相定妆 -&gt; Stage B 自动裁取首镜 3:4 头肩特写锁脸（已废除 1×4 白底棚拍板）',
    );
    expect(html).toContain('一键复制素人骨相锚点');
    expect(html).toContain('纯文本入词');
    expect(html).toContain('实拍提炼骨相/肤质：');
    expect(html).toContain('骨相特征：');
    expect(html).toContain('皮肤质感：');
    expect(html).toContain('自然发型：');
    expect(html).toContain('气质氛围：');
    expect(html).toContain('清爽松弛 · 真实路人感');
    expect(html).toContain('表情管理规范：');
    expect(html).toContain('肢体微动作规范：');
    expect(html).not.toContain('ant-empty');
    expect(html).not.toContain('历史自定义设定板补充文本');
    expect(html).not.toContain('人物三视图设定板提示词');
    expect(html).not.toContain('完整中文人物三视图绘图提示词 TXT');
  });

  it('仅含表情或微动作文本时同样不显示 Empty', () => {
    const html = renderModalContent({
      open: true,
      expressionManagement: '垂眸专注看手中装备细节，不盯镜头',
      onClose: vi.fn(),
    });
    expect(html).toContain('一键复制素人骨相锚点');
    expect(html).toContain('垂眸专注看手中装备细节，不盯镜头');
    expect(html).not.toContain('ant-empty');
  });

  it('仅当历史自定义卡确有非空 multiviewPromptCn 时才展示折叠补充文本', () => {
    const collapsedHtml = renderModalContent({
      open: true,
      distilledAppearanceCn: '26岁东亚男性素人，立体下颌线',
      multiviewPromptCn: '历史自定义补充描述文本内容',
      multiviewPromptFile: 'cards/personas/legacy_p1.txt',
      onClose: vi.fn(),
    });
    expect(collapsedHtml).toContain('历史自定义设定板补充文本（兼容留存）');
    expect(collapsedHtml).not.toContain('ant-empty');

    const expandedHtml = renderModalContent({
      open: true,
      multiviewPromptCn: '历史自定义补充描述文本内容',
      multiviewPromptFile: 'cards/personas/legacy_p1.txt',
      onClose: vi.fn(),
    });
    expect(expandedHtml).toContain('历史自定义设定板补充文本（兼容留存）');
    expect(expandedHtml).toContain('历史自定义补充描述文本内容');
    expect(expandedHtml).toContain('cards/personas/legacy_p1.txt');
    expect(expandedHtml).not.toContain('ant-empty');
  });

  it('全部文本字段均为空时才降级展示 Empty', () => {
    const html = renderModalContent({
      open: true,
      onClose: vi.fn(),
    });
    expect(html).toContain('ant-empty');
    expect(html).toContain('当前素人档案尚未同步骨相与神态规范文本');
  });
});
