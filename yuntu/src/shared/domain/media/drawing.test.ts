import { describe, expect, it } from 'vitest';
import { formatModelNameWithoutVendor } from './drawing';

describe('formatModelNameWithoutVendor', () => {
  it('去掉厂商前缀与线路代号', () => {
    expect(formatModelNameWithoutVendor('GPT-Image-2.6 Sunburst')).toBe('Image 2.6');
    expect(formatModelNameWithoutVendor('GPT-Image-2.5 Flare')).toBe('Image 2.5');
    expect(formatModelNameWithoutVendor('GPT-Image-2')).toBe('Image 2');
    expect(formatModelNameWithoutVendor('doubao-seedream-5.0')).toBe('seedream 5.0');
  });

  it('本身不含厂商的名称保持不变', () => {
    expect(formatModelNameWithoutVendor('Nano Banana 2')).toBe('Nano Banana 2');
    expect(formatModelNameWithoutVendor('Seedream 5.0 lite')).toBe('Seedream 5.0 lite');
  });

  it('去前缀后只剩版本号时保留原名', () => {
    expect(formatModelNameWithoutVendor('GPT-4o')).toBe('GPT-4o');
  });

  it('未提供模型时使用默认图片模型名', () => {
    expect(formatModelNameWithoutVendor(undefined)).toBe('Image 2');
  });
});
