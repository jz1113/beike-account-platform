import { Flex, Input, Modal, Radio, Typography, theme } from 'antd';
import React from 'react';
import type { DeletePanelModalState } from './jdGraphicSplitHelpers';
import {
  buildJdThumbImageUrl,
  JD_IMAGE_FALLBACK_DATA_URI,
} from './JdSafeImage';

const { Text } = Typography;

export interface JdGraphicDeletePanelModalProps {
  deletePanelModal: DeletePanelModalState | null;
  setDeletePanelModal: React.Dispatch<
    React.SetStateAction<DeletePanelModalState | null>
  >;
  deletingMediaKey: string;
  canAuditData: boolean;
  onConfirm: () => void;
}

export const JdGraphicDeletePanelModal: React.FC<
  JdGraphicDeletePanelModalProps
> = ({
  deletePanelModal,
  setDeletePanelModal,
  deletingMediaKey,
  canAuditData,
  onConfirm,
}) => {
  const { token } = theme.useToken();

  return (
    <Modal
      centered
      destroyOnHidden
      width={540}
      open={Boolean(deletePanelModal)}
      title={`删除成品第 ${deletePanelModal?.panelIndex || ''} 格并处置绑定动作`}
      okText="确认删除并提交处置"
      cancelText="取消"
      confirmLoading={Boolean(deletingMediaKey)}
      okButtonProps={{ danger: true }}
      onCancel={() => {
        if (!deletingMediaKey) setDeletePanelModal(null);
      }}
      onOk={onConfirm}
    >
      {deletePanelModal && (
        <Flex vertical gap={12}>
          <Flex gap={12} align="center">
            <div
              style={{
                width: 84,
                height: 112,
                borderRadius: 8,
                overflow: 'hidden',
                border: `1px solid ${token.colorBorderSecondary}`,
                flexShrink: 0,
                background: token.colorFillQuaternary,
              }}
            >
              <img
                src={deletePanelModal.target.url}
                alt="待删成品图"
                style={{ width: '100%', height: '100%', objectFit: 'cover' }}
              />
            </div>
            <div style={{ fontSize: 16, color: token.colorTextTertiary }}>
              →
            </div>
            {deletePanelModal.loading ? (
              <Text type="secondary" style={{ fontSize: 12.5 }}>
                正在反查第 {deletePanelModal.panelIndex} 格绑定动作线稿...
              </Text>
            ) : deletePanelModal.poseAsset ? (
              <Flex
                align="center"
                gap={10}
                style={{
                  flex: 1,
                  minWidth: 0,
                  padding: '8px 10px',
                  borderRadius: 8,
                  background: token.colorFillQuaternary,
                  border: `1px solid ${token.colorBorderSecondary}`,
                }}
              >
                {deletePanelModal.poseAsset.fileUrl && (
                  <img
                    src={buildJdThumbImageUrl(
                      deletePanelModal.poseAsset.fileUrl,
                    )}
                    alt={deletePanelModal.poseUid}
                    onError={(e) => {
                      e.currentTarget.src = JD_IMAGE_FALLBACK_DATA_URI;
                    }}
                    style={{
                      width: 60,
                      height: 80,
                      borderRadius: 6,
                      objectFit: 'contain',
                      background: '#ffffff',
                      flexShrink: 0,
                    }}
                  />
                )}
                <div style={{ minWidth: 0, flex: 1 }}>
                  <Text strong style={{ display: 'block', fontSize: 13 }}>
                    {deletePanelModal.poseAsset.title ||
                      deletePanelModal.poseUid}
                  </Text>
                  <Text type="secondary" style={{ fontSize: 11.5 }}>
                    编号：{deletePanelModal.poseUid}
                    {deletePanelModal.poseAsset.posePool
                      ? ` · 池位：${deletePanelModal.poseAsset.posePool}`
                      : ''}
                  </Text>
                </div>
              </Flex>
            ) : (
              <Text type="secondary" style={{ fontSize: 12.5 }}>
                删除后将保留其余成品图（最少需保留 3 张）；历史旧稿未记录动作配方或该动作已被删除。
              </Text>
            )}
          </Flex>

          <Text type="secondary" style={{ fontSize: 12 }}>
            确认删除后将从数据库、本地磁盘（含四宫格母版拼图）与云端存储彻底物理清除，不可恢复；删除结果将自动回传至审核日志以便后续优化排查。
          </Text>

          <Radio.Group
            value={deletePanelModal.disposition}
            onChange={(e) =>
              setDeletePanelModal((prev) =>
                prev ? { ...prev, disposition: e.target.value } : prev,
              )
            }
            style={{ display: 'flex', flexDirection: 'column', gap: 8 }}
          >
            <Radio value="keep">
              仅删这张成图（动作线稿保留在库中，默认）
            </Radio>
            {canAuditData && (
              <>
                <Radio
                  value="needs_adjust"
                  disabled={!deletePanelModal.poseAsset}
                >
                  删图并将该动作移入「待调整池」（暂停自动调度，后续优化）
                </Radio>
                <Radio
                  value="delete_asset"
                  disabled={!deletePanelModal.poseAsset}
                >
                  删图并永久删除该动作线稿（彻底从库与磁盘淘汰）
                </Radio>
              </>
            )}
          </Radio.Group>

          <Input
            maxLength={120}
            placeholder="可选：补充删图原因，如动作别扭/腿部悬空/比例失真"
            value={deletePanelModal.adjustNote}
            onChange={(e) =>
              setDeletePanelModal((prev) =>
                prev ? { ...prev, adjustNote: e.target.value } : prev,
              )
            }
          />
        </Flex>
      )}
    </Modal>
  );
};
