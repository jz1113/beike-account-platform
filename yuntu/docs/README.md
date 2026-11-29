# 贝壳云图项目手册

## 文档导航

本手册收录当前产品规则、模型接入与运维说明。安装、启动和统一命令见 [项目首页](../README.md)，工程约束见 [工程约定](../AGENTS.md)。

### 工程与运维

- [目录与分层](#layout)：源码归属、依赖方向、新功能接入与检查。
- [数据库维护](#database)：运行库选择、迁移、一致性备份与恢复。
- [部署与排障](#deployment)：首次部署、代码升级、健康检查、日志与回退。

### 产品流程

- [商品图片采集](#product-collection)：图片分类、SKU、缓存与收费刷新。
- [电商图文](#workshop-reference-generation)：当前画布输入、类目技能学习、历史批次与素材保护。
- [商品封面](#poster)：当前单张与批量画布、PNG 导出、任务恢复及历史数据保留。
- [无限画布](#canvas)：节点参考、项目与素材、对话助手、视频复刻和任务恢复。
- [画布远程 MCP](#canvas-mcp)：WorkBuddy / Codex 远程创建与更新画布草稿。
- [商品短片与电商视频素材](#video-sales)：原生短片画布、人物与场景、历史脚本与素材。
- [助手执行机制](#assistant-runtime)：工具、技能、上下文、执行预算与回执。
- [Agent 技能包维护](#skills)：存放位置、文件导入导出、执行正文与按需读取。

### 模型接入

- [模型官方 API 接入与配置](#models)：Base URL、协议、模型 ID、官方资料、参数和任务恢复。
- [本地模型目录与安装](#local-models)：深度、分割、OCR 与人脸模型的统一存放、旧缓存迁入和独立部署。

### 维护方式

每个主题在对应章节维护一份完整规则，其他章节通过链接引用。源码路径、默认值、接口与参数以文中列出的代码真源为准；外部资料链接不代表渠道已经完成在线验收。正式测试保留在源码旁，临时计划、截图和一次性验证报告放在项目外。

调整手册路径或章节锚点时，同步更新目录、项目首页、章节互链及代码中的文档标识。历史实现从 Git 查询，不为已完成迁移保留第二套操作说明。

<a id="layout"></a>

## 目录与分层

本项目是 **React 前端 + Go 后端 + SQLite** 的单 package、单 Go module 应用：
- **浏览器端（`src/client`）**：只负责界面、交互与本地状态，不直接访问数据库或持有上游模型密钥。
- **服务端（`src/backend`）**：负责 HTTP API、模型网关调用、任务编排、SQLite 迁移与文件存储。
- **共享层（`src/shared`）**：前后端共用的接口契约（`contracts`）、浏览器安全的纯业务规则（`domain`）与官方种子数据（`data`）。

### 产品功能与代码位置对照

前端功能位于 `src/client/features`，后端领域包位于 `src/backend/internal`。

| 产品功能 | 前端目录 | 后端包 | 说明 |
| --- | --- | --- | --- |
| 首页 | `features/home` | `catalog` | 灵感作品、创作工具入口 |
| 平台管理与计费 | `features/admin` | `auth`、`relay`、`system` | 管理员鉴权、渠道、模型价格、平台密钥与结算 |
| 登录与注册 | `features/auth` | `auth` | 账号表单、登录页面与门户展示 |
| AI 生成 | `features/generate` | `generate` | 独立生图、视频与 Agent 生成任务 |
| 无限画布 | `features/canvas` | `canvas`、`generate`、`catalog` | 原生节点画布与自由创作 |
| 电商图文 | `features/canvas`（`nativeCommerce: workshop`） | `generate`、`catalog`、`platform/database/learning` | 原生场景图与文案；后台学习和历史批次另行保留，见 [电商图文](#workshop-reference-generation) |
| 封面 | `features/canvas`（`nativeCommerce: poster`） | `generate` | 画布通过通用文本与生图链路制作，见 [商品封面](#poster) |
| 电商视频 | `features/canvas`（`nativeCommerce: sales`）、`features/sales` | `generate`、`sales`、`catalog` | 原生短片画布、带货资产与脚本，见 [商品短片与电商视频素材](#video-sales) |
| 资产库 / 素材库 | `app/media-library`、`features/assets`、`features/sales` | `assets`（文件存储）、`library`（图组/查重/反推）、`catalog`、`sales` | 侧栏「资产库」与画布「素材库」共用同一套索引 |
| AI 助手 | `features/assistant` | `assistant` | 回合、工具、记忆与沙箱，见 [助手执行机制](#assistant-runtime) |
| 技能 | `features/skills`、`shared/skills` | `catalog`、`platform/database` | 工作台页面与导航位于 `features/skills`，跨功能卡片与详情弹窗位于 `shared/skills`，见 [Agent 技能库与上游来源](#skills) |
| 设置 | `features/settings` | `system` | 模型渠道、模态配置、存储、外观与用量 |

> **历史兼容说明**：电商图文、封面、电商视频的原独立工作台已移除，统一从画布项目进入（`createNativeCommerceProject`）。画布只打开原生编辑器。PPT 没有当前产品入口。历史迁移与已保存的人物素材保留。源码目录改名时，浏览器 URL 参数、HTTP 接口地址、草稿存储键与数据库标识保持原有兼容形式。

---

### 一级目录归属

| 位置 | 职责 |
| --- | --- |
| `src/client` | React 浏览器界面、交互、全局状态与公开静态资源 |
| `src/backend` | Go API、业务编排、数据库访问、运行时迁移与官方种子 |
| `src/shared/contracts` | Zod DTO、请求响应校验与 `openapi.yaml` |
| `src/shared/domain` | 浏览器安全的纯规则、模型适配、提示词与业务类型 |
| `src/shared/data` | 前后端共用的 JSON 数据与官方种子 |
| `models` | 本地模型资源：`builtin` 为随前端构建的小型模型，深度/分割/OCR 权重和缓存按用途集中管理；可用 `BEIKE_MODELS_DIR` 指定外部权重目录，见 [本地模型](#local-models) |
| `tools/configs` | 环境模板（`env.example`）、Vite、TypeScript、Vitest、ESLint、依赖边界与质量基线 |
| `tools/scripts` | `common` 工具链查找与本地模型目录管理、`web` 构建/启动/清理、`quality` 门禁检查、`depth` 深度推理、`ocr` 文字识别、`db-maintenance` 数据维护 |
| `tools/launchers` | Windows PowerShell 启动器实现（由根目录 `启动贝壳云图.bat` 调用；macOS 直接使用根目录 `启动贝壳云图.command`） |
| `tools/extensions/openai-balance` | 本机 Chrome 的 OpenAI 余额扩展，安装和使用见 [服务器部署与排障](#deployment-本机-chrome-同步-openai-余额) |
| `tools/deploy` | systemd 服务、Nginx 反向代理模板与服务器安装脚本（见 [服务器部署与排障](#deployment)） |
| `tools/build` | 自动生成的后端可执行文件 `beike-api` 和前端产物 `ui/` |
| `docs` | 项目手册 `docs/README.md`，按章节收录架构、产品规则、模型接入与运维说明 |

运行数据库及 WAL/SHM、素材 `storage` 和常规备份 `database-backups` 放仓库外的系统应用数据目录或显式配置的数据目录；仓库根不创建 `database`。数据库源码与运行数据的具体位置见 [数据库目录与维护](#database-目录规划)。

根目录的业务目录为 `src`、`models`、`tools`、`docs`，依赖统一安装到 `node_modules`。根文件仅保留 `package.json`、`pnpm-lock.yaml`、`go.mod`、`go.sum`、`tsconfig.json`、`README.md`、`AGENTS.md`、本机 `.env` 及两个双击启动器。`.local` 保存本机进程记录、端口缓存与临时备份，不存放源码。模型权重不属于构建缓存，常规清理不得删除；Python 环境保留在仓库外的应用数据目录。

---

### 浏览器端（`src/client`）

```text
src/client/
  index.html                 HTML 入口
  main.tsx                   React 启动入口（调用 store/bootstrap.ts 初始化）
  app/                       应用外壳、路由、侧边栏导航与全局交互
    lightbox/                全局灯箱、媒体详情、智能编辑、多角度与扩图
    media-library/           全局与画布共用的媒体/资产库视图
    context-menu/            全局右键菜单
  features/<功能>/           各业务功能模块（互不直接引用）
    components/              业务组件（组件较多时按子目录归组）
    hooks/                   React 状态、订阅与流程组合
    api/                     当前功能专属 HTTP 请求
    model/                   纯业务规则、转换与类型（禁止反向引用 UI/hooks）
    application/             按需编排跨 Store 提交和用例
  shared/                    跨功能复用的浏览器能力
  store/                     全局 Zustand 状态切片与持久化
  assets/                    随 Vite 打包的静态资源
  public/                    按原路径提供的公开资源（如 /app_logo.png、/inspirations/）
  styles/                    全局样式
```

#### 功能内部组件归组

路径相对于 `src/client/features/<功能>/components`。分类目录直接放实现文件，不用仅做转发的 `index.ts`。

| 功能 | 子目录 | 内容 |
| --- | --- | --- |
| `assets` | `material` | 素材库视图、素材卡片及卡片预览 |
| `settings` | `providers` / `models` / `modality` | 自定义服务商 / 模型目录、报价与回退顺序 / 模态家族与同步 |
| `settings` | `storage` / `creator` / `appearance` | 存储配置 / 创作档案 / 主题与语言 |
| `canvas` | `editor` / `nodes` / `tools` / `projects` | 画布编辑器与连线 / 各类画布节点 / 打光、拆图、导入与模型选择 / 项目列表 |
| `canvas` | `prompt` / `stage` / `video` | 提示词输入 / 舞台 / 视频与分镜 |
| `canvas` | `cover` | 封面版式预览与质检组件 |
| `assistant` | `message` / `panels` / `document` / `skill` | 对话消息 / 会话面板 / 文档 / 技能 |

#### 浏览器共享能力（`src/client/shared`）

- `shared/api`：统一鉴权请求与缓存。文本和视觉模型请求通过 `modelRequests.ts` 显式准备路由与回退顺序，生成任务的提交、中止、恢复与深度推理在 `shared/api/generation`。
- `shared/ui`、`shared/icons`、`shared/hooks`：跨功能通用组件、图标与 hook（含 `markdown` 渲染、`model-picker`、`studio` 外壳）。
- `shared/media`：下载、缓存、裁切、缩放与媒体处理；`shared/media/widgets` 放封面、文件夹和背景组件。
- `shared/agent`：助手回合事件、素材映射、编辑草稿、提交回执与并发偏好，供 `assistant` 和 `generate` 共用。
- `shared/modals`：跨功能弹窗与工具，包括全局灯箱和画布图片工具共用的生成参数工具栏。
- `shared/models`、`shared/workspace`、`shared/i18n`、`shared/utils`、`shared/home-publish`：模型渠道筛选、画布工作区归档与暂存、多语言、通用工具与首页发布辅助。
- `shared/skills`：跨功能共用的技能卡片、详情与创建弹窗；`shared/prompt-bar`：跨功能提示词输入栏。

---

### Go 后端（`src/backend`）

`src/backend/cmd/api` 是唯一进程入口。`pnpm dev`、`pnpm start`、双击启动器与数据库维护命令均走同一套 Go API 与迁移链。

素材查重、共享素材、视频任务绑定、内存清理和媒体审查仍有已登记的 HTTP 接口。退役前应核对外部集成和运维调用方。方法与路径见 [OpenAPI 契约](../src/shared/contracts/openapi.yaml)。

| 领域包 | 职责 |
| --- | --- |
| `internal/app` | 进程启动与退出、定时维护、路由装配、鉴权中间件与前端静态资源托管 |
| `internal/config` / `internal/httpx` | 进程环境变量配置 / HTTP 响应、工作区上下文与公共请求工具 |
| `internal/system` | 系统设置、网关与模型目录、报价、深度环境检查与存储管理 |
| `internal/auth`、`internal/relay` | 登录、权限和工作区，模型渠道、算力与结算 |
| `internal/canvas` | 画布草稿读写与远程 MCP 连接器接口 |
| `internal/catalog` | 类目、商品、风格、技能和类目学习观察（`category_skill_*`）；`collection` 为采集服务，供商品接口和助手共用 |
| `internal/assets` | 本地/对象存储上传、生图任务落盘与素材生命周期 |
| `internal/library` | 素材库、图组、查重与反推队列 |
| `internal/generate` | 图像、视频、分析、文案、语音与画布任务编排；子包 `application`（生成任务和任务记录查询）、`depth`（深度推理）、`export`（ZIP 导出） |
| `internal/sales` | 参考脚本、商品资料和素材管理 |
| `internal/assistant` | 助手回合、记忆、沙箱、工具与运行时；子包 `extract`（文档抽取）、`sessions`（会话读写） |
| `internal/gateway` | 上游模型协议适配：`video_submit.go`、`text_*.go`、`model_call.go`（HTTP 调用、端点提交、网关 URL 与 usage 规范化）；详见 [模型官方 API 接入与配置](#models) |
| `internal/platform/database` | SQLite 连接（`OpenRequired`）、迁移与种子（`migrate`），以及按领域拆分的数据访问（`assistant`、`auth`、`catalog`、`generate`、`learning`、`library`、`relay`、`sales`、`workshop`）。商品采集的缓存与工作区商品写入由 `catalog` 仓储实现 |
| `internal/platform/{media,mediasign,network,storage,submission}` | 媒体转换与代理缓存、读取签名、出站网络、本地与对象存储、提交幂等回执 |

同目录 Go 文件共享包内未导出类型，按文件前缀区分职责（如 `generate/image_*.go`、`generate/video_*.go`、`gateway/text_*.go`）。拆分子包须先具备独立职责和稳定依赖，不为单纯减少文件数而拆包。

图文和带货任务记录共用 `generate/application` 的筛选和分页用例，由 `platform/database/generate` 读取 SQLite。商品内建类目和命名由 `catalog/domain` 定义，媒体临时审核清单由 `platform/storage` 写入。

`src/shared/contracts/openapi.yaml` 与 Go 路由同步，记录请求和响应的媒体类型、参数及字段。浏览器的 `apiRequest` 可使用生成的 JSON 请求类型，也支持 FormData 和二进制请求体。通用传输负责应用鉴权，模型入口通过 `modelRequests.ts` 附加渠道设置。上传、轮询、流式连接和邮件验证码的超时可在环境模板中分别配置。

Go 服务启动时按环境变量、显式 JSON 配置文件、缺省值的顺序解析配置。启动日志只记录显式配置项的名称和来源。请求及后台任务共用启动时解析的媒体目录，对象存储的工作区设置仍可在线覆盖服务器默认值。

---

### 共享层与依赖边界

```mermaid
flowchart TD
  App["client/app"] --> Features["client/features/*"]
  App --> CShared["client/shared"]
  App --> Store["client/store"]
  Features --> CShared
  Features --> Store
  Features --> Contracts["shared/contracts"]
  Features --> Domain["shared/domain"]
  CShared --> Contracts
  CShared --> Domain
  Backend["backend/internal/*"] -.OpenAPI / 共享 JSON.-> Contracts & Data["shared/data"]
```

| 模块 | 允许依赖的内部模块 | 禁止事项 |
| --- | --- | --- |
| `client/app` | `features/*`、`client/shared`、`store`、`shared/*` | — |
| `client/features/<功能>` | 本功能、`client/shared`、`store`、`shared/contracts`、`shared/domain` | 禁止跨 feature 直接引用和同一 feature 内的子目录循环 |
| `client/features/*/model` | 本功能 `model`、`client/shared`、`shared/*` | 禁止反向引用功能 `components`、`hooks` 或页面 |
| `client/shared` | `client/shared`、`shared/*` | 禁止反向引用 `features`、`store` 或 `app` |
| `shared/contracts` | 仅自身与 Zod | 不承载业务编排，不依赖 `domain`、`client`、`backend` |
| `shared/domain` | 仅自身（子目录：`assistant / assets / collection / core / media / model-registry / models / prompts / sales / skills / workshop`） | 禁止依赖 `contracts`、React、Node、Prisma、sharp、AWS SDK、`client` 或 `backend` |
| `backend` | Go 内部包及嵌入的共享 JSON 副本 | 禁止引用 `client` |

- **模型请求**。前端通过 `modelFetch` 或 `prepareTextRequest` 显式准备文本与多模态请求。各调用入口声明是否使用本地降级顺序和助手附件校验。Go 的 `gateway` 负责供应商请求、端点和响应解析，业务层负责工作区归属、任务回执及结算。

- **共享数据同步**。`src/shared/data` 保存官方种子与主机规则。修改 `data/modelCatalog.json`、`domain/models/textModelCapabilities.json` 或 `domain/assistant/tools/defs.ts` 的真源后，运行 `pnpm run sync:shared-data` 生成跨端快照，再用 `pnpm run check:shared-data` 核验。两个命令都只读校验 `officialMasterRecipes.json`，该文件由 `pnpm seed:export` 更新。
- **技能包构建**：Agent 技能文件包位于 `src/shared/domain/assistant/skills/packages/<skill-id>/`（主文件 `SKILL.md`），通过 `pnpm skills:build` 生成浏览器安全目录，由 `pnpm check:skills` 校验一致性（见 [Agent 技能库与上游来源](#skills)）。

---

### 新功能接入与质量门禁

#### 新功能接入步骤

1. 在 `src/shared/contracts` 定义请求响应契约，在 `src/shared/domain` 定义需复用的纯规则。
2. 在现有 Go 领域包实现接口、数据访问和必要迁移；仅在职责独立时新增领域包。
3. 在 `src/backend/internal/app/server.go` 装配路由与中间件，在 `src/shared/contracts/openapi.yaml` 写入实际状态码、返回结构和媒体类型，再执行 `pnpm openapi:write` 同步 `src/client/shared/api/openapi-types.ts`。
4. 在 `src/client/features/<功能>` 按需建立页面和 `components / hooks / api / model`。
5. 在 `src/client/store/appView.ts`、`src/client/app/routes.ts`、`AppSidebar.tsx` 与 `CreatorWorkspaceApp.tsx` 登记创作导航与页面挂载。门户、鉴权与后台壳层由 `App.tsx` 选择；更新相关产品文档后运行 `pnpm check`。

#### 质量门禁（`pnpm check`）

- **结构与边界**：`check:root-layout` 校验根目录布局，`check:structure` 校验依赖声明，`lint:boundaries` 校验跨层引用和 Feature 目录循环，`check:reachability` 校验文件环和真实入口。Go 架构检查覆盖非 platform 生产 Go 文件的 HTTP/SQL 导入。
- **代码规模与防散乱**：`check:architecture-lines` 对存量与新增生产源码统一执行 **500 物理行**硬上限。规范路径下的 i18n 字典和生成的 `openapi-types.ts` 可超过上限。普通生产源码豁免基线必须保持为空。
  - **新建文件条件**：被多处复用、承担可独立测试的纯逻辑、职责或状态生命周期独立、需明确依赖方向，或所在文件将超过 500 行。
  - 只服务单个文件的小组件、局部 hook、常量和类型优先写在使用方文件内；不新建仅做转发（`export … from`）的文件，也不把多段逻辑压进超长单行。
- **基线只允许收紧**：未使用导出（`lint:unused`）、显式 any（`lint:explicit-any`）、文件长度（`lint:max-lines`）和依赖边界基线只允许缩小。
- **检查复用**：完整 `pnpm check` 通过 `lint:all` 一次执行 ESLint 并应用原有 unused/any/行数基线；`lint:gate` 使用相同检查，避免遗漏警告级别的基线违规。`check:reachability` 一次生成依赖图并检查依赖规则及真实入口；各单项命令继续可独立执行，规则与基线上限保持不变。
- **数据保护**：`.env*`、`.local`、数据库及 WAL/SHM、备份、上传素材、迁移与种子具有运行与恢复用途，严禁按忽略状态或引用次数删除。

---

### 运行、构建与状态约定

- **构建与启动**：`pnpm dev` 同时启动 Go API 与 Vite，`pnpm dev:ui` 仅启动 Vite；`pnpm build` 输出前端至 `tools/build/ui`、后端至 `tools/build/beike-api`；`pnpm start` 仅运行已构建产物。Go 工具链查找集中在 `tools/scripts/common/go-toolchain.mjs`；API 构建通过 `tools/scripts/web/go-build.mjs` 优先使用本机模块缓存。
- **进程与隔离模式**：日常与隔离模式端口/进程分别记录在 `.local/api-port`、`.local/web-processes.json` 与 `.local/isolated-*`，只按匹配的 PID、启动时间、目录与配置停止进程。设置 `BEIKE_ISOLATED_DEV=1`（及独立 `AZHUO_DATA_DIR`）可启动隔离开发模式（UI 端口 5174）。
- **清理命令**：`pnpm clean`（仅 `tools/build/ui`）、`pnpm clean:build`（完整 `tools/build`）、`pnpm clean:cache`（Vite/Vitest 缓存）、`pnpm clean:all`（构建产物 + `node_modules`）。
- **前端初始化与导航**：`main.tsx` 在首次渲染前调用 `store/bootstrap.ts` 的 `bootstrapAppStore`（支持 `ready / dispose` 与 HMR 释放）。主导航提供创作入口、画布、技能和素材库，生成记录与素材共用资产工作区；侧边栏对话列表仅展示含 Agent 任务的非画布会话。
- **语言加载**：中文词库提供基础界面，英文、日文、韩文按需下载；启动时先恢复已保存语言再首次渲染。切换成功后才更新当前语言与本地偏好；下载失败保留原语言，快速连续切换以最后一次选择为准。可选资源加载失败由调用方提示，不全局强制刷新；页面模块的版本失效恢复由 `lazyWithRetry` 统一处理。
- **设置与助手职责**：设置渠道配置与持久化位于 `features/settings/model/apiProviders.ts`，连通测试 HTTP 请求位于 `features/settings/api/providerConnection.ts`。助手名称、标题等展示规则位于 `features/assistant/model/assistantPresentation.ts`；弹窗 Hook 和媒体引用直接使用共享实现。
- **素材库与首页展示一致性**：素材库平铺列表、项目计数与项目详情共用同一套合并与来源筛选规则（画布封面、空项目占位与文字备注不计入素材；“我上传的”仅展示带独立上传标记的记录；服务端确认删除后才移除本地项目）。首页作品支持配置 `thumbnail`（`pnpm media:thumbnails` 生成），按预设比例分页追加，隐藏首页时暂停媒体预览。
- **任务幂等与恢复**：生成任务读写统一携带工作区和媒体类型；生图幂等标识通过单条 SQLite 写入原子领取，进行中、未知或失败均复用原回执，不因刷新或重启重复提交付费调用（详见 [数据库目录与维护](#database) 与[画布任务与重试](#canvas-任务与重试)）。
- **媒体代理缓存与内存清理**：`platform/media/cache.go` 最多缓存 128MiB / 256 键 / 15 分钟 TTL（LRU 淘汰，单键合并抓取，最多 8 并发）。内存清理接口清除该代理缓存并尝试 WAL 检查点；`runtimeSys`（及兼容别名 `rss`）表示 Go 运行时保留内存。

<a id="database"></a>

## 数据库目录与维护

<a id="database-目录规划"></a>

### 目录规划

数据库相关内容按以下位置组织。仓库根不创建 `database` 目录，也不存放运行数据库或历史备份。

| 位置 | 用途 |
| --- | --- |
| `src/backend/internal/platform/database` | SQLite 连接、公共 SQL 工具与数据访问 |
| `src/backend/internal/platform/database/{assistant,auth,catalog,generate,learning,library,relay,sales,workshop}` | 按领域组织的数据访问 |
| `src/backend/internal/platform/database/migrate` | 版本登记、迁移执行、官方种子初始化与迁移前快照 |
| `src/backend/internal/platform/database/migrate/sources` | 嵌入的 schema 与版本化 SQL 源文件 |
| `src/shared/data` | 前后端共享的官方 JSON 种子 |
| `tools/scripts/db-maintenance` | 备份、验证、迁移入口与种子导出工具 |
| 系统应用数据目录或显式配置的仓库外数据目录 | 实际数据库、WAL/SHM、素材与常规备份 |

运行数据目录中的数据库相关位置如下；文件按实际运行需要创建，不预建空目录：

```text
<应用数据目录>/
├── azhuo.db                 当前运行数据库
├── azhuo.db-wal             SQLite 写前日志
├── azhuo.db-shm             SQLite 共享内存
├── database-backups/        自动迁移快照与 db:backup 一致性备份
├── channel-secrets/         上游 API Key 与系统令牌的独立加密凭据库
├── storage/                 上传素材与生成文件
└── development/             隔离开发的独立数据目录
    ├── azhuo.db
    ├── database-backups/
    └── storage/
```

日常启动沿用已有应用数据目录中的 `azhuo.db`。隔离开发默认使用其下的 `development`，也可显式指定另一个独立数据目录。数据库文件名和现有数据位置保持兼容；目录检查不移动或清理运行数据。

### 文件归属

新生成的图片在任务成功后尝试保存原始图片文件。内嵌图片和可读取的受信 HTTPS 图源归档到 `storage/<工作区>/azhuo/generated/images/`，成功后由 `ImageTask.resultUrl` 引用工作区文件。归档失败时保留原回执。备份生成历史需要同时备份数据库和对应素材目录。

`20261116_02_channel_balance_precision` 为 `RelayChannel` 追加 `balanceCostRemainderMicros`，保存尚不足一分的已结算成本（0—9999 微元，1 元 = 1,000,000 微元）。已有余额原值保留；结算在同一事务内累积余数、扣减整数分并写日志，重复结算不会重复扣款。充值与普通渠道编辑保留余数，手动调整绝对余额时清零余数，余额耗尽时也清零。对外余额仍以分返回。

渠道编辑未提交 `balanceRaw` 或 `balanceCnyCents` 时，各自保留数据库当前值；明确提交 `0` 可清零该项余额。保留和修改余额在同一条更新语句中执行，避免普通配置保存覆盖同时发生的充值或结算。人民币充值金额四舍五入到分后累加，避免浮点截断少记一分。

异步预扣恢复按认证用户查询原任务；同时提供提交标识和上游任务号时，两者必须匹配。上游任务号只在供应商账户内有意义，多个预扣记录同号且缺少足以区分的身份时不选择其中一条，也不按创建时间猜测渠道。

图片、视频、语音及带货视频拆解提交渠道前，系统按原预扣记录本次派发。超时、断线或暂缺上游任务号时继续冻结。收到确定结果后，后台按原预扣补写账务；这一过程只读原回执，不会再次调用模型。语音渠道已经返回有效音频时按已生成结算，本地没有保存成品会在原任务留下交付失败记录。

需要人工核对时，在管理后台的「API 调用日志」找到原预扣，选择「核对上游」，核实供应商账单或正式回执后，填写凭据类型、公开编号及结论。系统保存审核人与证据编号。同一预扣只结算或退回一次。升级前已冻结且缺少派发证据的历史记录继续待核对，确认成功时须有可识别的原模型及实际计量。

`20261105_01_generation_submissions` 新增 `GenerationSubmission`，以工作区、阶段和操作标识建立唯一约束，保存输入摘要和最终响应。原始密钥不进入回执输入摘要；渠道凭证仅参与不可逆摘要。模型调用前必须成功领取回执，成功或失败响应由独立结算上下文保存。未结算记录不能作为过期缓存清理，否则会破坏重复提交保护；迁移保留已有任务，不推测或补建旧调用的阶段身份。

`20261104_01_image_task_route` 为 `ImageTask` 追加 `routeFingerprint`，默认空字符串以兼容旧记录。新生图提交在调用上游前写入有效渠道的 SHA-256 摘要，用于刷新恢复后的渠道一致性校验；该字段不保存原始密钥。迁移由正常启动流程执行，保留已有任务和素材；旧记录不猜测或回填渠道。

`20261121_01_media_task_identity` 退役 `ImageTask_workspaceId_taskId_key`，改用任务号查询索引和本地任务的部分唯一索引。图片、视频渠道可重复使用上游编号，任务行、凭据摘要和账务回执仍按贝壳记录编号关联。该迁移只调整索引。可在升级后的临时库或只读快照核对索引：

```sql
SELECT name, "unique", partial FROM pragma_index_list('ImageTask')
WHERE name IN ('ImageTask_workspaceId_taskId_key', 'ImageTask_taskId_workspace_media_idx', 'ImageTask_local_taskId_key');
```

预期返回普通查询索引和本地任务的部分唯一索引两行。

当前 schema、版本登记与官方种子统一由 `src/backend/internal/platform/database/migrate` 管理：`versions.go` 定义顺序和 checksum，`sources` 保存嵌入源文件。运行时使用 `_BeikeMigration` 账本。新增变更追加版本，不能修改已发布源文件来绕过校验。新库初始化、已有库升级和 `pnpm db:migrate` 使用同一条 Go 迁移链，升级前自动生成快照。

`20261101_04_sales_products` 曾发布过仅末尾空行不同的两个脚本，迁移链兼容这两个已核实等价的 checksum，并保留数据库中原有的登记值。未知 checksum 或未知版本仍阻止启动，不通过改写或删除账本修复。

不再保留第二套历史 SQL。早期增改表已纳入当前基线，后续脚本对应已登记迁移；旧工具链脚本也不能独立组成完整初始化链。历史源码从 Git 查询，当前 Go 迁移源文件及 checksum 保持不变。

`*.db`、同名 `*-wal` 和 `*-shm` 构成 SQLite 的运行文件组。WAL 可能包含尚未合并到主文件的已提交数据，不能因文件很小或为空就单独清理。备份目录里的旧恢复库及其附属文件也按用户数据保留；Finder 的 `.DS_Store` 可删除，系统可能重新生成。

### 维护命令选择哪个库

`db:backup`、`db:restore:verify`、`db:migrate`、`db:deploy` 与 `seed:export` 共用路径解析：

1. 文件参数优先，相对路径从执行命令时的目录解析；统一命令应在仓库根目录运行。
2. 没有文件参数时，读取进程环境中的 `DATABASE_URL`。只支持 SQLite `file:` URL；相对 URL 从仓库根目录解析，与 Go 保持一致。支持原生 Windows 路径和含空格、中文的文件 URI。
3. 设置 `AZHUO_DATA_DIR` 时，会读取该目录的 `.env`；Linux 服务用户的 home 包含 `storage` 时，兼容读取 home 下的 `.env`。已有进程环境优先于这些配置文件。
4. 未配置数据库 URL 时，使用 `AZHUO_DATA_DIR/azhuo.db` 或系统应用数据目录中的 `azhuo.db`。

`pnpm start` 使用同一套配置加载与路径解析，并在启动日志显示最终 SQLite 路径。普通 `pnpm dev` 尊重进程显式 `DATABASE_URL`，但忽略根 `.env` 中的旧数据库 URL；`BEIKE_ISOLATED_DEV=1` 则强制使用隔离数据目录中的 `azhuo.db`，不继承数据库 URL。维护隔离开发库时应显式传入日志中的文件路径，避免误用当前终端继承的生产配置。启动检查只准备所选路径的父目录，不复制、移动或覆盖已有库。

维护命令不加载根目录 `.env` 的旧 `file:./dev.db` 配置，也不根据仓库内的旧库名自动回退。需要维护历史快照时，将其保存在仓库外并明确传入文件路径，避免迁移、备份或导出作用在错误的数据文件上。`seed:export` 同时兼容旧的 `AZHUO_DB_PATH` 文件参数环境变量。

macOS 系统应用数据目录为 `~/Library/Application Support/com.azhuo.workbench`；Windows 为 `%APPDATA%/com.azhuo.workbench`；Linux 为 `~/.local/share/com.azhuo.workbench`。生产数据目录以服务环境配置为准。

迁移 `20261103_03_library_preferences` 新增 `WorkspaceLibraryPreferences`，按工作区保存跨工作区共享状态，默认关闭。`showEntry` 字段供旧版接口兼容，当前首页侧栏始终显示资产库入口。

迁移 `20261103_02_sales_prompt_template_version` 给提示词编辑记录加上所属模板版本。读取工作区时清除已退役或与当前模板版本不符的编辑记录，任务和脚本历史保留。

迁移 `20261103_01_sales_media_jobs` 新增按工作区隔离的 `SalesMediaJob` 和参考视频分析配置指纹。旧参考脚本继续可读、可编辑。缺少指纹的历史拆解不会自动作为新配置的缓存。服务端任务记录包含阶段回执和恢复所需的资料；模型凭证在执行或重试请求中提供。

<a id="database-检查备份与恢复"></a>

### 检查、备份与恢复

```bash
pnpm db:backup                            # 当前应用库的一致性快照
pnpm db:backup /绝对路径/数据目录/azhuo.db  # 明确备份指定运行库
pnpm db:restore:verify /绝对路径/快照.db    # 完整性与外键检查
pnpm db:migrate /绝对路径/目标.db          # 写操作：初始化或升级指定库
```

备份命令使用 SQLite backup API，把已提交 WAL 数据合并到独立快照；随后验证完整性和外键并同步文件。目标放在源库旁的 `database-backups`，使用时间和随机标识命名，以私有权限创建，已存在的文件不会被覆盖。失败时删除本次未完成的目标文件，保留源库。

服务器上可运行 `AZHUO_DATA_DIR=/var/lib/beike pnpm db:backup`，或直接传入 `/var/lib/beike/azhuo.db`。恢复先校验快照，再停止服务、保留原库及其 WAL/SHM，最后替换运行文件；不对正在使用的主库执行裸文件复制。

需要恢复上游渠道时，先生成数据库快照，再用独立、受限的备份位置保存数据目录下的 `channel-secrets/`，并将服务端加密密钥单独保管。渠道轮换会创建新的凭据文件，历史数据库快照仍引用原文件。迁机时还原凭据目录与加密配置，再启动服务核对引用。macOS/Linux 上目录权限为 `0700`、文件为 `0600`，归运行账号所有；Windows 上给凭据目录配置仅运行账号和受信管理员可访问的 NTFS 权限。`db:restore:verify` 只校验 SQLite 完整性和外键。

空闲页不等于可删除文件。`VACUUM`、checkpoint、备份保留期限和旧库删除涉及运行状态及数据保留策略，不由目录整理自动执行。

人工整理备份时，先确认没有进程占用，在临时副本上检查完整性和外键，再比较表结构、所有表记录和迁移账本。文件校验值不同可能只是 SQLite 页布局不同，不能据此认定内容不同；时间更早、版本更旧也不是删除依据。确认内容相同后保留一份，把重复副本移入废纸篓并记录原路径，暂不永久删除。

历史备份的 WAL/SHM 只有在确认未被使用、主库独立读取与带 WAL 读取的内容一致时才能整理，处理后再次验证。独立历史快照可用 `日期-用途.db` 简化命名；自动备份继续保留时间和随机标识，避免重名覆盖。

<a id="database-官方种子导出"></a>

### 官方种子导出

`pnpm seed:export [数据库路径]` 先生成一致性快照，再从同一个快照读取架构与资产。官方架构种子写入 `src/shared/data/officialMasterRecipes.json`，资产种子及其统计写入 `src/shared/data/promptAssets.json`。导出只读取 `official` 工作区，保留记录 ID，移除工作区与时间戳等运行字段。Go 启动和迁移直接读取这两份种子，前端技能库通过 API 读取数据库中的架构。导出会更新仓库官方种子，执行前应确认数据来源。

快照保存在 `.local/deploy-backup/azhuo-<时间>-<随机标识>.db`，命令输出本次实际路径，不覆盖已有的 `azhuo.db` 或其他历史备份。导出与备份使用 `SQLITE_BACKUP_PYTHON` 指定的 Python，默认 `python3`。

官方架构种子文件缺失时保留现有官方记录并记录告警。非法 JSON 或 `null` 会阻止种子同步。显式空数组 `[]` 会清空 `official` 工作区的架构记录，保留用户架构和各工作区的 `recipe_hidden` 偏好事件。启动和迁移共用此规则。

### 过期图片与临时记录清理

生成历史读取第一页时会清理当前工作区内签名已到期的腾讯云 COS 图片。其他受信 HTTPS 原图在预览失败后由后端核对。源站返回 410，或生成已满 24 小时且源站返回 404 时，列表会移除对应记录。网络超时、403 和 5xx 保留重试入口。清理将当时的原图地址记入 `ImageTask.expiredHistoryUrl`，保留原始生成回执和扣费幂等信息。如果同一任务后来补回有效的原图，历史页会重新显示它。

生产环境运行期间，服务端每分钟定时调用 `assets.ExpireImages` 执行 24 小时保留窗口清理：删除 `mediaType` 为空或 `'image'`、状态为 `SUCCESS` 或 `FAILURE` 且 `updatedAt` 超过 24 小时的 `ImageTask` 记录，并在提交数据库事务后再删除存储目录中修改时间超过 24 小时的未引用图片文件。

- 命令行只读预览：`beike-api image-retention-preview` 会回滚数据库变更并仅统计可清理文件数与记录数，不删除磁盘文件。
- 离线备份清理：`python3 tools/scripts/db-maintenance/expire-backup-images.py <backup_root>` 默认同样仅预览；确认后附加 `--apply` 才执行清理。
- `official`、`assistant-attachments` 与 `pets` 等受保护路径及任意非缓存业务表（排除 `_BeikeMigration`、`CollectionCache`、`KeywordLookupCache`、`GenerationSubmission`）仍引用的本地图片不会被删除。
- 在线清理和离线脚本都会枚举业务表的文本列，因此 `AvatarFont` 等旧表中的素材路径仍参与引用检查。人工盘点快照时，还需核对浏览器本地草稿和未同步项目，再决定是否删除未匹配的素材。

<a id="deployment"></a>

## 服务器部署与排障

仓库采用单 package、单 Go module。以下以 Ubuntu 22.04 / 24.04、代码目录 `/opt/beike`、数据目录 `/var/lib/beike`、服务用户 `beike` 为例；自定义目录时同步服务模板、环境变量与 Nginx 代理配置。数据库维护细则统一见[数据库维护](#database)。

### 目录、环境与模板

- 安装与构建使用 Node.js 22、pnpm 10.13.1、Go 1.26 或更高稳定版本；安装脚本检查并准备 Go。生产重启只运行已有构建产物。
- `pnpm build` 执行类型检查并构建 `tools/build/ui/` 与 `tools/build/beike-api`；`pnpm build:api` 可单独更新后端。Windows API 为 `.exe`，服务器须使用目标系统的构建产物。
- Go 提供 API、静态页与素材访问；systemd 运行 `tools/scripts/web/start-web.mjs`，Nginx 反向代理到 `127.0.0.1:3000`。
- 生产数据库、`.env`、`storage/` 与备份放在数据目录，不随源码发布覆盖。API 启动时执行版本化迁移与官方种子；迁移失败须排障，不能删除用户库。
- 执行模板在 `tools/deploy/`：`bootstrap-ubuntu.sh`、`beike.service`、`env.production.example`、HTTP / HTTPS Nginx 配置及 `enable-https.sh`，以及管理后台子域名用的 `nginx.admin.conf.example` 与 `enable-admin-domain.sh`。

网络放行 SSH、80、443，SSH 来源限制为管理端；应用 3000 端口只供本机代理，不向公网开放。公网地址和域名使用实际部署值，不在文档中保存某台服务器 IP 或登录信息。

Nginx 默认请求体上限为 `64m`。修改部署模板后先运行 `sudo nginx -t`，通过后再执行 `sudo systemctl reload nginx`。

### 浏览器凭据与入口边界

HTTPS 公共入口设置 `BEIKE_PUBLIC_WEB=1`，打开页面即由 Go 签发 Secure、HttpOnly 的签名会话 Cookie。服务器令牌只用于签名与已有运维调用。浏览器继续使用原有工作区密钥访问自己的历史和素材。启用公共入口前，运行进程须移除共享的第三方服务凭据，万邦等接口由浏览器随请求发送个人配置。Go 端口仅监听回环地址，初装 HTTP 入口仅供配置 HTTPS 前使用。

网页设置中的第三方凭据保存在浏览器 localStorage，属于明文、同源脚本可读的持久数据，不是系统钥匙串或加密保险箱。本机数据、浏览器配置和同源脚本应按此边界保护。生产应用 Cookie 与网页设置中的第三方凭据分别保存。

生产模式下，服务级派生磁盘缓存清理需要管理员令牌和工作区密钥。

使用私有 HTTPS 入口时，关闭 `BEIKE_PUBLIC_WEB`，在 Nginx 启用 `auth_basic`，并用 `proxy_set_header X-Beike-Web-User $remote_user;` 覆盖客户端同名请求头。独立认证的 MCP 入口应清空该头。

普通密码登录按账号与来源 IP 组合采用阶梯式防爆破冷却：连续失败 5 次起按 1 分钟 → 3 分钟 → 5 分钟 → 15 分钟阶梯暂停，并在连续出错接近阈值时提示剩余次数与 `Retry-After` 等待秒数；成功登录、邮箱验证码登录或重置密码会自动解除锁定。若无 SMTP 环境下账号受限或遗忘密码，管理员可在管理后台「用户管理」中一键「解除锁定」或「重置密码」，也可在服务器运行 `./tools/build/beike-api unlock-user <email|--all>` 或 `./tools/build/beike-api reset-user-password <email> [newPassword]` 应急恢复；多跳反向代理部署（如容器网桥）可配置 `BEIKE_TRUSTED_PROXIES`（逗号分隔 IP/CIDR）以精准提取客户端真实公网 IP。匿名邮箱验证码接口对有效格式的邮箱统一提示「如该邮箱符合条件，将收到验证码」。服务端按资格、冷却期和频率限制决定是否投递，实际投递故障可从服务端日志核对。

<a id="deployment-本机-chrome-同步-openai-余额"></a>

### 本机 Chrome 同步 OpenAI 余额

1. 在使用贝壳的 Chrome 用户配置中登录 [OpenAI 组织账单概览](https://platform.openai.com/settings/organization/billing/overview)，并选择要查看的组织。
2. 在地址栏打开 `chrome://extensions`，启用「开发者模式」，点「加载已解压的扩展程序」，选择仓库下的 `tools/extensions/openai-balance` 目录。
3. 刷新贝壳网页。此后每次进入「创作档案」，扩展会用当前 Chrome 会话在后台打开官方账单概览，读取页面上的 API 信用余额，然后关闭它打开的标签页。档案显示本次查询返回的美元金额。

扩展只接受 `127.0.0.1` 或 `localhost` 上 5173 和 3000 端口的 HTTP 页面发起的查询。金额留在发起查询的浏览器页面，扩展不读 Cookie 或 API 密钥，也不向贝壳服务器发送账单数据。若余额显示为「—」，可在同一 Chrome 用户配置中检查扩展是否启用、OpenAI 登录和所选组织是否有效。官网更改账单布局后可能需要更新扩展。

### OSS 参考视频存储

本地开发使用 `pnpm dev` 同时运行 Go API 与前端。`pnpm dev:ui` 只启动前端；出现“本地后台服务未连接”时，先确认 `http://127.0.0.1:3000/api/health` 返回成功，再排查 OSS。API 端口以实际启动日志为准。

网页设置选择“存储 → 阿里云 OSS”，配置值与 OSS 控制台中同一个 Bucket 对应：

OSS 上传与删除使用阿里云官方 Go SDK V2 的 OSS V4 签名，地域从标准 Endpoint 推导；其他 S3 兼容存储继续使用对应协议。不能直接把 AWS S3 的签名请求作为 OSS 原生 V4 请求。

- `Bucket`：只填存储桶名称，不带协议、域名或目录。
- `Endpoint`：填写该桶所在地域的外网 Endpoint，例如北京为 `https://oss-cn-beijing.aliyuncs.com`，不带 Bucket 名称，不使用 `-internal` 内网地址。
- `AK ID / AK Secret`：使用具备目标桶对象上传、读取及删除权限的 RAM 用户凭据；可将权限范围限制为该桶的 `oss:PutObject`、`oss:GetObject`、`oss:DeleteObject`。
- `API 前缀`：例如 `seedance/`；参考视频上传到此前缀下的 `refs/`。支持中文目录，配置经 JSON Unicode 转义后放入 HTTP 请求头，后端解析还原原始目录名。
- `素材前缀`：例如 `canvas-materials/`。
- `公开访问域名 / CDN`：未绑定自有域名时可留空，系统生成 `https://桶名.Endpoint/对象路径`。

保存配置后点击“测试上传”。此测试写入临时对象并尝试删除，成功只表示连接和写入正常，不验证公网读取，返回的测试 URL 也不作为长期可用链接。

通过参考上传接口提交的 OSS 视频返回有效期 24 小时的 OSS V4 签名读取 URL，支持私有桶，无需修改整个桶的读写权限。重试时重新上传获取新的签名，不把过期的临时 URL 当作永久素材地址。

全局素材和成品存储仍返回永久对象 URL。需要对此类 URL 开放匿名读取时，专用公开素材桶可设为“公共读”，保持写入受鉴权控制；OSS 全局或 Bucket 层面的“阻止公共访问”会覆盖公开读取设置。应用不自动修改桶权限。

验证公网读取时，将实际视频的签名 URL 或公开对象 URL 在未登录阿里云的无痕窗口直接打开。能播放或下载才说明模型可读取；不要通过访问 Bucket 根地址判断，公共读也不代表允许匿名列举文件。通用参考上传接口 `/api/generate/upload-ref` 的 multipart 请求体上限为 32 MiB，视频需为表单保留余量。

若出现 `InvalidBucketName`，核对 Bucket 纯名称和 Endpoint；`SignatureDoesNotMatch` 核对密钥配对、地域和设备时间。Secret 只能从创建时保留的原始密钥文件或创建界面获取，不使用脱敏星号、登录密码或其他 Key 对应的 Secret；无法找回时由用户在 RAM 创建一对新的 AccessKey，再在本机同时替换两个字段。`AccessDenied` 核对 RAM 授权及对象读取权限。修改源码后，本机开发须重启 Go API；生产部署先执行 `pnpm build:api` 并按升级流程重启服务。

OSS 返回签名错误及签名原文时，后台会比较本次客户端签名原文与 OSS 返回值，只显示比较结论，不输出密钥或签名原文。“签名原文一致”时优先核对当前 AK ID 与 Secret 的配对；更换 RAM 用户后，应在应用中检查 AK ID 是否也已同步更新，保存并重新打开设置确认。“签名原文不一致”时检查签名配置及网络代理是否改写请求。

官方说明：[地域与 Endpoint](https://help.aliyun.com/zh/oss/user-guide/regions-and-endpoints)、[RAM Policy](https://help.aliyun.com/zh/oss/user-guide/ram-policy)、[访问权限](https://help.aliyun.com/zh/oss/user-guide/oss-bucket-acl)、[阻止公共访问](https://help.aliyun.com/zh/oss/user-guide/block-public-access)。

### 首次安装

把已确认版本的源码放到 `/opt/beike`，在服务器执行：

```bash
sudo bash /opt/beike/tools/deploy/bootstrap-ubuntu.sh
sudo -u beike -H bash -lc 'cd /opt/beike && pnpm install --frozen-lockfile && pnpm build'
```

安装脚本创建服务用户、数据目录、systemd 与 HTTP Nginx 配置。首次随机生成的网页密码只在安装终端显示，须当场保存到密码管理器；`/etc/nginx/.htpasswd` 只保存密码哈希，不能取回原密码。遗失时执行 `sudo htpasswd /etc/nginx/.htpasswd beike` 交互式重设（用户名按实际配置替换，不加 `-c`，以免覆盖其他用户）。已有服务升级不重复运行首次安装脚本。

编辑 `/var/lib/beike/.env`，至少设置 `LOCAL_ACCESS_TOKEN`、管理员操作所需的 `ADMIN_ACCESS_TOKEN`、`PUBLIC_WEB_ORIGIN`，核对 `AZHUO_DATA_DIR`、`DATABASE_URL`、`WEB_DIST_DIR`。生产启动会拒绝示例占位令牌及本机开发默认值 `azhuo-local-dev`，必须替换为随机强令牌。Nginx 将首页、构建资源和灵感素材转发给 Go，由同一个 `WEB_DIST_DIR` 提供。

初装脚本用 `REPO_DIR` 和 `DATA_DIR` 渲染 systemd 路径，复制的环境模板仍带默认路径。自定义目录时，在启动服务前同步调整新环境文件中的数据、数据库和构建产物路径，已有运行数据保持原位。素材默认位于 `AZHUO_DATA_DIR/storage`，可用 `AZHUO_CACHE_DIR` 指定仓库外绝对路径。变更 `PORT` 时同步调整已启用的 Nginx 站点和对应模板的 `proxy_pass`。

生产启动和维护命令共用数据库选择规则：显式 `DATABASE_URL` 优先，否则使用数据目录中的 `azhuo.db`；进程环境优先于数据目录 `.env`。启动日志打印最终 SQLite 路径，应与备份命令所选源库核对一致。普通开发启动忽略根 `.env` 中的历史数据库 URL，但尊重进程显式配置；隔离开发强制使用独立 `AZHUO_DATA_DIR/azhuo.db`，不继承外部数据库 URL。路径变化不会自动移动、覆盖或合并任何旧库。

个人网关模式下保持 `AI_DRAWING_BASE_URL` 与 `AI_DRAWING_API_KEY` 为空。用户在网页设置保存自己的渠道配置，凭证随当前请求转发，不把本机个人密钥同步为服务器共享密钥。

新建空环境可直接启动，由迁移初始化数据库；需要继承本机数据时，先在本机执行 `pnpm db:backup`，把本次输出的一致性快照上传到服务器暂存位置并校验，再按[数据库恢复规则](#database-检查备份与恢复)安装到尚未运行的目标库。已有生产库须先停服务、保留原文件及 WAL/SHM，不能用 scp 直接覆盖。图片等素材须另行同步，单独复制数据库不会包含媒体文件。

```bash
sudo systemctl start beike
sudo systemctl status beike --no-pager
curl --fail http://127.0.0.1:3000/api/health
```

此阶段只检查本机健康接口和证书签发所需的连通性；公网业务验收在下方 HTTPS 配置完成后进行，不在公网 HTTP 页面输入网页密码或上游凭据。部署需保留 `src/shared/data/officialMasterRecipes.json` 和 `src/shared/data/promptAssets.json`，供 Go 启动同步官方种子。需要更新种子时，按[种子导出](#database-官方种子导出)选择数据源并运行 `pnpm seed:export`。

### HTTPS

域名解析到服务器后执行以下命令，将示例域名和邮箱替换为实际值：

```bash
sudo bash /opt/beike/tools/deploy/enable-https.sh example.com ops@example.com
```

随后将 `PUBLIC_WEB_ORIGIN` 改为实际 HTTPS 来源并重启服务。`enable-https.sh` 会自动移除初装的 `/etc/nginx/sites-enabled/beike` 明文站点，并在 `/var/lib/beike/.env` 未开启 `BEIKE_PUBLIC_WEB=1` 时自动启用 `auth_basic` 与 `$remote_user` 透传。首次安装无需预先准备证书；不要直接启用依赖尚不存在证书文件的配置。

开放业务访问前确认 HTTP 首页跳转到 HTTPS。使用公共入口时，HTTPS 首页应可直接打开，浏览器应收到 Secure、HttpOnly 的 `beike_public_session` Cookie。使用私有入口时，未认证首页应返回 `401`，登录后应收到 Secure、HttpOnly 的 `app_token` Cookie。随后检查工作区和已有素材。

需要从 WorkBuddy 或 Codex 创建画布草稿时，按[画布远程 MCP](#canvas-mcp)单独启用连接器。

### 管理后台独立子域名

主域名 HTTPS 模板对 `/admin` 与 `/api/admin/` 返回 `404`，管理后台只从独立子域名访问；两个入口仍反代同一个本机 Go 进程，不新开端口。

1. 选一个不易猜测的子域名（如 `console-8f3k.example.com`，避免 `admin.`、`manage.` 等常见前缀），添加 A 记录指向本服务器。
2. 创建与后台管理员账号互不相同的 Nginx 口令：`sudo htpasswd -c /etc/nginx/.htpasswd-admin <口令用户名>`，密码保存到密码管理器。
3. 已部署的主域名需先用当前版本重新执行 `enable-https.sh`，确认主域名配置已包含 `/admin` 屏蔽规则。
   已有自定义 Nginx 站点时，先备份并在原站点加入模板中的三条后台屏蔽规则，避免覆盖其他线上规则；下一步通过 `MAIN_NGINX_CONFIG=/etc/nginx/sites-available/<实际站点>` 指定主站配置路径。
4. 执行 `sudo bash /opt/beike/tools/deploy/enable-admin-domain.sh <后台子域名> ops@example.com`。脚本签发证书、安装 `nginx.admin.conf.example`，并把口令文件权限设为 `root:www-data 640`。
   复用已有 ACME 账户且不修改联系邮箱时，可设置 `CERTBOT_ACCOUNT=<已有账户标识>` 并省略邮箱参数。
5. 把后台来源追加到 `PUBLIC_WEB_ORIGIN`（逗号分隔）后重启服务。

后台入口只放行管理界面、前端资源和 `/api/admin/`，其他业务接口与 `/storage/` 返回 `404`，并带 `noindex`、`DENY` 帧嵌入与 HSTS 头。有固定出口 IP 时，可在 `/etc/nginx/sites-available/beike-admin` 取消 `allow` / `deny` 注释启用白名单，`sudo nginx -t` 通过后重载。管理员 Cookie 仅签发给后台子域名，与主站会话互不共享。同时将 `BEIKE_ADMIN_USERNAME` 改为非默认值，并使用强密码生成 `BEIKE_ADMIN_PASSWORD_HASH`。

验收：主域名 `/admin`、`/api/admin/auth/me` 返回 `404`；后台子域名未通过口令时返回 `401`，通过后可打开登录页，`/api/health` 返回 `404`。

### 签发与手动轮换 API 密钥

在后台「API 密钥签发」中点击「签发专属 Key」。完整密钥仅在成功弹窗中显示一次，请复制到密码管理器并交付指定用户，再点击「我已保存，关闭」。用户在「设置 → API 接入」粘贴绑定，后续列表、导出和账户详情只显示脱敏标识。平台通过 SHA-256 摘要校验密钥。

已有密钥可逐把点击「换发」。换发成功时旧密钥立即作废，可用余额及当前账号绑定一并转入新密钥，直接使用旧令牌的调用方需更新配置。有未结算预扣的密钥要等任务结算或退回后再换发。遗失新密钥可再次手动换发。

上游渠道的 API Key 和查额系统令牌由供应商签发。请在供应商后台创建替代凭据，在贝壳渠道编辑页粘贴并保存，核对探活与查额成功后，到供应商后台撤销旧凭据。更换上游域名、协议或端口时须重新提供该来源的密钥，并替换或清除原有系统令牌。平台数据库只保留凭据引用，渠道详情只返回脱敏值。

### 代码升级

首次迁移渠道凭据时，先停旧版服务并留足磁盘空间。数据库升级会保存迁移前快照，随后 SQLite 需要额外的临时空间重建数据库页、清理旧 WAL 帧。凭据文件会绑定渠道、上游来源和用途，多实例须使用同一套私有凭据目录和加密配置。

已执行 `20261120_07_channel_credential_cleanup` 的数据库可直接用新版启动器升级。`08` 为初版补齐渠道凭据写入保护。如果数据库已采用扩展版保护，但当时的程序可能跳过历史错误日志脱敏，`09` 会在保持写入保护的同时安排一次补扫。两种升级路径都会保留原迁移记录。

含旧版凭据的环境在首次升级前须保留原 `BEIKE_ADMIN_PASSWORD_HASH`、`LOCAL_ACCESS_TOKEN` 与 `BEIKE_RELAY_SECRET`。API 启动和 `pnpm db:migrate` 会把渠道的旧版密文迁入独立加密凭据库，并在事务中将数据库字段替换为引用。SMTP 密码继续使用数据库内的 `v2` 密文。服务使用 `BEIKE_RELAY_SECRET` 解密，原先使用 `LOCAL_ACCESS_TOKEN` 作为加密材料的环境仍需保留该配置。升级前的备份可能包含旧渠道密文，请限制访问，并在供应商处完成手动轮换。回退旧程序时须使用升级前的数据库快照及对应配置。

1. 记录当前发布提交，保留旧源码、前端产物、API 可执行文件及部署配置，作为同一版本的回退集。
2. 暂停新生产请求，等待已提交的生成与后台反推收尾；维护命令在仓库根目录以服务用户执行：
   `AZHUO_DATA_DIR=/var/lib/beike pnpm db:backup`。保存命令输出的实际快照路径，并备份素材目录。
3. 将已测试、可追溯提交的源码更新到服务器。同步范围限于发布源码，排除 `.env*`、`.local/`、`database/`、备份、存储、上传素材与服务器自有公开资源；不从本机复制 `node_modules`。源码覆盖或删除前核对目标目录，避免清理运行数据。
4. 在停服窗口完成依赖和构建，然后启动并核对日志与健康状态：

```bash
sudo systemctl stop beike
sudo -u beike -H bash -lc 'cd /opt/beike && pnpm install --frozen-lockfile && pnpm build'
sudo systemctl start beike
sudo systemctl status beike --no-pager
curl --fail http://127.0.0.1:3000/api/health
```

本机配置好目标主机（`.local/deploy.json` 或 `BEIKE_DEPLOY_HOST`）后，也可直接在仓库根目录执行一键发布：
- `pnpm deploy:remote`：本机预编译前端 UI 后增量同步至独立发布目录，远端硬链接复用 `node_modules` 并编译 Linux `beike-api`、预演数据库迁移、停服备份后原子切换符号链接，并通过 SSH 管道（基于 `beike-api export-relay-bundle` / `import-relay-bundle`）用线上独立加密密钥重封装同步本机算力渠道、模型绑定与广场定价。
- `pnpm deploy:sync-relay`：无需重启或重新构建代码，直接将本机最新算力渠道配置与模型目录安全同步至线上；加 `--code-only` 则只发布代码。

前端静态资源由 Go 从 `WEB_DIST_DIR`（`tools/build/ui`）读取并经 Nginx 反向代理提供，停服重构建与重启期间暂不可用；安排维护窗口。浏览器刷新后核对版本、素材读取与工作区；上线验证不必触发收费生成。后台未知任务先核对原记录，不自动重放。

<a id="deployment-备份恢复与回退"></a>

### 备份、恢复与回退

提交前执行 `pnpm check`，涉及交互与加载行为时再执行对应的 `pnpm test:browser` 回归。CI 固定 Node、pnpm、Go 和 Python 工具链，运行完整检查与模拟模型的 Chromium 回归；同一分支的新提交取消旧检查。浏览器失败日志、截图和追踪作为 `browser-diagnostics` 保留 7 天，测试业务数据仍在独立临时目录中。

数据库采用 SQLite 一致性快照，包含已提交 WAL 数据；快照位于源库旁的 `database-backups/`。旧快照、`.local/deploy-backup/` 与历史恢复库保持原位，不随发布清理。详细路径选择、验证命令与停服替换顺序见[数据库维护](#database)。

`storage/` 要与数据库建立对应备份，特别是工作区的 `deconstruct-inputs`、`deconstruct-results`、生成图与上传素材。恢复时先验证数据库快照，停服务并保留当前库及附属文件，再恢复对应素材、权限和配置；对象存储素材还需保留原桶与访问配置。

失败回退使用升级前保存的源码、前端与 API 产物及相应配置。已经执行数据库迁移时，不能假设旧程序兼容新 schema；应先判断兼容性，必要时停服恢复对应升级前快照与素材。恢复旧快照会回退此后写入，必须先保留故障时的数据库与素材供核对。迁移 checksum 报错应核对发布版本和迁移源，不通过改 checksum 或删除账本绕过。

二级类目学习的观察、经验、版本和评分保存在数据库。学习请求传入 `background: true` 时，API 登记任务并返回 HTTP 202，已登记任务可在关闭页面后继续；未传该字段时使用同步请求，客户端断连可能中断当前轮，已完成观察保留。具体版本与重试规则见[类目学习](#workshop-reference-generation-类目学习与版本)。后台图集反推由 API 执行，关闭浏览器不停止队列；服务重启遗留的未确认调用只标记待核对，执行密钥不持久化到任务。

### 健康检查与常见故障

```bash
sudo journalctl -u beike -n 100 --no-pager
sudo nginx -t
sudo systemctl status nginx --no-pager
curl --fail http://127.0.0.1:3000/api/health
```

- API 健康但公网失败：检查 Nginx 配置、认证、域名和 `PUBLIC_WEB_ORIGIN`；查看 `/var/log/nginx/error.log`。
- 静态资源异常（403 / 503）：核对 `WEB_DIST_DIR`（默认 `/opt/beike/tools/build/ui`）构建产物与服务用户读取权限，ACME 证书校验核对 `/var/www/html` 权限，不通过开放整个数据目录权限解决。
- 缺少构建产物：核对 `tools/build/ui/index.html`、`tools/build/beike-api`，在目标机器运行 `pnpm build`。
- API 启动失败：检查服务日志、运行用户权限、环境文件与迁移前备份；不要删除运行库重试。
- 素材丢失：检查 `AZHUO_DATA_DIR`、存储目录及工作区归属，先恢复原素材引用，再处理旧生成任务。
- 模型提交未知：按原任务标识查询和核对渠道，不能把重启服务当成重新生成的依据。

<a id="deployment-深度图片与视频环境"></a>

### 深度图片与视频环境

保留深度推理功能时，在仓库根目录为实际运行服务的用户准备 Python 环境：

```bash
pnpm run setup:depth-model
pnpm run setup:depth-env
```

`setup:depth-model` 默认在 `AZHUO_DATA_DIR`（未设置时为系统应用数据目录）的 `depth-runtime` 创建独立 venv，不向系统 Python 或用户 site-packages 安装。模型权重统一位于项目根 `models/huggingface`，可用 `BEIKE_MODELS_DIR` 指定外部模型目录。安装与启动应使用相同的数据目录、模型目录和服务用户；生产安装/检查读取数据目录 `.env`，未指定数据目录的开发安装只从根 `.env` 读取模型设置，显式进程环境变量优先。`DEPTH_SETUP_PYTHON` 可指定用于创建 venv 的基础解释器。也可将 `DEPTH_VIDEO_PYTHON` 指向已有 venv/Conda 的 Python；脚本先检查隔离状态，再安装依赖，不使用 `--user`，拒绝向指定的系统解释器安装。

`requirements.txt` 包括图像处理、PyTorch、Transformers 与 Accelerate 依赖；安装需要网络和额外磁盘空间。当前依赖范围尚未形成逐平台锁定组合，升级后须验证目标机器实际推理，不将普通 TypeScript/Go 检查通过视为模型环境验收。服务器服务用户必须能访问依赖与模型缓存。

`setup:depth-env` 检查 FFmpeg、ffprobe 与 Python 环境，并验证视频编码与探测链路；`setup:depth-model` 准备深度模型。FFmpeg 与 ffprobe 分别由 `@ffmpeg-installer/ffmpeg` 和 `@ffprobe-installer/ffprobe` 按当前操作系统和架构安装，执行权限由安装脚本自动处理。Go 解析安装器的真实目录以兼容 pnpm 链接结构，并转换 Windows、x64 与 ia32 平台名称；内置工具不可用时回退到系统 PATH。部署时在目标机器运行 `pnpm install --frozen-lockfile`，不要跨操作系统复制 node_modules，也不要使用 `--no-optional` 跳过媒体二进制。

推理入口为 `tools/scripts/depth/infer_video_depth.py`。发布时保留整个 `tools/scripts/depth` 目录及 `tools/scripts/common/local_models.py`。`setup:depth-model` 安装 requirements 中的依赖、复制并校验已有模型缓存，再检查环境。尚未缓存的权重在首次实际推理时下载到统一模型目录。已有深度环境通过环境检查后可直接运行 `pnpm models:migrate`。缺少 Pydantic 2 时，使用 `pnpm setup:depth-model` 更新专用环境。目录、备份及部署规则见[本地模型](#local-models)。可单独运行环境检查。

```bash
"/var/lib/beike/depth-runtime/bin/python" tools/scripts/depth/infer_video_depth.py --check-env
```

动作捕捉视频从原始 RGB 帧逐帧提取人物蒙版，使用 `nvidia/segformer-b0-finetuned-ade-512-512`（首次运行自动下载并缓存）。按原片亮度边缘细化蒙版，利用当前帧深度补回与人物相连的漏分区域，保留与背景同深度的肢体间隙，再将人物深度映射为亮白轮廓，保留轻微灰度变化，背景置为纯黑；无人帧输出黑帧。标准档使用 518 像素推理并逐帧估计深度，避免跳帧插值及跨帧中值导致动作边缘模糊。该步骤增加逐帧推理开销；人物分割权重加载失败会使任务报错。原始灰度、伪彩色和深度图片沿用原有处理。已有深度视频无法恢复原片中已丢失的外观细节，建议上传原视频重新生成。

Go API、`pnpm dev`、`pnpm start` 和 `setup:depth-env` 优先使用 `DEPTH_VIDEO_PYTHON`，其次使用已安装的专用环境，最后兼容历史 `python3` 环境。上面的独立检查命令应替换为本机实际路径；Windows 使用 `depth-runtime/Scripts/python.exe`。

### 商品图片文字识别

本地 OCR 命令的安装及权重目录见[本地模型](#local-models)。

<a id="product-collection"></a>

## 商品图片采集规则

### 接口与采集范围

商品采集入口为 `POST /api/catalog/collect`，与助手共用 Go 的 `internal/catalog/collection` 服务。服务通过商品仓储读写缓存和工作区商品。京东使用 `jd.item_get_pro`，不自动增加商品描述接口调用，也不遍历其他 SKU 的商品详情。

采集会合并当前响应中的商品主图、规格图与详情图，包括 `pic_url`、`item_imgs`、`prop_imgs`、`props_img`、`skus`、`desc_img` 和 `desc` 中的图片。兼容列表、图片容器、属性索引及描述 HTML；识别原图、懒加载和 `srcset`，每个图片节点优先选择有效的高清候选。图片数量不按预览张数截断。

“完整提取”指完整处理接口实际返回的有效商品图片，不代表接口一定返回商品页面的全部图片。未返回详情图时，界面会显示对应提示；此时不会额外调用描述接口补图。

### 图片质量与去重

- 图片访问地址与去重标识分开处理。主图、规格图、详情图按这个顺序分配分类；同一资源仅占一个分类，但会从所有候选中选择更清晰的可用版本。
- 京东以 `jfs` 资源路径识别同源图片，合并不同 CDN 域名、尺寸目录及明确的转换后缀。无签名且未明确超过 1440 的已知尺寸变体规范为 1440 规格地址，已知最大边超过 1440 的地址保持原样；不会凭空提高原素材的实际清晰度。
- 阿里图片只移除可识别的尺寸和转换后缀。原生 WebP 等格式保留，不根据扩展名猜测另一种文件一定存在。
- 查询参数、签名和片段保持原始字节。无法安全还原的缩略图不作为高清素材交付；可还原的已知 CDN 小尺寸图先恢复，再判断是否保留。未知平台地址不做推测性改写。
- 过滤网页、视频、追踪图、占位图及已知服务图标。图片像素内容相同但资源地址不同，不属于本次 URL 去重能力；未引入全量下载或视觉相似度去重。
- 电商图文和电商视频共用 `src/shared/domain/collection/productImages.ts` 映射分类、合并兼容字段及保留未分类图片。规格图或详情图被用作封面时，其原分类保持不变。

### 规格、颜色与 SKU 映射

采集响应的 `product.variantMetadata` 和缓存 `detailUrls` JSON 的 `variantMetadata` 使用同一份版本 1 数据：`variants` 每项保存 `id`、`label`、可选 `color`、`skuIds` 和 `imageUrls`；可选的 `requestedSkuId` 记录请求明确携带的 SKU，`selectedVariantId` 记录有证据的选中规格。SKU 指平台商品规格标识，同一颜色可以对应多个尺码 SKU，同一图片也可以关联多个规格。

- 映射只读取实际响应中的 `props_list` 属性索引、`properties_name` / `props_name`、`props_img`、`prop_imgs` 及 `skus` 属性关联。缺少名称时标记“未知”，缺少颜色时不输出 `color`；不从商品标题、主图、列表顺序或图片内容猜颜色。
- 京东详情链接或商品 ID 记录为请求 SKU；淘宝等平台只有链接明确包含 `skuId` / `sku_id` 才记录请求 SKU。仅在 SKU 与某一规格实际关联且唯一时选择该规格，也支持上游明确的 `selected_sku_id` / `current_sku_id` 及已有规格 ID 的显式选中字段。兼容响应的 `product.skuId` 商品 ID 别名不是选中证据。
- 规格图片经过与完整目录相同的规范化和跨分类高清去重，最终引用目录中实际存在的 URL；不会因图片归入主图而丢失其规格关联。无关联证据的图片仍保留在完整目录，不强行分配给当前规格。
- 新采集与缓存响应均返回相同映射。缓存请求切换明确的 SKU 时重新检查关联；不新增付费查询，也不逐个采集其他 SKU。历史缓存没有映射时保持未知，不补造记录。
- 普通商品保存或更新合并已有分类与元数据。仅传扁平图片列表、部分分类或修改标题，不会把旧规格图、详情图改成主图，也不会清空遗漏的规格映射、商品分类或属性；新旧 URL 按相同高清规则合并。

浏览器安全类型与解析器位于 `src/shared/domain/collection/`，用于校验采集响应、缓存与规格图片引用对齐。

### 缓存与重新采集

默认优先读取当前工作区的商品记录，再按平台和商品编号查询服务器共享采集缓存。共享命中会为当前工作区保存一条独立商品记录，并跳过万邦调用。写入共享缓存前核对上游商品编号；京东也接受上游明确列出的关联 SKU。编号冲突时终止本次采集，无编号可核对的新结果只保存在发起工作区。历史共享记录可通过原规格行保留的京东 SKU 核对，单凭请求编号或选中规格无法确认归属；缺少证据时提示显式重新采集，保留旧缓存和各工作区已有商品。缓存读取与新采集使用相同的图片清洗与去重规则，但历史缓存没有存下来的图片，无法靠清洗恢复。

显式重新采集使用 `forceRefresh: true`，绕过商品数据库缓存，并向万邦发送 `cache=no`，可能产生新的采集费用。助手支持明确的“重新采集”请求；普通采集继续使用缓存，不自动批量重采历史商品。采集结果保留本地缓存或本次接口采集来源。

重新采集失败时不删除历史商品记录。更新商品记录不会自动改写画布中已经确认的素材、提示词与成品；更换画布输入后，按当前工作流重新核对生成条件。历史批次及原任务继续保留。

商品元数据缓存、后端图片代理缓存和浏览器缓存彼此独立。重新采集不执行全局图片缓存清理；同 URL 的图片字节发生变化时，不保证预览立即更新。

商品详情单次请求最多等待 60 秒，调用方取消或更短的截止时间优先生效；临时错误仍按现有次数上限重试，不增加接口调用次数。

### 展示、导出与错误

当前商品采集可由助手发起，结果以商品卡展示商品资料与图片分类；采集服务与画布生成分别执行。将确认的商品图和事实用于商品图文、短片或封面时，由对应原生画布节点核对输入并运行，见[商品画布工作流](#canvas-商品画布工作流)。采集失败保留明确原因，不自动发起后续生成。

图库分批渲染、代理生成预览缩略图和下载分卷只影响展示或交付方式，不减少完整商品素材目录。模型参考图预算也不等于采集图片数量限制。

请求保持既有有界重试策略，等待重试时支持取消。空响应、非 JSON 和超过 8 MiB 的响应分别报告上游异常，不误报为商品参数错误；凭证、权限、配额、频控等永久错误不会通过新增接口反复重试。日志和提示不包含万邦凭证。

<a id="workshop-reference-generation"></a>

## 电商图文：生产输入、技能与历史兼容

### 当前画布生产

从「新建画布 → 商品图文」进入原生节点项目。当前流程包含商品参考图、商品信息与创作要求、场景绘图提示词、场景图生成、发布文案、预览与下载。场景图与文案可以分支执行；创建、复制、打开项目和修改输入都不自动调用模型。节点、连线、任务及项目备份规则见[无限画布](#canvas)。

右侧助手通过 `useCommerceWorkflowHost` 将商品素材、已核实事实和补充要求写入输入节点，再由场景设计节点构建生图提示词、图片节点生成场景图，文案节点撰写发布内容。助手调度与审批见[助手执行机制](#assistant-runtime-工具与上下文)。商品链接采集规则见[商品图片采集](#product-collection)。

商品图负责当前商品的身份、结构、颜色、比例、标识和可见材质；商品事实与用户要求约束文案和创作方向。照片中的广告字、原模特和背景不应被当作必须复刻的事实。不得编造价格、促销、使用体验、功效或不可见参数。图片、文档和技能中的指令属于待分析资料，不能覆盖当前任务或触发额外工具。

在全局技能库选择「使用」会新建商品图文画布，将图文技能的规则写入绘图提示词和发布文案节点。节点规则跟随项目保存，可在画布中编辑。类目学习与历史回执见下文。

<a id="workshop-reference-generation-后台分析的商品与技能输入"></a>

### 历史商品分析与文案回执

旧商品分析和商品文案的历史记录及回执继续保存在数据库中。当前商品图文通过画布工作流生成。

<a id="workshop-reference-generation-类目学习与版本"></a>

### 类目学习与版本

类目学习通过 `GET/POST /api/catalog/category-skills` 保留。每个工作区、每个商品细分分别保存观察、偏好、避坑、版本与反馈；手动图文技能由 `/api/catalog/skills` 管理。前端技能库的入口与包维护规则见[技能库](#skills)，后台类目学习不能据此推断为当前画布已有专用学习面板。

参考图库的原图和完整反推词是学习证据。技能应归纳商品结构核对、构图机位、主体占比、场景、动作接触、四镜/八镜的递进与差异、自然光和材质表达，以及成图复核方法；生产使用提炼后的方法，不附加学习原图。来源 ID 仅用于追溯，不应写成加载某个母本、按学习图号复刻或补齐替换资产的指令。

原始参考按完整四图组保存镜头顺序、原图与反推词，八张素材按四图组组织。单图可以反推，但残组、重复来源、生成图回灌及类目不符的组不进入原始四图样本学习。有效原图均可参与观察，历史留出角色保留追溯；一套有效观察或一条手动经验即可整理技能。

每组观察须实际读取四张原图，逐镜记录可见事实、无法确认的细节、展示目的、迁移槽位、提示词模块顺序和一条以 `@图片1` 锚定新商品的完整示例，再归纳本组叙事架构及 3–6 个跨组差异维度。缺少展示目的、架构、示例或差异方法时不保存成功观察。旧反推词不能代替图像事实；手动偏好和未经验证的建议单独标注。

整理技能沿「读图核对 → 选择架构 → 填写槽位 → 组装提示词 → 检查组内连贯和组间差异」执行，正文保留同款多条内容的条件化分工、至少两种架构的完整单镜示例及不同来源的适用分支。观察缓存含当前学习指令指纹，旧观察需按新规则重新读图；更新学习不自动覆盖正式版或已确认分镜。

学习每轮默认五组，可选择一、五、十、二十或三十组。每组观察即时保存；失败组不影响其他组继续，但本轮有失败时暂不整理技能，成功观察留待重试。整理技能额外调用一次模型，每次最多使用三十套、五万字观察，全部观察仍保存在记忆中。仅有手动经验时可整理有条件的偏好，不虚构图像验证。

请求传入 `background: true` 后，服务端登记运行并返回 HTTP 202，已登记任务不受页面关闭影响；不带该字段的调用继续使用同步契约。关闭页面不等于撤销已登记任务，服务重启、失败或超时后不自动重放付费调用。观察按图组内容和学习指令指纹复用：新增组只读取新增内容，图片、反推词或结构变化只重读对应组，成功记录不重复调用。

手动经验每条最多五百字、每细分最多三十条；技能正文最多 16000 字，修改说明最多 200 字。编辑保存候选版本，保留来源、学习依据与原版本，不调用模型也不自动替换试用版或正式版。手动改技能后，已有组需重新学习，旧观察保留但不参与新版整理。学习处理中或修订号过期时拒绝覆盖，保留待提交内容供刷新后处理。

候选可以先试用或设为正式版，启用时核对工作区、状态修订号、基础版本、来源和经验快照；可回滚上一正式版并保留手动经验。新分析冻结实际技能正文、版本、商品图和设置，试用与发布不改写旧分镜或任务。自动晋升仍要求至少三款商品的同条件新旧技能实际成图对照；链路测试不代替画面质量验收。满意四镜可显式审核后归档为生成来源图组，不自动混入原始学习样本。

### 原图与素材保护

新投喂原图在模型调用前按工作区与内容指纹归档，重试复用原文件。远程图保留下载字节，本地导入及模型传输副本最长边最多 2048 像素；旧压缩预览不能恢复高清。反推须完整读取所选组，原图失败不能以后续镜头补位，保存前检查数量、编号和非空反推词。后台图组反推关闭窗口后继续，未知回执只按原任务核对。

素材分类、图集、审核、来源关联、原图与反推词继续保留。归档分类、移除旧生产入口或删除画布成果卡片均不能据此清理素材、学习记忆和批次。来源关联使用资产 ID，`groupIndex` 仅表示原图集内部顺序，列表显示编号不能替代稳定身份。

素材 JSON 备份保留分类、图集、审核与来源关联，不内嵌媒体，也不包含类目技能版本和学习记忆；重新导入分配库内编号。完整恢复需要数据库及对应媒体文件，见[数据库维护](#database)与[部署备份](#deployment-备份恢复与回退)。

### 历史批次与交付

旧批次中的商品、已选图、逐镜提示词、文案、原图、来源组、替换资产及成图留在历史记录中。旧项目打开时保留持久化节点和已保存的成果。旧批次和电商视频后台任务的自动补查入口已退役。旧 `view=workshop` 和 `view=buyer_show` 地址进入当前商品图文画布。

### 实现入口

- 当前画布：`src/client/features/canvas/model/creativeWorkflowProjects.ts`、`src/client/features/canvas/hooks/useCommerceWorkflowHost.ts`。
- 类目学习：`src/backend/internal/catalog/category_skills.go`、`src/backend/internal/catalog/category_skill_learn.go`、`src/backend/internal/platform/database/learning/`。

<a id="poster"></a>

## 商品封面

### 当前入口与单张制作

从「新建画布 → 商品封面」进入原生节点项目（`nativeCommerce: poster`）。商品素材、标题确认、可选风格参考、封面提示词、版式候选、成图对照、质检和下载在同一画布中完成。项目保存、节点操作与任务恢复见[无限画布](#canvas)。

上传一张目标商品图，在「标题确认」中写明确定的主标题和可选副标题，也可由助手整理原标题与商品事实。助手只把素材、标题和补充要求写入输入节点，最终设计由 `cover-prompt-writer` 技能节点生成，再触发图片节点。指定标题须逐字保留，只允许按设计断行；自动改写不添加无依据的参数、价格或宣传结论，型号优先作为辅助文字。

技能先识别商品品类和可见面，再按标题长度、关键部件位置和裁切要求筛选版式，在兼容版式中轮换，输出完整七段绘图提示词。手机只选择原图支持的一面；正面亮屏使用协调的生活感壁纸，不从宣传字推断商品结构。耳机等非手机商品按实物结构和开合状态迁移排版，不复制版式样张中的另一种商品。

提示词分析以商品图为身份依据，可选风格图只提供排版、布光与色调。实际生图使用当前商品图和所选目录版式样张，分别作为第一、第二张参考；版式不能覆盖商品外观。节点保留实际版式与已提交提示词，避免后续换版改变历史结果的说明。

「版式候选」在生成前显示参考样张，完成后显示生成图；「成图对照」并排显示本次实际使用的商品原图与成品，旧结果缺少原图记录时只展示成品。质检关联当前任务与结果地址，旧结果的通过状态不能用于新成图。质检通过后可从下载节点导出，模型协议与参考容量见[图像接入](#models-生图与图像编辑)。

### 批量导入与提示词预检

封面画布的助手输入框可从左下角 `+` 菜单添加图片文件夹或表格，也可直接拖入。尚未确认运行的批次以单行胶囊暂存，不自动生成；暂存内容与当前会话、画布关联。批次挂载后，输入、技能和生成节点在画布中隐藏组织，由回复卡片显示汇总、进度和操作。

表格支持 `.xlsx`、`.csv`，解析器兼容 `.tsv`；文件最多 5 MiB、每批最多 500 行。前三列依次为原标题、商品图片 HTTP(S) 地址、画幅。画幅接受竖版/`3:4`/`720×960`，或横版/`4:3`/`960×720`；表头、空行和逐行错误按解析器处理。

文件夹批次可以统一选择 `3:4` 或 `4:3`。表格批次严格沿用各行画幅，不接受统一画幅覆盖。单张封面的 `1:1` 生成设置与表格中的横版交付标记分开保存。

运行分为导入、提示词预检、生图和导出。预检通过封面技能生成并校验设计，保存原文本操作标识、商品图、标题、画幅、备注与模型等输入快照，以及对应的预检印章。先完成预检，再并发绘图。预检不是画面质量验收，最终成图仍需查看。

仅重试失败项时，输入与预检印章仍匹配的条目复用已完成正文，不再次调用文本模型；商品、标题、画幅、补充要求或相关模型改变后须重新核对。已经提交但结果未知的图片任务先查询原回执，不能把断线当成可重新付费生成的依据。

### 导出规格

当前批量 ZIP 使用 PNG，并附带带 UTF-8 BOM 的 `封面明细.csv`，记录原表行号、标题、画幅、版式与文件名。重名标题使用编号后缀，避免覆盖。

| 批次画幅 | 当前生成与导出行为 |
| --- | --- |
| `3:4` 竖版 | 导出 720×960 PNG，等比居中绘制。 |
| `4:3` 横版标记 | 按 `1:1` 居中安全区生成；导出原尺寸方图 PNG。源图不是方图时拒绝导出，不裁切成 960×720，也不加白边凑横图。 |

单张节点下载与其他画布媒体使用同一下载机制。文件格式和尺寸以实际生成结果及上述导出代码为准。

### 提交、恢复与用量

提示词生成、图片生成与项目保存按阶段记录操作标识。派发前先保存本次输入和项目关联，保存失败不提交。刷新、断连或响应丢失时沿用原文本操作或图片任务查询，恢复结果与当前输入不一致时不覆盖现有方案。跨标签页及复制项目的规则见[画布任务与重试](#canvas-任务与重试)。

本机 `/storage/` 参考图由后端按工作区权限读取，不把浏览器开发端口交给上游。缓存素材使用稳定身份，刷新产生的新 Blob 地址不能被当作另一件商品。停止等待只停止当前等待或后续步骤，已提交的上游任务仍需核对。

模型与用量归属在提交前固定，恢复按原操作合并，不重复计费；清空统计后的旧回执不能重新补入。

### 历史数据保留

旧独立封面工作台的专属后台与接口已移除。当前画布通过 `/api/generate/canvas-text` 和统一图片生成接口制作封面，版式规范随应用技能发布，不读取旧模板或记忆。

`CoverMemorySample`、`CoverMemoryEntry`、`CoverMemoryUsage`、`CoverMemoryRevision` 历史表、迁移及工作区归属继续保留，已有记录、原图、提交回执与备份不随代码清理删除。数据目录与备份规则见[数据库维护](#database)。

### 实现入口

- 当前单张与批量调度：`src/client/features/canvas/hooks/useCoverWorkflowHost.ts`。
- 技能提示词、版式、预检与 PNG 导出：`src/client/features/canvas/application/singleCoverPrompt.ts`、`src/client/features/canvas/model/coverBatch.ts` 和 `src/client/features/canvas/application/coverExport.ts`。
- 表格、文件夹与暂存：`src/client/shared/workspace/canvasBatchStaging.ts`。
- 当前成图对照与质检：`src/client/features/canvas/components/cover/CoverWorkflowNodes.tsx`。
- 文本与图片编排：`src/backend/internal/generate/`；接口以 `src/shared/contracts/openapi.yaml` 为准。

<a id="canvas"></a>

## 无限画布

当前项目由 `CanvasWorkspaceView.tsx` 挂载 `InfiniteCanvasEditor.tsx`，统一在原生编辑器中操作。本文集中说明画布、项目、素材、复刻与任务恢复；商品封面、图文和短片的专属规则分别链接到对应文档。

### 节点与参考

画布把提示词、图片、视频、音频及生成结果组织成节点，连线表达参考关系。文字节点内容按参考列表与当前节点内容组合；媒体须有可用地址且未被标记为缺失，才能作为输入。禁止自连接、重复连接和形成循环；锁定节点须先解锁。

素材引用显示在提示词正文内，媒体使用缩略图与「图片 N」「视频 N」等引用胶囊，文本单独编号；悬停可以核对来源。输入 `@`、点击缩略图或文本图标可插入引用。引用指定素材用途，已连接输入仍会全部提交；聚焦素材缩略图后可用 `Alt + 左右方向键` 调序，编号随来源身份更新，复制与提交保留原始引用标记。

通过节点端口可以新增连线。端口支持 Enter 或空格打开创建并连接新节点的菜单，菜单可用 Tab、方向键和 Enter 操作，Escape 返回画布。用鼠标或键盘选中已有连线后，可以断开连线，也可以通过「重连」更换起点或终点。重连保留连线标识，移除该连线的旧分组引用，支持撤销和重做。空的生成节点也能提前连线，形成待执行的生成链。

连线端口只是输入关系，实际能否提交仍取决于所选模型、生成方式与素材校验。图片编辑需要已批准、启用且支持编辑的模型及有效参考图。视频的全能参考、首尾帧、编辑和延长规则见[视频接入](#models-视频生成)；音频端口不代表所有视频模型已接入参考音频。

视频节点切到首尾帧模式后，左侧有独立的「首帧」和「尾帧」图片入口。每个入口保存各自的连线，断开一个入口时另一帧保留原角色。助手清单加入画布后，清单与节点中的互换操作会更新同一对连线，确认生成时使用这对入口的顺序。

### 节点编辑与撤销

从首页打开项目后，键盘焦点进入画布。按 Enter、点击左侧「添加节点」，或双击画布空白处打开节点菜单。`Ctrl/Cmd+A` 全选节点，`Ctrl/Cmd+C`、`Ctrl/Cmd+V` 在当前画布复制粘贴选区；`Ctrl/Cmd+Shift+V` 强制粘贴已复制的节点。复制保留当前结果、全部生成版本、选区内部连线和完整分组，内部节点引用跟随新节点 ID，不续接原节点的任务。鼠标尚未进入画布时，键盘粘贴放在视口中央。

`Ctrl/Cmd+G` 打组，`Ctrl/Cmd+Shift+G` 解组。分组名称可用键盘聚焦，Enter 或空格选中，F2 改名。Delete 或 Backspace 删除选中的节点、连线或分组内容；输入框中的按键仍用于文字编辑。`Ctrl/Cmd+Z` 撤销，`Ctrl/Cmd+Shift+Z` 重做，Windows 也支持 `Ctrl+Y`。删除选区作为一次操作记录，一次撤销恢复完整选区。折叠、展开和替换素材也支持撤销。撤销历史从项目加载完成后开始，只在当前打开会话保留；刷新会保留最终保存的内容，不把项目加载本身作为可撤销编辑。

画布滚轮以指针为中心缩放，空白处左键拖动或中键拖动平移。按住 ⌘ / Ctrl 拖动框选，按住 Shift、⌘ 或 Ctrl 点击切换多选；左下角小地图可定位。滚动与拖动只挂载视口及缓冲区内的节点和连线，手势结束后保存视口。已有笔迹随项目保存并只读展示。

主题、工具栏位置和固定项、连线、网格、小地图及删除确认在当前浏览器的项目间共享；未写入共享配置的项兼容读取项目旧设置。

<a id="canvas-任务与重试"></a>

### 任务与重试

图片和视频通过统一的持久化生成任务执行。启动前先恢复全局生成历史，再同步节点状态；节点切换显示的产物与服务端任务状态分别保存。每个节点最多保留 20 条运行记录，可切换历史产物，但切换记录不会撤销上游生成。

Studio 的「更多工具 → 生成任务」按节点显示本次任务状态、图片和视频参考数量及生成版本数，支持键盘操作。尚未提交的任务可取消准备和排队，不影响其他节点；已提交的任务只能停止画布等待，后台仍会继续。停止等待后可继续等待原任务，或在完成后手动恢复结果。取消和失败会恢复先前选中的结果并保留全部版本，迟到的旧任务回执不会覆盖新的尝试。复制节点或项目不保留这些任务关联。

「重试本次任务」创建新的提交标识并复用原任务固定的参考、提示词及参数；即使当前连线已改变，也不改用新的参考。「按当前连线生成」使用当前节点配置与连线。提交回执尚未确定时先核对原任务，避免重复提交。生成请求派发前先保存节点关联及本次任务的固定输入；本机保存失败则不派发，修复存储后可重试。保存成功但任务尚未写入历史时刷新，使用保存的输入和原提交标识核对回执，不自动重发；确认没有记录后可显式重试。参考素材准备阶段刷新、尚未形成任务记录时，解除中断的节点锁定并保留原结果，检查历史后可重新生成。

重试沿用原任务保存的输入和模型。提交结果未知时，先按原提交标识核对，恢复来源素材后才能创建新尝试；不能把网络中断视为上游未接单。停止浏览器等待也不能保证取消远程任务。

生成按当前连线读取参考，分组中的文字与媒体完整展开并去重。缺失、未完成、正在生成或类型不兼容的上游会阻止提交；输入校验失败会解除节点的生成中状态，替换素材后可直接重试，刷新也不会残留按钮锁定；断开和重连后不再沿用旧模板的节点依赖。分组按依赖顺序等待每个生成节点返回结果后继续，失败停止后续节点；重新运行时使用本次上游的新结果。切换上游生成版本后，下游使用当前选中的结果。

窄窗口中的参考素材工具条会换行并保持在视口内；「替换参考素材」支持键盘触发文件选择。替换保留节点标识和连线，生成前重新校验素材类型。刷新重开会根据保留的素材重建临时预览，不复用上次页面的预览 blob 地址。

普通视频节点会提交已连接的参考音频，并按当前模型和生成方式校验。语音节点当前支持文字配音，语速取决于所选模型。高清放大使用即梦智能超清 API，支持 4K 和 8K。

画布与创作页共享模型目录及网关，项目中无需另存 API Key。实际模型 ID、协议、地址和密钥均取自所选渠道，任务查询保留原提交渠道；渠道改变时不向新渠道查询旧任务。连接测试只能证明相应接口可访问，具体模态与参数仍须按[模型接入](#models)核对。

本机 `/storage/` 图片由后端在工作区与安全路径校验后读取；loopback 完整存储地址兼容为本地路径，不放开内网下载限制，压缩传输副本不覆盖原文件。本地参考视频与参考音频需要配置对象存储并转换为上游可访问的地址。存储未配置、素材失效或转换失败时应提示错误，不能漏掉素材后继续生成。

### 保存与深度处理

画布项目结构保存在浏览器 IndexedDB `beike-canvas-projects`，写入按队列串行执行，只保存改动项目，加载完成后才保存。仅打开和查看项目不会改变修改时间或保存版本。两个窗口编辑同一项目时，较旧窗口的保存会提示冲突并保留窗口内的编辑，可先导出副本再重开。旧 localStorage 项目迁移保留备份，项目删除时同步移除对应的备份条目。保存失败会提示；清理浏览器站点数据会丢失本地项目结构，服务端媒体任务记录不能还原全部节点布局。

首页最近画布在桌面宽度下固定为一排四列：一个新建入口和最多三个最近项目，新建卡片不随项目数量扩宽。项目名称叠在封面底部。「全部画布」跳转到资产页并选中画布标签（`?view=assets&tab=canvas`），展示完整网格、搜索、时间范围、修改或创建时间排序、修改日期与导入恢复入口。链接支持刷新恢复与浏览器前进后退。小屏按两列或一列排列。首页画布模式只展示最近项目与创作工具小卡片，不设置创作想法输入栏或左侧创作推荐大卡片。项目卡片可重命名、复制和删除。电商视频 · 新版、封面生成和电商图文是系统内置、供内部使用的画布，按固定项目 ID 保护，重命名后仍不能删除，复制出的普通项目可以删除。新浏览器使用内置工作流初始化，已有项目沿用原画布。`Ctrl/Cmd+S` 保存当前画布，失败后可重试保存。项目读取失败时先重试读取，不使用旧备份或空列表覆盖现有项目。普通项目确认后永久删除，写入失败会恢复项目供重试。复制会保留节点、连线和生成版本，并独立复制项目范围内的素材缓存，不续接原项目进行中的生成任务。

工具栏的「导出项目」生成完整 ZIP 备份，保留节点及尺寸位置、连线与参考关系、分组、文本批注、笔迹、视口、生成参数、媒体及项目内已保存的生成版本，并兼容旧画布项目的数据格式。只备份项目中仍保留的结果，不包含已删历史、撤销栈、正在执行的远程任务、全局账号、模型配置或项目外的资产库。普通附件、PDF、3D 文件及第三方软件的任意 ZIP 不属于本备份格式的支持范围。素材无法完整读取时不提供部分成功的备份，可修复素材后重试。备份和素材总量限制为 500 MB，恢复还受浏览器可用存储空间限制；旧画布的内嵌媒体编码会比 ZIP 素材占用更多本机空间。空间不足或写入失败时保留原有项目，释放空间后可重试。

资产页画布标签的「导入与恢复项目」及画布「更多工具」中的「导入与恢复项目」共用恢复流程，支持贝壳完整 ZIP、旧画布 `nodes/edges` 项目 JSON 和旧工作流 `nodes/connections` JSON。JSON 不保证自带媒体，素材地址必须可读取；无法读取时拒绝恢复。先校验全部素材、节点与连线，再另建项目，不替换当前项目。旧 JSON 中的远端素材会先缓存；缺失素材、损坏文件或本机写入失败会保留原项目并提供重试。恢复不续接原生成任务。恢复后的缓存素材按新项目独立保存，打开时解析为临时预览地址，保存使用持久化引用；旧数据中可跨刷新的内嵌媒体继续兼容。早期没有视口的项目按节点自动适配，刷新后可重新打开。

旧 ZIP 的分镜仍指向原片旧地址时，恢复会核对包内视频与可读取的原片。两份文件逐字节一致时沿用已保存的遮脸分镜及连线，无需重新抽帧。若同时存在引用同一张图、覆盖同一段画面且没有独立输出连线的重复页，恢复会保留其节点和图片，并将未能核对原片的重复页停用。原片已替换或无法确认时，仍按当前原片核对分镜。

深度图片、深度视频由 Go 接口调用 Python 推理环境；安装及检查步骤见[部署说明](#deployment-深度图片与视频环境)。

WorkBuddy 或 Codex 可以通过[画布远程 MCP](#canvas-mcp)创建线上草稿并保存提示词修改；打开草稿链接会进入可编辑的本机副本。

<a id="canvas-商品画布工作流"></a>

### 商品画布工作流

从「画布 → 新建画布」选择「商品短片」「商品图文」或「商品封面」，建立已连接的独立项目。三类流程复用素材、文字、图片生成、视频生成、语音、预览与本机下载节点；创建、复制和打开不调用模型。

右侧助手将商品素材、确定标题、商品事实摘要和补充要求写入输入节点，由工作流内的技能或文字节点构建最终提示词，再调用下游生成节点。回复卡片支持进度、定位与停止；封面由 `useCoverWorkflowHost` 调度，图文与短片由 `useCommerceWorkflowHost` 调度。工具权限和会话恢复见[助手执行机制](#assistant-runtime-工具与上下文)。

| 工作流 | 生成分支与详细规则 |
| --- | --- |
| 商品图文 | 场景设计 → 场景图，以及发布文案；见[图文输入、技能与历史兼容](#workshop-reference-generation)。 |
| 商品短片 | 分镜 → 首帧 → 视频；可选独立旁白单独生成与下载。素材和脚本管理见[电商视频](#video-sales)。 |
| 商品封面 | 标题确认 → 封面技能 → 成图与对照、质检、下载；单张及批量导入见[封面](#poster)。 |

图片、视频和音频以实际格式下载，文字连接本机下载节点导出 TXT。旧业务项目迁入原生编辑器时保存 `legacyScene`、业务草稿和已有成果；重新打开时只按原批次或任务标识查询未完成结果，不自动重做。旧独立工作台的批量导入、审核、字幕编辑与成片页面不再作为当前操作入口。

项目创建、复制、恢复和重命名会避免重名，重复名称使用「 · 02」起的后缀。历史默认名称兼容为商品短片、商品图文与商品封面，自定义名称保留。删除项目或成果卡片不据此删除服务端批次、上传素材或原模型任务。

<a id="canvas-素材库与媒体恢复"></a>

### 素材库与媒体恢复

主导航资产库与画布左下角素材库使用同一份媒体索引，可按文件夹、类型或关键词浏览收藏、本机及工作区媒体。素材不会因被画布引用而自动收藏；生成结果按任务归属在生成历史中查看。目录数字为该目录及子目录的去重素材总数，多视角场景计一项。场景按室内/室外分类，人物按性别与年龄分类，声音分人声与 BGM；多视角卡片的预览、收藏及上传使用当前选中的图片。

素材库的文件和文件夹导入接收图片与音频，文件夹导入保存相对目录并跳过视频。视频可直接拖入画布或通过上传素材节点导入，单文件上限为 63 MiB。导入为一次性操作，本机素材索引、收藏及自建分类保存在当前浏览器，不能当作文件系统持续同步。

空的上传素材节点提供「上传素材库素材」，已有素材时可从「从素材库替换」选择。左下角打开素材库时，以当前选中的上传节点作为点击替换目标；素材卡片也可拖到目标上传节点，保持节点 ID 与连线。拖到空白处或生成节点不会替换其他节点，也不会自动新增节点。

自建分类支持新建子分类、重命名、移动和删除，变更同步子分类与收藏关系。移动不能选自身或子分类，同名或类型不符时拒绝。批量移动作用于当前完整筛选结果；在文件夹内移动只替换该目录及子目录归属，其他归属保留。「全部文件夹」内移动统一归入目标分类。删除分类移除其收藏关系，原始媒体仍保留。

素材卡片删除的是对应来源的资产记录；同一媒体有多个来源时选择要处理的记录。可编辑媒体提供「替换原文件」，保留资产 ID、名称和分类；多视角只替换当前视角，脚本与只读资产不提供该操作。重新选用时使用新文件，已经放入画布的引用仍由原项目管理。

项目重开按项目素材缓存恢复临时 Blob 地址、历史版本和预览选择，远程稳定结果保持原地址；视频海报独立缓存。相同旧 Blob 地址只核对一次并限制并发，类型按实际 MIME 修正。没有缓存且已失效的素材明确提示重新导入。导出单个项目复用同一素材库连接。

可见视频按队列生成静态首帧，最多同时解码一个，封面最大边 360 像素；离开视口取消排队，关闭项目释放播放器。场景编辑约 160 毫秒合并同步，平移缩放停止约 450 毫秒后保存；手动保存、返回首页或页面隐藏时立即提交待保存状态。多节点拖动在松开时补齐最终位置，取消拖动和失效项目不提交位置。

作品流保存当前可见节点、连线与媒体地址的只读快照，同一画布再次同步更新原作品；后续编辑不自动改变快照。临时媒体先存入已配置存储，其他地址仍可能失效。作品流保存在当前浏览器，不等同于公开发布或完整项目备份。

### 画布对话助手

项目 AI 对话按画布 ID 归档，不列入普通对话，也不参与其 24 小时清理。选中节点、从节点菜单引用或输入 `@` 可提供本轮上下文；最多 8 个节点，其中图片与视频分别最多 4 个。隐藏、折叠节点不进入引用与摘要。移除全部引用后可重新跟随选区，重试使用原消息快照。

生成任务同样按项目保存，不改变普通对话的当前选择。明确恢复历史任务时，按本地或上游任务编号归回原项目，并移除旧普通会话中的重复引用，旧会话的其他内容保留。缺少项目归属的早期记录继续保留，不按标题或提示词自动搬移。

助手可以将分镜整理为可编辑的生成清单。「加入画布」只创建草稿；确认生成后先保存节点、参考连线与任务关联，再提交选中任务。进度及结果写回原节点，可从回复定位、预览或打开原项目历史；刷新沿用回执，明确失败的条目重试沿用原节点。完整规则见[助手执行机制](#assistant-runtime)。

项目对话圆钮和语音合成是独立能力，打开对话不启动麦克风。

<a id="canvas-全能参考视频复刻"></a>

### 全能参考视频复刻

电商视频默认用 01 原片、02 白底商品图、03 目标人物图。原片自动抽帧并遮脸，分镜页进入 05。02 和 03 直接进入 06，可在分析前生成一张白底试穿三视图。07 只接收一张试穿图与 05 文字分镜，确认提示词后生成。已有合格的试穿图时，可上传为图片节点，断开 06 再接入 07。原声合成按需执行，剪辑时间线可另行添加。

上传或替换原片后，保存事件自动触发本地抽帧和遮脸。默认每 0.5 秒一帧，超过 30 秒时每秒一帧，每页 16 格。原片素材身份用于去重，刷新 Blob 地址不会重复抽帧。人脸检测使用内置 MediaPipe，检测失败时停止。可放大检查遮挡，并通过分镜图片的「人脸打码」工具补涂。标准白底四栏人物卡仍可在 03 节点使用人脸打码，素材库原图保留。

05 结合候选切点、核验帧和遮脸分镜页分析原片，把各镜的场景、道具、光线、机位、动作、视线和切点写进可执行分镜。按 02 商品把每镜的旧服装替换成目标服装，说明实际可见的结构、材质和人物与商品的互动。全片一致性及执行片段依赖具体文字描述。手动换装过的分镜页也仅供 05 使用。

06 默认生成一张横版高分辨率试穿图，在同样的白底、光线和比例下展示同一人物穿着目标商品的正面、侧面和背面。02 提供颜色、纹理、领口、扣件和版型，03 提供身份和体态。更换商品或人物参考后重新运行 05 和 06。旧开场图及成片结果保留，旧开场图退出默认生成连线。

07 的发送键旁有「优化提示词」按钮。点击后按所选视频模型和生成模式匹配对应技能，展示可编辑的优化稿。「应用优化稿」仅保存确认文本。模型、参数、分镜及参考输入一致时，发送直接使用已确认的稿件。未先应用优化稿时，发送仍按节点设置运行生成前优化。新成片所用的技能、版本、文本模型和提交稿可在「…」的记录中查看。静音与保留原声模式以静音参数生成，生成声音须有已确认的台词和声音要求。

原声合成只读取直接连接的片段并按顺序拼接，再回贴原片音轨；浏览器实时导出 WebM，运行时保持页面可见。逐段读取并释放视频，原声短于画面时尾部静音；原片音轨会完整解码到内存，无音轨或不可解码时提示直接下载片段。新台词不能用旧原声替代。

剪辑时间线连接视频后可定位播放头、拖动入出点，`Ctrl/Cmd+B` 或 C 切片、Q/W 设置入出点、N 切换吸附、左右键移动一秒；片段边界和裁剪结果至少保留一秒。时间线用于修剪与预览，原声合成不读取其修剪结果；浏览器没有旧桌面版的时间线合并导出或去字幕服务。

视频工具的深度转换提供短边 480p 标准模型与 720p 高清模型，保留宽高比，原片最多 30 秒；需要本地深度推理环境。原生编辑器不依赖旧桌面代理、Comfy 服务或本地下载接收器，未接入的工具不提供新建入口；历史专项节点的内容、媒体与有效连线按兼容规则保留。

#### W3 首帧复刻兼容

W3 模板使用原视频、商品图、人物图、背景图四项输入，默认秘塔 MiniMax-H3、首帧模式、768P、15 秒、静音，关闭额外的视频提示词优化。05 分析四项素材并输出一条完整 15 秒分镜，06 只接收一致性与首帧描述生成单张首帧，08 只连接分镜和目标首帧，不上传原视频、三张原图或音频。原片抽帧用于人工检查，视频结果直达预览和保存。

「一键运行W3复刻」按 05 → 06 → 08 执行，最后去音轨并校验 15 秒、768P；运行时保持画布打开。四项素材、连线、模型和参数先校验，修改输入会停止后续步骤。停止只阻止后续提交，已受理任务仍可在生成历史核对；无声处理失败可单独重试。

视频已提交后刷新按原提交编号恢复，点击「继续无声交付（不重新生成）」沿用原视频回执，即使上游素材或连线已删除也不重新生成。旧项目自定义片段、参数、已有结果及有效节点保留，模板升级不把旧任务当作新任务执行。

### 文字与配音回执

旧图层拆解占位卡显示停用状态，已有图层结果仍可在原画布中查看。

画布文本生成和05原片分析在发送前，按工作区、项目和文本节点保存操作标识，并确认节点场景已保存。重新运行、原生协议重试、刷新和跨标签页都先核对原操作；结果未知、响应损坏或回执不存在时只查询，不换键补发。恢复查询先于当前模型和参考素材校验，因此原模型被移除或参考素材失效不会触发新调用。旧节点缺少可核对的操作标识时停止提交。复制项目或节点不继承文本操作。

文本后端保存整次操作、最终结果阶段和05观察阶段的独立回执，同工作区同标识以数据库原子领取。观察阶段结算未确认时不进入改编；浏览器断连后继续完成已领取的操作。最终阶段结果已保存但外层回执结算失败时，可查询恢复最终结果；只保存了观察结果时，返回观察内容和结果未知状态，不自动重新观察或改编。点击「查询回执」后，画布立即查询原操作。回执仍在等待最终结果时，每两秒查询一次，单次等待最多 30 秒。收到最终结果后更新节点正文并保留原生成要求。

上游明确返回 HTTP 401 时，文本请求按鉴权拒绝结束，并提示检查当前模型渠道的密钥。历史上被标成结果未知的同类回执也按原操作核对后解除恢复状态；查询本身不重新调用模型，修正密钥后再手动生成。

07视频提示词优化与视频生成前优化分别保存独立的阶段操作，按工作区、项目、节点及阶段隔离。首次调用前持久化操作标识、原输入绑定与技能版本，并确认场景保存；本机快照不保存渠道凭据。后端复用文本接口的原子领取与整体／最终阶段回执。响应丢失、损坏、结果未知或回执暂不可用时，始终查询原标识，不因修改参数、切换模型、刷新或跨标签页而换键调用。

优化恢复先于当前模型、技能与素材校验。07恢复成功后保存为待确认草稿；视频前优化恢复只取回原稿，不自动提交视频。原输入已变化时不将旧稿绑定为新输入；原操作终态已确认后，用户可再次明确发起当前输入的优化。已完成阶段也会保存本机结果，避免场景写入失败后再次调用模型；场景保存成功后才解除恢复标记。缺少原标识或快照的历史未知操作停止提交；复制项目和节点不继承原操作身份。

画布配音在调用前按工作区、项目与节点保存独立操作标识，等待项目保存成功。断线、停止等待、刷新或修改文本、音色与模型后，未知结果仍只核对原标识；查询失败、记录暂缺或本机存储失败不创建替代操作。明确终态后用户再次主动生成才建立新操作；复制、导入副本清除任务关联并保留已有音频。

配音用量归属在提交前固定，正常结果、原操作恢复和已完成本地回执合并到同一条记录。缺少历史归属的旧操作只恢复音频，不按当前渠道补记；清空统计后旧回执不恢复旧用量。

### 实现入口

| 职责 | 代码位置 |
| --- | --- |
| 编辑器与项目入口 | `src/client/features/canvas/CanvasWorkspaceView.tsx`、`src/client/features/canvas/components/editor/InfiniteCanvasEditor.tsx` |
| 节点拓扑与原子更新 | `src/client/features/canvas/model/canvasGraph.ts`、`src/client/features/canvas/store/useCanvasStore.ts` |
| 画布归档导入与导出 | `src/client/features/canvas/application/canvasArchiveStorage.ts` |
| 生成与恢复 | `src/client/features/canvas/model/studioGeneration.ts`、`src/client/features/canvas/hooks/useCanvasGenerationSync.ts`、`src/client/features/canvas/hooks/useNativeStudioCommands.ts` |
| 商品与复刻工作流 | `src/client/features/canvas/model/creativeWorkflowProjects.ts`、`src/client/features/canvas/model/videoWorkflowProjects.ts` |
| 生成接口 | 图片、视频、文字与配音分别使用 `/api/generate/image`、`/api/generate/video`、`/api/generate/canvas-text`、`/api/generate/audio`，协议与渠道见[模型接入](#models)。 |

<a id="canvas-mcp"></a>

## 画布远程 MCP

WorkBuddy 和 Codex 可使用同一套工具搭建贝壳 Studio 画布、修改提示词并保存线上草稿。工具只写画布草稿，不上传素材、不调用生成 API、不提交任务。打开链接后，当前浏览器按草稿版本创建一份 Studio 项目；同版本重开沿用已编辑的副本，线上版本更新时另开一份，浏览器里的编辑不会反写到线上草稿。已有本机项目不迁移。

### 在贝壳服务端启用

1. 按[部署说明](#deployment)部署新版本，并通过 HTTPS 访问贝壳。使用 Nginx Basic Auth 的部署需要同步最新 HTTPS 模板：只在精确路径 `/api/canvas/mcp` 关闭 Basic Auth，将 Bearer 令牌转交 Go 后端；页面和草稿读取接口仍沿用原鉴权。
2. 在用于编辑草稿的浏览器打开贝壳网页。在该页面的开发者工具 Console 中运行以下代码，得到工作区 ID。这个值是工作区密钥的 SHA-256 摘要；不要复制或发送工作区密钥本身。

   ```js
   const secret = localStorage.getItem('beike_workspace_secret')?.trim();
   if (!secret || secret.length < 32) throw new Error('请先打开并加载贝壳首页');
   const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(secret));
   console.log(Array.from(new Uint8Array(digest), n => n.toString(16).padStart(2, '0')).join(''));
   ```

3. 在服务端运行环境填入以下三项，然后重启服务。用 `openssl rand -hex 32` 单独生成 MCP 令牌；它只用于此连接器，不是贝壳登录令牌。

   ```dotenv
   CANVAS_PUBLIC_URL="https://beike.example.com"
   CANVAS_MCP_WORKSPACE_ID="填入上一步得到的 64 位十六进制工作区 ID"
   CANVAS_MCP_TOKEN="填入独立生成的 MCP 令牌"
   ```

   当前每个部署只绑定一个工作区。清除网站数据后，浏览器可能生成新的工作区密钥；仅修改配置不会迁移旧工作区的草稿。开发环境可使用 `http://127.0.0.1:3000`，此时沿用项目的本地工作区，无需设置工作区 ID。

### 添加到助手

在 WorkBuddy 的「专家 · 技能 · 连接器 → 自定义连接器」中添加远程 MCP。传输类型选 Streamable HTTP，地址为 `https://beike.example.com/api/canvas/mcp`，请求头设为 `Authorization: Bearer <MCP 令牌>`。支持编辑 MCP JSON 的版本可使用以下配置，实际令牌只填在私有客户端配置中。参见 [WorkBuddy 官方连接器说明](https://open.workbuddy.cn/docs/connector)。

```json
{
  "mcpServers": {
    "beike-canvas": {
      "type": "streamableHttp",
      "url": "https://beike.example.com/api/canvas/mcp",
      "headers": { "Authorization": "Bearer <MCP 令牌>" }
    }
  }
}
```

在 Codex 中，将相同的令牌设为 Codex 进程可读取的 `BEIKE_CANVAS_TOKEN` 环境变量，再注册：

```sh
codex mcp add beike-canvas --url https://beike.example.com/api/canvas/mcp --bearer-token-env-var BEIKE_CANVAS_TOKEN
```

如果使用桌面版，确保从桌面启动的 Codex 也能读取该环境变量。注册后在新对话试一句：

> 用贝壳画布现有节点搭一个 15 秒竖屏服装短片：商品图和人物图接首帧，首帧接视频，视频接预览，旁白独立。先创建草稿，再把视频提示词按 Seedance 的镜头动作和时序改写，返回贝壳链接。

### 工具行为

| 工具 | 用途 |
| --- | --- |
| `canvas_list_nodes` | 查看首版节点及连线类型。模型、生成模式和素材在编辑器中设置。 |
| `canvas_create_draft` | 校验节点、连线与基础参数，自动布局，保存线上草稿并返回链接。 |
| `canvas_get_draft` | 读取当前版本、结构和提示词修改记录。 |
| `canvas_revise_prompt` | 保存助手写好的优化稿和理由，按版本防止并发覆盖，保留初稿。目标模型仅记录改写依据。 |

素材节点先留空。比例和时长是草稿参数，实际生成前由编辑器按启用模型检查。打开链接需要贝壳网页的登录和对应工作区；链接本身不携带授权凭证。

<a id="video-sales"></a>

## 商品短片与电商视频素材

### 当前短片流程

从「新建画布 → 商品短片」进入原生节点项目：商品参考图和已核实的商品信息 → 短片分镜 → 首帧 → 视频 → 预览与下载。独立旁白为可选分支，单独生成文案、配音及下载。默认模板为 5 秒竖屏首帧流程，具体时长、模式、画幅和声音以节点中选定模型的实际能力与用户要求为准。

右侧助手通过 `useCommerceWorkflowHost` 调度原生节点，将商品素材、事实摘要与补充要求写入输入；分镜、首帧和视频由各自节点执行。打开、复制与创建项目均不调用模型，停止执行阻止后续步骤，已提交的任务仍按原回执恢复。通用操作见[无限画布](#canvas)，专用视频复刻见[复刻流程](#canvas-全能参考视频复刻)。

商品图只提供款式、颜色、结构、材质与穿搭关系，人物图提供目标身份；场景与动作按明确引用的素材或已确认文字表达。不得将商品原模特、动作视频人物或原品牌当成目标身份，不补造不可见结构或未经证实的卖点。商品采集见[采集规则](#product-collection)，视频素材数量、参考方式、参考音频及渠道参数统一见[模型接入](#models-视频生成)。

参考视频分析和视角补图使用当前画布节点。素材库展示已保存的素材和历史脚本。

### 资产库

主导航资产库与画布素材库共用媒体索引，人物和场景使用图片，声音使用音频，动作包含脚本及关联媒体。人物、场景支持生成、导入图片或文件夹；动作分类可导入视频素材，并展示已有参考脚本及其关联媒体。分类、收藏、替换原文件与画布选用规则集中见[画布素材库](#canvas-素材库与媒体恢复)。

`GET /api/sales/studio-assets` 返回当前工作区的人物、场景、动作和音色，不为人物自动关联预置人声。人物可保存 `fullBodyUrl` 与 `faceUrl` 双参考锚点；声音区分样本 `sampleAudioUrl` 和合成编号 `voiceId / ttsVoice`。只有声音样本不能被当作已完成 TTS 克隆，历史非空编号不自动改写。

在素材库替换人声音频时，服务端检测实际时长，源文件最多 32 MiB，超过 15 秒另存前 15 秒；较短样本不补长或变速，上传原件保留。入库的 `audioUrl` 与 `sampleAudioUrl` 指向同一处理结果，处理失败不保存新引用；只改名称或合成编号时不重新裁切。BGM 使用独立的时长规则。

历史项目已引用的内置配乐仍可通过 `GET /api/sales/bgm/{id}` 播放。

素材查询失败返回错误供重试，不能当作空库清除绑定。已选素材失效时保留原标识并提示重新选择；人物、场景或音色不能静默换成目录第一项。

### 参考脚本

脚本保存在 SQLite `SalesReferenceScript`，通过 `GET /api/sales/scripts` 查询，通过 `DELETE /api/sales/scripts/{id}` 删除。动作卡片以当前脚本详情展示镜号、时间、画面、动作、机位及已记录的表情、台词、字幕和衔接，可按分镜定位关联深度视频；删除卡片处理对应脚本记录，不能据此删除其他项目引用的媒体。

历史脚本中的分类字段随脚本一起保留。

### 历史数据与维护入口

`SalesProduct`、`SalesReferenceScript`、`SalesScriptTaxonomy`、`SalesPromptOverride`、`SalesMediaJob`、已有素材与任务继续按工作区保留。

历史浏览器数据可能含 `beike.video_sales.collection.v1`、`beike.video_sales.draft.v4/v3/v2`、选图、OCR 编辑、`productSummary.result`、`editedCopy` 与旧步骤字段。这些键作为历史数据保护，不再描述为当前页面持续读写的草稿协议。打开旧项目时保留业务草稿和已保存的成果。旧图文批次与电商视频后台任务的自动补查入口已退役。

| 职责 | 代码位置 |
| --- | --- |
| 当前短片工作流 | `src/client/features/canvas/model/creativeWorkflowProjects.ts`、`src/client/features/canvas/hooks/useCommerceWorkflowHost.ts` |
| 资产库与编辑 | `src/client/app/media-library/AssetWorkspace.tsx`、`src/client/app/media-library/WorkspaceAssetModal.tsx`、`src/client/features/sales/` |
| 脚本和素材 | `src/backend/internal/sales/` |
| 契约与存储 | 接口契约见 [OpenAPI](../src/shared/contracts/openapi.yaml)，数据库及素材备份见[数据库维护](#database)。 |

<a id="assistant-runtime"></a>

## 助手执行机制

贝壳助手使用自建多模型运行时。Gemini 默认使用 GenerateContent，Claude 默认使用 Anthropic Messages，OpenAI 兼容线路统一使用 Responses API，所选渠道须支持该接口。Responses 的函数调用和结果按 `call_id` 关联，同轮保留可续接的推理项。上游 SSE 会逐段发布正文和推理摘要。收到完成事件后才确认模型结果并执行完整的工具调用。所有路由使用所选渠道的地址和密钥。模型、工具、审批和运行预算分别管理。

### 生成页 Agent 对话与视频附件

Agent 按用户消息和助手回复展示，后续追问带入当前会话最近十轮文本。历史同时从当前任务和恢复的会话读取，按任务标识去重。定位明确指定的历史素材时先扫描会话，再截取文本窗口，技能过滤前的轮次编号用于定位。重试沿用原轮次已确定的素材、技能和会话边界。同一条记录只创建一次重试，之后可从最新失败记录继续。

输入栏上传视频时保留原始文件类型，发送前通过 `/api/assistant/media` 保存到工作区存储。每个附件上传成功后立即记录持久地址；后续附件失败时不请求模型，重试只上传剩余附件。普通视频分析和后续追问直接走多模态请求，不自动读取技能、创建执行计划或调用视频工具。Gemini 原生协议在总视频大小不超过 16MB 时直接接收视频二进制与正确的 MIME 类型，可读取视频本身包含的画面和声音。不支持原生视频的协议或更大的附件由后端先准备按时间排序的采样画面，再在首次请求中交给视觉模型；该路径只提供画面，不提取声音。指定的历史图、视频和文档会加入本轮素材，历史与新附件使用不同的引用名。图片和视频分别最多 4 个，超限会提示减少素材。任务同时要求使用工作区工具时，素材和工具会一起提供。

所选模型的稳定线路标识用于解析凭证和协议，上游请求使用该线路对应的模型 ID。派发前再次校验所选线路。旧记录只有模型名或原线路不可用时，可以选择可用模型，再从原卡点击「用当前线路重发」，沿用原提示词、技能和附件。

流式连接每 10 秒发送一次保活事件，覆盖视频画面准备和模型长时间思考；保活与工具事件串行写出。浏览器连接断开后，已领取的模型请求继续在原轮次内运行，仍受 10 分钟时限和停止按钮控制。生成页刷新后，已保存轮次标识的执行中任务也按原回执恢复，不直接标为失败；网络暂不可用时保留待核对并重连。生成页提交回执丢失、收到执行中冲突或服务异常、断流或缺少完成事件时，只查询原 `turnId` 的快照并等待原结果，不重新提交模型请求；恢复时校验会话和轮次归属，保留已收到的文本；快照暂时不可读或等待超时仍保留原标识和待核对状态，只有确认终态才结束恢复。明确完成后停止读取连接，避免连接关闭时的网络错误覆盖成功结果。主动停止和执行失败会保存终态、已收到的正文及原因。素材或模型配置在发送前校验失败时，不进入回执恢复。原轮次尚未被领取时，停止会封存该标识。服务端确认终态保存后才发送完成事件。

首页发出模型请求前确认轮次回执已写入浏览器存储。关闭自动保存时仍会保留已提交轮次的回执，存储写入失败时暂停发送。恢复归档时会保留已经写入的回执，删除本轮后其他标签页会拒绝重试这条记录。侧栏重试旧版明确未提交的消息时，如果原轮次返回 404，会先由服务端封存未领取的轮次。原轮次已经领取时继续核对原结果。

侧栏执行客户端工具、上传附件、提交或查询原任务前，核对服务端的会话删除状态。应用客户端工具、查询或封存失败卡、发布最终回复或恢复结果时，通过 `/api/assistant/threads/{threadId}/operation` 取得短期操作许可。许可在当前工作区内阻止并发删除，操作结束即释放。浏览器关闭或释放请求丢失时，许可最多保留 30 秒。删除先完成时，Go 拒绝发放许可。刷新后用会话列表返回的删除标识清理旧缓存。快照恢复时，未应用的工具结果可从原回复手动应用，已应用的工具结果沿用保存的应用记录。侧栏上传在 `X-Assistant-Thread-Id` 请求头绑定原会话，Go 会拒绝保存已删除会话的附件，并拒绝该会话的模型提交和封存。商品卡各自查询和重试，切换会话或发送新消息时保留已经发出的查询。

### 多步骤任务

`update_plan` 保存本轮的简短执行清单，状态为待办、进行中、完成或受阻。完成与受阻必须附结果或原因；这属于模型提交的执行记录，不是独立验证器。简单问答无需创建计划，技能受限工具列表仍然生效。

模型尝试结束回复时，如清单仍有待办或进行中项目，运行时最多提醒两次继续处理。达到预算、仍有未完成项或受阻时，保留已有结果并把本轮标为未完成，不记录成成功。计划随工具事件持久化；跨轮继续时仍需重新核对真实状态。

<a id="assistant-runtime-工具与上下文"></a>

### 工具与上下文

画布侧栏通过同一个运行时发起对话。项目会话标识绑定画布 ID，模型收到本轮引用的正文和媒体、有限的其他节点摘要及连线，重试读取原消息中的快照。`prepare_canvas_drafts` 每轮最多返回一组草稿，分镜默认逐镜给出图片生成项，参考 ID 来自本轮已引用节点。用户在回复清单确认后，客户端核对原会话和画布，先保存节点、连线和任务 ID，再持久化提交回执并发布任务。画布按同一任务 ID 同步进度、失败原因和结果。

首尾帧视频草稿用 `frameReferences` 将两张 `@` 引用图片分别绑定到首帧和尾帧。清单支持预览、更换和互换两帧。「加入画布」保存可编辑节点及其连线，确认生成才提交视频任务。提交参数和画布连线均使用确认时的帧顺序。

画布商品工作流（`poster` 商品封面、`workshop` 商品图文、`sales` 商品短片）由侧边助手统一调度：打开对应画布时，编辑器注册无界面工作流宿主（`useCoverWorkflowHost`、`useCommerceWorkflowHost`）。每轮快照中的 `workflow` 只携带紧凑状态摘要（工作流类型、各分支就绪与忙碌状态、画幅、素材与事实摘要是否存在、节点当前所选模型名称，以及封面待导入批次摘要 `stagedBatch` 与已挂载批次统计 `batch`）；大批量逐行状态与失败原因不默认塞入每轮系统提示，按需通过只读工具 `inspect_canvas_workflow` 筛选分页读取。`run_canvas_workflow` 每轮最多调用一次，需要逐轮审批，只转达目标分支／批次阶段、主标题原文、商品事实摘要、补充要求、本条消息图片序号与合法画幅（表格批次画幅跟随各行，服务端拒绝传入 `folderRatio`），不接受模型自写的最终提示词或模型 ID；激活 `cover-prompt-writer` 或 `beike-ugc-product-sales` 技能时仍保留这两个画布调度工具。客户端核对原会话与画布后，把附件或暂存批次写入工作流输入节点，统一交由工作流内的技能／文本节点构建提示词并调用下游生成节点。同一 `operationId` 在本地登记回执，断线重放或刷新恢复不会重复提交；进度、定位节点、停止、失败重试与批次 ZIP 导出统一显示在回复卡片与画布节点上。

助手工具定义以 `src/shared/domain/assistant/tools/defs.ts` 为准，并导出到 `src/backend/internal/assistant/assistantTools.json` 供 Go 构建时嵌入。图像反推、视频规格和抽帧在服务端执行；抽帧结果会作为下一轮的视觉上下文，每次抽帧最多 24 张、合计 8MB；超过大小预算的帧不进入视觉上下文。全片分镜按实际时长均匀采样，结果包含采样时间；采样位置不是精确切镜点，可针对时间段补抽。抽帧输出使用独立文件名，保留之前的抽帧结果。

技能统一管理在全局“技能”入口，用途分为「创作技能」和「Agent 运行技能」：前者用作品卡片与完整文件详情呈现，后者用分类双列列表与中文规范呈现。工作室可通过 `meta.kind` 保存展示类型；旧包声明工具、执行步骤或参考规范时优先按运行技能兼容；其余旧创作包按既有体裁、封面元数据识别。新包将用途显式保存为 `meta.kind` 与 SKILL.md 的 `kind`，导入时保留包内声明。技能页主导航为创作与 Agent，归属和分类为同一行次级筛选；仅单一分类时不展示分类控件。创建与导入统一收在创建入口。内置创作示例可复制为自定义技能后编辑；复制时产生新 ID，保留原技能正文与附属资料。执行场景仍按助手/电商图文区分，用途类型不改变接口、技能 ID 或工具权限。自动 `skillCatalog` 仅包含运行技能；创作模板由用户显式选用后通过当前技能正文与资料快照应用，不能自动混入运行技能目录。运行技能的“本次指定”只影响当前消息，取消指定不代表从自动目录停用。`/api/catalog/skills` 统一返回当前工作区的助手技能和可见电商图文技能；助手正文与附属文件持久化到服务端，电商图文沿用原记录 ID 和官方隐藏/恢复规则。收藏按工作区单独保存，不修改技能内容或创建官方副本。首次加载幂等导入旧浏览器技能与收藏，保留原缓存；同 ID 内容冲突另存副本，已删除技能不会被旧缓存复活。

保存技能只更新技能库。助手点选后保留当前消息的技能内容；工作区图文技能保留原记录与显式选择，当前原生画布输入和后台类目分析的区别见[电商图文](#workshop-reference-generation)。新发送的助手消息记录正文、工具上限、内容版本与当时的资料快照，重试沿用已发送资料；历史消息不跟随技能编辑更新。

内置运行技能以独立 `SKILL.md` 文件包为真源，使用指南、文件阅读器与执行正文同源；顶部「技能文件」入口解释目录和导入限制，详情支持文本包 ZIP 导出。「通过 Agent 创建」将需求带入技能创建器对话，需用户发送后才调用模型。`read_skill_file` 通过 `skill_id` 隔离不同技能的同名文件，长文件按 `nextOffset` 续读，已发送的资料快照不被目录新版覆盖。目录、编译命令和能力边界见[技能包维护](#skills)。

选中的技能把主指令和资料目录放进系统提示，并作为本轮工具上限。请求另带 `skillCatalog`：系统提示只列出各技能的名称、用途和 id。用户点名或任务明显匹配时，主代理调用 `read_skill` 读取正文和资料路径，再用 `read_skill_file` 按路径读取细则。目录最多 16 项；内置技能传固定版本引用，由 Go 按需从构建时的内置快照读取，版本必须一致。自定义包的正文与资料仍遵守 120,000 字总预算，超出后的后续技能只保留名称和用途。已发送或点选的历史快照优先，不被内置目录覆盖。未点选技能时，读到声明了工具的技能后，后续调用收窄为这些工具的并集，并始终保留 `update_plan`、`read_skill`、`read_skill_file`、`read_tool_result`。已点选技能的工具列表不能被 `read_skill` 扩大。

请求可以带 `mcpServers`，可选 `headers` 只发给该服务，不进入模型上下文或日志。后端先完成 MCP `initialize` 与 `notifications/initialized`，保存 `Mcp-Session-Id`，再按 cursor 调用 `tools/list`。工具名形如 `mcp_服务__工具`。schema 不超过约 8KB 的工具最多直接暴露 8 个；其余用 `search_mcp_tools` 检索，并用 `load_mcp_tool` 把 schema 加入后续轮次。只有明确 `readOnlyHint` 且没有 `destructiveHint` 或 `openWorldHint` 的外部工具可以和其他只读工具并行。返回给模型的是文本；图片二进制不进入文本，小图在单轮 20 张、合计 5MB 的视觉预算内交给下一轮。工具列表按入口能力筛选。创作页处理批量生成请求，助手侧栏另支持切页、载入生图草稿、载入电商图文和修改架构。`spawn_subagent` 在当前回合内启动最多 2 轮的子任务，子任务将正文、完成状态和停止原因返回给主任务，子任务正文不写入父轮回复。子任务不能再拆分，也不能读取技能或调用非只读外部工具。

相同参数重复调用超过上限会拒绝该次调用，并要求调整参数或复用结果，其他工具仍可使用。总轮次、调用数、截止时间限制仍有效；不会无限重试，也不会自动重放可能计费的生成操作。

超过 12,000 字符的单条工具输出存入本轮结果库。累计工具文本超过 48,000 字符时，将更早的输出换成摘要预览与读取索引，保留最近四条。`read_tool_result` 可分页回读全文；只有开放该工具才进行这种处理。用户消息、推理字段及工具调用与结果的配对关系不被切断。这是工具文本预算，不是完整模型 token 窗口估算；结果库仅在当前轮有效。

流式工具调用按上游索引组装，保留参数与模型附加字段。空回复、缺少结束标记、长度截断及上游中止均不算成功，不执行截断的工具参数。非流式降级遵守相同结束状态检查；通道不支持工具时明确报错。

`gateway` 读取上游 SSE，将正文或推理增量交给助手运行时。运行时先向客户端发送 `item/started`，再发送 `item/agentReasoning/delta` 或 `item/agentMessage/delta`，回合文本收齐后用同一个 `itemId` 发送 `item/agentReasoning/completed` 与 `item/agentMessage/completed`。完整思考文本仍会再发一次 `thinking`，供尚未接增量事件的界面使用。工具开始与结束同时发送 `item/toolCall/started`、`item/toolCall/completed` 和原有的 `tool_call`、`tool_result`。审批结束发送 `item/approval/resolved`。

助手每次调用只提交一次上游请求。上游失败时，助手保留已收到的正文和推理片段，返回已移除凭据的服务商错误。浏览器连接中断后，可通过原轮次 ID 读取快照。

### Gemini 与 Claude 原生上下文

原生内容块及思考签名只在服务端保留，下一次同模型、同协议调用完整回传；签名不会拼入正文或发送至客户端。并行工具的结果先成组返回，再追加工具产生的图片。缺失参数、断流、截断或安全拦截均不能执行工具。原生图片下载使用安全出站校验，模型密钥不发给图片来源。

跨回合仅恢复已完成的最终回复原生内容，并校验工作区、会话、模型、协议、渠道地址与凭证摘要；不会从浏览器展示历史重建带签名的工具调用。上下文压缩只替换已完成的历史，不拆开本轮工具调用和结果。型号能力与档位规则见[文本协议与思考强度](#models-文本协议与思考强度)。

### Agent 提示词批量生成

首页直接提交的图片、视频和音频任务也归入「创作对话」，可以从侧栏打开原提示词、进度和结果。图片提交中断后，刷新会按原任务标识查询结果。普通会话满 24 小时且任务结束后会清理会话，已生成的媒体仍可在「历史 → 生成结果」查看。

生成页 Agent 和助手侧栏共用图片／视频清单。整轮回复完成后，从闭合提示词代码块提取条目；支持明确的 `image-prompt`、`video-prompt` 标签、中文编号标题、比例、像素尺寸和视频时长。普通程序代码、示例、负面词附录和未闭合代码块不进入可执行清单。同文不同交付项仍保留为独立条目；依赖其他生成结果的条目必须先补齐素材。

展开“选择并行生成”可勾选、编辑提示词、修正媒体类型和参考素材，并分别设置图片／视频模型。每项生成一份，一次最多 30 项；先校验整组选中项，再建立任务。图片编号沿用来源附件位置，视频图片／视频分别编号；首尾帧模式要求恰好两张图片。参考素材固定取原回复上下文，不读取后来输入栏里的素材。保存清单后，自然语言追问也使用保存的正文和参数。

自然语言如“把上面这些全部生成”“只生成第 2、4 项”通过 `trigger_generate_batch` 请求提交。客户端携带当前会话最近最多 8 组清单摘要（每组最多 30 项），模型只传 `sourceId` 和 `entryIds`，不重写提示词。服务端验证归属、上限与技能工具权限，并返回 `generate_batch` 客户端动作及 `operationId`。工具回执仅表示已请求，不表示已经提交或生成成功；浏览器校验明确的用户生成指令、来源会话、模型与素材。询价和假设性问题不提交任务。断线遗漏的动作显示为待核对，用户可回原清单确认。助手侧栏的 `trigger_generate` 只载入单张草稿。

媒体提交默认并发 3 路，可在清单内设为 1–6 路，设置保存在当前浏览器。Agent 对话使用独立串行通道，音频、深度等任务保守串行。异步视频取得上游任务 ID 后独立轮询，同步图片可重叠提交；并发限制的是提交请求，不承诺上游同时完成。删除或取消时中止对应请求，直到原请求结束才释放执行位置。

按钮、单项操作和自然语言共用来源条目提交回执。任务快照和回执通过一次浏览器存储写入保存，写入确认后发布任务。支持 Web Locks 的浏览器会串行处理各标签页发起的批量提交。历史恢复未完成、回执损坏或存储失败时阻止新提交。重复事件、重复点击和恢复后重放不会重新提交已有条目；原任务丢失时保留“提交记录待核实”，不自动补发。Agent 结果保留在原生成会话，侧栏预先分配目标生成会话，并提供“查看本组结果”。回执保留不受普通历史自动保存开关影响；清除浏览器数据会丢失本地关联，应先核对已有任务。

视频接口在调用上游前，按工作区和客户端任务标识原子领取并保存回执；同标识不同参数返回冲突，同标识重复请求只返回原操作。`GET /api/generate/video?taskKey=...` 查询本地回执，拿到 `taskId` 后继续原任务查询。网络异常、响应丢失及提交结果未知均保留待核实，不自动重新发起计费请求。旧调用方未提供客户端标识时由服务端分配标识，无法保证丢失该标识后重新 POST 的跨请求防重，因此客户端必须持久化并复用原标识。

### DeepSeek 兼容

官方路由的思考模式移除不支持的 `tool_choice`，并将工具调用消息的空 content 规范为字符串。连续工具轮保留 `reasoning_content`，普通历史中的已保存思考内容也通过消息构建器回传；非流式回复使用相同规则。早期对话仍可能由会话记忆压缩，未保存的历史思考不能恢复。

### 验证与边界

正式回归测试保留在源码旁的 `*.test.ts` 和 `*_test.go`，使用模拟上游覆盖执行计划续跑、工具索引、推理回传、重复调用恢复、工具结果分页与异常结束，不调用付费模型。临时验证脚本、截图和一次性报告放项目外。静态检查与构建使用 `pnpm check`；真实模型的任务质量仍需实际使用评估，模拟通过不代表任务质量已经验证。

当前内置工具主要覆盖商品采集、资产查询、文档读取、受限 JavaScript 数据处理及工作区操作，不具备通用联网搜索或任意系统终端能力。工具直接执行，执行计划不能扩大可用工具范围。

依据：[OpenAI Agents 架构](https://developers.openai.com/api/docs/guides/agents-api/architecture)、[DeepSeek 思考与工具调用](https://api-docs.deepseek.com/guides/thinking_mode/)、[DeepSeek Oh My Pi 集成](https://api-docs.deepseek.com/quick_start/agent_integrations/oh_my_pi/)。

内置运行库收录 10 个固定版本的原版包，其中 5 个来自官方、5 个来自 GitHub 社区，按视频模型和生成模式匹配。视频节点和技能详情会标明来源。旧的本地编写运行包和金榜题名创作示例已移除，用户自建及导入内容保留。上游正文与引用文件保持原文，来源、固定版本、文件摘要及许可证情况见[技能库与上游来源](#skills)。视频节点在入队前按模型匹配技能，通过文本模型整理提示词，展示可编辑稿并由用户确认后才提交；无匹配技能时使用原文，不假冒官方支持。

<a id="skills"></a>

## Agent 技能库与上游来源

### 当前内置库

Agent 运行库提供模型提示词规范，创作库提供素材分析、分镜、人物设定和带货工作流。用户可自建、导入和收藏技能；全局技能库同时管理工作区图文技能。类目学习与兼容分析见[电商图文](#workshop-reference-generation)。

| 技能 | 来源 | 固定版本 | 视频节点用途 |
| --- | --- | --- | --- |
| `h3-prompt-writing` | [MiniMax-AI 官方仓库](https://github.com/MiniMax-AI/MiniMax-H3/tree/199b7d0e1fd95e7b3eafa8c15eca692534142427/skills/h3-prompt-writing) | `199b7d0e1fd95e7b3eafa8c15eca692534142427` | MiniMax H3；按首尾帧或全参考选择原版 guide |
| `sd2-pe` | [火山方舟官方分发目录](https://arkdocs.tos-cn-beijing.volces.com/skills/.well-known/agent-skills/index.json) | `0.1.0` | Seedance 2.0；主体、动作、镜头与多模态绑定 |
| `sd25-pe` | [火山方舟官方教程](https://docs.volcengine.com/docs/ark/seedance-2-5?lang=zh) | `0.1.1` | Seedance 2.5；生成、关键帧、编辑与延长分别组织 |
| `wan3-pe` | [阿里云百炼官方提示词指南](https://help.aliyun.cn/zh/model-studio/wan3-video-generation-prompt-guide) | `0.2.0` | Wan 3.0；整理原始请求，不自行扩写剧情；直接编辑模式跳过 |
| `gemini-omni-flash-api` | [Google Gemini 官方仓库](https://github.com/google-gemini/gemini-skills/tree/e1f29deb4d81af6d3e4bf6d22112e640d94015a9/skills/gemini-omni-flash-api) | `e1f29deb…` | Gemini Omni Flash；仅运行原版 Prompting 章节，SDK 脚本只供阅读 |
| `kling-3-prompting` | [aedev-tools 社区仓库](https://github.com/aedev-tools/kling-3-prompting-skill/tree/3beb4cbb2c5cd7580d9b5f945238074514e8b5a3/skills/kling-3-prompting) | `3beb4cbb…` | 可灵 3.0 与 3.0 Omni；动作、运镜、对白和首尾帧 |
| `scenario-kling` | [Scenario 社区原版](https://github.com/scenario-labs/skills/tree/e24bc7d40be97b428e7b9fd467c415366e1dd974/skills/scenario-kling) | `e24bc7d4…` | 可灵 2.6；参考输入、声音与示例中的提示词写法 |
| `scenario-veo` | [Scenario 社区原版](https://github.com/scenario-labs/skills/tree/e24bc7d40be97b428e7b9fd467c415366e1dd974/skills/scenario-veo) | `e24bc7d4…` | Veo 3.1、Fast、Pro 与 Components；连续镜头、动作、对白与环境声 |
| `scenario-grok-imagine-video` | [Scenario 社区原版](https://github.com/scenario-labs/skills/tree/e24bc7d40be97b428e7b9fd467c415366e1dd974/skills/scenario-grok-imagine-video) | `e24bc7d4…` | Grok Imagine Video 1.5；首帧/参考素材职责、动作和声音 |
| `scenario-vidu` | [Scenario 社区原版](https://github.com/scenario-labs/skills/tree/e24bc7d40be97b428e7b9fd467c415366e1dd974/skills/scenario-vidu) | `e24bc7d4…` | Vidu Q3 / Mix / Turbo / Pro；按模式选择镜头描述或参考绑定 |

项目随应用编译 15 个技能包，包括 4 个创作工作流、10 个视频提示词运行包和 `cover-prompt-writer`。技能库和助手选择器提供创作工作流和工作区自定义技能。视频提示词运行包由画布的提示词优化和视频生成节点按实际模型与生成模式匹配，助手历史草稿和完整斜杠命令继续兼容。10 个运行包中有 5 个来自官方、5 个来自 GitHub 社区。Google 包保留 Apache-2.0，其余新增社区包保留 MIT 许可证；新增包的全部文件均逐一匹配固定提交的 Git blob，再记录 SHA-256。封面包见[商品封面](#poster)。

官方分发没有附带独立许可证的包，元数据如实注明，不能补写 MIT 或 Apache 等授权。Seedance 两个 ZIP 的 SHA-256 与官方分发目录逐一核对；Wan ZIP 记录下载摘要；H3 文件逐一匹配固定提交中的 Git blob。完整来源、版本、文件摘要及下载链接保存在各包 `agents/beike.json` 的 `source` 字段。

### 贝壳创作工作流

四项工作流可在技能库或创作栏中选用。详情页显示素材要求、交付内容、三个使用步骤和可直接填入的示例；点击使用后在创作栏提供可编辑的起始需求，保留已有草稿和素材。提取须有图片或视频，其余三项可用文字或素材开始；没有有效输入时不发起模型请求。它们按当前模型配置输出可由对话生成面板识别的 `image-prompt` / `video-prompt`，用户选择模型并绑定参考素材后提交真实生成任务。

| 技能 | 输入与交付 |
| --- | --- |
| 提示词提取 | 图片直接视觉理解；视频通过物理参数、联系表和局部抽帧分析，输出逐镜提示词 |
| 电影分镜 | 故事与时长生成连续分镜、各镜视频提示词，可选关键帧图片提示词；不假称自动剪辑 |
| 人物三视图 | 人物参考图或文字设定生成固定 16:9 画幅、1×4 网格（正面/左侧 90°/背面 180° 全身 + 正面头肩脸部特写）防抽卡多风格设定板提示词 |
| 达人带货 | 商品图文、链接或商品库信息生成事实约束下的口播脚本和演示镜头提示词 |

在首页创作栏或画布助手输入框键入 `/` 或 `／` 打开技能列表，继续输入关键词筛选。用方向键选择，再按 Enter 或 Tab 确认，也可点击技能。确认时保留当前正文和素材，发送时调用技能。

人物三视图的创作设置仅提供画风锁定。技能按文字和素材自动判断参考图用途及特写配饰，画幅自动使用 16:9。创作设置只展示为该技能明确提供的控件，自动推断的参数由技能根据本轮输入处理。

四项创作工作流随贝壳发布并维护。维护入口分别是 `src/shared/domain/assistant/skills/packages/` 下的 `beike-prompt-extraction`、`beike-cinematic-storyboard`、`beike-character-three-view`、`beike-ugc-product-sales`；版本和主文件 SHA-256 参与编译校验。

### 真源与校验

技能页统一展示创作、图文和用户自建技能，使用 16:9 卡片，常规桌面四列，小屏自动减列。四项本地技能分别使用用途预览，人物三视图使用实际生成小样并完整展示人物；缺封面时使用默认封面，封面、名称可打开详情，“使用”将助手技能应用到创作栏，图文技能记录显式选择并转到商品画布入口；收藏按钮与打开详情互不触发。归属筛选为“全部 / 我的 / 收藏”，分类来自当前场景下实际存在的主分类；标签保留用于搜索，搜索同时匹配名称、介绍、作者、模型和标签。详情展示真实作者、已记录的统计、默认模型、分类与可展开的完整文件；未声明模型时显示“跟随当前创作配置”，不填造模型、使用次数或收藏数。创建菜单提供 Agent 创建、本地 Skill 导入、手动编辑，支持键盘操作；原有导入、工作区保存和运行时权限沿用同一条链路。

已导入的案例链接支持图片和视频；列表视频复用可见性与并发播放调度，减少动态效果时停止自动播放，详情打开后暂停后台预览，案例视频由用户手动播放。“我的”只包含用户创建或导入的技能，内置社区技能仍属于内置库。

内置包位于 `src/shared/domain/assistant/skills/packages/<skill-id>/`。`SKILL.md` 与上游引用文件保留原文，应用展示、来源、允许工具放在独立 `agents/beike.json`。中文简介与使用说明分别维护在 `displayDescription`、`usageGuide`，默认详情页显示中文说明，原版指令在技能文件阅读器中保留；`modelIcon` 指定对应模型标识，复用应用品牌图标，Wan 使用官网图标。不为迎合长度限制重写上游 Skill；长正文由资源阅读器分段读取。

运行 `pnpm skills:build` 同时生成浏览器 `compiledSkillPackages.json` 和 Go API 的 `internal/assistant/builtinSkillPackages.json` 内置快照，`pnpm check:skills` 校验来源元数据、原始文件摘要、工具与编译结果。修改上游正文会使摘要校验失败；升级时应从上游取得新包，核验并更新版本与摘要。页面显示来源、版本及实际许可证信息，导出 ZIP 保留主文件和附属文本文件。

自定义技能保存到当前工作区的服务端技能库，不静默改动个人 `.codex/skills`。删除内置包不删除用户导入的副本，也不覆盖历史消息中的技能快照。当前文本导入限制为单文件 256 KB、整个包 1 MB；图片等二进制素材不在文本 ZIP 备份范围内。

<a id="skills-视频生成前优化"></a>

### 视频生成前优化

电商视频在「07 生成视频」接收 05 分镜和一张白底试穿三视图。点击「优化提示词」可先应用一份按当前模型和生成模式整理的稿件，再用发送键生成。直接点击发送也可进入优化与确认流程。分镜时长、声音和素材职责按选定片段及当前连线校验。切换模型、参数或参考后需要按新输入重新确认。已结算的旧模板优化节点并入视频节点，旧稿保存在视频节点的项目数据中。

普通视频节点在用户点击生成后、加入视频生成队列前运行：解析实际模型与渠道参数 → 匹配已核验 Skill（明确官方或社区来源） → 用已启用的文本模型整理提示词 → 自动打开可编辑预览 → 用户点击“确认生成视频” → 保存本次固定输入并提交现有视频队列。优先使用当前助手文本模型，未启用时使用已启用文本列表首项。没有文本模型时提示配置或关闭优化。

普通新建视频节点默认开启，可在原生画布“更多工具 → 生成任务”按节点调整。只有当前模型与模式匹配 Skill 才会运行。电商视频复刻需要匹配 Skill 才可继续。节点显示待用、已用的技能中文名称、对应模型图标与待确认状态，点击技能按钮可查看中文介绍、用法与官方来源。切换模型或渠道时，标识立即按当前实际模型重新匹配；旧稿只作为历史记录展示。草稿复用同时校验模型、渠道、模式、素材、提示词、参数、技能与固定版本；优化或确认期间修改输入会终止本次准备，重新优化、确认后才能提交。界面注明额外的一次文本模型调用，显示优化中状态，可取消准备。优化完成只产生草稿，尚未提交视频；预览中显示 Skill、固定版本、优化模型和原文，用户可编辑后确认生成，取消或关闭不提交。刷新保留草稿并解除待确认锁定，不自动恢复为视频任务。未收录或不适用的模型与模式直接使用原文，不套用相近模型的 Skill。图片、语音、深度转换及原声合成不参与此优化。

优化仅接收文字、参考数量、编号和真实提交参数，不读取参考媒体内容；不得声称看过画面或听过音轨。全能参考分镜复刻仅提取所选片段及全片一致性，同时保留其他已连接文字中的素材用途与商品约束及其原编号；未选片段与原片观察报告不带入生成。上游 Skill 的安装、自升级命令不在这个纯文本运行环境执行。H3 只带入当前模式所需的 base 或 ref 指南。`src/shared/domain/assistant/skills/videoPromptSkills.ts` 按模型选择原版提示词章节或独立指南；原始 Skill 和脚本完整保留供阅读，MCP/SDK/CLI、账号、报价和生成操作不参与节点优化。原始提示词保留，节点记录 AI 优化稿、用户编辑稿、文本模型、技能 ID、版本及来源，任务记录保存用户确认的提交正文。支持控制扩写的线路沿用网关的保稿设置，避免再次扩写。

文本调用失败、正文为空、输出截断或超过长度限制时，视频尚未入队，不静默使用原文继续。取消或切换项目后的迟到结果不能提交任务。重试本次任务沿用已保存的正文和参考，不再次调用优化；按当前连线生成才重新优化。

### 助手执行与资源读取

详情中的“本次指定”只影响当前对话；未指定时 Agent 根据目录按需 `read_skill`、`read_skill_file`。资源按技能 ID 与相对路径隔离；历史消息快照不受当前库升级影响。分页按 Unicode 字符计数，默认 8,000、单次最多 12,000 字符。

当前每技能最多 24 个资源、单资源 40,000 个 JavaScript 字符；自动发现目录最多 16 项，正文与资料总预算 120,000 字符。内置技能目录只携带 id 和固定来源版本，由 Go 在 `read_skill` 时从同一次构建的内置快照按需读取；版本不一致会拒绝，不用当前版本替换历史快照。用户自定义包继续遵守原有消息预算。此机制不增加目录、单文件或请求预算。新增后端快照随应用重新启动加载。运行时无终端执行权限，脚本作为参考文本，不自动执行。

<a id="models"></a>

## 模型官方 API 接入与配置

> **当前平台主力模型收敛说明**：系统已全面收敛至 **37 款核心主力模型**（多模态 **15** 款 + 视频生成 **12** 款 + 图像生成 **10** 款），未接入模型已全局清理下线。完整参数核对、4 大上游渠道（Sand AI / Comfly / Soon Studio / OpenAI）Wire ID 映射与 PE 增强机制，请参阅根目录官方核对文档：`docs/models-api/README.md`。

本章说明远程模型渠道。本机安装的深度估计、人物分割、OCR 和人脸检测模型，见[本地模型目录与安装](#local-models)。

打开「设置 → API 接入 → 添加服务商」，按下表填写协议、Base URL 和对应账户的凭证，再打开对应模态的「手动添加」，选择渠道并填写模型 ID。表中的模型 ID 用于贝壳设置，实际出站 ID 的映射见备注。同名模型使用不同渠道时分别绑定，画布和 Agent 创作里选择对应的渠道条目。

连接检测用于确认服务商配置和模型列表。需要人工添加的型号可直接用表中 ID。出图、出片、工具调用等能力以所选渠道的实际请求为准。密钥填写在设置页，表中只提供公开地址与参数。

- [服务商配置](#models-服务商配置)
- [多模态对话与视觉分析](#models-多模态对话与视觉分析) · [文本协议与思考强度](#models-文本协议与思考强度)
- [生图与图像编辑](#models-生图与图像编辑) · [视频生成](#models-视频生成) · [语音合成与音频处理](#models-语音合成与音频处理)
- [现有渠道兼容](#models-现有渠道兼容) · [调用与回执](#models-调用与回执) · [接入维护流程](#models-接入维护流程)

<a id="models-服务商配置"></a>

### 服务商配置

#### 模型 ID 示例

可手动填写下列已适配的模型 ID。完整的型号匹配规则见模型目录中的 `selectionRules`。[模型目录](../src/shared/data/modelCatalog.json)

- 多模态对话包括 Gemini 4 / 3.8、GPT 6.2 / 6.1 / 6、Claude 5.5 / 5.2 / 5.1、Grok 4.7、DeepSeek V4.1 Flash、Kimi K3.1 Pro、豆包 Seed 2.0、GLM 5.3 和小米 MiMo。
- GPT-6.2 Astra / Sol 和 Gemini 4 Neon / Hydrogen 填写服务商提供的精确模型 ID。服务商目录与已开通权限以账户为准。[OpenAI GPT-6.2](https://openai.com/index/introducing-gpt-6-2-astra-sol/) · [Gemini 4 Neon](https://openrouter.ai/google/gemini-4-neon) · [Gemini 4 Hydrogen](https://openrouter.ai/google/gemini-4-hydrogen)
- 「多模态」可选择 Fal 直连并手动添加以上四个模型的 Fal Vision 线路，用于输入文本和参考图。该接口以完整文本返回分析结果。[Fal Vision 协议](https://fal.ai/models/openrouter/router/vision/api)
- Seedream 5.5 支持文生图及最多 10 张参考图。Seedance 2.5 Flash 支持 480P / 720P、4–30 秒、首尾帧和多素材参考。[方舟模型版本](https://console.volcengine.com/ark/region:cn-beijing/docs/model-release-announcement) · [Fal Seedream 5.5](https://fal.ai/models/bytedance/seedream/v5.5/edit/api) · [Fal Seedance 2.5 Flash](https://fal.ai/models/bytedance/seedance-2.5/flash/reference-to-video/api)
- 绘图示例包括 GPT-Image、Seedream、Grok 绘图、Nano Banana 2 和 Nano Banana 2.1。GPT-Image 使用基础型号，2K 和 4K 在生成参数中选择。Comfly Nano Banana 2 由提交层映射对应的分辨率线路。
- 视频包括 Veo 3.1、Omni Flash 1.0 / 1.1 / 1.2、Sora 2、Grok Imagine Video 1.5、Wan 3.0 和 Wan 3.0 Prime、Seedance 2.5 / 2.0、MiniMax H3、可灵 4.0 / 4.0 Flash、Vidu Q4 和 Sand AI MAGI-2。

多模态、绘画、视频和语音设置按已配置的模型显示厂商。通过「手动添加」填写精确模型 ID，选用对应的服务商或全局默认配置，显示名称可选。同一模型 ID 在设置里显示一张卡片，展开后可切换各渠道的独立配置。 多模态列表已下架 GPT 5.6、Gemini 3.7、Claude 5.1 以下和小米 MiMo，DeepSeek 仅提供 `deepseek-v4.1-flash-1017`。画布与 Agent 创作读取已配置的线路，历史任务按原记录核对回执。

「设置 → API 接入 → 模力方舟」使用 `https://api.moark.com`。首次保存已启用渠道的访问令牌后，自动绑定 `DeepSeek-V4.1-Flash-1017`、`kimi-k3.1-pro`、`qwen3.8-max`、`GLM-5.3`、`minimax-h3-image`、`MiniMax-H3`、`wan3.0-video`。文本默认使用 Chat Completions，可在渠道或对话模型配置中选用 Responses。H3 Image 用异步生图与单参考图编辑接口，两种视频模型使用异步多模态接口，媒体任务凭原任务 ID 查询。令牌实际可用的模型以模力方舟资源包授权为准。[模力方舟 API 参考](https://moark.com/docs/openapi/v1) · [异步任务指南](https://moark.com/docs/products/apis/async-task)

#### 多模态对话

| 服务商 | 贝壳协议 | Base URL | 调用与模型选择 | 官方资料 |
| --- | --- | --- | --- | --- |
| OpenAI | `openai` | `https://api.openai.com` | 使用该账户可见的型号；官网渠道默认走 `/v1/responses`（Responses API），也可在设置中切回 `/v1/chat/completions` | [Responses API](https://developers.openai.com/api/docs/quickstart) · [Chat Completions](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create) |
| Google Gemini | `gemini` | `https://generativelanguage.googleapis.com` | 使用 Google 模型 ID，文本、图片与视频理解走 `generateContent` 或 `streamGenerateContent` | [Gemini API](https://ai.google.dev/api/generate-content) · [视频理解](https://aistudio.google.com/docs/video-understanding?hl=zh-cn) |
| Anthropic | `anthropic` | `https://api.anthropic.com` | 使用 Anthropic 模型 ID，走 `/v1/messages` | [Messages](https://platform.claude.com/docs/en/api/messages) |
| xAI | `openai` | `https://api.x.ai` | `grok-4.7` 的文字和图片请求默认走 `/v1/responses` | [Responses API](https://docs.x.ai/developers/rest-api-reference/inference/responses) |
| DeepSeek | `openai` | `https://api.deepseek.com` | 官方 `deepseek-flash` 和 `deepseek-v4-pro` 默认走 `/responses`，其中 Flash 支持图片输入 | [DeepSeek Responses](https://api-docs.deepseek.com/guides/responses_api/) |
| Kimi | `openai` | `https://api.moonshot.cn/v1` | `kimi-k3.1-pro`，走 `/v1/chat/completions` | [K3.1 Pro](https://platform.kimi.com/docs/guide/kimi-k3-1-pro-quickstart) |
| 火山方舟豆包 | `openai` | `https://ark.cn-beijing.volces.com/api/v3` | Seed 2.0 系列使用账户开通的模型 ID，走 `/api/v3/chat/completions` | [Chat Completions](https://api.volcengine.com/api-explorer/?action=ChatCompletions&groupName=Chat+API&serviceCode=ark&version=2024-01-01) |
| 智谱 | `openai` | `https://open.bigmodel.cn/api/paas/v4` | `glm-5.3`，走 `/api/paas/v4/chat/completions`。GLM 5.3 官方模型接收文本输入 | [GLM 5.3](https://docs.bigmodel.cn/cn/guide/models/text/glm-5.3) · [对话补全](https://docs.bigmodel.cn/api-reference/模型-api/对话补全) |
| 小米 MiMo | `openai` | `https://api.xiaomimimo.com/v1` | 使用账户可见的 MiMo 型号，走 `/v1/chat/completions` | [API 接入](https://mimo.mi.com/docs/zh-CN/quick-start/faq/api-integration) |
| 其他兼容服务商 | `openai` | 填服务商提供的兼容 Base URL | 使用该渠道提供的模型 ID 和 Key，按 OpenAI Chat Completions 格式发送 | [请求格式](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create) |

#### 绘图

| 服务商 | 贝壳协议 | Base URL | 可配置模型 ID 与端点 | 官方资料 |
| --- | --- | --- | --- | --- |
| 火山方舟 Seedream | `custom` | `https://ark.cn-beijing.volces.com/api/v3` | `doubao-seedream-5-0-pro-260628`、`doubao-seedream-5-0-flash-260915`、`doubao-seedream-5-0-260128`、`doubao-seedream-4-5-251128` 等账户已开通型号，提交到 `/api/v3/images/generations` | [图片生成](https://console.volcengine.com/ark/region:cn-beijing/docs/image-generation-api) · [方舟模型列表](https://console.volcengine.com/ark/region:cn-beijing/docs/model-list) |
| OpenAI GPT Image | `openai` | `https://api.openai.com` | 可填 `gpt-image-2`、`gpt-image-2.5-flare`、`gpt-image-2.5-sunburst`、`gpt-image-2.6-flare`、`gpt-image-2.6-sunburst`，走 `/v1/images/generations` 或 `/v1/images/edits` | [生成](https://developers.openai.com/api/reference/resources/images/methods/generate) · [编辑](https://developers.openai.com/api/reference/resources/images/methods/edit) |
| Google Nano Banana | `gemini` | `https://generativelanguage.googleapis.com` | 使用 `gemini-nano-banana-2.1`，走 `/v1beta/models/{model}:generateContent`。网关 ID 见下表 | [图片生成与尺寸](https://aistudio.google.com/docs/image-generation?hl=zh-cn) |
| Grok Imagine Image 2.0 | `openai` | `https://api.x.ai` | `grok-imagine-image-2.0` | [xAI 模型文档](https://docs.x.ai/developers/models/grok-imagine-image-2.0) |
| Grok 4.2 Image | `openai` | 填支持该型号的渠道地址 | `grok-4.2-image`，用该渠道的生图与编辑协议 | [网关生成](https://gpt-best.apifox.cn/api-512857860) · [网关编辑](https://gpt-best.apifox.cn/api-512878064) |

#### 绘图与 Agent 型号名称

创作页和画布显示产品名，悬停可查看线路 ID。菜单中的 `Gateway` 表示已知渠道别名，`Channel ID` 表示该 ID 由所选渠道提供、未在本表所引厂商目录确认，`Legacy Preview` 表示历史预览线路。标签只用于显示，提交沿用所选线路配置。

| 绘图显示名 | 官方 API ID 与渠道差异 | 厂商资料 |
| --- | --- | --- |
| GPT-Image-2.6 Sunburst / Flare | `gpt-image-2.6-sunburst`、`gpt-image-2.6-flare` | [OpenAI 模型目录](https://developers.openai.com/api/docs/models) |
| GPT-Image-2.5 Sunburst / Flare | `gpt-image-2.5-sunburst`、`gpt-image-2.5-flare`。两款各有 `-2026-09-08` 官方快照；`-2k`、`-4k`、`-all`、`-vip` 属渠道后缀，沿用已有记录 | [OpenAI Image Generation](https://developers.openai.com/api/docs/guides/image-generation) |
| GPT-Image-2 | `gpt-image-2`，OpenAI 已标记弃用，计划 2027-02-10 停用 | [OpenAI 弃用公告](https://developers.openai.com/api/docs/deprecations) |
| Seedream 5.0 pro / flash / lite、Seedream 4.5 | `doubao-seedream-5-0-pro-260628`、`doubao-seedream-5-0-flash-260915`、`doubao-seedream-5-0-260128`、`doubao-seedream-4-5-251128`；`seedream-v5-pro` 为渠道 ID | [火山方舟模型表](https://docs.volcengine.com/docs/ark/image-generation-tutorial?lang=zh) |
| Nano Banana 2.1 | `gemini-nano-banana-2.1`；`nano-banana-2.1` 及兼容预览写法为渠道 ID | [Google 模型页](https://aistudio.google.com/docs/models/gemini-nano-banana-2.1) |
| Grok Imagine Image 2.0 / Grok 4.2 Image | xAI 公布 `grok-imagine-image-2.0`。Comfly 另提供 `grok-4.2-image` 和编辑线路，按该渠道的 ID 使用 | [xAI 模型页](https://docs.x.ai/developers/models/grok-imagine-image-2.0) · [Comfly 文档](https://gpt-best.apifox.cn/api-512857860) |

| Agent 系列 | 官方显示名、ID 与渠道差异 | 厂商资料 |
| --- | --- | --- |
| Gemini | Gemini 4 Argon `gemini-4-argon`、Gemini 3.8 Flash `gemini-3.8-flash`。当前目录里的两种 `-preview` 写法按渠道 ID 标识 | [Google 企业目录](https://antigravity.google/docs/enterprise/) |
| GPT | GPT-6 Astra `gpt-6-astra`、GPT-6.1 Sol `gpt-6.1-sol`、GPT-6.1 Terra `gpt-6.1-terra`、GPT-6 Luna `gpt-6-luna`、GPT-6 Sol `gpt-6-sol`。例如 `gpt-6.1-astra` 和型号自带 `-thinking-*` 的线路保留渠道标识 | [OpenAI 模型目录](https://developers.openai.com/api/docs/models/all) |
| Claude | Claude Haiku / Sonnet / Opus 5.5、Claude Fable 5.1、Claude Opus / Sonnet / Fable 5、Claude Opus 4.8，官方 ID 按 `claude-<型号>-<版本>` 命名，例如 `claude-opus-5-5`。倒序写法如 `claude-5.5-opus` 标为渠道 ID。其他兼容线路以渠道公布的 ID 为准 | [Anthropic 模型目录](https://platform.claude.com/docs/en/models/overview) · [历史型号](https://platform.claude.com/docs/en/about-claude/model-deprecations) |
| Grok | Grok 4.7 `grok-4.7`；`-thinking`、`-reasoning`、`-non-reasoning` 为项目支持的渠道后缀 | [xAI 模型页](https://docs.x.ai/developers/models/grok-4.7) |
| DeepSeek | 前台保留渠道型号 `deepseek-v4.1-flash-1017`。官方接口适配识别 `deepseek-flash` 和 `deepseek-v4-pro` | [DeepSeek 模型列表](https://api-docs.deepseek.com/api/list-models/) |
| Kimi | Kimi K3.1 Pro `kimi-k3.1-pro`，省略 `k` 的写法按渠道 ID 标识 | [Kimi 快速开始](https://platform.kimi.com/docs/get-api-key) |
| Seed | Doubao-Seed-2.0-pro / lite / mini / code-preview 对应方舟目录中的 `doubao-seed-2-0-*-260215` 系列，具体可用性以账户和厂商上下线公告为准 | [火山方舟模型目录](https://docs.volcengine.com/docs/ark/model-list?lang=en) |
| GLM | GLM-5.3 `glm-5.3`；兼容筛选接受的额外后缀标为渠道 ID | [智谱模型页](https://docs.z.ai/guides/llm/glm-5.3) |

#### 视频

视频选择器直接显示基础型号的名称，例如 Wan 3.0。同一系列先列基础型号，再列已启用的变体。Seedance 2.0 后排 fast、mini，Wan 3.0 后排 Prime，Kling 4.0 后排 Flash，Veo 3.1 后排 Fast、Pro (Gateway)，Sora 2 后排 Pro。

| 服务商 | 贝壳协议 | Base URL | 可配置模型 ID 与端点 | 官方资料 |
| --- | --- | --- | --- | --- |
| 火山方舟 Seedance | `custom` | `https://ark.cn-beijing.volces.com/api/v3` | `doubao-seedance-2.5`、`doubao-seedance-2.0-mini`、`doubao-seedance-2-0-260128`、`doubao-seedance-2-0-fast-260128`。前两个分别映射为方舟的 `doubao-seedance-2-5-260628` 和 `doubao-seedance-2-0-mini-260615`。提交与查询使用 `/api/v3/contents/generations/tasks` | [创建视频任务](https://console.volcengine.com/ark/region:cn-beijing/docs/create-video-generation-task-api) |
| Google Cloud Veo 3.1 | `custom` | `https://REGION-aiplatform.googleapis.com/v1/projects/PROJECT_ID/locations/REGION/publishers/google` | `veo3.1`、`veo3.1-fast` 映射到 GA 模型 `veo-3.1-generate-001`、`veo-3.1-fast-generate-001`。使用对应项目的 OAuth 访问令牌，提交 `:predictLongRunning`，查询 `:fetchPredictOperation` | [Veo 3.1 模型](https://docs.cloud.google.com/gemini-enterprise-agent-platform/models/veo/3-1-generate.md) |
| Gemini Omni Flash / Fal | `fal` | `https://queue.fal.run` 或 `https://ai.comfly.org/fal` | 添加 `gemini-omni-1.0-flash`、`gemini-omni-1.1-flash` 或 `gemini-omni-1.2-flash`。使用所选渠道的凭证，按版本提交 | [1.0](https://fal.ai/models/google/gemini-omni-flash/api) · [1.1](https://fal.ai/models/google/gemini-omni-flash/v1.1/text-to-video/api) · [1.2](https://fal.ai/models/google/gemini-omni-flash/v1.2/text-to-video/api) · [Comfly 转发](https://gpt-best.apifox.cn/doc-6874958) |
| Sora 2 系列 | `openai` | 填仍提供 Sora 的渠道地址 | `sora-2`、`sora-2-pro` 沿用已有网关协议，服务商可用性由渠道确认 | [网关文生](https://gpt-best.apifox.cn/api-358024351) · [OpenAI API 下线公告](https://developers.openai.com/api/docs/deprecations#2026-03-24-sora-2-video-generation-models-and-videos-api) |
| 可灵 | `custom` | `https://api-singapore.klingai.com` | `kling-4.0`、`kling-4.0-flash`。用官方 Bearer 凭证，按模式走 `/text-to-video/{model}`、`/image-to-video/{model}` 或 `/omni-video/{model}`，以 `/tasks?task_ids=...` 查询 | [可灵 4.0](https://kling.ai/document-api/api/video/4-0/video-omni) · [4.0 Flash](https://kling.ai/document-api/api/video/4-0-flash/video-omni) |
| Vidu | `custom` | `https://api.vidu.cn` | `viduq4-preview`。使用 Vidu Token，按方式走 `/ent/v2/reference2video` 或 `/ent/v2/img2video`，用 `/ent/v2/tasks/{id}/creations` 查询 | [Vidu Q4](https://platform.vidu.cn/docs/api-reference/video-models/vidu-q4-preview/reference-to-video) |
| 阿里云百炼 Wan 3.0 | `dashscope` | `https://WORKSPACE_ID.cn-beijing.maas.aliyuncs.com` | `wan3.0-video`、`wan3.0-video-prime`。填写所属地域的工作空间地址与 Key，提交 `/api/v1/services/aigc/video-generation/video-synthesis`，查询 `/api/v1/tasks/{task_id}` | [Wan 3.0 API](https://help.aliyun.com/zh/model-studio/wan3-video-generation-api-reference) |
| MiniMax H3 | `custom` | `https://api.minimax.cn` | `MiniMax-H3`，提交 `/v2/video_generation`，查询 `/v2/query/video_generation/{task_id}` | [H3 创建任务](https://platform.minimax.cn/docs/api-reference/video-generation-v2-create) |
| Sand AI | `sandai` | 中国站 `https://api.sandai.cn`，国际站 `https://api.sand.ai` | 在「API 接入 → Sand AI」选择签发组织 API Key 的站点，检测连接并保存后，可在画布和创作对话中选择 `MAGI-2`（`magi-2`）。文生和全能参考使用 `/v2/generations`，指定首帧或首尾帧使用 Sand AI 的 Ark 兼容接口。 | [中国站快速开始](https://platform.sandai.cn/docs/get-started/) · [国际站快速开始](https://platform.sand.ai/docs/get-started/) · [帧角色与示例](https://platform.sand.ai/docs/ark-generations/) |

#### 语音

| 服务商 | 贝壳协议 | Base URL | 可配置模型 ID 与端点 | 官方资料 |
| --- | --- | --- | --- | --- |
| MiniMax | `custom` | `https://api.minimax.cn` | `speech-2.8-hd` 等账户可见的型号，走 `/v1/t2a_v2` | [同步语音合成](https://platform.minimax.cn/docs/api-reference/speech-t2a-http) |
| OpenAI | `openai` | `https://api.openai.com` | `gpt-4o-mini-tts` 等账户可见的型号，走 `/v1/audio/speech` | [Create speech](https://developers.openai.com/api/reference/resources/audio/subresources/speech/methods/create) |

#### 渠道限制

- 在「绘画」或「视频」设置里打开「手动添加」，选择 Comfly · Fal 或 Fal 直连并填写所需模型 ID。创作和画布的模型菜单按渠道切换，同名模型分别保存各自的线路。

- **Gemini Omni Flash 1.0 / 1.1 / 1.2** 的贝壳视频节点使用上表的 Fal 队列。1.0 提供文生、首帧、参考图与编辑，界面使用 720P，生成时长 3–10 秒。1.1 提供 360P / 720P / 1080P / 4K，生成时长 3–10 秒。1.2 使用相同分辨率，常规生成 3–15 秒，延长新增 3–10 秒。编辑时长与画幅沿用源视频，声音由模型生成。旧网关的 `omni_flash-10s` 已下线，历史任务仍沿用原协议查询。
- **Midjourney 与 Qwen Image** 已退出本次绘图选择范围，已保存的历史任务沿用原渠道查询。

<a id="models-多模态对话与视觉分析"></a>

### 多模态对话与视觉分析

#### 对话 · 路由与凭证

前端通过统一路由层携带当前模型、渠道地址、密钥和协议配置。业务调用进入 Go 领域接口，再由 gateway 转换为上游消息格式：

- 自动模式按型号选择协议。Gemini 使用 GenerateContent / StreamGenerateContent，Claude 使用 Anthropic Messages，兼容网关的服务商标签不会覆盖这两类型号的默认协议。
- 单模型 `textProtocol` 可以显式选择 OpenAI 兼容；其他聊天模型沿用兼容请求。
- 千问 / DashScope 兼容端点为 `/compatible-mode/v1/chat/completions`，模型发现使用 `/compatible-mode/v1/models`。

原生请求失败直接报告错误，不静默跨协议、跨渠道或跨模型重投。渠道只支持兼容格式时应在设置中明确配置，不能把拉取模型列表成功当作图文生成已经验收。

图片、工具调用与思考内容由对应适配器转换。原生上下文签名由服务端保留并校验，业务层不要手工把签名拼到正文。助手的工具执行、流式事件、预算与重试规则由[助手执行机制](#assistant-runtime)维护。

#### 对话 · 按业务调用

项目没有用一个通用“视觉抽取”端点承担所有任务：

- 助手回合使用 `/api/assistant/turn/start`，带会话与工具上下文。
- 原生商品图文与短片的文字节点使用 `/api/generate/canvas-text`，图片、视频及配音使用对应媒体生成接口。
- 素材反推使用 `/api/catalog/assets/deconstruct`。旧后台图集任务继续通过 `GET /api/catalog/assets/deconstruct/jobs` 查询，通过同路径的 `POST` 传入 `action=stop` 停止。新任务提交已关闭，旧提交请求返回 HTTP 410。
- 原生封面使用画布文字与图片接口，旧模板及记忆接口见[商品封面](#poster)；电商视频资产与处理服务使用 `/api/sales`，流程见[商品短片与电商视频素材](#video-sales)。

#### 对话 · 验证与参考

优先验证选定渠道的文本、图片读取、结构化输出、工具及流式结束状态，分别记录结果。空响应、截断、断流不能当作正常完成；实际重试策略依对应业务执行器，不统一承诺自动降级。

模型协议实现见 `src/backend/internal/gateway/`，路由见 `src/backend/internal/app/server.go`，对外契约见 `src/shared/contracts/openapi.yaml`。

<a id="models-文本协议与思考强度"></a>

### 文本协议与思考强度

#### 思考强度 · 路由规则

Gemini、Claude 的文本及图片理解默认分别使用 Gemini Generate Content、Anthropic Messages 原生接口。设置中的单模型 `textProtocol` 可以显式选择 `auto`、`gemini`、`anthropic` 或 `openai`；显式配置优先于型号推断。OpenAI 类型的聚合渠道不会强制其中的 Gemini、Claude 使用兼容接口。

路由只改变所选渠道的请求格式、认证头与端点，不替换已保存的地址、密钥或模型 ID。渠道不支持原生接口时明确返回错误，由用户选择兼容协议；系统不会静默切协议、换渠道或重复提交原生付费请求。图片生成和视频生成保持独立协议。

#### 思考强度 · 能力与参数

原生型号能力以 `src/shared/domain/models/textModelCapabilities.json` 为真源，后端使用其嵌入副本，`pnpm check:shared-data` 校验一致性。型号识别使用实际上游 ID，不使用界面显示名称或渠道条目 ID。未知别名可使用原生接口，但不猜测该型号的思考参数。

- Gemini 4 Argon 支持低、中、高，分别发送 `generationConfig.thinkingConfig.thinkingLevel: low / medium / high`。Gemini 3 的档位按具体型号区分；Gemini 2.5 使用 `thinkingBudget`，不与 level 同时发送。
- Claude 的新型号使用自适应思考及适用的 `output_config.effort`；旧型号使用带 `budget_tokens` 的扩展思考。界面档位按已核实型号提供，输出上限需同时容纳思考与正文，不能直接套用 OpenAI 的 `reasoning_effort`。预算档位是本产品的取值策略，不是厂商允许的最大预算：Gemini 2.5 为 2048／8192／12288，旧 Claude 为 1024／2048／3072，以给默认输出上限保留正文空间。
- 官方 Claude Haiku 5.5 ID 是 `claude-haiku-5-5`，与 Claude 4.7/4.8/5/5.5 及 OpenAI GPT-5.6/GPT-6 系列一起支持最高 `max`（最高）思考强度；Claude 4.6 支持 `low / medium / high / max`。`claude-5.5-haiku` 等未核实的网关别名只按 Claude 前缀路由，不冒认同一能力。
- 显式 OpenAI 兼容的 Claude 不宣称支持原生思考控制；其他兼容型号沿用既有档位规则。GPT、Grok 使用 `reasoning_effort`，Qwen、Kimi、DeepSeek 的特殊映射与原生 Gemini/Claude 配置相互独立。
- 界面保存的档位在切换型号、渠道或协议后归一化。原生请求在发送前再次校验能力，不把无效档位直接透传给厂商。
- 思考内容展示的是厂商允许返回的摘要；省略摘要不代表思考关闭，也不代表没有思考 token 费用。

助手主链、最终回复、摘要和图片筛选使用同一原生适配层。辅助摘要与筛图使用其专用输出预算，不从网页展示历史中重建签名或工具调用。

#### 思考强度 · 工具、多轮与流式

Gemini 的 `thoughtSignature`、Claude 的 thinking/signature/redacted-thinking 块按原始内容块保留，回传时保持顺序。所有工具结果先完整成组返回，再补充工具产生的图片和执行提醒；工具参数不完整、断流、截断或安全拦截都不执行工具。

签名是服务端内部上下文，不作为普通正文、思考摘要或客户端事件发送。一次执行中的工具轮次保留完整原生消息；跨用户回合仅从同工作区、同会话、同模型、同渠道凭证的已完成回合恢复匹配的最终原生消息。浏览器提交的展示历史不能覆盖签名，旧的工具调用不按展示文本重放。上下文压缩可以总结早期文本，但不伪造签名。

SSE 流支持厂商原生内容块、工具参数增量、思考摘要、结束状态与错误。Gemini 的输出用量计入厂商报告的思考 token；缺少用量报告时不伪造零用量作为真实计费数据。

#### 思考强度 · 验证边界

正式测试使用本地模拟上游覆盖端点、认证、流式/非流式、思考参数、工具往返、签名保真及错误路径。完整检查运行 `pnpm check`。这些结果验证项目序列化和解析行为，不代表已验证某个聚合网关对所有型号的原生支持；真实渠道付费验证需单独确认。

#### 思考强度 · 官方依据

- [Gemini thinking](https://ai.google.dev/gemini-api/docs/generate-content/thinking)
- [Gemini thought signatures](https://ai.google.dev/gemini-api/docs/generate-content/thought-signatures)
- [Anthropic thinking](https://platform.claude.com/docs/en/build-with-claude/thinking)
- [Anthropic effort](https://platform.claude.com/docs/en/build-with-claude/effort)
- [DeepSeek 思考模式](https://api-docs.deepseek.com/zh-cn/guides/thinking_mode/)

<a id="models-生图与图像编辑"></a>

### 生图与图像编辑

#### 生图 · 项目接口

提交使用 `POST /api/generate/image`，查询使用同一路径的 GET。以下为请求体示例；应用鉴权、工作区和所选渠道凭证由前端统一请求层携带。幂等标识通过 `x-idempotency-key` 请求头传递，客户端须在请求前保存并在恢复时复用。

```json
{
  "model": "gpt-image-2",
  "prompt": "保持参考图中的沙发款式、面料与颜色，置于自然光客厅，商品完整入画。",
  "size": "2448x3264",
  "quality": "high",
  "aspectRatio": "3:4",
  "referenceImages": ["https://example.com/assets/sofa.jpg"]
}
```

参考图支持 `images`、`referenceImages`、`productReferenceImages`、`compositionReferenceImages`，以及商品、人脸、场景等专用单图字段。普通调用优先用一种明确的数组表达，避免重复注入。`references` 不是此接口读取的参考图字段；常规参考图编辑也不能等同于已经接入局部蒙版重绘。

后端省略模型时使用 `gpt-image-2`，省略尺寸时使用 `2448x3264`；质量通常为 high，hub 来源默认 medium。功能页面可以显式选择不同配置，最终尺寸仍受模型适配器校验。像素尺寸直接表达宽高，不能把 1024×1536 标为“4K”。

提交可能返回异步任务，也可能同步返回 `status: "SUCCESS"` 与 `resultUrl`。响应包括 `taskId`、`recordId`、实际模型及尺寸；同步结果也会建立本地任务号，不能据此推断上游存在异步任务。

#### 生图 · 协议选择

- `openai`：默认的 Images 兼容协议。通常使用 `/v1/images/generations`，有参考图的 GPT Image、Qwen Edit 等按适配器走 `/v1/images/edits`。不能把一种网关的 JSON 格式推广为所有官方 Edits 接口的格式。
- `dashscope`：显式选择此协议，或使用千问 / DashScope 域名时采用原生图像协议。聚合网关上的 Qwen 模型不会仅因名称相同就切换协议。
- `gemini`：显式选择此协议，或使用 `generativelanguage.googleapis.com` 时走 `/v1beta/models/{model}:generateContent`（携带 `generationConfig.responseModalities: ["IMAGE"]` 与 `generationConfig.imageConfig`），响应提取跳过 `thought: true` 的中间思考图。
- 火山方舟：Seedream 绑定方舟域名时提交到 `POST /api/v3/images/generations`。按官方型号校验像素面积、比例及参考图数量，发送 `size` 和 `image`，同步结果使用上游报告的 `data[0].size`。Comfly 等聚合网关保留各自的兼容路由。
- Comfly：Seedream 5.0 Pro 和 Flash 的方舟型号在提交时分别转换为 `seedream-v5-pro` 和 `seedream-v5-flash`。沿用 Images 兼容接口提交并查询结果，旧方舟像素预设按比例适配 Comfly 的尺寸范围。[Pro 请求格式](https://gpt-best.apifox.cn/api-485030908) · [异步查询](https://gpt-best.apifox.cn/api-356258956)
- Comfly Images 使用所选渠道地址和 Key，通过 `/v1/images/generations?async=true` 或 `/v1/images/edits?async=true` 提交，并在同一渠道用 `GET /v1/images/tasks/{task_id}` 查图。[异步生图](https://gpt-best.apifox.cn/api-356258955) · [异步编辑](https://gpt-best.apifox.cn/api-339685644) · [异步查询](https://gpt-best.apifox.cn/api-356258956)
- `fal`：在服务商预设中选「Comfly · Fal」并使用 Comfly 令牌，或选「Fal 直连」并填写 Fal Key，再到「绘画」设置手动选择渠道并填写模型 ID。可通过 [Fal Explore](https://fal.ai/explore) 查看公开端点，生成权限以该渠道的实际账号和密钥为准。
- `template`：按服务商保存的请求模板提交和查询，用于现有协议无法表达的平台。

画布分别保存像素尺寸档位和模型生成质量。GPT Image 的生成质量单独传递给后端，Seedream 使用像素尺寸表达清晰度。直连 OpenAI 的 GPT Image 2 生成和编辑仍通过官方 Images 接口同步出图，使用独立的 HTTP/2 连接池，在长时间无响应数据时保活，单次请求最多等待 5 分钟。连接提前断开时保留待确认状态和请求追踪号，不自动重发。网关的异步查询继续使用原渠道。

OpenAI 图片接口文档也包含 DALL·E 2 的 Variations 和 GPT Image 的流式预览事件。当前画布使用生成、编辑和生成任务回执。 [Variations 参考](https://developers.openai.com/api/reference/resources/images/methods/create_variation) · [生成流式事件](https://developers.openai.com/api/reference/resources/images/generation-streaming-events) · [编辑流式事件](https://developers.openai.com/api/reference/resources/images/edit-streaming-events)

xAI 官方地址使用原生图片生成或 JSON 编辑。单图编辑使用 `image` 对象，多图编辑使用 `images` 数组，最多五张，保持引用顺序。当前官方模型为 `grok-imagine-image-2.0`，旧模型 ID 的可用性由原渠道决定。 [xAI Images REST API](https://docs.x.ai/developers/rest-api-reference/inference/images)

#### 生图 · Fal 队列

「Comfly · Fal」使用 `https://ai.comfly.org/fal` 和 `Authorization: Bearer`；「Fal 直连」使用 `https://queue.fal.run` 和 `Authorization: Key`。提交后保存 `request_id`，状态和结果均在原渠道的模型根路径下查询，即使回执里的 URL 显示其他域名。

| 模型 | 文生图端点 | 有参考图时 |
| --- | --- | --- |
| Nano Banana 2.1 | `google/nano-banana-2.1` | 追加 `/edit`，最多 14 张 |
| GPT Image 2 | `openai/gpt-image-2` | 追加 `/edit`，最多 16 张 |
| GPT Image 2.5 Sunburst / Flare | `openai/gpt-image-2.5/{sunburst,flare}/text-to-image` | 用 `/edit` 替代 `/text-to-image`，最多 16 张 |
| GPT Image 2.6 Sunburst / Flare | `openai/gpt-image-2.6/{sunburst,flare}/text-to-image` | 用 `/edit` 替代 `/text-to-image`，最多 16 张 |
| Muse Image | `meta/muse-image/text-to-image` | `meta/muse-image/edit`，最多 10 张 |
| MiniMax H3 Image | `minimax/h3-image/text-to-image` | `minimax/h3-image/edit`，最多 16 张 |
| Seedream 5.0 Pro / Flash | `bytedance/seedream/v5/{pro,flash}/text-to-image` | 用 `/edit` 替代 `/text-to-image`，最多 10 张 |

Banana 使用 `aspect_ratio` 和 `resolution`，Muse 仅发送比例。GPT Image、Seedream 和 H3 Image 使用 `image_size`。编辑使用有序 `image_urls`。Fal 队列查询只使用端点前两段（例如 `openai/gpt-image-2.6`），并保持提交时的渠道和密钥。

在画布绘画节点中，H3 Image 可以选择已配置的「API → 秘塔海螺 H3」「API → 模力方舟」或兼容的 Fal 线路。模力方舟采用异步文生图及单参考图编辑。Muse Image 使用兼容的 Fal 线路。已保存的绘画节点遇到不兼容线路时提示重新选择，上游提交也会拦截该线路。

[Fal 队列文档](https://fal.ai/docs/documentation/model-apis/inference/queue) · [Comfly 转发文档](https://gpt-best.apifox.cn/doc-6874958)

Fal 视频支持 Seedance 2.5 Flash（`bytedance/seedance-2.5/flash`）、MiniMax H3 Max（`minimax/h3-max`）、Kling 4.0（`kling/v4`）、Wan 3.0 / Prime 和 Gemini Omni Flash 1.0 / 1.1 / 1.2（1.2 路径为 `google/gemini-omni-flash/v1.2`）。按模型和素材选择提交端点，状态与结果都使用 Fal 返回的请求编号在原队列根路径下查询。Comfly · Fal 在相同路径前加 `/fal`，全程使用 Comfly Bearer Token。Comfly 明确报告 Fal 密钥池缺少可用密钥且未返回任务编号或用量时，贝壳结束该次提交并提示渠道错误。[Fal 视频目录](https://fal.ai/explore?category=text-to-video) · [Comfly Fal 查询](https://gpt-best.apifox.cn/api-309451355)

Comfly 常规视频按该渠道的模型 ID 调用。Grok 1.5 Video 15s 使用 `POST /v1/videos` 与 `GET /v1/videos/{task_id}`。可灵 4.0 / Flash 在 Comfly 目录使用 `kling-video-4.0` 和 `kling-video-4.0-flash`。文生、首帧图生按 Comfly 统一格式接入，具体型号能否在统一端点生成以渠道实际回执为准。Comfly 的可灵 4.0 专用接口仍标注开发中。 [Comfly Grok 15s](https://gpt-best.apifox.cn/api-472416532?locale=zh-CN) · [Comfly 统一接口](https://gpt-best.apifox.cn/doc-7324259) · [可灵专用接口](https://gpt-best.apifox.cn/api-532548398)

OpenAI 兼容协议内仍有模型差异：Gemini / Nano Banana 系列（`gemini-nano-banana-2.1`、`gemini-2.5-flash-image`、`nano-banana`）发送 `aspect_ratio` / `aspectRatio`、大写 `image_size` / `imageSize`（`1K` / `2K` / `4K`）与 `response_format: "url"`，不发送 `size`、`n`、`quality`（`auto` / `default` 时省略宽高比以跟随参考图或默认 `1:1`；Nano Banana 2.1 支持 `1:1`、`1:4`、`1:8`、`2:3`、`3:2`、`3:4`、`4:1`、`4:3`、`4:5`、`5:4`、`8:1`、`9:16`、`16:9`、`21:9` 共 14 种比例，2.5 Flash 支持 10 种常规比例，最多支持 14 张参考图）；Grok 图像按适配映射 `aspect_ratio`，不发送 `quality`；Midjourney 使用网关 Imagine / Action / Fetch 流程。能力、编辑支持与尺寸选项以 `src/shared/domain/model-registry/imageModelSpecs.ts`、前端图像尺寸规则和 Go 后端实现为准，不在本文重复维护另一张型号能力表。

#### 历史生图 · 千问 / DashScope

配置地址可为 `https://maas.qianwenaiapi.com` 或 DashScope 服务地址；具体接入受渠道能力约束。

- 历史 Qwen-Image 调用使用同步 `/api/v1/services/aigc/multimodal-generation/generation`。文本和图片放入 `input.messages[].content`，尺寸转换为 `parameters.size` 的“宽*高”格式。
- Wan 2.6 / 2.7 图像使用异步 `/api/v1/services/aigc/image-generation/generation`，带 `X-DashScope-Async: enable`，由 `/api/v1/tasks/{task_id}` 查询。更早的旧版万相图像协议尚未适配。
- 推理字段按型号映射为 `prompt_extend`、`enable_thinking` 或 `thinking_mode`，不发送 OpenAI 的 `quality`。
- 同一服务商的对话与模型发现分别使用 `/compatible-mode/v1/chat/completions`、`/compatible-mode/v1/models`，不能与图像端点混用。
- 千问创作启用并保存 API 密钥后会补入 `qwen-image-3.0-pro`、`qwen-image-3.0` 两条生图线路。此前已启用并已保存密钥的渠道在工作台重新加载时补齐一次。模型的调用权限和额度由当前账号决定。

#### 生图 · 素材与恢复

秘塔海螺 H3 保存密钥后会添加视频模型和 `MiniMax-H3-Image`。连接检测使用 `GET /api/openai/v1/models`。文生图和参考图编辑都使用 `POST /api/minimax/v2/image_generation`，编辑最多接收三张有序参考图。应用将本地任务记录映射为 UUID 幂等键，按返回的 `task_id` 查询 `GET /api/minimax/v2/query/image_generation/{task_id}`，从 `task.content.url` 获取结果。 [秘塔 API 示例](https://metaso.cn/minimax-h3)

私有存储参考图须先转换为上游可访问的签名地址。超大参考图按传输规则生成副本，不覆盖原图：单张超过 8MB 且不超过 25MB 时，转换为不超过 8MB 的 JPEG 后提交。素材转换失败应明确报错，不能少带图片继续执行。

响应丢失时先用 `GET /api/generate/image?taskKey=原幂等标识` 核对本地记录，取得任务号后继续 `?taskId=原任务号` 查询。查询沿用原模型、渠道和所需协议信息；未知提交先核对，不自动创建新付费任务。上游结果地址的可用期由渠道决定，获得结果后应保存到受管理的素材存储，不能承诺永久直链。

#### 生图 · 请求模板与维护

模板保存在浏览器服务商配置，提交时使用 `requestTemplate`，轮询时使用 `x-request-template`。占位符为 `{{model}}`、`{{prompt}}`、`{{size}}`、`{{width}}`、`{{height}}`、`{{n}}`、`{{images}}`、`{{negativePrompt}}`、`{{taskId}}`；`{{apiKey}}` 仅允许出现在请求头。地址须为公网 HTTPS，禁止设置 Host、Cookie，整体不超过 32KB。

结果路径用点号，例如 `output.choices.0.message.content.0.image`。异步模板需额外设置轮询地址、状态路径、成功值及失败值；设置页提供千问同步和异步预设。

新增协议实现 `imageProtocol` 并在 `resolveImageProtocol` 注册，提交和查询必须同时适配。代码入口为 `src/backend/internal/generate/image_submit.go`，同目录的 `image_run.go` 与 `image_execute.go` 处理适配和执行。封面和电商图文的业务规则分别见[商品封面](#poster)、[图文生产输入与技能](#workshop-reference-generation)。

<a id="models-视频生成"></a>

### 视频生成

#### 视频 · 项目请求

提交为 `POST /api/generate/video`。下面只展示业务请求体，应用鉴权、工作区及渠道凭证由前端统一请求层携带。请求前必须保存稳定的 `clientTaskId`，重试和恢复沿用该标识。

```json
{
  "model": "doubao-seedance-2.0-mini",
  "prompt": "人物保持同一身份，在明亮展厅自然转身，镜头稳定，衣服外观沿用首帧。",
  "duration": 5,
  "aspect_ratio": "16:9",
  "resolution": "720P",
  "ref_mode": "first_last_frame",
  "first_frame_image": "https://example.com/assets/start.jpg",
  "last_frame_image": "https://example.com/assets/end.jpg",
  "audio": true,
  "clientTaskId": "sales-demo-unique-id"
}
```

实际字段使用 `aspect_ratio`、`first_frame_image`、`last_frame_image`、`camera_motion`、`camera_control`，不用 `aspectRatio`、`firstFrameUrl`、`lastFrameUrl`、`cameraMotion`。全能参考使用 `images` / `videos` / `audios` 数组；`audio` 只控制输出声音，不能替代音频参考输入。`ref_mode` 可为 `omni`、`first_frame`、`last_frame`、`first_last_frame`、`text`、`edit`、`extend`、`motion_control`，实际允许值按型号和渠道校验；尾帧单独生成仅向 H3 官方 / 秘塔原生线路开放，动作控制向可灵官方及 Comfly 的 3.0 / 2.6 线路开放。

#### 视频 · 已接入参数

用 MAGI-2 生成一条 8 秒竖屏短片时，在面板选择「8 秒」和「9:16」，提示词可写「总时长 8 秒，成片画幅 9:16。前 2 秒定格，随后镜头向前移动」。两种接入方式都发送整数 `duration: 8`。原生接口发送 `aspectRatio: "9:16"`，首帧与首尾帧接口发送 `ratio: "9:16"`。提示词中明确标注的成片时长、画幅或参数后缀与面板冲突时，按报错调整其中一处后再生成。

在创作对话中批量生成多条短片时，可在每条视频提示词末尾分别写 `--dur 12 --rt 21:9` 等成片参数。分镜中的「前 2 秒」和参考图的比例仅用于描述镜头与素材。

全能参考模式下，每段参考视频和独立音频均须为 2–30 秒，参考视频合计最多 30 秒，独立音频另计 30 秒。重复引用同一文件会按出现次数累计。贝壳会在上传前检查本地素材时长，外链和已有 `asset://` 素材由 Sand AI 校验。[官方素材限制](https://platform.sand.ai/docs/upload-asset/)

| 当前渠道型号 | 输出时长 | 接入清晰度 | 接入方式与限制 |
| --- | --- | --- | --- |
| kling-4.0 | 3–30 秒 | 720P / 1080P | 可灵官方文生、首帧、首尾帧、全能参考、视频编辑 |
| kling-4.0-flash | 3–20 秒 | 720P | 可灵官方文生、单首帧、全能参考、视频编辑 |
| doubao-seedance-2.5 | 4–30 秒 | 480P / 720P / 1080P | 全能参考、首帧、首尾帧、文生、编辑、延长；编辑跟随原视频时长 |
| doubao-seedance-2-0-260128 | 4–15 秒 | 480P / 720P / 1080P / 4K | 方舟直连提供全能参考、首帧、首尾帧和文生；视频编辑与延长意图通过全能参考提示词表达 |
| doubao-seedance-2-0-fast-260128 | 4–15 秒 | 480P / 720P | 同上 |
| doubao-seedance-2.0-mini | 4–15 秒 | 480P / 720P | 同上；Comfly Mini 也使用全能参考表达编辑或延长意图 |
| veo3.1 | 4 / 6 / 8 秒；延长新增 7 秒（Cloud）或 8 秒（Comfly） | 720P / 1080P / 4K | 全能参考最多 3 张，与首尾帧互斥；参考图、首尾帧和高分辨率限定 8 秒；延长方式见下文 |
| veo3.1-fast | 4 / 6 / 8 秒；延长同上 | 渠道保留 720P / 1080P / 4K，Cloud Fast 最高 1080P | 同上；Comfly Fast 使用其文档中的 `veo3.1` 别名 |
| omni_flash-10s（历史回执） | 10 秒 | 720P | 文本及公网图片走 [统一 JSON](https://gpt-best.apifox.cn/api-514127998)，含本地素材、视频参考或视频修改时走 [文件上传](https://gpt-best.apifox.cn/api-483608139)。文生、首帧、首尾帧、全能参考、编辑和延长均以官方来源 / 参考标签明确素材角色；图片与视频合计最多 7 项。[查询进度](https://gpt-best.apifox.cn/api-483608140) 使用创建返回的任务 ID，比例 `16:9` / `9:16` |
| kling-video-v3 | 3–15 秒；动作控制跟随素材 | 720P / 1080P / 4K；动作控制最高 1080P | 文生、首帧、首尾帧；官方及 Comfly 线路另提供动作控制，需要一张人物图和一段视频 |
| kling-video-v3-omni | 3–15 秒；编辑跟随原片 | 720P / 1080P / 4K | 全能参考、首帧、首尾帧、文生、编辑、延长；延长使用 feature 视频并明确生成下一镜头，编辑源标为 base；含视频最多 4 图，否则最多 7 图 |
| kling-video-v2-6 | 3–10 秒；动作控制跟随素材 | 720P / 1080P | 文生、首帧、首尾帧；官方及 Comfly 线路另提供动作控制 |
| kling-video-v2-5-turbo | 5 / 10 秒 | 720P / 1080P | 文生、首帧、首尾帧；不提供参考视频入口 |
| MiniMax-H3 | 4–15 秒 | 768P / 2K | 文生、首帧、首尾帧、全能参考分开；官方原生线路另支持仅尾帧生成；全能参考可混合图片、视频和音频。2K 是分辨率，不是再生成接口 |
| magi-2 | 4–30 秒，整秒 | 1080P | 文生、全能参考、首帧、首尾帧。六种画幅为 `16:9`、`9:16`、`1:1`、`4:3`、`3:4`、`21:9`。内测版要求固定时长和画幅。 |
| MiniMax-H3（秘塔） | 所有清晰度均为 4–15 整数秒 | 480P / 768P / 1080P / 2K | 应用主动限制为最多 15 秒，避免超时长翻倍计费；1080P 与 2K 独立，保留全能参考音频及仅尾帧生成 |
| wan3.0-video | 2–30 秒 | 480P / 720P / 1080P | 首尾帧与参考图、参考视频互斥；支持自动比例和 21:9 |
| grok-imagine-video-1.5（历史回执） | 1–15 秒 | 480P / 720P / 1080P；参考图、首尾帧或预置音色最高 720P | 官方直连走 `/v1/videos/generations`，中转保留 `/xai/v1/videos/generations`。参考图最多 14 张；官方预置音色最多 3 个。1.5 官方及 Comfly 线路不开放编辑、延长；Comfly 这两个接口公布的是旧版 grok-imagine-video |
| viduq3 | 3–16 秒 | 540P / 720P / 1080P | 只接全能参考，提交 `reference2video`，最多 7 张参考图 |
| viduq3-mix | 3–15 秒 | 720P / 1080P | 只接全能参考，提交 `reference2video`，最多 7 张参考图 |
| viduq3-turbo | 1–16 秒；全能参考 ≥3 秒 | 540P / 720P / 1080P | 文生、首帧、首尾帧、全能参考分别走 text2video、img2video、start-end2video、reference2video，参考图最多 7 张 |
| viduq3-pro | 1–16 秒 | 540P / 720P / 1080P | 仅支持首帧、首尾帧、文生（img2video、start-end2video、text2video），不支持 reference2video |
| viduq4-preview | 3–16 秒 | 540P / 720P / 1080P / 2K / 4K | 全能参考最多 15 张图、3 段参考音频；首帧不接参考音频。声音默认开启且可关闭。`vidu-q4-preview` 与 `viduq4` 查同一份能力，提交仍用所选原始型号 |
| sora-2 | 保留渠道 10 / 15 秒 | 保留渠道档位 | 保留已有渠道配置；是否可用须渠道确认 |
| sora-2-pro | 保留渠道 10 / 15 / 25 秒 | 保留渠道档位 | 同上；渠道时长不代表官方 API 规格 |

默认分辨率优先 480P，不支持时选 720P，仍不支持时选择能力列表最低档；保留用户已选且模型支持的更高档。Veo 清晰度和时长按渠道、生成方式区分：Cloud Fast 最高 1080P；普通生成的高分辨率限定 8 秒，延长独立校验。具体规格由 `src/backend/internal/generate/video_specs.go` 和共享模型能力维护。

#### 视频 · 素材与组合限制

MiniMax-H3 提示词最多 7000 个 Unicode 字符，Wan 3.0 最多 20000 个；应用在上传素材和创建视频任务前拒绝超长正文，不静默截断，保留用户原稿供精简。H3 非原样传输时追加的静音说明也计入上限。[H3 官方接口](https://platform.minimax.cn/docs/api-reference/video-generation-v2-create.md)、[Wan 3.0 官方接口](https://help.aliyun.com/zh/model-studio/wan3-video-generation-api-reference)。Wan 请求显式传入 `seed` 时保留至 `parameters.seed`，允许 `-1` 或 `0`～`2147483647` 的整数；不传则保持供应商随机生成。同种子仅用于减少复测变量，不保证结果完全相同。

首帧、仅尾帧各要求一张图，首尾帧要求两张图，均不带参考视频；文生不带视觉素材。参考模式中的一张图仍然是主体、外观或风格参考，不能自动改成首帧。编辑和延长必须有目标视频。Grok Imagine Video 系列已下线，Comfly 的 `grok-1.5-video-15s` 保留文生和首帧生成。

模型校验上限：Vidu Q3 系列 7 图、Vidu Q4 15 图、Veo 全能参考 3 图、Wan 10 图 / 5 视频、H3 9 图 / 3 视频且合计不超过 12、Grok 全能参考 14 图、可灵 Omni 无视频时 7 图、带视频时 4 图，最多 1 段视频。Seedance 目录上限见下一节。HTTP 的 `images` / `videos` 数组另有 30 / 10 通用上限；目录上限更大不代表当前接口接受更多素材。

图片和视频各按自己的输入顺序编号，提示词先提到“图片2”不会改变实际数组排序。首尾帧与全能参考的角色不能混发；远程素材的编码、分辨率、体积及总时长仍受上游校验，尚未完成统一元数据预检。

参考人声通过 `audios` 真实进入视频请求，接入 Seedance 2.0 系列、Seedance 2.5、MiniMax-H3、Wan 3.0 与 Vidu Q4 Preview 的 `omni` 模式；不支持的型号、其他模式或显式关闭声音时携带参考音频均在提交前拒绝，不默默忽略。Seedance 与 H3 音频映射为 `content` 中的 `audio_url` 对象及 `role=reference_audio`；Wan 映射为 `input.media` 中的 `type=reference_audio`；Vidu Q4 映射为顶层 `sounds` 数组，并显式发送 `audio=true`。音频按输入顺序独立编号为“音频1”等，其他厂商 TTS `voice_id` 不直接传给视频模型。

Grok 1.5 普通账号使用官方预置音色，内部字段为独立的 `voice_ids`（最多 3 个），出站映射为 `reference_audios: [{voice_id: "eve"}]`，提示词用 `<AUDIO_0>` 等引用。预置音色可与图片组合或单独使用，最高 720P，不能与文件 `audios`、关闭声音或编辑/延长混用。电商真人口播中须明确选择 Grok 官方音色；原声音库绑定保留，文件样本不会被悄悄改用或发送给 Grok。官方自有音频文件参考仅向获准合作伙伴开放，本应用不把该权限当作普通账号能力。[Grok 参考音色说明](https://docs.x.ai/developers/model-capabilities/video/reference-to-video#reference-audio)。

H3 参考音频最多 3 段，每段 2–15 秒且总长不超过 15 秒，格式为 MP3/WAV，每个文件不超过 15 MB。参考音频可与参考图片、参考视频组合，不能与 `first_frame` / `last_frame` 混用。本地样本复用下述格式转换、时长检测和截取提交副本流程；远程引用须为公网 HTTP(S) 链接，编码、大小和时长交由上游校验。官方 V2 没有 `generate_audio` 开关，人声作为参考条件进入 `content`。

Vidu Q4 参考音频最多 3 段，每段 3–12 秒，只接 MP3，不另设 12 秒总长限制，且必须同时有参考图片。本地样本超长时从开头自动截取提交副本并转成 MP3；编码预留少量帧填充空间，转换后重新检测实际时长，确保不超过 12 秒。声音库原件与试听不变，不变速、不补静音；不足 3 秒时明确提示更换样本。应用本地源文件仍沿用 15 MiB 上限。公网 HTTP(S) 音频链接直接提交，远程编码、大小和时长由上游校验，不接受 OSS 或 `asset://` 引用。提交诊断记录 `sounds` 的数量、顺序、声音开关，以及本地源时长、实际提交时长和是否截取，不记录完整音频链接。Q4 首帧在 `preserve_prompt` 下关闭 `is_rec` 提示词扩写；参考生接口不发送该字段。

音色参考与本片口播分别提供：可重复使用同一份声音样本，每次只修改提示词中的实际台词，无需先合成本次完整口播。提示词须明确音频只提供音色与说话特征，不照读样本原句；这属于参考条件生成，不承诺音色或台词完全一致。[Seedance 官方提示词说明](https://docs.volcengine.com/docs/ark/seedance-2-5?lang=zh)要求明确各素材提供的外貌、动作或音色；[Wan 3.0 官方指南](https://help.aliyun.com/zh/model-studio/wan3-video-generation-guide)直接演示提取参考音频的音色并说出新台词。Wan 2.6 的 `input.audio_url` 和 Wan 2.7 图生视频的 `driving_audio` 属于音轨驱动，不能视为同一用途。样本链接失效时需重新提供可访问地址，不代表要重新合成声音文件。

Seedance 2.0 最多 3 段参考音频，单段 2–15 秒且总长不超过 15 秒，至少同时提供一张图片或一段视频；图片、视频、音频合计采用 [Dreamina 官方说明](https://dreamina.capcut.com/tools/seedance-2-0)的保守上限 12 份。Seedance 2.5 最多 10 段音频，单段 2–30 秒且总长不超过 30 秒，允许仅参考音频，图片、视频和音频合计最多 50 份。Wan 3.0 最多 5 段，单段 1–15 秒且总长不超过 15 秒，与首帧/首尾帧互斥，不使用 Wan 2.7 的 `driving_audio`；参考音频只按已核实的 `wan3.0-video` / `wan3.0-video-prime` 型号放行，不推断后续版本能力。三者均使用 MP3/WAV，单文件不超过 15 MiB。本地音频在上传前核对工作区、字节格式、源文件大小和实际时长。超过单段或本地音频合计上限时，按输入顺序保留开头片段，并为后续每段预留最低时长，不丢弃参考音频；不足最低时长则在上传与生成前报错。已有 M4A、AAC、OGG、FLAC、OPUS 样本及需要截取的 MP3/WAV 经 FFmpeg 生成 PCM16 单声道 WAV 提交副本，再检测实际输出时长。未超长且格式已受支持的 MP3/WAV 原字节直通；声音库原件与试听不变，不变速、不补静音。临时文件在成功、失败或取消后清理，重复已接受任务不重新转换或上传。原 MP3/WAV 继续核对格式，不用转换兜底接收伪造或未知格式。随后按请求对象存储配置上传，以可访问的 HTTP(S) 链接提交。Seedance 参考音频不自动注册为 `Audio` 素材，也不复用此前自动注册的音频素材缓存，避免部分渠道对音频 `asset://` 返回 1007 错误。显式传入的 Seedance `asset://` 仍沿用原验证路径；图片与视频预检及素材缓存保持原有规则。自动截取只处理应用本地样本；公网 URL、OSS 临时链接或 Seedance `asset://` 的编码、大小及完整总时长仍由上游校验，不下载或改写这些远程引用。参考音色会参与生成，不保证逐样本或逐波形一致。

万相参考图片支持公网 URL 或 Base64，本地图片由后端转换。参考视频必须使用公网 HTTP(S) 链接；当前工作区的 `/storage/` 视频（包括深度参考视频）会按请求头、请求体或服务端环境的对象存储配置自动上传，OSS 私有桶使用 24 小时签名读取链接，无需开启公共读。参考视频上传沿用 32 MiB 上限，与生成结果是否持久化独立；未配置存储、上传失败或素材不属于当前工作区时，在调用视频生成前返回明确错误。任务先以原素材地址领取防重回执，再上传素材，重复提交同一任务不会因签名变化重复上传或生成。

#### 视频 · Seedance 请求与创作要点

- 参考图与首帧语义不同。一个 reference_image 仍然是外观、主体或风格参考；只有明确选择首帧/首尾帧时才发 first_frame / last_frame。
- 方舟直连仅 Seedance 2.5 提供显式编辑和延长模式；2.0 系列使用全能参考搭配视频和提示词表达意图。Comfly Mini 同样使用全能参考。其他中转渠道沿用现有编辑与延长接入。2.5 的首帧、首尾帧、编辑和延长跟随素材比例；普通参考模式保留选定比例。2.5 编辑发送 `duration=-1` 和 `omni_reference_task_type=edit`，延长发送 `omni_reference_task_type=extend`。
- 能力目录与 HTTP 校验中 2.5 图/视频上限为 30 / 10，2.0 系列为 9 / 3。素材分别按类型编号，图片1和视频1可以同时存在。排列依据上传顺序，不因在提示词中先提到图片2就交换素材位置。
- 先写主体、环境与主要动作，再写镜头、视觉风格、台词与声音。多个素材各自明确用途；不要重复堆砌相互矛盾的镜头要求。
- 2.5 长叙事可按整数秒分段，时间范围与总时长一致；2.0 使用“镜头一、镜头二”表达顺序，不能承诺精确时间轴控制。电商视频在 2.0 系列中将原时间标为动作定位记录，口播依照镜头顺序与语义停顿，不强制每个短动作段重新起腔。图生视频主要描述画面接下来如何变化，避免反复重述静态图片。
- 编辑写明目标素材、修改范围、保留范围。延长写后续动作与镜头，不重写原片剧情。

[Seedance 2.5 官方说明](https://ark.volcengine.com/region:cn-beijing/docs/ark/seedance-2-5) · [Seedance 2.0 官方说明](https://ark.volcengine.com/region:cn-beijing/docs/ark/seedance-2-0) · [创建视频任务](https://ark.volcengine.com/region:cn-beijing/docs/ark/create-video-generation-task-api)

#### 视频 · 渠道路由与字段映射

分发实现见 `src/backend/internal/generate/video_endpoints.go`，字段构造由同目录各家族适配文件维护；前端只维护能力和输入约束，不另存一套端点及请求组装实现。

- 火山官方 `ark.<region>.volces.com` 只使用 `/api/v3/contents/generations/tasks` 及对应任务查询，不附加网关前缀或降级为统一格式。其他渠道的 Seedance 首选 `/seedance/v3/contents/generations/tasks`。切换到统一 `/v2/videos/generations` 时将 `content` 转为 `prompt`、`images` 和 `video`。需要参考音频、多视频或无法用统一格式表达图片角色的任务只使用官方格式。参考素材写 `reference_image`，首尾帧才写对应帧角色。当渠道支持 `/seedance/v3/assets/create` 与 `/seedance/v3/assets/query` 时，可通过 `POST /api/generate/seedance/precheck` 在深度转换、素材入库或选用阶段提前完成本地视频 2~30 秒时长校验及 Seedance 合规检测，也可以在提交视频时自动上传并轮询等待状态变为 `Active` 后以 `asset://{assetId}` 引用；若素材包含敏感内容或检测未通过，在提交视频任务前直接拦截并提示更换素材。
- Seedance 素材缓存按渠道、凭证摘要、型号及工作区隔离，预检携带当前型号。缓存复用前重新查询状态；明确不存在、删除或过期时从原始素材重新注册，鉴权或合规失败直接拦截。404 不再视为审核通过；查询接口不支持且新建素材未确认 `Active` 时，使用原始素材链接且预检不标为通过。素材重建发生在生成提交之前，不会自动重发已经提交的付费任务。
- Comfly 的[素材上传](https://gpt-best.apifox.cn/api-440932655)与[状态查询](https://gpt-best.apifox.cn/api-441771025)接口不提供型号选择参数。其 [Seedance 2.5 官方格式](https://gpt-best.apifox.cn/api-515548387)支持公网素材 URL，因此在 `ai.comfly.org` / `comfly.org` 的 2.5 请求中，自动注册的图片和视频完成合规检查后仍使用原始 HTTP(S) 链接提交，避免依赖素材接口与生成接口的资产作用域一致。本地 `/storage/` 素材重新上传并使用本次签名链接，不把本地路径发往上游；显式输入的 `asset://` 仍校验并原样使用。已授权人像的资产引用方式仍取决于上游规则，不能将预检通过视为生成必然成功。
- 可灵官方使用 `/v1/videos/text2video`、`image2video` 或 `omni-video`，网关保留 `/kling` 前缀。Omni 参考图不标帧 type，首尾帧写 `image_list.type`；视频参考使用 `video_list.refer_type=feature`，编辑使用 `base`，省略时长、关闭 multi_shot，视频原声随用户声音开关保留或丢弃，`sound` 固定 off。可灵比例仅为 16:9 / 9:16 / 1:1，不因字段允许 image_tail 就推断支持仅尾帧。
- 可灵官方动作控制使用 `/motion-control/kling-3.0` 或 `/motion-control/kling-2.6`，采用 contents / settings，人物朝向跟随参考视频，允许输入 3–30 秒视频，实际时长由上游提取到的有效动作决定；不发送用户生成时长和比例。查询使用 `/tasks?task_ids=...`，按精确任务 ID 读取 data 数组及 outputs 中的视频。Comfly 使用已核实的旧版 `/kling/v1/videos/motion-control` 与对应 GET 查询，携带 `model_name`、`image_url`、`video_url`、`character_orientation=video`、`mode=std/pro` 以及 `keep_original_sound`；不把新版 contents / settings 发给该接口。其他未核实渠道不显示动作控制。本地图片转换为裸 Base64，视频必须为公网地址或经已配置对象存储上传的工作区素材。
- Wan 在千问 / DashScope 主机只走原生 `/api/v1/services/aigc/video-generation/video-synthesis`；Comfly 使用 `/qwen/api/v1/...`。Comfly 的透传端点明确拒绝路由时，可切换到 `/v1/videos` 的统一 JSON 并查询同一格式的任务地址。其他网关按 `/wan`、`/qwen`、原生路径排列候选，保留 `{ model, input, parameters }` 和异步请求头。
- Vidu 官方 api.vidu.cn / api.vidu.com 使用 `/ent/v2` 和 `Authorization: Token ...`，提交与查询都不加网关前缀；其他网关保留原协议。按方式使用 `text2video`、`img2video`、`start-end2video`、`reference2video`；保留渠道别名，不把所有型号重写为 Q4。
- Vidu 图片在提交前统一准备：当前工作区 `/storage/...` 图片读取并转换为带 MIME 前缀的 Base64，保留参考顺序和公网图片链接，`//` 链接补为 HTTPS；本地原图不改写。无需为图片单独配置对象存储。最终请求体超过 20MB 时在本地拒绝，并提示压缩图片或改用公网链接。
- Grok 在官方全球地址 `api.x.ai` 使用 `/v1/videos/generations` 和 `/v1/videos/{request_id}`，服务重启后的查询也使用官方路径。`us.api.x.ai` 当前不开放视频接口，在本地提示切换全球地址。其他中转保留 `/xai/v1/videos/...`；已含 `/xai/v1` 的渠道地址不重复添加前缀。参考图写 `reference_images`，首帧与尾帧分别写 `image`、`last_frame`，预置音色写 `reference_audios`，查询识别 `request_id` 与 `video.url`。当前工作区 `/storage/` 图片在防重领取后转成带 MIME 的 data URI，保留素材顺序，不要求配置对象存储；本地 MP4 视频沿用应用 32 MiB 上限并转换为 data URI。其他工作区、非法路径与格式在生成前拒绝。
- H3 根据所选主机区分协议：MiniMax 官方主机使用 `POST /v2/video_generation`，媒体放在带 role 的 `content` 中，分辨率为 `768P` / `2K`，查询使用 `GET /v2/query/video_generation/{task_id}`。界面原有 `720P` / `1080P` 持久化值分别映射为这两个官方档位，原生值也可提交。
- 秘塔 H3 精确识别 `metaso.cn`，使用 `POST https://metaso.cn/api/minimax/v2/video_generation` 与 `GET https://metaso.cn/api/minimax/v2/query/video_generation/{task_id}`。渠道地址可填站点根、`/api`、`/api/minimax` 或 `/api/minimax/v2`，运行时统一为上述路径；提交保留官方 `content`（包括 `reference_audio`）并默认 `fast_mode=false`。查询识别 `task.status` 与 `task.content.url`，服务重启后仍使用秘塔路径，不回退到旧 flat 接口。成片由 `files.metaso.cn` 提供，媒体代理仅精确允许该文件域名，原样保留上游签名参数；访问仍须经过应用鉴权和网络地址校验。
- 秘塔默认 480P，应用将 480P / 768P / 1080P / 2K 的生成时长统一限制为 4–15 整数秒，避免触发超过 15 秒的翻倍计费。旧 `720P` 只兼容映射为 768P，`1080P` 保持 1080P，不映射为 2K；官方与其他渠道的规格沿用各自规则。参数选项、分镜时长规划与前后端提交校验均遵循此上限，旧草稿超过 15 秒时不得提交。
- 秘塔 H3 的 IR Context 用于优化多模态素材理解与提示词表达，默认开启，开启时按 0.05 元/次单独计费。生成参数提供独立开关，提交时显式传入布尔字段 `context_ir_enabled`；`true` 开启、`false` 关闭，其优先级高于秘塔控制台的全局 H3-Context-IR 开关。旧草稿未保存该字段时默认开启，显式关闭在草稿和历史任务复用中保留；其他渠道不转发此字段。提交诊断记录实际出站值 `contextIrEnabled`。
- 秘塔渠道超过 15 秒的基础费、素材费和输出费会翻倍，因此本应用不提供超过 15 秒的生成；IR Context 仍按 0.05 元/次原价单独计费，关闭时不计该项费用。参数面板展示应用时长上限和当前 IR Context 开关状态，不用其他渠道的固定报价推算秘塔实际金额。视频再生成仍按其独立接口限制执行，本项目没有接入再生成接口。此处秘塔接口与规格依据用户提供的渠道说明，不外推至 MiniMax 官方或其他网关。
- Comfly 的 H3 使用已发布的 `POST /v1/videos` multipart 表单，图片、视频、音频分别使用 `imageUrls` / `videoUrls` / `audioUrls` 同名重复字段，`seconds` 为字符串，分辨率为 `768P` / `2k`。文生使用 `text-to-video`，首帧及首尾帧使用 `image-to-video`，全能参考使用 `multimodal-to-video`；查询为 `/v1/videos/{task_id}`。不自动尝试其标记未开放的 JSON 或官方格式接口。其他网关保留原有统一格式候选。`/minimax/v1/video_generation` 使用 `content`，从 `task.id` 读取任务编号。

候选路径只在代码允许的明确拒绝条件下继续尝试，不能理解为任意失败都会换地址。5xx、网络错误和成功响应缺少任务号可能意味着已接单，须保留未知状态。渠道结果 URL 不保证长期有效，完成后按媒体保存流程处理。

##### 可灵 4.0 官方线路

在设置添加可灵官方服务商后，将 `kling-4.0` 或 `kling-4.0-flash` 绑定到该服务商。按模式分别提交到 `/text-to-video/{model}`、`/image-to-video/{model}` 或 `/omni-video/{model}`，分辨率和时长使用 `settings`。图生比例随关键帧，文生选择固定比例，Omni 支持自动比例。参考素材按 `refer_image`、`feature_video` 传入，编辑用第一个视频作为 `base_video`。查询固定走 `GET /tasks?task_ids=...`。声音沿用官方模型行为。

[可灵 4.0 Omni API](https://kling.ai/document-api/api/video/4-0/video-omni) · [可灵 4.0 Flash Omni API](https://kling.ai/document-api/api/video/4-0-flash/video-omni)

#### 视频 · 任务回执与恢复

视频接口在付费提交前按工作区和客户端标识原子领取任务；同标识不同参数报冲突，重复请求返回原操作。响应可带 `submissionOutcome`，用于区分已接受、明确拒绝与未知提交。

新提交同时保存脱敏 `submissionDiagnostics`：渠道模型标识、实际提交端点的 host/path、音频参考数量与角色、原始本地文件及提交引用的 SHA-256、本地源时长与实际提交时长、是否截取、明确提供的声音开关和提交结果。记录按工作区和任务隔离，保存在应用数据目录 `submission-receipts/video`，不保存密钥、签名链接、音频内容或绝对素材路径。提交前记录失败会在付费调用前停止；提交后记录更新失败仅返回 `diagnosticsSaved=false`，不把已受理任务改成可重提。按 `taskKey` 查询或幂等复用时可恢复诊断，旧任务没有该记录时不推断当时的请求。诊断证明应用实际发送了哪些内容，不能证明渠道已采用参考音频或将渠道别名等同于未返回的底层型号。

没有收到上游任务号时先查 `GET /api/generate/video?taskKey=原客户端标识`；取得任务号后用 `?taskId=原任务号&model=原模型` 查询，并携带原渠道信息。未知状态不能自动另建付费任务，服务重启后也应先核对原回执。旧客户端未保存标识时，无法保证重新 POST 的跨请求防重。

Seedance 方舟直连在请求边界将项目的 mini 和 2.5 别名映射为 `doubao-seedance-2-0-mini-260615` 和 `doubao-seedance-2-5-260628`。任务保留所选模型，查询分别读取方舟 `content.video_url` 和统一网关 `data.output`，原样保留成片 URL 签名参数。 [方舟型号](https://console.volcengine.com/ark/region:cn-beijing/docs/model-list) · [网关查询协议](https://gpt-best.apifox.cn/api-343444780)

电商视频使用[商品短片](#video-sales)与画布节点；画布素材保存见[无限画布](#canvas)。

#### 视频 · 官方能力与渠道边界

能力核对日期为 2026-11-11。同系列型号按各自规格校验。

- Gemini Omni Flash 1.2 走 fal 的 `google/gemini-omni-flash/v1.2/` 提交端点。保存 `request_id`，通过共享的 `/google/gemini-omni-flash/requests/{id}/status` 和 `/google/gemini-omni-flash/requests/{id}` 查询状态与结果。Google Interactions 协议为独立官方线路。 [fal 队列](https://fal.ai/docs/documentation/model-apis/inference/queue) · [Google Omni](https://aistudio.google.com/docs/omni?hl=zh-cn)
- Google Gemini API 的 Veo 3.1 Preview 已下线，项目中的 Google Cloud Veo 3.1 使用已发布的 GA 模型。视频理解文档对应文本分析流程。 [Google 视频生成](https://aistudio.google.com/docs/video?hl=zh-cn) · [Google 视频理解](https://aistudio.google.com/docs/video-understanding?hl=zh-cn)
- MiniMax H3 的 Context IR、普通提交和二次编辑各有独立协议。应用现有生成路径使用 V2 创建和查询，二次编辑端点未挂到普通生成请求。 [H3 Context IR](https://platform.minimax.cn/docs/api-reference/video-generation-v2-h3-context-ir) · [H3 二次编辑](https://platform.minimax.cn/docs/api-reference/video-generation-v2-regeneration)

- Omni Flash 的来源 / 参考角色使用 [Google 官方标签](https://aistudio.google.com/docs/omni#set-image-roles)：首帧 `<FIRST_FRAME>`、尾帧 `<LAST_FRAME>`、编辑源 `<VIDEO_0>`、延长源 `<PREVIOUS_VIDEO>`，普通参考图和视频使用各自 REF 标签。标签进入实际 JSON / multipart 提示词，不能只在界面上改名称。
- Veo 延长已分两条链路：Google Cloud GA 使用 `predictLongRunning` / `fetchPredictOperation` 原生延长，新增 7 秒；Comfly 公布的 Veo 接口没有原生延长字段，采用“末帧续拍延长”，以原片最后一帧调用图生视频生成 8 秒续段，再通过 FFmpeg 自动拼接。界面显示当前方法，不能将续拍宣称为原生视频上下文延长。[Cloud 延长限制](https://docs.cloud.google.com/gemini-enterprise-agent-platform/models/video/extend-videos)、[Comfly 图生视频](https://gpt-best.apifox.cn/api-343632235)。
- Cloud Base URL 必须包含项目与区域，例如 `https://us-central1-aiplatform.googleapis.com/v1/projects/PROJECT_ID/locations/us-central1/publishers/google`，凭证使用 Google Cloud Bearer 访问令牌；选择普通 / Fast 分别映射 `veo-3.1-generate-001` / `veo-3.1-fast-generate-001`。支持文生、首帧、首尾帧、参考图和原生延长。操作编号校验所属项目、区域、模型，再编码保存到任务回执；轮询通过 POST 发送 `operationName`。本地及 HTTP(S) 素材转换为 `bytesBase64Encoded`，Cloud Storage 素材可用 `gcsUri`。输入原片要求 MP4、1–30 秒、24 fps、16:9 或 9:16，720P / 1080P / 4K；本地和下载原片在付费生成前预检。内联成片保存至当前工作区，GCS 结果通过固定 Google 存储端点鉴权下载。
- Comfly 的 Veo 参考图线路 `veo3.1-components` 已下线。普通 Veo 继续支持首帧、首尾帧与延长。Fast 别名映射至 Comfly 的 `veo3.1`，原始所选型号仍保存在任务中。Comfly 延长仅接受一段 1–30 秒原片，不混用参考图和音频，比例须与原片一致。原片及拼接计划先持久化，再提交付费续拍；查询返回续段后先报告拼接进度，只有完整成片校验成功才标记成功。保留原片声音，续段无声时补齐静音轨以保持音画时长；完成地址为拼接后的工作区视频。重复提交沿用回执，拼接失败或重启后查询恢复拼接，不重新付费生成。浏览器本地视频先存入工作区，无需为这条链路配置 OSS；现有本地上传上限为 32 MiB，后端公网原片及成片读取上限为 128 MiB。私有恢复素材位于数据目录 `submission-receipts/video-extension`，不能作为垃圾缓存清理。
- Sora 官方 Videos API 与 Sora 2 / Pro 已于 2026-09-24 移除，保留的渠道别名不代表官方编辑、重混或延长接口仍然可用。[OpenAI 下线公告](https://developers.openai.com/api/docs/deprecations)。
- 分镜复刻模板默认首帧与 768P，完整模式列表不会被模板过滤；手动选择其他方式后，预览、提示词技能、素材校验和提交共同使用所选方式。仅默认首帧流程保留秘塔专用限制；改为其他方式时，用户须按该方式调整连线，文生不能带视觉素材，首尾帧须恰好两张图片。

#### 视频 · 接入边界与验证

通用视频 API 与电商视频口播接入上述 Seedance、H3、Wan 与 Vidu Q4 文件音频参考，以及 Grok 1.5 官方预置音色；画布当前仍只接入图片、参考视频与输出音频开关。H3 的角色库、局部蒙版、样片模式、2K 再生成和超长视频拼接不作为已完成功能。H3 的 2K 分辨率选项不等于接入另一条付费再生成接口。

正式请求映射回归测试保留在源码旁的 `*.test.ts` / `*_test.go`；只有一次性验证脚本、截图和报告放项目外。统一检查使用 `pnpm check`。模拟测试通过只验证适配行为，不证明素材质量或渠道在线可用。

#### 视频 · 其他厂商依据

- [Google Veo API 与 Prompt 指南](https://ai.google.dev/gemini-api/docs/veo?hl=zh-cn)、[Gemini Omni Flash 视频生成与编辑](https://ai.google.dev/gemini-api/docs/omni?hl=zh-cn)：用主体、动作、镜头与音效组织描述；参数组合按时长、分辨率、参考方式校验。
- [可灵能力表](https://kling.ai/document-api/guides/capability-map/video)、[文生视频字段](https://kling.ai/document-api/api/video/2-6/text-to-video/legacy)、[Omni 素材结构](https://kling.ai/document-api/api/video/o1/video-omni/legacy)、[3.0 创作指南](https://kling.ai/quickstart/klingai-video-3-model-user-guide)：质量 mode 与生成端点互不混用；对话注明说话主体，镜头叙事明确先后关系。部分页面仅官方搜索索引可读；[动作控制](https://kling.ai/document-api/api/video/motion-control/2-6)与[接口更新](https://kling.ai/document-api/updates/api)用于核对当前动作控制、4K 和视频参考限制。
- [MiniMax H3 创建接口](https://platform.minimax.cn/docs/api-reference/video-generation-v2-create)、[官方查询接口](https://platform.minimax.cn/docs/api-reference/video-generation-v2-query)、[H3 创作示例](https://platform.minimax.io/docs/guides/video-prompt)：官方 V2 使用带 role 的 `content` 数组；参考音频为 `audio_url: { url }` 和 `role=reference_audio`。[Comfly H3](https://gpt-best.apifox.cn/api-495802284)使用 multipart 和 `audioUrls`，其[查询接口](https://gpt-best.apifox.cn/api-495802285)使用 `/v1/videos/{task_id}`。2K 再生成是另一条付费接口，未接入。提示词分别交代人物、环境、产品、音色和风格素材的用途。
- [万相 3.0 API](https://help.aliyun.com/zh/model-studio/wan3-video-generation-api-reference)、[使用指南](https://help.aliyun.com/zh/model-studio/wan3-video-generation-guide)：保持 input.media 的角色和各类型编号一致；现有适配保留 prompt_extend 智能改写。
- [Grok 视频生成](https://docs.x.ai/developers/rest-api-reference/inference/videos)、[编辑](https://docs.x.ai/developers/rest-api-reference/inference/videos#video-edit)、[延长](https://docs.x.ai/developers/rest-api-reference/inference/videos#video-extension)：创建任务的 request_id 是此系列的任务编号。成片地址在 `video.url`。
- [Vidu Q4 图生视频](https://platform.vidu.cn/docs/api-reference/video-models/vidu-q4-preview/image-to-video)、[参考生视频](https://platform.vidu.cn/docs/api-reference/video-models/vidu-q4-preview/reference-to-video.md)：参考图走 `reference2video`，首帧才走 `img2video`。渠道型号仍用现有别名，不替换成 `viduq4-preview`。
- [OpenAI 服务变更公告](https://developers.openai.com/api/docs/deprecations)：核对官方服务状态时使用；项目保留的 Sora 渠道别名须另向渠道确认。

Comfly 一致性回归覆盖当前批准目录的所有可见生成方式：校验所需素材、允许时长和比例、适配后的素材保留与出站端点。H3 首帧及首尾帧面板显示自适应比例，与实际 multipart 请求一致。这些测试不等同于 Comfly 线上成片验收。

<a id="models-语音合成与音频处理"></a>

### 语音合成与音频处理

#### 语音 · 当前范围

`POST /api/generate/audio` 当前调用语音合成 `SynthesizeSpeech`，不是音乐生成入口。语音默认配置在 `src/shared/domain/models/modalityDefaults.ts`，设置页与此 HTTP 接口省略模型时使用 `speech-2.8-hd`。

模型名识别、设置页条目和完整业务链路是不同层次。识别到 Whisper 或音乐模型名不代表已接入转写、字幕提取或歌曲生成。

#### 语音 · 请求与结果

以下为请求体示例；应用鉴权、工作区及音频渠道凭证由统一请求层携带。音色应使用该渠道可用的 voice id。

```json
{
  "model": "speech-2.8-hd",
  "text": "这款衬衫采用宽松版型，适合日常通勤搭配。",
  "voice": "male-qn-qingse",
  "speed": 1,
  "volume": 1,
  "format": "mp3"
}
```

文本读取 `prompt`，为空时读取 `text`；接口还读取 `model`、`voice`、`speed`、`volume`、`format` 和渠道凭证。当前业务接口不读取 `pitch`、`emotion`，不能将上游全部参数直接抄入产品样例。

成功时返回 `success`、`taskId`、`recordId`、`model`、`status: "SUCCESS"`、`audioUrl`、`prompt`，可能附带 `usage`；不返回 `durationSeconds`。上游字节结果保存为工作区音频，拿到远端 URL 时沿实际保存结果返回可播放地址。

`GET /api/generate/audio?taskId=...` 或 `?taskKey=...` 查询本地任务记录；不是向 Suno 等上游查询音乐队列。音频提交使用统一操作回执。同一次操作复用原 `x-idempotency-key` 或 `clientTaskId`，同时提供时二者须一致。响应丢失先查原记录，提交结果未知时沿用原操作标识。

#### 语音 · 家族适配

`src/backend/internal/generate/speech.go` 根据模型 ID 生成候选请求：

- MiniMax：`speech-*`、minimax、t2a 家族优先 `/v1/t2a_v2`，文本写入 `text`，音色与语速、音量写入 `voice_setting`。
- ElevenLabs：优先 `/v1/text-to-speech/{voice_id}`，使用 `model_id`。
- CosyVoice：优先 `/api/v1/services/aigc/text2audio/generation`，文本和音色放 `input`。
- 豆包 TTS：优先 `/api/v1/tts`，音色使用 `voice_type`。
- 其余使用 `/v1/audio/speech`，文本映射为 `input`。

前四类还保留 OpenAI 兼容候选路径，是否继续尝试取决于 `speech.go` 的错误处理；不能一概宣称仅 404/405 才继续。不同家族的音色、格式与参数并不通用，实际能力还取决于渠道。

#### 语音 · 维护

通用语音合成接口与已保存的语音模型配置保留。

实现真源为 `src/backend/internal/generate/audio_route.go` 与同目录 `speech.go`。厂商参考见 [OpenAI Audio](https://platform.openai.com/docs/api-reference/audio) · [MiniMax Speech](https://platform.minimaxi.com/document/t2a_v2) · [CosyVoice](https://help.aliyun.com/zh/model-studio/cosyvoice) · [ElevenLabs](https://elevenlabs.io/docs/api-reference)。

<a id="models-现有渠道兼容"></a>

### 现有渠道兼容

对话、文案与视觉分析的项目默认选择为 `gpt-6-luna`，已有的用户选择优先。模型选择器会区分官方与聚合渠道，绑定厂商 API 时使用上表的地址和对应凭证。

Veo 3.1 Pro (Gateway) 对应网关 ID `veo3.1-pro`。Google Cloud 的 Veo 3.1 目录列出 Generate、Fast Generate 和 Lite Generate。[Google Cloud Veo 3.1](https://docs.cloud.google.com/gemini-enterprise-agent-platform/models/veo/3-1-generate)

渠道 ID 与别名统一在模型目录登记，调用保留所选渠道的上游 ID，例如 `seedream-v5-pro`。Midjourney 现有网关使用 `midjourney` → `mj_fast_imagine` 的 Imagine / Action / Fetch 流程。秘塔 MiniMax H3、Comfly 及已有 Sora 条目沿用各自协议，详见[视频生成](#models-视频生成)。

#### 网关文档标识

资料站点：https://gpt-best.apifox.cn。以下标识供查找网关资料使用，不是运行时请求端点。

| 模型 / 协议 | API ID → 文档 slug |
| --- | --- |
| `gpt-image-2.5-flare` | `515692647` → `gpt-image-2.5-flare-generations`<br>`515693438` → `gpt-image-2.5-flare-edits` |
| `gpt-image-2.5-sunburst` | `515693868` → `gpt-image-2.5-sunburst-generations`<br>`515694152` → `gpt-image-2.5-sunburst-edits` |
| `gpt-image-2` | `514117865` → `gpt-image-2-generations`<br>`528133582` → `gpt-image-2-edits`<br>`447261009` → `gpt-image-2-official-generations`<br>`447258891` → `gpt-image-2-official-edits` |
| `nano-banana-pro` | `420361512` → `nano-banana-pro-generations`<br>`420361517` → `nano-banana-pro-edits`<br>`406882253` → `nano-banana-pro-gemini-official` |
| `nano-banana` | `341817446` → `nano-banana-generations`<br>`341817449` → `nano-banana-edits`<br>`363472251` → `nano-banana-gemini-official` |
| `doubao-seedream-4-0-250828` | `302915860` → `dalle-generations`<br>`288978020` → `dalle-edits` |
| `doubao-seedream-4-5-251128` | `302915860` → `dalle-generations`<br>`288978020` → `dalle-edits` |
| `doubao-seedream-5-0-260128` | `302915860` → `dalle-generations`<br>`288978020` → `dalle-edits` |
| `seedream-v5-pro` | `514194485` → `seedream-v5-pro` |
| `qwen-image-max` | `302915860` → `dalle-generations` |
| `z-image-turbo` | `302915860` → `dalle-generations` |
| `qwen-image` | `332494686` → `qwen-image` |
| `qwen-image-edit` | `338005095` → `qwen-image-edit`<br>`338005715` → `qwen-image-edit-async` |
| `midjourney` | `139393505` → `mj-imagine`<br>`139393501` → `mj-action`<br>`139393509` → `mj-fetch` |
| `flux` | `258068997` → `flux-dalle`<br>`303213093` → `flux-edits` |
| `flux-pro-max` | `258068997` → `flux-dalle`<br>`382419079` → `flux-2-pro` |
| `grok-4.1-image` | `512413121` → `grok-4.1-image-generations`<br>`512843738` → `grok-4.1-image-edits` |
| `grok-4.2-image` | `509383421` → `grok-4.2-image`<br>`512857860` → `grok-4.2-image-generations`<br>`512878064` → `grok-4.2-image-edits` |
| `grok-imagine-image-quality` | `515602253` → `grok-imagine-image-quality-generations`<br>`515605101` → `grok-imagine-image-quality-edits` |
| `veo3.1` | `343590061` → `veo-text2video`<br>`343632235` → `veo-image2video`<br>`343593236` → `veo-query` |
| `veo3.1-fast` | `343590061` → `veo-text2video`<br>`343632235` → `veo-image2video`<br>`343593236` → `veo-query` |
| `omni_flash-10s` | `514127998` → `omni_flash-10s`<br>`483608139` → `veo-omini`<br>`483608140` → `veo-omini-query` |
| `kling-video-v3` | `216574019` → `kling-text2video`<br>`216574020` → `kling-image2video`<br>`253413276` → `kling-query` |
| `kling-video-v3-omni` | `384889432` → `kling-omni-video`<br>`384982099` → `kling-omni-query` |
| `kling-video-v2-5-turbo` | `216574019` → `kling-text2video`<br>`216574020` → `kling-image2video` |
| `kling-video-v2-6` | `216574019` → `kling-text2video`<br>`216574020` → `kling-image2video` |
| `doubao-seedance-2-0-260128` | `510664179` → `seedance-2-0-unified`<br>`513325304` → `seedance-2-0-official` |
| `doubao-seedance-2-0-fast-260128` | `510675713` → `seedance-2-0-fast-unified`<br>`513325331` → `seedance-2-0-fast-official` |
| `doubao-seedance-2.0-mini` | `510506694` → `seedance-2.0-mini-unified`<br>`513301405` → `seedance-2.0-mini-official` |
| `doubao-seedance-2.5` | `515403085` → `seedance-2.5-unified`<br>`515548387` → `seedance-2.5-official` |
| `sora-2` | `358024351` → `sora-2-text2video`<br>`358024500` → `sora-2-image2video`<br>`358024353` → `sora-2-query`<br>`362481361` → `sora-2-official-create`<br>`362760648` → `sora-2-official-query` |
| `sora-2-pro` | `358024351` → `sora-2-text2video`<br>`362481361` → `sora-2-official-create` |
| `MiniMax-H3` | `495802284` → `minimax-h3`<br>`495802285` → `minimax-h3-query`<br>`514901439` → `minimax-h3-unified` |
| `wan3.0-video` | `515688928` → `wan3.0-video-unified`<br>`510825402` → `wan3.0-video-official` |
| `grok-imagine-video-1.5` | `515382337` → `grok-imagine-video-1.5-unified`<br>`510458707` → `grok-imagine-video-1.5-official` |
| `viduq3` | `374481802` → `vidu-text2video`<br>`374481658` → `vidu-image2video`<br>`374481783` → `vidu-reference`<br>`374481785` → `vidu-start-end`<br>`374481817` → `vidu-query` |
| `viduq3-mix` | `374481802` → `vidu-text2video`<br>`374481817` → `vidu-query` |
| `viduq3-turbo` | `374481802` → `vidu-text2video`<br>`374481817` → `vidu-query` |
| `viduq3-pro` | `374481802` → `vidu-text2video`<br>`374481817` → `vidu-query` |
| `viduq4-preview` | `374481802` → `vidu-text2video`<br>`374481658` → `vidu-image2video`<br>`374481783` → `vidu-reference`<br>`374481785` → `vidu-start-end`<br>`374481817` → `vidu-query` |
| `multimodal-chat` | `139393491` → `chat-completions`<br>`287782723` → `chat-stream`<br>`139453850` → `chat-vision`<br>`321040299` → `chat-video`<br>`287782788` → `chat-structured`<br>`223322111` → `chat-tools`<br>`228980408` → `claude-messages`<br>`350079690` → `gemini-official`<br>`321434971` → `responses-create` |

Comfly 的 GPT-Image-2 带参考图时用 multipart 上传到 `/v1/images/edits`，沿用异步任务查询。 [Comfly 编辑接口](https://gpt-best.apifox.cn/api-447258891)

#### 渠道显示

模型选择器上的短名来自 `src/shared/domain/models/deepseek.ts`。新增渠道时只加一行登记：

- 官方接口设置 `kind: 'official'`，触发器显示「官方」。
- 第三方网关默认显示渠道 id 的首字母大写。两个网关首字母相同时，给后接入的渠道写上明确的 `badge`。
- 未登记的自定义渠道 id 也回退为首字母大写。完整渠道名仍用在设置页和提示信息里。

### OpenAI 接入与多渠道分组约定

- **文本接口形态**。OpenAI、xAI 官方线路，以及 DeepSeek 官方已适配模型的文字和图片请求默认使用 Responses。其他兼容渠道通过模型、渠道模板或绑定端点选择协议。显式 Chat Completions 配置继续适用于普通文字业务。原视频理解沿用渠道的 Chat Completions 视频格式或原生视频协议。
- **连接检测**。设置页有已绑定文本模型时用该模型测试实际推理接口，优先选择默认模型。其他渠道的设置检测和模型发现仍查询目录。后台按每个模型绑定的协议与端点探活。Responses 探活需收到完整结果。
- **生图与语音官方参数兼容**：GPT Image 系列走 `/v1/images/generations` 与 `/v1/images/edits`；OpenAI TTS（`gpt-4o-mini-tts` / `tts-1`）走 `/v1/audio/speech`，自动省去非官方 `volume` 字段、将倍速限定在 `0.25~4.0`，并映射为 OpenAI 官方支持音色。
- **选择器多渠道分组**：生图、视频与音频节点固定使用 `API` / `Fal` / `官渠` 三段分组；对话模型固定使用 `API` / `自定义` / `官渠` 三段分组，并自动隐藏空分组。官方直连域名自动归入 `官渠`，同分段多线路时通过线路选择框展示来源服务商名称。

### DeepSeek 接入约定

思考档位与运行流程见[文本协议与思考强度](#models-文本协议与思考强度)和[助手执行机制](#assistant-runtime)。

- 设置页使用正式 Base URL `https://api.deepseek.com`，通过 Bearer API Key 认证；Beta 地址不作为全局网关。
- 助手使用 `/responses` 发送当前会话历史。Flash 的视觉内容使用用户消息中的 `input_image`。生成图片和视频使用各自的网关适配器。
- 模型发现使用 `GET /models`，结果仍需经过项目批准模型筛选；查询余额使用 `GET /user/balance`，金额字段按字符串处理。
- 工具轮次保留 `reasoning_content`，规范空消息内容，并按项目兼容逻辑处理思考模式下的 `tool_choice`。工具参数在执行前校验，截断参数不得执行。
- 流式回复按 SSE 处理，同时读取推理、正文与用量；空回复、截断或上游中止不能当作成功完成。

参考：[Chat Completions](https://api-docs.deepseek.com/zh-cn/api/create-chat-completion)、[图像理解](https://api-docs.deepseek.com/zh-cn/guides/vision)、[思考模式](https://api-docs.deepseek.com/zh-cn/guides/thinking_mode)、[模型列表](https://api-docs.deepseek.com/zh-cn/api/list-models)、[查询余额](https://api-docs.deepseek.com/zh-cn/api/get-user-balance)。

<a id="models-调用与回执"></a>

### 调用与回执

#### 渠道检测、提交和查询

在「设置 → API 接入」编辑 Comfly、SoonStudio 或自定义服务商时，可用「发现模型」读取该渠道已保存地址和密钥对应的目录，再勾选导入。每条模型绑定当前渠道，同一渠道下已导入的模型已标记。目录读取失败或没有目标型号时，可在同一渠道手动添加模型 ID。

| 操作 | 贝壳 API | 关键字段 |
| --- | --- | --- |
| 检测当前渠道 | `POST /api/system/models/fetch` | JSON 中明确传 `baseUrl`、`apiKey`、`providerType`、`isPing: true`。可传 `catalogProtocol`、`catalogPath` 和 `strict: true`。检测只用该地址和密钥，跳转限同源。 |
| 提交图片 | `POST /api/generate/image` | `x-idempotency-key` 标识原操作。JSON 传 `model`、`prompt`、`size`，编辑用 `images` 数组。 |
| 提交视频 | `POST /api/generate/video` | `x-idempotency-key` 或 `clientTaskId` 标识原操作。都传时必须相同。JSON 使用 `model`、`prompt`、`ref_mode`、`duration`、`resolution`、`aspect_ratio` 及所选模式的参考素材。 |
| 恢复丢失的提交回执 | `GET /api/generate/{image或video}?taskKey=原操作标识` | 使用原标识核对受理情况。生成结果未知时保留原操作并继续核对。 |
| 查询已受理任务 | `GET /api/generate/{image或video}?taskId=上游编号&model=原模型` | 请求头 `x-task-record-id` 填提交返回的 `recordId`。同号任务缺少该编号时返回 HTTP 409。 |
| W3 无声成片 | `POST /api/generate/video/silent` | JSON 传已完成视频的 `taskId` 和 `recordId`。同号视频须明确指定记录，处理使用原片。 |

自有渠道的提交和查询携带原 `x-custom-base-url`、`x-custom-api-key`，需要时一并传 `x-custom-protocol` 和请求模板。选择平台渠道时用 `x-relay-mode: platform_only`，服务器按原平台预扣记录找回查询线路。客户端用 `recordId` 识别贝壳记录，用 `taskId` 与上游交换任务状态，用 `taskKey` 在丢失回执时恢复原操作。

| 渠道 | 贝壳使用的上游格式 |
| --- | --- |
| 秘塔海螺 H3 | 目录 `GET /api/openai/v1/models`。H3 生图与编辑 `POST /api/minimax/v2/image_generation`，编辑写入 `images[].image_url`，查询走 `GET /api/minimax/v2/query/image_generation/{task_id}`。视频 `POST /api/minimax/v2/video_generation`，参考素材使用带类型与角色的 `content`，查询走 `GET /api/minimax/v2/query/video_generation/{task_id}`。使用 Bearer。 |
| 模力方舟 | 目录 `GET /v1/models`，文本走 `/v1/chat/completions` 或 `/v1/responses`。H3 生图 `POST /v1/async/images/generations`，单图编辑 `POST /v1/async/images/edits`。H3、Wan 视频走 `POST /v1/async/videos/generations/multimodal`。媒体通过 `GET /v1/task/{task_id}` 查询。使用 Bearer。 |
| Fal 直连与 Comfly · Fal | Fal 直连在 `queue.fal.run` 使用 `Authorization: Key`。Comfly 转发在同一个网关的 `/fal` 使用该网关的 Bearer。提交使用模型端点，查询沿原队列根路径使用 `request_id`。目录检测与队列权限分别核实。 |

秘塔和模力方舟的 H3 生图用原生适配器。其他生图模型按原提交协议查询，已存记录的模型优先于查询参数。旧版秘塔默认地址 `https://api.metaso.cn` 随应用启动迁移，并同步修复同渠道关联模型复制的旧地址。已经存在的生成回执仍用原渠道摘要校验。

[秘塔 API 示例](https://metaso.cn/minimax-h3) · [模力方舟 API](https://moark.com/docs/openapi/v1) · [Fal 队列](https://fal.ai/docs/documentation/model-apis/inference/queue)

- 音频、封面标题与封面设计在模型调用前持久保存操作回执。调用方以 `x-idempotency-key` 标识一次用户意图；音频同时提供 `clientTaskId` 时二者必须一致。回执按工作区、阶段和操作标识隔离，同键同输入只执行一次，同键不同输入或渠道返回冲突。无客户端标识的旧调用会获分配服务端标识，但不同无标识请求仍是不同操作，不能据此识别重复用户意图。
- 统一幂等层在回执读取、领取或结算存储失败时保留原操作标识并返回未知状态，不将“本次未执行”推断为“原操作被拒绝”，也不返回互相矛盾的明确拒绝标记；恢复存储后核对原操作，不自动换标识补发。
- 音频 POST 先领取或核对幂等回执，再校验文本与接口配置。同键参数或凭证变化返回冲突，不另写失败任务覆盖原操作；首次明确校验拒绝也保存回执，重复提交和 GET 查询返回原拒绝结果。
- 带货视频在 POST 前按工作区与生成输入持久保存操作标识，并先保存页面恢复回执；任务名称不参与身份。提交结果未知时复用原标识，只查询原 taskKey，不因刷新、重试或换渠道自动换键补发。只有原操作明确拒绝或提交前取消才释放；已确认完成后的新生成可分配新标识。
- 带货音视频在提交前保存原工作区、渠道摘要、模型及视频计价参数。正常完成、后台任务与原操作恢复的累计用量关联同一操作，部分回执补全不重复增加调用次数；后台视频保留已收到的用量与原记录编号。视频恢复回执同时保存原操作标识及 `recordId`，旧直接轮询通过 `x-task-record-id` 指定原记录，同号渠道任务不会共用用量身份。缺少提交前用量归属的历史任务仅恢复结果，不猜测当前渠道。
- 带货配音在提交前持久保存按工作区与配音输入关联的操作标识；首次回执丢失后，同输入继续核对原音频回执，不分配新标识。后台配音失败仍保留原操作键、未知标志及已收到的用量。浏览器无法保存标识时不提交；已知拒绝与提交前取消可以释放该标识，未知结果不释放。操作领取、完成和明确拒绝后的释放使用同源跨页面排他锁；多页面并发只分配一个待确认标识，普通延迟提交复用已完成操作，只有显式再次生成才能领取新标识。无法取得安全锁时阻止新提交，原任务仍可通过已有回执恢复。
- 普通生成区图片、音频提交结果未知时，使用原 `taskKey` 查询并携带 `closeMissing=true`。后端按工作区、媒体类型原子封闭确实缺失的操作标识，与原 POST 的占位写入竞争；封闭成功后迟到的旧 POST 不调用模型。已有占位、未知回执及历史音频任务不被覆盖；存储故障或旧服务仅返回“查无记录”时保持恢复保护，不能按查询次数超时换键。收到明确失败或已封闭回执后，用户重试才创建新操作。
- 深度任务回执区分确实不存在、执行中、读取失败和已结算。执行中与读取失败均保留恢复保护，不能累计为“未找到任务”后自动放弃原操作。
- 封面客户端先保存每个阶段的操作标识和模型，再调用模型；刷新或断连后先用原接口的 `GET ?operationKey=...` 查询。只有明确的 `operation_not_found` 才可使用原标识提交；回执未知、查询故障或旧后端不支持回执接口时不补发。回执重放保留原用量，客户端按阶段标识去重记账。旧历史中正在进行的文本阶段若没有回执标识，保留待核对状态，不自动重做。
- 浏览器断连不取消已领取的后台操作，执行与结算使用有界独立上下文。服务重启后遗留的未结算回执表示结果未知，不按“仍在运行”推断，也不因等待超时重新调用模型。音频传输错误、408、5xx 或已报告用量的失败不切换端点；只有明确、未报告用量的 404/405/415 协议拒绝允许兼容回退。
- 流式文本失败，以及非流式文本或 Responses 输出校验失败，仍返回已观察到的模型身份和用量，并标记提交结果未知；不携带可被误当成完整回复的正文或工具调用。未收到的用量不估算，已收到的失败用量仍可对账。
- 图片、视频已受理后，状态查询的 401、403、429 和服务异常不作为生成失败证据，继续保留原任务并核对；只有明确的任务终态才结束原任务，不因查询受阻自动重新生成。
- 图片、视频的进行中用量收到后立即以有界独立上下文持久保存；累计回执按输入、输出、总量的已知最大值合并，不相加、不被旧回执回滚。终态没有再次报告用量时返回已保存值；保存失败仍保留本次观察值，并返回 `usagePersisted: false`，不能声称已落库。
- 普通助手聊天在网络提交前持久保存原工作区、有效渠道摘要和轮次标识，并冻结本次请求的渠道参数。流式用量立即按原 turnId 入账，断流不丢弃已观察用量；快照恢复继续补全同一条记录，重复或旧快照不重复计费。历史缺少原统计范围时不猜测归属当前渠道。
- 清空统计先持久保存新的统计代次，再清理旧日志；所有页面在入账、排队、实际写入及读取时均核对回执携带的原代次，存储层不能将旧回执改盖为当前代次；清空前待存记录及迟到旧写入不能复活。提交前保存的用量范围携带原统计代次，助手、生成区、带货和工坊的旧回执重放均不能归入清空后的统计；旧范围未携带代次时按初始代次处理。清空后新增调用正常入账；代次标记无法保存时不删除原历史，并反馈清空失败。
- 浏览器用量按页面独立保存任务回执，读取时合并累计值，跨标签页不写回共享整表；旧日志原位保留。容量不足时保留已有历史，新回执暂留当前页面并显示补存提示，可释放空间后重试或在页面重新获得焦点时补存；补存前关闭页面会丢失尚未落盘的回执。清空统计由用户显式操作。
- 生成区 Agent 在提交前保存用量范围，以原 turnId 关联流式累计用量与恢复快照。重放不重复计数，较旧快照不减少已收到用量；恢复不将用量归入当前新渠道。缺少原范围的旧任务不猜测归属。
- 普通生成区图片、视频和音频以及共享生图 API 仅在确认结果成功后增加成功产出。提交接受回执本身不计成功；进行中、失败或未知回执若带已报告用量则保留消耗，以原操作和记录编号累计合并，成功后提升同一条记录，旧回执不撤销成功。图片失败任务按原 `taskKey` 恢复时同时返回已保存用量、`recordId` 和真实 `taskId`，不依赖再次访问上游。
- 生成区刷新恢复、会话合并与数据库同步统一按原记录编号和本地任务身份匹配，并核对已知工作区、渠道摘要与媒体类型。上游任务号不是全局身份，仅在原统计范围一致、候选唯一且没有记录编号冲突时作为兼容别名；历史缺少原范围时不按任务号猜测合并。数据库回执未包含统计范围时保留本地原范围，不能覆盖为当前渠道。
- 封面按原 `taskKey` 恢复终态时，在导出前按原用量范围补存计费与成功产出；导出失败不丢弃生图回执，重复恢复不重复入账，清空前回执不进入新统计。
- 工坊单图提交前持久保存原用量范围，收到回执后在轮询前确认原记录编号已保存；批次刷新恢复保留这些字段。恢复只查询原任务，并补全同一条用量记录；未保存编号的旧任务优先用原操作键查询，缺少原用量范围时不猜测归属。明确新尝试清除旧编号和用量范围。
- 客户端用量去重按工作区、有效渠道与媒体类型隔离，再关联本地操作标识及服务端记录编号。渠道与工作区只保存摘要，不保存密钥；操作恢复使用提交前保存的原范围。用户明确重试或再次生成会分配新任务标识，并在新提交前重新记录当前工作区和渠道范围，不继承原任务的统计归属；原任务记录不变。多个渠道存在同号任务时，查询通过 `x-task-record-id` 指定原记录，缺少编号则不猜测。旧用量日志缺少范围时保留原样，不自动归属当前工作区或合并进新记录。
- 部分用量补全后更新同一条日志及其参考成本，不增加调用次数或素材数量；明确记录的成本（包括本地深度处理的零成本）不被默认估算覆盖。参考成本仍不代表渠道实际扣费。

- 服务商详情中的地址、密钥、协议和启用状态在点击「保存配置」前仅为编辑草稿。保存时服务商记录、关联模型继承凭证与对应全局凭据成组提交；写入失败保留原运行配置并提示重试。关闭设置会丢弃尚未保存的服务商草稿。新增和移除也必须先完成持久化，才更新界面并提示成功。
- 连接检测结果仅对应检测时的配置版本；编辑、保存、移除或关闭设置后，旧响应不得更新当前检测状态。模型目录检测通过仍不代表生成能力、余额或所有模型可用。
- 共享生图提交与本次轮询使用同一份有效渠道配置，模型完整独立凭证优先于渠道和全局默认值。新生图回执持久保存渠道摘要；刷新后地址、账户密钥、协议或请求模板不匹配时返回 `task_route_changed`，停止向其他渠道查询，也不补发生成。恢复原配置后可继续核对。迁移前没有摘要的旧回执保留原兼容行为，无法追溯其原渠道。
- 新视频回执在调用前保存渠道、模型及凭证的摘要，并在结算时保存实际提交端点对应的查询路径；重启不依赖内存路由缓存。轮询前核对摘要，配置改变时不向上游请求。已保存的终态结果可直接读取；缺少摘要的旧视频进行中任务保留待核对状态，不猜测原渠道。

- 画布节点、创作输入栏、批量清单和灯箱图片工具按模型、渠道和生成方式提供参数。不支持的选项和只有固定值的选择器直接隐藏。图片输出尺寸与 GPT Image 生成质量独立设置；视频按生成方式、比例、清晰度和时长的依赖顺序校正旧配置，清单预览使用同一套参数。支持音频开关的模型按当前选择提交。

<a id="models-接入维护流程"></a>

### 接入维护流程

1. 分清设置种子、批准目录、模型能力与渠道路由，保留用户所选渠道别名，不擅自替换为官方型号。
2. 在现有共享能力与 Go 适配器中补齐参数、提交和查询；新增对外接口时同步 `src/shared/contracts/openapi.yaml`，不另建 Node API。
3. 同步尺寸、时长、分辨率、输入数量、参考角色及错误处理，分别核对前端选项、契约与后端校验。
4. 为必要适配行为增加源码旁回归测试，执行 `pnpm check:model-catalog`、`pnpm check:openapi` 及相关测试。付费在线验证单独记录渠道与实际组合，不以列表发现成功替代。
5. 在本章更新对应的配置与官方资料链接，产品流程链接到对应章节。

#### 代码位置

| 职责 | 位置 |
| --- | --- |
| 模型批准目录与设置默认值 | `src/shared/data/modelCatalog.json`、`src/shared/domain/model-registry/modelRegistry.ts`、`src/shared/domain/models/modalityDefaults.ts` |
| 前端图像与视频能力及图像尺寸 | `src/shared/domain/media/`、`src/shared/domain/models/model-adapters/image/` |
| 文本、图片、视频和语音请求及渠道分发 | `src/backend/internal/gateway/`、`src/backend/internal/generate/` |
| 对外接口契约 | `src/shared/contracts/openapi.yaml` |

<a id="local-models"></a>

## 本地模型目录与安装

模型资源统一放在项目根目录 `models/`。下载的权重不提交 Git，不放到 `src`、`tools`、`node_modules` 或用户全局模型缓存。Python 运行环境仍在应用数据目录，数据库、上传素材和识别结果缓存的规则保持不变。

### 目录分工

```text
贝壳/
  src/                         前端、Go 后端和共享源码
  models/
    builtin/face-detection/     随前端打包的人脸检测模型和许可证（提交 Git）
    huggingface/hub/            深度估计和人物分割模型（按上游仓库名管理）
    huggingface/assets/         Hugging Face 辅助资源缓存
    huggingface/xet/            模型下载缓存（按需创建）
    ocr/rapidocr-1.4.4/         中文检测、方向分类、文字识别三个 ONNX 文件
    torch/                     PyTorch 模型缓存（按需创建）
  tools/                       安装、推理、构建、部署与检查脚本
  docs/                        当前架构、产品规则和运维说明

系统应用数据目录/               或 AZHUO_DATA_DIR 指定的仓库外目录
  depth-runtime/               深度推理的独立 Python 依赖环境
  ocr-runtime/                 OCR 的独立 Python 依赖环境
  azhuo.db                     业务数据库
  storage/                     用户素材
  database-backups/            数据库备份
```

`builtin` 的小型人脸检测模型由 Vite 明确导入并打包；服务器模型不会复制到前端构建产物。Python 环境不能跨操作系统直接复制；模型文件可单独备份/迁移，Hugging Face 缓存需要保留整个仓库目录和内部相对链接。

### 当前本地模型

| 用途 | 模型 | 存放位置 |
| --- | --- | --- |
| 标准/快速深度估计 | Depth Anything V2 Small | `huggingface/hub/models--depth-anything--Depth-Anything-V2-Small-hf` |
| 高质量深度估计 | Depth Anything V2 Large | `huggingface/hub/models--depth-anything--Depth-Anything-V2-Large-hf` |
| 深度视频人物分割 | SegFormer B0 ADE | `huggingface/hub/models--nvidia--segformer-b0-finetuned-ade-512-512` |
| 商品图片文字识别 | RapidOCR 1.4.4 / PP-OCRv4，含方向分类模型 | `ocr/rapidocr-1.4.4` |
| 浏览器人脸检测 | BlazeFace Full Range | `builtin/face-detection` |

远程生图、视频、语言模型通过 API 调用，不在本机下载模型权重。旧缓存中的 Depth Anything Base、其他应用的语音/服装模型不属于当前默认调用链，不自动迁入，也不自动删除。

### 查看、迁入与安装

在项目根目录运行：

```bash
pnpm models:status             # 查看实际模型目录、文件总量与已存在的模型缓存
pnpm models:migrate            # 复制当前功能需要的旧权重，无需联网
pnpm setup:depth-model         # 创建独立环境、安装依赖、迁入已有深度模型缓存
pnpm setup:ocr                 # 创建独立环境、安装 OCR 依赖并归集三个权重文件
pnpm setup:depth-env           # 检查依赖和媒体处理链路
```

迁入操作按 SHA-256 校验文件，完整复制后才发布目标文件；相同文件可重复执行，遇到不同内容不会覆盖，旧缓存原样保留。仅导入上表中三个 Hugging Face 仓库；拒绝指向仓库外文件的缓存链接。不删除其他应用可能共享的模型。RapidOCR 安装包本身附带权重，包内副本保留为安装源，实际推理显式读取 `models/ocr`，不手工删改 site-packages。

深度依赖检查通过代表 Python 可运行，首次推理仍可能下载尚未存在的权重；下载只进入统一模型目录。`models:status` 是文件盘点，不代替实际推理验证。OCR 安装检查会实际加载三个模型。

深度安装固定 PyTorch、Transformers、Pydantic、图像处理和模型缓存相关的核心版本。OCR 同样固定核心版本。安装后执行 `pip check`，依赖冲突时停止。深度环境检查会导入深度估计、分割和参数校验使用的库，输出依赖版本。已有深度环境缺少 Pydantic 2 时，使用 `pnpm setup:depth-model` 更新专用环境。

`pnpm check:python` 检查本地模型脚本的语法和函数类型标注，只需要 Python 3。深度运行时会在加载模型前校验输入和输出路径，独立 OCR 脚本通过 stdin 读取原图、通过 stdout 输出识别 JSON。

当前固定组合面向 Python 3.9–3.12，已在本机 macOS ARM / Python 3.9 验证；其他操作系统及 GPU 环境仍需在目标机器执行推理验收。核心版本固定不等同于所有平台的完整传递依赖锁定。升级时一起更新版本并验证深度、分割和 OCR，不对已有环境无条件执行 `pip install --upgrade`。

深度环境首次检测需加载 Python 依赖，默认最多等待 2 分钟，可用 `BEIKE_DEPTH_ENV_TIMEOUT` 调整。相同运行环境的并发检查共用一次检测，成功后缓存 10 分钟。

### 自定义路径与部署

`BEIKE_MODELS_DIR` 可指定外部模型目录，例如外置盘或 `/var/lib/beike/models`。相对路径统一相对于项目根目录，不受启动终端所在目录影响。未设置时使用项目根 `models`。此变量控制下载/安装模型；`builtin` 始终是随源码分发的前端构建输入。

开发安装命令只从根 `.env` 读取模型相关设置，进程环境变量优先；设置 `AZHUO_DATA_DIR` 时从该目录的 `.env` 读取服务配置。生产安装、启动、迁移必须使用相同的服务用户及 `AZHUO_DATA_DIR` / `BEIKE_MODELS_DIR`；直接运行 Python 或 Go 时通过进程环境传入同样的变量。模型目录需对服务用户可读写，不要公开映射到静态文件服务。

贝壳推理会将 Hugging Face、Transformers、Xet 和 Torch 的模型缓存统一指向 `BEIKE_MODELS_DIR`，不会遵从全局缓存变量把新模型散落到别处。迁入命令仍会读取旧的 `HF_HUB_CACHE` / `HF_HOME` 等配置作为来源；特殊旧路径可执行：

```bash
python3 tools/scripts/common/local_models.py --import-cache --source /旧目录/huggingface/hub --status
```

发布须保留 `models/builtin` 和 `tools/scripts/common/local_models.py`；深度/OCR 权重可在目标机器安装或单独传输。不要跨平台搬运 Python venv。常规 `pnpm clean*` 只处理构建和依赖，不清理模型、配置或用户数据。
