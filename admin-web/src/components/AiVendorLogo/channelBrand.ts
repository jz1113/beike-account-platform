import bailian from '../../../../creator/src/client/assets/provider-logos/bailian.png';
import comfly from '../../../../creator/src/client/assets/provider-logos/comfly.png';
import fal from '../../../../creator/src/client/assets/provider-logos/fal.png';
import metaso from '../../../../creator/src/client/assets/provider-logos/metaso.png';
import moark from '../../../../creator/src/client/assets/provider-logos/moark.png';
import nvidia from '../../../../creator/src/client/assets/provider-logos/nvidia.svg';
import onebound from '../../../../creator/src/client/assets/provider-logos/onebound.png';
import openai from '../../../../creator/src/client/assets/provider-logos/openai.svg';
import qwen from '../../../../creator/src/client/assets/provider-logos/qwen.svg';
import sandai from '../../../../creator/src/client/assets/provider-logos/sandai.svg';
import soonstudio from '../../../../creator/src/client/assets/provider-logos/soonstudio.png';
import volcengine from '../../../../creator/src/client/assets/provider-logos/volcengine.png';

type ChannelBrand = {
  names: string[];
  domains: string[];
  protocols?: string[];
  matchUrl?: (url: URL) => boolean;
  image: string;
};
const brands: ChannelBrand[] = [
  {
    names: [
      '英伟达自建',
      'NVIDIA',
      '英伟达',
      'MiniMax-H3 自建推理',
      'MiniMax-H3 自建',
    ],
    domains: ['nvidia.com', 'seetacloud.com', 'autodl.pro', 'autodl.com'],
    protocols: [
      'minimax_h3',
      'minimax-h3-selfhost',
      'nvidia_selfhost',
      'nvidia-selfhost',
    ],
    matchUrl: (url) =>
      ['6006', '16006', '6007', '16007'].includes(url.port) &&
      ['127.0.0.1', 'localhost', '[::1]', '::1'].includes(
        url.hostname.toLowerCase(),
      ),
    image: nvidia,
  },
  {
    names: ['模力方舟', 'Moark', 'Gitee AI'],
    domains: ['moark.com', 'ai.gitee.com'],
    image: moark,
  },
  {
    names: ['火山方舟', '火山方舟 Ark', '火山引擎'],
    domains: ['volces.com', 'volcengine.com'],
    image: volcengine,
  },
  {
    names: ['万邦电商', 'OneBound', '万邦电商（OneBound）'],
    domains: ['onebound.cn'],
    image: onebound,
  },
  { names: ['Comfly', 'Comfly 网关'], domains: ['comfly.org'], image: comfly },
  { names: ['fal', 'fal.ai'], domains: ['fal.ai', 'fal.run'], image: fal },
  { names: ['Soon Studio'], domains: ['soonstudio.ai'], image: soonstudio },
  { names: ['Sand AI'], domains: ['sand.ai', 'sandai.cn'], image: sandai },
  {
    names: ['千问创作'],
    domains: [
      'qianwenaiapi.com',
      'qianwenai.com',
      'open-api-create.qianwen.com',
    ],
    image: qwen,
  },
  {
    names: ['阿里云百炼', 'DashScope'],
    domains: [
      'dashscope.aliyuncs.com',
      'dashscope-intl.aliyuncs.com',
      'dashscope-us.aliyuncs.com',
    ],
    image: bailian,
  },
  {
    names: ['秘塔海螺 H3', '秘塔', 'MetaSo'],
    domains: ['metaso.cn'],
    image: metaso,
  },
  { names: ['OpenAI', 'OpenAI 官方'], domains: ['openai.com'], image: openai },
  {
    names: ['DeepSeek'],
    domains: ['deepseek.com'],
    image: '/manage/model-logos/deepseek.svg',
  },
  {
    names: ['MiniMax', '海螺'],
    domains: ['minimax.io', 'minimax.chat', 'minimaxi.com'],
    image: '/manage/model-logos/minimax.svg',
  },
  {
    names: ['OpenRouter'],
    domains: ['openrouter.ai'],
    image: '/manage/model-logos/openrouter.svg',
  },
  {
    names: ['Together', 'Together AI'],
    domains: ['together.xyz', 'together.ai'],
    image: '/manage/model-logos/together.svg',
  },
  {
    names: ['硅基流动', 'SiliconFlow'],
    domains: ['siliconflow.cn', 'siliconflow.com'],
    image: '/manage/model-logos/siliconflow.svg',
  },
  {
    names: ['可灵', 'Kling', '快手可灵'],
    domains: ['klingai.com', 'klingai.cn'],
    image: '/manage/model-logos/kling.svg',
  },
  {
    names: ['Anthropic', 'Claude'],
    domains: ['anthropic.com', 'claude.ai'],
    image: '/manage/model-logos/claude.svg',
  },
  {
    names: ['Google', 'Google Gemini', 'Gemini'],
    domains: ['generativelanguage.googleapis.com', 'aiplatform.googleapis.com'],
    image: '/manage/model-logos/gemini.svg',
  },
  {
    names: ['xAI', 'xAI Grok', 'Grok'],
    domains: ['x.ai'],
    image: '/manage/model-logos/grok.svg',
  },
  {
    names: ['生数 Vidu', 'Vidu'],
    domains: ['vidu.cn', 'vidu.com'],
    image: '/manage/model-logos/vidu.svg',
  },
  {
    names: ['智谱 AI', '智谱清言', 'GLM'],
    domains: ['bigmodel.cn', 'zhipuai.cn'],
    image: '/manage/model-logos/zhipu.svg',
  },
  {
    names: ['月之暗面', '月之暗面 Kimi', 'Kimi', 'Moonshot'],
    domains: ['moonshot.cn', 'moonshot.ai'],
    image: '/manage/model-logos/kimi.svg',
  },
  {
    names: ['Meta', 'Meta AI', 'Llama'],
    domains: ['llama.com', 'meta.ai'],
    image: '/manage/model-logos/meta.svg',
  },
];

const normalize = (value: string) =>
  value.trim().replace(/\s+/g, '').toLowerCase();

export function channelBrandImage(
  name: string,
  baseUrl: string,
  protocolMode = '',
): string | undefined {
  let parsedUrl: URL | undefined;
  let host = '';
  try {
    parsedUrl = new URL(baseUrl);
    host = parsedUrl.hostname.toLowerCase();
  } catch {
    /* 没有地址时使用协议或服务商全名。 */
  }
  const normalizedProtocol = normalize(protocolMode);
  const match =
    brands.find(
      (brand) =>
        brand.domains.some(
          (domain) => host === domain || host.endsWith(`.${domain}`),
        ) || (parsedUrl ? Boolean(brand.matchUrl?.(parsedUrl)) : false),
    ) ??
    (normalizedProtocol
      ? brands.find((brand) =>
          brand.protocols?.some(
            (protocol) => normalize(protocol) === normalizedProtocol,
          ),
        )
      : undefined) ??
    brands.find((brand) =>
      brand.names.some((alias) => normalize(name) === normalize(alias)),
    );
  return match?.image;
}
