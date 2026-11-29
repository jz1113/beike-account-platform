import { checkAfterSwitchAndReload, expect, switchDisplayLanguage, test } from './browser-fixtures';

const labels = {
  'zh-CN': {
    heading: "把想法，交给 Agent", placeholder: "描述你想创作的内容，也可以上传参考素材",
    mediaType: "素材类型", search: "搜索作品",
    searchPlaceholder: "搜索作品、提示词或作者", clearSearch: "清除作品搜索",
    noMatches: "没有找到匹配的作品", closePreview: "关闭作品预览",
    all: "全部", image: "图片",
    video: "视频", imagePrompt: "图片提示词",
    recreate: "做同款", useImage: "用作参考图",
  },
  'en-US': {
    heading: "Bring your ideas to the Agent", placeholder: "Describe what you want to create or upload reference media",
    mediaType: "Media type", search: "Search works",
    searchPlaceholder: "Search works, prompts or creators", clearSearch: "Clear gallery search",
    noMatches: "No matching works", closePreview: "Close work preview",
    all: "All", image: "Images",
    video: "Videos", imagePrompt: "Image prompt",
    recreate: "Recreate", useImage: "Use as image reference",
  },
  'ja-JP': {
    heading: "アイデアを、エージェントに", placeholder: "作りたいものを入力するか、参照素材をアップロード",
    mediaType: "素材の種類", search: "作品を検索",
    searchPlaceholder: "作品・プロンプト・作者を検索", clearSearch: "作品検索をクリア",
    noMatches: "一致する作品がありません", closePreview: "作品プレビューを閉じる",
    all: "すべて", image: "画像",
    video: "動画", imagePrompt: "画像プロンプト",
    recreate: "同じ設定で作る", useImage: "参照画像に使う",
  },
  'ko-KR': {
    heading: "아이디어를 에이전트에 맡겨 보세요", placeholder: "만들고 싶은 내용을 입력하거나 참조 소재를 올려 주세요",
    mediaType: "소재 유형", search: "작품 검색",
    searchPlaceholder: "작품, 프롬프트 또는 제작자 검색", clearSearch: "작품 검색어 지우기",
    noMatches: "일치하는 작품이 없습니다", closePreview: "작품 미리 보기 닫기",
    all: "전체", image: "이미지",
    video: "동영상", imagePrompt: "이미지 프롬프트",
    recreate: "같은 설정으로 만들기", useImage: "참조 이미지로 사용",
  },
};

test('downloads only the selected optional language and restores it after reload', async ({ page }) => {
  const requested: string[] = [];
  page.on('request', request => {
    const match = /\/assets\/(en-US|ja-JP|ko-KR)-[^/]+\.js/.exec(request.url());
    if (match) requested.push(match[1]);
  });
  await page.goto('/');
  await expect(page.getByRole('heading', { level: 1, name: labels['zh-CN'].heading, exact: true })).toBeVisible();
  expect(requested).toEqual([]);
  await switchDisplayLanguage(page, 'zh-CN', 'en-US');
  await expect(page.getByRole('heading', { level: 1, name: labels['en-US'].heading, exact: true })).toBeVisible();
  expect(requested).toContain('en-US');
  expect(requested).not.toContain('ja-JP');
  expect(requested).not.toContain('ko-KR');
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('lang', 'en-US');
  await expect(page.getByRole('heading', { level: 1, name: labels['en-US'].heading, exact: true })).toBeVisible();
});

test('a failed language download keeps the current page and unsent draft', async ({ page }) => {
  await page.goto('/');
  const prompt = page.locator('[data-prompt-composer]:visible').getByRole('textbox');
  await expect(prompt).toBeVisible();
  await prompt.fill('保留这个尚未发送的创作要求');
  let navigations = 0;
  page.on('request', request => {
    if (request.isNavigationRequest() && request.frame() === page.mainFrame()) navigations += 1;
  });
  await page.route('**/assets/en-US-*.js', route => route.abort('failed'));
  await page.keyboard.press('Control+,');
  const settings = page.getByRole('dialog', { name: '设置', exact: true });
  await settings.getByRole('button', { name: '语言', exact: true }).click();
  await settings.locator('button[lang="en-US"]').click();
  await expect(settings.getByRole('alert')).toContainText('语言加载失败');
  await expect(page.locator('html')).toHaveAttribute('lang', 'zh-CN');
  expect(navigations).toBe(0);
  await settings.getByRole('button', { name: '关闭', exact: true }).click();
  await expect(prompt).toHaveText('保留这个尚未发送的创作要求');
});

test('localizes the creation homepage and work details after switching languages and reloading', async ({ page }) => {
  const imageTitle = '山野都会 · 春季艾草面包';
  const videoTitle = '穿搭开箱 · 连衣裙瞬间换装';
  await checkAfterSwitchAndReload(page, '/', async locale => {
    const copy = labels[locale];
    await expect(page.getByRole('heading', { level: 1, name: copy.heading, exact: true })).toBeVisible();
    const prompt = page.locator('[data-prompt-composer]:visible').getByRole('textbox');
    await expect(prompt).toBeVisible();
    await expect(prompt).toHaveAttribute('data-placeholder', copy.placeholder);
    await expect(prompt).toHaveAttribute('aria-placeholder', copy.placeholder);

    const filters = page.getByRole('tablist', { name: copy.mediaType, exact: true });
    const all = filters.getByRole('tab', { name: copy.all, exact: true });
    const images = filters.getByRole('tab', { name: copy.image, exact: true });
    const videos = filters.getByRole('tab', { name: copy.video, exact: true });
    const image = page.getByRole('button', { name: imageTitle, exact: true });
    const video = page.getByRole('button', { name: videoTitle, exact: true });
    await expect(all).toHaveAttribute('aria-selected', 'true');
    await videos.click();
    await expect(videos).toHaveAttribute('aria-selected', 'true');
    await expect(video).toBeVisible();
    await expect(image).toBeHidden();
    await images.click();
    await expect(images).toHaveAttribute('aria-selected', 'true');
    await expect(video).toBeHidden();
    await expect(image).toBeVisible();

    const search = page.getByRole('searchbox', { name: copy.search, exact: true });
    await expect(search).toHaveAttribute('placeholder', copy.searchPlaceholder);
    await search.fill('no-work-matches-this-fixture');
    await expect(page.getByText(copy.noMatches, { exact: true })).toBeVisible();
    await expect(image).toBeHidden();
    await page.getByRole('button', { name: copy.clearSearch, exact: true }).click();
    await expect(image).toBeVisible();

    await image.click();
    const detail = page.getByRole('dialog', { name: imageTitle, exact: true });
    await expect(detail.getByText(copy.imagePrompt, { exact: true })).toBeVisible();
    await expect(detail.getByRole('button', { name: copy.recreate, exact: true })).toBeEnabled();
    await expect(detail.getByRole('button', { name: copy.useImage, exact: true })).toBeEnabled();
    await expect(detail.getByRole('button', { name: copy.closePreview, exact: true })).toHaveCount(0);
    await page.keyboard.press('Escape');
    await expect(detail).toBeHidden();
    await expect(image).toBeFocused();
    await image.press('Enter');
    await expect(detail).toBeVisible();
    await detail.click({ position: { x: 4, y: 4 } });
    await expect(detail).toBeHidden();
    await all.click();
    await expect(all).toHaveAttribute('aria-selected', 'true');
  });
});
