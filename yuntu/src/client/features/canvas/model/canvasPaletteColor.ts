export interface PaletteHsv {
  hue: number;
  saturation: number;
  value: number;
}

export function hexToPaletteHsv(hex: string): PaletteHsv {
  const rgb = Number.parseInt(hex.slice(1), 16);
  const r = ((rgb >> 16) & 255) / 255;
  const g = ((rgb >> 8) & 255) / 255;
  const b = (rgb & 255) / 255;
  const value = Math.max(r, g, b);
  const delta = value - Math.min(r, g, b);
  const sector = !delta ? 0 : value === r ? (g - b) / delta : value === g ? 2 + (b - r) / delta : 4 + (r - g) / delta;
  return { hue: (sector * 60 + 360) % 360, saturation: value ? delta / value : 0, value };
}

export function paletteHsvToHex({ hue, saturation, value }: PaletteHsv) {
  const h = hue / 60;
  const chroma = value * saturation;
  const x = chroma * (1 - Math.abs(h % 2 - 1));
  const offset = value - chroma;
  const channels = [[chroma, x, 0], [x, chroma, 0], [0, chroma, x], [0, x, chroma], [x, 0, chroma], [chroma, 0, x]];
  return '#' + channels[Math.floor(h) % 6].map(channel =>
    Math.round((channel + offset) * 255).toString(16).padStart(2, '0').toUpperCase()
  ).join('');
}

export function paletteHsvFromWheel(value: number, x: number, y: number): PaletteHsv {
  return {
    value,
    hue: (Math.atan2(y, x) * 180 / Math.PI + 360) % 360,
    saturation: Math.min(1, Math.hypot(x, y)),
  };
}
