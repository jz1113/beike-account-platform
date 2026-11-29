import { Button, Result, Spin } from 'antd';
import React, { useEffect } from 'react';
import { redirectToUnifiedLogin } from '@/requestErrorConfig';

/**
 * 统一登录收口跳转页：
 * 旧版独立 /user/login 入口已合并至根门户 /，访问时自动唤起统一登录框。
 */
const UnifiedLoginRedirect: React.FC = () => {
  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    const redirect = params.get('redirect') || '/manage/dashboard/workplace';
    redirectToUnifiedLogin(redirect);
  }, []);

  return (
    // 跳转壳：背景透明，直接透出 html 底色（浅色 #f8fafc / html.dark #121214），避免深色模式闪白
    <div
      style={{
        minHeight: '100vh',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        background: 'transparent',
      }}
    >
      <Result
        icon={<Spin size="large" />}
        title="正在前往贝壳AGI统一登录入口"
        subTitle="全平台已合并为同源单入口登录，请稍候..."
        extra={
          <Button
            type="primary"
            onClick={() =>
              redirectToUnifiedLogin('/manage/dashboard/workplace')
            }
          >
            立即前往登录
          </Button>
        }
      />
    </div>
  );
};

export default UnifiedLoginRedirect;
