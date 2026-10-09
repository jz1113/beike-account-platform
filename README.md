# 贝壳供应商协作平台（全新编写版）

本项目在 2026-10-06 按用户要求从空目录重新编写。`backend/`、`frontend/`、`scripts/` 是新代码；不依赖、不读取旧 `.local` 数据库或备份。复用了本机已经安装的 Go/PostgreSQL 可执行工具，没有复用旧应用代码。真实业务输入只来自用户提供的 `docs/*.xlsx`。

## 打开系统

- 页面：http://127.0.0.1:5178
- API：127.0.0.1:8088
- **全新数据库**：127.0.0.1:55433；数据目录 `.runtime/postgres`。
- 初始管理员账号：`admin`；随机初始密码在 `.runtime/登录信息.txt`。
- 启动：`python3 scripts/start.py`。首次新环境先安装前端依赖；此电脑已经安装完成。
- 修改密码：页面右上角「修改密码」。修改后重新登录。
- 本机进程不是开机自启服务。

## 已实现的一期范围

1. 登录、退出、修改密码、停用账号、会话撤销和登录失败限流。
2. 机构创建/编辑/停用；群组创建；用户创建/编辑/停用、角色与导入开关。
3. 角色只有三种（数据库有约束）：**高级管理员**（`SUPER_ADMIN`，贝壳侧，管理全部机构、审核、分发与评级修正）、**机构管理员**（`ORG_ADMIN`，管理本机构用户）、**普通用户**（`OPERATOR`）。供应商业务数据按用户要求默认「本机构可见」，不是仅本人可见。
4. 历史 Excel 全量/增量导入，后台持久任务、原文件 SHA-256 校验、原始行留存、失败重试、批次对账。
5. 供应商六列模板提报，基础校验、机构数据隔离与可下载驳回原因。新账号通过导入校验后，ID 和规范主页会立即加入共享查重库，跨机构重复提报也会拦截；终审驳回会释放该账号自动登记的键。
6. 贝壳导出前按平台内 **ID 或规范主页任一命中** 判重，重复状态直接更新来源机构的同一条记录。已在导入时登记的账号会忽略自身查重键。无跨库复制过程。
7. 按原客户模板输出四列 XLSX；ID 写入文本。导出可自动或手动确认，未确认时仍占用查重键，避免二次交付。
8. 各机构及全局数据看板，导入任务、账号分页列表、操作日志、无法导出明细。

10. **客户评级人工修正**：客户评级表可能给错等级，高级管理员可在「数据看板 → 明细」和「导入账号」卡片上对**已分发**账号修改客户审核状态（审核通过/审核不通过）与账号等级（S/A/B/C/D，通过时可留空），必须填写修正原因，驳回时必填不通过原因；每次修改写入 `account_customer_edits` 并可查看历史。重新上传评级表时，若与人工修正过的账号冲突，会列出冲突账号由管理员逐个确认是否覆盖，未勾选的保留人工结果。接口：`PUT /api/accounts/{id}/customer-rating`、`GET /api/accounts/{id}/customer-rating/history`。

9. **账号数据分发**：高级管理员可上传客户评级 Excel（16–17 列，标黄字段为重点数据），系统按主页链接 → 平台+ID → 平台+昵称三级规则与库内账号对准，按机构筛选并导出带黄色表头标记的分发表。开发环境可载入 `backend/testdata/distribution/` 样例；生产默认禁用样例接口（`DISTRIBUTION_SAMPLES=0`）。

## 技术选型与性能

后端为 **Go 标准库 HTTP + pgx + Excelize**；没有为简单的一期额外引入 Gin。前端为 **Vue 3 + TypeScript + Element Plus + Vite**。存储为 PostgreSQL，模块化单体内运行独立后台任务循环，后续可拆 Worker 进程。

13 万行适合关系数据库索引，不需要微服务或分库分表。Excelize 逐行读取，COPY 写入临时表后集合化入库；历史唯一键为 `(platform, kind, key)`。页面只拉取分页数据。历史入库和导出共用 PostgreSQL 事务锁，保证并发查重、占用、状态与文件快照一致。源数据与最终文件均留存。

本机实际 `docs/历史查重表.xlsx` 首次导入结果：

- 输入 139,011 行；有效 136,891；文件内重复 1,565；异常 555。
- 对账：136,891 + 1,565 + 555 = 139,011。
- 新增唯一查重键 259,173（一个账号可有 ID 和 URL 两个键，因此键数不等于账号数）。
- 单次本机上传至入库完成约 5.12 秒。此为本机样本结果，不是生产并发性能承诺。
- 异常不会猜测修复；保留原始内容及原因，可在「导入任务 → 异常下载」下载。

同文件同机构同类型幂等，重复上传返回同批次。历史导入用一个事务提交，失败全部回滚。当前单批历史最多 300,000 行、供应商最多 10,000 行、导出最多 5,000 条；多批导出继续处理剩余待导出记录。

## 当前业务规则

按用户确认，粉丝门槛默认 **0（无限制）**，粉丝量允许为空，作品数不必填。管理员可配置之后的最低粉丝量。`48W`、`1.2万` 可精确换算为人数；无单位小数不擅自乘一万。

昵称、ID、完整主页为供应商必填项。昵称没有禁用词和业务长度限制。仅为数据库安全设置单元格 8,000 字节、ID 128 字节上限。数字 ID 超过 Excel 15 位可靠精度、科学计数法或小数形式会拒绝；文本长 ID 和前导零原样保留。

支持抖音 `/user/` 与小红书 `/user/profile/` 的 HTTPS 完整主页；短链接不自动访问或猜测。规范键统一 www 域名、去末尾斜杠、查询参数与 fragment；路径大小写和 ID 大小写保持。历史 ID 可单独存在；填写了错误主页时该行标记异常。

提报日期如 `4.27` 保留原始单元格文本，不推断年份；当前指标按系统入库时间。后续若需按提报日期统计，应先确定日期规则。

## 数据正确性与权限

- 密码使用 bcrypt；随机会话只保存 SHA-256，HttpOnly / SameSite Cookie，写接口 CSRF 与 Origin 验证。
- API 使用非 owner 数据库角色，业务表 RLS 强制机构隔离；所有业务查询在带事务级机构上下文的事务里执行。
- 前端菜单隐藏只是交互，权限也在后端检查。供应商不能自行传入其他机构 ID 改变数据归属。
- 原文件、源行、账号、导出批次分别有稳定主键；复合外键约束源行和账号所属机构一致。
- 操作日志记录机构、群组、用户权限、规则、导入、导出与确认变更。
- 测试数据库与工作数据库隔离。原 `docs` 工作簿未被改写。

## 验证与开发

```sh
python3 scripts/run.py test
.dev-tools/go/bin/go -C backend vet ./...
.dev-tools/go/bin/go -C backend build -o ../.runtime/beike ./cmd/server
# 隔离 HTTP 回归，需要 Python openpyxl
/Users/huayuzulin/.cache/codex-runtimes/codex-primary-runtime/dependencies/python/bin/python3 scripts/verify.py
# 前端：build 依次执行 prettier --check、vue-tsc、vite build
cd frontend
pnpm build
pnpm format   # 自动格式化
```

验证包括基础解析、单位换算、长 ID/公式防错，以及 161 项真实 HTTP 回归（含评级人工修正、冲突确认、越权与伪造 ID）：机构隔离、越权拒绝、上传幂等、导出双键查重、跨供应商重复、四列导出保真、手动登记、异常明细、看板和撤权/CSRF。结果在 `.runtime/verification/results.json`。

### 代码结构

后端（`backend/`，Go module `beike`）：

- `cmd/server/main.go`：路由装配、安全中间件（Origin、body 限制）、启动入口。
- `internal/platform/`：数据库连接/事务/RLS、HTTP 响应工具、用户与角色、北京时间、中间件、初始化与迁移执行。
- `internal/auth`、`internal/org`（机构/群组/用户/设置/日志）、`internal/importjob`（导入与后台 Worker）、`internal/delivery`（看板/账号/查重/导出）、`internal/review`（终审）、`internal/distribution`（评级分发、冲突确认、人工修正）。
- `migrations/`：版本化 SQL（`0001_baseline.sql` 基线、`0002_customer_rating.sql` 评级修正）。启动时按序执行并记录在 `schema_migrations`，**之后改表只能新增编号文件，不要改已发布的文件**。

前端（`frontend/src/`）：

- `App.vue`：登录/导航/轮询/导入弹窗等工作台壳层；`views/`：各页面（看板、账号、管理、个人中心、导入批次、导入上传、历史记录、导出、设置、日志、审核日志、终审 `ReviewPanel`），多数自带取数并暴露 `refresh`；`components/`：可复用组件与弹窗；`composables/`：取数/防重复提交/看板指标；`utils/`、`constants/`、`types/`：纯函数、常量、类型。
- `plugins/element.ts`：Element Plus 按需注册。**新增组件必须在这里登记，且禁止 `from 'element-plus'`**，否则整库会被打进包里。
- `styles/`：按层叠顺序拆分的样式，`index.css` 决定导入顺序，后面的文件覆盖前面的。

### 目录说明

- `.runtime/`：本机运行数据（数据库、日志、登录信息、发布包），不入库。
- `.dev-tools/`：本机 Go 与 PostgreSQL 工具，不入库。
- `.local/`：旧版本地应用与备份，仅留存，新代码不读取。
- `.design-work/`：设计稿与原型素材，不参与构建。
- `scripts/archive/`：一次性历史导入脚本，已不属于日常流程，仅留作参考。
- `docs/`：用户提供的真实业务工作簿（已在 `.gitignore`，不入库）。

当前为可运行本机第一版。生产部署还需要 HTTPS/Secure Cookie、数据库备份恢复演练、对象存储、文件保留策略及多用户负载测试。表结构已采用版本化迁移（`backend/migrations/`），后续改表新增迁移文件即可。代码不自动恢复旧备份。

参考：[Go Admin 权限后台](https://github.com/go-admin-team/go-admin)、[Excelize 流式读取](https://xuri.me/excelize/en/sheet.html)、[Excelize 流式输出](https://xuri.me/excelize/en/stream.html)。只参考功能分层，未复制其项目或旧本地应用。

## 香港服务器独立部署（2026-10-07）

生产部署及服务、数据目录、备份和域名迁移说明见 [deploy/部署说明.md](deploy/部署说明.md)。服务器版本通过 `ALLOWED_ORIGINS` 配置访问来源、`SESSION_COOKIE_NAME` 隔离登录 Cookie、`COOKIE_SECURE` 配置 HTTPS Cookie。首次启动默认仅建立管理员及贝壳机构；示例机构仅在 `SEED_SAMPLE_ORGS=true` 时生成，回归测试显式开启。生产地址当前使用 HTTP IP 端口入口，域名 HTTPS 和异地备份仍待后续配置。
