export interface LoraSpec {
  title: string;
  shortTitle?: string;
  badge: string;
  description: string;
  examplePrompt: string;
  usageGuide: string;
  coverUrl: string;
  gradientClass: string;
  recommendedScale: number;
  isPreset?: boolean;
  sampleRefImages?: readonly string[];
}

export const BUILTIN_LORA_SPECS: Record<string, LoraSpec> = {};

export const MOSS_LORA_SPECS: Record<string, LoraSpec> = {};

export function findLoraSpec(alias: string): LoraSpec | undefined {
  return BUILTIN_LORA_SPECS[alias] ?? MOSS_LORA_SPECS[alias];
}
