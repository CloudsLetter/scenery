# Scenery

> 现代化、高颜值、轻量级的开源自托管图床系统。

Scenery 面向个人开发者、独立创作者、摄影爱好者与技术团队，在**单容器、SQLite + 本地存储、零外部依赖**的前提下，交付商业 SaaS 级视觉品质的图片托管体验。

## 核心特性

- **安全上传管道**：魔数校验、解压炸弹防御、EXIF/GPS 隐私剥离（libvips）、SHA-256 物理去重与引用计数。
- **SaaS 级视觉**：Precision Studio 设计语言（Linear / Vercel / Raycast 基因），浅色 / 深色 / 跟随系统三态主题，沉浸式灯箱与 `⌘K` 命令面板。
- **高效分发**：Raw / Markdown / HTML / BBCode 四格式秒拷、WebP 转换与缩略图、自定义访问域名。
- **多用户治理**：管理员初始化向导、注册开关、角色与存储配额、用户组细粒度权限、OIDC 单点登录（SSO）、API Token 细粒度作用域、操作审计日志。
- **多存储驱动**：本地文件系统开箱即用，S3 兼容驱动覆盖 AWS S3 / MinIO / Cloudflare R2。
- **轻量部署**：单二进制 + 单卷，Docker / Compose / Kubernetes / Helm 全套交付物。

## 技术栈

| 层 | 技术 |
|---|---|
| 后端 | Go 1.27 · Chi v5 · Ent v0.14 · SQLite (WAL，预留 PostgreSQL) · libvips · aws-sdk-go-v2 |
| 前端 | Vite · React Router v7 (BrowserRouter) · TypeScript · Tailwind CSS v4 · Radix 原语 · Motion · Lucide Icons · TanStack Query · Zustand |
| 契约 | OpenAPI 3.1（`packages/api-contract/openapi.yaml` 为唯一事实源，自动生成 TS 类型） |
| 部署 | Docker · Docker Compose · Kubernetes · Helm Chart |

## 快速开始（开发环境）

```bash
# 1. 用户态工具链（无需 root：Go + pnpm + gcc + libvips）
bash scripts/bootstrap/toolchain.sh
source scripts/bootstrap/env.sh

# 2. 安装依赖（Monorepo pnpm workspace）
make install

# 3. 启动后端（SQLite + 本地存储，默认 http://localhost:8080）
make dev-api

# 4. 启动前端（Vite，默认 http://localhost:3000，代理 /api 与 /i 到 :8080）
make dev-web
```

首次访问 `http://localhost:3000` 会进入 `/setup` 初始化向导创建管理员账号。

## 常用命令

| 命令 | 说明 |
|---|---|
| `make bootstrap` | 安装用户态工具链（Go / pnpm / gcc / libvips sysroot） |
| `make install` | 安装前后端依赖 |
| `make gen` | Ent 代码生成 + OpenAPI TS 类型生成 |
| `make lint` | 后端 `go vet` + 前端 ESLint |
| `make test` | 后端全量测试（含接口测试） |
| `make verify` | 全部质量门禁（lint / test / typecheck / build / 契约 lint） |
| `make smoke` | curl 全链路冒烟（setup→login→upload→…→delivery） |
| `make build` | 构建后端二进制与前端产物 |
| `make dev-api` / `make dev-web` | 启动开发服务 |

> 当前开发容器无 root / 无 apt 安装权限：`scripts/bootstrap/toolchain.sh` 通过官方 Go tarball、corepack 与 Debian `.deb` 用户态解包建立完整 cgo + libvips 工具链，详见 `docs/ARCHITECTURE.md`。

## 文档

- [docs/PRD.md](docs/PRD.md) — 产品需求（用户画像、P0/P1/P2、验收标准）
- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) — 技术架构（数据模型、存储抽象、安全管道、权限模型）
- [docs/DESIGN.md](docs/DESIGN.md) — 视觉设计规范（Precision Studio Token 体系）
- [docs/API.md](docs/API.md) — 接口设计（认证、错误信封、错误码、示例）
- [docs/ROADMAP.md](docs/ROADMAP.md) — 演进路线图
- [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md) — 部署指南（Docker / Compose / K8s / Helm）

## 许可证

- 本项目代码以 **AGPL-3.0** 发布（见 [LICENSE](LICENSE)）。
- 运行时动态链接 **libvips**（LGPL-2.1+），以独立进程动态链接方式合规使用。
- 演示摄影素材来自 Unsplash / Pexels 许可，来源署名见 `apps/web/public/demo/SOURCES.md`。
