import { PageContainer } from '@ant-design/pro-components';
import React from 'react';
import JdWorkspace from '../components/JdWorkspace';

const JdGraphicPage: React.FC = () => (
  <PageContainer header={{ title: false, breadcrumb: {} }}>
    <JdWorkspace bizType="graphic" />
  </PageContainer>
);

export default JdGraphicPage;
