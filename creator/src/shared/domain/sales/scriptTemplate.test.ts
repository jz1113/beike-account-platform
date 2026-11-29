import { describe, expect, it } from 'vitest';
import { normalizeScriptTemplate } from './scriptTemplate';

const legacy = { title: '开衫穿搭', durationSec: 6, format: 'presenter', voiceMode: 'none', shots: [{ start: 0, end: 6, beats: [
  { start: 0, end: 2, action: '坐姿看镜头', requiredView: 'worn' },
  { start: 2, end: 6, action: '起身转身展示背部', requiredView: 'back' },
] }] };

describe('sales reference script template', () => {
  it('upgrades legacy scripts into a one-take template with asset slots', () => {
    const script = normalizeScriptTemplate(legacy)!;
    expect(script.visualSpec.oneTake).toBe(true);
    expect(script.assetSlots.productViews).toEqual(['worn', 'back']);
    expect(script.assetSlots.persona.presence).toBe('silent_model');
    expect(script.shots[0].beats[1].actionTemplate).toBe('起身转身展示背部');
  });

  it('keeps source locations separate from photographic style and never labels unknown exclusions as products', () => {
    const script = normalizeScriptTemplate({ ...legacy, shots: [{ beats: [{ start: 0, end: 6, action: '抬手展示商品', scene: '旧服装店的红色试衣帘前' }] }],
      sourceExclusions: [{ type: 'scene', term: '旧服装店', replacementRule: '用当前场景' }, { type: 'future_type', term: '旧专属元素' }],
    })!;
    expect(script.visualSpec.styleSummary).toBe('');
    expect(script.shots[0].beats[0].scene).toBe('旧服装店的红色试衣帘前');
    expect(script.sourceExclusions.map((item) => item.type)).toEqual(['scene', 'copy_claim']);
  });
});

it('preserves visible subtitles and drops stale transcript fields for silent source videos', () => {
  const script = normalizeScriptTemplate({
    audioAvailable: false, voiceMode: 'speech',
    shots: [{ start: 0, end: 2, beats: [{ start: 0, end: 2, subtitle: '屏幕标题',
      voice: { mode: 'speech', speaker: '原片人物', text: '不应出现的台词', linePattern: '旧句式' },
    }] }],
  });
  expect(script?.voiceMode).toBe('none');
  expect(script?.shots[0].beats[0]).toMatchObject({
    subtitle: '屏幕标题', voice: { mode: 'none', speaker: '', text: '', linePattern: '' },
  });
});
