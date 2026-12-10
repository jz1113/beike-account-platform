import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { BaotaMonitorChart, formatKBps } from './BaotaMonitorChart';

describe('BaotaMonitorChart', () => {
  it('formatKBps 清洗 NaN 与 Infinity', () => {
    expect(formatKBps(Number.NaN)).toBe('0 KB/s');
    expect(formatKBps(Number.POSITIVE_INFINITY)).toBe('0 KB/s');
    expect(formatKBps(-10)).toBe('0 KB/s');
    expect(formatKBps(2048)).toBe('2.00 MB/s');
  });

  it('采样值包含 NaN / Infinity 时不产生非法 SVG 坐标', () => {
    const dirtyData = [
      {
        time: '10:00:00',
        cpuPct: Number.NaN,
        memPct: Number.POSITIVE_INFINITY,
        loadPct: 0,
        netRxKBps: Number.NaN,
        netTxKBps: Number.NEGATIVE_INFINITY,
      },
      {
        time: '10:00:05',
        cpuPct: 45,
        memPct: 60,
        loadPct: 12,
        netRxKBps: 120,
        netTxKBps: 80,
      },
    ];
    const sysHtml = renderToStaticMarkup(
      <BaotaMonitorChart data={dirtyData} mode="sys" />,
    );
    const netHtml = renderToStaticMarkup(
      <BaotaMonitorChart data={dirtyData} mode="net" />,
    );
    expect(sysHtml).not.toContain('NaN');
    expect(sysHtml).not.toContain('Infinity');
    expect(netHtml).not.toContain('NaN');
    expect(netHtml).not.toContain('Infinity');
  });
});
