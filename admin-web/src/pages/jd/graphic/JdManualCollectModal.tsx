import {
  CheckCircleOutlined,
  InboxOutlined,
  LinkOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import {
  Alert,
  App,
  Button,
  Col,
  Flex,
  Form,
  Image,
  Input,
  InputNumber,
  Modal,
  Row,
  Space,
  Table,
  Tag,
  Typography,
  Upload,
} from 'antd';
import React, { useEffect, useMemo, useState } from 'react';
import { buildJdImageUrl, jdApi } from '@/services/manage/jd';
import type { JdSkuPoolItem } from '@/services/manage/types';
import { JD_IMAGE_FALLBACK_DATA_URI } from './JdSafeImage';

const { Text } = Typography;

interface JdManualCollectModalProps {
  open: boolean;
  sku: JdSkuPoolItem | null;
  onClose: () => void;
  onSaved: () => void;
}

/** 前端实时预览粘贴文本解析效果，与后端 store.ParseJdSpecText 保持一致规则 */
function previewParseSpecText(
  raw: string,
): Array<{ key: string; value: string }> {
  const result: Array<{ key: string; value: string }> = [];
  const seen = new Set<string>();
  const normalized = raw.replace(/\r\n/g, '\n').replace(/\r/g, '\n');
  for (const line of normalized.split('\n')) {
    const trimmedLine = line.trim();
    if (!trimmedLine) continue;
    const segments =
      !trimmedLine.includes('\t') && trimmedLine.includes('；')
        ? trimmedLine.split('；')
        : [trimmedLine];
    for (const segRaw of segments) {
      const seg = segRaw.trim();
      if (!seg) continue;
      let idx = seg.indexOf('\t');
      if (idx < 0) idx = seg.indexOf('：');
      if (idx < 0) idx = seg.indexOf(':');
      if (idx <= 0) continue;
      const k = seg
        .slice(0, idx)
        .replace(/^[•·\-\s]+|[•·\-\s]+$/g, '')
        .trim();
      const v = seg.slice(idx + 1).trim();
      if (!k || !v || k.length > 32 || v.length > 200) continue;
      if (!seen.has(k)) {
        seen.add(k);
        result.push({ key: k, value: v });
      }
    }
  }
  return result;
}

export const JdManualCollectModal: React.FC<JdManualCollectModalProps> = ({
  open,
  sku,
  onClose,
  onSaved,
}) => {
  const { message } = App.useApp();
  const [form] = Form.useForm();
  const [rawSpecText, setRawSpecText] = useState('');
  const [pendingFiles, setPendingFiles] = useState<File[]>([]);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!open || !sku) return;
    const existingLines = Object.entries(sku.props || {})
      .map(([k, v]) => `${k}：${v}`)
      .join('\n');
    setRawSpecText(existingLines);
    setPendingFiles([]);
    form.setFieldsValue({
      collectedTitle: sku.collectedTitle || sku.skuName,
      brand: sku.brand || sku.props?.品牌 || '',
      shopName: sku.shopName || '',
      price: sku.price > 0 ? sku.price : undefined,
      productUrl: sku.productUrl || `https://item.jd.com/${sku.skuId}.html`,
      imageUrlsText: (sku.mainImages || []).join('\n'),
    });
  }, [open, sku, form]);

  const parsedSpecs = useMemo(
    () => previewParseSpecText(rawSpecText),
    [rawSpecText],
  );

  const handleSave = async () => {
    if (!sku) return;
    const values = await form.validateFields();
    setSaving(true);
    try {
      const mainImages = String(values.imageUrlsText || '')
        .split('\n')
        .map((s) => s.trim())
        .filter((s) => Boolean(s));

      await jdApi.manualCollectJdSku(sku.id, {
        collectedTitle: values.collectedTitle,
        brand: values.brand,
        shopName: values.shopName,
        price: Number(values.price || 0),
        productUrl: values.productUrl,
        mainImages,
        rawSpecText,
      });

      if (pendingFiles.length > 0) {
        await jdApi.uploadJdSkuRefImages(sku.id, pendingFiles);
      }

      message.success(
        `已完成人工采编建档（提取 ${parsedSpecs.length} 项规格参数${
          pendingFiles.length > 0
            ? ` · 上传 ${pendingFiles.length} 张参考图`
            : ''
        }）`,
      );
      onSaved();
      onClose();
    } catch (err) {
      message.error(err instanceof Error ? err.message : '保存人工建档失败');
    } finally {
      setSaving(false);
    }
  };

  const jdUrl =
    sku?.productUrl || (sku ? `https://item.jd.com/${sku.skuId}.html` : '');

  return (
    <Modal
      centered
      width={880}
      title={
        sku
          ? `快速采编 / 粘贴商详建档 · SKU ${sku.skuId}`
          : '快速采编 / 粘贴商详建档'
      }
      open={open}
      confirmLoading={saving}
      okText="保存事实锚点并标为已建档"
      destroyOnHidden
      onCancel={onClose}
      onOk={() => void handleSave()}
    >
      <Flex vertical gap={12}>
        <Alert
          type="info"
          showIcon
          icon={<ThunderboltOutlined />}
          title={
            <Flex justify="space-between" align="center" wrap gap={8}>
              <span>
                无需等待万邦接口：打开京东原页复制「规格与包装」全文粘贴到下方，系统会自动解析为参数锚点并关联
                AI 策划。
              </span>
              {jdUrl && (
                <Button
                  size="small"
                  type="primary"
                  ghost
                  icon={<LinkOutlined />}
                  href={jdUrl}
                  target="_blank"
                >
                  打开京东原页
                </Button>
              )}
            </Flex>
          }
        />

        <Form form={form} layout="vertical">
          <Form.Item
            name="collectedTitle"
            label="商详标准标题（用于核对品牌/型号，切勿直接照抄正文）"
            rules={[{ required: true, message: '请填写商详标题' }]}
            style={{ marginBottom: 10 }}
          >
            <Input />
          </Form.Item>

          <Row gutter={12}>
            <Col span={8}>
              <Form.Item name="brand" label="品牌" style={{ marginBottom: 10 }}>
                <Input placeholder="留空将自动从参数「品牌」提取" />
              </Form.Item>
            </Col>
            <Col span={8}>
              <Form.Item
                name="price"
                label="参考价格（元）"
                style={{ marginBottom: 10 }}
              >
                <InputNumber min={0} step={1} style={{ width: '100%' }} />
              </Form.Item>
            </Col>
            <Col span={8}>
              <Form.Item
                name="shopName"
                label="店铺名称"
                style={{ marginBottom: 10 }}
              >
                <Input placeholder="例如：京东自营官方旗舰店" />
              </Form.Item>
            </Col>
          </Row>

          <Row gutter={14}>
            <Col xs={24} md={13}>
              <Form.Item
                label={
                  <Space size={6}>
                    <span>
                      粘贴「规格与包装」文本（支持 键：值 或 Excel 制表符）
                    </span>
                    <Tag color="blue" style={{ margin: 0 }}>
                      已识别 {parsedSpecs.length} 项
                    </Tag>
                  </Space>
                }
                style={{ marginBottom: 8 }}
              >
                <Input.TextArea
                  rows={8}
                  value={rawSpecText}
                  onChange={(e) => setRawSpecText(e.target.value)}
                  placeholder="直接从京东商详「规格与包装」全选复制粘贴到此，例如：&#10;品牌：华为（HUAWEI）&#10;接口类型：Type-C / HDMI / USB3.0&#10;分辨率：4K@60Hz&#10;重量：约98g"
                />
              </Form.Item>
            </Col>
            <Col xs={24} md={11}>
              <div style={{ marginBottom: 8, fontWeight: 500, fontSize: 13 }}>
                实时解析参数预览
              </div>
              <Table
                size="small"
                rowKey="key"
                pagination={false}
                scroll={{ y: 186 }}
                dataSource={parsedSpecs}
                locale={{ emptyText: '粘贴右侧文本后自动提取规格键值' }}
                columns={[
                  {
                    title: '参数名',
                    dataIndex: 'key',
                    width: 110,
                    ellipsis: true,
                    render: (v: string) => <Text type="secondary">{v}</Text>,
                  },
                  {
                    title: '参数值',
                    dataIndex: 'value',
                    ellipsis: true,
                  },
                ]}
              />
            </Col>
          </Row>

          <Row gutter={14} style={{ marginTop: 6 }}>
            <Col xs={24} md={12}>
              <Form.Item
                name="imageUrlsText"
                label="商品参考图 URL（每行一条，可选）"
                style={{ marginBottom: 6 }}
              >
                <Input.TextArea
                  rows={3}
                  placeholder="粘贴京东主图链接（可多行）或右侧直接上传本地图片"
                />
              </Form.Item>
              {sku && (sku.mainImages?.length || 0) > 0 && (
                <Space size={6} wrap>
                  {sku.mainImages.slice(0, 4).map((u) => (
                    <Image
                      key={u}
                      src={buildJdImageUrl(u)}
                      alt=""
                      fallback={JD_IMAGE_FALLBACK_DATA_URI}
                      width={40}
                      height={40}
                      style={{ borderRadius: 6, objectFit: 'cover' }}
                    />
                  ))}
                </Space>
              )}
            </Col>
            <Col xs={24} md={12}>
              <Form.Item
                label="上传本地商品参考图 / 实拍图"
                style={{ marginBottom: 6 }}
              >
                <Upload.Dragger
                  multiple
                  accept="image/*"
                  fileList={pendingFiles.map((f, idx) => ({
                    uid: `${f.name}-${idx}`,
                    name: f.name,
                    status: 'done',
                  }))}
                  beforeUpload={(f) => {
                    setPendingFiles((prev) => [...prev, f]);
                    return false;
                  }}
                  onChange={(info) => {
                    const names = new Set(info.fileList.map((fi) => fi.name));
                    setPendingFiles((prev) =>
                      prev.filter((f) => names.has(f.name)),
                    );
                  }}
                  onRemove={(file) => {
                    setPendingFiles((prev) =>
                      prev.filter((f) => f.name !== file.name),
                    );
                  }}
                  style={{ padding: '6px 12px' }}
                >
                  <p
                    className="ant-upload-drag-icon"
                    style={{ marginBottom: 4 }}
                  >
                    <InboxOutlined style={{ fontSize: 22 }} />
                  </p>
                  <p style={{ fontSize: 12.5, margin: 0 }}>
                    拖拽或选择商品参考图（JPG / PNG / WEBP）
                  </p>
                </Upload.Dragger>
              </Form.Item>
            </Col>
          </Row>
        </Form>

        {parsedSpecs.length > 0 && (
          <Flex align="center" gap={6}>
            <CheckCircleOutlined style={{ color: '#16a34a' }} />
            <Text type="secondary" style={{ fontSize: 12 }}>
              保存后即标记为「人工 已建档」，AI
              策划方向和创作抽屉会立刻基于以上参数防止虚假夸大。
            </Text>
          </Flex>
        )}
      </Flex>
    </Modal>
  );
};
