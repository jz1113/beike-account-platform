import { PageContainer } from '@ant-design/pro-components';
import React from 'react';
import { JdGraphicAuditStudio } from './JdGraphicAuditStudio';

const JdGraphicAuditPage: React.FC = () => (
  <PageContainer
    header={{ title: false, breadcrumb: {} }}
    childrenContentStyle={{ paddingInline: 20, paddingBlock: 16 }}
  >
    <JdGraphicAuditStudio />
  </PageContainer>
);

export default JdGraphicAuditPage;
