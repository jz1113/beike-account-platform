import { ProCard } from '@ant-design/pro-components';
import { useQuery } from '@tanstack/react-query';
import { history } from '@umijs/max';
import {
  Button,
  Card,
  Col,
  Empty,
  Flex,
  Progress,
  Row,
  Space,
  Statistic,
  Table,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React from 'react';
import { type BrandKey, BrandLogo } from '@/components/BrandLogo';
import { adminApi } from '@/services/manage/admin';
import type { AdminBizSupplierSummary } from '@/services/manage/types';
import useStyles from './style.style';

const { Text } = Typography;

export default function WorkplaceBusinessSummary({
  userId,
}: {
  userId?: string;
}) {
  const { styles } = useStyles();
  const { data: dashStats, isLoading: bizOverviewLoading } = useQuery({
    queryKey: ['novel-dashboard-stats', 'summary', userId],
    queryFn: ({ signal }) => adminApi.getWorkplaceBusinessStats(signal),
  });

  const { data: supplierOverview, isLoading: supplierOverviewLoading } =
    useQuery({
      queryKey: ['admin-suppliers-overview', 'summary', userId],
      queryFn: ({ signal }) => adminApi.getWorkplaceSupplierSummary(signal),
    });

  const { data: recentLogsPage, isLoading: recentLogsLoading } = useQuery({
    queryKey: ['admin-workplace-recent-logs', userId],
    queryFn: ({ signal }) =>
      adminApi.listAdminOperationLogs({ page: 1, pageSize: 7 }, signal),
  });

  return (
    <>
      <Row gutter={[16, 16]} align="stretch">
        {[
          {
            title: '阿里业务 · 夸克引入',
            brand: 'quark' as BrandKey,
            color: 'var(--ant-blue-7)',
            path: '/quark/accounts',
            mainLabel: '提报总数 / 授权成功',
            mainVal: `${(dashStats?.quarkAccountTotal ?? 0).toLocaleString()} / ${(dashStats?.quarkAuthSuccess ?? 0).toLocaleString()}`,
            pending: dashStats?.quarkAccountPending ?? 0,
            rateLabel: '交付转化率',
            rate:
              (dashStats?.quarkAccountTotal ?? 0) > 0
                ? Math.round(
                    ((dashStats?.quarkAccountExported ?? 0) /
                      (dashStats?.quarkAccountTotal ?? 1)) *
                      100,
                  )
                : 0,
          },
          {
            title: '美团业务 · 美团小说',
            brand: 'meituan' as BrandKey,
            color: 'var(--ant-purple-7)',
            path: '/novel/books',
            mainLabel: '已上架 / 总书目',
            mainVal: `${dashStats?.publishedBooks ?? 0} / ${dashStats?.totalBooks ?? 0} 本`,
            pending: dashStats?.meituanPendingAudit ?? 0,
            rateLabel: '书目上架率',
            rate:
              (dashStats?.totalBooks ?? 0) > 0
                ? Math.round(
                    ((dashStats?.publishedBooks ?? 0) /
                      (dashStats?.totalBooks ?? 1)) *
                      100,
                  )
                : 0,
          },
          {
            title: '京东业务 · 京东图文',
            brand: 'jd' as BrandKey,
            color: 'var(--ant-red-7)',
            path: '/jd/graphic',
            mainLabel: '已外投 / 图文总稿件',
            mainVal: `${dashStats?.jdGraphicOnline ?? 0} / ${dashStats?.jdGraphicTotal ?? 0} 篇`,
            subHint: `商品导入 ${(dashStats?.jdGraphicSkuImported ?? 0).toLocaleString()} · 采成 ${(dashStats?.jdGraphicSkuSucceeded ?? 0).toLocaleString()} · 待采 ${(dashStats?.jdGraphicSkuPending ?? 0).toLocaleString()} · 超10次放弃 ${(dashStats?.jdGraphicSkuFailed ?? 0).toLocaleString()}`,
            pending: dashStats?.jdGraphicPendingAudit ?? 0,
            rateLabel: '图文外投率',
            rate:
              (dashStats?.jdGraphicTotal ?? 0) > 0
                ? Math.round(
                    ((dashStats?.jdGraphicOnline ?? 0) /
                      (dashStats?.jdGraphicTotal ?? 1)) *
                      100,
                  )
                : 0,
          },
          {
            title: '京东业务 · 京东视频',
            brand: 'jd' as BrandKey,
            color: 'var(--ant-volcano-8)',
            path: '/jd/video',
            mainLabel: '已外投 / 短视频成片',
            mainVal: `${dashStats?.jdVideoOnline ?? 0} / ${dashStats?.jdVideoTotal ?? 0} 条`,
            pending: dashStats?.jdVideoPendingAudit ?? 0,
            rateLabel: '视频外投率',
            rate:
              (dashStats?.jdVideoTotal ?? 0) > 0
                ? Math.round(
                    ((dashStats?.jdVideoOnline ?? 0) /
                      (dashStats?.jdVideoTotal ?? 1)) *
                      100,
                  )
                : 0,
          },
        ].map((item) => (
          <Col
            xs={24}
            sm={12}
            xl={6}
            key={item.title}
            className={styles.stretchCol}
          >
            <ProCard
              variant="outlined"
              hoverable
              loading={bizOverviewLoading}
              onClick={() => history.push(item.path)}
              className={styles.ringCard}
              style={{
                borderTop: `3px solid ${item.color}`,
              }}
            >
              <Flex
                justify="space-between"
                align="center"
                style={{ marginBottom: 12 }}
              >
                <Space size={8} align="center">
                  <BrandLogo brand={item.brand} size={20} />
                  <Text strong style={{ fontSize: 14.5 }}>
                    {item.title}
                  </Text>
                </Space>
                <Tag
                  color={item.pending > 0 ? 'warning' : 'success'}
                  style={{ margin: 0 }}
                >
                  待审 {item.pending}
                </Tag>
              </Flex>
              <Statistic title={item.mainLabel} value={item.mainVal} />
              <div style={{ marginTop: 12 }}>
                <Flex
                  justify="space-between"
                  style={{
                    fontSize: 12,
                    color: 'var(--ant-color-text-secondary)',
                    marginBottom: 4,
                  }}
                >
                  <span>{item.rateLabel}</span>
                  <span>{item.rate}%</span>
                </Flex>
                <Progress
                  percent={item.rate}
                  showInfo={false}
                  size="small"
                  strokeColor={item.color}
                  railColor="var(--ant-color-fill-secondary)"
                />
                <Flex
                  justify="space-between"
                  align="center"
                  style={{ marginTop: 10, fontSize: 12 }}
                >
                  <Text type="secondary">
                    {(item as { subHint?: string }).subHint || ''}
                  </Text>
                  <Text type="secondary">进入作业台</Text>
                </Flex>
              </div>
            </ProCard>
          </Col>
        ))}
      </Row>

      <Row gutter={[16, 16]} align="stretch">
        <Col xs={24} xl={14} className={styles.stretchCol}>
          <Card
            variant="outlined"
            className={styles.stretchCard}
            title="四大业务产能与供应商贡献总览"
            extra={
              <Button
                type="link"
                size="small"
                onClick={() => history.push('/suppliers/orgs')}
              >
                管理全部供应商
              </Button>
            }
          >
            <Table<AdminBizSupplierSummary>
              rowKey="bizLine"
              size="middle"
              pagination={false}
              loading={supplierOverviewLoading}
              dataSource={supplierOverview?.byBiz || []}
              columns={[
                {
                  title: '业务项目',
                  dataIndex: 'projectLabel',
                  render: (v: string, r) => {
                    const brandMap: Record<string, BrandKey> = {
                      quark_account: 'quark',
                      meituan_novel: 'meituan',
                      jd_graphic: 'jd',
                      jd_video: 'jd',
                    };
                    return (
                      <Space size={8}>
                        <BrandLogo
                          brand={brandMap[r.bizLine] || 'quark'}
                          size={16}
                        />
                        <Tag style={{ margin: 0 }}>{r.deptLabel}</Tag>
                        <Text strong>{v}</Text>
                      </Space>
                    );
                  },
                },
                {
                  title: '合作机构',
                  dataIndex: 'activeOrgCount',
                  align: 'right',
                  render: (v: number, r) => `${v} / ${r.orgCount} 家`,
                },
                {
                  title: '累计提报',
                  dataIndex: 'totalSubmitted',
                  align: 'right',
                  render: (v: number, r) =>
                    `${v.toLocaleString()} ${r.unitLabel}`,
                },
                {
                  title: '审核通过',
                  dataIndex: 'totalApproved',
                  align: 'right',
                  render: (v: number) => (
                    <b style={{ color: 'var(--ant-green-8)' }}>
                      {v.toLocaleString()}
                    </b>
                  ),
                },
                {
                  title: '通过转化率',
                  width: 140,
                  render: (_, r) => {
                    const pct =
                      r.totalSubmitted > 0
                        ? Math.round(
                            (r.totalApproved / r.totalSubmitted) * 1000,
                          ) / 10
                        : 0;
                    return (
                      <Progress
                        percent={pct}
                        size="small"
                        railColor="var(--ant-color-fill-secondary)"
                      />
                    );
                  },
                },
                {
                  title: '操作',
                  width: 72,
                  align: 'center',
                  render: (_, r) => (
                    <Button
                      type="link"
                      size="small"
                      onClick={() =>
                        history.push(`/suppliers/orgs?biz=${r.bizLine}`)
                      }
                    >
                      查看
                    </Button>
                  ),
                },
              ]}
            />
          </Card>
        </Col>

        <Col xs={24} xl={10} className={styles.stretchCol}>
          <Card
            variant="outlined"
            className={styles.stretchCard}
            title="全平台最新操作审计动态"
            loading={recentLogsLoading}
            extra={
              <Button
                type="link"
                size="small"
                onClick={() => history.push('/admin/logs')}
              >
                完整审计日志
              </Button>
            }
          >
            {!recentLogsPage?.items?.length ? (
              <Empty
                image={Empty.PRESENTED_IMAGE_SIMPLE}
                description="暂无近期操作日志"
              />
            ) : (
              <div>
                {recentLogsPage.items.map((lg) => (
                  <div key={lg.id} className={styles.logRow}>
                    <div style={{ minWidth: 0, flex: 1 }}>
                      <Space size={6} wrap>
                        <Tag color="blue" style={{ margin: 0 }}>
                          {lg.projectLabel}
                        </Tag>
                        <Text strong style={{ fontSize: 13 }}>
                          {lg.actorName}
                        </Text>
                        <Tag style={{ margin: 0 }}>{lg.actionLabel}</Tag>
                      </Space>
                      <div
                        style={{
                          fontSize: 12.5,
                          color: 'var(--ant-color-text-secondary)',
                          marginTop: 3,
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                          whiteSpace: 'nowrap',
                        }}
                      >
                        {lg.targetTitle}
                        {lg.orgName ? ` · ${lg.orgName}` : ''}
                      </div>
                    </div>
                    <Text
                      type="secondary"
                      style={{ fontSize: 11.5, flexShrink: 0 }}
                    >
                      {lg.createdAt
                        ? dayjs(lg.createdAt).format('MM-DD HH:mm')
                        : '-'}
                    </Text>
                  </div>
                ))}
              </div>
            )}
          </Card>
        </Col>
      </Row>
    </>
  );
}
