export interface CanvasTextRefOption {
  id: string;
  token: string;
  title: string;
}

export interface CanvasMentionCandidate {
  nodeId: string;
  isText: boolean;
  isVideo?: boolean;
  title: string;
  url?: string;
}
