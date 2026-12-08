import { GlobalOutlined } from '@ant-design/icons';
import React from 'react';

export type BrandKey =
  | 'ali'
  | 'quark'
  | 'meituan'
  | 'meituan_novel'
  | 'jd'
  | 'jd_graphic'
  | 'jd_video';

const BRAND_IMAGE_MAP: Partial<Record<BrandKey, { src: string; alt: string }>> =
  {
    ali: { src: '/manage/brands/alibaba.svg', alt: '阿里巴巴' },
    quark: { src: '/manage/brands/quark.png', alt: '夸克' },
    meituan: { src: '/manage/brands/meituan.svg', alt: '美团' },
    jd: { src: '/manage/brands/jd.png', alt: '京东' },
  };

function renderSubBrandSvg(
  brand: 'meituan_novel' | 'jd_graphic' | 'jd_video',
  size: number,
  uid: string,
): React.ReactNode {
  if (brand === 'meituan_novel') {
    const gradId = `beike-sub-meituan-novel-${uid}`;
    return (
      <svg
        width={size}
        height={size}
        viewBox="0 0 24 24"
        fill="none"
        aria-hidden="true"
      >
        <title>模块图标</title>
        <defs>
          <linearGradient
            id={gradId}
            x1="0"
            y1="0"
            x2="24"
            y2="24"
            gradientUnits="userSpaceOnUse"
          >
            <stop offset="0%" stopColor="#A855F7" />
            <stop offset="100%" stopColor="#6D28D9" />
          </linearGradient>
        </defs>
        <rect width="24" height="24" rx="5.6" fill={`url(#${gradId})`} />
        <path
          d="M5.5 7.2C5.5 6.4 6.15 5.8 6.95 5.8H10.5C11.33 5.8 12 6.47 12 7.3V17.4C11.35 16.92 10.55 16.65 9.7 16.65H6.5C5.95 16.65 5.5 16.2 5.5 15.65V7.2Z"
          fill="#FFFFFF"
          fillOpacity="0.95"
        />
        <path
          d="M18.5 7.2C18.5 6.4 17.85 5.8 17.05 5.8H13.5C12.67 5.8 12 6.47 12 7.3V17.4C12.65 16.92 13.45 16.65 14.3 16.65H17.5C18.05 16.65 18.5 16.2 18.5 15.65V7.2Z"
          fill="#FFFFFF"
          fillOpacity="0.78"
        />
      </svg>
    );
  }
  if (brand === 'jd_graphic') {
    const gradId = `beike-sub-jd-graphic-${uid}`;
    return (
      <svg
        width={size}
        height={size}
        viewBox="0 0 24 24"
        fill="none"
        aria-hidden="true"
      >
        <title>模块图标</title>
        <defs>
          <linearGradient
            id={gradId}
            x1="0"
            y1="0"
            x2="24"
            y2="24"
            gradientUnits="userSpaceOnUse"
          >
            <stop offset="0%" stopColor="#F43F5E" />
            <stop offset="100%" stopColor="#E11D48" />
          </linearGradient>
        </defs>
        <rect width="24" height="24" rx="5.6" fill={`url(#${gradId})`} />
        <rect
          x="5.2"
          y="6"
          width="13.6"
          height="12"
          rx="2.6"
          fill="#FFFFFF"
          fillOpacity="0.22"
          stroke="#FFFFFF"
          strokeWidth="1.6"
        />
        <circle cx="9.2" cy="10" r="1.4" fill="#FFFFFF" />
        <path
          d="M6.8 16L10.4 12.4L13.1 14.9L15.1 12.9L17.4 16H6.8Z"
          fill="#FFFFFF"
        />
      </svg>
    );
  }
  const gradId = `beike-sub-jd-video-${uid}`;
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      aria-hidden="true"
    >
      <title>模块图标</title>
      <defs>
        <linearGradient
          id={gradId}
          x1="0"
          y1="0"
          x2="24"
          y2="24"
          gradientUnits="userSpaceOnUse"
        >
          <stop offset="0%" stopColor="#FB923C" />
          <stop offset="100%" stopColor="#EA580C" />
        </linearGradient>
      </defs>
      <rect width="24" height="24" rx="5.6" fill={`url(#${gradId})`} />
      <rect
        x="5"
        y="6.2"
        width="14"
        height="11.6"
        rx="2.8"
        fill="#FFFFFF"
        fillOpacity="0.2"
        stroke="#FFFFFF"
        strokeWidth="1.6"
      />
      <path d="M10.2 9.4L15.2 12L10.2 14.6V9.4Z" fill="#FFFFFF" />
    </svg>
  );
}

const SUB_BRAND_ALT_MAP: Record<
  'meituan_novel' | 'jd_graphic' | 'jd_video',
  string
> = {
  meituan_novel: '美团小说',
  jd_graphic: '京东图文',
  jd_video: '京东视频',
};

export const BrandLogo: React.FC<{
  brand: BrandKey;
  size?: number;
  style?: React.CSSProperties;
}> = ({ brand, size = 18, style }) => {
  const rawId = React.useId();
  const safeId = rawId.replace(/[^a-zA-Z0-9_-]/g, '');
  const imgMeta = BRAND_IMAGE_MAP[brand];
  if (imgMeta) {
    const innerSize = Math.max(12, size - 4);
    return (
      <span
        style={{
          display: 'inline-flex',
          alignItems: 'center',
          justifyContent: 'center',
          width: size,
          height: size,
          borderRadius: Math.max(5, Math.round(size * 0.3)),
          background: 'rgba(255, 255, 255, 0.96)',
          border: '1px solid rgba(148, 163, 184, 0.32)',
          boxShadow: '0 1px 2px rgba(15, 23, 42, 0.06)',
          overflow: 'hidden',
          flexShrink: 0,
          ...style,
        }}
      >
        <img
          src={imgMeta.src}
          alt={imgMeta.alt}
          width={innerSize}
          height={innerSize}
          style={{
            width: innerSize,
            height: innerSize,
            borderRadius: Math.max(3, Math.round(innerSize * 0.24)),
            objectFit: 'contain',
            display: 'block',
          }}
        />
      </span>
    );
  }

  const subKey = brand as 'meituan_novel' | 'jd_graphic' | 'jd_video';
  return (
    <span
      role="img"
      aria-label={SUB_BRAND_ALT_MAP[subKey]}
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        justifyContent: 'center',
        width: size,
        height: size,
        flexShrink: 0,
        lineHeight: 1,
        ...style,
      }}
    >
      {renderSubBrandSvg(subKey, size, safeId)}
    </span>
  );
};

const PLATFORM_SRC_MAP: Record<string, { src: string; alt: string }> = {
  douyin: { src: '/manage/platforms/douyin.svg', alt: '抖音' },
  抖音: { src: '/manage/platforms/douyin.svg', alt: '抖音' },
  xhs: { src: '/manage/platforms/xiaohongshu.svg', alt: '小红书' },
  xiaohongshu: { src: '/manage/platforms/xiaohongshu.svg', alt: '小红书' },
  小红书: { src: '/manage/platforms/xiaohongshu.svg', alt: '小红书' },
  小红薯: { src: '/manage/platforms/xiaohongshu.svg', alt: '小红书' },
  bilibili: { src: '/manage/platforms/bilibili.svg?v=pink', alt: '哔哩哔哩' },
  b站: { src: '/manage/platforms/bilibili.svg?v=pink', alt: '哔哩哔哩' },
  哔哩哔哩: { src: '/manage/platforms/bilibili.svg?v=pink', alt: '哔哩哔哩' },
};

export const PlatformLogo: React.FC<{
  platform?: string;
  size?: number;
  style?: React.CSSProperties;
}> = ({ platform = '', size = 20, style }) => {
  const hit = PLATFORM_SRC_MAP[platform.trim().toLowerCase()];
  if (hit) {
    return (
      <img
        src={hit.src}
        alt={hit.alt}
        width={size}
        height={size}
        style={{
          width: size,
          height: size,
          minWidth: size,
          minHeight: size,
          borderRadius: Math.max(4, Math.round(size * 0.233)),
          objectFit: 'cover',
          boxShadow: '0 1px 2px rgba(15, 23, 42, 0.08)',
          display: 'inline-block',
          verticalAlign: 'middle',
          flexShrink: 0,
          ...style,
        }}
      />
    );
  }
  return (
    <span
      role="img"
      aria-label={platform || '平台'}
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        justifyContent: 'center',
        width: size,
        height: size,
        minWidth: size,
        minHeight: size,
        borderRadius: Math.max(4, Math.round(size * 0.24)),
        backgroundColor: 'var(--ant-color-fill-secondary)',
        color: 'var(--ant-color-text-secondary)',
        fontSize: Math.round(size * 0.58),
        flexShrink: 0,
        ...style,
      }}
    >
      <GlobalOutlined />
    </span>
  );
};
