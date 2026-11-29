export type DeliveryProjectKey = 'jd_graphic' | 'jd_video' | 'meituan_novel' | 'datacenter_material';

export interface ProjectDeliveryRequestDraft {
  mediaUrls: string[];
  defaultTitle?: string;
  defaultBodyText?: string;
  suggestedProject?: DeliveryProjectKey;
}

type DeliveryListener = (draft: ProjectDeliveryRequestDraft) => void;

const listeners = new Set<DeliveryListener>();

/** 打开「投递作品至 AIGC 内容管理项目」弹窗 */
export function openProjectDelivery(draft: ProjectDeliveryRequestDraft): void {
  const urls = draft.mediaUrls.map((u) => u.trim()).filter(Boolean);
  if (urls.length === 0) return;
  const payload: ProjectDeliveryRequestDraft = { ...draft, mediaUrls: urls };
  for (const listener of listeners) {
    listener(payload);
  }
}

export function subscribeProjectDelivery(listener: DeliveryListener): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}
