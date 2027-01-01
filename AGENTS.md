# AGENTS.md — Scenery AI 协作规范

本文件约束所有在 `/workspace/scenery` 内工作的 AI 代理与人协作者。

## 语言约定

- **代码、变量名、目录名、Commit 信息：英文**。
- **技术文档、需求分析、测试报告：中文**（`docs/*.md`）。
- 界面文案默认中文，集中存放（为 P1 i18n 预留），禁止散落硬编码。

## 目录契约

```text
packages/api-contract/   OpenAPI 3.1 契约（唯一事实源）+ 生成的 TS 类型
apps/server/             Go 后端（cmd/scenery、ent/、internal/、test/）
apps/web/                Vite SPA 前端（src/router.tsx 路由表、src/app 路由组件、components、features、lib、stores）
scripts/bootstrap/       用户态工具链（toolchain.sh / env.sh）
scripts/                 gen/coverage/smoke/verify-deploy 等自动化脚本
deploy/                  docker / compose / k8s / helm 交付物
docs/                    PRD、ARCHITECTURE、DESIGN、API、ROADMAP、DEPLOYMENT、TEST_REPORT
```

路由组语义：`(auth)` 登录/初始化、`(public)` 首页与公开分享、`(workspace)` 图库工作台、`(admin)` 系统管理。

## 环境与命令

```bash
bash scripts/bootstrap/toolchain.sh   # 一次性安装用户态工具链
source scripts/bootstrap/env.sh       # 每个新 shell 必须先 source（PATH/CGO/pkg-config）
make install && make verify           # 安装依赖并跑全部质量门禁
```

- 无 root、无 apt install 权限；Go/pnpm/gcc/libvips 全部在 `$HOME/.local`。
- 容器 2 vCPU：编码并发由后端信号量控制；`go test` 用 `-p 2`。

## 硬性纪律

1. **零 Mock 冒充**：产品代码不得用假数据冒充后端功能。测试仅允许两类装置：`apps/server/test/fixtures/`（真实图像字节）与 `apps/server/test/s3fake/`（进程内最小 S3 服务）。前端功能页面一律真实 API；`public/demo/` 真实摄影图仅用于首页/演示场景。
2. **禁删测试**：测试失败只能修复实现，或经明确评估后记入 `docs/TEST_REPORT.md` 已知问题。
3. **敏感信息**：密钥/密码/Token 明文禁止入库、入日志、入 git；存储策略 Secret 用 `SECRET_KEY` AES-256-GCM 加密落库。
4. **安全红线**：上传魔数白名单（拒绝 SVG/主动内容）、EXIF 强制剥离、私有图鉴权、`nosniff` + `CSP: default-src 'none'`、路径穿越防御（存储 key 只由 SHA-256 派生）。
5. **提交规范**：英文 Conventional Commits（`feat(server): ...`），一个逻辑单元一个提交；**禁止 push 远程、禁止合并 PR、禁止部署生产**。
6. **视觉红线**：零蓝紫渐变、零 Emoji 图标、零 shadcn 默认皮肤、零虚假按钮；遵循 `docs/DESIGN.md` Token 体系（方案 A：Precision Studio）。
7. **OpenAPI 先行**：改接口先改 `packages/api-contract/openapi.yaml`，再 `make gen` 同步 `schema.d.ts`，前后端同时适配。

## 提交前自查

```bash
source scripts/bootstrap/env.sh
make verify && make smoke
```
