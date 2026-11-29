import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  collectCustomMedia,
  libraryMediaKey,
  moveLibraryMedia,
  readMediaFolders,
  removeCollectedMedia,
  type LibraryMediaPlacement,
} from './customAssetStore';
import { filterMaterialTasks, groupTasksByTimeline, type MaterialFilterOptions } from "../model/materialTimeline";
import { uploadStudioFile } from '@client/shared/api/uploadStudioFile';

vi.mock('@client/shared/api/uploadStudioFile', () => ({ uploadStudioFile: vi.fn() }));

beforeEach(() => {
  vi.mocked(uploadStudioFile).mockReset();
  const values = new Map<string, string>();
  vi.stubGlobal('localStorage', { getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, value: string) => values.set(key, value) });
  vi.stubGlobal('window', new EventTarget());
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

function setLegacyFolders(folders: string[]) {
  localStorage.setItem('beike.media_folders.v1', JSON.stringify(folders));
}

it('reads legacy folder names and removes an unmarked legacy collection', () => {
  const folder = '我的文件夹/老收藏';
  setLegacyFolders([folder]);
  localStorage.setItem('beike.custom_assets', JSON.stringify([{ id: 'legacy', folder, mediaKind: 'image', mediaUrl: '/storage/a.png' }]));
  expect(readMediaFolders()).toEqual([folder]);
  removeCollectedMedia('/storage/a.png', folder);
  expect(JSON.parse(localStorage.getItem('beike.custom_assets')!)).toEqual([]);
});

const image: LibraryMediaPlacement = { kind: 'image', url: '/storage/a.png', name: '场景', folders: ['场景/室内', '我的文件夹/收藏'] };
const script: LibraryMediaPlacement = { kind: 'script', url: 'script-1', name: '动作', folders: ['动作'] };
const read = () => JSON.parse(localStorage.getItem('beike.custom_assets') || '[]');
const paths = (item: LibraryMediaPlacement) => read().find((row: { placementKey?: string }) => row.placementKey === libraryMediaKey(item))?.placementFolders;

it('moves multiple media in one write, preserves unrelated memberships and deduplicates the destination', async () => {
  const target = '场景/目标';
  setLegacyFolders([target]);
  await collectCustomMedia('原图', image.url, 'image', '导入素材', false);
  const original = read()[0];
  const other = { ...image, url: '/storage/b.png', folders: ['场景/室内', target] };
  const write = vi.spyOn(localStorage, 'setItem');
  moveLibraryMedia([image, other], '场景', target, [target]);
  expect(write).toHaveBeenCalledTimes(1);
  expect(paths(image)).toEqual(['我的文件夹/收藏', target]);
  expect(paths(other)).toEqual([target]);
  expect(read()[0]).toEqual(original);
  moveLibraryMedia([{ ...image, folders: ['场景/室内'] }], target, '场景/室外', ['场景/室外']);
  expect(paths(image)).toEqual(['我的文件夹/收藏', '场景/室外']);
});

it('moves mixed kinds from All Folders to a custom category and treats scripts as records', () => {
  const target = '我的文件夹/项目参考';
  setLegacyFolders([target]);
  moveLibraryMedia([image, script], '', target, [target]);
  expect(paths(image)).toEqual([target]);
  expect(paths(script)).toEqual([target]);
});

it('rejects incompatible, missing or stale destinations/source memberships without partial writes', () => {
  const target = '场景/室外';
  setLegacyFolders([target]);
  expect(() => moveLibraryMedia([image, script], '', target, [target])).toThrow('类型');
  expect(read()).toEqual([]);
  expect(() => moveLibraryMedia([image], '不存在', target, [target])).toThrow('分类已变化');
  expect(() => moveLibraryMedia([image], '', '已删除', [])).toThrow('不存在');
  moveLibraryMedia([image], '', target, [target]);
  const before = localStorage.getItem('beike.custom_assets');
  expect(() => moveLibraryMedia([image], '场景/室内', '场景/室外', ['场景/室外'])).toThrow('分类已变化');
  expect(localStorage.getItem('beike.custom_assets')).toBe(before);
});

it('keeps collecting and removing moved media consistent with their effective folders', async () => {
  const target = '我的文件夹/A';
  const another = '我的文件夹/B';
  setLegacyFolders([target, another]);
  await collectCustomMedia(image.name, image.url, 'image', another);
  moveLibraryMedia([image], '', target, [target]);
  await collectCustomMedia(image.name, image.url, 'image', another);
  expect(paths(image)).toEqual([target, another]);
  removeCollectedMedia(image.url, another);
  expect(paths(image)).toEqual([target]);
  removeCollectedMedia(image.url, target);
  expect(paths(image)).toBeUndefined();
});

it('leaves the whole batch untouched if storage is full', () => {
  const target = '我的文件夹/目标';
  setLegacyFolders([target]);
  const before = localStorage.getItem('beike.custom_assets');
  localStorage.setItem = vi.fn(() => { throw new Error('存储空间不足'); });
  expect(() => moveLibraryMedia([image, script], '', target, [target])).toThrow('存储空间不足');
  expect(localStorage.getItem('beike.custom_assets')).toEqual(before);
});

it('keeps collection-only media available when the former category is deleted after moving', async () => {
  const source = '我的文件夹/来源';
  const target = '我的文件夹/目标';
  setLegacyFolders([source, target]);
  await collectCustomMedia(image.name, image.url, 'image', source);
  const originalId = read()[0].id;
  moveLibraryMedia([{ ...image, folders: [source] }], source, target, [target]);
  setLegacyFolders([target]);
  expect(read().find((item: { id: string }) => item.id === originalId)).toMatchObject({ folder: target, mediaUrl: image.url });
  expect(paths(image)).toEqual([target]);
});

const options: MaterialFilterOptions = { sourceType: 'ai', mediaCategory: 'all', searchInput: '', sortOrder: 'newest' };

it('saves large inline history media as file references within the local storage quota', async () => {
  const inline = 'data:image/png;base64,' + 'YWFh'.repeat(4000);
  const write = localStorage.setItem.bind(localStorage);
  vi.spyOn(localStorage, 'setItem').mockImplementation((key, value) => {
    if (value.length > 10000) throw new DOMException('quota', 'QuotaExceededError');
    write(key, value);
  });
  vi.mocked(uploadStudioFile).mockResolvedValue('/storage/large-history.png');
  await collectCustomMedia('影卫', inline, 'image', '人物/男/青年', false, ['男', '青年'], '主角');
  expect(uploadStudioFile).toHaveBeenCalledTimes(1);
  expect(vi.mocked(uploadStudioFile).mock.calls[0][0].type).toBe('image/png');
  expect(read()).toEqual([expect.objectContaining({ name: '影卫', description: '主角', mediaUrl: '/storage/large-history.png', coverUrl: '/storage/large-history.png' })]);
  expect(localStorage.getItem('beike.custom_assets')).not.toContain('data:');
});

it('compacts legacy inline files and their moved categories without changing record identity', async () => {
  const inline = 'data:image/png;base64,YmI=';
  const original = { id: 'legacy-file', category: 'file', name: '旧角色', mediaKind: 'image', mediaUrl: inline, coverUrl: inline, folder: '人物/男/青年', createdAt: 1, updatedAt: 2 };
  const placement = { id: 'legacy-move', category: 'file', name: '旧角色', placementKey: 'image|' + inline, placementFolders: ['我的文件夹/角色'], createdAt: 1, updatedAt: 2 };
  localStorage.setItem('beike.custom_assets', JSON.stringify([original, placement]));
  vi.mocked(uploadStudioFile).mockResolvedValue('/storage/legacy.png');
  await collectCustomMedia('新角色', '/storage/new.png', 'image', '人物/女/青年', false);
  expect(uploadStudioFile).toHaveBeenCalledTimes(1);
  expect(read().find((row: { id: string }) => row.id === original.id)).toEqual({ ...original, mediaUrl: '/storage/legacy.png', coverUrl: '/storage/legacy.png' });
  expect(paths({ ...image, url: '/storage/legacy.png' })).toEqual(['我的文件夹/角色']);
});

it('leaves existing records intact and sends no update event when media persistence fails', async () => {
  const inline = 'data:image/png;base64,Y2M=';
  const before = JSON.stringify([{ id: 'old', category: 'file', mediaUrl: inline, name: '保留' }]);
  localStorage.setItem('beike.custom_assets', before);
  vi.mocked(uploadStudioFile).mockRejectedValue(new Error('上传失败'));
  const event = vi.fn();
  window.addEventListener('beike:custom_assets_updated', event);
  await expect(collectCustomMedia('新素材', '/storage/new.png', 'image', '人物', false)).rejects.toThrow('上传失败');
  expect(localStorage.getItem('beike.custom_assets')).toBe(before);
  expect(event).not.toHaveBeenCalled();
});

it('merges edits made during an upload and deduplicates repeated inline saves', async () => {
  const inline = 'data:image/png;base64,ZGQ=';
  let resolve!: (url: string) => void;
  vi.mocked(uploadStudioFile).mockImplementation(() => new Promise<string>(done => { resolve = done; }));
  const pending = collectCustomMedia('历史角色', inline, 'image', '人物', false);
  await vi.waitFor(() => expect(uploadStudioFile).toHaveBeenCalledTimes(1));
  await collectCustomMedia('同期素材', '/storage/concurrent.png', 'image', '人物', false);
  resolve('/storage/history.png');
  await pending;
  await collectCustomMedia('改名角色', inline, 'image', '人物', false);
  expect(read()).toHaveLength(2);
  expect(read().map((row: { name: string }) => row.name)).toEqual(['改名角色', '同期素材']);
  expect(uploadStudioFile).toHaveBeenCalledTimes(1);
});

it('keeps both records when two collections finish concurrently', async () => {
  await Promise.all([
    collectCustomMedia('角色一', '/storage/one.png', 'image', '人物', false),
    collectCustomMedia('角色二', '/storage/two.png', 'image', '人物', false),
  ]);
  expect(read().map((row: { name: string }) => row.name).sort()).toEqual(['角色一', '角色二']);
});

it('persists temporary blob media instead of saving a URL that expires on reload', async () => {
  const fetch = vi.fn().mockResolvedValue(new Response(new Blob(['audio'], { type: 'audio/wav' })));
  vi.stubGlobal('fetch', fetch);
  vi.mocked(uploadStudioFile).mockResolvedValue('/storage/voice.wav');
  await collectCustomMedia('人声', 'blob:http://localhost/test-voice', 'audio', '声音/人声', false);
  expect(fetch).toHaveBeenCalledWith('blob:http://localhost/test-voice', { signal: expect.any(AbortSignal) });
  expect(read()[0]).toMatchObject({ mediaKind: 'audio', mediaUrl: '/storage/voice.wav' });
  expect(read()[0].coverUrl).toBeUndefined();
});

it('does not recreate a folder deleted while the media upload is pending', async () => {
  const folder = '我的文件夹/待删除';
  setLegacyFolders([folder]);
  let resolve!: (url: string) => void;
  vi.mocked(uploadStudioFile).mockImplementation(() => new Promise<string>(done => { resolve = done; }));
  const pending = collectCustomMedia('角色', 'data:image/png;base64,ZWU=', 'image', folder);
  await vi.waitFor(() => expect(uploadStudioFile).toHaveBeenCalledTimes(1));
  setLegacyFolders([]);
  resolve('/storage/deleted-folder.png');
  await expect(pending).rejects.toThrow('收藏文件夹已删除');
  expect(read()).toEqual([]);
});

it('preserves the directory and reports remaining quota failures without reporting success', async () => {
  await collectCustomMedia('原素材', '/storage/old.png', 'image', '人物', false);
  const before = localStorage.getItem('beike.custom_assets');
  const event = vi.fn();
  window.addEventListener('beike:custom_assets_updated', event);
  vi.spyOn(localStorage, 'setItem').mockImplementation(() => { throw new DOMException('quota', 'QuotaExceededError'); });
  await expect(collectCustomMedia('新素材', '/storage/new.png', 'image', '人物', false)).rejects.toThrow('现有素材已保留');
  expect(localStorage.getItem('beike.custom_assets')).toBe(before);
  expect(event).not.toHaveBeenCalled();
});

describe('material filtering and timeline', () => {
  it('keeps generated reference-based results out of uploads and uploads out of AI results', () => {
    const generated = { id: 'generated', resultUrl: '/result.png', referenceImageUrl: '/reference.png' };
    const uploaded = { id: 'uploaded', resultUrl: '/upload.png', isUploaded: true };
    const tasks = [generated, uploaded];
    expect(filterMaterialTasks(tasks, { ...options, sourceType: 'uploaded' })).toEqual([uploaded]);
    expect(filterMaterialTasks(tasks, options)).toEqual([generated]);
  });

  it('hides failures even with result URLs while preserving pending and running tasks', () => {
    const tasks = [
      { id: 'failed', status: 'FAILURE', resultUrl: '/failed.png' },
      { id: 'failed-doc', status: 'FAILURE', mediaType: 'document', prompt: '方案' },
      { id: 'pending', status: 'PENDING' },
      { id: 'running', status: 'IN_PROGRESS' },
      { id: 'success', status: 'SUCCESS', resultUrl: '/result.png' },
    ];
    expect(filterMaterialTasks(tasks, options).map(task => task.id)).toEqual(['pending', 'running', 'success']);
    expect(groupTasksByTimeline(filterMaterialTasks(tasks.slice(0, 2), options), 'newest')).toEqual([]);
    expect(tasks).toHaveLength(5);
  });

  it('combines media, search and completion filters without changing the input', () => {
    const tasks = [
      { id: 'video', title: '产品 Video', mediaType: 'video', resultUrl: '/video.mp4', createdAt: 2 },
      { id: 'image', title: '产品 Image', mediaType: 'image', resultUrl: '/image.png', createdAt: 3 },
      { id: 'failed', title: '产品 Video', mediaType: 'video', status: 'FAILURE', createdAt: 4 },
    ];
    expect(filterMaterialTasks(tasks, { ...options, mediaCategory: 'video', searchInput: ' VIDEO ', statusFilter: 'completed' }).map((task) => task.id)).toEqual(['video']);
    expect(tasks.map((task) => task.id)).toEqual(['video', 'image', 'failed']);
  });

  it('finds a prompt beyond the abbreviated title while respecting the media filter', () => {
    const tasks = [
      { id: 'image', mediaType: 'image', title: '海面', prompt: '海面上出现一艘蓝色小船' },
      { id: 'video', mediaType: 'video', title: '小船', prompt: '镜头推进' },
    ];
    expect(filterMaterialTasks(tasks, { ...options, mediaCategory: 'image', searchInput: '小船' }).map(task => task.id)).toEqual(['image']);
  });

  it('orders today, yesterday and earlier dates in both chronological directions', () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2026, 9, 26, 12));
    const tasks = [26, 25, 24].map((day) => ({ id: String(day), createdAt: new Date(2026, 9, day, 10).getTime() }));
    expect(groupTasksByTimeline(tasks, 'newest').map((group) => group.key)).toEqual(['today', 'yesterday', '2026-10-24']);
    expect(groupTasksByTimeline(tasks, 'oldest').map((group) => group.key)).toEqual(['2026-10-24', 'yesterday', 'today']);
  });

  it('uses calendar boundaries for today and excludes future records from the time filter', () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2026, 9, 26, 12));
    const tasks = [25, 26, 27].map((day) => ({ id: String(day), createdAt: new Date(2026, 9, day, 10).getTime() }));
    expect(filterMaterialTasks(tasks, { ...options, timeFilter: 'today' }).map((task) => task.id)).toEqual(['26']);
    expect(filterMaterialTasks(tasks, { ...options, timeFilter: 'yesterday' }).map((task) => task.id)).toEqual(['25']);
  });

  it('preserves global alphabetical order across dates instead of regrouping by time', () => {
    const tasks = [{ id: 'z', title: 'Z', createdAt: 20 }, { id: 'a', title: 'A', createdAt: 10 }];
    const sorted = filterMaterialTasks(tasks, { ...options, sortOrder: 'name' });
    expect(groupTasksByTimeline(sorted, 'name').flatMap((group) => group.tasks.map((task) => task.id))).toEqual(['a', 'z']);
    expect(groupTasksByTimeline([], 'name')).toEqual([]);
  });

  it('filters by in-progress status and aspect ratio when requested', () => {
    const tasks = [
      { id: 'wide-done', mediaType: 'image', resultUrl: '/wide.png', aspectRatio: '16:9', createdAt: 10 },
      { id: 'square-done', mediaType: 'image', resultUrl: '/square.png', aspectRatio: '1:1', createdAt: 20 },
      { id: 'wide-pending', mediaType: 'image', status: 'IN_PROGRESS', aspectRatio: '16:9', createdAt: 30 },
    ];
    expect(filterMaterialTasks(tasks, { ...options, aspectFilter: '16:9' }).map(task => task.id)).toEqual(['wide-pending', 'wide-done']);
    expect(filterMaterialTasks(tasks, { ...options, statusFilter: 'in_progress', aspectFilter: '16:9' }).map(task => task.id)).toEqual(['wide-pending']);
    expect(filterMaterialTasks(tasks, { ...options, statusFilter: 'completed', aspectFilter: '16:9' }).map(task => task.id)).toEqual(['wide-done']);
  });
});
