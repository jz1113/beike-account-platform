import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it } from 'vitest';
import { t } from '@client/shared/i18n';
import AIGeneratingCard from './AIGeneratingCard';

function renderUnconfirmedTask(failReason: string) {
  return renderToStaticMarkup(createElement(AIGeneratingCard, {
    task: { submissionRecoveryRequired: true, submissionUnconfirmed: true, failReason },
  }));
}

it.each([
  '提交响应未确认：Post "https://api.openai.com/v1/images/generations": EOF。请先在上游任务记录核实是否已创建任务，避免重复生成',
  '提交响应未确认：Post "https://api.openai.com/v1/images/edits": unexpected EOF。请先在上游任务记录核实是否已创建任务，避免重复生成',
  '提交响应未确认：OpenAI 图片接口在返回结果前断开连接。',
])('explains a known OpenAI connection interruption while keeping generation unconfirmed', (reason) => {
  const card = renderUnconfirmedTask(reason);
  expect(card).toContain(t('serviceErrors.submissionUnconfirmed'));
  expect(card).toContain('与 OpenAI 的连接在返回图片前中断，暂时无法确认是否出图。');
  expect(card).not.toContain(t('serviceErrors.submissionUnconfirmedHint'));
  expect(card).not.toContain('https://api.openai.com');
});

it('keeps the generic hint for an unclassified provider response', () => {
  const reason = '提交响应未确认：Post "https://private-provider.example/v1/images/generations": EOF';
  const card = renderUnconfirmedTask(reason);
  expect(card).toContain(t('serviceErrors.submissionUnconfirmedHint'));
  expect(card).not.toContain('private-provider.example');
});
