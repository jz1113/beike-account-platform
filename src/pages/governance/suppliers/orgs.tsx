import { PageContainer } from '@ant-design/pro-components';
import { Card, Empty, Flex, Typography } from 'antd';
import React from 'react';
import AdminSuppliersPage from '@/pages/admin/suppliers';
import { BizSuppliersView } from '@/pages/biz/components/BizSuppliersView';
import QuarkOrgsAndMembersPage from '@/pages/quark/orgs';
import {
  type GovernanceProjectKey,
  useGovernanceBizContext,
} from '../components/useGovernanceBizContext';

const { Text } = Typography;

const GovernanceSuppliersOrgsPage: React.FC = () => {
  const { availableBizList, currentBiz, setCurrentBiz, bizSwitcher } =
    useGovernanceBizContext('suppliers', { allowAllOverview: true });

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      {availableBizList.length === 0 ? (
        <Card variant="outlined" style={{ borderRadius: 12 }}>
          <Empty description="当前账号暂无可管理的供应商板块" />
        </Card>
      ) : currentBiz === 'all' ? (
        <Flex vertical gap={14}>
          <Card
            size="small"
            variant="outlined"
            style={{ borderRadius: 12 }}
            styles={{ body: { padding: '10px 16px' } }}
          >
            <Flex justify="space-between" align="center" wrap gap={10}>
              <Text strong style={{ fontSize: 15 }}>
                全平台合作供应商统计总览
              </Text>
              {bizSwitcher}
            </Flex>
          </Card>
          <AdminSuppliersPage
            embedded
            onSelectBizManage={(bizLine) =>
              setCurrentBiz(bizLine as GovernanceProjectKey)
            }
          />
        </Flex>
      ) : currentBiz === 'quark_account' ? (
        <QuarkOrgsAndMembersPage
          embedded
          section="orgs"
          headerExtra={bizSwitcher}
        />
      ) : (
        <BizSuppliersView
          key={currentBiz}
          bizLine={currentBiz}
          embedded
          section="orgs"
          headerExtra={bizSwitcher}
        />
      )}
    </PageContainer>
  );
};

export default GovernanceSuppliersOrgsPage;
