import { PageContainer } from '@ant-design/pro-components';
import { Card, Empty } from 'antd';
import React from 'react';
import { BizSuppliersView } from '@/pages/biz/components/BizSuppliersView';
import QuarkOrgsAndMembersPage from '@/pages/quark/orgs';
import { useGovernanceBizContext } from '../components/useGovernanceBizContext';

const GovernanceSuppliersMembersPage: React.FC = () => {
  const { availableBizList, currentBiz, bizSwitcher, searchParams } =
    useGovernanceBizContext('suppliers');

  const orgIdParam = Number(searchParams.get('orgId') || 0);
  const initialOrgId =
    Number.isFinite(orgIdParam) && orgIdParam > 0 ? orgIdParam : 0;

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      {availableBizList.length === 0 ? (
        <Card variant="outlined" style={{ borderRadius: 12 }}>
          <Empty description="当前账号暂无可管理的供应商成员" />
        </Card>
      ) : currentBiz === 'quark_account' || currentBiz === 'all' ? (
        <QuarkOrgsAndMembersPage
          embedded
          section="members"
          initialOrgId={initialOrgId}
          headerExtra={bizSwitcher}
        />
      ) : (
        <BizSuppliersView
          key={currentBiz}
          bizLine={currentBiz}
          embedded
          section="members"
          initialOrgId={initialOrgId}
          headerExtra={bizSwitcher}
        />
      )}
    </PageContainer>
  );
};

export default GovernanceSuppliersMembersPage;
