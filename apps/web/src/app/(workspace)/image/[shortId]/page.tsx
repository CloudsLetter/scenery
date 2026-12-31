import { ImageDetailPage } from "./detail";

/**
 * 构建期占位入口：Next 静态导出需要为动态段声明一组参数才能生成外壳
 * （out/image/_shell.html），运行时不执行任何服务端代码，真实 shortId
 * 由客户端从 location.pathname 解析。占位符带下划线前缀，不在 shortId
 * 字符集内。Go 侧对应常量见 apps/server/internal/webui。
 */
export function generateStaticParams() {
  return [{ shortId: "_shell" }];
}

export default function Page() {
  return <ImageDetailPage />;
}
