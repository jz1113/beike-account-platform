import { useEffect, useState, type RefObject } from 'react';

/**
 * 仅在所在门户章节处于视口附近、页面可见且未被登录弹窗或协议弹层遮挡时激活视频播放，
 * 避免未登录访问时后台并发下载大体积 MP4 挤占注册/登录请求带宽。
 */
export function usePortalVideoActive(
  containerRef: RefObject<HTMLElement | null>,
  paused = false,
): boolean {
  const [inView, setInView] = useState(
    () => typeof IntersectionObserver === 'undefined',
  );
  const [docVisible, setDocVisible] = useState(
    () => typeof document === 'undefined' || document.visibilityState !== 'hidden',
  );

  useEffect(() => {
    if (typeof document === 'undefined') return;
    const syncVisibility = () => setDocVisible(document.visibilityState !== 'hidden');
    syncVisibility();
    document.addEventListener('visibilitychange', syncVisibility);
    return () => document.removeEventListener('visibilitychange', syncVisibility);
  }, []);

  useEffect(() => {
    const el = containerRef.current;
    if (!el || typeof IntersectionObserver === 'undefined') {
      setInView(true);
      return;
    }
    const observer = new IntersectionObserver(
      (entries) => {
        const entry = entries[0];
        if (entry) setInView(entry.isIntersecting);
      },
      { rootMargin: '200px 0px' },
    );
    observer.observe(el);
    return () => observer.disconnect();
  }, [containerRef]);

  return !paused && inView && docVisible;
}
