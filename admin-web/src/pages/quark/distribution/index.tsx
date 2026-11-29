import { PageContainer } from '@ant-design/pro-components';
import React from 'react';
import QuarkDatabaseHubPage from '@/pages/quark/database';

/**
 * 夸克引入 · 客户评级校准（归位至阿里业务 -> 夸克引入业务菜单下）
 */
const QuarkDistributionPage: React.FC = () => {
  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      <QuarkDatabaseHubPage embedded section="distribution" />
    </PageContainer>
  );
};

export default QuarkDistributionPage;
