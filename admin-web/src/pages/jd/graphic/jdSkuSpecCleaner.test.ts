import { describe, expect, it } from 'vitest';
import { buildCleanJdSpecRows } from './jdSkuSpecCleaner';

describe('buildCleanJdSpecRows', () => {
  it('清洗 SKU 567 冗余品牌、数字分类编码与零值毛重并优先展示颜色/尺码', () => {
    const result = buildCleanJdSpecRows(
      {
        品牌: 'Berghaus',
        商品分类: '1318',
        商品毛重: '0',
        尺码: 'L',
        颜色: '雪峰白（尺码偏小建议拍大一码）',
      },
      {
        brand: 'Berghaus',
        skuId: '10225117373309',
        catL1: '运动户外',
        catL2: '户外服饰',
        catL3: '冲锋衣裤',
      },
    );

    expect(result.filteredNoiseCount).toBe(3);
    expect(result.rows).toEqual([
      {
        key: '颜色',
        value: '雪峰白（尺码偏小建议拍大一码）',
        fullSpan: true,
      },
      {
        key: '尺码',
        value: 'L',
        fullSpan: false,
      },
    ]);
  });

  it('器物类 SKU 优先保留流明/续航/材质并将正数毛重规范为 kg 放至末尾', () => {
    const result = buildCleanJdSpecRows(
      {
        品牌: '探路蜂（EWPLORE WASP）',
        商品分类: '1318',
        商品毛重: '0.195',
        国补备案型号: 'T12-S',
        材质: 'ABS',
        最大流明: '200-500lm',
        最长续航: '5-10h(含)',
        颜色: '耀夜黑',
      },
      {
        brand: '探路蜂',
      },
    );

    expect(result.filteredNoiseCount).toBe(2);
    expect(result.rows[0]).toEqual({
      key: '颜色',
      value: '耀夜黑',
      fullSpan: false,
    });
    expect(result.rows.map((r) => r.key)).toEqual([
      '颜色',
      '材质',
      '最大流明',
      '最长续航',
      '国补备案型号',
      '商品毛重',
    ]);
    expect(result.rows[result.rows.length - 1]).toEqual({
      key: '商品毛重',
      value: '0.195 kg',
      fullSpan: false,
    });
  });

  it('剔除无效占位符、零值小数、重复 SKU 编号及与三级类目一致的分类字段', () => {
    const result = buildCleanJdSpecRows(
      {
        商品编号: '10086',
        三级类目: '冲锋衣裤',
        毛重: '0.00kg',
        防水等级: '--',
        产地: '暂无',
        上市时间: 'null',
        面料: 'GORE-TEX 3L 防风防水透气压胶面料',
      },
      {
        skuId: '10086',
        catL3: '冲锋衣裤',
      },
    );

    expect(result.filteredNoiseCount).toBe(6);
    expect(result.rows).toEqual([
      {
        key: '面料',
        value: 'GORE-TEX 3L 防风防水透气压胶面料',
        fullSpan: true,
      },
    ]);
  });

  it('展开匹配 context.skuId 的嵌套变体对象并过滤其他 SKU 变体与 [object Object] 脏值，数组用 / 拼接', () => {
    const result = buildCleanJdSpecRows(
      {
        品牌: '回力',
        商品编号: '100378335648',
        '100378335648': {
          尺码: '39',
          颜色: '黑色【简约款】',
          商品毛重: '0',
          产地: '暂无',
        },
        '100378335649': {
          尺码: '40',
          颜色: '米白',
        },
        鞋面材质: ['织物', '合成革', null, ''],
        脏字符串: '[object Object]',
        未知嵌套对象: { foo: 'bar' },
      },
      {
        brand: '回力',
        skuId: '100378335648',
      },
    );

    expect(result.rows).toEqual([
      {
        key: '颜色',
        value: '黑色【简约款】',
        fullSpan: false,
      },
      {
        key: '尺码',
        value: '39',
        fullSpan: false,
      },
      {
        key: '鞋面材质',
        value: '织物 / 合成革',
        fullSpan: false,
      },
    ]);
    // 品牌(1) + 商品编号(1) + 变体内零毛重/暂无(2) + 兄弟SKU对象(1) + 脏字符串(1) + 未知对象(1) = 7
    expect(result.filteredNoiseCount).toBe(7);
    expect(result.rows.some((r) => r.value.includes('[object Object]'))).toBe(
      false,
    );
  });

  it('无 context.skuId 或重复键时不产生重复键且彻底过滤嵌套对象', () => {
    const withBase = buildCleanJdSpecRows(
      {
        颜色: '经典黑',
        '100378335648': {
          颜色: '黑色【简约款】',
          尺码: '39',
          嵌套子对象: { nested: 1 },
        },
      },
      { skuId: '100378335648' },
    );

    expect(withBase.rows).toEqual([
      { key: '颜色', value: '经典黑', fullSpan: false },
      { key: '尺码', value: '39', fullSpan: false },
    ]);
    expect(withBase.filteredNoiseCount).toBe(1);

    const withoutCtx = buildCleanJdSpecRows({
      '100378335648': { 尺码: '39' },
      功能: ['防滑', { bad: true }],
    });
    expect(withoutCtx.rows).toEqual([
      { key: '功能', value: '防滑', fullSpan: false },
    ]);
    expect(withoutCtx.filteredNoiseCount).toBe(1);
  });
});
