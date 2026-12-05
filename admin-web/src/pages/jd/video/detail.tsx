import { PageContainer } from '@ant-design/pro-components';
import React from 'react';
import { JdVideoSkuDetailStudio } from './JdVideoSkuDetailStudio';

const JdVideoDetailPage: React.FC = () => (
  <PageContainer
    header={{ title: false, breadcrumb: {} }}
    childrenContentStyle={{ paddingInline: 20, paddingBlock: 16 }}
  >
    <JdVideoSkuDetailStudio />
  </PageContainer>
);

export default JdVideoDetailPage;
