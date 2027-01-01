/**
 * 错误信封 → 中文提示映射（docs/API.md §4 错误码表）。
 * 服务端 message 优先级更高（本身即为中文），此表兜底
 * 并覆盖「服务器未返回可读 message」的场景。
 */

/** ApiError：统一携带后端错误信封字段，供 UI 与 toast 使用。 */
export class ApiError extends Error {
  /** 后端错误码，如 QUOTA_EXCEEDED。 */
  readonly code: string;
  /** HTTP 状态码。 */
  readonly status: number;
  /** 请求 ID（用于排查）。 */
  readonly requestId?: string;
  /** 限流 / 锁定场景的等待秒数（Retry-After）。 */
  readonly retryAfterSeconds?: number;

  constructor(
    code: string,
    message: string,
    status: number,
    requestId?: string,
    retryAfterSeconds?: number,
  ) {
    super(message);
    this.name = "ApiError";
    this.code = code;
    this.status = status;
    this.requestId = requestId;
    this.retryAfterSeconds = retryAfterSeconds;
  }
}

/** 网络层异常（请求根本没到服务器）。 */
export class NetworkError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "NetworkError";
  }
}

/** 错误码 → 中文提示。 */
export const ERROR_MESSAGES: Record<string, string> = {
  VALIDATION_FAILED: "请求参数校验失败，请检查输入。",
  INVALID_REQUEST: "请求格式有误，请重试。",
  UNAUTHENTICATED: "未登录或凭证缺失，请先登录。",
  SESSION_EXPIRED: "会话已过期，请重新登录。",
  TOKEN_REVOKED: "API Token 已被吊销。",
  FORBIDDEN: "没有执行该操作的权限。",
  CSRF_FAILED: "安全校验失败，请重新登录。",
  SCOPE_REQUIRED: "API Token 作用域不足。",
  ALBUM_LOCKED: "相册尚未解锁。",
  NOT_FOUND: "资源不存在或已被删除。",
  SETUP_COMPLETED: "站点已完成初始化。",
  ALREADY_EXISTS: "该资源已存在。",
  STILL_REFERENCED: "资源仍被引用，暂时无法删除。",
  LAST_POLICY: "至少需要保留一个存储策略。",
  AVIF_UNAVAILABLE: "当前运行环境不支持 AVIF 编解码。",
  PAYLOAD_TOO_LARGE: "文件超出大小上限。",
  QUOTA_EXCEEDED: "存储配额不足，请清理空间或联系管理员。",
  IMAGE_UNSUPPORTED_MEDIA_TYPE:
    "仅支持 JPEG、PNG、WebP、AVIF、GIF、HEIC 图片，SVG 与主动内容已被拒绝。",
  IMAGE_DECODE_LIMIT: "图片像素或帧数超出安全上限。",
  RATE_LIMITED: "操作过于频繁，请稍后再试。",
  SHARE_LOCKOUT: "密码错误次数过多，分享已临时锁定，请稍后再试。",
  INTERNAL: "服务内部错误，请稍后再试。",
};

/** 无 code 信封时按 HTTP 状态兜底。 */
const STATUS_MESSAGES: Record<number, string> = {
  400: "请求参数校验失败，请检查输入。",
  401: "未登录或凭证已失效，请重新登录。",
  403: "没有执行该操作的权限。",
  404: "资源不存在或已被删除。",
  409: "操作与当前状态冲突。",
  413: "请求体过大。",
  415: "不支持的媒体类型。",
  422: "内容无法处理。",
  429: "操作过于频繁，请稍后再试。",
  500: "服务内部错误，请稍后再试。",
  502: "上游服务异常，请稍后再试。",
  503: "服务暂不可用，请稍后再试。",
};

export function messageForCode(code: string, status: number): string {
  return (
    ERROR_MESSAGES[code] ??
    STATUS_MESSAGES[status] ??
    `请求失败（${status}）`
  );
}

export function isAuthError(err: unknown): err is ApiError {
  return err instanceof ApiError && err.status === 401;
}

export function isCsrfError(err: unknown): err is ApiError {
  return err instanceof ApiError && err.code === "CSRF_FAILED";
}
