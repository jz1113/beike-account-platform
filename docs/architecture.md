# 合并后的文件架构与维护边界

统一程序的开发入口是 5173。创作页面由 Vite 提供，管理页面通过 /manage/ 转到 Umi，业务请求交给 8080 上的 Go 服务。发布时以一个 Go 进程装配管理业务与创作运行时，两个前端分别构建。文件归属以这个调用方向和数据的实际写入者为准。

| 文件区域 | 负责的内容 | 依赖与兼容约束 |
| --- | --- | --- |
| 根目录、scripts/ | 双端开发入口、进程生命周期、跨模块构建与验收 | 根目录只编排。各前端使用自己的包管理器和锁文件。 |
| admin-web/config、public、src | /manage/ 的路由、静态资源、业务页面、管理 API 客户端 | 业务代码按页面所属业务存放。管理壳层、跨端会话和标签协议由公共组件或适配器维护。管理端构建从 `creator/src/client/public/brands` 和 `creator/src/client/assets/model-logos` 复制两端共用的图标，保留 `/manage/brands/` 和 `/manage/model-logos/` 公开路径。 |
| backend/cmd/server、internal/server | 配置、服务启动、统一请求分流、管理路由和跨域适配 | 启动入口依赖创作模块公开的 embed 包。业务处理与静态分流、企业会话桥接应分文件维护。 |
| backend/internal/store、model 与业务包 | 管理域模型、数据库方言、业务写入与外部平台适配 | 历史 SQLite 和 PostgreSQL 配置都要有明确的数据归属。迁移跟随所属模块。 |
| creator/src/backend、shared、client | 创作引擎、共享契约、创作界面 | 创作功能保留独立开发入口。引擎向管理后端提供稳定接口，浏览器代码通过 HTTP 和共享契约调用。 |
| creator/tools、models | 创作专属工具链、测试、内置模型资源 | 正常构建和测试应从合并后的检出目录定位资源。 |
| deploy/、docs/ | 一体化发布、备份及跨模块运行说明 | 发布包须包含两端资产和 Go 的本地模块依赖。生产路径、启动参数、备份恢复对象应相互匹配。 |

## 现在从哪里修改

- 管理 API 的请求传输和业务客户端在 `admin-web/src/services/manage/`，统一登录与权限确认在 `admin-web/src/services/manageSession.ts`。依赖当前账号的组件等待服务端确认后再读取业务数据。
- 统一服务由 `backend/cmd/server/main.go` 装配，环境与密钥加载在同目录的 `config.go`；服务和维护命令复用 `store.RuntimeConfig` 选择管理数据库。请求分流、管理业务注册和静态页面分发分别在 `gateway_routes.go`、`manage_routes.go`、`manage_static.go`。三个文件均位于 `backend/internal/server/`。
- 创作侧经 `creator/src/backend/embed/` 接入宿主。管理主库支持 SQLite 和 PostgreSQL，创作数据继续使用 `BEIKE_DATA_DIR/yuntu/yuntu.db`。跨域交付的数据库事务集中在 `backend/internal/store/project_delivery.go`。
- 管理工作台位于 `/manage/`。夸克、小说及 AI 接口分别使用 `/manage/quark/*`、`/manage/novel/*` 和 `/manage/ai/*`。管理页面与权限由 `admin-web/config/routes.ts` 定义；两端在 `creator/src/shared/domain/shell/manageNavigation.ts` 共用旧地址映射，保留书签中的查询与锚点。
- 「渠道与定价」位于 `/manage/ai/channels`，默认展示渠道列表。同页的 `view=storage`、`view=billing` 和 `view=keys` 分别打开云端存储、算力账单和算力卡密。旧控制台书签 `/admin/channels`、`/admin/logs`、`/admin/keys` 会打开对应分栏。企业操作审计使用 `/manage/admin/logs`。开放 AI 接口在 `backend/internal/server/open_ai_gateway.go` 认证并核对任务归属，管理控制台在 `ai_gateway_handlers.go` 读取历史记录。管理业务交互回归在 `admin-web/tests/browser/`。
- 开发启停共用 `scripts/launcher_state.py` 的进程记录。生产快照由 `deploy/backup.py` 写入，下载后和恢复前运行 `deploy/verify_snapshot.py`。部署模板与恢复步骤见[部署说明](../deploy/部署说明.md)。
