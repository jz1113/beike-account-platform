import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import { configureBrowserRuntime } from '@client/shared/config/runtime';
import { setPlatformRelayCatalog } from '@client/shared/models/platformCatalog';
import { getModelLogoDataUri } from '@client/shared/ui/ModelIcons';
import { groupModelsByGeneration } from '@shared/domain/models/modelGrouping';
import { listSelectableModels } from '@shared/domain/models/modelCatalog';
import { mediaModelRowLabels, menuLabelForModel, PromptBarModelPickerModal } from './PromptBarModelPickerModal';

vi.mock('../PromptBarProvider', () => ({
  usePromptBarBindings: () => ({ useSelection: () => vi.fn() }),
}));

describe('model picker labels', () => {
  it.each(['image', 'video'] as const)('groups %s custom routes under 自配 with optional provider filter chips', (modalityKind) => {
    const storage = {
      getItem: (key: string) => key === 'custom_models' ? JSON.stringify([
        { routeId: 'gateway-route', customBaseUrl: 'https://ai.comfly.org' },
        { routeId: 'global-route', customBaseUrl: 'https://gateway.example/v1' },
        { routeId: 'relay-route', customBaseUrl: 'https://ai.comfly.org/fal' },
        { routeId: 'direct-route', customBaseUrl: 'https://queue.fal.run' },
        { routeId: 'official-route', customBaseUrl: 'https://api.openai.com' },
      ]) : null,
      setItem() {},
      removeItem() {},
    };
    vi.stubGlobal('window', {});
    vi.stubGlobal('localStorage', storage);
    configureBrowserRuntime({ storage });
    try {
      const image = modalityKind === 'image';
      const model = (id: string, upstreamId: string, provider: string) => ({ id, upstreamId, provider, name: upstreamId, desc: '' });
      const models = [
        model('relay-route', image ? 'gpt-image-2' : 'wan3.0-video', 'Comfly · Fal · comfly'),
        model('gateway-route', image ? 'gpt-image-2' : 'wan3.0-video', 'Comfly 网关'),
        model('global-route', image ? 'doubao-seedream-4-5-251128' : 'doubao-seedance-2.0-mini', '全局默认'),
        model('direct-route', image ? 'qwen-image-3' : 'minimax-h3-max', 'Fal 直连'),
        model('official-route', image ? 'gpt-image-2.6-sunburst' : 'sora-2', 'OpenAI 官方'),
      ];
      const render = (selectedModelId: string) => renderToStaticMarkup(createElement(PromptBarModelPickerModal, {
        models, selectedModelId, modalityKind, isOpen: true, onClose() {}, onSelectModel() {}, triggerRef: { current: null },
      }));
      for (const selected of ['gateway-route', 'global-route', 'relay-route', 'direct-route', 'official-route']) {
        const html = render(selected);
        expect(html.match(/>(平台算力|自配)<\/button>/g)).toEqual(['>平台算力</button>', '>自配</button>']);
        expect(html).toMatch(/aria-pressed="true"[^>]*>自配<\/button>/);
        expect(html).toMatch(/aria-pressed="true"[^>]*><span[^>]*>全部<\/span><\/button>/);
        expect(html).toContain('>Comfly 网关<');
        expect(html).toContain('>Fal 直连<');
        expect(html).toContain('>OpenAI 官方<');
        expect(html).not.toContain('>全部服务商<');
        expect(html).not.toContain('>默认<');
        expect(html).toContain(image ? 'GPT-Image-2' : 'Wan 3.0');
        expect(html).toContain(models[2].upstreamId);
        expect(html).toContain(models[3].upstreamId);
        expect(html).toContain(models[4].upstreamId);
      }
    } finally {
      configureBrowserRuntime({ storage: null });
      vi.unstubAllGlobals();
    }
  });

  it('merges chat custom routes into 自配 while listing active custom providers in filter chips', () => {
    const storage = {
      getItem: (key: string) => {
        if (key === 'beike_api_providers_v2') {
          return JSON.stringify([
            { id: 'comfly_gateway', name: 'Comfly 网关', providerType: 'openai', baseUrl: 'https://ai.comfly.org', apiKey: 'k1', enabled: true },
            { id: 'openrouter_relay', name: 'OpenRouter', providerType: 'openai', baseUrl: 'https://openrouter.ai/api/v1', apiKey: 'k2', enabled: true },
            { id: 'custom_111', name: '111', providerType: 'openai', baseUrl: 'https://relay-111.example.com/v1', apiKey: '', enabled: true },
            { id: 'openai_official', name: 'OpenAI 官方', providerType: 'openai', baseUrl: 'https://api.openai.com', apiKey: 'k3', enabled: true },
          ]);
        }
        if (key === 'beike_modality_models_v1_chat') {
          return JSON.stringify([
            { id: 'chat_comfly', name: 'GPT-5', modality: 'chat', vendor: 'openai', modelId: 'gpt-5', channelId: 'comfly_gateway' },
            { id: 'chat_custom', name: 'Claude 5.5 Opus', modality: 'chat', vendor: 'anthropic', modelId: 'claude-5.5-opus', channelId: 'openrouter_relay' },
            { id: 'chat_official', name: 'GPT-5.4 Official', modality: 'chat', vendor: 'openai', modelId: 'gpt-5.4', channelId: 'openai_official' },
          ]);
        }
        return null;
      },
      setItem() {},
      removeItem() {},
    };
    vi.stubGlobal('window', {});
    vi.stubGlobal('localStorage', storage);
    configureBrowserRuntime({ storage });
    try {
      const models = [
        { id: 'chat_comfly', upstreamId: 'gpt-5', provider: 'Comfly 网关', name: 'GPT-5', desc: '' },
        { id: 'chat_custom', upstreamId: 'claude-5.5-opus', provider: 'OpenRouter', name: 'Claude 5.5 Opus', desc: '' },
        { id: 'chat_official', upstreamId: 'gpt-5.4', provider: 'OpenAI 官方', name: 'GPT-5.4', desc: '' },
      ];
      const customHtml = renderToStaticMarkup(createElement(PromptBarModelPickerModal, {
        models, selectedModelId: 'chat_comfly', modalityKind: 'chat', isOpen: true, onClose() {}, onSelectModel() {}, triggerRef: { current: null },
      }));
      expect(customHtml.match(/>(平台算力|自配)<\/button>/g)).toEqual(['>平台算力</button>', '>自配</button>']);
      expect(customHtml).not.toContain('>API<');
      expect(customHtml).not.toContain('>官渠<');
      expect(customHtml).toMatch(/aria-pressed="true"[^>]*>自配<\/button>/);
      expect(customHtml).toMatch(/aria-pressed="true"[^>]*><span[^>]*>全部<\/span><\/button>/);
      expect(customHtml).toContain('>Comfly 网关<');
      expect(customHtml).toContain('>OpenRouter<');
      expect(customHtml).toContain('>111<');
      expect(customHtml).toContain('GPT-5');
      expect(customHtml).toContain('Claude Opus 5.5');
      expect(customHtml).toContain('GPT-5.4');
    } finally {
      configureBrowserRuntime({ storage: null });
      vi.unstubAllGlobals();
    }
  });

  it('always keeps 平台算力 and 自配 tabs visible and provides switch CTA when platform models are empty', () => {
    const html = renderToStaticMarkup(createElement(PromptBarModelPickerModal, {
      models: [], selectedModelId: '', modalityKind: 'image', isOpen: true, onClose() {}, onSelectModel() {}, triggerRef: { current: null },
    }));
    expect(html.match(/>(平台算力|自配)<\/button>/g)).toEqual(['>平台算力</button>', '>自配</button>']);
    expect(html).toContain('当前模态暂无平台算力模型');
    expect(html).toContain('>切换至自配</button>');
  });

  it('keeps the approved DeepSeek display name on the row while showing compact version labels in chips', () => {
    const ids = ['deepseek-v4.1-flash', 'deepseek-v4.1-flash-0910', 'deepseek-v4.1-flash-1017'];
    const html = renderToStaticMarkup(createElement(PromptBarModelPickerModal, {
      models: ids.map(id => ({ id, name: id, desc: '' })), selectedModelId: ids[2],
      isOpen: true, onClose() {}, onSelectModel() {}, triggerRef: { current: null }, modalityKind: 'chat',
    }));
    for (const label of ['1017', 'Flash', '0910', 'DeepSeek V4.1 Flash']) expect(html).toContain(`>${label}</span>`);
    expect(html).not.toContain('>Flash 0910</span>');
    expect(html).toContain('title="deepseek-v4.1-flash-0910 · Gateway"');
  });

  it('shows compact version labels in an expanded chat model group without repeating vendor prefix', () => {
    const geminiIds = ['gemini-4-neon', 'gemini-4-hydrogen', 'gemini-4-argon'];
    const geminiHtml = renderToStaticMarkup(createElement(PromptBarModelPickerModal, {
      models: geminiIds.map(id => ({ id, name: id, desc: '' })), selectedModelId: geminiIds[0],
      isOpen: true, onClose() {}, onSelectModel() {}, triggerRef: { current: null }, modalityKind: 'chat',
    }));
    expect(geminiHtml).toContain('>Gemini 4 Neon</span>');
    expect(geminiHtml).toContain('>Neon</span>');
    expect(geminiHtml).toContain('>Hydrogen</span>');
    expect(geminiHtml).toContain('>Argon</span>');
    expect(geminiHtml).not.toContain('>Gemini 4 Hydrogen</span>');
    expect(geminiHtml).not.toContain('>Gemini 4 Argon</span>');

    const gptIds = ['gpt-6.1-sol', 'gpt-6.1-terra'];
    const html = renderToStaticMarkup(createElement(PromptBarModelPickerModal, {
      models: gptIds.map(id => ({ id, name: id, desc: '' })), selectedModelId: gptIds[0],
      isOpen: true, onClose() {}, onSelectModel() {}, triggerRef: { current: null }, modalityKind: 'chat',
    }));
    expect(html).toContain('>GPT-6.1 Sol</span>');
    expect(html).toContain('>Sol</span>');
    expect(html).toContain('>Terra</span>');
    expect(html).not.toContain('>GPT-6.1 Terra</span>');
    expect(html).toContain('title="gpt-6.1-terra"');
  });

  it('keeps route labels in tooltips without adding badges to rows or variants', () => {
    const ids = ['deepseek-v4.1-flash', 'glm-5.3', 'glm-5.3-flash', 'gpt-image-2'];
    const render = (modalityKind: 'chat' | 'image', selectedModelId: string) => renderToStaticMarkup(createElement(PromptBarModelPickerModal, {
      models: ids.map(id => ({ id, name: id, desc: '' })), selectedModelId,
      isOpen: true, onClose() {}, onSelectModel() {}, triggerRef: { current: null }, modalityKind,
    }));
    const chat = render('chat', 'glm-5.3-flash');
    expect(chat).toContain('deepseek-v4.1-flash · Gateway');
    expect(chat).toContain('title="glm-5.3-flash · Channel ID"');
    expect(chat).toContain('>GLM-5.3-Flash</span>');
    expect(chat).toContain('>Flash</span>');
    expect(chat).toContain('>5.3</span>');
    expect(chat).not.toContain('>GLM-5.3</span>');
    expect(chat).toContain('title="glm-5.3"');
    expect(chat).not.toMatch(/>\s*(?:Gateway|Channel ID)</);
    const image = render('image', 'gpt-image-2');
    expect(image).toContain('gpt-image-2"');
    expect(image).not.toContain('>Deprecated<');
  });

  it.each([
    ['image', 'qwen-image-3', 'Qwen Image 3'],
    ['video', 'kling-4.0', 'Kling 4.0'],
    ['video', 'doubao-seedance-2-0-fast-260128', 'Seedance 2.0 Fast'],
    ['video', 'wan3.0-video-prime', 'Wan 3.0 Prime'],
  ] as const)('uses the %s catalog label for %s when the configured name is a raw ID', (kind, id, expected) => {
    expect(menuLabelForModel(id, id, kind)).toBe(expected);
  });

  it('uses the catalog name in place of a configured alias', () => {
    expect(menuLabelForModel('wan3.0-video-prime', 'Wan Studio Prime · Studio', 'video')).toBe('Wan 3.0 Prime');
    expect(menuLabelForModel('gpt-6.2-sol', 'Studio GPT', 'chat')).toBe('GPT-6.2 Sol');
  });

  it('renders the image families in catalog order with the retained GPT and Gemini entries', () => {
    const models = listSelectableModels('image').map(({ id, name }) => ({ id, name, desc: '' }));
    const html = renderToStaticMarkup(createElement(PromptBarModelPickerModal, {
      models, isOpen: true, onClose() {}, onSelectModel() {},
      triggerRef: { current: null }, modalityKind: 'image', selectedModelId: 'gpt-image-2.6-sunburst',
    }));
    const names = [/>GPT-Image-2\.6 Sunburst</, />GPT-Image-2\.5 (?:Sunburst|Flare)</, />GPT-Image-2</,
      />Seedream 5\.5</, />Seedream 5\.0 Flash</, />Nano Banana 2\.1</, />Qwen Image 3</];
    const positions = names.map(name => html.search(name));
    expect(positions.every(position => position >= 0), JSON.stringify(Object.fromEntries(names.map((name, index) => [name, positions[index]])))).toBe(true);
    expect(positions).toEqual(positions.toSorted((a, b) => a - b));
    expect(html.match(/>Nano Banana 2\.1</g)).toHaveLength(1);
    expect(html).toContain('>GPT-Image-2.6 Sunburst<');
    expect(html).toContain('>Flare</span>');
    expect(html).toContain('>Sunburst</span>');
    expect(html).not.toContain('>GPT-Image-2.6 Flare<');
    expect(html).not.toMatch(/全能版|标准版|Flare 2k|Sunburst 4k|>Nano Banana 2<|>Nano Banana Pro</i);
  });

  it('shows legacy and gateway identities without promoting them over a stable model ID', () => {
    const ids = ['gemini-3.1-flash-image-preview', 'gemini-3.1-flash-image', 'nano-banana-pro', 'grok-4.2-image'];
    const [google] = groupModelsByGeneration(ids, 'image');
    expect(google.rows[0].variants[0].primaryModelId).toBe('gemini-3.1-flash-image-preview');
    const html = renderToStaticMarkup(createElement(PromptBarModelPickerModal, {
      models: ids.map(id => ({ id, name: id, desc: '' })), selectedModelId: ids[0],
      isOpen: true, onClose() {}, onSelectModel() {}, triggerRef: { current: null }, modalityKind: 'image',
    }));
    expect(html).toContain('gemini-3.1-flash-image-preview · Legacy Preview');
    expect(html).toContain('nano-banana-pro · Gateway');
    expect(html).toContain('grok-4.2-image · Gateway');
    expect(menuLabelForModel('deepseek-flash', '', 'chat')).toBe('DeepSeek-V4.1-Flash');
    expect(menuLabelForModel('claude-5.5-opus', '', 'chat')).toBe('Claude Opus 5.5');
    expect(menuLabelForModel('mimo-v2.6-pro', '', 'chat')).toBe('MiMo-V2.6-Pro');
  });

  it('keeps the version when a seeded name contains only the model family', () => {
    expect(menuLabelForModel('wan3.0-video', 'Wan', 'video')).toBe('Wan 3.0');
    expect(menuLabelForModel('doubao-seedance-2.5', 'Seedance', 'video')).toBe('Seedance 2.5');
  });

  it('renders official video variants and identifies the Veo gateway alias', () => {
    const ids = ['wan3.0-video', 'wan3.0-video-prime', 'kling-4.0', 'kling-4.0-flash',
      'veo3.1', 'veo3.1-fast', 'veo3.1-pro', 'grok-imagine-video-1.5', 'grok-imagine-video-1.5-preview'];
    const models = ids.map(id => ({ id, name: id, desc: '' }));
    const render = (selectedModelId: string) => renderToStaticMarkup(createElement(PromptBarModelPickerModal, {
      models, selectedModelId, isOpen: true, onClose() {}, onSelectModel() {},
      triggerRef: { current: null }, modalityKind: 'video',
    }));
    const wan = render('wan3.0-video');
    expect(wan).toContain('>Wan 3.0</span>');
    expect(wan).toContain('>3.0</span>');
    expect(wan).toContain('>Prime</span>');
    expect(wan).not.toContain('>Wan 3.0 Prime</span>');
    expect(wan).not.toMatch(/>(?:Standard|Default)</);
    expect(render('kling-4.0-flash')).toContain('>Flash<');
    const veo = render('veo3.1-pro');
    expect(veo).toContain('>Pro</span>');
    expect(veo).toContain('title="veo3.1-pro · Gateway"');
    expect(veo).not.toContain('>Pro (Gateway)<');
    const grok = render('grok-imagine-video-1.5-preview');
    expect(grok.match(/>Grok Imagine Video 1\.5</g)).toHaveLength(1);
    expect(grok).not.toContain('>Default<');
  });

  it.each([
    { ids: ['doubao-seedance-2-0-260128', 'doubao-seedance-2-0-fast-260128', 'doubao-seedance-2.0-mini'], labels: ['2.0', 'Fast', 'Mini'] },
    { ids: ['wan3.0-video', 'wan3.0-video-prime'], labels: ['3.0', 'Prime'] },
    { ids: ['doubao-seedance-2.5', 'doubao-seedance-2.5-flash'], labels: ['2.5', 'Flash'] },
  ])('puts $labels.0 first in the video menu', ({ ids, labels }) => {
    const html = renderToStaticMarkup(createElement(PromptBarModelPickerModal, {
      models: ids.toReversed().map(id => ({ id, name: id, desc: '' })), selectedModelId: ids[0],
      isOpen: true, onClose() {}, onSelectModel() {}, triggerRef: { current: null }, modalityKind: 'video',
    }));
    const positions = labels.map(label => html.lastIndexOf(`>${label}<`));
    expect(positions.every(position => position >= 0)).toBe(true);
    expect(positions).toEqual(positions.toSorted((a, b) => a - b));
    expect(html).not.toMatch(/>Standard<|>Default</);
  });

  it('uses the same name sources for dropdown titles and variants', () => {
    const [section] = groupModelsByGeneration(['kling-video-v3', 'kling-video-v3-omni'], 'video');
    const labels = mediaModelRowLabels(section.rows[0], new Map([
      ['kling-video-v3', 'Kling Video v3'],
      ['kling-video-v3-omni', 'Kling Video v3 Omni'],
    ]), 'video');
    expect(labels?.title).toBe('Kling Video v3');
    expect(labels?.variants.get('omni')).toBe('Omni');

    const [seedance] = groupModelsByGeneration(['doubao-seedance-2-0-fast-260128'], 'video');
    const fast = mediaModelRowLabels(seedance.rows[0], new Map(), 'video');
    expect(fast?.title).toBe('Seedance 2.0');
    expect(fast?.variants.get('fast')).toBe('Fast');
  });

  it('surfaces 平台算力 as first tier-1 tab when platform models are present and hides upstream provider chips under 平台算力', () => {
    setPlatformRelayCatalog([
      {
        modelId: 'gpt-6-luna',
        name: 'GPT-6 Luna',
        vendor: 'openai',
        modality: 'multimodal',
        billing: 'token',
        unit: 'million_tokens',
        points: 0,
        priceInPoints: 15,
        priceOutPoints: 60,
        protocols: ['openai'],
      },
    ]);
    try {
      const html = renderToStaticMarkup(createElement(PromptBarModelPickerModal, {
        models: [
          { id: 'cloud:gpt-6-luna', upstreamId: 'gpt-6-luna', name: 'GPT-6 Luna', desc: '', provider: '平台算力' },
          { id: 'gpt-6-luna', upstreamId: 'gpt-6-luna', name: 'GPT-6 Luna', desc: '', provider: 'OpenAI 官方' },
        ],
        selectedModelId: 'cloud:gpt-6-luna',
        modalityKind: 'chat',
        isOpen: true,
        onClose() {},
        onSelectModel() {},
        triggerRef: { current: null },
      }));
      expect(html.match(/>(平台算力|自配)<\/button>/g)).toEqual(['>平台算力</button>', '>自配</button>']);
      expect(html).toMatch(/aria-pressed="true"[^>]*>平台算力<\/button>/);
      expect(html).not.toContain('>OpenAI 官方<');
    } finally {
      setPlatformRelayCatalog([]);
    }
  });

  it('renders monochrome model logos inside the dropdown list', () => {
    const html = renderToStaticMarkup(createElement(PromptBarModelPickerModal, {
      models: [
        { id: 'gemini-3.8-flash', upstreamId: 'gemini-3.8-flash', name: 'Gemini 3.8 Flash', desc: '' },
        { id: 'claude-5.5-opus', upstreamId: 'claude-5.5-opus', name: 'Claude 5.5 Opus', desc: '' },
      ],
      selectedModelId: 'gemini-3.8-flash',
      modalityKind: 'chat',
      isOpen: true,
      onClose() {},
      onSelectModel() {},
      triggerRef: { current: null },
    }));
    expect(html).toContain(getModelLogoDataUri('gemini-3.8-flash', false, true)!);
    expect(html).toContain(getModelLogoDataUri('gemini-3.8-flash', true, true)!);
    expect(html).not.toContain(getModelLogoDataUri('claude-5.5-opus', false, false)!);
  });
});
