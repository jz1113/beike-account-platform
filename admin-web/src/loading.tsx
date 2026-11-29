import { Skeleton } from 'antd';
import React, { useEffect, useState } from 'react';

/**
 * 内部路由切换无感延迟占位：200ms 内快速命中 chunk 时保持透明不闪灰条，
 * 仅在弱网或首次冷加载超过 200ms 时柔和展示精简骨架。
 */
const Loading: React.FC = () => {
  const [visible, setVisible] = useState(false);

  useEffect(() => {
    const timer = window.setTimeout(() => setVisible(true), 200);
    return () => window.clearTimeout(timer);
  }, []);

  if (!visible) {
    return <div style={{ minHeight: '60vh' }} aria-hidden="true" />;
  }

  return (
    <Skeleton
      active
      paragraph={{ rows: 4 }}
      style={{ padding: '24px 40px', minHeight: '60vh' }}
    />
  );
};

export default Loading;
