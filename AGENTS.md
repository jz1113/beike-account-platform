# AGENTS.md

本仓库为**贝壳AGI 一体化平台**单程序多模块仓库，包含三个核心代码子模块：

1. **`admin-web/`**：管理中心与业务工作台前端（Ant Design Pro v6 / Umi Max，TypeScript 严格模式，使用 `npm` + `package-lock.json`）。
   - 常用命令（在 `admin-web/` 下执行）：`npm run dev`、`npm run build`、`npm run lint`（Biome + tsc）、`npx antd lint ./src`、`npm test`。
   - 修改 Ant Design 组件前先通过 `npx antd info <Component>` 确认 v6 API。
2. **`creator/`**：AI 创作工具前端与嵌入式 Go 创作引擎（Vite + Go，使用 `pnpm` + `pnpm-lock.yaml`）。
   - 常用命令（在 `creator/` 下执行）：`pnpm run check`、`pnpm run build:ui`、`pnpm run test`、`go test ./src/backend/...`。
   - 严格遵守 `creator/AGENTS.md` 中的依赖边界、单文件行数上限（生产源码 ≤ 500 行）及架构布局约束。
3. **`backend/`**：双域融合 Go 主后端服务（Go 1.26+，依赖 `beike.local/cloud => ../creator` 与 CGO SQLite3 / PostgreSQL）。
   - 常用命令（在 `backend/` 下执行）：`go test ./...`、`go vet ./...`、`CGO_ENABLED=1 go build -o bin/novel-server ./cmd/server`（产物统一落于 `backend/bin/novel-server`，根目录 `package.json` 的 `npm run build` 亦通过 `scripts/backend-go.mjs` 输出至此路径，不在仓库根目录另建 `bin/`）。

## 全局协作规范

- 根目录 `package.json` 仅作为统一编排入口（`dev` / `stop` / `build` / `test` / `lint` / `lint:secrets`），不在根目录安装 `node_modules`，防止 `npm` 与 `pnpm` 依赖树互相污染。
- 使用统一简体中文编写代码注释、文档与日志提示；严禁将 `.env` 或明文 API Key 提交入库。
