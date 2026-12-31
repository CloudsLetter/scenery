import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  reactStrictMode: true,
  // 前端是纯静态导出：产物 out/ 由 Go 二进制（internal/webui，go:embed）托管，
  // 运行时容器内没有 Node 进程，也没有任何服务端渲染。
  // 动态详情路由（/image/:id、/albums/:id、/s/:code）无法按任意 id 预渲染，
  // 只以占位参数导出一份 shell，运行时从 location.pathname 解析真实参数
  // （见 src/lib/use-path-segment.ts 与 internal/webui 的回退规则）。
  output: "export",
  // 仅开发态：把 /api 与 /i 透传给本地 Go 服务（make dev-api）。
  // 生产态 Go 同源直接服务这两类路径，因此不携带任何 rewrite——
  // `output: "export"` 会忽略 rewrite 并给出警告，条件注入可避免该警告。
  ...(process.env.NODE_ENV === "development"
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

export default nextConfig;
