"use client";

import {
  ArrowLeft,
  Copy,
  ExternalLink,
  LockKeyhole,
  Share2,
} from "lucide-react";
import { useEffect, useState } from "react";
import { useInfiniteQuery, useMutation, useQuery } from "@tanstack/react-query";
import { useRouter } from "next/navigation";
import { Lightbox } from "@/components/lightbox/lightbox";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm";
import { EmptyState } from "@/components/ui/empty-state";
import { ErrorState } from "@/components/ui/error-state";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { toast, toastError } from "@/components/ui/toast";
import * as api from "@/lib/api/client";
import { pickPreviewUrl, pickThumbUrl } from "@/lib/format";
import { t } from "@/lib/i18n/messages";
import { cn } from "@/lib/utils";
import { queryClient } from "@/lib/query-client";
import { usePathSegment } from "@/lib/use-path-segment";
import { useSelectionStore } from "@/stores/selection";
import { BatchBar, invalidateImageQueries } from "@/features/gallery/batch-bar";
import { ImageGrid, type GalleryImage } from "@/features/gallery/image-grid";

function invalidateAlbums() {
  void queryClient.invalidateQueries({ queryKey: ["albums"] });
  invalidateImageQueries();
}

/**
 * 相册详情：图片网格 + 管理面板（信息 / 封面 / 可见性 /
 * 分享配置（密码 + 有效期）/ 删除相册）。
 */
export function AlbumDetailPage() {
  const shortId = usePathSegment("albums");
  const router = useRouter();

  const albumQuery = useQuery({
    queryKey: ["albums", "detail", shortId],
    queryFn: () => api.getAlbum(shortId),
    enabled: shortId !== "",
    retry: false,
  });

  const imagesQuery = useInfiniteQuery({
    queryKey: ["albums", "detail", shortId, "images"],
    queryFn: ({ pageParam }) =>
      api.listAlbumImages(shortId, { limit: 40, cursor: pageParam }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.meta?.next_cursor ?? undefined,
    enabled: shortId !== "",
    retry: false,
  });

  const album = albumQuery.data;
  const images: GalleryImage[] = (imagesQuery.data?.pages ?? []).flatMap(
    (page) => page.data ?? [],
  );

  // —— 编辑表单状态（数据到达时对齐一次）。 ——
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [visibility, setVisibility] = useState<"public" | "private">("private");
  const [syncedAt, setSyncedAt] = useState<string | null>(null);
  if (album && syncedAt !== album.updated_at) {
    setSyncedAt(album.updated_at);
    setName(album.name);
    setDescription(album.description ?? "");
    setVisibility(album.visibility);
  }

  // —— 分享表单状态。 ——
  const [shareEnabled, setShareEnabled] = useState(false);
  const [sharePassword, setSharePassword] = useState("");
  const [shareExpiry, setShareExpiry] = useState("");
  const [shareSynced, setShareSynced] = useState<string | null>(null);
  if (album && shareSynced !== `${album.updated_at}:${album.share_code ?? ""}`) {
    setShareSynced(`${album.updated_at}:${album.share_code ?? ""}`);
    setShareEnabled(!!album.share_code);
    setSharePassword("");
    setShareExpiry(album.share_expires_at ? album.share_expires_at.slice(0, 16) : "");
  }

  const [confirmDelete, setConfirmDelete] = useState(false);
  const [lightboxIndex, setLightboxIndex] = useState<number | null>(null);
  const clearSelection = useSelectionStore((s) => s.clear);
  const selected = useSelectionStore((s) => s.selected);

  useEffect(() => {
    if (!shortId) return;
    clearSelection();
  }, [shortId, clearSelection]);

  const saveInfo = useMutation({
    mutationFn: () =>
      api.updateAlbum(shortId, {
        name: name.trim(),
        description: description.trim() || null,
        visibility,
      }),
    onSuccess: () => {
      invalidateAlbums();
      toast.success(t("albums.saved"), { duration: 1800 });
    },
    onError: (err) => toastError(err),
  });

  const saveShare = useMutation({
    mutationFn: (share: {
      enabled: boolean;
      password: string | null;
      expires_at: string | null;
    } | null) => api.updateAlbum(shortId, { share }),
    onSuccess: () => {
      invalidateAlbums();
      toast.success(t("albums.shareSaved"), { duration: 1800 });
    },
    onError: (err) => toastError(err),
  });

  const setCover = useMutation({
    mutationFn: (coverShortId: string | null) =>
      api.updateAlbum(shortId, { cover_short_id: coverShortId }),
    onSuccess: () => {
      invalidateAlbums();
      toast.success(t("common.saved"), { duration: 1600 });
    },
    onError: (err) => toastError(err),
  });

  const removeImage = useMutation({
    mutationFn: (imageShortId: string) =>
      api.batchImages({
        action: "remove_from_album",
        short_ids: [imageShortId],
        album_id: shortId,
      }),
    onSuccess: () => {
      invalidateAlbums();
      toast.success(t("common.saved"), { duration: 1600 });
    },
    onError: (err) => toastError(err),
  });

  const deleteAlbum = useMutation({
    mutationFn: () => api.deleteAlbum(shortId),
    onSuccess: () => {
      invalidateAlbums();
      router.replace("/albums");
    },
    onError: (err) => toastError(err),
  });

  const otherAlbums = useQuery({
    queryKey: ["albums"],
    queryFn: () => api.listAlbums(),
  });

  const runBatch = async (
    action: Parameters<typeof api.batchImages>[0]["action"],
    extra?: { visibility?: "public" | "private"; albumId?: string | null },
  ) => {
    try {
      await api.batchImages({
        action,
        short_ids: selected,
        visibility: extra?.visibility,
        album_id: extra?.albumId,
      });
      clearSelection();
      invalidateAlbums();
      toast.success(t("common.saved"), { duration: 1600 });
    } catch (err) {
      toastError(err);
    }
  };

  if (albumQuery.isPending) {
    return (
      <div className="p-4 md:p-6 text-sm text-fg-secondary">{t("state.loading")}</div>
    );
  }

  if (albumQuery.isError || !album) {
    return (
      <div className="p-4 md:p-6">
        <ErrorState error={albumQuery.error} onRetry={() => void albumQuery.refetch()} />
      </div>
    );
  }

  const shareLink =
    album.share_code && typeof window !== "undefined"
      ? `${window.location.origin}/s/${album.share_code}`
      : "";

  return (
    <div className="flex flex-col gap-4 p-4 md:p-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <button
          onClick={() => router.push("/albums")}
          className="flex items-center gap-1.5 rounded-sm px-2 py-1 text-sm text-fg-secondary transition-colors duration-150 hover:bg-surface-subtle hover:text-fg"
        >
          <ArrowLeft size={16} strokeWidth={1.65} />
          {t("albums.detailBack")}
        </button>
        <span className="font-mono text-xs text-fg-secondary">
          {t("albums.imageCount", { n: album.image_count })}
        </span>
      </div>

      <div className="grid min-w-0 gap-6 lg:grid-cols-[32fr_68fr]">
        {/* 管理面板。 */}
        <div className="flex min-w-0 flex-col gap-5">
          {/* 基本信息。 */}
          <div className="flex flex-col gap-2.5 rounded-md border border-border bg-surface p-3.5">
            <p className="text-sm font-medium text-fg">
              {t("albums.manageTitle")}
            </p>
            <div className="flex flex-col gap-1.5">
              <label htmlFor="album-name" className="text-xs text-fg-secondary">
                {t("albums.nameLabel")}
              </label>
              <Input
                id="album-name"
                value={name}
                onChange={(e) => setName(e.target.value)}
                maxLength={128}
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <label htmlFor="album-desc" className="text-xs text-fg-secondary">
                {t("albums.descLabel")}
              </label>
              <Textarea
                id="album-desc"
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                rows={2}
                maxLength={1024}
              />
            </div>
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs text-fg-secondary">
                {t("albums.createVisibility")}
              </span>
              <Select
                value={visibility}
                onValueChange={(v) => setVisibility(v as "public" | "private")}
              >
                <SelectTrigger className="w-28">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="private">{t("common.private")}</SelectItem>
                  <SelectItem value="public">{t("common.public")}</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <Button
              variant="primary"
              size="sm"
              disabled={saveInfo.isPending || !name.trim()}
              onClick={() => saveInfo.mutate()}
            >
              {saveInfo.isPending ? t("common.saving") : t("common.save")}
            </Button>
          </div>

          {/* 封面。 */}
          <div className="flex flex-col gap-2.5 rounded-md border border-border bg-surface p-3.5">
            <p className="text-sm font-medium text-fg">{t("albums.coverLabel")}</p>
            {album.cover?.thumb_url ? (
              // eslint-disable-next-line @next/next/no-img-element
              <img
                src={album.cover.thumb_url}
                alt={album.cover.title ?? album.name}
                className="aspect-[4/3] w-full rounded-sm border border-border object-cover"
              />
            ) : (
              <div className="flex aspect-[4/3] w-full items-center justify-center rounded-sm border border-dashed border-border text-xs text-fg-secondary">
                {t("albums.coverUnset")}
              </div>
            )}
            <p className="text-xs text-fg-secondary">{t("albums.selectCoverHint")}</p>
            {album.cover && (
              <Button
                variant="secondary"
                size="sm"
                disabled={setCover.isPending}
                onClick={() => setCover.mutate(null)}
              >
                {t("albums.coverUnset")}
              </Button>
            )}
          </div>

          {/* 分享配置。 */}
          <div className="flex flex-col gap-2.5 rounded-md border border-border bg-surface p-3.5">
            <div className="flex items-center justify-between gap-2">
              <p className="text-sm font-medium text-fg">
                {t("albums.shareTitle")}
              </p>
              <Switch
                checked={shareEnabled}
                onCheckedChange={(checked) => {
                  setShareEnabled(checked);
                  // 关闭分享立即生效；开启由「保存分享」提交。
                  if (!checked) saveShare.mutate(null);
                }}
              />
            </div>

            {shareEnabled && (
              <div className="flex flex-col gap-2.5">
                <div className="flex flex-col gap-1.5">
                  <label
                    htmlFor="share-password"
                    className="text-xs text-fg-secondary"
                  >
                    {t("albums.sharePassword")}
                  </label>
                  <Input
                    id="share-password"
                    type="password"
                    value={sharePassword}
                    onChange={(e) => setSharePassword(e.target.value)}
                    placeholder={t("albums.sharePasswordHint")}
                    autoComplete="new-password"
                  />
                </div>
                <div className="flex flex-col gap-1.5">
                  <label
                    htmlFor="share-expiry"
                    className="text-xs text-fg-secondary"
                  >
                    {t("albums.shareExpiry")}
                  </label>
                  <Input
                    id="share-expiry"
                    type="datetime-local"
                    value={shareExpiry}
                    onChange={(e) => setShareExpiry(e.target.value)}
                  />
                  <p className="text-xs text-fg-secondary">
                    {t("albums.shareExpiryHint")}
                  </p>
                </div>
                <Button
                  variant="primary"
                  size="sm"
                  disabled={saveShare.isPending}
                  onClick={() =>
                    saveShare.mutate({
                      enabled: true,
                      password: sharePassword.trim() || null,
                      expires_at: shareExpiry
                        ? new Date(shareExpiry).toISOString()
                        : null,
                    })
                  }
                >
                  {saveShare.isPending ? t("common.saving") : t("common.save")}
                </Button>
              </div>
            )}

            {album.share_code && (
              <div className="flex flex-col gap-1.5 border-t border-border pt-2.5">
                <p className="flex items-center gap-1.5 text-xs text-fg-secondary">
                  <Share2 size={12} strokeWidth={1.65} className="text-accent" />
                  {t("albums.shareCode")}
                  <span className="font-mono text-fg">
                    {album.share_code}
                  </span>
                  {album.share_protected && (
                    <LockKeyhole
                      size={12}
                      strokeWidth={1.65}
                      className="text-warning"
                    />
                  )}
                </p>
                {shareLink && (
                  <div className="flex items-center gap-1.5">
                    <span className="min-w-0 flex-1 truncate rounded-sm border border-border bg-surface-subtle px-2 py-1 font-mono text-xs text-fg">
                      {shareLink}
                    </span>
                    <Button
                      variant="secondary"
                      size="icon"
                      aria-label={t("common.copy")}
                      onClick={() => {
                        navigator.clipboard
                          .writeText(shareLink)
                          .then(() =>
                            toast.success(t("common.copied"), { duration: 1600 }),
                          )
                          .catch(() => toast.error(t("common.copyFailed")));
                      }}
                    >
                      <Copy size={16} strokeWidth={1.65} />
                    </Button>
                    <a
                      href={`/s/${album.share_code}`}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex h-7 w-7 items-center justify-center rounded-sm border border-border bg-surface text-fg-secondary transition-colors duration-150 hover:bg-surface-subtle hover:text-fg"
                      aria-label={t("albums.shareOpen")}
                    >
                      <ExternalLink size={16} strokeWidth={1.65} />
                    </a>
                  </div>
                )}
              </div>
            )}
          </div>

          {/* 危险区。 */}
          <div className="flex flex-col gap-2 rounded-md border border-danger/30 bg-danger-subtle p-3.5">
            <p className="text-sm font-medium text-danger">
              {t("albums.dangerTitle")}
            </p>
            <p className="text-xs text-fg-secondary">
              {t("albums.dangerDeleteHint")}
            </p>
            <Button
              variant="dangerSecondary"
              size="sm"
              onClick={() => setConfirmDelete(true)}
            >
              {t("albums.dangerDelete")}
            </Button>
          </div>
        </div>

        {/* 相册图片。 */}
        <div className="flex min-w-0 flex-col gap-3">
          <p className="text-sm font-medium text-fg">
            {t("albums.imagesTitle")}
          </p>
          {imagesQuery.isPending ? (
            <p className="text-sm text-fg-secondary">{t("state.loading")}</p>
          ) : images.length === 0 ? (
            <EmptyState
              icon={Share2}
              title={t("albums.imagesEmpty")}
              description={t("gallery.emptyDesc")}
            />
          ) : (
            <div className="relative">
              <ImageGrid
                images={images}
                onOpenLightbox={setLightboxIndex}
                onOpenDetail={(id) => router.push(`/image/${id}`)}
                onTrash={(image) => removeImage.mutate(image.short_id)}
                trashLabel={t("albums.removeFromAlbum")}
                onRename={(image) => router.push(`/image/${image.short_id}`)}
              />
              {/* 封面选择层：点击设置封面角标。 */}
              <div className="pointer-events-none absolute inset-0" />
            </div>
          )}

          {images.length > 0 && imagesQuery.hasNextPage && (
            <div className="flex justify-center">
              <Button
                variant="secondary"
                onClick={() => void imagesQuery.fetchNextPage()}
                disabled={imagesQuery.isFetchingNextPage}
              >
                {imagesQuery.isFetchingNextPage
                  ? t("common.loading")
                  : t("gallery.loadMore")}
              </Button>
            </div>
          )}

          {/* 封面快捷设置：从相册图片中选。 */}
          {images.length > 0 && (
            <div className="flex flex-col gap-1.5">
              <p className="text-xs text-fg-secondary">
                {t("albums.coverLabel")} · {t("albums.selectCoverHint")}
              </p>
              <div className="flex flex-wrap gap-1.5">
                {images.slice(0, 12).map((img) => (
                  <button
                    key={img.short_id}
                    onClick={() => setCover.mutate(img.short_id)}
                    className={cn(
                      "overflow-hidden rounded-sm border transition-colors duration-150",
                      album.cover?.short_id === img.short_id
                        ? "border-accent"
                        : "border-border hover:border-fg-secondary/40",
                    )}
                    aria-label={img.title || img.original_filename}
                    title={t("albums.coverLabel")}
                  >
                    {/* eslint-disable-next-line @next/next/no-img-element */}
                    <img
                      src={pickThumbUrl(img.variants)}
                      alt=""
                      loading="lazy"
                      className="h-12 w-16 object-cover"
                    />
                  </button>
                ))}
              </div>
            </div>
          )}
        </div>
      </div>

      {/* 批量命令坞（相册内：移出 / 换相册）。 */}
      <BatchBar
        selectedIds={selected}
        albums={(otherAlbums.data?.data ?? []).filter(
          (a) => a.short_id !== shortId,
        )}
        onAction={runBatch}
      />

      {lightboxIndex !== null && (
        <Lightbox
          images={images.map((img) => ({
            shortId: img.short_id,
            title: img.title || img.original_filename,
            filename: img.original_filename,
            format: img.format,
            sizeBytes: img.size_bytes,
            width: img.width,
            height: img.height,
            previewUrl: pickPreviewUrl(img.variants),
            markdownLink: img.links.markdown,
          }))}
          index={lightboxIndex}
          onIndexChange={setLightboxIndex}
          onClose={() => setLightboxIndex(null)}
        />
      )}

      <ConfirmDialog
        open={confirmDelete}
        onOpenChange={setConfirmDelete}
        title={t("albums.deleteConfirmTitle", { name: album.name })}
        description={t("albums.deleteConfirmDesc")}
        confirmText={t("albums.dangerDelete")}
        danger
        loading={deleteAlbum.isPending}
        onConfirm={() => {
          setConfirmDelete(false);
          deleteAlbum.mutate();
        }}
      />
    </div>
  );
}
