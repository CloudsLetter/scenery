/**
 * 字节 / 时间 / 时长格式化（中文，docs M7 要求）。
 * 全部为纯函数，可在服务端与客户端使用。
 */

/** 字节数 → 「12.5 MB」等宽友好文本（1024 进制）。 */
export function formatBytes(bytes: number | null | undefined): string {
  if (bytes == null || Number.isNaN(bytes)) return "—";
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let value = bytes / 1024;
  let i = 0;
  while (value >= 1024 && i < units.length - 1) {
    value /= 1024;
    i++;
  }
  const digits = value >= 100 ? 0 : value >= 10 ? 1 : 2;
  return `${value.toFixed(digits)} ${units[i]}`;
}

/** 字节数 → 配额百分比（0–100，不限制时返回 null）。 */
export function quotaPercent(
  used: number,
  quota: number,
): number | null {
  if (quota < 0) return null;
  if (quota === 0) return used > 0 ? 100 : 0;
  return Math.min(100, Math.round((used / quota) * 1000) / 10);
}

function pad(n: number): string {
  return n < 10 ? `0${n}` : `${n}`;
}

/** ISO 时间 → 本地「2026-12-30 14:05」。 */
export function formatDateTime(iso: string | null | undefined): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(
    d.getHours(),
  )}:${pad(d.getMinutes())}`;
}

/** ISO 时间 → 中文相对时间（刚刚 / n 分钟前 / …）。 */
export function formatRelativeTime(iso: string | null | undefined): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  const diff = Date.now() - d.getTime();
  const future = diff < 0;
  const abs = Math.abs(diff);
  const minutes = Math.floor(abs / 60_000);
  const hours = Math.floor(abs / 3_600_000);
  const days = Math.floor(abs / 86_400_000);

  let text: string;
  if (abs < 30_000) text = "刚刚";
  else if (minutes < 60) text = `${minutes} 分钟前`;
  else if (hours < 24) text = `${hours} 小时前`;
  else if (days < 30) text = `${days} 天前`;
  else text = formatDateTime(iso).split(" ")[0];

  if (future && text !== "刚刚") return text.replace("前", "后");
  return text;
}

/** 秒数 → 「2 分 30 秒」（用于锁定等待等提示）。 */
export function formatDuration(seconds: number): string {
  const s = Math.max(0, Math.round(seconds));
  if (s < 60) return `${s} 秒`;
  const m = Math.floor(s / 60);
  return m < 60 ? `${m} 分 ${s % 60} 秒` : `${Math.floor(m / 60)} 时 ${m % 60} 分`;
}

/** 剩余天数（回收站保留期）。 */
export function formatDaysLeft(days: number | null | undefined): string {
  if (days == null) return "—";
  if (days <= 0) return "不足 1 天";
  return `${days} 天`;
}

/** 从 variants 里挑选最适合网格缩略图的 URL。 */
/** 将外链域名归一为同源 /i/... 路径，供工作台 <img> 预览使用（Cookie 同源、不受未解析域名影响）。 */
export function localDeliveryUrl(url: string): string {
  const idx = url.indexOf("/i/");
  return idx >= 0 ? url.slice(idx) : url;
}

export function pickThumbUrl(variants: { kind: string; url: string }[]): string {
  const thumb = variants.find((v) => v.kind === "thumb_400");
  if (thumb) return localDeliveryUrl(thumb.url);
  const webp = variants.find((v) => v.kind === "webp");
  if (webp) return localDeliveryUrl(webp.url);
  return localDeliveryUrl(variants[0]?.url ?? "");
}

/** 挑选预览变体（灯箱 / 详情画布优先 preview_1200，其次 webp / orig）。 */
export function pickPreviewUrl(variants: { kind: string; url: string }[]): string {
  const order = ["preview_1200", "webp", "avif", "orig"];
  for (const kind of order) {
    const v = variants.find((x) => x.kind === kind);
    if (v) return localDeliveryUrl(v.url);
  }
  return localDeliveryUrl(variants[0]?.url ?? "");
}

export function truncateMiddle(text: string, max = 24): string {
  if (text.length <= max) return text;
  const half = Math.floor((max - 1) / 2);
  return `${text.slice(0, half)}…${text.slice(-half)}`;
}
