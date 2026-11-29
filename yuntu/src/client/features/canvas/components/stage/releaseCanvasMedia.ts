import { resetDetachedPlayer } from '../../application/canvasMediaPlayback';
export { releaseCanvasPlayer } from '../../application/canvasMediaPlayback';

export function releaseCanvasPlayers(container: HTMLElement | null) {
  if (!container) return;
  return () => {
    const players = container.querySelectorAll<HTMLMediaElement>('video[src], audio[src]');
    queueMicrotask(() => players.forEach(resetDetachedPlayer));
  };
}
