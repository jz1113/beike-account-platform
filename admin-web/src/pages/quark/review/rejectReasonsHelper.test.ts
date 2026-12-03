import { describe, expect, it } from 'vitest';
import {
  createDraftReasonItems,
  DEFAULT_REJECTION_OPTIONS,
  reconcileSelectedReasons,
  validateSingleRejectReason,
} from './rejectReasonsHelper';

describe('rejectReasonsHelper', () => {
  it('validateSingleRejectReason 拦截空白、分号、超长与重名', () => {
    expect(
      validateSingleRejectReason('   ', DEFAULT_REJECTION_OPTIONS),
    ).toEqual({ ok: false, error: '请输入快捷驳回原因' });

    expect(
      validateSingleRejectReason('粉丝数低；作品少', DEFAULT_REJECTION_OPTIONS),
    ).toEqual({
      ok: false,
      error: '单条快捷驳回原因不能包含分号（；/;），多条请分别添加',
    });

    expect(
      validateSingleRejectReason('a;b', DEFAULT_REJECTION_OPTIONS),
    ).toEqual({
      ok: false,
      error: '单条快捷驳回原因不能包含分号（；/;），多条请分别添加',
    });

    expect(
      validateSingleRejectReason('x'.repeat(41), DEFAULT_REJECTION_OPTIONS),
    ).toEqual({
      ok: false,
      error: '单条快捷驳回原因最多 40 个字',
    });

    expect(
      validateSingleRejectReason(
        '  粉丝数不符合要求 ',
        DEFAULT_REJECTION_OPTIONS,
      ),
    ).toEqual({
      ok: false,
      error: '已存在相同的快捷驳回原因',
    });

    expect(
      validateSingleRejectReason('  近期断更严重  ', DEFAULT_REJECTION_OPTIONS),
    ).toEqual({
      ok: true,
      value: '近期断更严重',
    });
  });

  it('reconcileSelectedReasons 自动映射重命名并剔除已删除项', () => {
    const draftItems = createDraftReasonItems([
      '粉丝数不符合要求',
      '作品数不符合要求',
      '账号资料不完整',
    ]);
    // 模拟：第一项修改文案，第三项被删除，新增第四项
    const editedItems = [
      { ...draftItems[0], text: '粉丝量未达准入线' },
      draftItems[1],
      { id: 'new-1', text: '近期断更严重' },
    ];
    const finalReasons = editedItems.map((it) => it.text);

    const nextSelected = reconcileSelectedReasons(
      ['粉丝数不符合要求', '账号资料不完整'],
      editedItems,
      finalReasons,
    );
    expect(nextSelected).toEqual(['粉丝量未达准入线']);
  });
});
