export function resetDetachedPlayer(player: HTMLMediaElement) {
  if (player.isConnected) return;
  player.pause();
  player.removeAttribute('src');
  player.load();
}

export function releaseCanvasPlayer(player: HTMLMediaElement | null) {
  if (player) return () => queueMicrotask(() => resetDetachedPlayer(player));
}
