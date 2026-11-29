import type { BrowserLocale } from './browser-fixtures';
import type { Page } from '@playwright/test';
import { checkAfterSwitchAndReload, expect, test } from './browser-fixtures';

const settingsCopy = {
  'zh-CN': {
    dialog: "设置",
    api: "API 接入", configureKey: "配置 API 密钥",
    add: "手动添加模型", modelTitle: "添加自定义模型", modelClose: "关闭添加模型",
    modelName: "显示名称", modelId: "模型 ID", required: "请填写模型 ID",
    save: "保存模型",
  },
  'en-US': {
    dialog: "Settings",
    api: "API Access", configureKey: "Configure API key",
    add: "Add model manually", modelTitle: "Add custom model", modelClose: "Close add model dialog",
    modelName: "Display name", modelId: "Model ID", required: "Enter a model ID.",
    save: "Save model",
  },
  'ja-JP': {
    dialog: "設定",
    api: "API 連携", configureKey: "API キーを設定",
    add: "モデルを手動で追加", modelTitle: "カスタムモデルを追加", modelClose: "モデル追加を閉じる",
    modelName: "表示名", modelId: "モデル ID", required: "モデル ID を入力してください。",
    save: "モデルを保存",
  },
  'ko-KR': {
    dialog: "설정",
    api: "API 연동", configureKey: "API 키 설정",
    add: "모델 수동 추가", modelTitle: "사용자 지정 모델 추가", modelClose: "모델 추가 닫기",
    modelName: "표시 이름", modelId: "모델 ID", required: "모델 ID를 입력하세요.",
    save: "모델 저장",
  },
};

const libraryCopy = {
  'zh-CN': {
    library: "资产", mediaTab: "素材库",
    character: "角色", scene: "场景", prop: "道具", sound: "声音", actions: "动作",
    addCharacter: "新增角色", addAction: "新增动作",
  },
  'en-US': {
    library: "Materials", mediaTab: "Media library",
    character: "Character", scene: "Scenes", prop: "Props", sound: "Sound", actions: "Actions",
    addCharacter: "Add Character", addAction: "Add Action",
  },
  'ja-JP': {
    library: "素材", mediaTab: "素材ライブラリ",
    character: "キャラクター", scene: "シーン", prop: "小道具", sound: "サウンド", actions: "アクション",
    addCharacter: "キャラクター追加", addAction: "アクション追加",
  },
  'ko-KR': {
    library: "소재", mediaTab: "소재 라이브러리",
    character: "캐릭터", scene: "장면", prop: "소품", sound: "사운드", actions: "동작",
    addCharacter: "캐릭터 추가", addAction: "동작 추가",
  },
};

const backupCopy = {
  'zh-CN': {
    tools: "更多工具", exportProject: "导出项目", title: "导出画布项目",
    preparing: "正在准备项目…", processing: "处理中…", exported: "已发起完整项目备份下载",
    close: "关闭",
  },
  'en-US': {
    tools: "More tools", exportProject: "Export project", title: "Export canvas project",
    preparing: "Preparing project…", processing: "Processing…", exported: "Project backup download started",
    close: "Close",
  },
  'ja-JP': {
    tools: "その他のツール", exportProject: "プロジェクトをエクスポート", title: "キャンバスプロジェクトを書き出す",
    preparing: "プロジェクトを準備中…", processing: "処理中…", exported: "プロジェクトのバックアップのダウンロードを開始しました",
    close: "閉じる",
  },
  'ko-KR': {
    tools: "추가 도구", exportProject: "프로젝트 내보내기", title: "캔버스 프로젝트 내보내기",
    preparing: "프로젝트 준비 중…", processing: "처리 중…", exported: "프로젝트 백업 다운로드를 시작했습니다",
    close: "닫기",
  },
};

test.use({ actionTimeout: 10_000 });

async function openSettings(page: Page, copy: (typeof settingsCopy)[BrowserLocale]) {
  await page.locator('main').first().waitFor();
  await page.keyboard.press('Control+,');
  const settings = page.getByRole('dialog', { name: copy.dialog, exact: true });
  await expect(settings).toBeVisible();
  return settings;
}

test('localizes manual model entry after switching languages and reloading', async ({ page }) => {
  await checkAfterSwitchAndReload(page, '/', async locale => {
    const copy = settingsCopy[locale];
    const settings = await openSettings(page, copy);
    await settings.getByRole('button', { name: copy.api, exact: true }).click();
    await settings.getByRole('button', { name: /Comfly/ }).click();
    await settings.getByRole('button', { name: copy.configureKey, exact: true }).click();
    await settings.getByRole('button', { name: copy.add, exact: true }).click();
    const model = page.getByRole('dialog', { name: copy.modelTitle, exact: true });
    await expect(model.getByRole('textbox', { name: copy.modelName, exact: true })).toBeVisible();
    await expect(model.getByRole('textbox', { name: copy.modelId, exact: true })).toBeVisible();
    await model.getByRole('button', { name: copy.save, exact: true }).click();
    await expect(model.getByRole('alert')).toHaveText(copy.required);
    await model.getByRole('button', { name: copy.modelClose, exact: true }).click();
    await expect(model).toBeHidden();
    await page.keyboard.press('Escape');
    await expect(settings).toBeHidden();
  });
});

test('localizes dedicated media library categories and add cards after switching languages and reloading', async ({ page }) => {
  await page.route('**/api/catalog/assets/library?*', route => route.fulfill({ json: { success: true, assets: [], total: 0 } }));
  await page.route('**/api/sales/studio-assets', route => route.fulfill({ json: { success: true } }));
  await page.route('**/api/sales/scripts', route => route.fulfill({ json: { success: true, items: [] } }));
  await checkAfterSwitchAndReload(page, '/', async locale => {
    const copy = libraryCopy[locale];
    await page.getByRole('navigation').first().getByRole('button', { name: copy.library, exact: true }).click();
    await page.getByRole('link', { name: copy.mediaTab, exact: true }).click();
    await expect(page.getByRole('button', { name: copy.character, exact: true })).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByRole('button', { name: copy.scene, exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: copy.prop, exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: copy.sound, exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: copy.addCharacter, exact: true })).toBeVisible();
    await page.getByRole('button', { name: copy.actions, exact: true }).click();
    await expect(page.getByRole('button', { name: copy.addAction, exact: true })).toBeVisible();
  });
});

test('localizes canvas backup progress after switching languages and reloading', async ({ page }) => {
  const imageUrl = '/storage/local/browser-test/language-backup.png';
  const project = {
    id: 'language-backup', title: 'Language backup fixture', createdAt: 1, updatedAt: 2,
    viewport: { x: 0, y: 0, zoom: 1 },
    nodes: [{ id: 'photo', type: 'image', title: 'Fixture', x: 150, y: 240, width: 220, height: 160, createdAt: 1, imageUrl }],
  };
  await page.addInitScript(project => {
    localStorage.setItem('beike_canvas_projects_store', JSON.stringify({ version: 0, state: { projects: [project] } }));
  }, project);

  let mediaReady: Promise<void> | undefined;
  await page.route('**' + imageUrl, async route => {
    await mediaReady;
    await route.fulfill({ path: 'src/client/public/app_logo.png' });
  });

  await checkAfterSwitchAndReload(page, '/?view=canvas&project=' + project.id, async locale => {
    const copy = backupCopy[locale];
    await expect(page.getByTestId('canvas-viewport')).toBeVisible();
    await page.getByRole('button', { name: copy.tools, exact: true }).click();
    await page.getByRole('button', { name: copy.exportProject, exact: true }).click();
    const dialog = page.getByRole('dialog', { name: copy.title, exact: true });
    const release = Promise.withResolvers<void>();
    mediaReady = release.promise;
    const download = page.waitForEvent('download');
    try {
      await dialog.getByRole('button', { name: copy.exportProject, exact: true }).click();
      await expect(dialog.getByRole('status')).toHaveText(copy.preparing);
      await expect(dialog.getByRole('button', { name: copy.processing, exact: true })).toBeDisabled();
    } finally {
      release.resolve();
      mediaReady = undefined;
    }
    const backup = await download;
    expect(await backup.failure()).toBeNull();
    await expect(dialog.getByRole('status')).toHaveText(copy.exported);
    await dialog.getByRole('button', { name: copy.close, exact: true }).click();
  });
});

test('localizes stock backgrounds and built-in skill cards', async ({ page }) => {
  const copy = {
    'zh-CN': { appearance: '外观与主题', customize: '定制「气旋碎片」参数', field: '碎片颜色', preset: '紫晶气旋', close: '关闭', skill: '提示词提取' },
    'en-US': { appearance: 'Appearance', customize: 'Customize Cyclone Shards', field: 'Shard color', preset: 'Amethyst cyclone', close: 'Close', skill: 'Prompt Extraction' },
    'ja-JP': { appearance: '外観とテーマ', customize: '「旋風の欠片」をカスタマイズ', field: '欠片の色', preset: 'アメジストの旋風', close: '閉じる', skill: 'プロンプト抽出' },
    'ko-KR': { appearance: '화면 및 테마', customize: '소용돌이 조각 커스터마이즈', field: '조각 색상', preset: '자수정 회오리', close: '닫기', skill: '프롬프트 추출' },
  };
  await checkAfterSwitchAndReload(page, '/?view=skills', async locale => {
    const labels = copy[locale];
    await expect(page.getByText(labels.skill, { exact: true })).toBeVisible();
    const settings = await openSettings(page, settingsCopy[locale]);
    await settings.getByRole('button', { name: labels.appearance, exact: true }).click();
    await settings.getByRole('button', { name: labels.customize, exact: true }).click();
    await expect(settings.getByText(labels.field, { exact: true })).toBeVisible();
    await settings.locator('[data-studio-select="preset"] button').click();
    await expect(page.getByRole('option', { name: labels.preset, exact: true })).toBeAttached();
    await settings.getByRole('button', { name: labels.close, exact: true }).click();
  });
});

test('applies the selected background on the creation home and conversation', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('beike_theme', 'dark'));
  await page.goto('/');
  const home = page.locator('[data-hub-scroll]');
  const conversation = page.locator('[data-view-panel="generate"] > div');
  const shards = page.locator('[data-app-background="shards"] .aero-shards-canvas');
  const dots = page.locator('[data-app-background="dots"] .dot-grid__canvas');
  const copy = settingsCopy['zh-CN'];

  const selectBackground = async (name: string) => {
    const settings = await openSettings(page, copy);
    await settings.getByRole('button', { name: '外观与主题', exact: true }).click();
    await settings.getByRole('button', { name: `使用「${name}」背景`, exact: true }).click();
    await settings.getByRole('button', { name: '关闭', exact: true }).click();
    await expect(settings).toBeHidden();
  };

  await expect(home).toBeVisible();
  await selectBackground('气旋碎片');
  await expect(shards).toBeVisible();
  await expect(home).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');

  await page.getByRole('button', { name: '新建对话', exact: true }).click();
  await expect(conversation).toBeVisible();
  await expect(shards).toBeVisible();
  await expect(conversation).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
  await selectBackground('工程点阵');
  await expect(dots).toBeVisible();
  await expect(shards).toHaveCount(0);

  await page.getByRole('navigation', { name: '主导航' }).getByRole('button', { name: '创作', exact: true }).click();
  await page.reload();
  await expect(home).toBeVisible();
  await expect(dots).toBeVisible();
  await selectBackground('系统内置');
  await expect(dots).toHaveCount(0);
  await expect(home).toHaveCSS('background-color', 'rgb(17, 19, 24)');
});
