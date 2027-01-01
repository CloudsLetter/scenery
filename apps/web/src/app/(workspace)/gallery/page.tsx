
import { ImageOff, SearchX } from "lucide-react";
import { useInfiniteQuery, useMutation, useQuery } from "@tanstack/react-query";
import { useNavigate, useSearchParams } from "react-router-dom";
import { Suspense, useEffect, useState } from "react";
import { Lightbox } from "@/components/lightbox/lightbox";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm";
import { Dialog, DialogBody, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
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
import { GallerySkeleton } from "@/components/ui/skeleton";
import { toast } from "@/components/ui/toast";
import * as api from "@/lib/api/client";
import { ApiError } from "@/lib/api/errors";
import { pickPreviewUrl } from "@/lib/format";
import { t } from "@/lib/i18n/messages";
import { useSelectionStore } from "@/stores/selection";
import {
  BatchBar,
  announceBatchResult,
  invalidateImageQueries,
} from "@/features/gallery/batch-bar";
import { ImageGrid, type GalleryImage } from "@/features/gallery/image-grid";

const FORMATS = ["jpeg", "png", "webp", "avif", "gif", "heic"] as const;
type SortOption = "newest" | "oldest" | "largest";

function GalleryView() {
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const urlQ = searchParams.get("q") ?? "";

  const [qInput, setQInput] = useState(urlQ);
  const [q, setQ] = useState(urlQ);
  const [format, setFormat] = useState<string>("all");
  const [visibility, setVisibility] = useState<string>("all");
  const [albumId, setAlbumId] = useState<string>("all");
  const [sort, setSort] = useState<SortOption>("newest");

  // URL 中的 q 变化（顶栏搜索跳转）同步到本页搜索框。
  const [lastUrlQ, setLastUrlQ] = useState(urlQ);
  if (urlQ !== lastUrlQ) {
    setLastUrlQ(urlQ);
    setQInput(urlQ);
    setQ(urlQ);
  }

  // 搜索防抖。
  useEffect(() => {
    const id = setTimeout(() => setQ(qInput.trim()), 300);
    return () => clearTimeout(id);
  }, [qInput]);

  const albums = useQuery({
    queryKey: ["albums"],
    queryFn: () => api.listAlbums(),
  });

  // 筛选变化时清空选择（选中集可能与可见列表脱节）。
  const clearSelection = useSelectionStore((s) => s.clear);
  useEffect(() => {
    clearSelection();
  }, [q, format, visibility, albumId, sort, clearSelection]);

  const imagesQuery = useInfiniteQuery({
    queryKey: ["images", { q, format, visibility, albumId, sort }],
    queryFn: ({ pageParam }) =>
      api.listImages({
        q: q || undefined,
        format: format !== "all" ? format : undefined,
        visibility:
          visibility !== "all"
            ? (visibility as "public" | "private")
            : undefined,
        album_id:
          albumId !== "all" ? (albumId === "unset" ? "unset_album" : albumId) : undefined,
        sort,
        limit: 40,
        cursor: pageParam,
      }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.meta?.next_cursor ?? undefined,
  });

  const images: GalleryImage[] = (imagesQuery.data?.pages ?? []).flatMap(
    (p) => p.data ?? [],
  );
  const total = imagesQuery.data?.pages[0]?.meta?.total;

  // 灯箱与对话框。
  const [lightboxIndex, setLightboxIndex] = useState<number | null>(null);
  const [renameTarget, setRenameTarget] = useState<GalleryImage | null>(null);
  const [renameValue, setRenameValue] = useState("");
  const [trashTarget, setTrashTarget] = useState<GalleryImage | null>(null);

  const trashMutation = useMutation({
    mutationFn: (shortId: string) => api.deleteImage(shortId),
    onSuccess: () => {
      invalidateImageQueries();
      toast.success(t("image.trashed"), { duration: 1800 });
    },
  });

  const renameMutation = useMutation({
    mutationFn: ({ shortId, title }: { shortId: string; title: string }) =>
      api.updateImage(shortId, { title }),
    onSuccess: () => {
      invalidateImageQueries();
      toastSuccessRename();
    },
  });

  const toastSuccessRename = () =>
    toast.success(t("image.renameSaved"), { duration: 1800 });

  const selected = useSelectionStore((s) => s.selected);

  const runBatch = async (
    action:
      | "move_to_trash"
      | "delete_permanently"
      | "set_visibility"
      | "assign_album"
      | "remove_from_album",
    extra?: { visibility?: "public" | "private"; albumId?: string | null },
  ) => {
    try {
      const result = await api.batchImages({
        action,
        short_ids: selected,
        visibility: extra?.visibility,
        album_id: extra?.albumId,
      });
      announceBatchResult(result.processed, result.failed);
      clearSelection();
      invalidateImageQueries();
    } catch (err) {
      if (err instanceof ApiError) toast.error(err.message);
      else toast.error(t("error.unknown"));
    }
  };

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

  const hasFilters =
    q !== "" || format !== "all" || visibility !== "all" || albumId !== "all";

  return (
    <div className="flex flex-col gap-4 p-4 md:p-6">
      {/* 页头。 */}
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h1 className="text-xl font-semibold text-fg">{t("gallery.title")}</h1>
        <div className="flex items-center gap-3 font-mono text-xs text-fg-secondary">
          {total != null && <span>{t("common.total", { n: total })}</span>}
          <span className="hidden sm:inline">{t("gallery.hintBar")}</span>
        </div>
      </div>

      {/* 搜索 + 筛选条。 */}
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative w-full sm:w-60">
          <Input
            value={qInput}
            onChange={(e) => setQInput(e.target.value)}
            placeholder={t("common.search")}
            className="pr-7"
          />
          {qInput && (
            <button
              onClick={() => {
                setQInput("");
                setQ("");
              }}
              aria-label={t("gallery.clearFilters")}
              className="absolute right-2 top-1/2 -translate-y-1/2 text-xs text-fg-secondary hover:text-fg"
            >
              ×
            </button>
          )}
        </div>

        <Select value={format} onValueChange={setFormat}>
          <SelectTrigger className="w-auto min-w-32 max-w-full">
            <SelectValue placeholder={t("gallery.filterFormat")} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">
              {t("gallery.filterFormat")} · {t("common.all")}
            </SelectItem>
            {FORMATS.map((f) => (
              <SelectItem key={f} value={f}>
                {f.toUpperCase()}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>

        <Select value={visibility} onValueChange={setVisibility}>
          <SelectTrigger className="w-auto min-w-36 max-w-full">
            <SelectValue placeholder={t("gallery.filterVisibility")} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">
              {t("gallery.filterVisibility")} · {t("common.all")}
            </SelectItem>
            <SelectItem value="public">{t("common.public")}</SelectItem>
            <SelectItem value="private">{t("common.private")}</SelectItem>
          </SelectContent>
        </Select>

        <Select value={albumId} onValueChange={setAlbumId}>
          <SelectTrigger className="w-auto min-w-36 max-w-full">
            <SelectValue placeholder={t("gallery.filterAlbum")} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">
              {t("gallery.filterAlbum")} · {t("common.all")}
            </SelectItem>
            <SelectItem value="unset">{t("gallery.albumUnfiled")}</SelectItem>
            {(albums.data?.data ?? []).map((album) => (
              <SelectItem key={album.short_id} value={album.short_id}>
                {album.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>

        <Select value={sort} onValueChange={(v) => setSort(v as SortOption)}>
          <SelectTrigger className="w-auto min-w-32 max-w-full">
            <SelectValue placeholder={t("gallery.filterSort")} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="newest">{t("gallery.sortNewest")}</SelectItem>
            <SelectItem value="oldest">{t("gallery.sortOldest")}</SelectItem>
            <SelectItem value="largest">{t("gallery.sortLargest")}</SelectItem>
          </SelectContent>
        </Select>
      </div>

      {/* 主体三态。 */}
      {imagesQuery.isPending ? (
        <GallerySkeleton count={12} />
      ) : imagesQuery.isError ? (
        <ErrorState
          error={imagesQuery.error}
          onRetry={() => void imagesQuery.refetch()}
        />
      ) : images.length === 0 ? (
        hasFilters ? (
          <EmptyState
            icon={SearchX}
            title={t("gallery.emptySearchTitle")}
            description={t("gallery.emptySearchDesc")}
            action={
              <Button
                variant="secondary"
                onClick={() => {
                  setQInput("");
                  setQ("");
                  setFormat("all");
                  setVisibility("all");
                  setAlbumId("all");
                }}
              >
                {t("gallery.clearFilters")}
              </Button>
            }
          />
        ) : (
          <EmptyState
            icon={ImageOff}
            title={t("gallery.emptyTitle")}
            description={t("gallery.emptyDesc")}
          />
        )
      ) : (
        <div className="flex flex-col gap-4">
          <ImageGrid
            images={images}
            onOpenLightbox={setLightboxIndex}
            onOpenDetail={(shortId) => navigate(`/image/${shortId}`)}
            onTrash={(image) => setTrashTarget(image)}
            onTrashMany={() => void runBatch("move_to_trash")}
            onRename={(image) => {
              setRenameTarget(image);
              setRenameValue(image.title);
            }}
          />

          {imagesQuery.hasNextPage && (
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
        </div>
      )}

      {/* 底部批量命令坞。 */}
      <BatchBar
        selectedIds={selected}
        albums={albums.data?.data ?? []}
        onAction={runBatch}
      />

      {/* 灯箱。 */}
      {lightboxIndex !== null && (
        <Lightbox
          images={lightboxImages}
          index={lightboxIndex}
          onIndexChange={setLightboxIndex}
          onClose={() => setLightboxIndex(null)}
        />
      )}

      {/* 重命名。 */}
      <Dialog
        open={renameTarget !== null}
        onOpenChange={(open) => {
          if (!open) setRenameTarget(null);
        }}
      >
        <DialogContent className="max-w-sm">
          <DialogHeader>
            <DialogTitle>{t("gallery.renameTitle")}</DialogTitle>
          </DialogHeader>
          <DialogBody>
            <label
              htmlFor="rename-input"
              className="text-sm font-medium text-fg"
            >
              {t("gallery.renameLabel")}
            </label>
            <Input
              id="rename-input"
              className="mt-1.5"
              value={renameValue}
              onChange={(e) => setRenameValue(e.target.value)}
              maxLength={255}
              autoFocus
            />
          </DialogBody>
          <DialogFooter>
            <Button variant="secondary" onClick={() => setRenameTarget(null)}>
              {t("common.cancel")}
            </Button>
            <Button
              variant="primary"
              disabled={renameMutation.isPending}
              onClick={() => {
                if (!renameTarget) return;
                renameMutation.mutate({
                  shortId: renameTarget.short_id,
                  title: renameValue.trim(),
                });
                setRenameTarget(null);
              }}
            >
              {t("common.save")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* 单张移入回收站确认。 */}
      <ConfirmDialog
        open={trashTarget !== null}
        onOpenChange={(open) => {
          if (!open) setTrashTarget(null);
        }}
        title={t("image.dangerTrash")}
        description={trashTarget ? trashTarget.title || trashTarget.original_filename : undefined}
        confirmText={t("gallery.actionTrash")}
        danger
        loading={trashMutation.isPending}
        onConfirm={() => {
          if (!trashTarget) return;
          trashMutation.mutate(trashTarget.short_id);
          setTrashTarget(null);
        }}
      />
    </div>
  );
}

export default function GalleryPage() {
  return (
    <Suspense
      fallback={
        <div className="p-4 md:p-6">
          <GallerySkeleton count={12} />
        </div>
      }
    >
      <GalleryView />
    </Suspense>
  );
}
