
export function dispatchHighlightRef(nodeId: string | null): void {
  window.dispatchEvent(new CustomEvent('canvas:highlight-ref-node', { detail: { nodeId } }));
}
