import { PageContainer } from '@ant-design/pro-components';
import React from 'react';
import { JdSkuPoolWorkspace } from './JdSkuPoolWorkspace';

const JdGraphicPage: React.FC = () => (
  <PageContainer header={{ title: false, breadcrumb: {} }}>
    <JdSkuPoolWorkspace />
  </PageContainer>
);

export default JdGraphicPage;
