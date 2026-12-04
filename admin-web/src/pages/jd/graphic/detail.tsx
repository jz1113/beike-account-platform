import { PageContainer } from '@ant-design/pro-components';
import React from 'react';
import { JdSkuDetailStudio } from './JdSkuDetailStudio';

const JdGraphicDetailPage: React.FC = () => (
  <PageContainer
    header={{ title: false, breadcrumb: {} }}
    childrenContentStyle={{ paddingInline: 20, paddingBlock: 16 }}
  >
    <JdSkuDetailStudio />
  </PageContainer>
);

export default JdGraphicDetailPage;
