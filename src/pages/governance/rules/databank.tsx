import { PageContainer } from '@ant-design/pro-components';
import { Card, Empty } from 'antd';
import React from 'react';
import QuarkDatabaseHubPage from '@/pages/quark/database';
import { useGovernanceBizContext } from '../components/useGovernanceBizContext';

/**
 * 业务规则 -> 数据底库（合并历史查重底库 + 弹窗式只读批量查重 + 夸克官方授权库）
 */
const GovernanceRulesDatabankPage: React.FC = () => {
  const { availableBizList, searchParams } = useGovernanceBizContext('rules');
  const rawTab = searchParams.get('tab');
  const initialTab = rawTab === 'library' ? 'library' : 'history';
  const initialDedupOpen = searchParams.get('dedup') === '1';

  const hasQuark = availableBizList.some((b) => b.key === 'quark_account');

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      {!hasQuark ? (
        <Card variant="outlined" style={{ borderRadius: 12 }}>
          <Empty description="当前账号暂无数据底库查看权限" />
        </Card>
      ) : (
        <QuarkDatabaseHubPage
          embedded
          section="databank"
          initialTab={initialTab}
          initialDedupOpen={initialDedupOpen}
        />
      )}
    </PageContainer>
  );
};

export default GovernanceRulesDatabankPage;
