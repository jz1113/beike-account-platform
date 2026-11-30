import { PageContainer } from '@ant-design/pro-components';
import React from 'react';
import { JdSkuDetailStudio } from './JdSkuDetailStudio';

const JdGraphicDetailPage: React.FC = () => (
  <PageContainer header={{ title: false, breadcrumb: {} }}>
    <JdSkuDetailStudio />
  </PageContainer>
);

export default JdGraphicDetailPage;
