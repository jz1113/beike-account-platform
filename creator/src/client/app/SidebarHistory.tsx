import { isCreationConversation } from '@client/store/agentHistory';
import { useState, useEffect, useLayoutEffect } from 'react';
import { createPortal } from 'react-dom';
import { ChevronRight, MoreHorizontal, Pencil, Pin, Trash2, X } from 'lucide-react';
import { useAppStore, type ChatSession } from '@client/store';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { useI18n } from '@client/shared/i18n';
import { ChatSessionIcon, NewChatPenIcon } from './UnifiedSidebarIcons';

function usableMediaUrl(url?: string | null): url is string {
  return Boolean(url && !url.startsWith('agent-file:'));
}

function isVideoUrl(url: string) {
  return /\.(mp4|webm|mov|m4v)(\?|$)/i.test(url) || url.startsWith('data:video/');
}

function displayMediaUrl(url: string) {
  const remote =
    url.includes('/azhuo/') &&
    (url.includes('.aliyuncs.com') || url.includes('.myqcloud.com') || url.includes('.r2.cloudflarestorage.com') || url.includes('.amazonaws.com'));
  if (!remote) return url;
  return proxyMediaUrl(url, { thumb: !isVideoUrl(url), asVideo: isVideoUrl(url), width: 96 });
}

function sessionThumbnail(session: ChatSession): string | null {
  for (const task of session.tasks || []) {
    if (task.mediaType === 'agent' || task.id.startsWith('agent-task-')) continue;
    const candidates = [task.resultUrl, task.referenceImageUrl, task.sourceImageUrl, ...(task.images || [])];
    const hit = candidates.find(usableMediaUrl);
    if (hit) return hit;
  }
  return null;
}

function ChatBubbleIcon() {
  return (
    <div className="flex h-[26px] w-[26px] shrink-0 items-center justify-center rounded-[7px] bg-black/[0.05] text-slate-500 dark:bg-white/[0.08] dark:text-[#A1A1AA]">
      <ChatSessionIcon className="h-[15px] w-[15px]" />
    </div>
  );
}

function SessionLeadingMark({ session }: { session: ChatSession }) {
  const [failed, setFailed] = useState<string>();
  const thumbnail = sessionThumbnail(session);
  if (!thumbnail || failed === thumbnail) return <ChatBubbleIcon />;
  const src = displayMediaUrl(thumbnail);
  const box = 'h-[26px] w-[26px] shrink-0 rounded-[7px] border border-black/5 object-cover dark:border-white/10';
  if (isVideoUrl(thumbnail)) {
    return <video src={src} muted playsInline preload="metadata" className={box} onError={() => setFailed(thumbnail)} />;
  }
  return <img src={src} alt="" className={box} onError={() => setFailed(thumbnail)} />;
}

interface Props {
  currentView: string;
  onOpenSession: (id: string) => void;
  onCreateConversation: () => void;
}

export function SidebarHistory({
  currentView,
  onOpenSession,
  onCreateConversation,
}: Props) {
  const { t } = useI18n();
  const sessions = useAppStore((s) => s.sessions);
  const currentSessionId = useAppStore((s) => s.currentSessionId);
  const renameSession = useAppStore((s) => s.renameSession);
  const pinSession = useAppStore((s) => s.pinSession);
  const deleteSession = useAppStore((s) => s.deleteSession);
  const [chatsOpen, setChatsOpen] = useState(true);
  const [menu, setMenu] = useState<{ id: string; anchor: DOMRect } | null>(null);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editTitle, setEditTitle] = useState('');
  const [deleteTarget, setDeleteTarget] = useState<{ id: string; title?: string } | null>(null);
  const deleteTitle = deleteTarget ? t('sidebar.history.confirmDelete', { title: deleteTarget.title || t('sidebar.history.untitled') }) : '';
  const menuRef = useModalDialog(Boolean(menu), () => setMenu(null));
  const deleteRef = useModalDialog(Boolean(deleteTarget), () => setDeleteTarget(null));

  const ordered = sessions.filter(isCreationConversation).sort((a, b) => Number(Boolean(b.isPinned)) - Number(Boolean(a.isPinned)) || b.createdAt - a.createdAt);

  useLayoutEffect(() => {
    const panel = menuRef.current;
    if (!menu || !panel) return;
    const { width, height } = panel.getBoundingClientRect();
    const { anchor } = menu;
    const edge = 8;
    const gap = 4;
    const below = anchor.bottom + gap;
    const top = below + height <= window.innerHeight - edge ? below : anchor.top - gap - height;
    panel.style.top = `${Math.max(edge, Math.min(top, window.innerHeight - height - edge))}px`;
    panel.style.left = `${Math.max(edge, Math.min(anchor.right - width, window.innerWidth - width - edge))}px`;
  }, [menu, menuRef, t]);

  useEffect(() => {
    if (!menu) return;
    const close = () => setMenu(null);
    window.addEventListener('click', close);
    window.addEventListener('resize', close);
    return () => {
      window.removeEventListener('click', close);
      window.removeEventListener('resize', close);
    };
  }, [menu]);

  const saveRename = (id: string) => {
    const title = editTitle.trim();
    if (title) renameSession(id, title);
    setEditingId(null);
  };

  return (
    <div className="flex w-full shrink-0 flex-col gap-1">
      <section className="group/section">
        <div className="group/heading flex h-[34px] items-center justify-between px-[12px]">
          <button
            type="button"
            onClick={() => setChatsOpen((open) => !open)}
            className="flex items-center gap-1.5 text-slate-500 hover:text-slate-900 dark:text-zinc-400 dark:hover:text-white transition-colors cursor-pointer"
            aria-expanded={chatsOpen}
          >
            <span className="text-[length:var(--shell-section-font,13px)] font-semibold leading-[20px]">{t('sidebar.history.heading')}</span>
            <ChevronRight
              className={`h-3.5 w-3.5 text-slate-400 dark:text-[#8C8C8C] transition-all ${
                chatsOpen ? 'rotate-90 opacity-0 group-hover/heading:opacity-100' : 'opacity-90'
              }`}
            />
          </button>
          <button
            type="button"
            aria-label={t('sidebar.history.newChat')}
            title={t('sidebar.history.newChat')}
            onClick={onCreateConversation}
            className="flex h-[28px] w-[28px] items-center justify-center rounded-[7px] text-slate-500 opacity-80 hover:opacity-100 focus-visible:opacity-100 hover:bg-black/[0.05] hover:text-slate-900 dark:text-zinc-400 dark:hover:bg-white/[0.06] dark:hover:text-white transition-all cursor-pointer"
          >
            <NewChatPenIcon className="h-[15px] w-[15px]" />
          </button>
        </div>
        {chatsOpen && (
          <div className="mt-[2px]">
            {ordered.length === 0 ? (
              <button
                type="button"
                onClick={onCreateConversation}
                className="flex h-[38px] xl:h-[40px] w-full items-center gap-[10px] rounded-[9px] px-[12px] text-left text-slate-500 transition-colors hover:bg-black/[0.04] hover:text-slate-800 dark:text-[#A8A8AE] dark:hover:bg-white/[0.06] dark:hover:text-white cursor-pointer"
              >
                <ChatBubbleIcon />
                <span className="truncate text-[length:var(--shell-chat-font,14px)] font-normal leading-[20px]">{t('sidebar.history.noHistory')}</span>
              </button>
            ) : (
              <div className="flex flex-col gap-[3px]">
                {ordered.map((session) => {
                    const active = currentView === 'generate' && session.id === currentSessionId;
                    const title = session.title || t('sidebar.history.defaultTitle');
                    return (
                      <div
                        key={session.id}
                        className={`group flex h-[38px] xl:h-[40px] items-center justify-between gap-1.5 rounded-[9px] px-[12px] transition-colors ${
                          active
                            ? 'bg-[#eff6ff] font-semibold text-[#1d4ed8] dark:bg-white/[0.1] dark:text-white'
                            : 'text-slate-600 hover:bg-black/[0.04] hover:text-slate-950 dark:text-[#B2B2B8] dark:hover:bg-white/[0.06] dark:hover:text-white'
                        }`}
                      >
                        {editingId === session.id ? (
                          <input
                            autoFocus
                            aria-label={t('sidebar.history.name')}
                            value={editTitle}
                            onChange={(event) => setEditTitle(event.target.value)}
                            onBlur={() => saveRename(session.id)}
                            onKeyDown={(event) => {
                              if (event.nativeEvent.isComposing) return;
                              if (event.key !== 'Enter' && event.key !== 'Escape') return;
                              event.preventDefault();
                              const actions = event.currentTarget.nextElementSibling;
                              if (event.key === 'Enter') saveRename(session.id);
                              else setEditingId(null);
                              requestAnimationFrame(() => {
                                if (actions instanceof HTMLButtonElement && actions.isConnected) actions.focus();
                              });
                            }}
                            className="min-w-0 flex-1 rounded-md border border-slate-300 bg-white px-1.5 py-0.5 text-[13px] text-slate-900 outline-none dark:border-white/15 dark:bg-[#151518] dark:text-[#EDEDED]"
                          />
                        ) : (
                          <button
                            type="button"
                            onClick={() => onOpenSession(session.id)}
                            aria-current={active ? 'page' : undefined}
                            className="flex min-w-0 flex-1 items-center gap-[10px] text-left cursor-pointer"
                            title={title}
                          >
                            <SessionLeadingMark session={session} />
                            {session.isPinned && (
                              <Pin className="h-3 w-3 shrink-0 text-amber-500 fill-amber-500 rotate-45" />
                            )}
                            <span className={`truncate text-[length:var(--shell-chat-font,14px)] leading-[20px] ${active ? 'font-semibold' : 'font-normal'}`}>{title}</span>
                          </button>
                        )}
                        <button
                          type="button"
                          aria-label={t('sidebar.history.more', { title })}
                          className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md text-slate-400 opacity-0 hover:bg-slate-200/80 hover:text-slate-800 dark:hover:bg-white/10 dark:hover:text-white group-hover:opacity-100 group-focus-within:opacity-100 [@media(hover:none)]:opacity-100 transition-opacity cursor-pointer"
                          onClick={(event) => {
                            event.stopPropagation();
                            setMenu({ id: session.id, anchor: event.currentTarget.getBoundingClientRect() });
                          }}
                        >
                          <MoreHorizontal className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    );
                  })}
                </div>
            )}

          </div>
        )}
      </section>

      {menu &&
        createPortal(
          <div
            ref={menuRef}
            data-history-overlay
            role="dialog"
            aria-label={t('sidebar.history.actions')}
            tabIndex={-1}
            className="fixed z-[240] max-h-[calc(100dvh-16px)] w-32 overflow-y-auto rounded-xl border border-slate-100 bg-white p-1 text-[13px] shadow-lg dark:border-white/[0.08] dark:bg-[#1B1B1E]"
            onClick={(event) => event.stopPropagation()}
          >
            <button
              type="button"
              className="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 hover:bg-slate-50 cursor-pointer text-slate-700 dark:text-[#EDEDED] dark:hover:bg-white/10"
              onClick={() => {
                pinSession(menu.id);
                setMenu(null);
              }}
            >
              <Pin className="h-3.5 w-3.5" />
              {t(sessions.find(session => session.id === menu.id)?.isPinned ? 'sidebar.history.unpin' : 'sidebar.history.pin')}
            </button>
            <button
              type="button"
              className="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 hover:bg-slate-50 cursor-pointer text-slate-700 dark:text-[#EDEDED] dark:hover:bg-white/10"
              onClick={() => {
                const session = sessions.find((item) => item.id === menu.id);
                setEditingId(menu.id);
                setEditTitle(session?.title || '');
                setMenu(null);
              }}
            >
              <Pencil className="h-3.5 w-3.5" />
              {t('sidebar.history.rename')}
            </button>
            <button
              type="button"
              className="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 hover:bg-rose-50 hover:text-rose-600 cursor-pointer text-slate-700 dark:text-[#EDEDED] dark:hover:bg-rose-950/40 dark:hover:text-rose-400"
              onClick={() => {
                const session = sessions.find((item) => item.id === menu.id);
                setDeleteTarget({ id: menu.id, title: session?.title });
                setMenu(null);
              }}
            >
              <Trash2 className="h-3.5 w-3.5" />
              {t('common.delete')}
            </button>
          </div>,
          document.body,
        )}

      {deleteTarget &&
        createPortal(
          <div data-history-overlay className="fixed inset-0 z-[250] flex items-center justify-center bg-black/40 p-4" onClick={() => setDeleteTarget(null)}>
            <div
              ref={deleteRef}
              className="relative w-full max-w-[440px] rounded-3xl border border-slate-100 bg-white p-6 shadow-2xl dark:border-white/[0.08] dark:bg-[#1B1B1E]"
              onClick={(event) => event.stopPropagation()}
              role="dialog"
              aria-modal="true"
              tabIndex={-1}
              aria-label={deleteTitle}
            >
              <button
                type="button"
                aria-label={t('common.cancel')}
                onClick={() => setDeleteTarget(null)}
                className="absolute right-5 top-5 rounded-lg p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-700 dark:hover:bg-white/10 dark:hover:text-white"
              >
                <X className="h-4 w-4" />
              </button>
              <h3 className="pr-8 text-[16px] font-semibold text-slate-900 dark:text-white">{deleteTitle}</h3>
              <p className="mt-3 text-[13px] leading-relaxed text-slate-500 dark:text-[#AEAEB4]">
                {t('sidebar.history.deleteDescription')}
              </p>
              <div className="mt-7 flex justify-end gap-3">
                <button
                  type="button"
                  onClick={() => setDeleteTarget(null)}
                  className="rounded-xl bg-[#F2F3F5] px-5 py-2 text-[13px] text-slate-800 hover:bg-[#E5E6EB] dark:bg-[#26262B] dark:text-[#EDEDED] dark:hover:bg-[#2F2F36]"
                >
                  {t('common.cancel')}
                </button>
                <button
                  type="button"
                  onClick={() => {
                    deleteSession(deleteTarget.id);
                    setDeleteTarget(null);
                  }}
                  className="rounded-xl bg-red-600 hover:bg-red-500 text-white px-5 py-2 text-[13px] font-medium transition-colors cursor-pointer shadow-xs active:scale-[0.98] dark:bg-red-600 dark:hover:bg-red-500 dark:text-white dark:shadow-[0_0_14px_rgba(239,68,68,0.25)]"
                >
                  {t('common.delete')}
                </button>
              </div>
            </div>
          </div>,
          document.body,
        )}
    </div>
  );
}
