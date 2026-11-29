import { PageContainer } from '@ant-design/pro-components';
import React from 'react';
import JdAuditWorkbench from '../components/JdAuditWorkbench';

const JdGraphicAuditPage: React.FC = () => (
  <PageContainer header={{ title: false, breadcrumb: {} }}>
    <JdAuditWorkbench bizType="graphic" />
  </PageContainer>
);

export default JdGraphicAuditPage;
