import {
  CloudUploadOutlined,
  RobotOutlined,
  UserAddOutlined,
} from '@ant-design/icons';
import {
  App,
  Button,
  Flex,
  Input,
  Modal,
  Segmented,
  Select,
  Space,
  Tag,
  Typography,
  Upload,
} from 'antd';
import type { UploadFile } from 'antd';
import React, { useState } from 'react';
import { jdApi } from '@/services/manage/jd';

const { Text } = Typography;
const { TextArea } = Input;

export interface JdPersonaGenerateModalProps {
  open: boolean;
  onClose: () => void;
  onSuccess: () => void;
}

const SEASON_OPTIONS = [
  { label: '冬季（长袖针织/厚打底）', value: 'winter' },
  { label: '春秋（长袖棉T/卫衣打底）', value: 'spring_autumn' },
  { label: '夏季（短袖纯素T恤）', value: 'summer' },
  { label: '四季通用', value: 'all_season' },
];

const DEFAULT_OUTFIT_BY_GENDER: Record<'男' | '女', string> = {
  男: '纯素深炭灰色微宽松圆领针织长袖打底衫（完全纯素无Logo）、纯素深黑色垂感宽松直筒阔腿长裤、纯素哑光黑色圆头系带休闲皮鞋',
  女: '纯素燕麦米白色修身圆领细针织长袖打底衫（完全纯素无Logo）、纯素深炭灰色垂感高腰宽松直筒阔腿长裤、纯素米白色休闲板鞋',
};

/**
 * 16:9 横版虚拟人物多视图资产（母版 9）在线生成 / 本地上传弹窗。
 */
export const JdPersonaGenerateModal: React.FC<JdPersonaGenerateModalProps> = ({
  open,
  onClose,
  onSuccess,
}) => {
  const { message } = App.useApp();
  const [mode, setMode] = useState<'generate' | 'upload'>('generate');
  const [title, setTitle] = useState<string>('');
  const [gender, setGender] = useState<'男' | '女'>('男');
  const [seasonTags, setSeasonTags] = useState<string[]>([
    'winter',
    'spring_autumn',
  ]);
  const [appearanceAnchorCn, setAppearanceAnchorCn] = useState<string>('');
  const [baseOutfitCn, setBaseOutfitCn] = useState<string>(
    DEFAULT_OUTFIT_BY_GENDER.男,
  );
  const [fileList, setFileList] = useState<UploadFile[]>([]);
  const [submitting, setSubmitting] = useState<boolean>(false);

  const handleGenderChange = (nextGender: '男' | '女') => {
    const prevDefault = DEFAULT_OUTFIT_BY_GENDER[gender];
    setGender(nextGender);
    if (!baseOutfitCn.trim() || baseOutfitCn.trim() === prevDefault) {
      setBaseOutfitCn(DEFAULT_OUTFIT_BY_GENDER[nextGender]);
    }
  };

  const resetAndClose = () => {
    if (submitting) return;
    setFileList([]);
    onClose();
  };

  const handleSubmit = async () => {
    setSubmitting(true);
    try {
      if (mode === 'generate') {
        await jdApi.generateJdVisualPersona({
          title: title.trim() || undefined,
          gender,
          seasonTags: seasonTags.length > 0 ? seasonTags : ['all_season'],
          appearanceAnchorCn: appearanceAnchorCn.trim() || undefined,
          baseOutfitCn: baseOutfitCn.trim() || undefined,
        });
        message.success('已按母版 9 成功生成 16:9 虚拟人物多视图并入库');
      } else {
        const firstFile = fileList[0]?.originFileObj;
        if (!firstFile) {
          message.warning('请先选择一张 16:9 横版 1×4 人物多视图图片');
          setSubmitting(false);
          return;
        }
        const fd = new FormData();
        fd.append('image', firstFile);
        if (title.trim()) fd.append('title', title.trim());
        fd.append('gender', gender);
        fd.append(
          'seasonTags',
          (seasonTags.length > 0 ? seasonTags : ['all_season']).join(','),
        );
        if (baseOutfitCn.trim()) fd.append('baseOutfitCn', baseOutfitCn.trim());
        if (appearanceAnchorCn.trim()) {
          fd.append('appearanceAnchorCn', appearanceAnchorCn.trim());
        }
        await jdApi.importJdVisualPersona(fd);
        message.success('已成功上传 16:9 虚拟人物资产并刷新编排快照');
      }
      setFileList([]);
      onSuccess();
      onClose();
    } catch (e: unknown) {
      message.error(e instanceof Error ? e.message : '保存虚拟人物资产失败');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Modal
      open={open}
      onCancel={resetAndClose}
      destroyOnHidden
      width={600}
      title={
        <Space size={8}>
          <UserAddOutlined />
          <span>新增 16:9 虚拟人物资产（母版 9 · 可跨 SKU 复用）</span>
        </Space>
      }
      footer={
        <Flex justify="space-between" align="center">
          <Tag color="blue" style={{ margin: 0 }}>
            {mode === 'generate'
              ? '自动调用 gpt-image-2 生成 3840×2160（约 ¥0.10/位）'
              : '上传本地 16:9 1×4 人物.jpg 直接托管入库'}
          </Tag>
          <Space>
            <Button onClick={resetAndClose} disabled={submitting}>
              取消
            </Button>
            <Button
              type="primary"
              loading={submitting}
              icon={
                mode === 'generate' ? <RobotOutlined /> : <CloudUploadOutlined />
              }
              onClick={() => void handleSubmit()}
            >
              {mode === 'generate' ? '立即生成并入库' : '上传并入库'}
            </Button>
          </Space>
        </Flex>
      }
    >
      <Flex vertical gap={12} style={{ marginTop: 8 }}>
        <Segmented
          block
          value={mode}
          onChange={(v) => setMode(v as 'generate' | 'upload')}
          options={[
            { label: 'AI 一键生成（母版 9 自然实拍）', value: 'generate' },
            { label: '本地上传 16:9 人物.jpg', value: 'upload' },
          ]}
        />

        <Flex gap={12}>
          <div style={{ flex: 1 }}>
            <Text type="secondary" style={{ fontSize: 12, display: 'block', marginBottom: 4 }}>
              人物资产名称（留空自动编号）
            </Text>
            <Input
              placeholder="例如：冬季清爽男博主_炭灰打底"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
            />
          </div>
          <div style={{ width: 130 }}>
            <Text type="secondary" style={{ fontSize: 12, display: 'block', marginBottom: 4 }}>
              性别锁定
            </Text>
            <Select
              style={{ width: '100%' }}
              value={gender}
              onChange={(v) => handleGenderChange(v as '男' | '女')}
              options={[
                { label: '男装博主', value: '男' },
                { label: '女装博主', value: '女' },
              ]}
            />
          </div>
        </Flex>

        <div>
          <Text type="secondary" style={{ fontSize: 12, display: 'block', marginBottom: 4 }}>
            适配季节（防止冬季羽绒服配到夏季短袖打底）
          </Text>
          <Select
            mode="multiple"
            style={{ width: '100%' }}
            value={seasonTags}
            onChange={(vals) => setSeasonTags(vals)}
            options={SEASON_OPTIONS}
          />
        </div>

        <div>
          <Text type="secondary" style={{ fontSize: 12, display: 'block', marginBottom: 4 }}>
            纯素打底穿搭（强制纯素无第三方 Logo，便于外搭任意商品）
          </Text>
          <TextArea
            rows={2}
            value={baseOutfitCn}
            onChange={(e) => setBaseOutfitCn(e.target.value)}
            placeholder="描述内搭上衣、裤装与鞋履（严格纯素无 Logo）"
          />
        </div>

        <div>
          <Text type="secondary" style={{ fontSize: 12, display: 'block', marginBottom: 4 }}>
            五官骨相与发型偏好（选填，留空使用高颜值自然实拍默认设定）
          </Text>
          <TextArea
            rows={2}
            value={appearanceAnchorCn}
            onChange={(e) => setAppearanceAnchorCn(e.target.value)}
            placeholder="例如：23岁清爽耐看东亚青年，自然碎发，健康原生肤质不磨皮"
          />
        </div>

        {mode === 'upload' && (
          <div>
            <Text type="secondary" style={{ fontSize: 12, display: 'block', marginBottom: 4 }}>
              选择 16:9 横版 1×4 人物多视图（JPG / PNG / WebP）
            </Text>
            <Upload
              maxCount={1}
              accept="image/*"
              listType="picture"
              fileList={fileList}
              beforeUpload={() => false}
              onChange={({ fileList: next }) => setFileList(next.slice(-1))}
            >
              <Button icon={<CloudUploadOutlined />}>选择人物多视图文件</Button>
            </Upload>
          </div>
        )}
      </Flex>
    </Modal>
  );
};
