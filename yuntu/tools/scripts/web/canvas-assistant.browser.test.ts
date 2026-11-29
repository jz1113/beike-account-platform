import type { Page } from '@playwright/test';
import type { CanvasNode, CanvasProject } from '../../../src/client/features/canvas/model/types';
import type { ClientContext } from '../../../src/shared/contracts/assistant';
import { configureAgentModel, configureModalityModels, expect, languageSwitchOrder, openAssistantDrawer, switchDisplayLanguage, test } from './browser-fixtures';

const otherProject = 'canvas-assistant-beta';
const projectTitle = '海岸线分镜';
const referenceText = '在逆光中从右向左摇摄，第三秒显出海面。';
const draftTitle = '海岸线首镜';
const refImage = '/storage/local/assistant-attachments/canvas-fixture.png';

function canvasNode(id: string, title: string, x: number, fields: Partial<CanvasNode> = {}): CanvasNode {
  return { id, title, x, y: 150, width: 240, height: 210, type: 'prompt', createdAt: 1, ...fields };
}

async function seedProjects(page: Page) {
  const projectId = 'canvas-assistant-' + test.info().testId;
  const project = (id: string, title: string, nodes: CanvasNode[]): CanvasProject => ({
    id, title, nodes, viewport: { x: 0, y: 0, zoom: 1 }, createdAt: 1, updatedAt: 2,
  });
  const projects = [
    { ...project(projectId, projectTitle, [
      canvasNode('shot-note', '镜头笔记', 180, { content: referenceText }),
      canvasNode('ref-photo', '海岸参考', 475, { type: 'image', imageUrl: refImage }),
      canvasNode('hidden', '内部原稿', 800, { layerHidden: true, content: '不会发送的旧稿' }),
    ]), edges: [{ id: 'edge-note-image', sourceNodeId: 'ref-photo', targetNodeId: 'shot-note' }] },
    project(otherProject, '另一张画布', [canvasNode('another-note', '不同项目笔记', 180, { content: '其他项目正文' })]),
  ];
  await page.addInitScript(projects => {
    if (localStorage.getItem('fixture-canvas-initialized')) return;
    localStorage.setItem('fixture-canvas-initialized', '1');
    localStorage.setItem('beike_canvas_projects_store', JSON.stringify({ version: 0, state: { projects } }));
    localStorage.setItem('beike_theme', 'dark');
  }, projects);
  await configureAgentModel(page);
  await page.route('**' + refImage, route => route.fulfill({ status: 200, contentType: 'image/svg+xml',
    body: '<svg xmlns="http://www.w3.org/2000/svg" width="80" height="80"><rect width="80" height="80" fill="#447a90"/></svg>' }));
  return projectId;
}

async function openProject(page: Page, id: string, title = projectTitle) {
  await page.goto('/?view=canvas&project=' + id);
  await expect(page.getByRole('heading', { name: title, exact: true })).toBeVisible();
}

test('references actual project nodes, previews a draft, and writes it once after confirmation', async ({ page }) => {
  const projectId = await seedProjects(page);
  const generationRequests: string[] = [];
  page.on('request', req => {
    if (req.method() === 'POST' && /\/api\/generate\//.test(req.url())) generationRequests.push(req.url());
  });
  let submitted: { threadId: string; turnId: string; clientContext: ClientContext; messages: Array<{ attachments?: unknown[] }> } | undefined;
  await page.route('**/api/assistant/turn/start', route => {
    submitted = route.request().postDataJSON();
    const { threadId, turnId } = submitted!;
    return route.fulfill({ headers: { 'content-type': 'text/event-stream' }, body: [
      { type: 'turn/started', turnId, threadId },
      { type: 'item/started', itemId: 'draft', kind: 'toolCall' },
      { type: 'item/toolCall/started', itemId: 'draft', name: 'prepare_canvas_drafts', displayName: '准备画布草稿' },
      { type: 'item/toolCall/completed', itemId: 'draft', name: 'prepare_canvas_drafts', displayName: '准备画布草稿', status: 'done',
        action: { action: 'apply_canvas_drafts', projectId, operationId: 'preview-shots', nodes: [
          { kind: 'video', title: draftTitle, text: '逆光慢摇，展现海面与步道。', referenceIds: ['shot-note', 'ref-photo'] },
        ] } },
      { type: 'item/started', itemId: 'reply', kind: 'agentMessage' },
      { type: 'item/agentMessage/completed', itemId: 'reply', content: '首镜草稿已准备，等你确认。' },
      { type: 'turn/completed', turnId },
    ].map(event => 'data: ' + JSON.stringify(event) + '\n\n').join('') });
  });
  await openProject(page, projectId);
  const board = page.getByTestId('canvas-viewport');
  await board.locator('[data-canvas-node-id="shot-note"]').getByText('镜头笔记', { exact: true }).click({ button: 'right' });
  await page.getByRole('menu', { name: '节点右键菜单' }).getByRole('button', { name: '引用到画布助手' }).click();
  const drawer = page.getByRole('dialog', { name: '贝壳 Agent 助手' });
  await expect(drawer.getByRole('heading', { name: 'Hi，今天一起创作点什么？' })).toBeVisible();
  await expect(drawer.getByRole('button', { name: '助手设置', exact: true })).toHaveCount(0);
  await expect(drawer.getByRole('button', { name: '收起助手', exact: true })).toBeVisible();
  await expect(drawer.getByText('Enter 发送')).toHaveCount(0);
  const input = drawer.getByRole('textbox', { name: '消息内容' });
  await expect(input.locator('[data-mention-name="节点1"]')).toContainText('镜头笔记');
  await input.fill('@节点1 为以下参考准备一个视频节点 @海岸');
  const references = drawer.getByRole('listbox', { name: '可引用画布节点与图片' });
  await expect(references.getByRole('option', { name: /海岸参考/ })).toBeVisible();
  await input.press('Enter');
  await expect(input.locator('[data-mention-name="节点1"]')).toContainText('镜头笔记');
  await expect(input.locator('[data-mention-name="节点2"]')).toContainText('海岸参考');
  await drawer.getByRole('button', { name: '发送消息', exact: true }).click();
  const preview = drawer.getByRole('region', { name: '画布节点草稿' });
  await expect(preview).toBeVisible();
  await preview.getByText(draftTitle).click();
  await expect(preview.getByText('逆光慢摇，展现海面与步道。')).toBeVisible();
  expect(submitted?.threadId?.startsWith(`asst-canvas:${projectId}:`)).toBe(true);
  expect(submitted?.clientContext.workspaceSnapshot).toMatchObject({ projectId, nodeCount: 2,
    references: [{ id: 'shot-note', mentionName: '节点1', text: referenceText }, { id: 'ref-photo', mentionName: '节点2' }],
    connections: [{ from: 'ref-photo', to: 'shot-note' }],
  });
  expect(JSON.stringify(submitted)).not.toContain('不会发送的旧稿');
  expect(submitted?.messages.at(-1)?.attachments).toMatchObject([{ type: 'image', url: refImage, mentionName: '节点2' }]);
  await expect(board.locator('[data-canvas-node-id^="assistant-preview-shots-"]')).toHaveCount(0);
  expect(generationRequests).toEqual([]);
  await preview.getByRole('button', { name: '加入画布', exact: true }).click();
  await expect(preview).toHaveCount(0);
  await expect(board.locator('[data-canvas-node-id="assistant-preview-shots-1"]')).toBeVisible();
  await expect(board.locator('[data-canvas-node-id="assistant-preview-shots-1"]')).toContainText(draftTitle);
  await expect(board.getByRole('button', { name: `选择连线 海岸参考 → ${draftTitle}`, exact: true })).toHaveCount(1);
  expect(generationRequests).toEqual([]);

  await page.reload();
  await expect(board.locator('[data-canvas-node-id="assistant-preview-shots-1"]')).toHaveCount(1);
  await expect(board.getByRole('button', { name: `选择连线 镜头笔记 → ${draftTitle}`, exact: true })).toHaveCount(1);
  const restored = await openAssistantDrawer(page);
  await expect(restored.getByText('首镜草稿已准备，等你确认。', { exact: true })).toBeVisible();
  await expect(restored.getByRole('button', { name: '加入画布', exact: true })).toHaveCount(0);

  await openProject(page, otherProject, '另一张画布');
  const isolated = await openAssistantDrawer(page);
  await isolated.getByRole('button', { name: '历史对话', exact: true }).click();
  await expect(isolated.getByRole('dialog', { name: '历史对话' })).not.toContainText('为以下参考准备');
  await expect(isolated.getByText('首镜草稿已准备，等你确认。', { exact: true })).toHaveCount(0);
});

test('opens the ecommerce canvas from an assistant navigation action', async ({ page }) => {
  const projectId = await seedProjects(page);
  await page.route('**/api/assistant/turn/start', route => {
    const { threadId, turnId } = route.request().postDataJSON();
    return route.fulfill({ contentType: 'text/event-stream', body: [
      { type: 'turn/started', turnId, threadId },
      { type: 'item/toolCall/completed', itemId: 'navigate', name: 'workspace_navigate', status: 'done',
        action: { action: 'navigate', target_view: 'workshop' } },
      { type: 'turn/completed', turnId },
    ].map(event => 'data: ' + JSON.stringify(event) + '\n\n').join('') });
  });

  await openProject(page, projectId);
  const drawer = await openAssistantDrawer(page);
  await drawer.getByRole('textbox', { name: '消息内容' }).fill('打开电商图文画布');
  await drawer.getByRole('button', { name: '发送消息', exact: true }).click();
  await expect(page.getByRole('heading', { name: '商品图文', exact: true })).toBeVisible();
  await expect(page).toHaveURL(/\/canvas\?project=/);
  expect(new URL(page.url()).searchParams.get('project')).not.toBe(projectId);
});

test('retry keeps the original node text after a different node is referenced', async ({ page }) => {
  const projectId = await seedProjects(page);
  const snapshots: unknown[] = [];
  await page.route('**/api/assistant/turn/start', route => {
    snapshots.push(route.request().postDataJSON().clientContext.workspaceSnapshot);
    return snapshots.length === 1
      ? route.fulfill({ status: 400, json: { success: false, error: '测试线路未就绪', submissionNotDispatched: true } })
      : route.fulfill({ json: { success: true, reply: '原引用已恢复' } });
  });
  await openProject(page, projectId);
  const drawer = await openAssistantDrawer(page);
  const input = drawer.getByRole('textbox', { name: '消息内容' });
  await input.fill('阅读 @镜头');
  await drawer.getByRole('option', { name: /镜头笔记/ }).click();
  await drawer.getByRole('button', { name: '发送消息', exact: true }).click();
  await expect(drawer.getByRole('button', { name: '继续重试', exact: true })).toBeVisible();
  await input.fill('@海岸');
  await drawer.getByRole('option', { name: /海岸参考/ }).click();
  await drawer.getByRole('button', { name: '继续重试', exact: true }).click();
  await expect(drawer.getByText('原引用已恢复', { exact: true })).toBeVisible();
  expect(snapshots).toHaveLength(2);
  expect(snapshots[0]).toMatchObject({ references: [{ id: 'shot-note', text: referenceText }] });
  expect(snapshots[1]).toEqual(snapshots[0]);
});

test('places only the confirmed shot and restores its output and receipt after refresh', async ({ page }) => {
  const projectId = await seedProjects(page);
  await configureAgentModel(page);
  await configureModalityModels(page, [{
    modality: 'image',
    models: [{ id: 'gpt-image-2', name: 'GPT-Image-2', modelId: 'gpt-image-2', modality: 'image' }],
  }]);
  const resultUrl = '/storage/local/assistant-attachments/storyboard-result.png';
  await page.route('**' + resultUrl + '*', route => route.fulfill({ contentType: 'image/svg+xml',
    body: '<svg xmlns="http://www.w3.org/2000/svg" width="160" height="90"><rect width="160" height="90" fill="#1f776a"/></svg>' }));
  let submissions = 0;
  await page.route('**/api/generate/image', route => {
    expect(route.request().method()).toBe('POST');
    submissions++;
    return route.fulfill({ json: { success: true, status: 'SUCCESS', taskId: 'fixture-storyboard', resultUrl } });
  });
  await page.route('**/api/assistant/turn/start', route => {
    const { turnId, threadId } = route.request().postDataJSON();
    return route.fulfill({ contentType: 'text/event-stream', body: [
      { type: 'turn/started', turnId, threadId },
      { type: 'item/started', itemId: 'shots', kind: 'toolCall' },
      { type: 'item/toolCall/started', itemId: 'shots', name: 'prepare_canvas_drafts', displayName: '分镜清单' },
      { type: 'item/toolCall/completed', itemId: 'shots', name: 'prepare_canvas_drafts', displayName: '分镜清单', status: 'done',
        action: { action: 'apply_canvas_drafts', projectId, operationId: 'confirm-shots', nodes: [
          { kind: 'image', title: '建立镜头', text: '海岸中景，画幅 16:9', referenceIds: ['shot-note'] },
          { kind: 'image', title: '近景特写', text: '海面反光特写，画幅 16:9', referenceIds: ['shot-note'] },
        ] } },
      { type: 'item/started', itemId: 'reply', kind: 'agentMessage' },
      { type: 'item/agentMessage/completed', itemId: 'reply', content: '分镜清单已就绪。' },
      { type: 'turn/completed', turnId },
    ].map(event => 'data: ' + JSON.stringify(event) + '\n\n').join('') });
  });

  await openProject(page, projectId);
  const drawer = await openAssistantDrawer(page);
  await drawer.getByRole('textbox', { name: '消息内容' }).fill('拆成两个分镜 @镜头');
  await drawer.getByRole('option', { name: /镜头笔记/ }).click();
  await drawer.getByRole('button', { name: '发送消息', exact: true }).click();
  const batch = drawer.getByRole('region', { name: '提示词批量生成' }).filter({ hasText: '共 2 项：2 张图片' });
  await batch.getByRole('button', { name: '展开清单' }).click();
  await batch.getByRole('checkbox', { name: '选择 建立镜头' }).uncheck();
  const board = page.getByTestId('canvas-viewport');
  const selectedNode = board.locator('[data-canvas-node-id="assistant-confirm-shots-2"]');
  await expect(selectedNode).toHaveCount(0);
  expect(submissions).toBe(0);
  await batch.getByRole('button', { name: '并行生成选中的 1 项' }).click();
  await expect(batch.getByRole('status').filter({ hasText: '已完成 1/1' })).toBeVisible();
  await expect(selectedNode.getByRole('img', { name: '绘图结果' })).toBeVisible();
  await expect(board.locator('[data-canvas-node-id="assistant-confirm-shots-1"]')).toHaveCount(0);
  await expect(board.getByRole('button', { name: '选择连线 镜头笔记 → 近景特写' })).toHaveCount(1);
  expect(submissions).toBe(1);

  await page.reload();
  await expect(selectedNode.getByRole('img', { name: '绘图结果' })).toBeVisible();
  const restored = (await openAssistantDrawer(page)).getByRole('region', { name: '提示词批量生成' }).filter({ hasText: '共 2 项：2 张图片' });
  await expect(restored.getByRole('status').filter({ hasText: '已完成 1/1' })).toBeVisible();
  await expect(restored.getByRole('button', { name: '并行生成选中的 1 项' })).toBeVisible();
  expect(submissions).toBe(1);
});

for (const [resolution, size, quality, savedAspect] of [
  ['2K', '2048x1152', 'medium', '16:9'],
  ['2K', '1536x2048', 'medium', '1:2'],
  ['4K', '2560x3200', 'high', '16:9'],
] as const) {
  test(`submits a ${resolution} canvas image with the same model and connected reference (saved ${savedAspect})`, async ({ page }) => {
    const project: CanvasProject = {
      id: 'canvas-portrait-reference', title: '人物三视图', createdAt: 1, updatedAt: 1,
      viewport: { x: 0, y: 0, zoom: 1 },
      nodes: [
        canvasNode('portrait', '上传参考素材', 80, { type: 'image', imageUrl: refImage }),
        canvasNode('sheet', '图片', 410, {
          type: 'drawing', generationKind: 'image', content: '绘制人物三视图，参考',
          referenceNodeIds: ['portrait'],
          drawing: { model: 'gpt-image-2', aspect: savedAspect, quality: 'low', generationQuality: 'high', count: 1, references: [] },
        }),
      ],
      edges: [{ id: 'portrait-to-sheet', sourceNodeId: 'portrait', targetNodeId: 'sheet' }],
    };
    await page.addInitScript(saved => {
      localStorage.setItem('beike_canvas_projects_store', JSON.stringify({ version: 0, state: { projects: [saved] } }));
    }, project);
    await configureModalityModels(page, [{
      modality: 'image', models: [{ id: 'gpt-image-2', name: 'GPT-Image-2', modelId: 'gpt-image-2', modality: 'image' }],
    }]);
    await page.route('**' + refImage + '*', route => route.fulfill({ path: 'src/client/public/app_logo.png' }));
    const submissions: Record<string, unknown>[] = [];
    await page.route('**/api/generate/image', route => {
      submissions.push(route.request().postDataJSON());
      return route.fulfill({ json: { success: true, status: 'SUCCESS', resultUrl: '/app_logo.png' } });
    });
    await openProject(page, project.id, project.title);
    const sheet = page.locator('[data-canvas-node-id="sheet"]');
    await sheet.getByTestId('drawing-preview').click();
    const panel = page.locator('[data-gen-prompt-panel="true"]');
    await panel.locator('[data-gen-dropdown-type="ratio"]').click();
    const parameters = page.getByRole('dialog', { name: '展开生成参数' });
    if (savedAspect === '1:2') await expect(parameters.getByRole('button', { name: '3:4', exact: true })).toHaveAttribute('aria-pressed', 'true');
    for (const retired of ['1:2', '2:1', '9:21']) await expect(parameters.getByRole('button', { name: retired, exact: true })).toHaveCount(0);
    await parameters.getByRole('button', { name: resolution, exact: true }).click();
    await parameters.getByRole('button', { name: resolution === '2K' ? '保留背景' : '透明背景', exact: true }).click();
    if (resolution === '4K') {
      await parameters.getByRole('button', { name: '4:5', exact: true }).click();
      await parameters.getByRole('button', { name: '2张', exact: true }).click();
    }
    await page.keyboard.press('Escape');
    await panel.getByRole('button', { name: '引用图片1', exact: true }).click();
    await expect(panel.getByRole('textbox', { name: '生成提示词' }).locator('[data-mention-media-id="canvas-node:portrait"]')).toBeVisible();
    await panel.getByRole('button', { name: '开始绘图', exact: true }).click();
    await expect(sheet.getByRole('img', { name: '绘图结果' })).toBeVisible();
    const expected = expect.objectContaining({
      model: 'gpt-image-2', size, quality, imageQuality: 'high', useReferenceImage: true,
      images: [expect.stringContaining(refImage)], prompt: expect.stringContaining('@图片1'),
      aspectRatio: resolution === '4K' ? '4:5' : savedAspect === '1:2' ? '3:4' : '16:9',
      ...(resolution === '4K' ? { imageBackground: 'transparent' } : {}),
    });
    await expect.poll(() => submissions).toEqual(resolution === '4K' ? [expected, expected] : [expected]);
    if (resolution === '2K') expect(submissions[0].prompt).toContain('保留第一张参考图的原有背景');
    expect(submissions[0].prompt).not.toContain('canvas-node:');
  });
}

test('renders inline node/skill pills with hash cleanup, keyboard pill navigation, and node reference remapping', async ({ page }) => {
  const imgA = '/storage/local/assistant-attachments/hash-a.png';
  const imgB = '/storage/local/assistant-attachments/hash-b.png';
  const imgC = '/storage/local/assistant-attachments/hash-c.png';
  const customProjId = 'canvas-inline-pills';
  const project: CanvasProject = {
    id: customProjId,
    title: '内联引用画布',
    viewport: { x: 0, y: 0, zoom: 1 },
    createdAt: 1,
    updatedAt: 2,
    nodes: [
      canvasNode('hash-img', '294bdd47ce11665d6b0113f7d8a978f3 - 副本', 140, { type: 'image', imageUrl: imgA }),
      canvasNode('scene-img', '赛博街景', 420, { type: 'image', imageUrl: imgB }),
      canvasNode('extra-img', '备用参考图', 140, { type: 'image', imageUrl: imgC, y: 400 }),
      canvasNode('gen-node', '图片生成', 700, {
        type: 'drawing',
        generationKind: 'image',
        content: '前景 @图片1 融合背景 @图片2',
        referenceNodeIds: ['hash-img', 'scene-img'],
        drawing: { model: 'gpt-image-2', aspect: '16:9', quality: '1K', count: 1, references: [] },
      }),
    ],
    edges: [
      { id: 'e1', sourceNodeId: 'hash-img', targetNodeId: 'gen-node' },
      { id: 'e2', sourceNodeId: 'scene-img', targetNodeId: 'gen-node' },
    ],
  };
  await page.addInitScript(saved => {
    if (localStorage.getItem('fixture-inline-pills')) return;
    localStorage.setItem('fixture-inline-pills', '1');
    localStorage.setItem('beike_canvas_projects_store', JSON.stringify({ version: 0, state: { projects: [saved] } }));
    localStorage.setItem('beike_theme', 'dark');
  }, project);
  await configureAgentModel(page);
  for (const img of [imgA, imgB, imgC]) {
    await page.route('**' + img + '*', route =>
      route.fulfill({
        status: 200,
        contentType: 'image/svg+xml',
        body: '<svg xmlns="http://www.w3.org/2000/svg" width="80" height="80"><rect width="80" height="80" fill="#2c6e8f"/></svg>',
      }),
    );
  }

  await openProject(page, customProjId, '内联引用画布');
  const drawer = await openAssistantDrawer(page);

  const input = drawer.getByRole('textbox', { name: '消息内容' });
  await input.fill('光影 @图片节点');
  const mentionList = drawer.getByRole('listbox', { name: '可引用画布节点与图片' });
  await expect(mentionList.getByRole('option', { name: /图片节点 1 - 副本/ })).toBeVisible();
  await input.press('Enter');
  const nodePill = input.locator('[data-mention-name="节点1"]');
  await expect(nodePill).toContainText('图片节点 1 - 副本');
  await expect(nodePill).not.toContainText('294bdd47ce11665d6b0113f7d8a978f3');
  await expect(input).toContainText('光影 图片节点 1 - 副本');

  // 键盘左移直接选中内联胶囊，Alt+ArrowLeft 向左移动胶囊，Backspace 原子删除
  await input.press('ArrowLeft');
  await expect(nodePill).toHaveAttribute('data-pill-selected', 'true');
  await input.press('Alt+ArrowLeft');
  await input.press('Alt+ArrowLeft');
  await input.press('Alt+ArrowLeft');
  await expect(input).toContainText('图片节点 1 - 副本光影');
  await input.press('Backspace');
  await expect(nodePill).toHaveCount(0);

  // 斜杠快捷呼出技能菜单并内联插入技能胶囊
  await input.fill('/');
  const skillMenu = drawer.getByRole('listbox', { name: '选择技能' });
  await expect(skillMenu).toBeVisible();
  await expect(skillMenu.getByRole('option', { name: /MiniMax H3/ })).toHaveCount(0);
  await input.press('Enter');
  await expect(input.locator('.inline-skill-pill')).toHaveCount(1);
  await input.locator('.inline-skill-pill [data-skill-remove-trigger="true"]').click();
  await expect(input.locator('.inline-skill-pill')).toHaveCount(0);

  // 完整旧命令仍可使用，内联胶囊保留厂商标识。
  await input.fill('/MiniMax');
  await expect(skillMenu.getByRole('option', { name: /MiniMax H3/ })).toHaveCount(0);
  await input.fill('/h3-prompt-writing');
  await expect(skillMenu.getByRole('option', { name: /MiniMax H3/ })).toBeVisible();
  await input.press('Enter');
  const minimaxPill = input.locator('.inline-skill-pill', { hasText: 'MiniMax H3' });
  await expect(minimaxPill).toHaveCount(1);
  const visiblePillLogo = minimaxPill.locator('img:visible');
  await expect(visiblePillLogo).toHaveCount(1);
  await expect
    .poll(() => visiblePillLogo.evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth > 0))
    .toBe(true);
  const skillButton = drawer.getByRole('button', { name: '选择技能' });
  await expect(skillButton).toHaveAttribute('data-active', 'true');
  await expect(skillButton.locator('img')).toHaveCount(0);
  await expect(skillButton.locator('svg').first()).toHaveAttribute('stroke-width', '2.2');
  await minimaxPill.locator('[data-skill-remove-trigger="true"]').click();
  await expect(minimaxPill).toHaveCount(0);
  await expect(skillButton).toHaveAttribute('data-active', 'false');

  await skillButton.click();
  const skillPicker = drawer.getByRole('dialog', { name: '选择技能', exact: true });
  await expect(skillPicker).toBeVisible();
  await expect(skillPicker.getByRole('button', { name: '管理技能', exact: true })).toHaveCount(0);
  const createSkillMenu = skillPicker.getByRole('button', { name: '创建技能方式' });
  await createSkillMenu.click();
  const createActions = skillPicker.getByRole('group', { name: '创建技能方式' });
  await expect(createActions.getByRole('button', { name: '上传技能文件', exact: true })).toBeVisible();
  await expect(createActions.getByRole('button', { name: '创建技能', exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(createActions).toBeHidden();
  await expect(createSkillMenu).toBeFocused();
  await expect(skillPicker).toBeVisible();

  const studio = page.getByRole('dialog', { name: '创建技能', exact: true });
  await createSkillMenu.click();
  await createActions.getByRole('button', { name: '创建技能', exact: true }).click();
  await expect(studio).toBeVisible();
  await studio.getByRole('button', { name: '关闭', exact: true }).click();

  await skillButton.click();
  await createSkillMenu.click();
  const fileChooser = page.waitForEvent('filechooser');
  await createActions.getByRole('button', { name: '上传技能文件', exact: true }).click();
  await (await fileChooser).setFiles({
    name: 'SKILL.md',
    mimeType: 'text/markdown',
    buffer: Buffer.from('---\nname: fixture-skill\ndescription: A skill picker import fixture\n---\n\nWrite a short shot description.'),
  });
  await expect(studio).toBeVisible();
  await expect(studio.getByRole('textbox', { name: '技能内容' })).toHaveValue(/Write a short shot description/);
  await studio.getByRole('button', { name: '关闭', exact: true }).click();
  await skillButton.click();

  const searchSkills = skillPicker.getByRole('textbox', { name: '搜索技能' });
  const storyboardSkill = skillPicker.getByRole('button', { name: /电影分镜/ });
  const h3Skill = skillPicker.getByRole('button', { name: /MiniMax H3 官方提示词/ });
  await expect(skillPicker.getByRole('button', { name: '提示词优化', exact: true })).toHaveCount(0);
  await expect(storyboardSkill).toBeVisible();
  await expect(storyboardSkill.locator('img')).toHaveCount(0);
  await expect(storyboardSkill.locator('svg').first()).toHaveAttribute('stroke-width', '2.2');
  await expect(h3Skill).toHaveCount(0);
  await searchSkills.fill('/h3-prompt-writing');
  await expect(skillPicker.locator('.agent-skill-option')).toHaveCount(0);
  await searchSkills.fill('电影分镜');
  await storyboardSkill.click();
  await expect(skillPicker).toBeHidden();
  await expect(input.locator('.inline-skill-pill', { hasText: '电影分镜' })).toBeVisible();

  // 从生成节点的「＋」菜单连接一张画布参考图。
  await drawer.getByRole('button', { name: '收起助手' }).click();
  const board = page.getByTestId('canvas-viewport');
  await board.locator('[data-canvas-node-id="gen-node"]').click({ position: { x: 40, y: 40 } });
  const panel = page.locator('[data-gen-prompt-panel="true"]');
  await expect(panel).toBeVisible();
  const addRefTrigger = panel.getByRole('button', { name: '上传或添加参考素材', exact: true });
  const menu = panel.getByRole('menu');
  const addedConnection = board.getByRole('button', { name: '选择连线 备用参考图 → 图片', exact: true });
  await expect(addedConnection).toHaveCount(0);
  await expect(addRefTrigger).toHaveAttribute('aria-expanded', 'false');
  await expect(panel.getByText(/总字数/)).toHaveCount(0);
  await addRefTrigger.press('Enter');
  await expect(addRefTrigger).toHaveAttribute('aria-expanded', 'true');
  await expect(menu.getByRole('menuitem', { name: '选择参考素材文件', exact: true })).toBeVisible();
  await menu.getByRole('menuitem', { name: /^画布参考/ }).click();
  await menu.getByRole('button', { name: '备用参考图', exact: true }).click();
  await expect(menu).toBeHidden();
  await expect(addedConnection).toHaveCount(1);
  await expect(panel.getByRole('button', { name: '移除备用参考图', exact: true })).toBeVisible();

  const nodeEditor = panel.getByRole('textbox', { name: '生成提示词', exact: true });
  await expect(nodeEditor).toContainText('前景 图片 1 融合背景 图片 2');

  // 将第 1 张参考图向后移动，验证节点提示词内 @图片1 与 @图片2 原子互换重映射
  await panel.getByRole('button', { name: '引用图片1' }).focus();
  await page.keyboard.press('Alt+ArrowRight');
  await expect(nodeEditor).toContainText('前景 图片 2 融合背景 图片 1');
});

test('focuses referenced nodes and opens the optimizer reference menu while preserving prompt remapping', async ({ page }) => {
  const imgA = '/storage/local/assistant-attachments/opt-a.png';
  const imgB = '/storage/local/assistant-attachments/opt-b.png';
  const projId = 'canvas-phase2-pills';
  const project: CanvasProject = {
    id: projId,
    title: '双向定位与优化画布',
    viewport: { x: 0, y: 0, zoom: 1 },
    createdAt: 1,
    updatedAt: 2,
    nodes: [
      canvasNode('far-hero', '女主三视图', 2200, { type: 'image', imageUrl: imgA }),
      canvasNode('city-bg', '霓虹加油站', 320, { type: 'image', imageUrl: imgB }),
      canvasNode('opt-node', '提示词 Skill', 620, {
        type: 'prompt',
        studioSubType: 'video-prompt-optimizer',
        textPrompt: '主角 @图片1 站在场景 @图片2 中央',
        content: '',
        referenceNodeIds: ['far-hero', 'city-bg'],
        drawing: {
          model: 'doubao-seedance-2.0',
          aspect: '16:9',
          quality: '720P',
          duration: 5,
          count: 1,
          refMode: 'omni',
          references: [],
        },
      }),
    ],
    edges: [
      { id: 'e-opt-1', sourceNodeId: 'far-hero', targetNodeId: 'opt-node' },
      { id: 'e-opt-2', sourceNodeId: 'city-bg', targetNodeId: 'opt-node' },
    ],
  };
  await page.addInitScript(saved => {
    if (localStorage.getItem('fixture-phase2-pills')) return;
    localStorage.setItem('fixture-phase2-pills', '1');
    localStorage.setItem('beike_canvas_projects_store', JSON.stringify({ version: 0, state: { projects: [saved] } }));
    localStorage.setItem('beike_theme', 'dark');
  }, project);
  await configureAgentModel(page);
  for (const img of [imgA, imgB]) {
    await page.route('**' + img + '*', route =>
      route.fulfill({
        status: 200,
        contentType: 'image/svg+xml',
        body: '<svg xmlns="http://www.w3.org/2000/svg" width="80" height="80"><rect width="80" height="80" fill="#3b5998"/></svg>',
      }),
    );
  }

  await openProject(page, projId, '双向定位与优化画布');
  const board = page.getByTestId('canvas-viewport');
  const world = board.locator('[data-native-canvas-world]');
  const farNodeCard = board.locator('[data-canvas-node-id="far-hero"]');

  // 1. 远端节点（x=2200）初始因视口虚拟化不在可视区；双击助手输入框内联胶囊将其平移定位至视口中央并高亮发光
  const drawer = await openAssistantDrawer(page);
  const input = drawer.getByRole('textbox', { name: '消息内容' });
  await input.fill('检查 @女主');
  await drawer.getByRole('option', { name: /女主三视图/ }).click();
  const assistantPill = input.locator('[data-mention-name="节点1"]');
  await expect(assistantPill).toContainText('女主三视图');

  const initialTransform = await world.evaluate((el: HTMLElement) => el.style.transform);
  await assistantPill.dblclick();
  await expect
    .poll(async () => world.evaluate((el: HTMLElement) => el.style.transform))
    .not.toBe(initialTransform);
  await expect(farNodeCard).toBeVisible();
  await expect(farNodeCard).toHaveAttribute('data-highlighted', 'true');

  // 鼠标移开再重新悬停内联胶囊，验证源节点实时触发高亮发光
  await page.mouse.move(10, 10);
  await expect
    .poll(async () => farNodeCard.getAttribute('data-highlighted'), { timeout: 3000 })
    .toBeNull();
  await assistantPill.hover();
  await expect(farNodeCard).toHaveAttribute('data-highlighted', 'true');

  // 2. 通过内联胶囊将视口定位回提示词优化节点（opt-node），收起助手并选中该节点，验证极简参考菜单与重排原子重映射
  await input.fill('定位 @提示词');
  await drawer.getByRole('option', { name: /提示词 Skill/ }).click();
  await input.locator('[data-mention-name]', { hasText: '提示词 Skill' }).dblclick();
  await drawer.getByRole('button', { name: '收起助手' }).click();
  const optCard = board.locator('[data-canvas-node-id="opt-node"]');
  await expect(optCard).toBeVisible();
  await optCard.click({ position: { x: 60, y: 60 } });

  const optInput = page.getByRole('textbox', { name: '提示词与修改要求', exact: true });
  const optPanel = page.locator('[data-canvas-node-editor]').filter({ has: optInput });
  const optEditor = optPanel.getByRole('textbox', { name: '提示词与修改要求', exact: true });
  await expect(optEditor).toBeVisible();
  await expect(optEditor).toContainText('主角 图片 1 站在场景 图片 2 中央');

  // 从优化节点的「＋」菜单打开本地文件选择器。
  const optAddRef = optPanel.getByRole('button', { name: '上传或添加参考素材', exact: true });
  const menu = optPanel.getByRole('menu');
  await optAddRef.click();
  await expect(menu.getByRole('menuitem', { name: '角色库', exact: true })).toBeVisible();
  await expect(menu.getByRole('menuitem', { name: /^画布参考/ })).toBeVisible();
  const [chooser] = await Promise.all([
    page.waitForEvent('filechooser'),
    menu.getByRole('menuitem', { name: '选择参考素材文件', exact: true }).click(),
  ]);
  expect(chooser.isMultiple()).toBe(true);
  await expect(optAddRef).toHaveAttribute('aria-expanded', 'false');
  await expect(menu).toBeHidden();

  // 重排第 1 张参考图后，提示词内 @图片1 与 @图片2 自动重映射互换
  await optPanel.getByRole('button', { name: '引用图片1', exact: true }).focus();
  await page.keyboard.press('Alt+ArrowRight');
  await expect(optEditor).toContainText('主角 图片 2 站在场景 图片 1 中央');
});

test('localizes both canvas reference menus and keeps the language after reload', async ({ page }) => {
  const labels = {
    'zh-CN': {
      addReference: '上传或添加参考素材', chooseFiles: '选择参考素材文件', characters: '角色库', canvasReferences: '画布参考',
    },
    'en-US': {
      addReference: 'Upload or add reference media', chooseFiles: 'Choose reference files', characters: 'Characters', canvasReferences: 'Canvas ref',
    },
    'ja-JP': {
      addReference: '参照素材をアップロードまたは追加', chooseFiles: '参照ファイルを選択', characters: 'キャラ庫', canvasReferences: 'キャンバス参照',
    },
    'ko-KR': {
      addReference: '참조 소재 업로드 또는 추가', chooseFiles: '참조 파일 선택', characters: '캐릭터', canvasReferences: '캔버스 참조',
    },
  };
  const sourceTitle = '备用参考图';
  const project: CanvasProject = {
    id: 'canvas-reference-menu-locales',
    title: '四语素材菜单',
    viewport: { x: 0, y: 0, zoom: 1 },
    createdAt: 1,
    updatedAt: 2,
    edges: [],
    nodes: [
      canvasNode('reference', sourceTitle, 140, { type: 'image', imageUrl: '/app_logo.png' }),
      canvasNode('generation', '海岸封面', 480, {
        type: 'drawing',
        generationKind: 'image',
        drawing: { model: 'gpt-image-2', aspect: '16:9', quality: '1K', count: 1, references: [] },
      }),
      canvasNode('optimizer', '海岸分镜', 810, {
        type: 'prompt',
        studioSubType: 'video-prompt-optimizer',
        textPrompt: '镜头沿海岸推进',
        drawing: {
          model: 'doubao-seedance-2.0', aspect: '16:9', quality: '720P',
          duration: 5, count: 1, refMode: 'omni', references: [],
        },
      }),
    ],
  };
  await page.setViewportSize({ width: 1400, height: 1000 });
  await page.addInitScript(saved => {
    if (sessionStorage.getItem('fixture-reference-menu-project')) return;
    sessionStorage.setItem('fixture-reference-menu-project', '1');
    localStorage.setItem('beike_canvas_projects_store', JSON.stringify({ version: 0, state: { projects: [saved] } }));
  }, project);
  await openProject(page, project.id, project.title);

  const board = page.getByTestId('canvas-viewport');
  const html = page.locator('html');
  const checkMenus = async (copy: typeof labels['zh-CN']) => {
    for (const nodeId of ['generation', 'optimizer']) {
      await test.step(`Open the ${nodeId} reference menu`, async () => {
        await board.click({ position: { x: 80, y: 100 } });
        const node = board.locator(`[data-canvas-node-id="${nodeId}"]`);
        await node.getByTestId('drawing-preview').click({ position: { x: 60, y: 52 } });
        await expect(node).toHaveAttribute('data-node-selected', 'true');

        const trigger = page.getByRole('button', { name: copy.addReference, exact: true });
        const editor = page.locator('[data-canvas-node-editor]').filter({ has: trigger });
        const menu = editor.getByRole('menu');
        await expect(trigger).toHaveAttribute('title', copy.addReference);
        await trigger.press('Enter');
        await expect(trigger).toHaveAttribute('aria-expanded', 'true');
        await expect(menu.getByRole('menuitem', { name: copy.chooseFiles, exact: true })).toBeVisible();
        await expect(menu.getByRole('menuitem', { name: copy.characters, exact: true })).toBeVisible();
        await menu.getByRole('menuitem').filter({
          has: page.getByText(copy.canvasReferences, { exact: true }),
        }).click();
        await expect(menu.getByRole('button', { name: sourceTitle, exact: true })).toBeVisible();
        await page.keyboard.press('Escape');
        await expect(trigger).toHaveAttribute('aria-expanded', 'false');
        await expect(menu).toBeHidden();
      });
    }
  };

  let previous: (typeof languageSwitchOrder)[number] = 'zh-CN';
  await expect(html).toHaveAttribute('lang', 'zh-CN');
  for (const locale of languageSwitchOrder) {
    const copy = labels[locale];
    await test.step(`Switch to ${locale} in settings`, async () => {
      await switchDisplayLanguage(page, previous, locale);
      await checkMenus(copy);
    });
    await test.step(`Reload with ${locale} selected`, async () => {
      await page.reload();
      await expect(html).toHaveAttribute('lang', locale);
      await expect(page.getByRole('heading', { name: project.title, exact: true })).toBeVisible();
      await checkMenus(copy);
    });
    previous = locale;
  }
});

test('ignores non-file drags and uses dark overlay surface that resets on dragend', async ({ page }) => {
  const projectId = await seedProjects(page);
  await openProject(page, projectId);
  const drawer = await openAssistantDrawer(page);
  const overlay = drawer.locator('.agent-drop-overlay');

  const textTransfer = await page.evaluateHandle(() => {
    const dt = new DataTransfer();
    dt.setData('text/plain', 'internal-drag');
    return dt;
  });
  await drawer.dispatchEvent('dragenter', { dataTransfer: textTransfer });
  await expect(overlay).toHaveCount(0);

  const fileTransfer = await page.evaluateHandle(() => {
    const dt = new DataTransfer();
    dt.items.add(new File(['png'], 'fixture.png', { type: 'image/png' }));
    return dt;
  });
  await drawer.dispatchEvent('dragenter', { dataTransfer: fileTransfer });
  await expect(overlay).toBeVisible();
  const bg = await overlay.evaluate((el) => getComputedStyle(el).backgroundColor);
  const rgb = bg.match(/\d+/g)?.slice(0, 3).map(Number) ?? [255, 255, 255];
  expect(rgb[0]).toBeLessThan(40);
  expect(rgb[1]).toBeLessThan(40);
  expect(rgb[2]).toBeLessThan(50);

  await page.evaluate(() => window.dispatchEvent(new Event('dragend')));
  await expect(overlay).toHaveCount(0);
});
