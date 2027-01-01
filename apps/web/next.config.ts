import type { NextConfig } from "next";
import { PHASE_DEVELOPMENT_SERVER, PHASE_PRODUCTION_BUILD } from "next/constants";

export default function nextConfig(phase: string): NextConfig {
  return {
    reactStrictMode: true,
    // 前端是纯静态导出：产物 out/ 由 Go 二进制（internal/webui，go:embed）托管，
    // 运行时容器内没有 Node 进程，也没有任何服务端渲染。
    // 动态详情路由（/image/:id、/albums/:id、/s/:code）无法按任意 id 预渲染，
    // 只以占位参数导出一份 shell，运行时从 location.pathname 解析真实参数
    // （见 src/lib/use-path-segment.ts 与 internal/webui 的回退规则）。
    // 仅构建阶段启用 export：Next 16 dev 会强制 generateStaticParams 覆盖
    // 任意请求参数，导致动态详情路由在开发态 500。
    ...(phase === PHASE_PRODUCTION_BUILD ? { output: "export" } : {}),
    // 仅开发态：把 /api 与 /i 透传给本地 Go 服务（make dev-api）。
    // 生产态 Go 同源直接服务这两类路径，因此不携带任何 rewrite——
    // `output: "export"` 会忽略 rewrite 并给出警告，条件注入可避免该警告。
    ...(phase === PHASE_DEVELOPMENT_SERVER
      ? {
          rewrites: async () => {
            const apiOrigin = (
              process.env.SCENERY_API_URL ?? "http://127.0.0.1:8080"
            ).replace(/\/+$/, "");
            return [
              { source: "/api/:path*", destination: `${apiOrigin}/api/:path*` },
              { source: "/i/:path*", destination: `${apiOrigin}/i/:path*` },
            ];
          },
        }
      : {}),
  };
}
