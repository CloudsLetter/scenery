"use client";

import { RotateCcw, Trash2 } from "lucide-react";
import { useInfiniteQuery, useMutation } from "@tanstack/react-query";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm";
import { EmptyState } from "@/components/ui/empty-state";
import { ErrorState } from "@/components/ui/error-state";
import { GallerySkeleton } from "@/components/ui/skeleton";
import { toastError, toastSuccess } from "@/components/ui/toast";
import * as api from "@/lib/api/client";
import { formatBytes, pickThumbUrl } from "@/lib/format";
import { t } from "@/lib/i18n/messages";
import { queryClient } from "@/lib/query-client";
import { cn } from "@/lib/utils";

function invalidate() {
  void queryClient.invalidateQueries({ queryKey: ["trash"] });
  void queryClient.invalidateQueries({ queryKey: ["images"] });
  void queryClient.invalidateQueries({ queryKey: ["session"] });
}

type TrashImage = NonNullable<
  ReturnType<typeof api.listTrash> extends Promise<infer R>
    ? R extends { data?: infer D }
      ? D
      : never
    : never
>[number];

export default function TrashPage() {
  const router = useRouter();
  const trashQuery = useInfiniteQuery({
    queryKey: ["trash"],
    queryFn: ({ pageParam }) =>
      api.listTrash({ limit: 40, cursor: pageParam }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.meta?.next_cursor ?? undefined,
  });

  const [deleteTarget, setDeleteTarget] = useState<TrashImage | null>(null);
  const [busy, setBusy] = useState(false);

  const images: TrashImage[] = (trashQuery.data?.pages ?? []).flatMap(
    (page) => page.data ?? [],
  );
  const total = trashQuery.data?.pages[0]?.meta?.total;

  const restore = useMutation({
    mutationFn: (shortId: string) => api.restoreImage(shortId),
    onSuccess: () => {
      invalidate();
      toastSuccess(t("trash.restoreDone"));
    },
    onError: (err) => toastError(err),
  });

  const deletePermanently = async (shortId: string) => {
    setBusy(true);
    try {
      await api.deleteImage(shortId, true);
      invalidate();
      toastSuccess(t("trash.deleted"));
    } catch (err) {
      toastError(err);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex flex-col gap-4 p-4 md:p-6">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <div>
          <h1 className="text-xl font-semibold text-fg">{t("trash.title")}</h1>
          <p className="text-sm text-fg-secondary">{t("trash.subtitle")}</p>
        </div>
        {total != null && (
          <span className="font-mono text-xs text-fg-secondary">
            {t("common.total", { n: total })}
          </span>
        )}
      </div>

      {trashQuery.isPending ? (
        <GallerySkeleton count={8} />
      ) : trashQuery.isError ? (
        <ErrorState
          error={trashQuery.error}
          onRetry={() => void trashQuery.refetch()}
        />
      ) : images.length === 0 ? (
        <EmptyState
          icon={Trash2}
          title={t("trash.emptyTitle")}
          description={t("trash.emptyDesc")}
        />
      ) : (
        <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-4">
          {images.map((image) => (
            <div
              key={image.short_id}
              className="flex flex-col gap-1.5 rounded-md border border-border bg-surface p-1.5"
            >
              <button
                onClick={() => router.push(`/image/${image.short_id}`)}
                className="relative aspect-[4/3] w-full overflow-hidden rounded-sm bg-surface-subtle"
                aria-label={image.title || image.original_filename}
              >
                {/* eslint-disable-next-line @next/next/no-img-element */}
                <img
                  src={pickThumbUrl(image.variants)}
                  alt={image.title || image.original_filename}
                  loading="lazy"
                  className="h-full w-full object-cover opacity-80"
                />
                <span
                  className={cn(
                    "absolute left-1.5 top-1.5 rounded-[3px] px-1.5 py-0.5 text-xs font-medium",
                    (image.days_left ?? 0) <= 1
                      ? "bg-danger text-white"
                      : "bg-black/55 text-white/90",
                  )}
                >
                  {t("trash.daysLeft", { n: image.days_left ?? 0 })}
                </span>
              </button>

              <p className="truncate px-1 text-sm text-fg">
                {image.title || image.original_filename}
              </p>
              <p className="px-1 font-mono text-xs text-fg-secondary">
                {image.format.toUpperCase()} · {formatBytes(image.size_bytes)}
              </p>

              <div className="flex gap-1.5 px-1 pb-1">
                <Button
                  variant="secondary"
                  size="sm"
                  className="flex-1"
                  disabled={restore.isPending}
                  onClick={() => restore.mutate(image.short_id)}
                >
                  <RotateCcw size={16} strokeWidth={1.65} />
                  {t("trash.restore")}
                </Button>
                <Button
                  variant="dangerSecondary"
                  size="sm"
                  className="flex-1"
                  onClick={() => setDeleteTarget(image)}
                >
                  {t("trash.deletePermanently")}
                </Button>
              </div>
            </div>
          ))}
        </div>
      )}

      {images.length > 0 && trashQuery.hasNextPage && (
        <div className="flex justify-center">
          <Button
            variant="secondary"
            onClick={() => void trashQuery.fetchNextPage()}
            disabled={trashQuery.isFetchingNextPage}
          >
            {trashQuery.isFetchingNextPage
              ? t("common.loading")
              : t("gallery.loadMore")}
          </Button>
        </div>
      )}

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null);
        }}
        title={t("trash.permanentConfirmTitle")}
        description={t("trash.permanentConfirmDesc")}
        confirmText={t("trash.deletePermanently")}
        danger
        loading={busy}
        onConfirm={() => {
          if (deleteTarget) void deletePermanently(deleteTarget.short_id);
          setDeleteTarget(null);
        }}
      />
    </div>
  );
}
