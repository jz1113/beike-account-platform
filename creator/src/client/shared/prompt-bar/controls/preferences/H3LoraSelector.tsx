import { useEffect, useState } from 'react';
import { fetchH3Loras, resolveH3LoraCardMeta, type H3LoraOption } from './h3LoraCatalog';
import { findLoraSpec } from './h3LoraSpecs';

const BUILTIN_LORA_HINTS: Record<string, string> = {};

const SCALE_PRESETS = [0.5, 0.6, 0.8, 0.9, 1.0];

interface H3LoraSelectorProps {
  lora?: string;
  loraScale?: number;
  baseUrl?: string;
  compact?: boolean;
  disabled?: boolean;
  onLoraChange: (lora: string | undefined) => void;
  onLoraScaleChange: (scale: number) => void;
}

export function H3LoraSelector({
  lora,
  loraScale = 1.0,
  baseUrl,
  compact = false,
  disabled = false,
  onLoraChange,
  onLoraScaleChange,
}: H3LoraSelectorProps) {
  const [supported, setSupported] = useState<boolean>(true);
  const [options, setOptions] = useState<H3LoraOption[]>([]);
  const [warning, setWarning] = useState<string>('');
  const [loading, setLoading] = useState<boolean>(false);

  useEffect(() => {
    let active = true;
    setLoading(true);
    fetchH3Loras(baseUrl)
      .then((data) => {
        if (!active) return;
        setSupported(data.supported);
        setOptions(data.loras);
        setWarning(data.warning);
      })
      .catch(() => {
        if (active) setWarning('');
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => { active = false; };
  }, [baseUrl]);

  if (!supported && !lora) return null;

  const selected = lora?.trim() || '';
  const currentHint = selected ? BUILTIN_LORA_HINTS[selected] : undefined;

  return (
    <div className={compact ? 'space-y-2' : 'space-y-2.5'}>
      <div className="flex items-center justify-between gap-2">
        <span className="text-xs font-medium text-slate-500 dark:text-slate-400">
          LoRA 模型{loading ? '（读取中）' : ''}
        </span>
        {selected && (
          <button
            type="button"
            disabled={disabled}
            onClick={() => onLoraChange(undefined)}
            className="text-[11px] text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 cursor-pointer"
          >
            切回底模
          </button>
        )}
      </div>

      <select
        aria-label="选择 LoRA 模型"
        disabled={disabled}
        value={selected}
        onChange={(e) => {
          const nextAlias = e.target.value ? e.target.value : undefined;
          onLoraChange(nextAlias);
          const spec = nextAlias ? findLoraSpec(nextAlias) : undefined;
          if (spec) onLoraScaleChange(spec.recommendedScale);
        }}
        className="w-full rounded-xl border border-slate-200/90 bg-slate-50 px-2.5 py-1.5 text-xs text-slate-800 outline-none focus:border-slate-400 dark:border-white/10 dark:bg-white/5 dark:text-slate-100"
      >
        <option value="">不使用 LoRA（原版 MiniMax-H3-Image）</option>
        {options.map(item => (
          <option key={item.alias} value={item.alias}>
            {resolveH3LoraCardMeta(item).title}（{item.sizeMb.toFixed(0)} MB）
          </option>
        ))}
        {selected && !options.some(o => o.alias === selected) && (
          <option value={selected}>{selected}（自定义）</option>
        )}
      </select>

      <input
        type="text"
        disabled={disabled}
        value={selected}
        onChange={(e) => onLoraChange(e.target.value.trim() ? e.target.value : undefined)}
        placeholder="或输入自训 LoRA 短别名 / 触发词目录名（留空卸载）"
        className="w-full rounded-xl border border-slate-200/80 bg-white/80 px-2.5 py-1 text-[11px] text-slate-700 outline-none focus:border-slate-400 dark:border-white/10 dark:bg-black/20 dark:text-slate-200"
      />

      {currentHint && (
        <p className="px-1 text-[11px] leading-relaxed text-slate-500 dark:text-slate-400">
          {currentHint}
        </p>
      )}
      {warning && (
        <p className="px-1 text-[11px] leading-relaxed text-amber-600 dark:text-amber-400">
          隧道/服务暂不可达：{warning}
        </p>
      )}

      {selected && (
        <div className="space-y-1">
          <div className="flex items-center justify-between text-[11px] text-slate-500 dark:text-slate-400">
            <span>LoRA 强度（lora_scale）</span>
            <span className="font-mono font-semibold text-slate-700 dark:text-slate-200">
              {loraScale.toFixed(2)}
            </span>
          </div>
          <div className="flex items-center gap-1.5">
            {SCALE_PRESETS.map(preset => (
              <button
                key={preset}
                type="button"
                disabled={disabled}
                onClick={() => onLoraScaleChange(preset)}
                className={`flex-1 rounded-lg py-1 text-[11px] font-medium transition-colors cursor-pointer ${
                  Math.abs(loraScale - preset) < 0.01
                    ? 'bg-slate-900 text-white dark:bg-white/20 dark:text-white'
                    : 'bg-slate-100 text-slate-600 hover:bg-slate-200 dark:bg-white/5 dark:text-slate-300'
                }`}
              >
                {preset.toFixed(1)}
              </button>
            ))}
            <input
              type="range"
              min={0.1}
              max={1.5}
              step={0.05}
              disabled={disabled}
              value={loraScale}
              onChange={(e) => onLoraScaleChange(Number(e.target.value))}
              className="w-20 accent-slate-800 dark:accent-white"
            />
          </div>
        </div>
      )}
    </div>
  );
}
