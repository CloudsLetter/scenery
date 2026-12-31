"use client";

import {
  ArrowLeft,
  Check,
  Copy,
  ZoomIn,
  ZoomOut,
} from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useRouter } from "next/navigation";
import { Lightbox } from "@/components/lightbox/lightbox";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm";
import { ErrorState } from "@/components/ui/error-state";
import { InspectorSkeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { Tooltip } from "@/components/ui/tooltip";
import { toast, toastError } from "@/components/ui/toast";
import * as api from "@/lib/api/client";
import { formatBytes, pickPreviewUrl } from "@/lib/format";
import { t } from "@/lib/i18n/messages";
import { queryClient } from "@/lib/query-client";
import { usePathSegment } from "@/lib/use-path-segment";
import { cn } from "@/lib/utils";

function invalidate() {
  void queryClient.invalidateQueries({ queryKey: ["images"] });
  void queryClient.invalidateQueries({ queryKey: ["session"] });
}

function CopyRow({
  label,
  value,
}: {
  label: string;
  value: string;
}) {
  const [copied, setCopied] = useState(false);
  const onCopy = async () => {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
      toast.success(t("common.copied"), { duration: 1500 });
      setTimeout(() => setCopied(false), 1500);
    } catch {
      toastError(new Error(t("common.copyFailed")));
    }
  };
  return (
    <div className="flex items-stretch overflow-hidden rounded-sm border border-border bg-surface">
      <span className="flex w-24 shrink-0 items-center border-r border-border px-2.5 text-xs font-medium text-fg-secondary">
        {label}
      </span>
      <button
        onClick={onCopy}
        title={value}
        className="min-w-0 flex-1 truncate bg-transparent px-2.5 py-2 text-left font-mono text-sm text-fg transition-colors duration-150 hover:bg-surface-subtle"
      >
        {value}
      </button>
      <span className="flex shrink-0 items-center border-l border-border px-2.5 text-fg-secondary">
        {copied ? (
          <Check size={16} strokeWidth={1.65} className="text-accent" />
        ) : (
          <Copy size={16} strokeWidth={1.65} />
        )}
      </span>
    </div>
  );
}

function MetaRow({ label, value }: { label: string; value: React.ReactNode }) {
  return (
    <div className="flex items-baseline justify-between gap-3 py-1.5">
      <span className="shrink-0 text-sm text-fg-secondary">{label}</span>
      <span className="min-w-0 break-all text-right font-mono text-sm text-fg">
        {value}
      </span>
    </div>
  );
}

/**
 * 68% / 32% Split Inspector：左缩放画布（checkerboard 底），
 * 右四格式秒拷 + 变体 + 元数据 + 可见性 + 危险区。
 * 390px：上预览画布 + 下方流式内容。
 */
export function ImageDetailPage() {
  // 静态导出下首帧为 ""，enabled 关闭时 React Query 保持 pending，
  // 走下方的骨架屏，与预渲染 HTML 一致。
  const shortId = usePathSegment("image");
  const router = useRouter();

  const imageQuery = useQuery({
    queryKey: ["images", "detail", shortId],
    queryFn: () => api.getImage(shortId),
    enabled: shortId !== "",
    retry: false,
  });

  const image = imageQuery.data;
  const [titleValue, setTitleValue] = useState("");
  const [titleDirty, setTitleDirty] = useState(false);
  const [scale, setScale] = useState(1);
  const canvasRef = useRef<HTMLDivElement>(null);
  const [lightboxOpen, setLightboxOpen] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [busy, setBusy] = useState(false);

  // 标题输入随数据初始化（渲染期调整，数据到达时对齐一次）。
  const [syncedId, setSyncedId] = useState<string | null>(null);
  if (image && syncedId !== image.short_id + image.updated_at) {
    setSyncedId(image.short_id + (image.updated_at ?? ""));
    setTitleValue(image.title);
    setTitleDirty(false);
  }

  // 滚轮缩放。
  useEffect(() => {
    const el = canvasRef.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      setScale((s) => Math.min(5, Math.max(1, s * (e.deltaY > 0 ? 0.9 : 1.1))));
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
  }, [imageQuery.data]);

  if (imageQuery.isPending) {
    return (
      <div className="p-4 md:p-6">
        <InspectorSkeleton />
      </div>
    );
  }

  if (imageQuery.isError || !image) {
    return (
      <div className="p-4 md:p-6">
        <ErrorState
          error={imageQuery.error}
          onRetry={() => void imageQuery.refetch()}
        />
      </div>
    );
  }

  const previewUrl = pickPreviewUrl(image.variants);

  const saveTitle = async () => {
    if (!titleDirty || !image) return;
    const next = titleValue.trim();
    if (next === image.title) {
      setTitleDirty(false);
      return;
    }
    try {
      await api.updateImage(image.short_id, { title: next });
      invalidate();
      toast.success(t("image.renameSaved"), { duration: 1800 });
      setTitleDirty(false);
    } catch (err) {
      toastError(err);
    }
  };

  const toggleVisibility = async (checked: boolean) => {
    if (!image) return;
    try {
      await api.updateImage(image.short_id, {
        visibility: checked ? "public" : "private",
      });
      invalidate();
      toast.success(t("common.saved"), { duration: 1600 });
    } catch (err) {
      toastError(err);
    }
  };

  const trashImage = async (permanent: boolean) => {
    if (!image) return;
    setBusy(true);
    try {
      await api.deleteImage(image.short_id, permanent);
      invalidate();
      if (permanent) {
        toast.success(t("image.deleted"), { duration: 1800 });
        router.replace("/gallery");
      } else {
        toast.success(t("image.trashed"), { duration: 1800 });
        router.replace("/gallery");
      }
    } catch (err) {
      toastError(err);
    } finally {
      setBusy(false);
    }
  };

  const camera = image.camera_summary;

  return (
    <div className="flex flex-col gap-4 p-4 md:p-6">
      {/* 返回导航 + 标题编辑。 */}
      <div className="flex flex-wrap items-center gap-3">
        <button
          onClick={() => router.push("/gallery")}
          className="flex items-center gap-1.5 rounded-sm px-2 py-1 text-sm text-fg-secondary transition-colors duration-150 hover:bg-surface-subtle hover:text-fg"
        >
          <ArrowLeft size={16} strokeWidth={1.65} />
          {t("image.backToGallery")}
        </button>
        <div className="flex-1" />
        <span className="rounded-sm border border-border bg-surface-subtle px-2 py-0.5 font-mono text-xs text-fg-secondary">
          {image.short_id}
        </span>
      </div>

      <div className="grid min-w-0 gap-6 lg:grid-cols-[68fr_32fr]">
        {/* 左：缩放画布。 */}
        <div className="flex min-w-0 flex-col gap-2">
          <div
            ref={canvasRef}
            className="checkerboard relative flex min-h-64 items-center justify-center overflow-hidden rounded-md border border-border"
            style={{ minHeight: "60vh" }}
          >
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <img
              src={previewUrl}
              alt={image.title || image.original_filename}
              draggable={false}
              onClick={() => setLightboxOpen(true)}
              className={cn(
                "max-h-full max-w-full select-none object-contain",
                scale > 1 ? "cursor-zoom-out" : "cursor-zoom-in",
              )}
              style={{
                transform: `scale(${scale})`,
                transition: "transform 160ms ease-out",
              }}
            />
            <div className="absolute bottom-2 right-2 flex items-center gap-1 rounded-sm border border-border bg-surface/90 p-0.5">
              <Tooltip content={t("image.zoomOut")}>
                <button
                  onClick={() => setScale((s) => Math.max(1, s * 0.8))}
                  aria-label={t("image.zoomOut")}
                  className="rounded-[3px] p-1 text-fg-secondary transition-colors duration-150 hover:bg-surface-subtle hover:text-fg"
                >
                  <ZoomOut size={16} strokeWidth={1.65} />
                </button>
              </Tooltip>
              <span className="px-1 font-mono text-xs text-fg-secondary">
                {scale.toFixed(1)}x
              </span>
              <Tooltip content={t("image.zoomIn")}>
                <button
                  onClick={() => setScale((s) => Math.min(5, s * 1.25))}
                  aria-label={t("image.zoomIn")}
                  className="rounded-[3px] p-1 text-fg-secondary transition-colors duration-150 hover:bg-surface-subtle hover:text-fg"
                >
                  <ZoomIn size={16} strokeWidth={1.65} />
                </button>
              </Tooltip>
              {scale !== 1 && (
                <button
                  onClick={() => setScale(1)}
                  className="rounded-[3px] px-1.5 py-1 text-xs text-fg-secondary transition-colors duration-150 hover:bg-surface-subtle hover:text-fg"
                >
                  {t("image.zoomReset")}
                </button>
              )}
            </div>
          </div>
        </div>

        {/* 右：信息流。 */}
        <div className="flex min-w-0 flex-col gap-5">
          {/* 重命名。 */}
          <div className="flex flex-col gap-1.5">
            <label htmlFor="title-input" className="text-sm font-medium text-fg">
              {t("image.renameLabel")}
            </label>
            <div className="flex gap-2">
              <input
                id="title-input"
                value={titleValue}
                onChange={(e) => {
                  setTitleValue(e.target.value);
                  setTitleDirty(true);
                }}
                onBlur={() => void saveTitle()}
                onKeyDown={(e) => {
                  if (e.key === "Enter") {
                    e.currentTarget.blur();
                  }
                }}
                maxLength={255}
                className="h-8 w-full rounded-sm border border-border bg-surface px-2.5 text-base text-fg transition-colors duration-150 hover:border-fg-secondary/40 focus:border-accent focus:outline-2 focus:outline-offset-2 focus:outline-accent/30"
              />
              {titleDirty && (
                <Button variant="primary" onClick={() => void saveTitle()}>
                  {t("common.save")}
                </Button>
              )}
            </div>
          </div>

          {/* 四格式单行秒拷。 */}
          <div className="flex flex-col gap-2">
            <p className="text-sm font-medium text-fg">
              {t("home.demoTitle")}
            </p>
            <CopyRow label={t("image.copyRaw")} value={image.links.raw} />
            <CopyRow label={t("image.copyMarkdown")} value={image.links.markdown} />
            <CopyRow label={t("image.copyHtml")} value={image.links.html} />
            <CopyRow label={t("image.copyBbcode")} value={image.links.bbcode} />
          </div>

          {/* 可见性。 */}
          <div className="flex items-center justify-between gap-3 rounded-md border border-border bg-surface px-3 py-2.5">
            <div>
              <p className="text-sm font-medium text-fg">
                {t("image.visibilityLabel")}
              </p>
              <p className="text-xs text-fg-secondary">
                {t("image.visibilityHint")}
              </p>
            </div>
            <Switch
              checked={image.visibility === "public"}
              onCheckedChange={(checked) => void toggleVisibility(checked)}
            />
          </div>

          {/* 变体列表。 */}
          <div className="flex flex-col gap-1.5">
            <p className="text-sm font-medium text-fg">
              {t("image.variantsTitle")}
            </p>
            <div className="overflow-hidden rounded-md border border-border bg-surface">
              {image.variants.map((v) => (
                <div
                  key={v.kind}
                  className="flex items-center justify-between gap-2 border-b border-border/60 px-3 py-2 last:border-b-0"
                >
                  <span className="font-mono text-sm text-fg">{v.kind}</span>
                  <span className="font-mono text-xs text-fg-secondary">
                    {v.width}×{v.height} · {formatBytes(v.size_bytes)} · {v.mime_type.split("/")[1] ?? v.mime_type}
                  </span>
                </div>
              ))}
            </div>
          </div>

          {/* 元数据。 */}
          <div className="flex flex-col gap-1">
            <p className="mb-1 text-sm font-medium text-fg">
              {t("image.metadataTitle")}
            </p>
            <div className="divide-y divide-border/60">
              <MetaRow
                label={t("image.metaFilename")}
                value={image.slug_filename}
              />
              <MetaRow
                label={t("image.metaDimensions")}
                value={`${image.width} × ${image.height}`}
              />
              <MetaRow
                label={t("image.metaFormat")}
                value={image.format.toUpperCase()}
              />
              <MetaRow
                label={t("image.metaSize")}
                value={formatBytes(image.size_bytes)}
              />
              <MetaRow
                label={t("image.metaCreated")}
                value={new Date(image.created_at).toLocaleString("zh-CN")}
              />
              {image.sha256 && (
                <MetaRow
                  label={t("image.metaSha256")}
                  value={<span className="break-all">{image.sha256}</span>}
                />
              )}
              {camera && (
                <MetaRow
                  label={t("image.metaCamera")}
                  value={
                    <span className="text-xs">
                      {[
                        camera.make,
                        camera.model,
                        camera.aperture && `f/${camera.aperture}`,
                        camera.shutter,
                        camera.focal_length &&
                          (camera.focal_length.trim().endsWith("mm")
                            ? camera.focal_length
                            : `${camera.focal_length}mm`),
                        camera.iso && `ISO ${camera.iso}`,
                      ]
                        .filter(Boolean)
                        .join(" · ") || "—"}
                      <span className="ml-1 text-fg-secondary/70">
                        {t("image.cameraSanitized")}
                      </span>
                    </span>
                  }
                />
              )}
            </div>
          </div>

          {/* 所属相册。 */}
          <div className="flex flex-col gap-1.5">
            <p className="text-sm font-medium text-fg">
              {t("image.albumsTitle")}
            </p>
            <div className="flex flex-wrap gap-1.5">
              {image.albums.length === 0 ? (
                <span className="text-sm text-fg-secondary">
                  {t("gallery.albumUnfiled")}
                </span>
              ) : (
                image.albums.map((album) => (
                  <button
                    key={album.short_id}
                    onClick={() => router.push(`/albums/${album.short_id}`)}
                    className="rounded-sm border border-border bg-surface px-2 py-1 text-sm text-fg transition-colors duration-150 hover:bg-surface-subtle"
                  >
                    {album.name}
                  </button>
                ))
              )}
            </div>
          </div>

          {/* 危险区。 */}
          <div className="flex flex-col gap-2 rounded-md border border-danger/30 bg-danger-subtle p-3">
            <p className="text-sm font-medium text-danger">
              {t("image.dangerTitle")}
            </p>
            <div className="flex flex-wrap gap-2">
              <Button
                variant="secondary"
                size="sm"
                disabled={busy}
                onClick={() => void trashImage(false)}
              >
                {t("image.dangerTrash")}
              </Button>
              <Button
                variant="dangerSecondary"
                size="sm"
                disabled={busy}
                onClick={() => setConfirmDelete(true)}
              >
                {t("image.dangerPermanent")}
              </Button>
            </div>
            <p className="text-xs text-fg-secondary">
              {t("image.dangerPermanentHint")}
            </p>
          </div>
        </div>
      </div>

      {/* 灯箱。 */}
      {lightboxOpen && (
        <Lightbox
          images={[
            {
              shortId: image.short_id,
              title: image.title || image.original_filename,
              filename: image.original_filename,
              format: image.format,
              sizeBytes: image.size_bytes,
              width: image.width,
              height: image.height,
              previewUrl,
              markdownLink: image.links.markdown,
            },
          ]}
          index={0}
          onIndexChange={() => undefined}
          onClose={() => setLightboxOpen(false)}
        />
      )}

      <ConfirmDialog
        open={confirmDelete}
        onOpenChange={setConfirmDelete}
        title={t("image.permanentConfirmTitle")}
        description={t("image.permanentConfirmDesc")}
        confirmText={t("image.dangerPermanent")}
        danger
        loading={busy}
        onConfirm={() => {
          setConfirmDelete(false);
          void trashImage(true);
        }}
      />
    </div>
  );
}
