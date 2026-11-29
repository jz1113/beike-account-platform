import type { BookItem } from '@/services/novel/types';

const BOOK_STATUS_TEXT: Record<number, string> = {
  1: '连载',
  2: '暂停',
  3: '完本',
};

const PRICE_TYPE_TEXT: Record<number, string> = {
  1: '分章付费',
  2: '整本付费',
};

function escapeCsvCell(value: string | number | boolean | undefined): string {
  const text = value === undefined || value === null ? '' : String(value);
  if (/[",\n\r]/.test(text)) {
    return `"${text.replace(/"/g, '""')}"`;
  }
  return text;
}

export function exportBooksToCsv(
  books: BookItem[],
  supplierName: string,
): void {
  const headers = [
    '书籍ID(bookId)',
    '书籍名称(bookName)',
    '作者(authorName)',
    '一级类目(cate1Name)',
    '二级类目(cate2Name)',
    '三级类目(cate3Name)',
    '连载状态(bookStatus)',
    '字数(wordCount)',
    '是否短篇(isShort)',
    '等级(grade)',
    '排序(rank)',
    '是否付费(isPaid)',
    '付费类型(priceType)',
    '整本价格_分(price)',
    '关键字(keyword)',
    '标签(bookTag)',
    '封面链接(coverImageUrl)',
    '简介(introduction)',
    '开放美团拉取',
  ];

  const rows = books.map((book) => [
    book.bookId,
    book.bookName,
    book.authorName,
    book.cate1Name,
    book.cate2Name,
    book.cate3Name,
    BOOK_STATUS_TEXT[book.bookStatus] ?? book.bookStatus,
    book.wordCount,
    book.isShort ? '是' : '否',
    book.grade,
    book.rank,
    book.isPaid ? '是' : '否',
    book.isPaid && book.priceType ? PRICE_TYPE_TEXT[book.priceType] : '免费',
    book.isPaid && book.priceType === 2 ? (book.price ?? '') : '',
    book.keyword,
    book.bookTag,
    book.coverImageUrl,
    book.introduction,
    book.publishedToMeituan ? '已上架' : '未上架',
  ]);

  const csvContent =
    '\uFEFF' +
    [headers, ...rows]
      .map((row) => row.map((cell) => escapeCsvCell(cell)).join(','))
      .join('\r\n');

  const blob = new Blob([csvContent], { type: 'text/csv;charset=utf-8;' });
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  const dateStr = new Date().toISOString().slice(0, 10);
  link.href = url;
  link.download = `${supplierName || '供应商'}_美团小说合作书单_${dateStr}.csv`;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  URL.revokeObjectURL(url);
}
