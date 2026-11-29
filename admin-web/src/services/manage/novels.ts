import { request } from '@umijs/max';
import { type ApiRes, unwrap, postFormData, downloadWithAuth } from './transport';
import type {
  BookItem,
  ChapterItem,
  ExcelImportSummary,
  MeituanBookCheckResult,
  PricingNodePayload,
  VolumeItem,
} from './types';

export const novelApi = {
  // 1. 美团-小说业务
  listBooks: () => unwrap(request<ApiRes<BookItem[]>>('/api/books')),
  createBook: (book: BookItem) =>
    unwrap(
      request<ApiRes<BookItem>>('/api/books', { method: 'POST', data: book }),
    ),
  updateBook: (bookId: string, book: BookItem) =>
    unwrap(
      request<ApiRes<BookItem>>(`/api/books/${encodeURIComponent(bookId)}`, {
        method: 'PUT',
        data: book,
      }),
    ),
  setBookPublish: (bookId: string, published: boolean) =>
    unwrap(
      request<ApiRes<null>>(
        `/api/books/${encodeURIComponent(bookId)}/publish`,
        { method: 'PATCH', data: { published } },
      ),
    ),
  auditBook: (bookId: string, status: string) =>
    unwrap(
      request<ApiRes<null>>(`/api/books/${encodeURIComponent(bookId)}/audit`, {
        method: 'PATCH',
        data: { status },
      }),
    ),
  deleteBook: (bookId: string) =>
    unwrap(
      request<ApiRes<null>>(`/api/books/${encodeURIComponent(bookId)}`, {
        method: 'DELETE',
      }),
    ),
  listVolumes: (bookId: string) =>
    unwrap(
      request<ApiRes<VolumeItem[]>>(
        `/api/books/${encodeURIComponent(bookId)}/volumes`,
      ),
    ),
  saveVolume: (bookId: string, volume: VolumeItem) =>
    unwrap(
      request<ApiRes<VolumeItem>>(
        `/api/books/${encodeURIComponent(bookId)}/volumes`,
        { method: 'POST', data: volume },
      ),
    ),
  deleteVolume: (bookId: string, volumeId: string) =>
    unwrap(
      request<ApiRes<null>>(
        `/api/books/${encodeURIComponent(bookId)}/volumes/${encodeURIComponent(volumeId)}`,
        { method: 'DELETE' },
      ),
    ),
  listChapters: (bookId: string) =>
    unwrap(
      request<ApiRes<ChapterItem[]>>(
        `/api/books/${encodeURIComponent(bookId)}/chapters`,
      ),
    ),
  saveChapter: (bookId: string, chapter: ChapterItem) =>
    unwrap(
      request<ApiRes<ChapterItem>>(
        `/api/books/${encodeURIComponent(bookId)}/chapters`,
        { method: 'POST', data: chapter },
      ),
    ),
  batchImportChapters: (
    bookId: string,
    volumeId: string,
    chapters: Array<{ chapterName: string; content: string }>,
  ) =>
    unwrap(
      request<ApiRes<{ imported: number }>>(
        `/api/books/${encodeURIComponent(bookId)}/chapters/batch`,
        { method: 'POST', data: { volumeId, chapters } },
      ),
    ),
  deleteChapter: (bookId: string, chapterId: string) =>
    unwrap(
      request<ApiRes<null>>(
        `/api/books/${encodeURIComponent(bookId)}/chapters/${encodeURIComponent(chapterId)}`,
        { method: 'DELETE' },
      ),
    ),
  importBooksExcel: (
    file: File,
    opts?: { scrapeUc?: boolean; autoPublish?: boolean },
  ) => {
    const fd = new FormData();
    fd.append('file', file);
    fd.append('scrapeUc', opts?.scrapeUc === false ? '0' : '1');
    fd.append('autoPublish', opts?.autoPublish ? '1' : '0');
    return postFormData<ExcelImportSummary>('/api/books/import-excel', fd);
  },
  scrapeBookUrl: (payload: {
    sourceUrl: string;
    bookName?: string;
    channel?: string;
    rawCategory?: string;
    targetWordCount?: number;
    recommendTitle?: string;
    autoPublish?: boolean;
  }) =>
    unwrap(
      request<ApiRes<{ book: BookItem; chapters: number; repaired: number }>>(
        '/api/books/scrape-url',
        { method: 'POST', data: payload },
      ),
    ),
  importBookTxt: (
    bookId: string,
    file: File,
    opts?: { volumeId?: string; replaceAll?: boolean },
  ) => {
    const fd = new FormData();
    fd.append('file', file);
    fd.append('volumeId', opts?.volumeId || '-1');
    fd.append('replaceAll', opts?.replaceAll === false ? '0' : '1');
    return postFormData<{ imported: number; book: BookItem }>(
      `/api/books/${encodeURIComponent(bookId)}/import-txt`,
      fd,
    );
  },
  exportBooksXlsx: (scope: 'published' | 'all' = 'published') =>
    downloadWithAuth(
      `/api/books/export.xlsx?scope=${scope}`,
      '美团小说合作书单.xlsx',
    ),
  applyBookPricingNode: (bookId: string, payload: PricingNodePayload) =>
    unwrap(
      request<
        ApiRes<{
          book: BookItem;
          freeChapters: number;
          paidChapters: number;
          effectiveStartRank: number;
        }>
      >(`/api/books/${encodeURIComponent(bookId)}/pricing-node`, {
        method: 'POST',
        data: payload,
      }),
    ),
  batchBooksPricing: (payload: PricingNodePayload) =>
    unwrap(
      request<ApiRes<{ affected: number; skipped: string[] }>>(
        '/api/books/batch-pricing',
        { method: 'POST', data: payload },
      ),
    ),
  checkBookMeituanReadiness: (bookId: string) =>
    unwrap(
      request<ApiRes<MeituanBookCheckResult>>(
        `/api/books/${encodeURIComponent(bookId)}/meituan-check`,
      ),
    ),
  batchBooksAction: (
    bookIds: string[],
    action: 'publish' | 'unpublish' | 'approve' | 'reject' | 'delete',
  ) =>
    unwrap(
      request<ApiRes<{ affected: number; skipped: string[] }>>(
        '/api/books/batch-action',
        { method: 'POST', data: { bookIds, action } },
      ),
    ),
};
