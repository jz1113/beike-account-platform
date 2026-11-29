import { renderAdminSMTPSettings } from "./AdminSMTPSettings";
import { Mail, Save, ShieldCheck, Sliders, UserCog } from 'lucide-react';
import { AdminSettingsAccountSection } from './AdminSettingsAccountSection';
import {
  ADMIN_BTN_PRIMARY,
  ADMIN_BTN_SECONDARY,
  ADMIN_CARD_CLASS,
  ADMIN_INPUT_CLASS,
  AdminBadge,
  AdminNoticeBanner,
  AdminPageHeader,
  AdminSelect,
} from './adminUi';
import { useAdminSettings } from "./useAdminSettings";
import type { AdminSettingsSectionId, Props } from "./useAdminSettings";
export type { AdminSettingsSectionId } from "./useAdminSettings";

interface SectionGroup {
  title: string;
  items: Array<{ id: AdminSettingsSectionId; label: string; icon: typeof ShieldCheck }>;
}

const SETTINGS_GROUPS: SectionGroup[] = [
  {
    title: '个人与安全',
    items: [{ id: 'account', label: '账号与安全', icon: UserCog }],
  },
  {
    title: '系统配置',
    items: [
      { id: 'policy', label: '注册策略', icon: ShieldCheck },
      { id: 'smtp', label: 'SMTP 发信', icon: Mail },
      { id: 'pricing', label: '计费基准', icon: Sliders },
    ],
  },
];

const SMTP_SECURE_OPTIONS = [
  { value: 'ssl', label: '465 隐式 SSL/TLS' },
  { value: 'starttls', label: '587 STARTTLS' },
  { value: 'none', label: '不加密 (仅内网)' },
] as const;

const STRATEGY_OPTIONS = [
  { value: 'cost_first', label: '成本最优优先 · 自动选取折算成本最低且达标红线的渠道' },
  { value: 'priority_first', label: '优先级优先 · 按渠道优先级与负载权重调度' },
] as const;

/** 统一系统设置与管理员账号安全中心。 */
export function AdminSettingsPanel(props: Props) {
  const {
    notice, setNotice, section, emailCodeEnabled, publicRegisterEnabled, smtpReady, onChangeSection, authPolicy,
    savingPolicy, handleToggleEmailCode, handleTogglePublicRegister, smtp, handleSaveSmtp, host, setHost, port,
    setPort, setSecure, secure, user, setUser, pass, setPass,
    from, setFrom, clearPassword, setClearPassword, saving, handleSendTest, testTo,
    setTestTo, testing, strategy, handleSaveGlobalPricing, pointsPerYuan, setPointsPerYuan, usdToCnyRate,
    setUsdToCnyRate, minMarginPct, setMinMarginPct, lowBalanceYuan, setLowBalanceYuan, setStrategy, savingGlobal,
    parsedPoints, parsedRate, parsedMargin, parsedLowBalance, admin, onLogout,
  } = useAdminSettings(props);

  return (
    <div className="space-y-6">
      <AdminPageHeader
        title="系统设置"
        description="统一管理管理员账号密码、注册安全策略、SMTP 邮件投递与全站计费基准"
      />

      <AdminNoticeBanner notice={notice} onClose={() => setNotice(null)} />

      <div className="flex flex-col md:flex-row gap-6 lg:gap-8 pt-1 items-start">
        <nav
          aria-label="设置分类"
          className="w-full md:w-[220px] shrink-0 rounded-xl border border-zinc-200/85 bg-white p-2 flex md:flex-col gap-1 overflow-x-auto"
        >
          {SETTINGS_GROUPS.map((group, groupIndex) => (
            <div key={group.title} className={`flex md:flex-col gap-1 shrink-0 ${groupIndex > 0 ? 'md:mt-2 md:pt-2 md:border-t md:border-zinc-100' : ''}`}>
              <div className="hidden md:block px-2.5 pt-1 pb-0.5 text-[11px] font-medium text-zinc-400">
                {group.title}
              </div>
              {group.items.map((item) => {
                const Icon = item.icon;
                const active = section === item.id;
                let badgeText: string | null = null;
                if (item.id === 'policy') badgeText = emailCodeEnabled ? '验证码' : '直注';
                if (item.id === 'smtp') badgeText = smtpReady ? '就绪' : '待配';
                return (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => {
                      setNotice(null);
                      onChangeSection(item.id);
                    }}
                    className={`inline-flex items-center justify-between gap-2 px-3 py-2 rounded-lg text-[13px] whitespace-nowrap transition-colors text-left ${
                      active
                        ? 'bg-zinc-900 text-white font-medium'
                        : 'text-zinc-600 hover:bg-zinc-100 hover:text-zinc-950'
                    }`}
                  >
                    <span className="inline-flex items-center gap-2">
                      <Icon className="w-4 h-4 shrink-0" />
                      <span>{item.label}</span>
                    </span>
                    {badgeText && (
                      <span
                        className={`hidden md:inline-block rounded px-1.5 py-0.5 text-[10px] font-medium ${
                          active ? 'bg-white/15 text-white' : 'bg-zinc-100 text-zinc-500'
                        }`}
                      >
                        {badgeText}
                      </span>
                    )}
                  </button>
                );
              })}
            </div>
          ))}
        </nav>

        <div className="flex-1 min-w-0 w-full">
          {section === 'policy' && (
            <div className="grid grid-cols-1 xl:grid-cols-12 gap-5 items-start">
              <section className={`${ADMIN_CARD_CLASS} xl:col-span-7 p-6 space-y-5`}>
                <div className="border-b border-zinc-200/80 pb-4">
                  <h2 className="text-[15px] font-semibold text-zinc-950">注册与开放策略</h2>
                  <p className="text-xs text-zinc-500 mt-1">统一控制 C 端公众注册入口、邮箱验证要求与个人 Key 准入策略</p>
                </div>

                <div className="rounded-lg border border-zinc-200/85 bg-zinc-50/60 p-4 flex items-center justify-between gap-4">
                  <div className="space-y-1 min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-sm font-medium text-zinc-950">开放公众自助注册（C 端创作者）</span>
                      <AdminBadge tone={publicRegisterEnabled ? 'success' : 'neutral'}>
                        {publicRegisterEnabled ? '已面向 C 端开放' : '仅内部与供应商（默认）'}
                      </AdminBadge>
                    </div>
                    <p className="text-xs text-zinc-500 leading-relaxed">
                      开启后，门户将解锁自助注册与找回密码；注册账号仅可使用 AI 创作空间能力，后端严格隔离一切管理中心业务数据。
                    </p>
                  </div>

                  <button
                    type="button"
                    role="switch"
                    aria-checked={publicRegisterEnabled}
                    aria-label="切换开放公众自助注册"
                    disabled={savingPolicy || !authPolicy}
                    onClick={() => void handleTogglePublicRegister()}
                    className={`relative inline-flex h-6 w-11 shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 disabled:opacity-50 ${
                      publicRegisterEnabled ? 'bg-zinc-900' : 'bg-zinc-200'
                    }`}
                  >
                    <span
                      className={`pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow-xs transition duration-200 ${
                        publicRegisterEnabled ? 'translate-x-5' : 'translate-x-0'
                      }`}
                    />
                  </button>
                </div>

                <div className="rounded-lg border border-zinc-200/85 bg-zinc-50/60 p-4 flex items-center justify-between gap-4">
                  <div className="space-y-1 min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-sm font-medium text-zinc-950">注册强制邮箱验证码</span>
                      <AdminBadge tone={emailCodeEnabled ? 'success' : 'neutral'}>
                        {emailCodeEnabled ? '已开启' : '免验证码直注（默认）'}
                      </AdminBadge>
                    </div>
                    <p className="text-xs text-zinc-500 leading-relaxed">
                      开启后，新用户注册需通过 SMTP 服务接收 6 位邮箱验证码；关闭时仅凭邮箱与密码即可直接注册。
                    </p>
                    {authPolicy && !authPolicy.smtpConfigured && !authPolicy.requireEmailCodeOnRegister && (
                      <p className="text-[11px] text-amber-700 font-medium pt-0.5">
                        当前未检测到有效 SMTP 配置，已自动保持免验证码直注；如需开启请先配置发信服务。
                      </p>
                    )}
                  </div>

                  <button
                    type="button"
                    role="switch"
                    aria-checked={emailCodeEnabled}
                    aria-label="切换注册强制邮箱验证码"
                    disabled={savingPolicy || !authPolicy}
                    onClick={() => void handleToggleEmailCode()}
                    className={`relative inline-flex h-6 w-11 shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 disabled:opacity-50 ${
                      emailCodeEnabled ? 'bg-zinc-900' : 'bg-zinc-200'
                    }`}
                  >
                    <span
                      className={`pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow-xs transition duration-200 ${
                        emailCodeEnabled ? 'translate-x-5' : 'translate-x-0'
                      }`}
                    />
                  </button>
                </div>
              </section>

              <section className={`${ADMIN_CARD_CLASS} xl:col-span-5 p-6 space-y-4`}>
                <div className="flex items-center justify-between gap-2 border-b border-zinc-200/80 pb-4">
                  <div>
                    <h3 className="text-[15px] font-semibold text-zinc-950">邮件服务依赖状态</h3>
                    <p className="text-xs text-zinc-500 mt-1">验证码与找回密码均复用全站 SMTP 通道</p>
                  </div>
                  <AdminBadge tone={authPolicy?.smtpConfigured ? 'success' : 'warning'}>
                    {authPolicy?.smtpConfigured ? 'SMTP 已就绪' : '未配置 SMTP'}
                  </AdminBadge>
                </div>

                <dl className="divide-y divide-zinc-100 text-xs">
                  <div className="py-2.5 first:pt-0 flex items-center justify-between gap-3">
                    <dt className="text-zinc-500">当前注册模式</dt>
                    <dd className="font-medium text-zinc-950">
                      {emailCodeEnabled ? '邮箱验证码校验' : '免验证码直接注册'}
                    </dd>
                  </div>
                  <div className="py-2.5 flex items-center justify-between gap-3">
                    <dt className="text-zinc-500">发信服务器</dt>
                    <dd className="font-mono text-zinc-900 truncate max-w-[200px]">
                      {smtp?.smtpHost || '尚未配置'}
                    </dd>
                  </div>
                  <div className="py-2.5 flex items-center justify-between gap-3">
                    <dt className="text-zinc-500">个人测试 Key (BYOK)</dt>
                    <dd className="font-medium text-zinc-900">全员开放 · 已预留月卡会员策略位</dd>
                  </div>
                  <div className="py-2.5 last:pb-0 flex items-center justify-between gap-3">
                    <dt className="text-zinc-500">登录频控防护</dt>
                    <dd className="font-medium text-emerald-700">已默认开启防爆破限流</dd>
                  </div>
                </dl>

                <div className="pt-1">
                  <button
                    type="button"
                    onClick={() => onChangeSection('smtp')}
                    className={`${ADMIN_BTN_SECONDARY} w-full`}
                  >
                    <Mail className="w-3.5 h-3.5" />
                    <span>前往配置 / 测试 SMTP 发信</span>
                  </button>
                </div>
              </section>
            </div>
          )}

          {section === 'smtp' && (
            renderAdminSMTPSettings({
              smtp, handleSaveSmtp, host, setHost, port, setPort, setSecure,
              secure, user, setUser, pass, setPass, from, setFrom,
              clearPassword, setClearPassword, saving, handleSendTest, testTo, setTestTo, testing,
              SMTP_SECURE_OPTIONS,
            })
          )}

          {section === 'pricing' && (
            <div className="grid grid-cols-1 xl:grid-cols-12 gap-5 items-start">
              <section className={`${ADMIN_CARD_CLASS} xl:col-span-7 p-6 space-y-5`}>
                <div className="border-b border-zinc-200/80 pb-4 flex items-center justify-between gap-3">
                  <div>
                    <h2 className="text-[15px] font-semibold text-zinc-950">全局计费汇率与风控基准</h2>
                    <p className="text-xs text-zinc-500 mt-1">
                      修改后立即作用于模型广场毛利测算、多渠道路由裁决与调用结算
                    </p>
                  </div>
                  <AdminBadge tone="info">
                    {strategy === 'cost_first' ? '成本最优优先' : '优先级优先'}
                  </AdminBadge>
                </div>

                <form onSubmit={handleSaveGlobalPricing} className="space-y-4 text-xs">
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
                    <label className="space-y-1.5">
                      <span className="font-medium text-zinc-900">人民币兑积分 (¥1 = ? 点)</span>
                      <input
                        type="number"
                        min="1"
                        value={pointsPerYuan}
                        onChange={(e) => setPointsPerYuan(e.target.value)}
                        className={`${ADMIN_INPUT_CLASS} tabular-nums`}
                      />
                    </label>
                    <label className="space-y-1.5">
                      <span className="font-medium text-zinc-900">USD / CNY 基准汇率</span>
                      <input
                        type="number"
                        step="0.01"
                        value={usdToCnyRate}
                        onChange={(e) => setUsdToCnyRate(e.target.value)}
                        className={`${ADMIN_INPUT_CLASS} tabular-nums`}
                      />
                    </label>
                    <label className="space-y-1.5">
                      <span className="font-medium text-zinc-900">最低保护毛利红线 (%)</span>
                      <input
                        type="number"
                        step="0.5"
                        value={minMarginPct}
                        onChange={(e) => setMinMarginPct(e.target.value)}
                        className={`${ADMIN_INPUT_CLASS} tabular-nums`}
                      />
                    </label>
                    <label className="space-y-1.5">
                      <span className="font-medium text-zinc-900">渠道低余额预警线 (CNY)</span>
                      <input
                        type="number"
                        value={lowBalanceYuan}
                        onChange={(e) => setLowBalanceYuan(e.target.value)}
                        className={`${ADMIN_INPUT_CLASS} tabular-nums`}
                      />
                    </label>
                    <div className="sm:col-span-2 space-y-1.5">
                      <span className="block font-medium text-zinc-900">默认多渠道路由调度策略</span>
                      <AdminSelect
                        value={strategy}
                        options={STRATEGY_OPTIONS}
                        onChange={(v) => setStrategy(v === 'priority_first' ? 'priority_first' : 'cost_first')}
                        className="w-full"
                        ariaLabel="默认多渠道路由调度策略"
                      />
                    </div>
                  </div>

                  <div className="pt-2 border-t border-zinc-100 flex justify-end">
                    <button type="submit" disabled={savingGlobal} className={ADMIN_BTN_PRIMARY}>
                      <Save className="w-3.5 h-3.5" />
                      <span>{savingGlobal ? '保存中…' : '保存并应用基准'}</span>
                    </button>
                  </div>
                </form>
              </section>

              <section className={`${ADMIN_CARD_CLASS} xl:col-span-5 p-6 space-y-4`}>
                <div className="border-b border-zinc-200/80 pb-4">
                  <h3 className="text-[15px] font-semibold text-zinc-950">实时换算基准预览</h3>
                  <p className="text-xs text-zinc-500 mt-1">按左侧填写的参数即时预览全站折算效果</p>
                </div>

                <dl className="divide-y divide-zinc-100 text-xs">
                  <div className="py-2.5 first:pt-0 flex items-center justify-between gap-3">
                    <dt className="text-zinc-500">积分价值基准</dt>
                    <dd className="font-semibold text-zinc-950 tabular-nums">
                      1 积分 = ¥{(1 / parsedPoints).toFixed(3)}（¥1 = {parsedPoints} 点）
                    </dd>
                  </div>
                  <div className="py-2.5 flex items-center justify-between gap-3">
                    <dt className="text-zinc-500">$1.00 上游美元成本</dt>
                    <dd className="font-medium text-zinc-900 tabular-nums">折合人民币 ¥{parsedRate.toFixed(2)}</dd>
                  </div>
                  <div className="py-2.5 flex items-center justify-between gap-3">
                    <dt className="text-zinc-500">防亏损红线</dt>
                    <dd className="font-medium text-emerald-700 tabular-nums">
                      毛利率低于 {parsedMargin}% 触发告警
                    </dd>
                  </div>
                  <div className="py-2.5 flex items-center justify-between gap-3">
                    <dt className="text-zinc-500">个人测试 Key (BYOK)</dt>
                    <dd className="font-medium text-zinc-900">全员开放 · 已预留月卡会员策略位</dd>
                  </div>
                  <div className="py-2.5 last:pb-0 flex items-center justify-between gap-3">
                    <dt className="text-zinc-500">低余额熔断提示</dt>
                    <dd className="font-medium text-amber-700 tabular-nums">
                      可用余额低于 ¥{parsedLowBalance.toFixed(0)} 时标红
                    </dd>
                  </div>
                </dl>
              </section>
            </div>
          )}

          {section === 'account' && (
            <AdminSettingsAccountSection
              admin={admin}
              onLogout={onLogout}
              onNotice={setNotice}
            />
          )}
        </div>
      </div>
    </div>
  );
}
