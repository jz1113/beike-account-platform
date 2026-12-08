import { Flex, Input, Modal, Typography, theme } from 'antd';
import React from 'react';
import type { DeletePanelModalState } from './jdGraphicSplitHelpers';
import {
  buildJdThumbImageUrl,
  JD_IMAGE_FALLBACK_DATA_URI,
} from './JdSafeImage';

const { Text } = Typography;

const QUICK_DELETE_NOTES = [
  '构图角度雷同',
  '局部穿模/畸变',
  '商品细节走样',
  '边缘裁切截断',
];

export interface JdGraphicDeletePanelModalProps {
  deletePanelModal: DeletePanelModalState | null;
  setDeletePanelModal: React.Dispatch<
    React.SetStateAction<DeletePanelModalState | null>
  >;
  deletingMediaKey: string;
  canAuditData?: boolean;
  onConfirm: () => void;
}

export const JdGraphicDeletePanelModal: React.FC<
  JdGraphicDeletePanelModalProps
> = ({ deletePanelModal, setDeletePanelModal, deletingMediaKey, onConfirm }) => {
  const { token } = theme.useToken();

  return (
    <Modal
      centered
      destroyOnHidden
      width={440}
      open={Boolean(deletePanelModal)}
      title={`删除第 ${deletePanelModal?.panelIndex || ''} 张成品图`}
      okText="确认删除"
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
                width: 68,
                height: 90,
                borderRadius: 8,
                overflow: 'hidden',
                border: `1px solid ${token.colorBorderSecondary}`,
                flexShrink: 0,
                background: token.colorFillQuaternary,
              }}
            >
              <img
                src={buildJdThumbImageUrl(deletePanelModal.target.url)}
                alt="待删成品图"
                onError={(e) => {
                  e.currentTarget.src = JD_IMAGE_FALLBACK_DATA_URI;
                }}
                style={{ width: '100%', height: '100%', objectFit: 'cover' }}
              />
            </div>
            <Flex vertical gap={4} style={{ minWidth: 0, flex: 1 }}>
              <Text strong style={{ fontSize: 13.5, color: token.colorText }}>
                确认从本篇图文中移除这张图片？
              </Text>
              <Text
                type="secondary"
                style={{ fontSize: 12, lineHeight: 1.55 }}
              >
                删除后保留其余成品图（最少需保留 3 张），操作不可恢复。
              </Text>
            </Flex>
          </Flex>

          <Flex wrap="wrap" gap={6}>
            {QUICK_DELETE_NOTES.map((note) => {
              const active = deletePanelModal.adjustNote === note;
              return (
                <button
                  key={note}
                  type="button"
                  onClick={() =>
                    setDeletePanelModal((prev) =>
                      prev
                        ? {
                            ...prev,
                            adjustNote: prev.adjustNote === note ? '' : note,
                          }
                        : prev,
                    )
                  }
                  style={{
                    padding: '4px 10px',
                    borderRadius: 999,
                    border: `1px solid ${
                      active ? token.red5 : token.colorBorderSecondary
                    }`,
                    background: active ? token.red1 : token.colorBgContainer,
                    color: active ? token.red7 : token.colorTextSecondary,
                    fontSize: 11.5,
                    cursor: 'pointer',
                  }}
                >
                  {note}
                </button>
              );
            })}
          </Flex>

          <Input
            maxLength={120}
            placeholder="补充删图原因（可选）"
            value={deletePanelModal.adjustNote}
            onChange={(e) =>
              setDeletePanelModal((prev) =>
                prev ? { ...prev, adjustNote: e.target.value } : prev,
              )
            }
            style={{ borderRadius: 8 }}
          />
        </Flex>
      )}
    </Modal>
  );
};
