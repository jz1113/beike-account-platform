import type { Page } from '@playwright/test';
import type { CanvasNode } from '../../../src/client/features/canvas/model/types';
import { checkAfterSwitchAndReload, expect, test } from './browser-fixtures';

const nodeCopy = {
  'zh-CN': {
    appId: "应用 ID", workflowId: "工作流 ID",
    addParameter: "添加参数", nodeIdNumber: "节点 ID 1",
    fieldNumber: "字段名 1", chooseMaterial: "选择 3D 材质模式",
    geometry: "几何", addColumn: "添加列", detail: "细节程度",
    startUpscale: "开始高清放大", motionQuality: "动作迁移画质",
    originalAudio: "保留原声", panoramaCapture: "当前画面拍照",
    selectModel: "选择 3D 模型", generate: "生成",
    open: "打开", director: "3D导演台",
    buildDescription: "搭建描述", generateScene: "生成布景",
    startBreakdown: "开始拆解", connectVideo: "连接一个视频节点开始",
    back: "返回",
  },
  'en-US': {
    appId: "App ID", workflowId: "Workflow ID",
    addParameter: "Add parameter", nodeIdNumber: "Node ID 1",
    fieldNumber: "Field name 1", chooseMaterial: "Select 3D material mode",
    geometry: "Geometry", addColumn: "Add column", detail: "Level of detail",
    startUpscale: "Start upscaling", motionQuality: "Motion control resolution",
    originalAudio: "Keep original audio", panoramaCapture: "Capture current view",
    selectModel: "Select 3D model", generate: "Generate",
    open: "Open", director: "3D Director",
    buildDescription: "Scene description", generateScene: "Generate set",
    startBreakdown: "Start breakdown", connectVideo: "Connect a video node to start",
    back: "Back",
  },
  'ja-JP': {
    appId: "アプリ ID", workflowId: "ワークフロー ID",
    addParameter: "パラメーターを追加", nodeIdNumber: "ノード ID 1",
    fieldNumber: "フィールド名 1", chooseMaterial: "3D マテリアルモードを選択",
    geometry: "ジオメトリ", addColumn: "列を追加", detail: "細かさ",
    startUpscale: "高解像度化を開始", motionQuality: "モーションコントロールの解像度",
    originalAudio: "元の音声を保持", panoramaCapture: "現在のビューを撮影",
    selectModel: "3D モデルを選択", generate: "生成",
    open: "開く", director: "3D ディレクター",
    buildDescription: "シーンの説明", generateScene: "セットを生成",
    startBreakdown: "分解を開始", connectVideo: "動画ノードを接続して開始",
    back: "戻る",
  },
  'ko-KR': {
    appId: "앱 ID", workflowId: "워크플로 ID",
    addParameter: "매개변수 추가", nodeIdNumber: "노드 ID 1",
    fieldNumber: "필드 이름 1", chooseMaterial: "3D 재질 모드 선택",
    geometry: "지오메트리", addColumn: "열 추가", detail: "세부 수준",
    startUpscale: "업스케일 시작", motionQuality: "모션 제어 해상도",
    originalAudio: "원본 오디오 유지", panoramaCapture: "현재 보기 캡처",
    selectModel: "3D 모델 선택", generate: "생성",
    open: "열기", director: "3D 디렉터",
    buildDescription: "장면 설명", generateScene: "세트 생성",
    startBreakdown: "분석 시작", connectVideo: "비디오 노드를 연결해 시작",
    back: "뒤로",
  },
};

const errorsCopy = {
  'zh-CN': {
    rateLimit: "请求过于频繁，请稍后重试。", unavailable: "服务暂不可用（HTTP 503），请稍后重试。",
    quota: "余额或配额不足，请检查服务账户。", timeout: "服务响应超时，请稍后重试。",
  },
  'en-US': {
    rateLimit: "Too many requests. Try again shortly.", unavailable: "The service is temporarily unavailable (HTTP 503). Try again shortly.",
    quota: "Insufficient balance or quota. Check your service account.", timeout: "The service timed out. Try again shortly.",
  },
  'ja-JP': {
    rateLimit: "リクエストが多すぎます。しばらくしてから再試行してください。", unavailable: "サービスは一時的に利用できません（HTTP 503）。しばらくしてから再試行してください。",
    quota: "残高または利用枠が不足しています。サービスのアカウントを確認してください。", timeout: "サービスの応答がタイムアウトしました。しばらくしてから再試行してください。",
  },
  'ko-KR': {
    rateLimit: "요청이 너무 많습니다. 잠시 후 다시 시도하세요.", unavailable: "서비스를 일시적으로 이용할 수 없습니다(HTTP 503). 잠시 후 다시 시도하세요.",
    quota: "잔액 또는 할당량이 부족합니다. 서비스 계정을 확인하세요.", timeout: "서비스 응답 시간이 초과되었습니다. 잠시 후 다시 시도하세요.",
  },
};

test.use({ actionTimeout: 10_000 });

function canvasNode(id: string, x: number, y: number, patch: Partial<CanvasNode>): CanvasNode {
  return { id, title: id, x, y, type: 'note', width: 280, height: 220, createdAt: 1, ...patch };
}

async function seedProject(page: Page, nodes: CanvasNode[]) {
  const id = 'advanced-canvas-language';
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.setViewportSize({ width: 1700, height: 1000 });
  await page.addInitScript(project => {
    if (sessionStorage.getItem(project.id)) return;
    localStorage.setItem('beike_canvas_projects_store', JSON.stringify({ version: 0, state: { projects: [project] } }));
    sessionStorage.setItem(project.id, '1');
  }, { id, title: 'Canvas language fixture', nodes, viewport: { x: 0, y: 0, zoom: 0.9 }, createdAt: 1, updatedAt: 1 });
  return '/?view=canvas&project=' + id;
}

function card(page: Page, id: string) {
  return page.getByTestId('canvas-viewport').locator(`[data-canvas-node-id="${id}"]`);
}

test('localizes advanced canvas node controls after switching languages and reloading', async ({ page }) => {
  const providerFields = { fields: [{ nodeId: '12', fieldName: 'image', fieldValue: '' }] };
  const url = await seedProject(page, [
    canvasNode('Application fixture', 60, 65, { studioSubType: 'rh-app', specialized: providerFields }),
    canvasNode('Workflow fixture', 370, 65, { studioSubType: 'rh-comfy', specialized: providerFields }),
    canvasNode('Mesh fixture', 685, 65, { studioSubType: 'gen-3d', width: 350 }),
    canvasNode('Motion fixture', 1070, 65, { type: 'drawing', generationKind: 'video', studioSubType: 'motion-control' }),
    canvasNode('Table fixture', 60, 415, { studioSubType: 'table-editor-node', width: 360 }),
    canvasNode('Upscale fixture', 470, 415, { studioSubType: 'jimeng-super-resolution', referenceNodeIds: ['image'] }),
    canvasNode('Panorama fixture', 800, 415, { studioSubType: 'global-perspective', referenceNodeIds: ['image'] }),
    canvasNode('image', 1140, 415, { type: 'image', imageUrl: '/app_logo.png' }),
    canvasNode('Director fixture', 60, 700, { studioSubType: 'director-3d', specialized: { smartBuild: true } }),
    canvasNode('Breakdown fixture', 400, 700, { type: 'prompt', studioSubType: 'video-analyze', width: 360, height: 200 }),
  ]);
  await checkAfterSwitchAndReload(page, url, async locale => {
    const copy = nodeCopy[locale];
    for (const [name, label] of [['Application fixture', copy.appId], ['Workflow fixture', copy.workflowId]]) {
      const provider = page.getByRole('region', { name, exact: true });
      await expect(provider.getByRole('textbox', { name: label, exact: true })).toBeVisible();
      await expect(provider.getByRole('textbox', { name: copy.nodeIdNumber, exact: true })).toHaveValue('12');
      await expect(provider.getByRole('textbox', { name: copy.fieldNumber, exact: true })).toHaveValue('image');
      await expect(provider.getByRole('button', { name: copy.addParameter, exact: true })).toBeVisible();
    }
    await card(page, 'Mesh fixture').getByTestId('drawing-preview').click();
    const mesh = page.locator('[data-three-d-prompt-panel]');
    await expect(mesh.getByRole('button', { name: copy.selectModel, exact: true })).toBeVisible();
    await mesh.getByRole('button', { name: copy.chooseMaterial, exact: true }).click();
    await expect(mesh.getByRole('menuitem', { name: copy.geometry, exact: true })).toBeVisible();
    await mesh.getByRole('button', { name: copy.chooseMaterial, exact: true }).click();

    await card(page, 'Motion fixture').getByTestId('drawing-preview').click();
    await expect(page.getByRole('combobox', { name: copy.motionQuality, exact: true })).toBeVisible();
    await expect(page.getByRole('checkbox', { name: copy.originalAudio, exact: true })).toBeVisible();

    const table = card(page, 'Table fixture');
    await table.getByTestId('drawing-preview').click();
    await expect(table.getByRole('button', { name: copy.addColumn, exact: true })).toBeVisible();

    await card(page, 'Upscale fixture').getByTestId('drawing-preview').click();
    await expect(page.getByRole('spinbutton', { name: copy.detail, exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: copy.startUpscale, exact: true })).toBeVisible();
    await expect(card(page, 'Panorama fixture').getByRole('button', { name: copy.panoramaCapture, exact: true })).toBeVisible();

    const breakdown = card(page, 'Breakdown fixture');
    await expect(breakdown.getByText(copy.connectVideo, { exact: true })).toBeVisible();
    await expect(breakdown.getByRole('button', { name: copy.startBreakdown, exact: true })).toBeDisabled();

    await card(page, 'Director fixture').getByRole('button', { name: copy.open, exact: true }).click();
    const director = page.getByRole('dialog', { name: copy.director, exact: true });
    await expect(director.getByRole('textbox', { name: copy.buildDescription, exact: true })).toBeVisible();
    await expect(director.getByRole('button', { name: copy.generateScene, exact: true })).toBeVisible();
    await director.getByRole('button', { name: copy.back, exact: true }).click();
    await expect(director).toBeHidden();
  });
});

test('localizes canvas service errors after switching languages and reloading', async ({ page }) => {
  const responses = [
    { status: 429, body: { error: '供应商返回的请求详情' }, key: 'rateLimit' },
    { status: 503, body: { error: '供应商返回的维护详情' }, key: 'unavailable' },
    { status: 400, body: { error: { code: 'insufficient_quota', message: '供应商账户详情' } }, key: 'quota' },
    { status: 400, body: { error: '上游处理超时' }, key: 'timeout' },
  ] as const;
  const url = await seedProject(page, [
    canvasNode('Error fixture', 90, 95, { studioSubType: 'rh-app', specialized: { target: '123' } }),
  ]);
  let index = 0;
  await page.route('**/api/generate/canvas-specialized', async route => {
    expect(route.request().method()).toBe('POST');
    expect(route.request().postDataJSON()).toMatchObject({ kind: 'rh-app', target: '123' });
    const { status, body } = responses[index++];
    await route.fulfill({ status, json: { ...body, success: false, submissionRejected: true } });
  });
  await checkAfterSwitchAndReload(page, url, async locale => {
    index = 0;
    const panel = page.getByRole('region', { name: 'Error fixture', exact: true });
    for (const { key, status } of responses) {
      await test.step(`Show the localized ${key} service error`, async () => {
        await panel.getByRole('button', { name: nodeCopy[locale].generate, exact: true }).click();
        const notice = panel.locator('..').locator('[data-canvas-node-error]').getByRole('alert');
        await expect(notice).toContainText(errorsCopy[locale][key]);
        await expect(notice.locator('[data-error-code]')).toHaveText(String(status));
        await expect(notice.getByRole('button')).toHaveCount(0);
        await expect(panel.getByRole('alert')).toHaveCount(0);
      });
    }
    expect(index).toBe(responses.length);
  });
});

test('lighting panel follows both themes and keeps color presets localized', async ({ page }) => {
  const url = await seedProject(page, [
    canvasNode('lighting-image', 220, 160, { type: 'image', imageUrl: '/app_logo.png', width: 320, height: 320 }),
  ]);
  await page.addInitScript(() => {
    if (!localStorage.getItem('beike.locale')) localStorage.setItem('beike.locale', 'en-US');
  });
  await page.goto(url);
  const image = card(page, 'lighting-image');
  const panel = page.locator('[data-lighting-panel]');
  const open = async () => {
    await image.locator('.canvas-media-surface').click();
    await image.getByRole('button', { name: 'Image tools', exact: true }).click();
    await page.getByText('Adjust lighting', { exact: true }).click();
  };
  await open();
  await expect(panel).toHaveCSS('background-color', 'rgb(255, 255, 255)');
  await panel.getByTitle('Choose a light color', { exact: true }).click();
  await expect(panel.getByRole('button', { name: 'Warm sunlight', exact: true })).toBeVisible();
  await panel.getByRole('button', { name: 'Close dialog', exact: true }).click();
  await page.getByRole('button', { name: 'Switch canvas theme', exact: true }).click();
  await open();
  await expect(panel).toHaveCSS('background-color', 'rgb(32, 32, 36)');
});
