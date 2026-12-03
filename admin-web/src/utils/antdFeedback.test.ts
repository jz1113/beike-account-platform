import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  type AntdFeedbackInstance,
  bindAntdFeedback,
  feedbackMessage,
  feedbackNotification,
  resetAntdFeedbackForTest,
} from './antdFeedback';

function createMockFeedback(): AntdFeedbackInstance {
  return {
    message: {
      open: vi.fn(),
      success: vi.fn(),
      error: vi.fn(),
      info: vi.fn(),
      warning: vi.fn(),
      loading: vi.fn(),
      destroy: vi.fn(),
    } as unknown as AntdFeedbackInstance['message'],
    notification: {
      open: vi.fn(),
      success: vi.fn(),
      error: vi.fn(),
      info: vi.fn(),
      warning: vi.fn(),
      destroy: vi.fn(),
    } as unknown as AntdFeedbackInstance['notification'],
  };
}

describe('antdFeedback 全局提示桥接', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    resetAntdFeedbackForTest();
  });

  afterEach(() => {
    resetAntdFeedbackForTest();
    vi.useRealTimers();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('已绑定 App 实例时直接转发 message 与 notification', () => {
    const inst = createMockFeedback();
    const unbind = bindAntdFeedback(inst);

    feedbackMessage.error('请求失败');
    feedbackMessage.warning('请注意');
    feedbackNotification.open({ title: '500', description: '服务端异常' });

    expect(inst.message.error).toHaveBeenCalledWith('请求失败');
    expect(inst.message.warning).toHaveBeenCalledWith('请注意');
    expect(inst.notification.open).toHaveBeenCalledWith({
      title: '500',
      description: '服务端异常',
    });

    unbind();
  });

  it('未挂载期间调用会暂存队列，挂载后立即补发', () => {
    const fakeEl = {
      setAttribute: vi.fn(),
      textContent: '',
      style: {},
      remove: vi.fn(),
    };
    vi.stubGlobal('document', {
      createElement: vi.fn(() => fakeEl),
      body: { appendChild: vi.fn() },
    });

    feedbackMessage.error('启动期报错');
    const inst = createMockFeedback();
    const unbind = bindAntdFeedback(inst);

    expect(inst.message.error).toHaveBeenCalledWith('启动期报错');
    expect(fakeEl.remove).not.toHaveBeenCalled();

    unbind();
  });

  it('超时未挂载时触发 DOM 兜底提示，避免非组件报错丢失', () => {
    const fakeEl = {
      setAttribute: vi.fn(),
      textContent: '',
      style: {},
      remove: vi.fn(),
    };
    const appendChild = vi.fn();
    vi.stubGlobal('document', {
      createElement: vi.fn(() => fakeEl),
      body: { appendChild },
    });

    feedbackMessage.error('App 未挂载时的错误');
    vi.advanceTimersByTime(1300);

    expect(appendChild).toHaveBeenCalledWith(fakeEl);
    expect(fakeEl.textContent).toBe('App 未挂载时的错误');

    vi.advanceTimersByTime(3300);
    expect(fakeEl.remove).toHaveBeenCalledOnce();
  });

  it('旧实例卸载清理不会覆盖新实例绑定', () => {
    const first = createMockFeedback();
    const second = createMockFeedback();

    const unbindFirst = bindAntdFeedback(first);
    const unbindSecond = bindAntdFeedback(second);
    unbindFirst();

    feedbackMessage.info('仍走新实例');
    expect(second.message.info).toHaveBeenCalledWith('仍走新实例');
    expect(first.message.info).not.toHaveBeenCalled();

    unbindSecond();
  });
});
