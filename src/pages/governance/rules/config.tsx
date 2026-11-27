import { PageContainer } from '@ant-design/pro-components';
import { Card, Empty } from 'antd';
import React from 'react';
import { BizRulesView } from '@/pages/biz/components/BizRulesView';
import QuarkDatabaseHubPage from '@/pages/quark/database';
import { useGovernanceBizContext } from '../components/useGovernanceBizContext';

/**
 * 业务规则 -> 规则与模板（夸克样板：单页同屏承载准入阈值规则 + 导入模板管理；超管可切美团/京东）
 */
const GovernanceRulesConfigPage: React.FC = () => {
  const { availableBizList, currentBiz, bizSwitcher } =
    useGovernanceBizContext('rules');

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      {availableBizList.length === 0 ? (
        <Card variant="outlined" style={{ borderRadius: 12 }}>
          <Empty description="当前账号暂无可配置的业务规则项目" />
        </Card>
      ) : currentBiz === 'quark_account' || currentBiz === 'all' ? (
        <QuarkDatabaseHubPage
          embedded
          section="config"
          headerExtra={bizSwitcher}
        />
      ) : (
        <BizRulesView
          key={currentBiz}
          bizLine={currentBiz}
          embedded
          headerExtra={bizSwitcher}
        />
      )}
    </PageContainer>
  );
};

export default GovernanceRulesConfigPage;
