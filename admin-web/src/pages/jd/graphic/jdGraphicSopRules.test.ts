import { describe, expect, it } from 'vitest';
import {
  countJdCopyWords,
  detectSopSpecialHints,
  evaluateJdGraphicPost,
  hasSpaceUsedAsBreakInTitle,
  scanSopSensitiveWords,
} from './jdGraphicSopRules';

describe('jdGraphicSopRules', () => {
  it('按 SOP 口径准确折算纯中文与中英混合标题字数', () => {
    expect(countJdCopyWords('初冬穿这鞋脚腕暖乎乎遛弯不累脚')).toBe(15);
    expect(countJdCopyWords('iPhone 拍照必开 3 个设置，夜景清晰度拉满')).toBe(19);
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
        bodyText: '这是一段包含标点符号的测试正文内容，模拟实际种草体验与参数细节介绍，用来测试动态阈值。',
        mediaCount: 4,
        skuId: '100007751145',
        productName: '华为扩展坞',
        catL1: '电脑、办公',
        catL2: '外设产品',
        catL3: '扩展坞',
      },
      null,
      { minTitleWords: 15, maxTitleWords: 18, minBodyWords: 20, maxBodyWords: 100 },
    );
    expect(
      customEval.issues.some((i) => i.message.includes('少于配置下限 15 字')),
    ).toBe(true);
  });
});
