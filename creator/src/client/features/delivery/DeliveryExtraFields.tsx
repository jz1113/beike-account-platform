import type { WorkspaceWorkOrder } from './deliveryApi';

const INPUT_CLS =
  'w-full rounded-xl border bg-white px-3 py-2 text-xs outline-none focus:border-zinc-900 dark:bg-black/25 dark:focus:border-white';
const LABEL_CLS = 'mb-1 block text-xs font-medium text-slate-600 dark:text-zinc-300';

function inputBorder(invalid: boolean) {
  return invalid ? 'border-rose-500 dark:border-rose-400' : 'border-slate-200 dark:border-white/10';
}

/** 京东/业务项目的商品与工单关联字段值。 */
export interface DeliveryExtraValues {
  workOrderId: string;
  skuId: string;
  productName: string;
  productUrl: string;
  category: string;
  durationSec: string;
  aspectRatio: string;
}

export const EMPTY_DELIVERY_EXTRA: DeliveryExtraValues = {
  workOrderId: '',
  skuId: '',
  productName: '',
  productUrl: '',
  category: '',
  durationSec: '',
  aspectRatio: '',
};

interface Props {
  values: DeliveryExtraValues;
  onChange: (patch: Partial<DeliveryExtraValues>) => void;
  workOrders: WorkspaceWorkOrder[];
  loadingWorkOrders: boolean;
  /** 目标是否京东图文/视频 */
  isJD: boolean;
  /** 目标是否京东视频 */
  isJDVideo: boolean;
  /** 提交过一次后展示必填标红 */
  showErrors: boolean;
  /** 选择工单后的字段回填（由父组件统一处理 bookId/title 等） */
  onPickWorkOrder: (order: WorkspaceWorkOrder | null) => void;
}

/** 待办工单关联下拉 + 京东商品必填字段（SKU 必填标红）。 */
export default function DeliveryExtraFields({
  values,
  onChange,
  workOrders,
  loadingWorkOrders,
  isJD,
  isJDVideo,
  showErrors,
  onPickWorkOrder,
}: Props) {
  const skuInvalid = isJD && showErrors && !values.skuId.trim();
  return (
    <div className="space-y-3.5">
      {workOrders.length > 0 || loadingWorkOrders ? (
        <div>
          <label className={LABEL_CLS}>关联待办工单（选填，自动回填商品信息）</label>
          <select
            value={values.workOrderId}
            disabled={loadingWorkOrders}
            onChange={(e) => {
              const order = workOrders.find((o) => String(o.id) === e.target.value) ?? null;
              onChange({ workOrderId: e.target.value });
              onPickWorkOrder(order);
            }}
            className={`${INPUT_CLS} ${inputBorder(false)} dark:bg-[#141518]`}
          >
            <option value="">{loadingWorkOrders ? '正在加载待办工单…' : '不关联工单，手动填写'}</option>
            {workOrders.map((o) => (
              <option key={String(o.id)} value={String(o.id)}>
                {[o.title || o.bookTitle || o.productName || `工单 ${o.id}`, o.skuId ? `SKU ${o.skuId}` : '']
                  .filter(Boolean)
                  .join(' · ')}
              </option>
            ))}
          </select>
        </div>
      ) : null}

      {isJD && (
        <>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label className={LABEL_CLS}>
                京东商品 SKU 编号 <span className="text-rose-500">*</span>
              </label>
              <input
                type="text"
                value={values.skuId}
                aria-required="true"
                aria-invalid={skuInvalid}
                onChange={(e) => onChange({ skuId: e.target.value })}
                placeholder="必填：京东商品 SKU"
                className={`${INPUT_CLS} ${inputBorder(skuInvalid)}`}
              />
              {skuInvalid && <p className="mt-1 text-[11px] text-rose-600 dark:text-rose-400">京东项目必须填写 SKU 编号</p>}
            </div>
            <div>
              <label className={LABEL_CLS}>商品名称</label>
              <input
                type="text"
                value={values.productName}
                onChange={(e) => onChange({ productName: e.target.value })}
                placeholder="关联商品名称"
                className={`${INPUT_CLS} ${inputBorder(false)}`}
              />
            </div>
          </div>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label className={LABEL_CLS}>商品链接</label>
              <input
                type="url"
                value={values.productUrl}
                onChange={(e) => onChange({ productUrl: e.target.value })}
                placeholder="https://item.jd.com/..."
                className={`${INPUT_CLS} ${inputBorder(false)}`}
              />
            </div>
            <div>
              <label className={LABEL_CLS}>商品类目</label>
              <input
                type="text"
                value={values.category}
                onChange={(e) => onChange({ category: e.target.value })}
                placeholder="如：家用电器 / 数码"
                className={`${INPUT_CLS} ${inputBorder(false)}`}
              />
            </div>
          </div>
          {isJDVideo && (
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label className={LABEL_CLS}>视频时长（秒）</label>
                <input
                  type="number"
                  min={0}
                  value={values.durationSec}
                  onChange={(e) => onChange({ durationSec: e.target.value })}
                  placeholder="如：15"
                  className={`${INPUT_CLS} ${inputBorder(false)}`}
                />
              </div>
              <div>
                <label className={LABEL_CLS}>画幅比例</label>
                <select
                  value={values.aspectRatio}
                  onChange={(e) => onChange({ aspectRatio: e.target.value })}
                  className={`${INPUT_CLS} ${inputBorder(false)} dark:bg-[#141518]`}
                >
                  <option value="">未指定</option>
                  <option value="9:16">9:16 竖屏</option>
                  <option value="16:9">16:9 横屏</option>
                  <option value="1:1">1:1 方形</option>
                  <option value="3:4">3:4</option>
                </select>
              </div>
            </div>
          )}
        </>
      )}
    </div>
  );
}
