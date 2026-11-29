import type { CSSProperties } from 'react';

export function PhotographyPreview({ tile, image, colors, guide }: {
  tile?: number;
  image?: string;
  colors?: readonly string[];
  guide?: string;
}) {
  const sceneStyle = tile === undefined ? undefined : {
    backgroundPosition: `${tile % 4 * 100 / 3}% ${Math.floor(tile / 4) * 50}%`,
  };
  return (
    <span className="canvas-photography-preview" aria-hidden="true"
      style={colors?.length ? { '--palette-gradient': `linear-gradient(125deg, ${[colors[0], ...colors].join(', ')})` } as CSSProperties : undefined}
      data-palette-preview={Boolean(colors) || undefined} data-has-scene={tile !== undefined || Boolean(image) || undefined}>
      {tile !== undefined ? <span className="canvas-photography-scene" data-photography-tile={tile} style={sceneStyle} />
        : image && <img className="canvas-photography-image" src={image} alt="" decoding="async" />}
      {guide && (
        <svg viewBox="0 0 160 90" preserveAspectRatio="none" className="canvas-photography-guide">
          <path d={guide} vectorEffect="non-scaling-stroke" />
        </svg>
      )}
      {colors && <PhotographySwatches colors={colors} />}
    </span>
  );
}

export function PhotographySwatches({ colors }: { colors: readonly string[] }) {
  return <span className="canvas-photography-swatches" aria-hidden="true">
    {colors.map(color => <span key={color} style={{ backgroundColor: color }} />)}
  </span>;
}
