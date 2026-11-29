import { ADMIN_BTN_PRIMARY, ADMIN_BTN_SECONDARY, ADMIN_INPUT_CLASS, AdminModal } from './adminUi';
import type { useAdminKeys } from "./useAdminKeys";

type renderAdminKeyTopupModalProps = Pick<ReturnType<typeof useAdminKeys>,
  "topupTarget" | "setTopupTarget" |
  "handleTopup" | "topupPoints" | "setTopupPoints" | "topupYuan" | "setTopupYuan" | "topupNote" | "setTopupNote" |
  "setTopupTarget" | "toppingUp"
>;

export function renderAdminKeyTopupModal({
  topupTarget, setTopupTarget, handleTopup, topupPoints, setTopupPoints, topupYuan, setTopupYuan,
  topupNote, setTopupNote, toppingUp,
}: renderAdminKeyTopupModalProps) {
  return (
    <AdminModal open={topupTarget !== null} onClose={() => setTopupTarget(null)}>
      <div className="p-6">
        <div className="mb-4 border-b border-zinc-100 pb-3">
          <h3 className="text-sm font-semibold text-zinc-950">追加续费积分额度</h3>
          {topupTarget && (
            <p className="mt-0.5 text-xs text-zinc-500">
              目标密钥：{topupTarget.keyPrefix}（
              {topupTarget.boundUserName ||
                topupTarget.boundUserEmail ||
                topupTarget.assignedEmail ||
                '未绑定客户'}
              ）
            </p>
          )}
        </div>
        <form onSubmit={(e) => void handleTopup(e)} className="space-y-3 text-xs">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <label className="block">
              <span className="mb-1 block font-medium text-zinc-900">追加积分数 *</span>
              <input
                type="number"
                min={1}
                required
                value={topupPoints}
                onChange={(e) => setTopupPoints(e.target.value)}
                className={`${ADMIN_INPUT_CLASS} w-full`}
              />
            </label>
            <label className="block">
              <span className="mb-1 block font-medium text-zinc-900">实收续费金额（元）</span>
              <input
                type="number"
                min={0}
                step="0.01"
                value={topupYuan}
                onChange={(e) => setTopupYuan(e.target.value)}
                className={`${ADMIN_INPUT_CLASS} w-full`}
              />
            </label>
          </div>
          <label className="block">
            <span className="mb-1 block font-medium text-zinc-900">入账备注</span>
            <input
              type="text"
              value={topupNote}
              onChange={(e) => setTopupNote(e.target.value)}
              className={`${ADMIN_INPUT_CLASS} w-full`}
            />
          </label>
          <div className="flex justify-end gap-2 pt-2">
            <button
              type="button"
              onClick={() => setTopupTarget(null)}
              className={ADMIN_BTN_SECONDARY}
            >
              取消
            </button>
            <button type="submit" disabled={toppingUp} className={ADMIN_BTN_PRIMARY}>
              {toppingUp ? '入账中...' : '确认入账'}
            </button>
          </div>
        </form>
      </div>
    </AdminModal>
  );
}
