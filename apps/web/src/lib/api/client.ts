/**
 * 强类型 API 客户端（唯一事实源：@scenery/api-contract 生成的 schema.d.ts）。
 *
 * - 同源相对路径（部署时 Go 服务同源挂载 /api/v1；dev 由 Vite 代理）。
 * - Session Cookie 自动携带（credentials: same-origin 默认）。
 * - CSRF：登录 / 注册响应返回 csrf_token，存内存 + sessionStorage，
 *   变更请求（POST/PATCH/DELETE）携带 X-CSRF-Token；
 *   收到 403 CSRF_FAILED 时清除并跳转 /login 重新认证。
 * - 401：仅工作台 / 管理端受保护路径跳转 /login，公开页面照常抛出。
 * - 错误信封 → ApiError(code, 中文 message)。
 */

import type { components, operations } from "@scenery/api-contract";
import {
  ApiError,
  NetworkError,
  messageForCode,
} from "./errors";

export type schemas = components["schemas"];

/** 操作成功响应的 JSON 信封类型（200 或 201）。 */
export type OkJson<Op> = Op extends {
  responses: { 200: { content: { "application/json": infer J } } };
}
  ? J
  : Op extends {
      responses: { 201: { content: { "application/json": infer J } } };
    }
    ? J
    : never;

type QueryParams = Record<
  string,
  string | number | boolean | null | undefined
>;

const CSRF_STORAGE_KEY = "scenery.csrf";

let csrfToken: string | null = null;

/** 登录 / 注册成功后写入；也供上传 XHR 直接取用。 */
export function setCsrfToken(token: string) {
  csrfToken = token;
  try {
    sessionStorage.setItem(CSRF_STORAGE_KEY, token);
  } catch {
    // 隐私模式下仅保留内存态。
  }
}

export function getCsrfToken(): string | null {
  if (csrfToken) return csrfToken;
  try {
    csrfToken = sessionStorage.getItem(CSRF_STORAGE_KEY);
  } catch {
    csrfToken = null;
  }
  return csrfToken;
}

export function clearCsrfToken() {
  csrfToken = null;
  try {
    sessionStorage.removeItem(CSRF_STORAGE_KEY);
  } catch {
    // ignore
  }
}

/** 只有工作台 / 管理端路径才会在 401 时强制跳转登录。 */
function isProtectedPath(): boolean {
  if (typeof window === "undefined") return false;
  const p = window.location.pathname;
  return (
    p.startsWith("/gallery") ||
    p.startsWith("/image/") ||
    p.startsWith("/albums") ||
    p.startsWith("/trash") ||
    p.startsWith("/tokens") ||
    p.startsWith("/settings") ||
    p.startsWith("/admin")
  );
}

function redirectToLogin() {
  clearCsrfToken();
  if (typeof window === "undefined") return;
  // 认证失效需要整页重置客户端状态，故使用 replace 硬导航。
  window.location.replace("/login");
}

/** 供 XHR 上传等绕过 request() 的调用方复用认证失效处理。 */
export function handleAuthFailure() {
  redirectToLogin();
}

function buildQuery(query?: QueryParams): string {
  if (!query) return "";
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(query)) {
    if (value === null || value === undefined || value === "") continue;
    params.set(key, String(value));
  }
  const s = params.toString();
  return s ? `?${s}` : "";
}

type ErrorEnvelope = {
  error?: { code?: string; message?: string; request_id?: string };
};

async function parseError(res: Response): Promise<ApiError> {
  let code = "INTERNAL";
  let message = "";
  let requestId: string | undefined;
  try {
    const body = (await res.json()) as ErrorEnvelope;
    code = body.error?.code ?? code;
    message = body.error?.message ?? "";
    requestId = body.error?.request_id;
  } catch {
    // 非 JSON 错误体，走状态码兜底。
  }
  const retryAfterHeader = res.headers.get("Retry-After");
  const retryAfter = retryAfterHeader
    ? Number(retryAfterHeader)
    : undefined;
  return new ApiError(
    code,
    message || messageForCode(code, res.status),
    res.status,
    requestId,
    Number.isFinite(retryAfter) ? retryAfter : undefined,
  );
}

/** 统一信封解包：data 缺失视为服务端契约异常。 */
function unwrapData<T>(envelope: { data?: T }): T {
  if (envelope.data === undefined || envelope.data === null) {
    throw new ApiError("INTERNAL", "响应数据缺失", 500);
  }
  return envelope.data;
}

interface RequestOptions {
  method?: "GET" | "POST" | "PATCH" | "DELETE";
  json?: unknown;
  formData?: FormData;
  query?: QueryParams;
}

async function request<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const { method = "GET", json, formData, query } = options;
  const headers: Record<string, string> = {};
  let body: string | FormData | undefined;

  if (json !== undefined) {
    headers["Content-Type"] = "application/json";
    body = JSON.stringify(json);
  } else if (formData !== undefined) {
    body = formData;
  }

  if (method !== "GET") {
    const token = getCsrfToken();
    if (token) headers["X-CSRF-Token"] = token;
  }

  let res: Response;
  try {
    res = await fetch(`${path}${buildQuery(query)}`, {
      method,
      headers,
      body,
      credentials: "same-origin",
    });
  } catch {
    throw new NetworkError("网络异常，请检查连接");
  }

  if (res.status === 204) {
    return undefined as T;
  }

  if (!res.ok) {
    const err = await parseError(res);
    if (res.status === 401 && isProtectedPath()) {
      redirectToLogin();
    }
    if (err.code === "CSRF_FAILED") {
      redirectToLogin();
    }
    throw err;
  }

  return (await res.json()) as T;
}

// ---------------------------------------------------------------------------
// system / auth
// ---------------------------------------------------------------------------

export async function getBootstrap() {
  return unwrapData(
    await request<OkJson<operations["getBootstrap"]>>("/api/v1/system/bootstrap"),
  );
}

export async function setup(body: schemas["SetupRequest"]) {
  return unwrapData(
    await request<OkJson<operations["setup"]>>("/api/v1/system/setup", {
      method: "POST",
      json: body,
    }),
  );
}

/** 登录 / 注册公共处理：落 CSRF。 */
async function authResponse(
  promise: Promise<OkJson<operations["login"]>>,
): Promise<schemas["Session"]> {
  const session = unwrapData(await promise);
  if (session.csrf_token) setCsrfToken(session.csrf_token);
  return session;
}

export function login(body: schemas["LoginRequest"]) {
  return authResponse(
    request<OkJson<operations["login"]>>("/api/v1/auth/login", {
      method: "POST",
      json: body,
    }),
  );
}

export function register(body: schemas["RegisterRequest"]) {
  return authResponse(
    request<OkJson<operations["register"]>>("/api/v1/auth/register", {
      method: "POST",
      json: body,
    }),
  );
}

export function logout() {
  return request<OkJson<operations["logout"]>>("/api/v1/auth/logout", {
    method: "POST",
  });
}

export async function me() {
  const user = unwrapData(
    await request<OkJson<operations["me"]>>("/api/v1/auth/me"),
  );
  // 会话 Cookie 跨标签页共享；新标签页通过 /me 回填 CSRF 令牌。
  if (user.csrf_token) setCsrfToken(user.csrf_token);
  return user;
}

// ---------------------------------------------------------------------------
// tokens
// ---------------------------------------------------------------------------

export async function listTokens() {
  return unwrapData(
    await request<OkJson<operations["listTokens"]>>("/api/v1/tokens"),
  );
}

export async function createToken(body: schemas["TokenCreateRequest"]) {
  return unwrapData(
    await request<OkJson<operations["createToken"]>>("/api/v1/tokens", {
      method: "POST",
      json: body,
    }),
  );
}

export function revokeToken(id: string) {
  return request<void>(`/api/v1/tokens/${encodeURIComponent(id)}`, {
    method: "DELETE",
  });
}

// ---------------------------------------------------------------------------
// images
// ---------------------------------------------------------------------------

export function listImages(
  query: NonNullable<
    operations["listImages"]["parameters"] extends { query?: infer Q }
      ? Q
      : never
  >,
) {
  return request<OkJson<operations["listImages"]>>("/api/v1/images", {
    query,
  });
}

export async function getImage(shortId: string) {
  return unwrapData(
    await request<OkJson<operations["getImage"]>>(
      `/api/v1/images/${encodeURIComponent(shortId)}`,
    ),
  );
}

export async function updateImage(
  shortId: string,
  body: schemas["ImageUpdateRequest"],
) {
  return unwrapData(
    await request<OkJson<operations["updateImage"]>>(
      `/api/v1/images/${encodeURIComponent(shortId)}`,
      { method: "PATCH", json: body },
    ),
  );
}

export function deleteImage(shortId: string, permanent = false) {
  return request<void>(
    `/api/v1/images/${encodeURIComponent(shortId)}`,
    { method: "DELETE", query: { permanent } },
  );
}

export async function batchImages(body: schemas["BatchRequest"]) {
  return unwrapData(
    await request<OkJson<operations["batchImages"]>>("/api/v1/images/batch", {
      method: "POST",
      json: body,
    }),
  );
}

export async function signImageUrl(
  shortId: string,
  body?: { variant?: "orig" | "webp" | "thumb" | "avif" | "preview"; ttl_minutes?: number },
) {
  return unwrapData(
    await request<OkJson<operations["signImageURL"]>>(
      `/api/v1/images/${encodeURIComponent(shortId)}/sign`,
      { method: "POST", json: body ?? {} },
    ),
  );
}

/** 上传走 XHR（需要进度回调），见 features/upload/queue 实现。 */

// ---------------------------------------------------------------------------
// trash
// ---------------------------------------------------------------------------

export function listTrash(query?: { cursor?: string; limit?: number }) {
  return request<OkJson<operations["listTrash"]>>("/api/v1/trash/images", {
    query,
  });
}

export async function restoreImage(shortId: string) {
  return unwrapData(
    await request<OkJson<operations["restoreImage"]>>(
      `/api/v1/trash/images/${encodeURIComponent(shortId)}/restore`,
      { method: "POST" },
    ),
  );
}

// ---------------------------------------------------------------------------
// albums
// ---------------------------------------------------------------------------

export function listAlbums() {
  return request<OkJson<operations["listAlbums"]>>("/api/v1/albums");
}

export async function createAlbum(body: schemas["AlbumCreateRequest"]) {
  return unwrapData(
    await request<OkJson<operations["createAlbum"]>>("/api/v1/albums", {
      method: "POST",
      json: body,
    }),
  );
}

export async function getAlbum(shortId: string) {
  return unwrapData(
    await request<OkJson<operations["getAlbum"]>>(
      `/api/v1/albums/${encodeURIComponent(shortId)}`,
    ),
  );
}

export async function updateAlbum(
  shortId: string,
  body: schemas["AlbumUpdateRequest"],
) {
  return unwrapData(
    await request<OkJson<operations["updateAlbum"]>>(
      `/api/v1/albums/${encodeURIComponent(shortId)}`,
      { method: "PATCH", json: body },
    ),
  );
}

export function deleteAlbum(shortId: string) {
  return request<void>(`/api/v1/albums/${encodeURIComponent(shortId)}`, {
    method: "DELETE",
  });
}

export function listAlbumImages(
  shortId: string,
  query?: { cursor?: string; limit?: number },
) {
  return request<OkJson<operations["listAlbumImages"]>>(
    `/api/v1/albums/${encodeURIComponent(shortId)}/images`,
    { query },
  );
}

// ---------------------------------------------------------------------------
// shares
// ---------------------------------------------------------------------------

export async function getShare(code: string) {
  return unwrapData(
    await request<OkJson<operations["getShare"]>>(
      `/api/v1/shares/${encodeURIComponent(code)}`,
    ),
  );
}

export function unlockShare(code: string, password: string) {
  return request<OkJson<operations["unlockShare"]>>(
    `/api/v1/shares/${encodeURIComponent(code)}/unlock`,
    { method: "POST", json: { password } },
  );
}

export function listShareImages(
  code: string,
  query?: { cursor?: string; limit?: number },
) {
  return request<OkJson<operations["listShareImages"]>>(
    `/api/v1/shares/${encodeURIComponent(code)}/images`,
    { query },
  );
}

// ---------------------------------------------------------------------------
// admin
// ---------------------------------------------------------------------------

export async function listPolicies() {
  return unwrapData(
    await request<OkJson<operations["listPolicies"]>>("/api/v1/admin/storage-policies"),
  );
}

export async function createPolicy(body: schemas["PolicyUpsertRequest"]) {
  return unwrapData(
    await request<OkJson<operations["createPolicy"]>>("/api/v1/admin/storage-policies", {
      method: "POST",
      json: body,
    }),
  );
}

export async function updatePolicy(id: string, body: schemas["PolicyUpsertRequest"]) {
  return unwrapData(
    await request<OkJson<operations["updatePolicy"]>>(
      `/api/v1/admin/storage-policies/${encodeURIComponent(id)}`,
      { method: "PATCH", json: body },
    ),
  );
}

export function deletePolicy(id: string) {
  return request<void>(
    `/api/v1/admin/storage-policies/${encodeURIComponent(id)}`,
    { method: "DELETE" },
  );
}

export async function testPolicy(id: string) {
  return unwrapData(
    await request<OkJson<operations["testPolicy"]>>(
      `/api/v1/admin/storage-policies/${encodeURIComponent(id)}/test`,
      { method: "POST" },
    ),
  );
}

export function listUsers(query?: { q?: string; cursor?: string }) {
  return request<OkJson<operations["listUsers"]>>("/api/v1/admin/users", {
    query,
  });
}

export async function updateUser(id: string, body: schemas["AdminUserUpdateRequest"]) {
  return unwrapData(
    await request<OkJson<operations["updateUser"]>>(
      `/api/v1/admin/users/${encodeURIComponent(id)}`,
      { method: "PATCH", json: body },
    ),
  );
}

export function listGroups() {
  return request<OkJson<operations["listGroups"]>>("/api/v1/admin/groups");
}

export async function createGroup(body: schemas["GroupCreateRequest"]) {
  return unwrapData(
    await request<OkJson<operations["createGroup"]>>("/api/v1/admin/groups", {
      method: "POST",
      json: body,
    }),
  );
}

export async function updateGroup(id: string, body: schemas["GroupUpdateRequest"]) {
  return unwrapData(
    await request<OkJson<operations["updateGroup"]>>(
      `/api/v1/admin/groups/${encodeURIComponent(id)}`,
      { method: "PATCH", json: body },
    ),
  );
}

export function deleteGroup(id: string) {
  return request<void>(`/api/v1/admin/groups/${encodeURIComponent(id)}`, {
    method: "DELETE",
  });
}

export async function getSettings() {
  return unwrapData(
    await request<OkJson<operations["getSettings"]>>("/api/v1/admin/settings"),
  );
}

export async function updateSettings(body: schemas["SettingsUpdateRequest"]) {
  return unwrapData(
    await request<OkJson<operations["updateSettings"]>>("/api/v1/admin/settings", {
      method: "PATCH",
      json: body,
    }),
  );
}

export async function getSsoConfig() {
  return unwrapData(
    await request<OkJson<operations["getSsoConfig"]>>("/api/v1/admin/sso-config"),
  );
}

export async function updateSsoConfig(body: schemas["SSOConfigUpdateRequest"]) {
  return unwrapData(
    await request<OkJson<operations["updateSsoConfig"]>>("/api/v1/admin/sso-config", {
      method: "PATCH",
      json: body,
    }),
  );
}

export function listAuditLogs(
  query?: {
    action?: string;
    actor_id?: string;
    from?: string;
    to?: string;
    cursor?: string;
    limit?: number;
  },
) {
  return request<OkJson<operations["listAuditLogs"]>>("/api/v1/admin/audit-logs", {
    query,
  });
}
