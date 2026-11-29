# 贝壳云图

贝壳云图是一套电商视觉创作工作台。创作者在画布里制作商品短片、图文和封面，使用助手、技能和素材库组织输入，再查看生成记录并继续编辑。管理后台负责账号、模型渠道、定价和算力结算。

## 本地启动

准备 Node.js 22、pnpm 10.13.1 和符合根 `go.mod` 的 Go 工具链（最低 1.26.0）。在仓库根目录执行以下命令。macOS 和 Windows 也可双击根目录的 [启动贝壳云图.command](启动贝壳云图.command) 或 [启动贝壳云图.bat](启动贝壳云图.bat)。

```sh
corepack enable
pnpm install --frozen-lockfile
pnpm dev
```

开发界面默认在 `http://127.0.0.1:5173`，终端显示实际访问地址。Vite 将 `/api`、`/storage` 代理给 Go。首次配置可从 [env.example](tools/configs/env.example) 创建根 `.env`，已有文件继续沿用。进程环境优先于开发配置。可用 `GO_BIN` 指定 Go。

调试迁移、生成任务或导入时，可在 macOS/Linux 上运行 `BEIKE_ISOLATED_DEV=1 pnpm dev`。该模式使用独立数据目录及 5174 UI 端口。日常开发和生产会读取实际应用数据。OCR 和深度推理按需安装，模型状态用 `pnpm models:status` 查看。[本地模型说明](docs/README.md#local-models)

## 架构与源码

```mermaid
flowchart LR
  Browser["React 工作台与管理后台"] --> Client["features、共享浏览器 API"]
  Client --> HTTP["Go 接口与工作区鉴权"]
  HTTP --> Service["业务用例"]
  Service --> Store["仓储与 SQLite"]
  Service --> Media["素材存储"]
  Service --> Receipt["生成回执与计费"]
  Receipt --> Gateway["模型网关和上游服务"]
  Contract["OpenAPI、共享数据"] -.校验或生成.-> Client
  Contract -.校验或生成.-> HTTP
```

| 目录 | 职责 |
| --- | --- |
| [src/client](src/client) | HTML 与 React 入口，app 装配页面，features 实现业务，shared 提供跨功能组件与浏览器适配器，store 管理状态 |
| [src/backend](src/backend) | cmd/api 启动 Go；internal/app 注册路由，领域包实现用例，platform 提供数据库、存储和媒体服务 |
| [src/shared](src/shared) | contracts 定义协议，domain 保存浏览器安全的规则，data 保存共享数据与官方种子 |
| [models/builtin](models/builtin) | 随前端打包的模型及许可证；下载的权重按本地模型配置管理 |
| [tools](tools) | configs 保存配置，scripts 负责启动、检查、构建和维护，launchers 保存 Windows 启动实现，deploy 保存部署模板 |

## 业务模块索引

| 用户入口 | 客户端 | 主要 Go 领域 |
| --- | --- | --- |
| 门户、登录与管理后台 | app/App.tsx、features/auth、features/admin | auth、relay、system |
| 首页、生成与生成记录 | features/home、features/generate、features/assets、app/media-library | generate、catalog、assets、relay |
| 无限画布、商品图文、短片与封面 | features/canvas；带货素材与脚本在 features/sales | canvas、generate、sales、workshop |
| 素材库与商品采集 | app/media-library、features/assets、features/sales | library、catalog、assets、sales |
| 助手与技能 | features/assistant、features/skills、shared/agent | assistant、catalog |
| 设置、模型渠道与算力 | features/settings、features/admin | system、gateway、relay |

浏览器功能路径相对于 `src/client`，Go 领域相对于 `src/backend/internal`。工作台页面由 `app/CreatorWorkspaceApp.tsx` 挂载，路径与历史别名见 `app/routes.ts`。代码归属和依赖关系见[目录与分层](docs/README.md#layout)，各功能的使用说明见[项目手册](docs/README.md)。

## 验证与构建

| 命令 | 覆盖范围 |
| --- | --- |
| `pnpm run check` | 根布局、契约与共享数据、类型、ESLint、依赖边界、物理行数、可达性、密钥、Python、Go、Vitest，以及 UI/API 生产构建 |
| `go test ./...` | 从根 Go module 运行全部包测试 |
| `go test -race ./src/backend/...` | 后端竞态测试；macOS/Linux 的全量门禁也会执行 |
| `pnpm test`、`pnpm run lint:all` | 单独运行 Vitest 或前端及工程脚本 ESLint |
| `pnpm build` | 类型检查，生成 tools/build/ui 和 tools/build/beike-api（Windows 为 .exe） |

隔离浏览器回归自行构建本次检出的 UI/API，创建临时数据库、素材与回环服务。首次准备 Chromium 后即可运行。脚本优先使用项目安装的 FFmpeg 和 FFprobe，必要时从 PATH 查找；失败诊断位置见命令输出。

```sh
pnpm exec playwright install chromium
pnpm test:browser
```

## 数据与部署

开发和生产共用 Go 迁移账本。数据库、WAL/SHM、素材及常规备份在系统应用数据目录，或在显式指定的仓库外目录。维护时用 `pnpm db:backup` 生成一致性快照，再用 `pnpm db:restore:verify <快照文件>` 校验。恢复算力渠道还需要单独备份的 `channel-secrets/` 与对应加密密钥。迁移源与历史校验和须成套保留。[数据库维护](docs/README.md#database)

生产部署在目标平台运行 `pnpm build`，配置独立数据目录中的生产环境文件，再用 `pnpm start` 运行已有产物。服务、反向代理和回退步骤见[部署说明](docs/README.md#deployment)。质量门禁和变更规则见[工程约定](AGENTS.md)。
