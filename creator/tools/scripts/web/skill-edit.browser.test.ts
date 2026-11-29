import type { SkillLibraryEntry } from '../../../src/shared/domain/skills/library';
import { expect, languageSwitchOrder, switchDisplayLanguage, test } from './browser-fixtures';

test('localizes manual and Agent skill creation and the e-commerce skill editor after switching languages and reloading', async ({ page }) => {
  const labels = {
    'zh-CN': {
      skills: '技能', create: '创建技能', createWithAgent: '通过Agent创建', agentTitle: 'Agent 创建',
      manual: '手动创建Skill', content: '技能内容',
      idea: '请描述技能的用途与需要完成的任务', ideaPlaceholder: '请描述技能的用途与需要完成的任务：',
      handOff: '交给 Agent', close: '关闭',
      revise: '修订技能', edit: '编辑电商图文技能', officialCopy: '编辑官方技能副本',
      skillName: '技能名称', version: '新版', category: '适用商品类目', electronics: '📱 手机数码 / 电脑办公',
      rules: '商品保真与换品规则', save: '另存新版', cancel: '取消',
    },
    'en-US': {
      skills: 'Skills', create: 'Create skill', createWithAgent: 'Create with Agent', agentTitle: 'Create with Agent',
      manual: 'Create manually', content: 'Skill content',
      idea: 'Describe what the skill should do', ideaPlaceholder: 'Describe the skill’s purpose and the tasks it should handle',
      handOff: 'Send to Agent', close: 'Close',
      revise: 'Revise skill', edit: 'Edit e-commerce image and copy skill', officialCopy: 'Edit a copy of the official skill',
      skillName: 'Skill name', version: 'New version', category: 'Product category', electronics: '📱 Electronics and computing',
      rules: 'Product fidelity and replacement rules', save: 'Save as new version', cancel: 'Cancel',
    },
    'ja-JP': {
      skills: 'スキル', create: 'スキルを作成', createWithAgent: 'エージェントで作成', agentTitle: 'エージェントで作成',
      manual: '手動で作成', content: 'スキルの内容',
      idea: 'スキルの目的と実行するタスクを入力', ideaPlaceholder: 'スキルの用途や実行してほしいタスクを説明してください',
      handOff: 'エージェントに渡す', close: '閉じる',
      revise: 'スキルを修正', edit: 'EC 画像・コピーのスキルを編集', officialCopy: '公式スキルのコピーを編集',
      skillName: 'スキル名', version: '新版', category: '対象の商品カテゴリ', electronics: '📱 スマートフォン・デジタル機器・PC',
      rules: '商品の再現性・差し替えルール', save: '新しいバージョンとして保存', cancel: 'キャンセル',
    },
    'ko-KR': {
      skills: '스킬', create: '스킬 만들기', createWithAgent: '에이전트로 만들기', agentTitle: '에이전트로 만들기',
      manual: '직접 만들기', content: '스킬 내용',
      idea: '스킬의 목적과 수행할 작업을 설명하세요', ideaPlaceholder: '스킬의 용도와 수행할 작업을 설명하세요',
      handOff: '에이전트에게 전달', close: '닫기',
      revise: '스킬 수정', edit: '커머스 이미지·문구 스킬 편집', officialCopy: '공식 스킬 사본 편집',
      skillName: '스킬 이름', version: '새 버전', category: '적용할 상품 카테고리', electronics: '📱 모바일·디지털·컴퓨터',
      rules: '상품 원형 유지 및 교체 규칙', save: '새 버전으로 저장', cancel: '취소',
    },
  };
  const rules = '# 商品原始规则\n保留材质与文字 $&';
  const skills = [
    { kind: 'workshop', content: { id: 'workshop-official', name: '商品摄影参考', isOfficial: true,
      category: 'digital_3c', promptSnippet: rules, desc: '商品摄影说明', coverUrl: '/app_logo.png', libraryVersion: 'fixture-v1' } },
    { kind: 'workshop', content: { id: 'workshop-custom', name: '自定义商品摄影', isOfficial: false,
      category: 'digital_3c', promptSnippet: rules, desc: '商品摄影说明', coverUrl: '/app_logo.png', libraryVersion: 'fixture-v1' } },
  ] satisfies SkillLibraryEntry[];
  await page.route('**/api/catalog/skills', route => route.fulfill({
    json: { success: true, skills, hiddenOfficialRecipes: [] },
  }));
  await page.goto('/');

  const checkSkillForms = async (copy: typeof labels['zh-CN']) => {
    const nav = page.getByRole('navigation').first();
    await nav.getByRole('button', { name: copy.skills, exact: true }).click();
    await page.getByRole('button', { name: copy.create, exact: true }).click();
    await page.getByRole('menuitem', { name: copy.manual, exact: true }).click();
    const studio = page.getByRole('dialog', { name: copy.create, exact: true });
    await expect(studio.getByText(copy.content, { exact: true })).toBeVisible();
    await expect(studio.getByRole('textbox', { name: copy.content, exact: true })).toBeVisible();
    await studio.getByRole('button', { name: copy.close, exact: true }).click();
    await expect(studio).toBeHidden();

    await page.getByRole('button', { name: copy.create, exact: true }).click();
    await page.getByRole('menuitem', { name: copy.createWithAgent, exact: true }).click();
    const idea = page.getByRole('textbox', { name: copy.idea, exact: true });
    const form = page.locator('form').filter({ has: idea });
    await expect(form.getByText(copy.agentTitle, { exact: true })).toBeVisible();
    await expect(idea).toHaveAttribute('placeholder', copy.ideaPlaceholder);
    const handOff = form.getByRole('button', { name: copy.handOff, exact: true });
    await expect(handOff).toBeDisabled();
    await idea.fill('根据商品原图起草摄影技能');
    await expect(handOff).toBeEnabled();
    await form.getByRole('button', { name: copy.close, exact: true }).click();
    await expect(form).toBeHidden();

    for (const skill of skills) {
      const { name, isOfficial } = skill.content;
      const card = page.locator('article').filter({ has: page.getByRole('button', { name, exact: true }) });
      const menu = card.locator('details');
      const menuToggle = menu.locator('summary');
      const revise = menu.getByRole('button', { name: copy.revise, exact: true });
      await expect(menu).toHaveJSProperty('open', false);
      await menuToggle.click();
      await expect(revise).toBeVisible();
      await revise.click();
      const editor = page.getByRole('dialog', { name: isOfficial ? copy.officialCopy : copy.edit, exact: true });
      await expect(editor.getByRole('textbox', { name: copy.skillName, exact: true })).toHaveValue(`${name} · ${copy.version}`);
      const category = editor.getByRole('combobox', { name: copy.category, exact: true });
      await expect(category).toHaveValue('digital_3c');
      await expect(category.locator('option:checked')).toHaveText(copy.electronics);
      await expect(editor.getByRole('textbox', { name: copy.rules, exact: true })).toHaveValue(rules);
      await expect(editor.getByRole('button', { name: copy.save, exact: true })).toBeEnabled();
      await editor.getByRole('button', { name: copy.cancel, exact: true }).click();
      await expect(editor).toBeHidden();
      if (await revise.isVisible()) await menuToggle.click();
      await expect(menu).toHaveJSProperty('open', false);
    }
  };

  let previous: (typeof languageSwitchOrder)[number] = 'zh-CN';
  for (const locale of languageSwitchOrder) {
    await test.step(`Inspect skill forms after switching to ${locale}`, async () => {
      await switchDisplayLanguage(page, previous, locale);
      await checkSkillForms(labels[locale]);
    });
    await test.step(`Reopen skill forms after reloading in ${locale}`, async () => {
      await page.reload();
      await expect(page.locator('html')).toHaveAttribute('lang', locale);
      await checkSkillForms(labels[locale]);
    });
    previous = locale;
  }
});

test('adds local and direct-URL reference images through an existing workshop skill', async ({ page }) => {
  const skill = { kind: 'workshop', content: {
    id: 'workshop-reference', name: '参考图提炼测试', category: 'digital_3c', isOfficial: true,
    promptSnippet: '保留商品材质与文字', coverUrl: '/app_logo.png', libraryVersion: 'fixture-v1',
  } } satisfies SkillLibraryEntry;
  await page.route('**/api/catalog/skills', route => route.fulfill({
    json: { success: true, skills: [skill], hiddenOfficialRecipes: [] },
  }));
  const input: { imageUrls?: string[] } = {};
  await page.route('**/api/catalog/styles/extract', route => {
    Object.assign(input, route.request().postDataJSON());
    return route.fulfill({ json: { success: true, recipe: {
      name: '窗边自然光', category: 'digital_3c', promptSnippet: '保留商品材质与文字',
    } } });
  });

  await page.goto('/');
  await page.getByRole('navigation').first().getByRole('button', { name: '技能', exact: true }).click();
  const card = page.locator('article').filter({ has: page.getByRole('button', { name: skill.content.name, exact: true }) });
  await card.locator('summary').click();
  await card.getByRole('button', { name: '补充参考图', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: `补充参考图 · ${skill.content.name}` });
  await expect(dialog.getByRole('button', { name: '本地多图上传' })).toBeVisible();
  await expect(dialog.getByText(/小红书|抖音|社媒/)).toHaveCount(0);
  await expect(dialog.getByPlaceholder(/分享链接/)).toHaveCount(0);
  await dialog.locator('input[type="file"]').setInputFiles({
    name: 'reference.png', mimeType: 'image/png',
    buffer: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aMO4AAAAASUVORK5CYII=', 'base64'),
  });
  await expect(dialog.getByText('已选 1 张参考图')).toBeVisible();

  await dialog.getByRole('button', { name: '网络图片 URL 导入' }).click();
  const directURL = new URL('/app_logo.png?test=direct-reference', page.url()).href;
  await dialog.getByPlaceholder('输入图片直链，每行一个').fill(directURL);
  await dialog.getByRole('button', { name: '添加图片链接' }).click();
  await expect(dialog.getByText('已选 2 张参考图')).toBeVisible();
  await dialog.getByRole('button', { name: '开始分析参考图' }).click();
  await expect.poll(() => input.imageUrls?.length).toBe(2);
  expect(input.imageUrls?.[0]).toMatch(/^data:image\//);
  expect(input.imageUrls?.[1]).toBe(directURL);
  await expect(dialog.getByText('提炼完成', { exact: true }).first()).toBeVisible();
});

test('applies a workshop skill to the canvas and preserves it after reload', async ({ page }) => {
  const rule = '商品必须使用雾蓝色背景，并保留包装上的批次编号';
  const skill = { kind: 'workshop', content: {
    id: 'workshop-apply', name: '雾蓝商品摄影', category: 'digital_3c', promptSnippet: rule, libraryVersion: 'fixture-v1',
  } } satisfies SkillLibraryEntry;
  await page.route('**/api/catalog/skills', route => route.fulfill({
    json: { success: true, skills: [skill], hiddenOfficialRecipes: [] },
  }));
  await page.goto('/');
  await page.getByRole('navigation').first().getByRole('button', { name: '技能', exact: true }).click();
  await page.getByRole('button', { name: '使用技能 雾蓝商品摄影', exact: true }).click();
  const checkSkill = async () => {
    for (const suffix of ['design', 'copy']) {
      await page.locator(`[data-canvas-node-id$="-${suffix}"]`).dispatchEvent('click');
      await expect(page.getByRole('textbox', { name: '文本生成要求' })).toContainText(rule);
    }
  };
  await checkSkill();
  await page.reload();
  await checkSkill();
});

test('hides official and deletes custom workshop skills using their query parameters', async ({ page }) => {
  const samples = [
    { id: 'official-workshop', name: '官方摄影规则', isOfficial: true, libraryVersion: 'official-v1' },
    { id: 'custom-workshop', name: '自建摄影规则', isOfficial: false, libraryVersion: 'custom-v2' },
  ];
  let skills: SkillLibraryEntry[] = samples.map(content => ({
    kind: 'workshop', content: { ...content, category: 'digital_3c', promptSnippet: '保留商品细节' },
  }));
  const hiddenOfficialRecipes: Array<{ id: string; name: string }> = [];
  await page.route('**/api/catalog/skills', route => route.fulfill({
    json: { success: true, skills, hiddenOfficialRecipes },
  }));
  await page.route('**/api/catalog/styles**', async route => {
    const request = route.request();
    const query = new URL(request.url()).searchParams;
    const skill = samples.find(sample => sample.id === query.get('id') && sample.libraryVersion === query.get('version'));
    if (request.method() !== 'DELETE' || request.postData() || !skill) {
      await route.fulfill({ status: 400, json: { error: '缺少 id 参数' } });
      return;
    }
    skills = skills.filter(entry => entry.content.id !== skill.id);
    if (skill.isOfficial) hiddenOfficialRecipes.push({ id: skill.id, name: skill.name });
    await route.fulfill({ json: { success: true } });
  });
  await page.goto('/');
  await page.getByRole('navigation').first().getByRole('button', { name: '技能', exact: true }).click();
  for (const sample of samples) {
    const title = page.getByRole('button', { name: sample.name, exact: true });
    const card = page.locator('article').filter({ has: title });
    await card.locator('summary').click();
    const action = sample.isOfficial ? '隐藏技能' : '删除技能';
    await card.getByRole('button', { name: action, exact: true }).click();
    await page.getByRole('dialog', { name: action, exact: true })
      .getByRole('button', { name: sample.isOfficial ? '隐藏' : '删除', exact: true }).click();
    await expect(card).toHaveCount(0);
  }
  await expect(page.getByText(/已隐藏.*1/)).toBeVisible();
});
