import { useI18n, type TranslationKey } from '@client/shared/i18n';
import type { ServiceMessage } from '@client/shared/i18n/serviceError';

const issueTitles: Partial<Record<TranslationKey, TranslationKey>> = {
  'serviceErrors.unauthorized': 'serviceErrors.unauthorizedTitle',
  'serviceErrors.forbidden': 'serviceErrors.forbiddenTitle',
  'serviceErrors.storyboardChannelDenied': 'serviceErrors.forbiddenTitle',
  'serviceErrors.storyboardAccountVerification': 'serviceErrors.unauthorizedTitle',
  'serviceErrors.notFound': 'serviceErrors.notFoundTitle',
  'serviceErrors.rateLimit': 'serviceErrors.rateLimitTitle',
  'serviceErrors.storyboardChannelRateLimit': 'serviceErrors.rateLimitTitle',
  'serviceErrors.quota': 'serviceErrors.quotaTitle',
  'serviceErrors.storyboardChannelQuota': 'serviceErrors.quotaTitle',
  'serviceErrors.timeout': 'serviceErrors.timeoutTitle',
  'serviceErrors.network': 'serviceErrors.networkTitle',
  'serviceErrors.unavailable': 'serviceErrors.unavailableTitle',
  'serviceErrors.authUnavailable': 'serviceErrors.unavailableTitle',
  'serviceErrors.busy': 'serviceErrors.unavailableTitle',
  'serviceErrors.receiptPending': 'serviceErrors.receiptPendingTitle',
  'serviceErrors.submissionUnconfirmedHint': 'serviceErrors.receiptPendingTitle',
};

interface Props {
  issue?: ServiceMessage;
  title?: string;
  fallbackTitle?: TranslationKey;
  reason?: string;
  hint?: string;
  size?: 'page' | 'inline' | 'node' | 'generation';
  compact?: boolean;
  className?: string;
}

export default function ErrorNotice({ issue, title, fallbackTitle = 'serviceErrors.requestErrorTitle', reason, hint, size = 'inline', compact = false, className = '' }: Props) {
  const { t } = useI18n();
  const page = size === 'page';
  const node = size === 'node';
  const generation = size === 'generation';
  const Heading = page ? 'h1' : 'p';
  const heading = title || t(generation
    ? 'serviceErrors.generationFailed'
    : (issue && issueTitles[issue.key]) || fallbackTitle);
  const details = reason ?? (issue ? t(issue.key, issue.params) : '');
  const surface = page ? 'flex-1 bg-white px-6 py-12 dark:bg-[#171719]'
    : generation ? `rounded-2xl border border-zinc-200 bg-zinc-50 dark:border-white/15 dark:bg-[#202020] ${compact ? 'px-2 py-1.5' : 'px-4 py-3'}`
    : 'rounded-lg border border-zinc-200 bg-white px-3 py-2 dark:border-white/10 dark:bg-[#252527]';
  return (
    <section
      role="alert"
      data-error-notice={size}
      className={`grid min-w-0 min-h-0 place-items-center text-center text-zinc-950 dark:text-zinc-100 ${surface} ${className}`}
    >
      <div className={`min-w-0 max-w-full overflow-hidden ${page ? 'w-full max-w-md' : ''}`}>
        {issue?.status && !generation && (
          <p data-error-code="" className={`font-semibold tabular-nums tracking-tight ${page ? 'mb-5 text-[clamp(3.5rem,12vw,7rem)] leading-none' : node ? 'text-base leading-tight' : 'text-2xl leading-tight'}`}>
            {issue.status}
          </p>
        )}
        <Heading className={`break-words font-semibold ${page ? 'text-base sm:text-lg' : 'text-xs'} ${generation ? 'text-red-700 dark:text-red-400' : ''}`}>{heading}</Heading>
        {details && details !== heading && (
          <p title={node || (generation && compact) ? details : undefined} className={`mt-1 [overflow-wrap:anywhere] text-zinc-600 dark:text-zinc-300 ${page ? 'text-sm leading-relaxed sm:text-base' : node ? 'line-clamp-2 text-[11px] leading-snug' : generation && compact ? 'line-clamp-3 text-[11px] leading-snug' : 'text-xs leading-relaxed'}`}>
            {details}
          </p>
        )}
        {hint && <p className="mt-1 text-xs leading-relaxed text-zinc-600 dark:text-zinc-300">{hint}</p>}
      </div>
    </section>
  );
}
