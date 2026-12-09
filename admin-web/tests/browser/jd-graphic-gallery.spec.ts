import { expect, test } from './management-fixture';

const SAMPLE_SVG =
  'data:image/svg+xml;utf8,' +
  encodeURIComponent(
    '<svg xmlns="http://www.w3.org/2000/svg" width="720" height="960" viewBox="0 0 720 960">' +
      '<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="#1e293b"/><stop offset="100%" stop-color="#0f172a"/></linearGradient></defs>' +
      '<rect width="720" height="960" fill="url(#g)"/>' +
      '<rect x="72" y="96" width="576" height="768" rx="28" fill="#334155" stroke="#94a3b8" stroke-width="4"/>' +
      '<text x="360" y="480" fill="#f8fafc" font-size="36" text-anchor="middle" font-family="sans-serif">JD 3:4 SAMPLE</text>' +
      '</svg>',
  );

const MOCK_ITEMS = [
  {
    id: 101,
    bizType: 'graphic',
    itemCode: 'JDG-20261130-0001',
    skuId: '100270991105',
    productName: 'KanDao看到360°全景视频会议摄像头AI会议一体机',
    productUrl: 'https://item.jd.com/100270991105.html',
    category: '办公设备',
    channel: '京东逛',
    title: '小会议室一台顶全套，360全景会议实测',
    bodyText:
      '以前多人开远程会，总有人挤不出镜头还得来回传麦克风。这台看到Meeting Pro2把360度双鱼眼镜头、8阵列全向麦克风和发言人追踪做到一体机里，实测5米范围内拾音很稳。直接插HDMI和电源就能投屏，会议室桌面瞬间清爽不少。',
    coverUrl: SAMPLE_SVG,
    mediaFiles: [
      {
        name: 'cover.png',
        storedName: 'cover.png',
        url: SAMPLE_SVG,
        mimeType: 'image/png',
        size: 128000,
      },
      {
        name: 'detail.png',
        storedName: 'detail.png',
        url: SAMPLE_SVG,
        mimeType: 'image/png',
        size: 124000,
      },
      {
        name: 'scene.png',
        storedName: 'scene.png',
        url: SAMPLE_SVG,
        mimeType: 'image/png',
        size: 132000,
      },
      {
        name: 'closeup.png',
        storedName: 'closeup.png',
        url: SAMPLE_SVG,
        mimeType: 'image/png',
        size: 121000,
      },
    ],
    mediaCount: 4,
    totalSize: 384000,
    durationSec: 0,
    aspectRatio: '3:4',
    slotIndex: 1,
    directionTag: '全向拾音实测',
    qualityGrade: 'excellent',
    catL1: '电脑、办公',
    catL2: '办公设备',
    catL3: '会议音频视频',
    uploaderId: 1,
    uploaderName: '测试创作者',
    orgId: 1,
    orgName: '贝壳自营',
    auditStatus: 'pending',
    auditNote: '',
    auditorName: '',
    auditedAt: 0,
    publishedOnline: false,
    onlineContentId: '',
    createdAt: 1732944000000,
    updatedAt: 1732944000000,
  },
  {
    id: 102,
    bizType: 'graphic',
    itemCode: 'JDG-20261130-0002',
    skuId: '100270991105',
    productName: 'KanDao看到360°全景视频会议摄像头AI会议一体机',
    productUrl: 'https://item.jd.com/100270991105.html',
    category: '办公设备',
    channel: '种草秀',
    title: '开箱看到全景会议机，配件清单一次看清',
    bodyText:
      '刚拆箱实拍给团队参考：机身正面一体化金属质感，顶部物理静音键阻尼清脆，配件带电源适配器与USB-C连接线。开机自检后桌面只留一根线，中小型会议桌摆放很顺手。',
    coverUrl: SAMPLE_SVG,
    mediaFiles: [
      {
        name: 'p1.png',
        storedName: 'p1.png',
        url: SAMPLE_SVG,
        mimeType: 'image/png',
        size: 118000,
      },
      {
        name: 'p2.png',
        storedName: 'p2.png',
        url: SAMPLE_SVG,
        mimeType: 'image/png',
        size: 112000,
      },
      {
        name: 'p3.png',
        storedName: 'p3.png',
        url: SAMPLE_SVG,
        mimeType: 'image/png',
        size: 115000,
      },
    ],
    mediaCount: 3,
    totalSize: 345000,
    durationSec: 0,
    aspectRatio: '3:4',
    slotIndex: 2,
    directionTag: '开箱全家福',
    qualityGrade: 'normal',
    catL1: '电脑、办公',
    catL2: '办公设备',
    catL3: '会议音频视频',
    uploaderId: 1,
    uploaderName: '测试创作者',
    orgId: 1,
    orgName: '贝壳自营',
    auditStatus: 'approved',
    auditNote: '普通通过',
    auditorName: '质检员',
    auditedAt: 1732945000000,
    publishedOnline: false,
    onlineContentId: '',
    createdAt: 1732944100000,
    updatedAt: 1732945000000,
  },
];

const MOCK_SKUS = [
  {
    id: 17,
    skuId: '100270991105',
    skuName:
      'KanDao看到360°全景视频会议摄像头AI会议一体机拾音全向麦克风发言人追踪会议解决方案Meeting Pro2',
    catL1: '电脑、办公',
    catL2: '办公设备',
    catL3: '会议音频视频',
    maxCount: 5,
    assignDate: '2026-11-30',
    sourceSheet: '11月30日分配表.xlsx',
    nodeKey: '2026-11-30_2026-12-02',
    nodeIndex: 1,
    nodeLabel: '第 1 节点',
    nodeRange: '11.30 - 12.02',
    dayInNode: 1,
    collectedTitle: 'KanDao看到 Meeting Pro2 360°全景AI视频会议一体机',
    productUrl: 'https://item.jd.com/100270991105.html',
    coverUrl: SAMPLE_SVG,
    price: 3999,
    brand: 'KanDao 看到',
    shopName: '看到科技京东自营官方旗舰店',
    mainImages: [SAMPLE_SVG, SAMPLE_SVG],
    skuImages: [SAMPLE_SVG],
    detailImages: [],
    props: {
      品牌: 'KanDao 看到',
      镜头: '360°双鱼眼',
      拾音范围: '半径 5.5 米 8 麦克风阵列',
      输出接口: 'HDMI / USB-C / RJ45',
    },
    directions: [
      {
        slotIndex: 1,
        directionTag: '全向拾音实测',
        titleSuggestion: '小会议室一台顶全套，360全景会议实测',
        scenePlan: '3:4竖构图，会议桌实拍与桌面整洁陈列',
        sellingPoints: '360°视角 + 8阵列全向麦克风',
        complianceTip: '画面屏幕禁止出现影视剧内容',
      },
      {
        slotIndex: 2,
        directionTag: '开箱全家福',
        titleSuggestion: '开箱看到全景会议机，配件清单一次看清',
        scenePlan: '未拆封外箱到本体与线材平铺特写',
        sellingPoints: 'HDMI/USB-C 接口齐备',
        complianceTip: '严禁直接搬运官方商详图',
      },
    ],
    collectStatus: 'success',
    collectSource: 'mock-wanbang',
    collectError: '',
    collectedAt: 1732944000000,
    orgId: 0,
    orgName: '',
    creatorId: 1,
    creatorName: '管理员',
    createdAt: 1732943000000,
    updatedAt: 1732944000000,
    producedCount: 2,
    approvedCount: 1,
    excellentCount: 0,
    pendingCount: 1,
    rejectedCount: 0,
    items: MOCK_ITEMS,
  },
  {
    id: 2,
    skuId: '100007751145',
    skuName: '华为（HUAWEI）MateDock 3 扩展坞（白色）',
    catL1: '电脑、办公',
    catL2: '外设产品',
    catL3: '扩展坞',
    maxCount: 2,
    assignDate: '2026-12-01',
    sourceSheet: '12月01日分配表.xlsx',
    nodeKey: '2026-11-30_2026-12-02',
    nodeIndex: 1,
    nodeLabel: '第 1 节点',
    nodeRange: '11.30 - 12.02',
    dayInNode: 2,
    collectedTitle: '',
    productUrl: 'https://item.jd.com/100007751145.html',
    coverUrl: '',
    price: 0,
    brand: '华为',
    shopName: '',
    mainImages: [],
    skuImages: [],
    detailImages: [],
    props: {},
    directions: [],
    collectStatus: 'pending',
    collectSource: '',
    collectError: '',
    collectedAt: 0,
    orgId: 0,
    orgName: '',
    creatorId: 1,
    creatorName: '管理员',
    createdAt: 1732943100000,
    updatedAt: 1732943100000,
    producedCount: 0,
    approvedCount: 0,
    excellentCount: 0,
    pendingCount: 0,
    rejectedCount: 0,
    items: [],
  },
  {
    id: 3,
    skuId: '100014541175',
    skuName: '英特尔(Intel) i5-12600K 酷睿12代 处理器 10核16线程',
    catL1: '电脑、办公',
    catL2: '电脑组件',
    catL3: 'CPU',
    maxCount: 3,
    assignDate: '2026-12-03',
    sourceSheet: '12月03日分配表.xlsx',
    nodeKey: '2026-12-03_2026-12-05',
    nodeIndex: 2,
    nodeLabel: '第 2 节点',
    nodeRange: '12.03 - 12.05',
    dayInNode: 1,
    collectedTitle: '英特尔 i5-12600K 酷睿12代台式机盒装CPU',
    productUrl: 'https://item.jd.com/100014541175.html',
    coverUrl: SAMPLE_SVG,
    price: 1399,
    brand: 'Intel 英特尔',
    shopName: 'Intel京东自营官方旗舰店',
    mainImages: [SAMPLE_SVG],
    skuImages: [],
    detailImages: [],
    props: { 核心数: '10核16线程', 最大睿频: '4.9GHz', 三级缓存: '20MB' },
    directions: [],
    collectStatus: 'manual',
    collectSource: '人工采编建档',
    collectError: '',
    collectedAt: 1732944500000,
    orgId: 0,
    orgName: '',
    creatorId: 1,
    creatorName: '管理员',
    createdAt: 1732943200000,
    updatedAt: 1732944500000,
    producedCount: 1,
    approvedCount: 1,
    excellentCount: 1,
    pendingCount: 0,
    rejectedCount: 0,
    items: [],
  },
];

test('京东图文采集画廊与左右分栏质检工作台正常渲染无报错', async ({ page }) => {
  const errors: string[] = [];
  page.on('pageerror', (err) => errors.push(err.message));

  await page.route('**/api/**', async (route) => {
    const reqUrl = new URL(route.request().url());
    const p = reqUrl.pathname;
    if (p === '/api/currentUser') return route.fallback();
    if (p === '/api/jd/graphic/skus') {
      const prog = reqUrl.searchParams.get('progress');
      const items =
        prog === 'collected'
          ? MOCK_SKUS.filter(
              (s) =>
                s.collectStatus === 'success' || s.collectStatus === 'manual',
            )
          : prog === 'pending_collect'
            ? MOCK_SKUS.filter(
                (s) =>
                  s.collectStatus !== 'success' && s.collectStatus !== 'manual',
              )
            : prog === 'manual_salvage'
              ? []
              : MOCK_SKUS;
      return route.fulfill({
        json: {
          success: true,
          data: {
            items,
            summary: {
              totalSkus: 3,
              collectedSkus: 2,
              manualSalvageSkus: 0,
              pendingCollectSkus: 1,
              failedCollectSkus: 0,
              producedSkus: 2,
              partialSkus: 2,
              fullSkus: 0,
              riskOrRejectedSkus: 0,
              totalSlots: 10,
              producedPosts: 3,
              approvedPosts: 2,
              excellentPosts: 1,
              pendingAuditPosts: 1,
            },
            categories: {
              catL1: ['电脑、办公'],
              catL2: ['办公设备', '外设产品', '电脑组件'],
              catL3: ['会议音频视频', '扩展坞', 'CPU'],
            },
            schedule: {
              anchorDate: '',
              effectiveAnchorDate: '2026-11-30',
              nodes: [
                {
                  nodeKey: '2026-11-30_2026-12-02',
                  nodeIndex: 1,
                  label: '第 1 节点',
                  startDate: '2026-11-30',
                  endDate: '2026-12-02',
                  importedDays: 2,
                  totalSkus: 2,
                  collectedSkus: 1,
                  totalSlots: 7,
                  producedPosts: 2,
                  approvedPosts: 1,
                  excellentPosts: 0,
                  days: [
                    {
                      date: '2026-11-30',
                      dayInNode: 1,
                      hasSheet: true,
                      sourceSheet: '11月30日分配表.xlsx',
                      totalSkus: 1,
                      collectedSkus: 1,
                      totalSlots: 5,
                      producedPosts: 2,
                      approvedPosts: 1,
                      excellentPosts: 0,
                    },
                    {
                      date: '2026-12-01',
                      dayInNode: 2,
                      hasSheet: true,
                      sourceSheet: '12月01日分配表.xlsx',
                      totalSkus: 1,
                      collectedSkus: 0,
                      totalSlots: 2,
                      producedPosts: 0,
                      approvedPosts: 0,
                      excellentPosts: 0,
                    },
                    {
                      date: '2026-12-02',
                      dayInNode: 3,
                      hasSheet: false,
                      totalSkus: 0,
                      collectedSkus: 0,
                      totalSlots: 0,
                      producedPosts: 0,
                      approvedPosts: 0,
                      excellentPosts: 0,
                    },
                  ],
                },
                {
                  nodeKey: '2026-12-03_2026-12-05',
                  nodeIndex: 2,
                  label: '第 2 节点',
                  startDate: '2026-12-03',
                  endDate: '2026-12-05',
                  importedDays: 1,
                  totalSkus: 1,
                  collectedSkus: 1,
                  totalSlots: 3,
                  producedPosts: 1,
                  approvedPosts: 1,
                  excellentPosts: 1,
                  days: [
                    {
                      date: '2026-12-03',
                      dayInNode: 1,
                      hasSheet: true,
                      sourceSheet: '12月03日分配表.xlsx',
                      totalSkus: 1,
                      collectedSkus: 1,
                      totalSlots: 3,
                      producedPosts: 1,
                      approvedPosts: 1,
                      excellentPosts: 1,
                    },
                    {
                      date: '2026-12-04',
                      dayInNode: 2,
                      hasSheet: false,
                      totalSkus: 0,
                      collectedSkus: 0,
                      totalSlots: 0,
                      producedPosts: 0,
                      approvedPosts: 0,
                      excellentPosts: 0,
                    },
                    {
                      date: '2026-12-05',
                      dayInNode: 3,
                      hasSheet: false,
                      totalSkus: 0,
                      collectedSkus: 0,
                      totalSlots: 0,
                      producedPosts: 0,
                      approvedPosts: 0,
                      excellentPosts: 0,
                    },
                  ],
                },
              ],
            },
          },
        },
      });
    }
    if (p === '/api/jd/graphic/skus/import') {
      return route.fulfill({
        json: {
          success: true,
          data: {
            dryRun: true,
            assignDate: '2026-12-02',
            sourceSheet: '粘贴文本导表',
            nodeKey: '2026-11-30_2026-12-02',
            nodeIndex: 1,
            nodeLabel: '第 1 节点',
            nodeRange: '11.30 - 12.02',
            dayInNode: 3,
            totalRows: 2,
            willCreate: 2,
            willUpdate: 0,
            skipped: 0,
            clampedCount: 1,
            riskCount: 0,
            totalSlots: 7,
            preview: [
              {
                rowNo: 1,
                skuId: '100007751145',
                skuName: '华为 MateDock 3 扩展坞',
                catL1: '电脑、办公',
                catL2: '外设产品',
                catL3: '扩展坞',
                rawMaxCount: 2,
                maxCount: 2,
                action: 'create',
                clamped: false,
                forbiddenRisk: '',
              },
              {
                rowNo: 2,
                skuId: '100014541175',
                skuName: '英特尔 i5-12600K 处理器',
                catL1: '电脑、办公',
                catL2: '电脑组件',
                catL3: 'CPU',
                rawMaxCount: 8,
                maxCount: 5,
                action: 'create',
                clamped: true,
                forbiddenRisk: '',
              },
            ],
          },
        },
      });
    }
    if (
      /^\/api\/jd\/graphic\/skus\/[^/]+$/.test(p) &&
      !p.endsWith('/import') &&
      !p.endsWith('/collect-job') &&
      !p.endsWith('/filter-job') &&
      !p.endsWith('/multiview-job') &&
      !p.endsWith('/multiview-plan')
    ) {
      const rawSeg = decodeURIComponent(p.split('/').pop() || '1');
      const idx = MOCK_SKUS.findIndex(
        (s) => String(s.id) === rawSeg || s.skuId === rawSeg,
      );
      const item = MOCK_SKUS[Math.max(idx, 0)];
      return route.fulfill({
        json: {
          success: true,
          data: {
            item,
            prevId: idx > 0 ? MOCK_SKUS[idx - 1].id : 0,
            nextId:
              idx >= 0 && idx + 1 < MOCK_SKUS.length
                ? MOCK_SKUS[idx + 1].id
                : 0,
            position: Math.max(idx, 0) + 1,
            total: MOCK_SKUS.length,
          },
        },
      });
    }
    if (p === '/api/jd/graphic/wanbang-config') {
      return route.fulfill({
        json: {
          success: true,
          data: {
            configured: true,
            source: 'server_config',
            maskedKey: 'ob****99',
            maskedSecret: 'se****00',
          },
        },
      });
    }
    if (p === '/api/jd/graphic/ai-status') {
      return route.fulfill({
        json: {
          success: true,
          data: {
            aiEnabled: true,
            chatModel: 'gpt-6.2-sol',
            chatReady: true,
            imageFilterModel: 'glm-5.3-flash',
            imageFilterReady: true,
            copywritingModel: 'gpt-6.2-sol',
            copywritingReady: true,
            promptGenModel: 'gpt-6.2-sol',
            promptGenReady: true,
            imageModel: 'seedream-v5.5',
            imageReady: true,
            imageRatio: '3:4',
            imageResolution: '2K',
            imageQuality: 'high',
            engineMode: 'builtin_sop_planner',
            engineLabel:
              '内置京东 SOP 预研引擎（后续上传清洗后正式生成 Skill 可一键接管）',
            skills: [],
          },
        },
      });
    }
    if (p === '/api/jd/graphic/items') {
      const status = reqUrl.searchParams.get('auditStatus');
      const filtered = status
        ? MOCK_ITEMS.filter((it) => it.auditStatus === status)
        : MOCK_ITEMS;
      return route.fulfill({ json: { success: true, data: filtered } });
    }
    if (/^\/api\/jd\/graphic\/items\/\d+\/audit$/.test(p)) {
      const itemId = Number(p.split('/')[5] || '0');
      const body = route.request().postDataJSON() as {
        status?: string;
        note?: string;
        qualityGrade?: string;
      };
      const target = MOCK_ITEMS.find((it) => it.id === itemId);
      if (target && body?.status) {
        target.auditStatus = body.status;
        target.auditNote = body.note || '';
        target.qualityGrade = body.qualityGrade || '';
      }
      return route.fulfill({
        json: { success: true, data: target || MOCK_ITEMS[0] },
      });
    }
    if (
      p === '/api/jd/graphic/skus/collect-job' ||
      p === '/api/jd/graphic/skus/filter-job' ||
      p === '/api/jd/graphic/skus/multiview-job'
    ) {
      return route.fulfill({
        json: {
          success: true,
          data: {
            jobId: '',
            running: false,
            scopeLabel: '',
            total: 0,
            done: 0,
            succeeded: 0,
            failed: 0,
            currentSkus: [],
            startedAt: 0,
            finishedAt: 0,
            stopReason: '',
            failures: [],
          },
        },
      });
    }
    if (/^\/api\/jd\/graphic\/contents\/\d+\/recipe$/.test(p)) {
      return route.fulfill({
        json: {
          success: true,
          data: {
            status: 'OK',
            skipped: false,
            version: 'v3.2',
            mode: 'single',
            env_mode: 'multi_angle',
            product_mode: 'object',
            body_zone: 'object',
            route_mode: 'object_2ref',
            shots_plan: [
              {
                shot_index: 1,
                shot_scale: 'OBJ_HERO',
                shot_label: '台面主视觉',
                prompt: '基于 @图1 实景桌面展示会议一体机。',
              },
            ],
          },
        },
      });
    }
    if (/^\/api\/jd\/graphic\/skus\/\d+\/preview-prompt$/.test(p)) {
      return route.fulfill({
        json: {
          success: true,
          data: {
            status: 'OK',
            skipped: false,
            version: 'v3.2',
            mode: 'single',
            env_mode: 'multi_angle',
            product_mode: 'object',
            body_zone: 'object',
            route_mode: 'object_2ref',
            shots_plan: [
              {
                shot_index: 1,
                shot_scale: 'OBJ_HERO',
                shot_label: '台面主视觉',
                prompt: '基于 @图1 实景桌面展示会议一体机。',
              },
            ],
          },
        },
      });
    }
    if (p.startsWith('/api/biz/')) {
      return route.fulfill({ json: { success: true, data: [] } });
    }
    return route.fulfill({ json: { success: true, data: {} } });
  });

  const shotDir = process.env.JD_SCREENSHOT_DIR;
  await page.setViewportSize({ width: 1440, height: 900 });

  // 1. 主列表页验证（顶层池切换：任务池 / 制作池 / 人工回捞池 / 视觉资产库；任务池保留全部SKU/待采商详/已采就绪/待人工回捞）
  await page.goto('/manage/jd/graphic');
  await expect(page.getByText('任务池', { exact: true })).toBeVisible();
  await expect(page.getByText('制作池', { exact: true })).toBeVisible();
  await expect(page.getByText('视觉资产库', { exact: true })).toBeVisible();
  await expect(page.getByText('全量稿件台账')).toHaveCount(0);
  await expect(page.getByRole('tab', { name: /全部 SKU/ })).toBeVisible();
  await expect(page.getByRole('tab', { name: /待采商详/ })).toBeVisible();
  await expect(page.getByRole('tab', { name: /已采就绪/ })).toBeVisible();
  await expect(page.getByText('制作中', { exact: true })).toHaveCount(0);
  await expect(page.getByText('已满额', { exact: true })).toHaveCount(0);
  await expect(page.getByText('风险与打回', { exact: true })).toHaveCount(0);
  await expect(page.getByText('乱序 1~5 条')).toHaveCount(0);
  await expect(page.getByPlaceholder('开始日期')).toBeVisible();
  await expect(page.getByPlaceholder('结束日期')).toBeVisible();
  await expect(page.getByText('排期节点')).toHaveCount(0);
  await expect(page.getByText('2026-11-30').first()).toBeVisible();
  await expect(
    page.getByRole('columnheader', { name: '商详状态' }),
  ).toBeVisible();
  await expect(page.getByText('已采集', { exact: true })).toBeVisible();
  await expect(page.getByText('商详 待采集')).toBeVisible();
  await expect(page.getByText('人工 已建档')).toBeVisible();
  await expect(page.getByText('采集画廊').first()).toBeVisible();
  await expect(page.getByRole('button', { name: /导入分配表/ })).toBeVisible();
  await expect(page.getByRole('button', { name: /批量采集商详/ })).toHaveCount(
    0,
  );
  await expect(page.getByRole('button', { name: /审\s*核/ })).toHaveCount(0);
  await expect(
    page.getByRole('button', { name: /分栏质检工作台/ }),
  ).toHaveCount(0);
  await expect(page.getByRole('button', { name: /新增 SKU/ })).toHaveCount(0);
  await expect(page.getByRole('button', { name: /万邦采集/ })).toHaveCount(0);
  await expect(page.getByRole('button', { name: /导出/ })).toHaveCount(0);
  await expect(page.getByRole('button', { name: /更多/ })).toHaveCount(0);
  await expect(page.getByText('一级类目', { exact: true })).toBeVisible();
  await expect(page.getByText('二级类目', { exact: true })).toBeVisible();
  await expect(page.getByText('三级类目', { exact: true })).toBeVisible();
  await expect(page.getByText('可制数', { exact: true })).toBeVisible();
  await expect(page.getByText('全部一级类目')).toHaveCount(0);
  await expect(page.getByText('全部三级类目')).toHaveCount(0);
  await expect(page.getByText('全部可制数')).toHaveCount(0);
  await expect(page.getByText('全部二级类目')).toHaveCount(0);

  const firstGalleryAction1440 = page.getByText('采集画廊').first();
  const actionBox1440 = await firstGalleryAction1440.boundingBox();
  expect(actionBox1440).not.toBeNull();
  expect(actionBox1440?.height ?? 999).toBeLessThanOrEqual(28);
  const firstRowBox1440 = await page
    .locator('.ant-table-tbody .ant-table-row')
    .first()
    .boundingBox();
  expect(firstRowBox1440).not.toBeNull();
  expect(firstRowBox1440?.height ?? 999).toBeLessThanOrEqual(76);

  if (shotDir) {
    await page.screenshot({
      path: `${shotDir}/jd_graphic_list_1440.png`,
      fullPage: false,
    });
  }

  // 验证 1280×800 中等视口下操作列与行高依然单行不折行
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.waitForTimeout(150);
  const actionBox1280 = await firstGalleryAction1440.boundingBox();
  expect(actionBox1280).not.toBeNull();
  expect(actionBox1280?.height ?? 999).toBeLessThanOrEqual(28);
  const firstRowBox1280 = await page
    .locator('.ant-table-tbody .ant-table-row')
    .first()
    .boundingBox();
  expect(firstRowBox1280).not.toBeNull();
  expect(firstRowBox1280?.height ?? 999).toBeLessThanOrEqual(76);

  if (shotDir) {
    await page.screenshot({
      path: `${shotDir}/jd_graphic_list_1280.png`,
      fullPage: false,
    });
  }

  await page.setViewportSize({ width: 1440, height: 900 });

  // 2. 打开导入弹窗验证按日选择 + 两段式预解析预览展示
  await page.getByRole('button', { name: /导入分配表/ }).click();
  await expect(page.getByText('本表所属日期（每日一表）：')).toBeVisible();
  await page.getByText('从 Excel 复制粘贴多行').click();
  await page
    .locator('textarea')
    .fill('电脑、办公\t外设产品\t扩展坞\t100007751145\t华为扩展坞\t2');
  await page.getByRole('button', { name: /立即预解析校验/ }).click();
  await expect(page.getByText('预计新增 2')).toBeVisible();
  await expect(page.getByText('8 → 5 条')).toBeVisible();
  if (shotDir) {
    await page.waitForTimeout(250);
    await page.screenshot({
      path: `${shotDir}/jd_graphic_import_preview.png`,
      fullPage: false,
    });
  }
  await page.locator('.ant-modal-close').first().click();

  // 3. 点击列表中第一条「采集画廊」跳转到独立详情界面（去框化左商品信息 + 右京东种草原生视觉流）
  await page.getByText('采集画廊').first().click();
  await expect(page).toHaveURL(/\/manage\/jd\/graphic\/detail\?id=17/);
  await expect(page.getByRole('button', { name: /返回列表/ })).toHaveCount(0);

  // 验证浏览器原生后退/前进可精准回到列表并再返回详情页
  await page.goBack();
  await expect(page).toHaveURL(/\/manage\/jd\/graphic(\?|$)/);
  await expect(page.getByText('采集画廊').first()).toBeVisible();
  await page.goForward();
  await expect(page).toHaveURL(/\/manage\/jd\/graphic\/detail\?id=17/);
  await expect(page.getByRole('button', { name: /返回列表/ })).toHaveCount(0);

  // 确认顶栏翻页器、日表标签及旧版多余按钮已全部移除，且无 Card 外框
  for (const removedLabel of [
    '上一个',
    '下一个',
    '万邦刷新商详',
    '粘贴规格快速建档',
    '万邦凭据',
    'AI 策划',
    'SOP 规范',
    '去分栏质检台',
    '上传参考图',
    '新增成片',
  ]) {
    await expect(
      page.getByRole('button', { name: new RegExp(removedLabel) }),
    ).toHaveCount(0);
  }
  await expect(page.getByText(/日表 2026-11-30/)).toHaveCount(0);
  await expect(page.locator('.ant-card-bordered')).toHaveCount(0);

  // 左栏：商品名称、价格、SKU、采集后 SKU 图片、商品参数
  await expect(
    page.getByText('KanDao看到 Meeting Pro2 360°全景AI视频会议一体机').first(),
  ).toBeVisible();
  await expect(page.getByText('100270991105').first()).toBeVisible();
  await expect(page.getByText('采集后 SKU 图片')).toBeVisible();
  await expect(page.getByText('商品参数')).toBeVisible();
  await expect(page.getByText('360°双鱼眼')).toBeVisible();

  // 右栏：4 张 3:4 竖图横排（无序号与底条遮挡）+ 原生粗体标题与正文（无挂载商品小横卡）
  await expect(page.getByText('1/4')).toHaveCount(0);
  await expect(page.getByText('2/4')).toHaveCount(0);
  await expect(page.getByText('3/4')).toHaveCount(0);
  await expect(page.getByText('4/4')).toHaveCount(0);
  await expect(page.getByText('自营', { exact: true })).toHaveCount(0);
  await expect(
    page.getByText('小会议室一台顶全套，360全景会议实测'),
  ).toBeVisible();
  await expect(page.getByText(/实测5米范围内拾音很稳/)).toBeVisible();

  if (shotDir) {
    await page.waitForTimeout(250);
    await page.screenshot({
      path: `${shotDir}/jd_graphic_detail_gallery.png`,
      fullPage: false,
    });
  }

  // 切换第 2 条成品
  await page.getByText('成品 2', { exact: true }).click();
  await expect(
    page.getByText('开箱看到全景会议机，配件清单一次看清'),
  ).toBeVisible();

  // 4. 访问待采集/无成品 SKU（id=2），验证 4 个柔和无框 3:4 占位与空态展示
  await page.goto('/manage/jd/graphic/detail?id=2');
  await expect(page.getByText('1/4')).toHaveCount(0);
  await expect(page.getByText('待生成成品图')).toHaveCount(4);
  await expect(page.getByText('待生成种草标题')).toBeVisible();
  if (shotDir) {
    await page.waitForTimeout(250);
    await page.screenshot({
      path: `${shotDir}/jd_graphic_detail_empty.png`,
      fullPage: false,
    });
  }

  // 5. 切换至「制作池」，验证一阶段一动作：全部就绪干净总览、待制作显一键重试/补做、已过审显导出表格、待审核显去审核
  await page.goto('/manage/jd/graphic');
  await page.getByText('制作池', { exact: true }).click();
  await expect(page).toHaveURL(/tab=production/);
  await expect(page.getByText('全部就绪')).toBeVisible();
  await expect(page.getByRole('button', { name: /批量自动制作/ })).toHaveCount(
    0,
  );
  await expect(page.getByRole('button', { name: /打包过审 ZIP/ })).toHaveCount(
    0,
  );
  await expect(page.getByRole('button', { name: /导出表格/ })).toHaveCount(0);

  await page.getByText('待制作', { exact: true }).click();
  await expect(
    page.getByRole('button', { name: /一键重试 \/ 补做/ }),
  ).toBeVisible();

  await page.getByText('已过审', { exact: true }).click();
  await expect(page.getByRole('button', { name: /导出表格/ })).toBeVisible();

  await page.getByText('待审核', { exact: true }).click();
  await expect(page.getByRole('button', { name: /去审核/ })).toBeVisible();
  // 待采未完成商品不应进入制作池
  await expect(page.getByText('100007751145')).toHaveCount(0);
  // 校验已采商品「制作详情」可跳转详情页且浏览器原生后退仍精准回到制作池
  await page.getByText('制作详情').first().click();
  await expect(page).toHaveURL(
    /\/manage\/jd\/graphic\/detail\?id=17.*from=production/,
  );
  await expect(page.getByRole('button', { name: /返回列表/ })).toHaveCount(0);
  await page.goBack();
  await expect(page).toHaveURL(/\/manage\/jd\/graphic\?tab=production/);
  await page.getByText('待审核', { exact: true }).click();
  await expect(page.getByRole('button', { name: /去审核/ })).toBeVisible();

  await page.getByRole('button', { name: /去审核/ }).click();
  await expect(page).toHaveURL(/\/manage\/jd\/graphic\/audit/);
  await expect(
    page.getByText('KanDao看到 Meeting Pro2 360°全景AI视频会议一体机').first(),
  ).toBeVisible();
  await expect(page.getByText('1/4')).toHaveCount(0);
  await expect(
    page.getByText('小会议室一台顶全套，360全景会议实测', { exact: true }),
  ).toBeVisible();
  await expect(page.getByRole('button', { name: /驳\s*回/ })).toBeVisible();
  const approveBtn = page.getByRole('button', { name: /通\s*过/ });
  await expect(approveBtn).toBeVisible();
  const approveBox = await approveBtn.boundingBox();
  expect(approveBox).not.toBeNull();
  expect(approveBox?.x ?? 0).toBeGreaterThan(1100);
  expect(approveBox?.y ?? 0).toBeGreaterThan(700);
  await expect(page.getByText('单条质检决断')).toHaveCount(0);
  await expect(page.getByText('优质通过')).toHaveCount(0);
  if (shotDir) {
    await page.waitForTimeout(250);
    await page.screenshot({
      path: `${shotDir}/jd_graphic_audit_split.png`,
      fullPage: false,
    });
  }

  // 点击「通过」提交审核并进入暂无待审成品兜底态，随后点击「返回制作池」应准确回到制作池
  await page.getByRole('button', { name: /通\s*过/ }).click();
  await expect(page.getByText('暂无待审成品')).toBeVisible();
  await expect(page.getByRole('button', { name: /通\s*过/ })).toBeDisabled();
  await expect(page.getByRole('button', { name: /驳\s*回/ })).toBeDisabled();
  await page.getByRole('button', { name: /返回制作池/ }).click();
  await expect(page).toHaveURL(/\/manage\/jd\/graphic\?tab=production/);

  expect(errors).toEqual([]);
});

test('SKU 3992 嵌套变体规格清洗与 SKIPPED 配方状态不触发死循环崩溃', async ({
  page,
}) => {
  const errors: string[] = [];
  page.on('pageerror', (err) => errors.push(err.message));

  await page.route('**/api/**', async (route) => {
    const reqUrl = new URL(route.request().url());
    const p = reqUrl.pathname;
    if (p === '/api/currentUser') return route.fallback();
    if (p === '/api/jd/graphic/skus/3992') {
      return route.fulfill({
        json: {
          success: true,
          data: {
            item: {
              id: 3992,
              skuId: '100378335648',
              skuName: '回力女鞋2026春季新款透气网面休闲运动鞋',
              collectedTitle: '回力女鞋休闲运动鞋 黑色【简约款】',
              catL1: '鞋靴',
              catL2: '女鞋',
              catL3: '休闲鞋',
              maxCount: 3,
              assignDate: '2026-12-01',
              sourceSheet: '12月01日分配表.xlsx',
              nodeKey: '2026-11-30_2026-12-02',
              nodeIndex: 1,
              nodeLabel: '第 1 节点',
              nodeRange: '11.30 - 12.02',
              dayInNode: 2,
              productUrl: 'https://item.jd.com/100378335648.html',
              coverUrl: SAMPLE_SVG,
              price: 89,
              brand: '回力',
              shopName: '回力官方旗舰店',
              mainImages: [SAMPLE_SVG],
              skuImages: [SAMPLE_SVG],
              detailImages: [],
              props: {
                品牌: '回力',
                '100378335648': {
                  尺码: '39',
                  颜色: '黑色【简约款】',
                },
                '100378335649': {
                  尺码: '40',
                  颜色: '米白色',
                },
                鞋面材质: ['织物', '合成革'],
                脏字段: '[object Object]',
              },
              directions: [],
              collectStatus: 'success',
              collectSource: 'mock-wanbang',
              collectError: '',
              collectedAt: 1732944000000,
              orgId: 0,
              orgName: '',
              creatorId: 1,
              creatorName: '管理员',
              createdAt: 1732943000000,
              updatedAt: 1732944000000,
              producedCount: 0,
              approvedCount: 0,
              excellentCount: 0,
              pendingCount: 0,
              rejectedCount: 0,
              items: [],
            },
            prevId: 0,
            nextId: 0,
            position: 1,
            total: 1,
          },
        },
      });
    }
    if (p === '/api/jd/graphic/skus/3992/preview-prompt') {
      return route.fulfill({
        json: {
          success: true,
          data: {
            status: 'SKIPPED',
            skipped: true,
            skipReason: '当前商品缺少匹配实景空镜（已拦截盲目生图）',
            productMode: 'wearable',
            body_zone: 'footwear',
          },
        },
      });
    }
    return route.fulfill({ json: { success: true, data: {} } });
  });

  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/manage/jd/graphic/detail?id=3992');

  await expect(page.getByTestId('left-split-column')).toBeVisible();
  await expect(page.getByText('页面出现错误')).toHaveCount(0);
  await expect(page.getByText('黑色【简约款】').first()).toBeVisible();
  await expect(page.getByText('39', { exact: true })).toBeVisible();
  await expect(page.getByText('织物 / 合成革')).toBeVisible();
  await expect(page.getByText('[object Object]')).toHaveCount(0);

  // 按需执行 Prompt 编排门禁：初始未点击前不应自动触发 SKIPPED
  const orchestrateBtn = page
    .getByRole('button', { name: '按商品执行 Prompt 编排' })
    .first();
  await expect(orchestrateBtn).toBeVisible();
  await expect(
    page.getByText('已智能跳过：缺匹配场景/资产（已拦截盲目生图）'),
  ).toHaveCount(0);

  // 点击触发编排后，左右两栏联动拉取 preview-prompt 并展示 SKIPPED 状态
  await orchestrateBtn.click();
  await expect(
    page.getByText('已智能跳过：缺匹配场景/资产（已拦截盲目生图）').first(),
  ).toBeVisible();

  // 切换至 1920x1080 全屏视口，校验右栏工作台宽度 100% 撑满（无 1040px 截断）
  await page.setViewportSize({ width: 1920, height: 1080 });
  const workspaceCard = page.getByTestId('right-prompt-workspace-card');
  await expect(workspaceCard).toBeVisible();
  const workspaceMetrics = await workspaceCard.evaluate((el) => {
    const rect = el.getBoundingClientRect();
    const parent = el.parentElement;
    const parentRect = parent?.getBoundingClientRect();
    const parentStyle = parent ? window.getComputedStyle(parent) : null;
    return {
      width: rect.width,
      parentWidth: parentRect?.width ?? 0,
      parentMaxWidth: parentStyle?.maxWidth ?? '',
    };
  });
  expect(workspaceMetrics.parentMaxWidth).toBe('none');
  expect(workspaceMetrics.width).toBeGreaterThan(1040);
  expect(
    Math.abs(workspaceMetrics.width - workspaceMetrics.parentWidth),
  ).toBeLessThanOrEqual(8);

  expect(errors).toEqual([]);
});
