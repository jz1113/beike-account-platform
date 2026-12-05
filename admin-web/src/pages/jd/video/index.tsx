import { PageContainer } from '@ant-design/pro-components';
import React from 'react';
import JdVideoProductionStudio from './JdVideoProductionStudio';

const JdVideoPage: React.FC = () => (
  <PageContainer header={{ title: false, breadcrumb: {} }}>
    <JdVideoProductionStudio />
  </PageContainer>
);

export default JdVideoPage;
