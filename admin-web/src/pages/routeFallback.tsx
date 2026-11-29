import { canonicalManageHref } from '@shell/manageNavigation';
import { Navigate, useAccess, useLocation } from '@umijs/max';
import Exception404 from './exception/404';

export default function RouteFallback() {
  const { pathname, search, hash } = useLocation();
  const access = useAccess();
  const href = pathname + search + hash;
  const target =
    pathname.replace(/\/$/, '') === '/jd' &&
    access.canViewJdVideo &&
    !access.canViewJdGraphic
      ? `/jd/video${search}${hash}`
      : canonicalManageHref(href);
  return href === target ? <Exception404 /> : <Navigate replace to={target} />;
}
