import bailian from '../../../../creator/src/client/assets/provider-logos/bailian.png';
import comfly from '../../../../creator/src/client/assets/provider-logos/comfly.png';
import fal from '../../../../creator/src/client/assets/provider-logos/fal.png';
import metaso from '../../../../creator/src/client/assets/provider-logos/metaso.png';
import moark from '../../../../creator/src/client/assets/provider-logos/moark.png';
import onebound from '../../../../creator/src/client/assets/provider-logos/onebound.png';
import openai from '../../../../creator/src/client/assets/provider-logos/openai.svg';
import qwen from '../../../../creator/src/client/assets/provider-logos/qwen.svg';
import sandai from '../../../../creator/src/client/assets/provider-logos/sandai.svg';
import soonstudio from '../../../../creator/src/client/assets/provider-logos/soonstudio.png';
import volcengine from '../../../../creator/src/client/assets/provider-logos/volcengine.png';

type ChannelBrand = { names: string[]; domains: string[]; image: string };
const brands: ChannelBrand[] = [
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
    domains: ['qianwenaiapi.com', 'qianwenai.com'],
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
    names: ['可灵', 'Kling'],
    domains: ['klingai.com', 'klingai.cn'],
    image: '/manage/model-logos/kling.svg',
  },
];

const normalize = (value: string) =>
  value.trim().replace(/\s+/g, '').toLowerCase();

export function channelBrandImage(
  name: string,
  baseUrl: string,
): string | undefined {
  let host = '';
  try {
    host = new URL(baseUrl).hostname.toLowerCase();
  } catch {
    /* 没有地址时使用服务商全名。 */
  }
  const match =
    brands.find((brand) =>
      brand.domains.some(
        (domain) => host === domain || host.endsWith(`.${domain}`),
      ),
    ) ??
    brands.find((brand) =>
      brand.names.some((alias) => normalize(name) === normalize(alias)),
    );
  return match?.image;
}
