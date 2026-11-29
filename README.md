# 贝壳AGI 一体化平台

贝壳AGI 是同源融合的内容创作与业务治理单程序平台：面向一线创作者与 C 端用户提供 AI 对话、无限画布、技能库与资产管理，面向业务主管、供应商与管理员提供全链路业务台账、AI 模型渠道总控、Skill 总控、算力计量与结算服务。

## 目录结构

| 目录 | 模块定位 | 技术栈 / 说明 |
| --- | --- | --- |
| [`admin-web/`](./admin-web) | 管理中心与业务工作台前端 | React + Ant Design Pro v6 (Umi Max)，开发端口 `:5174` |
| [`creator/`](./creator) | AI 创作工具前端与嵌入式创作引擎 | React + Vite + Go 嵌入式运行时 + 本地模型权重 (`models/`)，统一门户端口 `:5173` |
| [`backend/`](./backend) | 双域融合统一 Go 后端网关 | Go + SQLite / PostgreSQL (`:8080`)，统一承载鉴权、算力、渠道、业务与嵌入式创作路由 |
| [`scripts/`](./scripts) | 一体化启停与桌面启动器脚本 | `start.py` / `stop.py` / `mac-launcher.sh`，根目录提供 `贝壳平台.command` 双击入口 |
| [`deploy/`](./deploy) | 生产构建、服务配置与备份恢复脚本 | `build-release.sh`、`server-compile.sh`、`backup.py`、`systemd` / `nginx` 模板 |
| [`docs/`](./docs) | 平台级设计与运维文档 | 全局规范与专项说明 |

## 快速启动与验证

```bash
# 首次检出或更新锁文件后，分别安装两个前端的依赖
npm ci --prefix admin-web
npx --yes pnpm@10.13.1 --dir creator install --frozen-lockfile

# 一键启动三端联动开发环境（:8080 后端 + :5173 创作门户 + :5174 管理控制台）
python3 scripts/start.py

# 安全停止全部本地服务
python3 scripts/stop.py

# 构建双前端生产静态产物与统一后端
npm run build

# 浏览器回归（安装 Chromium 后，执行管理和创作两组用例）
npm run test:browser

# 全栈密钥扫描
npm run lint:secrets
```

文件归属、运行入口与跨模块依赖见[合并后的文件架构](docs/architecture.md)。根目录的 `npm run build` 构建两个前端和统一 Go 服务，`npm test` 检查两个前端和两个 Go 模块。
