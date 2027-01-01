import { useLocation } from "react-router-dom";
import { parseSegment } from "./path-segment";

/**
 * 读取 `/parent/<segment>` 中的 `<segment>`（如 /image/abc → "abc"）。
 *
 * 以 useLocation().pathname 为快照来源：客户端路由导航（含 /image/a →
 * /image/b 这类同模板动态路由切换）会更新 pathname 并触发重渲染。
 * 调用方以 `enabled: segment !== ""` gate 住数据请求。
 */
export function usePathSegment(parent: string): string {
  const { pathname } = useLocation();
  return parseSegment(parent, pathname);
}
