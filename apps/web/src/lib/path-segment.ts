/** 从 pathname 中解析 `/parent/<segment>` 的 segment，缺失时返回 ""。 */
export function parseSegment(parent: string, pathname: string): string {
  const parts = pathname.split("/").filter(Boolean);
  const index = parts.indexOf(parent);
  const raw = index >= 0 ? parts[index + 1] : undefined;
  if (!raw) return "";
  try {
    return decodeURIComponent(raw);
  } catch {
    // 非法百分号编码（如 /image/%zz）：按原样使用。
    return raw;
  }
}
