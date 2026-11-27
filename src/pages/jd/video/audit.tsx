import { PageContainer } from '@ant-design/pro-components';
import React from 'react';
import JdAuditWorkbench from '../components/JdAuditWorkbench';

const JdVideoAuditPage: React.FC = () => (
  <PageContainer header={{ title: false, breadcrumb: {} }}>
    <JdAuditWorkbench bizType="video" />
  </PageContainer>
);

export default JdVideoAuditPage;
