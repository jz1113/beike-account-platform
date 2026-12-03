import { Link, useAppData } from '@umijs/max';
import { type ReactNode, startTransition, useEffect, useRef } from 'react';
import { useLinkClickHandler } from 'react-router-dom';

/** 跳转使用路由内部路径，预取使用浏览器实际地址，包含管理端挂载点。 */
export function ManagePageLink({
  to,
  children,
}: {
  to: string;
  children: ReactNode;
}) {
  const { preloadRoute } = useAppData();
  const navigate = useLinkClickHandler(to);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const cancel = () => clearTimeout(timer.current);
  useEffect(() => cancel, []);

  const prepare = (link: HTMLAnchorElement) => {
    cancel();
    const connection = (
      navigator as Navigator & {
        connection?: { saveData?: boolean; effectiveType?: string };
      }
    ).connection;
    const { pathname } = link;
    if (
      pathname === window.location.pathname ||
      connection?.saveData ||
      ['2g', 'slow-2g'].includes(connection?.effectiveType ?? '')
    )
      return;
    timer.current = setTimeout(() => preloadRoute?.(pathname), 80);
  };

  return (
    <Link
      to={to}
      prefetch={false}
      onClick={(event) => {
        // 在路由过渡中保留当前页面，目标页面的分块就绪后即可挂载并查询。
        if (!event.defaultPrevented) startTransition(() => navigate(event));
      }}
      onMouseEnter={(event) => prepare(event.currentTarget)}
      onMouseLeave={cancel}
      onFocus={(event) => prepare(event.currentTarget)}
      onBlur={cancel}
    >
      {children}
    </Link>
  );
}
