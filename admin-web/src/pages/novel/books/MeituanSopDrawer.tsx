import {
  CheckCircleOutlined,
  CloseCircleOutlined,
  DownloadOutlined,
  LinkOutlined,
  SafetyCertificateOutlined,
} from '@ant-design/icons';
import { ProCard } from '@ant-design/pro-components';
import { useQuery } from '@tanstack/react-query';
import { useAccess } from '@umijs/max';
import {
  Alert,
  Button,
  Descriptions,
  Drawer,
  Empty,
  Flex,
  Select,
  Space,
  Spin,
  Steps,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import React, { useEffect, useState } from 'react';
import { novelApi } from '@/services/manage/novels';
import type { BookItem } from '@/services/manage/types';

const { Text } = Typography;

interface MeituanSopDrawerProps {
  open: boolean;
  books: BookItem[];
  initialBookId?: string;
  initialTab?: 'sop' | 'check';
  onClose: () => void;
}

function cleanIssueText(raw: string): string {
  return raw.replace(/\([a-zA-Z0-9_]+\)/g, '').trim();
}

export const MeituanSopDrawer: React.FC<MeituanSopDrawerProps> = ({
  open,
  books,
  initialBookId,
  initialTab = 'sop',
  onClose,
}) => {
  const access = useAccess();
  const [activeTab, setActiveTab] = useState<'sop' | 'check'>(initialTab);
  const [selectedBookId, setSelectedBookId] = useState<string>('');

  useEffect(() => {
    if (!open) return;
    setActiveTab(initialTab);
    setSelectedBookId(initialBookId || books[0]?.bookId || '');
  }, [open, initialTab, initialBookId, books]);

  const { data: checkRes, isLoading: checking } = useQuery({
    queryKey: ['meituan-book-check', selectedBookId],
    queryFn: () => novelApi.checkBookMeituanReadiness(selectedBookId),
    enabled: open && activeTab === 'check' && Boolean(selectedBookId),
  });

  const selectedBook = books.find((b) => b.bookId === selectedBookId);

  return (
    <Drawer
      title="美团合作提报指南与上架核验"
      open={open}
      onClose={onClose}
      size={680}
      destroyOnHidden
    >
      <Tabs
        activeKey={activeTab}
        onChange={(k) => setActiveTab(k as 'sop' | 'check')}
        items={[
          {
            key: 'sop',
            label: '1. 合作提报流程',
            children: (
              <Flex vertical gap={16}>
                <Alert
                  type="info"
                  showIcon
                  title="美团小说供应商标准上线三步走"
                  description="新增合作书目或更新签约内容后，导出标准合作书单提交美团商务对接人，并完成开平资质认证即可推进上架。"
                />

                <ProCard variant="outlined" size="small">
                  <Steps
                    orientation="vertical"
                    current={3}
                    items={[
                      {
                        title: '第一步：导出并提交小说合作书单',
                        content: (
                          <Flex vertical gap={8} style={{ paddingBottom: 12 }}>
                            <Text type="secondary">
                              导出文件已自动按美团标准格式整理 23
                              项书目信息及填报说明，可直接发给对接人提审。
                            </Text>
                            <Space wrap>
                              {access.canExportBookList ? (
                                <>
                                  <Button
                                    size="small"
                                    type="primary"
                                    icon={<DownloadOutlined />}
                                    onClick={() =>
                                      void novelApi.exportBooksXlsx('published')
                                    }
                                  >
                                    导出已上架合作书单 (.xlsx)
                                  </Button>
                                  <Button
                                    size="small"
                                    icon={<DownloadOutlined />}
                                    onClick={() =>
                                      void novelApi.exportBooksXlsx('all')
                                    }
                                  >
                                    导出全库书单 (.xlsx)
                                  </Button>
                                </>
                              ) : (
                                <Text type="secondary">
                                  合作书单导出由内部审核/主管运营统一执行，您可完成书目与章节上传后等待审核。
                                </Text>
                              )}
                            </Space>
                          </Flex>
                        ),
                      },
                      {
                        title:
                          '第二步：注册美团开平后台并完成「小说供给」类目认证',
                        content: (
                          <Flex vertical gap={6} style={{ paddingBottom: 12 }}>
                            <Text type="secondary">
                              1. 访问美团开平后台{' '}
                              <a
                                href="https://game.meituan.com/#/"
                                target="_blank"
                                rel="noreferrer"
                              >
                                https://game.meituan.com/#/ <LinkOutlined />
                              </a>{' '}
                              扫码登录，主体类型选择「外部合作主体」。
                            </Text>
                            <Text type="secondary">
                              2.
                              经营类目选择「小说供给」，商户地址需与营业执照保持一致，并上传《国家企业信用信息公示系统》截图及《签约授权书》。
                            </Text>
                          </Flex>
                        ),
                      },
                      {
                        title: '第三步：商务加急审核与书目上架开通',
                        content: (
                          <Text type="secondary">
                            携带企业主体全称联系美团商务人员加急审核，资质与书单均通过后在书籍管理中开启「开放美团拉取」即可上线。
                          </Text>
                        ),
                      },
                    ]}
                  />
                </ProCard>

                <ProCard
                  title="作品提报内容要求"
                  variant="outlined"
                  size="small"
                >
                  <Descriptions column={1} bordered size="small">
                    <Descriptions.Item label="频道与分类">
                      主频道仅支持 <Tag color="blue">男频</Tag> /{' '}
                      <Tag color="pink">女频</Tag> / <Tag>出版</Tag>
                      ，需补充主分类与作品简介
                    </Descriptions.Item>
                    <Descriptions.Item label="竖版封面">
                      建议配置清晰的 3:4 竖版封面链接，确保书城展示美观完整
                    </Descriptions.Item>
                    <Descriptions.Item label="章节与排版">
                      各章节标题清晰、正文无断行错乱，若暂无分卷默认归入「正文」
                    </Descriptions.Item>
                    <Descriptions.Item label="付费节点">
                      支持全本免费、按章付费及整本买断三种模式，免费试读章需清晰设置起付点
                    </Descriptions.Item>
                  </Descriptions>
                </ProCard>
              </Flex>
            ),
          },
          {
            key: 'check',
            label: (
              <Space size={6}>
                <SafetyCertificateOutlined />
                <span>2. 上架规范核验</span>
              </Space>
            ),
            children: (
              <Flex vertical gap={16}>
                <Flex align="center" gap={10}>
                  <Text strong>选择待核验作品：</Text>
                  <Select
                    showSearch={{
                      filterOption: (input, option) => {
                        const q = input.trim().toLowerCase();
                        if (!q) return true;
                        const target = String(
                          option?.searchKey || '',
                        ).toLowerCase();
                        return target.includes(q);
                      },
                    }}
                    style={{ flex: 1 }}
                    value={selectedBookId || undefined}
                    onChange={setSelectedBookId}
                    options={books.map((b) => ({
                      label: b.bookName,
                      value: b.bookId,
                      searchKey: `${b.bookName} ${b.authorName} ${b.bookId}`,
                    }))}
                  />
                </Flex>

                {checking ? (
                  <Flex justify="center" style={{ padding: 48 }}>
                    <Spin />
                  </Flex>
                ) : !checkRes ? (
                  <Empty description="请选择需要核验的作品" />
                ) : (
                  <>
                    <Alert
                      type={checkRes.ready ? 'success' : 'error'}
                      showIcon
                      icon={
                        checkRes.ready ? (
                          <CheckCircleOutlined />
                        ) : (
                          <CloseCircleOutlined />
                        )
                      }
                      title={
                        checkRes.ready
                          ? '该作品已满足美团合作上架规范，可正常开放拉取'
                          : `检测到 ${checkRes.issues.length} 项待完善内容，建议修正后再上架`
                      }
                      description={
                        checkRes.issues.length > 0 ? (
                          <ul style={{ margin: '6px 0 0', paddingLeft: 18 }}>
                            {checkRes.issues.map((issue) => (
                              <li key={issue}>{cleanIssueText(issue)}</li>
                            ))}
                          </ul>
                        ) : (
                          `免费章节 ${checkRes.paidSummary.freeChapters} 章 · 收费章节 ${checkRes.paidSummary.paidChapters} 章${
                            checkRes.paidSummary.startPaidOrder > 0
                              ? `（第 ${checkRes.paidSummary.startPaidOrder} 章起收费）`
                              : ''
                          }`
                        )
                      }
                    />

                    {selectedBook && (
                      <ProCard
                        title="作品核验档案"
                        variant="outlined"
                        size="small"
                      >
                        <Descriptions column={2} bordered size="small">
                          <Descriptions.Item label="作品名称">
                            {selectedBook.bookName}
                          </Descriptions.Item>
                          <Descriptions.Item label="作者笔名">
                            {selectedBook.authorName}
                          </Descriptions.Item>
                          <Descriptions.Item label="频道分类">
                            {selectedBook.cate1Name} · {selectedBook.cate2Name}
                            {selectedBook.cate3Name
                              ? ` / ${selectedBook.cate3Name}`
                              : ''}
                          </Descriptions.Item>
                          <Descriptions.Item label="当前计费">
                            {!selectedBook.isPaid
                              ? '全本免费'
                              : selectedBook.priceType === 2
                                ? `整本买断 ¥${((selectedBook.price || 0) / 100).toFixed(2)}`
                                : '按章付费'}
                          </Descriptions.Item>
                          <Descriptions.Item label="章节总数">
                            {checkRes.paidSummary.freeChapters +
                              checkRes.paidSummary.paidChapters}{' '}
                            章（免费 {checkRes.paidSummary.freeChapters} / 收费{' '}
                            {checkRes.paidSummary.paidChapters}）
                          </Descriptions.Item>
                          <Descriptions.Item label="上架状态">
                            <Tag
                              color={
                                selectedBook.publishedToMeituan
                                  ? 'success'
                                  : 'default'
                              }
                            >
                              {selectedBook.publishedToMeituan
                                ? '已开放拉取'
                                : '暂未上架'}
                            </Tag>
                          </Descriptions.Item>
                        </Descriptions>
                      </ProCard>
                    )}
                  </>
                )}
              </Flex>
            ),
          },
        ]}
      />
    </Drawer>
  );
};
