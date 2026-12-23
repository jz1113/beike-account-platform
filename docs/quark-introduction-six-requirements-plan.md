# 夸克引入六项需求梳理与改造计划

> 范围：仅做现状梳理与修改计划，本阶段不改动业务代码。  
> 对应项目：`admin-web/`、`backend/`、`creator/`（共享导航与页签元数据）。
>
> **本轮已确认口径：**
> 1. 公共账号池「拒绝分发」后，管理员可自由选择保留在池内或下架账号；需保留「下架账号」按钮和拒绝/下架备注。
> 2. 公共账号池审批通过后自动进入「账号提报」板块；若账号已存在于账号提报中，则自动把归属机构改为申请机构。
> 3. 供应商可以导出公共账号池名单（按供应商可见字段导出）。
> 4. 公共账号池导入时自动排除已存在于「夸克授权」板块的账号，失败明细固定为「该账号已经存在于【夸克授权库】」。
> 5. 高价值账号的备注对供应商可见。

## 1. 现状结论

### 1.1 页面与权限结构

- 「夸克引入」当前在 `admin-web/config/routes.ts` 下有三个可见业务页：账号提报、夸克授权、高价值账号。
- 外部供应商和贝壳内部用户都能进入「夸克引入」，但内部审核能力由 `canQuarkInternalAudit` 控制；后端用 `qkAll` / `qkAudit` / `qkLead` 区分访问级别（`backend/internal/server/manage_routes.go`）。
- 高价值账号页面的勾选、派单、收回、导入和删除目前只对内部用户开放；外部供应商只能看到已派发给本机构的账号（`backend/internal/server/multi_handlers.go:941`）。
- `creator/` 的共享页签与旧路径映射中登记了现有管理页，新增「公共账号池」时也要同步登记，否则从创作工作区恢复页签或访问旧书签会失败。

### 1.2 高价值账号当前实现

- 前端 `admin-web/src/pages/quark/highvalue/index.tsx` 一次性拉取权限范围内的全部高价值账号，然后在浏览器内按平台、等级、机构、单个关键字和派单状态筛选。
- 搜索框只保存一个 `keyword` 字符串，并按整串做包含匹配，所以粘贴多条链接时会变成“所有链接拼在一起的一条关键字”，无法批量查询。
- 列表已有「备注」列，数据表 `quark_high_value` 也已有 `note` 字段，但筛选区没有备注筛选入口。
- 选中账号后已有“目标供应商下拉 + 下发 / 改派到供应商 + 批量收回”的内联工具栏；`assignQuarkHighValue` 已支持传多个 ID。单行「改派」才会打开 `assignIds` 弹窗，批量场景没有独立入口。
- 批量派单/收回会写入 `quark_hv_events` 流转记录；但「改派弹窗」里的备注只写入流转事件，不会更新账号列表的 `note` 列，且当前没有批量修改账号备注的接口。
- 当前高价值接口信任前端传入的 `supplierName`，服务端只校验 `orgId` 并补全空名称；改造时应顺便改为服务端以 `orgId` 为准取机构名称。
- 当前供应商读取高价值账号时会被清空 `note`；本轮已确认备注对供应商可见，需要取消清空并按同等规则支持展示、筛选和导出。

### 1.3 只读批量查重当前实现

- 两个页面入口：
  - `admin-web/src/pages/governance/rules/DatabankModals.tsx` 的「只读批量查重」弹窗（截图中的入口）；
  - `admin-web/src/pages/quark/database/index.tsx` 的查重卡片及弹窗。
- 夸克业务的两个入口最终都调用 `POST /api/quark/dedup-check`（或 `.xlsx`），上传表单只包含 `file`。
- `backend/internal/store/quark_submission.go:1241` 的 `LookupDedupHitsBatch` 固定按顺序查四类数据并合并：
  1. 在途/已交付提报库：`quark_dedup_keys` + 非 `HISTORY` 的 `quark_imports`，以及 `quark_accounts`；
  2. 历史查重底库：`quark_dedup_keys` 中 `quark_imports.kind = 'HISTORY'` 的记录；
  3. 夸克授权库：`quark_authorizations`；
  4. 官方客户授权库：`quark_auth_library`。
- 当前无法只选其中某一库；且算法在命中前几层后会跳过官方库查询，分库时必须重构为“按选中数据源独立查询后合并”，不能只在前端加一个筛选。
- 表内自重复（同一上传文件内两行重复）属于文件自身校验，不应受“选择哪个库”影响。

### 1.4 公共账号池现状

- 当前没有「公共账号池」页面、数据表、模板类型、申请/审批接口。
- 用户提供的 `公共账号池导入模板.xlsx` 只有 1 个工作表，16 列表头依次为：
  `序号、平台、是否失效数据、账号昵称、主页链接、跨平台昵称重复、平台Id、账号等级、粉丝总数、作品总数、审核状态、重复状态、提交时间、上传状态、机审不通过原因、备注`。
- 这与现有“客户评级表”16 列结构相近，但第 7 列叫 `平台Id`；需要单独的模板类型，避免与客户评级校准共用表头/导入规则。

## 2. 六项需求对应关系

| 编号 | 需求 | 主要落点 | 处理方式 |
| --- | --- | --- | --- |
| 1 | 高价值账号支持批量搜索多条链接 | 高价值页面搜索区、高价值查询/导出接口、`quarknorm` 链接规范化 | 支持粘贴多条链接，按 OR 合并匹配；服务端规范化后查 `url_key` |
| 2 | 筛选区增加「备注」按钮，按相同备注筛选 | 高价值筛选区（派单机构筛选右侧）、备注选项接口 | 按钮弹出备注值及数量，选择后做备注精确匹配；备注对供应商可见 |
| 3 | 选中账号工具栏增加「批量备注」 | 高价值勾选工具栏（红框位置）、高价值备注接口、事件表 | 批量统一覆盖/清空 `quark_high_value.note`，并写流转记录 |
| 6 | 选中账号工具栏增加「批量改派」 | 高价值勾选工具栏（红框位置）、现有改派弹窗与 assign 接口 | 复用已有派单弹窗和批量 ID 接口，增加明确入口并修服务端机构名校验 |
| 5 | 只读批量查重支持选择比对库 | 两个查重入口、`handleDedupCheckXlsx`、`LookupDedupHitsBatch` | 上传前多选比对库；服务端按选中数据源查询，缺省仍为全库以兼容旧请求 |
| 4 | 新增第 4 个业务板块「公共账号池」 | 新页面、新表、新接口、模板引擎、导航与权限 | 独立建表、申请审批、导入排除夸克授权、下架可选、审批通过同步账号提报、供应商可导出 |

## 3. 详细修改方案

### 3.1 需求 1：高价值账号批量搜索多条链接

**交互设计**

- 保持现有搜索框位置，可同时支持单条关键字和多条链接：
  - 输入/粘贴内容时，按换行、逗号、中文逗号、分号拆分；
  - 多条内容以可删除的 Tag/芯片形式展示，或点击放大编辑的多行输入框；
  - 占位文案改为「搜索昵称 / ID，或粘贴多条主页链接」；
  - 匹配逻辑为“任意一条命中即保留该账号”，不是整段字符串包含；
  - 全部为链接时按链接查询；普通文本仍按昵称、外站 ID、主页链接模糊查询。
- 单次批量搜索建议限制 200 条，超过时提示分批；重复链接去重。
- 展示“已匹配 X / Y 条链接”和未匹配链接的查看/复制入口，便于运营修正短链或错误链接。

**后端设计**

- 在高价值查询与导出中引入统一的查询 DTO：平台、等级、派单机构、派单状态、关键字列表、备注精确值。
- 对每条形如主页链接的查询项调用 `quarknorm.NormalizeHomepage(..., true)`：
  - 规范化成功后按 `platform + url_key` 精确匹配，解决带 `?share_id=...` 的分享链接与库内规范链接不一致的问题；
  - 无法规范化的链接不导致整次查询失败，归入“未匹配/格式异常”。
- 推荐新增内部 `GET/POST /api/quark/high-value/query`（或扩展原列表接口的可选参数）并让列表与导出共用同一个过滤函数；导出建议提供 `POST /api/quark/high-value/export.xlsx`，避免多条链接放进 GET URL 导致超长。
- 权限范围必须始终由 `currentActor` 决定：内部用户查全部，外部供应商仅在本机构已获派范围内查询；高价值账号 `note` 备注对供应商可见，供应商可在本机构范围内展示、筛选与导出。

**验收要点**

- 一次粘贴 2 条以上链接，能返回并集结果；带查询参数的链接也能命中规范链接；
- 单条搜索、平台/等级/机构筛选、跨页全选逻辑不回归；
- 「导出名单」使用完全相同的搜索条件，导出结果与当前筛选结果一致。

### 3.2 需求 2：「备注」筛选按钮

**交互设计**

- 在筛选行「全部派单机构」右侧、右侧统计文案左侧加入 `备注` 按钮（截图红框位置）。
- 点击打开 Popover/下拉列表：
  - 列出当前权限范围内出现过的非空备注及对应账号数量；
  - 支持搜索备注；
  - 提供「全部备注」「无备注」选项；
  - 选中某条后备选框/按钮高亮，列表按备注**精确相等**筛选（去除首尾空白后比较），而不是包含匹配；
  - 点击「重置」同时清空备注筛选，导出携带同一备注条件。
- 该按钮对内部用户和供应商都展示；供应商只在自己获派的高价值账号范围内看到备注和对应筛选选项。

**后端设计**

- 新增轻量接口返回当前角色范围内的备注选项（`note`、`count`），可在现有高价值数据读取路径上做聚合；如仍沿用前端全量加载方式，也可在前端基于当前数据聚合，但导出必须由服务端支持 `note` 参数。
- 在 `ListQuarkHighValueFilteredWithLevel` 及新查询 DTO 中增加 `note` 精确条件；SQL 条件使用 `TRIM(note) = ?` / 规范化后的相等值，`无备注` 使用 `TRIM(note) = ''`。
- 删除 `handleListQuarkHV` 中对供应商清空 `note` 的逻辑；供应商导出的工作簿也增加「备注」列，内容与页面一致。
- 批量备注成功后刷新备注选项和当前列表。

### 3.3 需求 3：批量备注

**交互设计**

- 在勾选账号后出现的批量工具栏中、现有「批量收回」按钮右侧加入 `批量备注` 按钮（截图红框位置）。
- 点击弹出备注弹窗：
  - 显示已选账号数量；
  - 输入统一备注，可复用已有备注作为快捷选项；
  - 明确提示“保存后将统一覆盖所选账号的原备注”；
  - 提供「清空备注」操作并二次确认，避免误删；
  - 提交成功后清空当前选择或保留选择由统一交互决定，并刷新列表和备注筛选。
- 工具栏的批量按钮只对内部审核/主管权限开放；供应商不可见、不可调用。

**后端设计**

- 在 `quark_high_value` 已有 `note` 字段上直接更新，无需新增列。
- 新增 `POST /api/quark/high-value/notes/batch`，使用 `qkAudit` 权限守卫：
  - 入参：`ids`、`note`；
  - `note` 去除首尾空白，限制长度（建议 200~500 字），空值表示清空；
  - 对 ID 去重并校验至少一条，按 500 条分块事务更新，返回成功条数；
  - 对每个账号写入 `quark_hv_events`，`action = "批量备注"`，`note` 记录写入的新备注（清空时记“清空备注”），便于在现有「轨迹」抽屉查看。
- 现有「改派弹窗」中的备注继续作为流转说明保存到 `quark_hv_events.note`，不自动覆盖账号备注；UI 文案应区分“账号备注（列表展示、可筛选）”与“改派说明（仅流转记录）”。

### 3.4 需求 6：批量改派

**交互设计**

- 在批量工具栏红框位置增加 `批量改派` 按钮。保留现有内联的“选择目标供应商 + 下发/改派到供应商”作为快捷派发，同时把批量改派做成显式按钮：
  - 点击后使用已选 `activeSelectedIds` 打开现有的单条/批量改派弹窗；
  - 弹窗内选择目标供应商，填写“改派说明（仅流转记录）”；
  - 确认后调用现有批量 assign 接口，提示成功数量；
  - 弹窗标题和按钮文案改为「批量改派」场景，避免与初次派单混淆。
- 如果后续希望减少重复操作，可将内联“下发/改派”合并到同一个弹窗按钮，但本期优先保留现有快捷路径，降低回归风险。

**后端设计**

- 复用 `POST /api/quark/high-value/assign` 和 `AssignQuarkHighValueToOrg`，无需新增流转模型。
- 修正 `handleAssignQuarkHV`：目标机构名由服务端根据 `orgId` 查询生成，不采信前端传入的 `supplierName`；`orgId = 0` 仅走收回公海逻辑。
- 源机构、目标机构、操作人、时间、流转说明继续写入 `quark_hv_events`；批量操作在单个事务内分块完成。

### 3.5 需求 5：只读批量查重按库比对

**可选数据库模型**

在夸克业务查重弹窗、查重卡片上方增加「比对范围」多选（默认选中“全库比对”）：

| 选项 | 对应数据来源 | 备注 |
| --- | --- | --- |
| 在途/已交付提报库 | `quark_dedup_keys`（排除 `HISTORY` 导入）+ 非驳回 `quark_accounts` | 显示命中供应商/提报人 |
| 历史查重底库 | `quark_dedup_keys` 中 `HISTORY` 导入记录 | 显示历史库命中说明 |
| 夸克授权库 | `quark_authorizations` | 显示授权归属 |
| 官方客户授权库 | `quark_auth_library` | 只读兜底库 |

- 默认提供「全库（默认）」快捷选择，也允许只勾选一个库或多个库；至少选一个，未选时禁用执行按钮。
- 后续公共账号池上线后，可作为第 5 个可选来源接入（本期是否纳入默认为“不纳入”，另行确认）。
- 弹窗标题、提示文案、按钮均随当前选择显示范围，例如「只读批量查重（历史查重底库 · 不入库）」。
- 执行后结果工作簿仍保持现有原表右侧 4 列：`查重结果`、`查重说明`、`命中机构`、`命中提报人`，不改变现有下游格式；`查重说明` 中注明命中的具体库。

**接口与存储改造**

- 前端两个入口统一增加 `scope` 多选框，调用时向 FormData 追加 `scopes`（逗号分隔，如 `submission,history`；全库可不传或传 `all`）。
- `handleDedupCheckXlsx` 解析并校验 `scopes`，非法值返回 400；未传时按全库处理，保持旧接口兼容。
- 重构 `LookupDedupHitsBatch`：
  - 拆分为按数据源查询的函数，根据 `scopes` 只执行被选中的来源；
  - 不再因为前一层命中就跳过官方客户授权库；只在最终填充结果时按当前优先级合并；
  - 保持表内自重复检测始终执行；
  - 保持结果字段、大小写处理、B 站 UID 提取和供应商归属逻辑不变。
- `governance` 路由仅对 `quark_account` 转交此逻辑；其他业务线现有“业务线 + 底库”行为不变。
- 同步更新两个入口的请求体；`quark/database` 的独立卡片和弹窗也要统一，避免同一页面两套行为。

**验收要点**

- 不传 `scopes` 的旧请求结果与改造前一致；
- 数据同时存在于多个库时，单选某库只给出该库命中结论；
- 多选时按现有优先级合并；只选官方库时也能正确命中 `quark_auth_library`；
- 表内重复、格式异常、格式缺失、CSV/xlsx 输出均保持正常。

### 3.6 需求 4：新增第四个业务板块「公共账号池」

#### 3.6.1 为什么独立建表

不复用 `quark_high_value`，原因：

- 高价值账号的供应商可见性是“仅本机构获派账号”，公共账号池要求“所有供应商可查看池内数据”；
- 高价值账号是内部直接派单，公共账号池有“供应商申请 → 管理员审批 → 拒绝备注”的独立状态机；
- 附件模板是 16 列上游账号数据，高价值账号只有 3 列模板，混用会影响现有高价值统计、导出和校准逻辑。

#### 3.6.2 数据模型（SQLite / PostgreSQL 双端同步建表）

**`quark_public_pool`（账号主表）**

- 来源字段（保留原始值，便于追溯）：
  `serial_no`、`platform`、`invalid_data`（是否失效数据）、`nickname`、`homepage`、`url_key`、`cross_platform_dup`、`external_id`（平台Id）、`account_level`、`followers_total`、`works_total`、`audit_status`、`duplicate_status`、`submit_time`、`upload_status`、`machine_reject_reason`、`note`、`raw_json`。
- 规范化字段：`url_key`（用 `quarknorm.NormalizeHomepage` 生成）、`external_id`、`platform`。
- 管理字段：
  - `distribution_status`：`AVAILABLE`（可申请/在池）/ `ALLOCATED`（已分发）/ `OFFLINE`（已下架，不再对外分发）；
  - `assigned_org_id`、`assigned_supplier`、`assigned_at`；
  - `last_review_note`（最近一次拒绝/审核备注，列表展示）；
  - `offshelf_note`（下架账号备注）、`offshelf_by`、`offshelf_at`；
  - `source_batch_id`、`source_filename`、`created_by`、`created_at`、`updated_at`。
- 唯一键：优先 `UNIQUE(platform, url_key)`；主页链接为空但提供平台 + 平台Id 时，可用 `id:<lower(外部ID)>` 作为规范化键；两者都无效时作为导入异常，不静默丢弃。
- 建议索引：`(platform, url_key)`、`(distribution_status, id)`、`(assigned_org_id)`、`(note)`、`(external_id)`。

**`quark_public_pool_requests`（分发申请/审批记录）**

- `id`、`item_id`、`applicant_org_id`、`applicant_org_name`、`applicant_user_id`、`applicant_user_name`、`request_note`；
- `status`：`PENDING` / `APPROVED` / `REJECTED` / `CANCELLED`；
- `review_note`（拒绝时必填，即需求中的拒绝备注标记）、`reviewer_id`、`reviewer_name`、`reviewed_at`；
- `created_at`、`updated_at`。
- 建部分唯一索引（SQLite/PostgreSQL 均支持）：同账号同机构只允许一条 `PENDING` 申请，防止重复提交。

**`quark_public_pool_events`（可选但建议保留的轨迹表）**

- `id`、`item_id`、`actor_id`、`actor_name`、`action`（导入/申请/允许分发/拒绝分发/下架/恢复上架/取消）、`detail`、`created_at`，用于管理员查看账号流转轨迹。

#### 3.6.3 导入与模板

- 在 `backend/internal/store/quark_submission.go` 的 `templateCatalog` 增加 `PUBLIC_POOL` 模板类型，字段顺序采用附件 16 列，并兼容 `平台Id` 与 `小红书号/抖音号` 两种表头（与现有 `DISTRIBUTION` 兼容思路一致）。
- 公共账号池页面提供「下载模板」「导入公共账号」「导入记录」「导出」入口；导入、模板配置和导入记录只对内部 `canQuarkInternalAudit` 开放；导出对内部和供应商都开放，但按角色裁剪字段。
- 导入流程沿用高价值账号的双模式/批量回执思路：
  - 支持 `.xlsx`（可扩展 `.csv`）；
  - 每行校验平台、主页链接/平台Id、ID 格式、无效链接；同时在导入事务内检查 `quark_authorizations`（「夸克授权」板块主表）：按规范化 `platform + url_key` 或 `platform + LOWER(external_id)` 命中时，拒绝该行，失败原因严格写成 **「该账号已经存在于【夸克授权库】」**；
  - 收集异常明细与行号，支持下载异常工作簿；命中夸克授权库的账号不写入公共账号池，也不应删除或覆盖池内已有记录；
  - 按规范化键 upsert，重复导入更新来源字段，但**不得重置**已有分发状态 `ALLOCATED`、`OFFLINE`、待审核申请或拒绝/下架备注；
  - 批量写入按 500 条分块事务，新增导入批次记录（`quark_batches` 增加 `PUBLIC_POOL` 类型或专用批次表）。
- 「是否失效数据 = 是」的账号保留在池内并显示失效标签，供应商不可申请；「机审不通过原因」「备注」原文保留。

#### 3.6.4 页面与业务流

**菜单与路由**

- 在 `admin-web/config/routes.ts` 的 `/quark` 子路由新增：
  - `name: '公共账号池'`、`path: '/quark/public-pool'`、`component: './quark/public-pool'`。
- 父级访问权限沿用 `canViewQuark`，不额外隐藏，确保内部用户和外部供应商都能看到第 4 个菜单。
- 同步登记 `creator/src/shared/domain/shell/workspaceTabs.ts` 的 `ROUTE_TAB_META`，以及 `manageNavigation.ts` 的 `/ali/quark/public-pool`、`/quark-account/public-pool` 兼容别名。
- 同时更新 `admin-web/src/utils/siderMenu.test.tsx` 等相关菜单测试预期。

**公共账号池页面布局（建议）**

- 顶部卡片：
  - 内部用户：状态筛选（全部 / 可申请 / 已分发 / 已下架）、平台、等级、备注筛选、关键字/批量链接搜索；右侧「导入公共账号」「下载模板」「导入记录」「导出」。
  - 供应商用户：查看相同池内账号（平台、昵称/ID、主页链接、等级、粉丝/作品、失效/重复标记、备注、分发状态）；上方显示「我的申请」及状态筛选；右上角提供「导出名单」。
- 列表列不要直接把 16 列全部铺开，默认展示核心列：平台、账号昵称 / 平台Id、主页链接、等级、粉丝 / 作品、状态标签（失效/重复/分发状态）、备注、操作；点击行或「详情」抽屉展示完整 16 列来源字段、申请记录和审核备注。
- 供应商视角：
  - 对 `AVAILABLE` 且未失效的账号显示「申请分发」；
  - 本机构已有 `PENDING` 时显示「审核中」并禁用重复申请；
  - 已分发给本机构显示「已分发给本机构」，已分发给其他机构只显示「已分发」，不泄露其他供应商申请信息；
  - 本机构的拒绝记录展示拒绝备注（`review_note`）；其他供应商的申请理由/拒绝备注仅管理员可见。
- 供应商导出：
  - 导出当前筛选后的公共账号池名单，字段与供应商页面可见字段一致（含平台、账号信息、等级、粉丝/作品、失效/重复标记、池备注、分发状态、本机构申请/拒绝状态）；
  - 不包含其他供应商的申请人、申请说明或内部审核/下架备注；内部导出包含完整字段和审核备注。
- 管理员视角：
  - 顶部分段或抽屉待办「待审核申请（N）」；每行展示申请机构、申请人、申请时间、申请说明；
  - 「允许分发」：确认目标为申请机构，审批通过后把账号分配给该机构，并同步写入/改派到「账号提报」；
  - 「拒绝分发」：弹窗必须填写拒绝备注，保存到申请记录并同步显示在账号的最近拒绝备注；
  - 拒绝后管理员可自由选择「保留在池内」或点击「下架账号」：
    - 保留：账号仍为 `AVAILABLE`，允许其他供应商继续申请；
    - 下架：填写/确认下架备注，账号置为 `OFFLINE`，供应商不可再申请，按钮变为「恢复上架」供管理员后续重新上架；
  - 下架操作单独保留按钮，不在「拒绝分发」时强制自动下架；
  - 审批前可查看完整申请列表和账号详情。

**并发与状态机**

- 允许同一可申请账号收到多家供应商的 `PENDING` 申请；同一机构同账号只允许一条待审申请。
- 管理员「允许分发」必须在事务中执行：
  1. 校验申请为 `PENDING` 且账号为 `AVAILABLE`（未被下架、未失效）；同时复查 `quark_authorizations`，若导入审批期间已被登记授权则中止并返回「该账号已经存在于【夸克授权库】」；
  2. 账号更新为 `ALLOCATED`，写入获配机构；
  3. 在同一事务内执行 **账号提报同步**：存在则改归属机构，不存在则按正常账号提报数据结构生成记录（详见 3.6.5）；
  4. 当前申请改为 `APPROVED`；
  5. 同账号其他 `PENDING` 申请自动关闭为 `REJECTED`，备注“该账号已分发给其他供应商”；
  6. 使用条件更新/影响行数判断并发抢占，防止双管理员同时审批导致重复分发；任一步失败则整体回滚，申请保持待审、账号不分配。
- 「拒绝分发」时申请改为 `REJECTED`，写入必填 `review_note` 和审核人/时间；账号默认仍保持 `AVAILABLE`，可继续被其他供应商申请。管理员可随后通过独立的「下架账号」按钮将账号置为 `OFFLINE`，并写入 `offshelf_note`（可默认带出最近拒绝备注）；也可点击「恢复上架」将 `OFFLINE` 改回 `AVAILABLE`。
- 供应商可在审核前撤回自己的 `PENDING` 申请（建议支持，状态 `CANCELLED`）。

#### 3.6.5 审批通过与「账号提报」同步规则

- 管理员「允许分发」时，必须在同一个数据库事务里完成公共账号池分配与 `quark_accounts`（账号提报）同步，不能出现“池内已分发、账号提报没写入/没改归属”的半成功状态。
- 账号匹配规则：
  1. 优先按规范化 `platform + url_key` 匹配 `quark_accounts`；
  2. 没有匹配时，再按 `platform + LOWER(account_id)` 匹配；
  3. 存在多条历史记录时，优先更新最新一条未驳回记录；若全部为驳回记录，则更新最新一条；其余历史驳回记录不作为重复数据新增。
- **已经存在账号提报记录（需求示例：佰乐申请通过后，发现该账号曾是予安提报）**：
  - 将匹配到的 `quark_accounts.org_id` 改为申请机构 `applicant_org_id`，`group_id` 置为 0（若申请时明确选择了本机构小组则写对应小组）；
  - 同步把该账号关联的 `quark_account_reviews.org_id`、`quark_customer_edits.org_id` 改为新机构，复用现有 `UpdateQuarkAccountOrg` 的归属同步规则；
  - 保留原提报记录、原状态（待审/待交付/已导出/已驳回）、审核结论和流转历史，不重复插入 `quark_accounts`；
  - 写入机构归属变更日志（原机构 → 申请机构），保证可追溯。
- **账号提报中不存在该账号**：
  - 以申请机构为 `org_id`，在同一个事务中生成账号提报所需的最小完整链路：`quark_imports`（特殊来源或 SUPPLIER）→ `quark_source_rows`（ACCEPTED）→ `quark_dedup_keys`（平台 ID/URL）→ `quark_accounts`；
  - `quark_accounts` 初始状态按现有正常提报流程进入 `status='READY'`、`review_state='PENDING'`，出现在「账号提报 → 待终审」中，由内部按正常流程终审和交付；提报人/操作人记录为申请机构申请人，来源文件名标注「公共账号池分发」；
  - 严禁绕过现有账号提报数据结构直接插一条孤立记录；新账号同样受查重键和审核链路约束。
- **同步失败处理**：
  - 若账号没有可用规范主页链接（例如导入时只有平台 Id、无法构造正常提报主页链接），审批返回明确错误，保持待审，不分配；
  - 若目标机构已停用/不再签约夸克引入，审批失败；
  - 若创建新提报时命中全局查重键（例如历史库已占用），不能静默抢占或绕过查重，审批失败并返回原因，管理员可先处理历史冲突或选择拒绝；
  - 公共账号池审批不会自动写入 `quark_high_value`（高价值账号），「高价值账号」与「账号提报」保持独立统计。

## 4. 接口清单（建议）

### 高价值账号

- `GET` 或 `POST /api/quark/high-value/query`：多链接、备注精确筛选、平台/等级/机构/状态查询（或扩展原 `GET /api/quark/high-value`）。
- `GET /api/quark/high-value/notes`：返回备注选项及数量。
- `POST /api/quark/high-value/notes/batch`：批量备注/清空备注（`qkAudit`）。
- `POST /api/quark/high-value/assign`：沿用，批量改派复用；服务端强制由 `orgId` 生成机构名。
- `POST /api/quark/high-value/export.xlsx`：按当前筛选条件导出（保留旧 GET 导出兼容）。

### 只读查重

- `POST /api/quark/dedup-check`、`POST /api/quark/dedup-check.xlsx`：表单增加可选 `scopes`（`submission`、`history`、`authorization`、`customer_authorization`，或 `all`）。
- `POST /api/governance/databank/quark_account/dedup-check`：继续转交上述处理逻辑。

### 公共账号池

- `GET /api/quark/public-pool`：分页查询（内部/供应商按角色裁剪字段）。
- `GET /api/quark/public-pool/template.xlsx`：下载 16 列导入模板；或复用 `/api/quark/import-templates/PUBLIC_POOL/download`。
- `POST /api/quark/public-pool/import`：内部导入（支持 `.xlsx`；可按需支持 `.csv`），返回新增/更新/异常回执。
- `GET /api/quark/public-pool/batches`、`GET /api/quark/public-pool/batches/{id}/exceptions.xlsx`：导入记录与异常明细。
- `GET /api/quark/public-pool.xlsx`：导出当前筛选结果；内部导出完整字段，供应商导出可见字段（`qkAll`，服务端按角色裁剪列）。
- `GET /api/quark/public-pool/my-requests`：供应商查看本机构申请和拒绝备注。
- `POST /api/quark/public-pool/{id}/requests`：供应商申请分发（`request_note` 可选）。
- `POST /api/quark/public-pool/requests/{id}/approve`：内部允许分发，并在同一事务内写入/改派到账号提报。
- `POST /api/quark/public-pool/requests/{id}/reject`：内部拒绝分发，`review_note` 必填。
- `POST /api/quark/public-pool/requests/{id}/cancel`：供应商撤回自己的待审申请。
- `POST /api/quark/public-pool/{id}/offshelf`、`POST /api/quark/public-pool/{id}/restore`：内部下架账号/恢复上架，下架时记录 `offshelf_note`。

## 5. 预计涉及文件

### 后端

- `backend/internal/model/models.go`：高价值查询 DTO、公共账号池模型、申请/事件模型。
- `backend/internal/store/multi_biz.go`：高价值备注、多链接查询、批量备注、assign 机构名校验。
- `backend/internal/store/quark_submission.go`：查重分库查询、`PUBLIC_POOL` 模板类型与导入逻辑；复用/抽取 `UpdateQuarkAccountOrg` 的归属同步规则。
- `backend/internal/store/quark_public_pool.go`（新建）：公共账号池查询、导入（含夸克授权库排除）、申请、审批（含账号提报写入/改归属）、拒绝、下架/恢复、事件存储。
- `backend/internal/store/sqlite.go`、`backend/internal/store/postgres_schema.go`：建表、索引、迁移兼容。
- `backend/internal/server/multi_handlers.go`、`backend/internal/server/quark_submission_handlers.go`：新增/调整高价值、查重、公共账号池处理器。
- `backend/internal/server/quark_public_pool_handlers.go`（新建）：公共账号池权限与 HTTP 编排。
- `backend/internal/server/manage_routes.go`：注册新路由和权限守卫。
- 测试：`quark_hv_and_daily_review_test.go`、`quark_dedup_check_test.go`、新增 `quark_public_pool_test.go`。

### 前端

- `admin-web/src/pages/quark/highvalue/index.tsx`：批量链接搜索、备注筛选按钮（内部/供应商均可见）、批量备注/批量改派按钮与弹窗。
- `admin-web/src/services/manage/quark.ts`、`admin-web/src/services/manage/types.ts`：新增接口与类型。
- `admin-web/src/pages/governance/rules/DatabankModals.tsx`：查重弹窗比对范围选择。
- `admin-web/src/pages/quark/database/index.tsx`：查重卡片和弹窗同步增加比对范围。
- `admin-web/src/pages/quark/public-pool/index.tsx`（新建）：公共账号池内部/供应商双视角页面、供应商导出、下架/恢复上架操作。
- `admin-web/config/routes.ts`：新增 `/quark/public-pool`。
- `admin-web/src/utils/siderMenu.test.tsx`、相关浏览器回归脚本。
- `creator/src/shared/domain/shell/workspaceTabs.ts`、`creator/src/shared/domain/shell/manageNavigation.ts`：页签标题和旧路径兼容映射。

## 6. 实施顺序与工作量（粗估）

1. **阶段一：高价值账号增强（需求 1、2、3、6）**  
   先统一查询 DTO、备注与批量接口，再改页面；预计 2~3 个开发日。
2. **阶段二：只读查重分库（需求 5）**  
   先改 Store 数据源选择与测试，再接两个前端入口；预计 1.5~2.5 个开发日。
3. **阶段三：公共账号池（需求 4）**  
   建表与模板 → 导入（含夸克授权排除）与列表 → 申请、审批及账号提报同步 → 下架/恢复 → 导航/双视角页面与供应商导出 → 权限与并发测试；预计 5~7 个开发日。
4. **阶段四：联调与回归**  
   覆盖 SQLite/PostgreSQL、内部/供应商权限、批量和并发、导出文件；预计 1~2 个开发日。

整体粗估约 10~14 个开发日。

## 7. 回归与验收清单

- 高价值批量链接：多链接并集、带参数链接、无效链接提示、导出条件一致、供应商数据隔离。
- 备注筛选：按钮位置正确、相同备注精确筛选、无备注选项、重置和导出生效；供应商也能看到并筛选、导出本机构范围内的备注。
- 批量备注：覆盖与清空确认、事件轨迹、权限拦截、刷新列表和筛选项。
- 批量改派：批量 ID 全部改派成功、机构名服务端生成、原单条改派和内联派发不回归。
- 只读查重：四个库单选/多选/全库、缺省兼容、表内重复不受影响、两个前端入口行为一致。
- 公共账号池：第 4 个菜单可见性；内部导入自动排除 `quark_authorizations` 已有账号且异常原因精确为「该账号已经存在于【夸克授权库】」；所有供应商可查看池数据并可导出可见字段；供应商申请、重复申请拦截；管理员允许/拒绝；拒绝备注必填；拒绝后可选保留或下架、下架后可恢复上架；审批通过后不存在则生成账号提报、已存在（如原属予安）则改归属为申请机构（如佰乐）且不重复插入；并发审批只有一条成功；SQLite 与 PostgreSQL 建表一致。

## 8. 口径确认记录与剩余可选项

1. 公共账号池拒绝分发后，默认保留账号；管理员通过独立「下架账号」按钮选择是否下架，下架后可恢复上架。
2. 公共账号池审批通过后自动进入「账号提报」；已有账号提报记录时改归属到申请机构，无记录时生成待终审提报记录；不写入「高价值账号」。
3. 供应商可以导出公共账号池名单，但只导出供应商可见字段，不包含其他供应商申请信息及内部审核备注。
4. 公共账号池导入时排除已存在 `quark_authorizations`（夸克授权板块）的账号，异常原因固定为「该账号已经存在于【夸克授权库】」；官方客户授权库 `quark_auth_library` 是否也同步排除，当前按“不包含”处理，如后续需要可追加相同校验。
5. 高价值账号备注对供应商可见，页面展示、备注筛选和供应商导出均包含备注。
6. 剩余可选项：未来的「公共账号池」是否作为只读查重第 5 个可选比对库；本计划先完成现有 4 个数据源分库选择。
