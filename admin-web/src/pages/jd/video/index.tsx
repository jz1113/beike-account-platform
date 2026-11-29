import { PageContainer } from '@ant-design/pro-components';
import React from 'react';
import JdWorkspace from '../components/JdWorkspace';

const JdVideoPage: React.FC = () => (
  <PageContainer header={{ title: false, breadcrumb: {} }}>
    <JdWorkspace bizType="video" />
  </PageContainer>
);

export default JdVideoPage;
