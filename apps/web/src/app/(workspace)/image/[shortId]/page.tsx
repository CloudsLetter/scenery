import { ImageDetailPage } from "./detail";

/** 懒加载路由入口；真实 shortId 由 React Router 参数 / pathname 解析。 */
export default function Page() {
  return <ImageDetailPage />;
}
