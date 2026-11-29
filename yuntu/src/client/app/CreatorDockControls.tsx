// CreatorDockControls shared primitives

/** 折叠态侧栏悬浮提示气泡。 */
export function SidebarTooltip({ children, desktopHidden = false }: { children: string; desktopHidden?: boolean }) {
  return (
    <span
      aria-hidden="true"
      className={`pointer-events-none absolute left-[calc(100%+12px)] top-1/2 z-50 -translate-y-1/2 translate-x-1 rounded-lg border border-slate-800 bg-slate-950 px-2.5 py-1.5 text-xs font-semibold whitespace-nowrap text-white opacity-0 shadow-lg transition-all duration-150 group-hover:translate-x-0 group-hover:opacity-100 group-focus-visible:translate-x-0 group-focus-visible:opacity-100 ${desktopHidden ? 'md:hidden' : ''}`}
    >
      {children}
    </span>
  );
}

export function CreatorAvatar({
  name,
  avatar,
  size = 'sm',
}: {
  name: string;
  avatar?: string;
  size?: 'sm' | 'dock' | 'md' | 'lg';
}) {
  const sizeClass = size === 'lg'
    ? 'h-11 w-11 text-base'
    : size === 'md'
      ? 'h-9 w-9 text-sm'
      : size === 'dock'
        ? 'h-8 w-8 text-[13.5px]'
        : 'h-7 w-7 text-xs';
  const isBrandLogo = Boolean(avatar && (avatar.endsWith('/app_logo.png') || avatar.endsWith('/logo.png')));
  return (
    <span
      className={`inline-flex ${sizeClass} shrink-0 items-center justify-center overflow-hidden rounded-full font-semibold leading-none ring-1 ring-black/[0.08] dark:ring-white/15 ${
        isBrandLogo ? 'bg-white dark:bg-zinc-900' : 'bg-[#E7D3C5] text-[#9A3412]'
      }`}
    >
      {avatar ? (
        <img
          src={avatar}
          alt=""
          className={isBrandLogo ? 'h-full w-full object-contain p-0.5' : 'h-full w-full object-cover'}
        />
      ) : (
        name.slice(0, 1)
      )}
    </span>
  );
}

export function formatDockPoints(points: number): string {
  const rounded = Number(points.toFixed(1));
  return Number.isInteger(rounded) ? String(rounded) : rounded.toFixed(1);
}
