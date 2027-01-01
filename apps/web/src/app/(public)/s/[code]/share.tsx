"use client";

import { Loader2, LockKeyhole } from "lucide-react";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { ErrorState } from "@/components/ui/error-state";
import { Input } from "@/components/ui/input";
import { Lightbox } from "@/components/lightbox/lightbox";
import * as api from "@/lib/api/client";
import { ApiError } from "@/lib/api/errors";
import { formatBytes, formatDuration, pickPreviewUrl, pickThumbUrl } from "@/lib/format";
import { t } from "@/lib/i18n/messages";
import { usePathSegment } from "@/lib/use-path-segment";

type ShareImage = NonNullable<
  ReturnType<typeof api.listShareImages> extends Promise<infer R>
    ? R extends { data?: infer D }
      ? D
      : never
    : never
>[number];

/**
 * 公开分享相册页：密码解锁门 + 画廊网格 + 灯箱。
 * 无密码公开相册直接浏览。
 */
export function SharePage() {
  const code = usePathSegment("s");

  const [stage, setStage] = useState<"loading" | "locked" | "browsing" | "error">(
    "loading",
  );
  const [shareInfo, setShareInfo] = useState<
    Awaited<ReturnType<typeof api.getShare>> | null
  >(null);
  const [loadError, setLoadError] = useState<unknown>(null);

  // 解锁表单状态。
  const [password, setPassword] = useState("");
  const [unlocking, setUnlocking] = useState(false);
  const [unlockError, setUnlockError] = useState<string | null>(null);
  const [lockoutSeconds, setLockoutSeconds] = useState(0);

  // 图片列表（游标分页，逐页加载全部）。
  const [images, setImages] = useState<ShareImage[]>([]);
  const [imagesLoading, setImagesLoading] = useState(false);
  const [imagesLoadingMore, setImagesLoadingMore] = useState(false);
  const [imagesError, setImagesError] = useState<unknown>(null);
  const [nextCursor, setNextCursor] = useState<string | null>(null);
  const [hasMore, setHasMore] = useState(false);
  const [lightboxIndex, setLightboxIndex] = useState<number | null>(null);

  // 锁定倒计时每秒递减，归零后可重试。
  useEffect(() => {
    if (lockoutSeconds <= 0) return;
    const id = setTimeout(() => {
      setLockoutSeconds((s) => Math.max(0, s - 1));
    }, 1000);
    return () => clearTimeout(id);
  }, [lockoutSeconds]);

  // 初始：拉取分享元数据，决定展示形态（异步回调内 setState）。
  useEffect(() => {
    // 静态导出下首帧 code 为空，等挂载后从路径解析出真实 code 再请求。
    if (!code) return;
    let cancelled = false;
    (async () => {
      try {
        const info = await api.getShare(code);
        if (cancelled) return;
        setShareInfo(info);
        if (info.locked) {
          setStage("locked");
        } else {
          setImagesLoading(true);
          const result = await api.listShareImages(code, { limit: 40 });
          if (cancelled) return;
          setImages(result.data ?? []);
          setNextCursor(result.meta?.next_cursor ?? null);
          setHasMore(Boolean(result.meta?.has_more));
          setStage("browsing");
        }
      } catch (err) {
        if (!cancelled) {
          setLoadError(err);
          setStage("error");
        }
      } finally {
        if (!cancelled) setImagesLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [code]);

  async function loadImages() {
    setImagesLoading(true);
    setImagesError(null);
    try {
      const result = await api.listShareImages(code, { limit: 40 });
      setImages(result.data ?? []);
      setNextCursor(result.meta?.next_cursor ?? null);
      setHasMore(Boolean(result.meta?.has_more));
      setStage("browsing");
    } catch (err) {
      setImagesError(err);
      setStage("error");
    } finally {
      setImagesLoading(false);
    }
  }

  async function loadMoreImages() {
    if (!hasMore || imagesLoadingMore) return;
    setImagesLoadingMore(true);
    setImagesError(null);
    try {
      const result = await api.listShareImages(code, {
        limit: 40,
        cursor: nextCursor ?? undefined,
      });
      setImages((prev) => {
        const seen = new Set(prev.map((img) => img.short_id));
        const appended = (result.data ?? []).filter((img) => !seen.has(img.short_id));
        return [...prev, ...appended];
      });
      setNextCursor(result.meta?.next_cursor ?? null);
      setHasMore(Boolean(result.meta?.has_more));
    } catch (err) {
      setImagesError(err);
    } finally {
      setImagesLoadingMore(false);
    }
  }

  const onUnlock = async (e: React.FormEvent) => {
    e.preventDefault();
    if (lockoutSeconds > 0) return;
    setUnlocking(true);
    setUnlockError(null);
    try {
      await api.unlockShare(code, password);
      // 解锁后重新拉取分享元数据以获取描述/过期时间。
      const info = await api.getShare(code);
      setShareInfo(info);
      await loadImages();
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.code === "SHARE_LOCKOUT") {
          const seconds = err.retryAfterSeconds ?? 900;
          setLockoutSeconds(seconds);
          setUnlockError(t("share.lockout"));
        } else {
          setUnlockError(
            err.status === 403 ? t("share.wrongPassword") : err.message,
          );
        }
      } else {
        setUnlockError(t("error.network"));
      }
    } finally {
      setUnlocking(false);
    }
  };

  if (stage === "loading") {
    return (
      <Centered>
        <div className="flex items-center gap-2 text-sm text-fg-secondary">
          <Loader2 size={16} strokeWidth={1.65} className="animate-spin" />
          {t("state.loading")}
        </div>
      </Centered>
    );
  }

  if (stage === "error") {
    return (
      <Centered>
        <div className="max-w-sm">
          <ErrorError
            error={imagesError ?? loadError}
            isExpired={isExpiredError(loadError)}
            onRetry={() => location.reload()}
          />
        </div>
      </Centered>
    );
  }

  // 密码解锁门。
  if (stage === "locked") {
    return (
      <Centered>
        <div className="w-full max-w-sm">
          <div className="mb-6 flex flex-col items-center gap-2 text-center">
            <div className="flex h-10 w-10 items-center justify-center rounded-md border border-border bg-surface-subtle">
              <LockKeyhole
                size={20}
                strokeWidth={1.65}
                className="text-fg-secondary"
              />
            </div>
            <h1 className="text-2xl font-semibold text-fg">
              {t("share.lockedTitle")}
            </h1>
            <p className="text-sm text-fg-secondary">
              {t("share.lockedSubtitle")}
            </p>
            {shareInfo?.name && (
              <p className="font-mono text-xs text-fg-secondary">
                {shareInfo.name}
              </p>
            )}
          </div>

          <form onSubmit={onUnlock} className="flex flex-col gap-3" noValidate>
            <div className="flex flex-col gap-1.5">
              <label
                htmlFor="share-password"
                className="text-sm font-medium text-fg"
              >
                {t("share.password")}
              </label>
              <Input
                id="share-password"
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                autoFocus
                required
              />
            </div>
            {unlockError && (
              <p className="text-sm text-danger">
                {unlockError}
                {lockoutSeconds > 0 && (
                  <span className="ml-1 font-mono text-xs">
                    ({formatDuration(lockoutSeconds)})
                  </span>
                )}
              </p>
            )}
            <Button
              type="submit"
              variant="primary"
              size="lg"
              disabled={unlocking || lockoutSeconds > 0}
            >
              {unlocking && (
                <Loader2 size={16} strokeWidth={1.65} className="animate-spin" />
              )}
              {unlocking ? t("share.unlocking") : t("share.unlock")}
            </Button>
          </form>
        </div>
      </Centered>
    );
  }

  // 浏览态。
  const lightboxImages = images.map((img) => ({
    shortId: img.short_id,
    title: img.title || img.original_filename,
    filename: img.original_filename,
    format: img.format,
    sizeBytes: img.size_bytes,
    width: img.width,
    height: img.height,
    previewUrl: pickPreviewUrl(img.variants),
    markdownLink: img.links.markdown,
  }));

  return (
    <div className="min-h-screen bg-bg">
      <div className="mx-auto flex max-w-6xl flex-col gap-6 px-4 py-10 sm:px-6">
        <header className="flex flex-col gap-1.5">
          <h1 className="text-2xl font-semibold text-fg">
            {shareInfo?.name ?? t("common.appName")}
          </h1>
          <p className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-fg-secondary">
            <span>
              {t("share.imagesCount", {
                n: shareInfo?.image_count ?? images.length,
              })}
            </span>
            {shareInfo?.owner_username && (
              <span>
                {t("share.ownerBy", { name: shareInfo.owner_username })}
              </span>
            )}
          </p>
          {shareInfo?.description && (
            <p className="max-w-xl text-sm text-fg-secondary">
              {shareInfo.description}
            </p>
          )}
        </header>

        {imagesLoading && (
          <div className="flex items-center gap-2 text-sm text-fg-secondary">
            <Loader2 size={16} strokeWidth={1.65} className="animate-spin" />
            {t("state.loading")}
          </div>
        )}

        {images.length === 0 && !imagesLoading ? (
          <p className="py-16 text-center text-sm text-fg-secondary">
            {t("albums.imagesEmpty")}
          </p>
        ) : (
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-4">
            {images.map((img, i) => (
              <button
                key={img.short_id}
                onClick={() => setLightboxIndex(i)}
                className="group flex flex-col gap-1.5 rounded-md border border-border bg-surface p-1.5 text-left transition-colors duration-150 hover:border-fg-secondary/40"
              >
                <div className="aspect-[4/3] w-full overflow-hidden rounded-sm bg-surface-subtle">
                  {/* eslint-disable-next-line @next/next/no-img-element */}
                  <img
                    src={pickThumbUrl(img.variants)}
                    alt={img.title || img.original_filename}
                    loading="lazy"
                    className="h-full w-full object-cover transition-transform duration-200 group-hover:scale-[1.02]"
                  />
                </div>
                <p className="truncate px-1 text-sm text-fg">
                  {img.title || img.original_filename}
                </p>
                <p className="px-1 font-mono text-xs text-fg-secondary">
                  {img.format.toUpperCase()} · {formatBytes(img.size_bytes)}
                </p>
              </button>
            ))}
          </div>
        )}

        {hasMore && (
          <div className="flex justify-center">
            <Button
              variant="secondary"
              onClick={() => void loadMoreImages()}
              disabled={imagesLoadingMore}
            >
              {imagesLoadingMore ? t("common.loading") : t("gallery.loadMore")}
            </Button>
          </div>
        )}
      </div>

      {lightboxIndex !== null && (
        <Lightbox
          images={lightboxImages}
          index={lightboxIndex}
          onIndexChange={setLightboxIndex}
          onClose={() => setLightboxIndex(null)}
        />
      )}
    </div>
  );
}

function Centered({ children }: { children: React.ReactNode }) {
  return (
    <main className="flex min-h-screen items-center justify-center bg-bg px-4">
      {children}
    </main>
  );
}

function isExpiredError(err: unknown): boolean {
  return err instanceof ApiError && err.status === 404;
}

function ErrorError({
  error,
  isExpired,
  onRetry,
}: {
  error: unknown;
  isExpired: boolean;
  onRetry: () => void;
}) {
  if (isExpired) {
    return (
      <div className="flex flex-col items-center gap-2 py-16 text-center">
        <p className="text-base font-medium text-fg">{t("share.notFound")}</p>
        <p className="text-sm text-fg-secondary">{t("share.expired")}</p>
      </div>
    );
  }
  return <ErrorState error={error} onRetry={onRetry} />;
}
