import { useEffect, useRef, useState } from 'react';
import { ArrowUp, Check, Copy } from 'lucide-react';
import type { AuthUserSummary } from '@client/shared/api/authClient';
import type { LegalBlock, LegalDocKey, LegalDocument, LegalSpan } from '../model/legalDocTypes';
import { LEGAL_PRIVACY_DOC } from '../model/legalPrivacyData';
import { LEGAL_TERMS_DOC } from '../model/legalTermsData';

interface LegalDocumentViewProps {
  docKey: LegalDocKey;
  authenticated: boolean;
  user: AuthUserSummary | null;
  onSwitchDoc: (next: LegalDocKey) => void;
  onGoHome: () => void;
  onOpenAuth: () => void;
  onEnterWorkspace: () => void;
}

const DOC_MAP: Record<LegalDocKey, LegalDocument> = {
  terms: LEGAL_TERMS_DOC,
  privacy: LEGAL_PRIVACY_DOC,
};

async function copyTextWithFallback(text: string): Promise<boolean> {
  if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      /* fallback to execCommand below */
    }
  }
  if (typeof document === 'undefined') return false;
  const textarea = document.createElement('textarea');
  textarea.value = text;
  textarea.setAttribute('readonly', '');
  textarea.style.position = 'fixed';
  textarea.style.opacity = '0';
  textarea.style.pointerEvents = 'none';
  document.body.appendChild(textarea);
  textarea.select();
  let ok = false;
  try {
    ok = document.execCommand('copy');
  } catch {
    ok = false;
  }
  document.body.removeChild(textarea);
  return ok;
}

function renderSpans(spans: LegalSpan[], onCopy: (value: string) => void) {
  return spans.map((span, idx) => {
    if (span.type === 'bold') {
      return (
        <strong key={idx} className="font-semibold text-zinc-950">
          {span.text}
        </strong>
      );
    }
    if (span.type === 'copy') {
      return (
        <button
          key={idx}
          type="button"
          onClick={() => onCopy(span.text)}
          title={`点击复制 ${span.text}`}
          className="mx-0.5 inline-flex items-center gap-1 rounded px-1 py-0.5 font-medium text-zinc-950 underline decoration-zinc-400 underline-offset-4 transition hover:bg-zinc-100 hover:decoration-zinc-900 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-zinc-900"
        >
          <span>{span.text}</span>
          <Copy className="h-3 w-3 text-zinc-400" aria-hidden="true" />
        </button>
      );
    }
    return <span key={idx}>{span.text}</span>;
  });
}

function renderBlock(block: LegalBlock, key: number, onCopy: (value: string) => void) {
  if (block.type === 'paragraph') {
    return (
      <p key={key} className="text-[14.5px] leading-[1.85] text-zinc-700">
        {renderSpans(block.spans, onCopy)}
      </p>
    );
  }
  if (block.type === 'list') {
    return (
      <ul key={key} className="space-y-2.5 pl-1">
        {block.items.map((item, idx) => (
          <li key={idx} className="text-[14.5px] leading-[1.85] text-zinc-700">
            {renderSpans(item, onCopy)}
          </li>
        ))}
      </ul>
    );
  }
  return (
    <div
      key={key}
      tabIndex={0}
      role="region"
      aria-labelledby={block.id}
      className="@container my-5 max-w-full overflow-x-auto rounded-xl border border-zinc-200 bg-white focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-zinc-900"
    >
      <table className="w-full border-separate border-spacing-0 text-left text-[13.5px] leading-relaxed text-zinc-700">
        <caption id={block.id} className="sr-only">
          {block.caption}
        </caption>
        <thead className="sticky top-0 z-10 bg-zinc-50 text-[12.5px] font-semibold text-zinc-800 @max-[600px]:hidden">
          <tr>
            {block.columns.map((col, idx) => (
              <th
                key={col}
                scope="col"
                className={`border-b border-zinc-200 px-4 py-3 whitespace-nowrap ${
                  idx === 0 ? 'w-[22%]' : idx === 1 ? 'w-[14%]' : idx === 2 ? 'w-[34%]' : 'w-[30%]'
                }`}
              >
                {col}
              </th>
            ))}
          </tr>
        </thead>
        <tbody className="divide-y divide-zinc-200/80 @max-[600px]:block @max-[600px]:divide-y-0">
          {block.rows.map((row, rIdx) => (
            <tr
              key={rIdx}
              className="align-top @max-[600px]:mb-3 @max-[600px]:block @max-[600px]:border-b @max-[600px]:border-zinc-200 @max-[600px]:last:mb-0 @max-[600px]:last:border-b-0"
            >
              <th
                scope="row"
                className="sticky start-0 bg-white px-4 py-3.5 font-semibold text-zinc-950 @max-[600px]:static @max-[600px]:block @max-[600px]:bg-zinc-100/90 @max-[600px]:px-4 @max-[600px]:py-2.5"
              >
                {row[0]}
              </th>
              {row.slice(1).map((cell, cIdx) => {
                const label = block.columns[cIdx + 1];
                return (
                  <td
                    key={cIdx}
                    data-label={`${label}：`}
                    className="border-t border-zinc-100 px-4 py-3.5 @max-[600px]:block @max-[600px]:border-t @max-[600px]:border-zinc-100 @max-[600px]:px-4 @max-[600px]:py-2.5 @max-[600px]:before:mb-0.5 @max-[600px]:before:block @max-[600px]:before:text-[11.5px] @max-[600px]:before:font-semibold @max-[600px]:before:text-zinc-500 @max-[600px]:before:content-[attr(data-label)]"
                  >
                    {cell}
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** 独立全屏《服务条款》与《隐私政策》阅读页（白底高对比排版、章节目录定位、一键复制联系方式）。 */
export default function LegalDocumentView({
  docKey,
  authenticated,
  user,
  onSwitchDoc,
  onGoHome,
  onOpenAuth,
  onEnterWorkspace,
}: LegalDocumentViewProps) {
  const doc = DOC_MAP[docKey];
  const [copiedNotice, setCopiedNotice] = useState(false);
  const [showBackTop, setShowBackTop] = useState(false);
  const copyTimerRef = useRef<number | null>(null);

  useEffect(() => {
    if (typeof document !== 'undefined') {
      document.title = `${doc.mainTitle} - 贝壳AGI`;
    }
    if (typeof window !== 'undefined') {
      window.scrollTo({ top: 0, behavior: 'auto' });
    }
  }, [doc.key, doc.mainTitle]);

  useEffect(() => {
    const onScroll = () => setShowBackTop(window.scrollY > 360);
    window.addEventListener('scroll', onScroll, { passive: true });
    onScroll();
    return () => {
      window.removeEventListener('scroll', onScroll);
      if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current);
    };
  }, []);

  const handleCopy = (value: string) => {
    void copyTextWithFallback(value).then(() => {
      setCopiedNotice(true);
      if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current);
      copyTimerRef.current = window.setTimeout(() => setCopiedNotice(false), 1600);
    });
  };

  const displayName = user?.nickname || user?.email?.split('@')[0] || '创作者';

  return (
    <div className="min-h-dvh bg-white text-zinc-900 antialiased selection:bg-zinc-900 selection:text-white">
      {/* 顶部固定极简导航栏 */}
      <header className="sticky top-0 z-30 border-b border-zinc-200/85 bg-white/95 backdrop-blur-md">
        <div className="mx-auto flex h-16 w-full max-w-[1360px] items-center justify-between gap-4 px-5 sm:px-8">
          <a
            href="/"
            onClick={(e) => {
              if (!e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey) {
                e.preventDefault();
                onGoHome();
              }
            }}
            className="inline-flex shrink-0 items-center gap-2.5 text-[16px] font-semibold tracking-tight text-zinc-950"
          >
            <img src="/app_logo.png" alt="贝壳AGI" className="h-7 w-7 rounded-[7px] object-contain" />
            <span>贝壳AGI</span>
          </a>

          <nav aria-label="法律协议切换" className="flex items-center gap-1 rounded-full border border-zinc-200/90 bg-zinc-100/75 p-1">
            {(['terms', 'privacy'] as const).map((key) => {
              const item = DOC_MAP[key];
              const active = key === docKey;
              return (
                <a
                  key={key}
                  href={`/${key}`}
                  aria-current={active ? 'page' : undefined}
                  onClick={(e) => {
                    if (!e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey) {
                      e.preventDefault();
                      if (!active) onSwitchDoc(key);
                    }
                  }}
                  className={`rounded-full px-3.5 py-1 text-[13px] transition ${
                    active
                      ? 'bg-zinc-950 font-semibold text-white shadow-2xs'
                      : 'font-medium text-zinc-600 hover:text-zinc-950'
                  }`}
                >
                  {item.tabLabel}
                </a>
              );
            })}
          </nav>

          <div className="flex shrink-0 items-center gap-2.5">
            {authenticated ? (
              <>
                <span className="hidden text-[13px] font-medium text-zinc-600 sm:inline">{displayName}</span>
                <button
                  type="button"
                  onClick={onEnterWorkspace}
                  className="inline-flex h-9 items-center rounded-full bg-zinc-950 px-4 text-[13px] font-medium text-white transition hover:bg-zinc-800"
                >
                  进入工作台
                </button>
              </>
            ) : (
              <button
                type="button"
                onClick={onOpenAuth}
                className="inline-flex h-9 items-center rounded-full bg-[#3B82F6] px-4 text-[13px] font-medium text-white shadow-2xs transition hover:bg-[#2563EB]"
              >
                登录 / 注册
              </button>
            )}
          </div>
        </div>
      </header>

      {/* 正文阅读主容器 */}
      <main className="mx-auto w-full max-w-[840px] px-5 pt-10 pb-24 sm:px-10 sm:pt-14">
        <header className="border-b border-zinc-200 pb-7">
          <h1 className="text-[28px] font-bold tracking-tight text-zinc-950 sm:text-[34px]">
            {doc.mainTitle}
          </h1>
          <div className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-[13.5px] text-zinc-500">
            <span>
              {doc.dateLabel}：{doc.publishedAt}
            </span>
            <span aria-hidden="true" className="text-zinc-300">
              ｜
            </span>
            <span>生效日期：{doc.effectiveAt}</span>
          </div>
          <p className="mt-5 text-[15px] font-medium text-zinc-900">{doc.welcome}</p>
          <div className="mt-3 space-y-3">
            {doc.leadParagraphs.map((spans, idx) => (
              <p key={idx} className="text-[14.5px] leading-[1.85] text-zinc-700">
                {renderSpans(spans, handleCopy)}
              </p>
            ))}
          </div>
        </header>

        {/* 快速章节目录卡片 */}
        <section
          aria-label={doc.directoryTitle}
          className="my-7 rounded-xl border border-zinc-200/90 bg-zinc-50/75 px-5 py-4"
        >
          <p className="text-[13.5px] font-semibold text-zinc-900">{doc.directoryTitle}</p>
          <ol className="mt-2.5 grid grid-cols-1 gap-x-6 gap-y-1.5 sm:grid-cols-2">
            {doc.sections.map((section) => (
              <li key={section.id}>
                <a
                  href={`#${section.id}`}
                  className="text-[13.5px] text-zinc-600 transition hover:text-zinc-950 hover:underline underline-offset-4"
                >
                  {section.heading}
                </a>
              </li>
            ))}
          </ol>
        </section>

        {/* 正文章节列表 */}
        <article className="space-y-9">
          {doc.sections.map((section) => (
            <section key={section.id} id={section.id} className="scroll-mt-24 space-y-3.5">
              <h2 className="text-[18px] font-bold tracking-tight text-zinc-950 sm:text-[19px]">
                {section.heading}
              </h2>
              <div className="space-y-3">
                {section.blocks.map((block, bIdx) => renderBlock(block, bIdx, handleCopy))}
              </div>
            </section>
          ))}
        </article>

        {/* 文末落款与联系速览 */}
        <footer className="mt-14 border-t border-zinc-200 pt-7 text-[14px] text-zinc-600">
          <div className="flex flex-col justify-between gap-4 sm:flex-row sm:items-center">
            <div className="space-y-1">
              <div className="font-semibold text-zinc-950">{doc.signOff}</div>
              <div className="text-[13px] text-zinc-500">
                联系邮箱：{renderSpans([{ type: 'copy', text: '2363950185@qq.com' }], handleCopy)}
                <span className="mx-2 text-zinc-300">｜</span>
                联系电话：{renderSpans([{ type: 'copy', text: '18354116822' }], handleCopy)}
              </div>
            </div>
            <div className="text-[12.5px] text-zinc-400">点击邮箱或电话即可复制</div>
          </div>
        </footer>
      </main>

      {/* 回到顶部悬浮按钮 */}
      {showBackTop && (
        <button
          type="button"
          aria-label="回到顶部"
          onClick={() => window.scrollTo({ top: 0, behavior: 'smooth' })}
          className="fixed right-6 bottom-6 z-30 inline-flex h-10 w-10 items-center justify-center rounded-full border border-zinc-200 bg-white/95 text-zinc-700 shadow-md transition hover:border-zinc-300 hover:text-zinc-950"
        >
          <ArrowUp className="h-4 w-4" />
        </button>
      )}

      {/* 复刻居中深色半透明剪贴板提示卡片 */}
      {copiedNotice && (
        <div
          role="status"
          aria-live="polite"
          className="pointer-events-none fixed inset-0 z-50 flex items-center justify-center"
        >
          <div className="flex flex-col items-center justify-center gap-2.5 rounded-2xl bg-zinc-900/78 px-8 py-6 text-white shadow-2xl backdrop-blur-sm">
            <Check className="h-10 w-10 stroke-[2.5] text-white" aria-hidden="true" />
            <span className="text-[14px] font-medium tracking-wide">已添加到剪贴板</span>
          </div>
        </div>
      )}
    </div>
  );
}
