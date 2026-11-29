# 贝壳云图工程与架构约定

## 开始工作

先运行 `git status --short --branch` 和 `git worktree list` 核对目标分支、工作树和用户现有改动。以任务指定分支的代码、路由和迁移账本判断现状。其他分支下线的功能须在目标分支重新核对，保留其工作树中的未提交改动。

## 单项目结构

这是一个单 package 的全栈应用，不使用 monorepo、workspace 协议或子目录 package.json。Node 依赖只声明在根 package.json，根 pnpm-lock.yaml 锁定版本；Go 依赖在 go.mod / go.sum。Node.js 22、pnpm 10.13.1、Go 1.26。

- `src/client`：浏览器界面，入口链为 `src/client/index.html` → `main.tsx` → `app/App.tsx`，创作工作台由 `app/CreatorWorkspaceApp.tsx` 挂载，按 `app / features / shared / store / assets / public / styles` 分工。
- `src/backend`：对外 API、数据库迁移和官方种子。入口在 `cmd/api`，接口按领域放在 `internal`，迁移在 `internal/platform/database/migrate`。`pnpm dev`、`pnpm start` 与 `pnpm db:migrate` 都走这里。需要 Go 1.26。
- `src/shared/contracts`：前后端接口、OpenAPI 与 Zod 契约，不承载业务编排。
- `src/shared/domain`：浏览器安全的业务规则、模型适配、类型与种子。
- `models`：本地模型资源。`builtin` 保存随前端打包的模型与许可证；下载的深度、分割、OCR 权重及模型缓存统一放这里（可用 `BEIKE_MODELS_DIR` 改位置），不提交 Git。Python 依赖环境留在应用数据目录，安装与迁移规则见[本地模型](docs/README.md#local-models)。
- 数据库连接与公共数据访问位于 Go 后端 `internal/platform/database`，schema、迁移与官方种子初始化统一在其 `migrate` 子目录，不保留第二套历史 SQL。运行数据库及 WAL/SHM、素材和常规备份放仓库外的数据目录，默认使用系统应用数据目录，可显式配置 `AZHUO_DATA_DIR` 或 `DATABASE_URL`；仓库根不创建 `database`。历史库整理须有用户明确授权，禁止按忽略状态自动清理。维护规则见[数据库维护](docs/README.md#database)。
- `src/client/public`：无需编译的前端公开资源；`tools/configs`：环境模板和 Vite 等工程配置；`tools/scripts`：工程脚本；`tools/launchers`：Windows PowerShell 启动器实现；`tools/deploy`：部署模板；`tools/build/ui`：自动生成的前端产物。
- 根目录保留 `启动贝壳云图.bat` 和 `启动贝壳云图.command`，分别作为 Windows 与 macOS 双击入口。Windows 入口调用 `tools/launchers` 下的 PowerShell 实现；macOS 实现直接放在根目录，保留可执行权限，不在其他目录保留副本。环境模板位于 `tools/configs/env.example`，本机 `.env` 保留在根目录。

## 依赖与分类

- 别名使用 `@client/*`、`@shared/*`，不再使用 `@beike/*` 包名或 `@server/*` 别名。
- client 与 shared 禁止依赖 backend、Node 原生模块、Prisma、sharp、AWS SDK。
- `src/backend` 不引用 client。`src/shared/**` 不引用 `src/client/**` 或 `src/backend/**`，包括 JSON、CSS 等资源；domain 与 contracts 保持各自独立。
- 对外 HTTP、迁移和官方种子都在 `src/backend`。新接口写到 Go。
- `src/client/shared/**` 不引用 `features`、`store` 或 `app`。由上层通过参数或窄接口提供状态与动作，存量 Store 导入只准减少。
- feature 内的同级子目录禁止形成循环，包含多跳环。按实际需要设置 `components / hooks / api / model / application`。
- feature 的 model 不引用功能 UI/hooks/views；跨功能复用优先下沉最小共享能力，禁止扩充边界豁免。
- 组件分类目录直接存放实现文件，不用仅向上转发的 index.ts 代替实际分类。
- 商品图文、短片和封面从 `features/canvas` 的原生项目进入。带货素材与脚本位于 `features/sales`，图文批次与规则在 Go 和共享层保留 `workshop` 域。新目录沿用实际产品归属和既有领域名。模型网关使用 `gateway`。源码改名时保留已有接口地址、网址参数和持久化标识的兼容性。
- 模型与媒体单向依赖边界：`src/shared/domain/model-registry` 为零上层依赖的只读静态模型注册表与规格层，严禁反向引入其他 `domain` 子域；`src/shared/domain/models` 与 `src/shared/domain/media` 仅单向依赖 `model-registry`，严禁双向互引；`src/client/shared/models` 保持纯模型状态与渠道偏好职责，严禁反向引入 `src/client/shared/prompt-bar` 界面控件。
- 领域内部导出收敛规范：`src/shared/domain/**` 仅对外导出跨模块真实消费的符号；文件内自用符号禁止 `export`；仅同子域兄弟文件使用的符号通过点对点导入共享，禁止经 `index.ts` 或 `export *` 向域外透传；仅供 `*.test.ts` 使用的符号由单测直接从实现文件导入并标注 `/** @internal 仅供单测使用 */`。

## 后端分层与计费

- 运行调用顺序为接入 → 应用用例 → 领域规则/端口 → 基础设施实现；源码依赖使用依赖倒置：基础设施实现消费方定义的端口，领域不导入基础设施。`internal/app` 是具体实现的装配入口。
- 每个业务包按 `*_http.go` → `service/usecase` → `store/repo` 组织。HTTP 校验参数和鉴权，服务编排业务与事务，仓储执行 SQLite 查询。仓储和业务服务不反向依赖 HTTP 层。
- Go 的 `domain` 只包含纯规则、模型和值类型；`application` 通过构造参数接收窄接口，方法接收 `context.Context` 和类型化命令，不接收 HTTP Request/ResponseWriter。接入层负责 DTO 校验、鉴权上下文和兼容响应映射，不执行 SQL、不调用另一个 HTTP handler 来执行业务。
- `src/backend/internal/platform/**` 外的生产 Go 文件禁止同时导入 `net/http` 和 `database/sql` 或 `internal/platform/database/**`。`*_http.go` 也禁止直接导入数据库包。common 只依赖非数据库标准库与同层 common 包。
- 多供应商协议、请求映射和供应商域名判定集中在 `src/backend/internal/gateway`。业务包禁止硬编码供应商 URL。
- 任何扣费或外部生成操作必须先用稳定的 `operationId` 原子领取，再调用供应商，并通过 settlement 记录结算或退款结果。未知结果按原 ID 和回执核对，禁止新建 ID 自动重放。
- 配置在启动时加载和验证，环境变量覆盖显式配置文件；非法端口、URL、时长及枚举不得静默回退。敏感配置不进入浏览器静态数据。可在线编辑的 SMTP、渠道和计费配置继续沿用既有持久化机制。
- 日志使用结构化字段及请求/任务上下文，不记录凭据、完整提示词或媒体正文。统一错误模型与异常边界不得更改已有 HTTP 状态、响应字段、SSE 和 CLI stdout 协议。
- 外部调用必须可取消且有超时；未知的收费提交通过原幂等标识和回执核对，禁止自动重放。结算、退款、检查点等关键写入错误必须可观测。

## 前端分层与跨端真源

- `*.tsx` 视图只负责渲染和事件分发。跨 Store 提交编排置于 feature 的 `application/`，复杂 3D/几何计算和提示词模板拼接置于 `model/` 或 `application/` 的纯函数。
- `model/` 保留纯规则。网络、浏览器存储、下载和遥测属于 `api/`、`application/` 或共享运行适配器。Hook 管理订阅与释放，跨功能规则下沉到最小共享能力。
- 修改 `modelCatalog.json` 编辑 [src/shared/data/modelCatalog.json](src/shared/data/modelCatalog.json)，修改 `textModelCapabilities.json` 编辑 [src/shared/domain/models/textModelCapabilities.json](src/shared/domain/models/textModelCapabilities.json)。`assistantTools.json` 的定义真源是 [src/shared/domain/assistant/tools/defs.ts](src/shared/domain/assistant/tools/defs.ts)。
- 改动真源后运行 `pnpm run sync:shared-data` 生成后端副本和共享快照，再运行 `pnpm run check:shared-data`。禁止单边手改生成副本。

## 文件规模与基线

- 普通生产源码文件最多 **500 物理行**，空行与注释计入。`pnpm run check:architecture-lines` 同时检查存量与新增源码。仅规范路径下的 i18n 本地化字典和自动生成的 `openapi-types.ts` 可超过 500 行。
- [source-size-baseline.json](tools/configs/source-size-baseline.json) 的 `files` 必须保持空对象。超过 500 行按内聚职责拆分。
- [go-http-sql-baseline.json](tools/configs/go-http-sql-baseline.json) 必须保持空集。Go 架构门禁发现任何 HTTP/SQL 混写或非空豁免时直接失败。
- [import-boundary-baseline.json](tools/configs/import-boundary-baseline.json) 按实际源文件和目标文件登记 Store 越界与目录循环边。任何新增违规边均失败，包括已有循环目录之间的新文件边。解耦后同步移除登记。
- PR 门禁与目标分支基准比对，推送检查与推送前基准比对，本地默认与 `HEAD` 比对。禁止抬高基线或用改名替换豁免。核心函数建议不超过 80 行，禁止创建空层、纯转发文件或重复协议实现。

## 接口与生成物

- Go 路由登记在 `src/backend/internal/app/server.go`。在 `src/shared/contracts/openapi.yaml` 描述真实响应和媒体类型，运行 `pnpm openapi:write` 更新路由清单与浏览器类型，再运行 `pnpm check:openapi`。
- 内置助手技能以 `src/shared/domain/assistant/skills/packages` 为源，使用 `pnpm skills:build` 生成目录，`pnpm check:skills` 校验快照。
- HTTP/SQL 混写、Shared → Store 越界、feature 循环及普通生产源码超长的豁免数均须为零。

## 验证与数据保护

- 正式测试保留在仓库内：源码旁的 `*.test.ts`、`*_test.go` 及 `tools/scripts` 中的工程检查和浏览器用例。正式测试依赖的最小样本随测试维护；一次性 QA 数据、截图、报告和临时计划放项目外。`pnpm check` 包含静态检查、单元测试和构建。
- 变更目录时同步启动、构建、部署、检查、文档和路径型配置。
- 每批清理或重构完成后运行编译、Linter 和行为测试。交付运行 `pnpm run check`、`go test ./...` 和 `go test -race ./src/backend/...`。涉及界面的改动用 `pnpm test:browser` 验证，脚本自行构建 UI/API 并使用临时数据。禁止删除有效断言绕过门禁。
- 仅单处使用的小组件、局部 Hook、常量和类型优先保留在使用方。多处复用、需要独立测试、职责或生命周期独立、需明确依赖方向或接近 500 行时，按内聚职责拆分。
- 未使用、文件长度、依赖边界基线只允许收紧。
- 清理候选需沿真实入口核对动态加载、公开资源 URL、旧草稿、命令行、测试和构建工具。保留用户未提交改动、仍有消费者的素材和回归断言。
- 功能界面被替代后，核对真实产品入口并清理废弃界面、专属样式和只验证旧界面的测试；不以测试引用作为继续保留旧实现的依据。`pnpm check:reachability` 要求业务 UI/hooks 及共享运行适配器能从应用入口到达，测试辅助使用 `*.test-support.ts` 且不能进入产品依赖。历史数据兼容单独保留，模型协议在 Go 实际调用链上验证，不保留仅供测试的第二套请求组装器。
- 保护 `.env*`、`.local/`、模型权重、数据库/WAL/SHM、备份和上传素材。用仓库外的全新临时库重放迁移，或在只读快照上核对表结构。表或字段退役须提供清单和人工复核 SQL，发布过的迁移及其校验和必须保留。
- 目录规则见[目录与分层](docs/README.md#layout)，生产运行说明见[服务器部署与排障](docs/README.md#deployment)。

## 文档维护

- 常规文档按主题维护在[项目手册](docs/README.md)中。
- 架构红线以本文件为准，[目录与分层](docs/README.md#layout)记录落地路径。[.cursor/rules/beike-agents.mdc](.cursor/rules/beike-agents.mdc) 引用本文件。部署步骤见[服务器部署与排障](docs/README.md#deployment)，执行模板放 `tools/deploy`。
- 只保留当前产品规则、模型接入与运维说明，不保留过期计划和一次性报告。
- 修改路径与命令时同步更新文档链接、代码引用和检查配置；不将历史报告当作新的架构要求。
