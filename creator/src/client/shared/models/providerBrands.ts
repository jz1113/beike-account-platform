import comflyLogo from '@client/assets/provider-logos/comfly.png';
import falLogo from '@client/assets/provider-logos/fal.png';
import metasoLogo from '@client/assets/provider-logos/metaso.png';
import moarkLogo from '@client/assets/provider-logos/moark.png';
import nvidiaLogo from '@client/assets/provider-logos/nvidia.svg';
import openAILogo from '@client/assets/provider-logos/openai.svg';
import qwenLogo from '@client/assets/provider-logos/qwen.svg';
import sandAILogo from '@client/assets/provider-logos/sandai.svg';
import soonStudioLogo from '@client/assets/provider-logos/soonstudio.png';
import { QIANWEN_CREATION_NAME } from '@shared/domain/models/workflowModelStorage';

export const providerLogos: ReadonlyArray<{
  id: string;
  iconType: string;
  alt: string;
  src: string;
  hint: RegExp;
  padded?: boolean;
  aliases?: readonly string[];
}> = [
  { id: 'fal_official', iconType: 'fal', alt: 'Fal', src: falLogo, hint: /\bfal\b|fal\.run|fal\.ai/ },
  { id: 'comfly_gateway', iconType: 'comfly', alt: 'Comfly', aliases: ['Comfly 网关'], src: comflyLogo, hint: /\bcomfly\b/, padded: true },
  { id: 'soonstudio', iconType: 'soonstudio', alt: 'SoonStudio', src: soonStudioLogo, hint: /soon\s*studio/ },
  { id: 'openai_official', iconType: 'openai', alt: 'OpenAI', aliases: ['OpenAI 官方'], src: openAILogo, hint: /\bopenai\b/ },
  { id: 'qianwen_platform', iconType: 'qwen', alt: 'Qwen', aliases: [QIANWEN_CREATION_NAME], src: qwenLogo, hint: /qianwenai\.com/ },
  { id: 'moark', iconType: 'moark', alt: 'Moark', aliases: ['模力方舟'], src: moarkLogo, hint: /\bmoark\b|模力方舟/ },
  { id: 'nvidia', iconType: 'nvidia', alt: 'NVIDIA', aliases: ['MiniMax-H3 自建推理', '英伟达'], src: nvidiaLogo, hint: /\bnvidia\b|seetacloud\.com|autodl\.(?:pro|com)|minimax-h3\s*自建/i },
  { id: 'mita', iconType: 'mita', alt: 'MetaSo', aliases: ['秘塔海螺 H3'], src: metasoLogo, hint: /\bmetaso\b|秘塔/ },
  { id: 'sandai', iconType: 'sandai', alt: 'Sand AI', src: sandAILogo, hint: /\bsand\s*ai\b|\bsand\.ai\b/, padded: true },
];

const labelKey = (name: string) => name.trim().replace(/\s+/g, '').toLowerCase();
const brandsByLabel = new Map(providerLogos.flatMap(brand =>
  [brand.alt, ...(brand.aliases || [])].map(label => [labelKey(label), { label, logo: brand.src }] as const),
));

/** 只规范已知服务商的品牌拼写，用户自定义渠道名仍用于展示及区分线路。 */
export function pickerProviderBrands(names: readonly (string | undefined)[]) {
  const uniqueNames = [...new Set(names.filter((name): name is string => Boolean(name)))];
  const brands = uniqueNames.map(name => ({ name, ...brandsByLabel.get(labelKey(name)) }));
  const seen = new Set<string>();
  const duplicates = new Set<string>();
  for (const { label } of brands) {
    if (!label) continue;
    if (seen.has(label)) duplicates.add(label);
    seen.add(label);
  }
  return new Map(brands.map(({ name, label, logo }) => [name, {
    label: label && !duplicates.has(label) ? label : name, logo,
  }]));
}
