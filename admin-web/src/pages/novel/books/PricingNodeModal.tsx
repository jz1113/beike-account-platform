import {
  App,
  Button,
  Col,
  Flex,
  InputNumber,
  Modal,
  Radio,
  Row,
  Space,
  Typography,
} from 'antd';
import React, { useEffect, useState } from 'react';
import { novelApi } from '@/services/manage/novels';
import type { BookItem, PricingNodePayload } from '@/services/manage/types';

const { Text } = Typography;

interface PricingNodeModalProps {
  open: boolean;
  book?: BookItem | null;
  batchBookIds?: string[];
  onClose: () => void;
  onSuccess: () => Promise<void>;
}

export const PricingNodeModal: React.FC<PricingNodeModalProps> = ({
  open,
  book,
  batchBookIds = [],
  onClose,
  onSuccess,
}) => {
  const { message } = App.useApp();
  const isBatch = !book && batchBookIds.length > 0;

  const [mode, setMode] = useState<'free' | 'chapter' | 'book'>('chapter');
  const [startOrder, setStartOrder] = useState<number>(3);
  const [chapterPriceFen, setChapterPriceFen] = useState<number>(15);
  const [bookPriceYuan, setBookPriceYuan] = useState<number>(9.9);
  const [freeViewRate, setFreeViewRate] = useState<number>(30);
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    if (!open) return;
    let cancelled = false;
    if (book) {
      if (!book.isPaid) {
        setMode('free');
      } else if (book.priceType === 2) {
        setMode('book');
        setBookPriceYuan(
          book.price && book.price > 0
            ? Number((book.price / 100).toFixed(2))
            : 9.9,
        );
      } else {
        setMode('chapter');
      }
      setStartOrder(3);
      setChapterPriceFen(15);
      setFreeViewRate(30);
      if (book.isPaid && book.priceType !== 2) {
        void novelApi
          .listChapters(book.bookId)
          .then((chs) => {
            if (cancelled) return;
            const sorted = [...chs].sort(
              (a, b) => a.chapterIndex - b.chapterIndex,
            );
            const firstIdx = sorted.findIndex((c) => c.isPaid);
            if (firstIdx >= 0) {
              const firstPaid = sorted[firstIdx];
              setStartOrder(firstIdx + 1);
              if (firstPaid.price && firstPaid.price > 0) {
                setChapterPriceFen(firstPaid.price);
              }
              if (
                firstPaid.freeViewRate !== undefined &&
                firstPaid.freeViewRate !== null
              ) {
                setFreeViewRate(firstPaid.freeViewRate);
              }
            }
          })
          .catch(() => {
            // 回显失败时保留默认值
          });
      }
    } else {
      setMode('chapter');
      setStartOrder(3);
      setChapterPriceFen(15);
      setBookPriceYuan(9.9);
      setFreeViewRate(30);
    }
    return () => {
      cancelled = true;
    };
  }, [open, book]);

  const maxChapterHint = book?.chapterCount || 0;
  const bookPriceFen = Math.round((bookPriceYuan || 0) * 100);

  const handleSave = async () => {
    setSubmitting(true);
    try {
      const payload: PricingNodePayload = {
        isPaid: mode !== 'free',
        priceType: mode === 'book' ? 2 : 1,
        bookPriceFen: mode === 'book' ? Math.max(1, bookPriceFen) : 0,
        startPaidChapterOrder: Math.max(1, startOrder || 1),
        chapterPriceFen: mode === 'chapter' ? Math.max(1, chapterPriceFen) : 0,
        freeViewRate:
          mode === 'free' ? 0 : Math.min(100, Math.max(0, freeViewRate)),
      };

      if (isBatch) {
        const res = await novelApi.batchBooksPricing({
          ...payload,
          bookIds: batchBookIds,
        });
        message.success(`批量付费设置已更新，共影响 ${res.affected} 本作品`);
      } else if (book) {
        const res = await novelApi.applyBookPricingNode(book.bookId, payload);
        message.success(
          mode === 'free'
            ? `《${book.bookName}》已设为全本免费（${res.freeChapters} 章）`
            : `《${book.bookName}》付费节点已生效：前 ${res.freeChapters} 章免费，第 ${res.effectiveStartRank} 章起收费（共 ${res.paidChapters} 章）`,
        );
      }
      await onSuccess();
      onClose();
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Modal
      centered
      title={
        isBatch
          ? `批量配置付费节点（已选 ${batchBookIds.length} 本作品）`
          : `配置付费节点：${book?.bookName || ''}`
      }
      open={open}
      onCancel={onClose}
      onOk={() => void handleSave()}
      confirmLoading={submitting}
      okText="保存设置"
      width={520}
      destroyOnHidden
    >
      <Flex vertical gap={18} style={{ paddingTop: 6 }}>
        <div>
          <Text strong style={{ display: 'block', marginBottom: 8 }}>
            1. 计费模式
          </Text>
          <Radio.Group
            optionType="button"
            buttonStyle="solid"
            value={mode}
            onChange={(e) => setMode(e.target.value)}
            options={[
              { label: '全本免费', value: 'free' },
              { label: '按章付费', value: 'chapter' },
              { label: '整本买断', value: 'book' },
            ]}
          />
        </div>

        {mode !== 'free' && (
          <>
            <Row gutter={16}>
              <Col span={12}>
                <Text strong style={{ display: 'block', marginBottom: 6 }}>
                  2. 起付章节
                </Text>
                <Space.Compact block>
                  <Space.Addon>第</Space.Addon>
                  <InputNumber
                    min={1}
                    max={maxChapterHint > 0 ? maxChapterHint : 9999}
                    precision={0}
                    style={{ width: '100%' }}
                    value={startOrder}
                    onChange={(v) => setStartOrder(Number(v || 1))}
                  />
                  <Space.Addon>章起</Space.Addon>
                </Space.Compact>
                <Text
                  type="secondary"
                  style={{ fontSize: 12, marginTop: 4, display: 'block' }}
                >
                  前 {Math.max(0, startOrder - 1)} 章免费阅读，第 {startOrder}{' '}
                  章起进入收费
                  {maxChapterHint > 0 ? `（本书共 ${maxChapterHint} 章）` : ''}
                </Text>
              </Col>

              <Col span={12}>
                {mode === 'chapter' ? (
                  <>
                    <Text strong style={{ display: 'block', marginBottom: 6 }}>
                      3. 单章定价
                    </Text>
                    <Space.Compact block>
                      <InputNumber
                        min={1}
                        max={10000}
                        precision={0}
                        style={{ width: '100%' }}
                        value={chapterPriceFen}
                        onChange={(v) => setChapterPriceFen(Number(v || 1))}
                      />
                      <Space.Addon>分/章</Space.Addon>
                    </Space.Compact>
                    <Text
                      type="secondary"
                      style={{ fontSize: 12, marginTop: 4, display: 'block' }}
                    >
                      折合 ¥{(chapterPriceFen / 100).toFixed(2)} / 章
                    </Text>
                  </>
                ) : (
                  <>
                    <Text strong style={{ display: 'block', marginBottom: 6 }}>
                      3. 整本定价
                    </Text>
                    <Space.Compact block>
                      <InputNumber
                        min={0.01}
                        max={999}
                        precision={2}
                        step={1}
                        style={{ width: '100%' }}
                        value={bookPriceYuan}
                        onChange={(v) => setBookPriceYuan(Number(v || 0.01))}
                      />
                      <Space.Addon>元</Space.Addon>
                    </Space.Compact>
                    <Text
                      type="secondary"
                      style={{ fontSize: 12, marginTop: 4, display: 'block' }}
                    >
                      读者一次购买即可畅读全本
                    </Text>
                  </>
                )}
              </Col>
            </Row>

            <div>
              <Flex
                justify="space-between"
                align="center"
                style={{ marginBottom: 6 }}
              >
                <Text strong>4. 收费章节试读比例</Text>
                <Space size={6}>
                  {[0, 15, 30, 50].map((preset) => (
                    <Button
                      key={preset}
                      size="small"
                      type={freeViewRate === preset ? 'primary' : 'default'}
                      onClick={() => setFreeViewRate(preset)}
                    >
                      {preset}%
                    </Button>
                  ))}
                </Space>
              </Flex>
              <Space.Compact style={{ width: 160 }}>
                <InputNumber
                  min={0}
                  max={100}
                  precision={0}
                  style={{ width: '100%' }}
                  value={freeViewRate}
                  onChange={(v) => setFreeViewRate(Number(v ?? 0))}
                />
                <Space.Addon>%</Space.Addon>
              </Space.Compact>
              <Text type="secondary" style={{ marginLeft: 10, fontSize: 12 }}>
                未购买读者可免费试读收费章前 {freeViewRate}% 内容
              </Text>
            </div>
          </>
        )}
      </Flex>
    </Modal>
  );
};
