import { describe, expect, it } from 'vitest';
import {
  composeJdRejectReason,
  JD_GRAPHIC_QUICK_REJECT_REASONS,
} from './JdGraphicRejectModal';
import {
  cleanJdSeedExportBodyText,
  countJdCopyWords,
  detectSopSpecialHints,
  evaluateJdGraphicPost,
  formatJdSeedBodyText,
  hasSpaceUsedAsBreakInTitle,
  parseJdSeedBodyBlocks,
  scanSopSensitiveWords,
} from './jdGraphicSopRules';

describe('jdGraphicSopRules', () => {
  it('按 SOP 口径准确折算纯中文与中英混合标题字数', () => {
    expect(countJdCopyWords('初冬穿这鞋脚腕暖乎乎遛弯不累脚')).toBe(15);
    expect(countJdCopyWords('iPhone 拍照必开 3 个设置，夜景清晰度拉满')).toBe(
      19,
    );
    expect(countJdCopyWords('华为 MateDock 3 扩展坞实测')).toBe(12);
  });

  it('检测标题空格代断句并放行标准中文标点', () => {
    expect(hasSpaceUsedAsBreakInTitle('显高显瘦 通勤大衣这样穿')).toBe(true);
    expect(hasSpaceUsedAsBreakInTitle('显高显瘦，通勤大衣这样穿')).toBe(false);
    expect(hasSpaceUsedAsBreakInTitle('华为 MateDock 3 扩展坞实测')).toBe(
      false,
    );
    expect(hasSpaceUsedAsBreakInTitle('小个子秋冬大衣｜显高不压个')).toBe(
      false,
    );
  });

  it('扫描 SOP 跨词连读误伤、AI万能套话与广告法违禁词', () => {
    const hits = scanSopSensitiveWords(
      '粉色毛衣的冬日治愈，姐妹们按头安利！这款宝藏独立设计真是干皮救星。',
    );
    const words = hits.map((h) => h.word);
    expect(words).toContain('冬日治愈');
    expect(words).toContain('宝藏独立');
    expect(words).toContain('姐妹们');
    expect(words).toContain('按头安利');
    expect(words).toContain('救星');
  });

  it('识别禁做类目、Apple六禁令及带屏设备专条', () => {
    const appleHints = detectSopSpecialHints(
      '电脑、办公',
      '平板电脑',
      '平板电脑',
      'Apple iPad Pro',
    );
    expect(appleHints.some((h) => h.includes('Apple'))).toBe(true);
    expect(appleHints.some((h) => h.includes('影视剧画面'))).toBe(true);

    const forbidden = detectSopSpecialHints(
      '服饰内衣',
      '内衣',
      '文胸',
      '无痕内衣',
    );
    expect(forbidden.some((h) => h.includes('禁做'))).toBe(true);
  });

  it('对符合 12~20 字标题、80~250 字正文及 3 张以上图片的稿件给出高分且零 error', () => {
    const body =
      '出差带轻薄本最烦接口不够，接了投影仪就没法插U盘。这枚华为MateDock3扩展坞体积只有掌心大，铝合金外壳散热比塑料稳很多，实测同时外接4K显示器与千兆网口连续开会两小时不掉帧。挑扩展坞建议先看笔记本C口是否支持视频输出，日常通勤包里常备一个很省心。';
    const res = evaluateJdGraphicPost({
      title: '出差桌面一根线，华为扩展坞实测太稳了',
      bodyText: body,
      mediaCount: 4,
      skuId: '100007751145',
      productName: '华为MateDock 3 扩展坞',
      catL1: '电脑、办公',
      catL2: '外设产品',
      catL3: '扩展坞',
    });
    expect(res.issues.filter((i) => i.severity === 'error')).toHaveLength(0);
    expect(res.score).toBeGreaterThanOrEqual(90);
  });

  it('支持联动后台自定义规则配置中的标题最少/最多字数阈值', () => {
    const customEval = evaluateJdGraphicPost(
      {
        title: '出差桌面一根线扩展坞太稳了',
        bodyText:
          '这是一段包含标点符号的测试正文内容，模拟实际种草体验与参数细节介绍，用来测试动态阈值。',
        mediaCount: 4,
        skuId: '100007751145',
        productName: '华为扩展坞',
        catL1: '电脑、办公',
        catL2: '外设产品',
        catL3: '扩展坞',
      },
      null,
      {
        minTitleWords: 15,
        maxTitleWords: 18,
        minBodyWords: 20,
        maxBodyWords: 100,
      },
    );
    expect(
      customEval.issues.some((i) => i.message.includes('少于配置下限 15 字')),
    ).toBe(true);
  });

  it('能将单行挤在一起的分点文案拆分为「首段+分点清单+收尾」且字数零损耗并幂等', () => {
    const raw =
      '夜里河边垂钓，换饵收线腾不出手按灯，摸黑折腾半天实在费劲。实测探路蜂这款头灯，挥手感应一挥就亮，双手忙钓鱼不用分心。· 双灯组设计｜中间主灯照远，两侧泛光照近，挂饵看漂都清楚。· 五档光模式｜按图上红色开关逐档切换，强弱随场景调。· Type-C充电｜内置1200mAh聚合物电池，充满能撑整晚垂钓，5到10小时续航够用。机身防水，河边起雾沾水也不慌，常夜钓、露营走夜路的朋友，头围可调，戴一晚也不勒头。';
    const formatted = formatJdSeedBodyText(raw);
    expect(countJdCopyWords(formatted)).toBe(countJdCopyWords(raw));
    expect(formatJdSeedBodyText(formatted)).toBe(formatted);

    const blocks = parseJdSeedBodyBlocks(raw);
    expect(blocks).toHaveLength(3);
    expect(blocks[0]).toEqual({
      type: 'paragraph',
      text: '夜里河边垂钓，换饵收线腾不出手按灯，摸黑折腾半天实在费劲。实测探路蜂这款头灯，挥手感应一挥就亮，双手忙钓鱼不用分心。',
    });
    expect(formatted.startsWith('夜里河边垂钓')).toBe(true);
    expect(formatted).toContain('\n机身防水');
    expect(formatted).not.toContain('\u3000');
    expect(formatted).not.toContain('\n\n');
    expect(blocks[1].type).toBe('bullets');
    if (blocks[1].type === 'bullets') {
      expect(blocks[1].items.map((it) => it.label)).toEqual([
        '双灯组设计',
        '五档光模式',
        'Type-C充电',
      ]);
    }
    expect(blocks[2]).toEqual({
      type: 'paragraph',
      text: '机身防水，河边起雾沾水也不慌，常夜钓、露营走夜路的朋友，头围可调，戴一晚也不勒头。',
    });
  });

  it('能为三句纯散文自动分三段（顶格无首行缩进且不空行），同时绝不误拆阿迪达斯·三叶草等词中圆点', () => {
    const prose =
      '以前多人开远程会，总有人挤不出镜头还得来回传麦克风。这台阿迪达斯·三叶草联名款Meeting Pro2拾音很稳。直接插HDMI和电源就能投屏，会议室桌面瞬间清爽不少。';
    const formatted = formatJdSeedBodyText(prose);
    const lines = formatted.split('\n');
    expect(lines).toHaveLength(3);
    expect(lines.every((ln) => !ln.startsWith('　'))).toBe(true);
    expect(formatted).not.toContain('\n\n');
    expect(formatted).toContain('阿迪达斯·三叶草');
    expect(formatJdSeedBodyText(formatted)).toBe(formatted);
  });

  it('能拆分无句号粘连的分点（如不扎脸· 轻到没存在感｜...）并清理全角标点旁多余空格', () => {
    const stuck =
      '秋冬进山最怕风吹脑门，耳朵冻得生疼还没地方躲。上周徒步全程戴的就是这顶伯希和芥末黄冷帽。\n\n· Polartec抓绒 ｜ 绒面细腻贴肤，山口风刮过来头顶不进风，摸着软乎乎不扎脸· 轻到没存在感｜整顶轻盈服帖，戴一下午摘下来额头也没有勒印· 一帽三戴｜翻檐当冷帽、拉低护耳、平铺当围脖套都行，行头瞬间减一件。\n\n芥末黄在林子里拍照也很显眼出片。徒步、骑行、通勤怕冻头的姐妹都能用，弹性帽口不挑头围，素颜出门套上就走。';
    const formatted = formatJdSeedBodyText(stuck);
    expect(formatJdSeedBodyText(formatted)).toBe(formatted);
    expect(formatted).toContain('· Polartec抓绒｜绒面细腻贴肤');
    expect(formatted).toContain('摸着软乎乎不扎脸。\n· 轻到没存在感｜');
    expect(formatted).toContain('额头也没有勒印。\n· 一帽三戴｜');

    const blocks = parseJdSeedBodyBlocks(stuck);
    expect(blocks).toHaveLength(3);
    expect(blocks[1].type).toBe('bullets');
    if (blocks[1].type === 'bullets') {
      expect(blocks[1].items.map((it) => it.label)).toEqual([
        'Polartec抓绒',
        '轻到没存在感',
        '一帽三戴',
      ]);
      expect(blocks[1].items[0].content.endsWith('。')).toBe(true);
      expect(blocks[1].items[1].content.endsWith('。')).toBe(true);
    }
  });

  it('cleanJdSeedExportBodyText 能清除历史全角缩进并按所见换行保留人工编辑分段', () => {
    const legacy =
      '　　红黑织带撑开松手会利索回弹。\n\n· 多光源设计 ｜ 中央主灯亮度够用\n　　初冬林子里光线沉得快。';
    expect(cleanJdSeedExportBodyText(legacy)).toBe(
      '红黑织带撑开松手会利索回弹。\n\n· 多光源设计 ｜ 中央主灯亮度够用\n初冬林子里光线沉得快。',
    );
  });

  it('兼容全角中点 \\u30fb（・）与项目符号 \\u2219（∙）分点换行并解析', () => {
    const raw =
      '清晨进山风大冷得快，戴普通毛线帽容易透风。・加厚防风层｜双层针织锁温不漏风。∙ 弹性帽口｜头围 54-60cm 都能戴得稳不勒额头。通勤户外都顺手。';
    const formatted = formatJdSeedBodyText(raw);
    expect(formatJdSeedBodyText(formatted)).toBe(formatted);
    expect(formatted).toContain('\n· 加厚防风层｜');
    expect(formatted).toContain('\n· 弹性帽口｜');

    const blocks = parseJdSeedBodyBlocks(raw);
    expect(blocks).toHaveLength(3);
    expect(blocks[1].type).toBe('bullets');
    if (blocks[1].type === 'bullets') {
      expect(blocks[1].items.map((it) => it.label)).toEqual([
        '加厚防风层',
        '弹性帽口',
      ]);
    }
  });

  it('JD_GRAPHIC_QUICK_REJECT_REASONS 与 composeJdRejectReason 支持去重组合与自定义理由', () => {
    expect(JD_GRAPHIC_QUICK_REJECT_REASONS).toEqual([
      '商品不符',
      'AI致幻',
      'AI感',
      '标题文案AI感重',
      '商品与场景不符',
      '动作奇怪',
    ]);
    expect(composeJdRejectReason([], '   ')).toBe('');
    expect(
      composeJdRejectReason(
        ['商品不符', '动作奇怪', '商品不符'],
        '  第2张帽檐颜色偏浅  ',
      ),
    ).toBe('商品不符；动作奇怪；第2张帽檐颜色偏浅');
  });
});
