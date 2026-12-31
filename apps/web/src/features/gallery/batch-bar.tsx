"use client";

import {
  FolderInput,
  Trash2,
  X,
  Zap,
} from "lucide-react";
import { AnimatePresence, motion } from "motion/react";
import { useState } from "react";
import type { schemas } from "@/lib/api/client";
import { t } from "@/lib/i18n/messages";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { toast } from "@/components/ui/toast";
import { useSelectionStore } from "@/stores/selection";
import { queryClient } from "@/lib/query-client";

type AlbumSummary = schemas["AlbumSummary"];

type BatchAction =
  | "move_to_trash"
  | "delete_permanently"
  | "set_visibility"
  | "assign_album"
  | "remove_from_album";

interface BatchBarProps {
  selectedIds: string[];
  albums: AlbumSummary[];
  onAction: (
    action: BatchAction,
    extra?: { visibility?: "public" | "private"; albumId?: string | null },
  ) => Promise<void>;
}

/**
 * 底部 Raycast 风格浮动命令坞：选中数 + 批量操作。
 */
export function BatchBar({ selectedIds, albums, onAction }: BatchBarProps) {
  const clear = useSelectionStore((s) => s.clear);
  const [busy, setBusy] = useState(false);
  const [confirmOpen, setConfirmOpen] = useState(false);

  const run = async (
    action: BatchAction,
    extra?: { visibility?: "public" | "private"; albumId?: string | null },
  ) => {
    setBusy(true);
    try {
      await onAction(action, extra);
    } finally {
      setBusy(false);
    }
  };

  const disabled = busy || selectedIds.length === 0;

  return (
    <>
      <AnimatePresence>
        {selectedIds.length > 0 && (
          <motion.div
            initial={{ opacity: 0, y: 12 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: 12 }}
            transition={{ duration: 0.16, ease: "easeOut" }}
            className="fixed bottom-4 left-1/2 z-40 flex max-w-[calc(100vw-2rem)] -translate-x-1/2 flex-wrap items-center gap-1.5 rounded-lg border border-border bg-surface px-3 py-2 shadow-overlay"
            role="toolbar"
            aria-label={t("gallery.selectedCount", { n: selectedIds.length })}
          >
            <span className="mr-1 font-mono text-sm font-medium text-fg">
              {t("gallery.selectedCount", { n: selectedIds.length })}
            </span>

            <Button
              variant="secondary"
              size="sm"
              disabled={disabled}
              onClick={() => void run("move_to_trash")}
            >
              <Trash2 size={16} strokeWidth={1.65} />
              {t("gallery.batchDelete")}
            </Button>

            <Button
              variant="dangerSecondary"
              size="sm"
              disabled={disabled}
              onClick={() => setConfirmOpen(true)}
            >
              <Zap size={16} strokeWidth={1.65} />
              {t("gallery.batchPermanent")}
            </Button>

            {/* 可见性。 */}
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant="secondary" size="sm" disabled={disabled}>
                  {t("common.visibility")}
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="center">
                <DropdownMenuItem
                  disabled={disabled}
                  onSelect={() => void run("set_visibility", { visibility: "public" })}
                >
                  {t("gallery.batchVisibility")}
                </DropdownMenuItem>
                <DropdownMenuItem
                  disabled={disabled}
                  onSelect={() => void run("set_visibility", { visibility: "private" })}
                >
                  {t("gallery.batchVisibilityPrivate")}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>

            {/* 归入相册。 */}
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant="secondary" size="sm" disabled={disabled}>
                  <FolderInput size={16} strokeWidth={1.65} />
                  {t("gallery.batchAlbum")}
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="center">
                {albums.length === 0 && (
                  <DropdownMenuItem disabled>
                    {t("albums.emptyTitle")}
                  </DropdownMenuItem>
                )}
                {albums.map((album) => (
                  <DropdownMenuItem
                    key={album.short_id}
                    disabled={disabled}
                    onSelect={() =>
                      void run("assign_album", { albumId: album.short_id })
                    }
                  >
                    {album.name}
                  </DropdownMenuItem>
                ))}
                <DropdownMenuSeparator />
                <DropdownMenuItem
                  disabled={disabled}
                  onSelect={() =>
                    void run("remove_from_album", { albumId: null })
                  }
                >
                  {t("gallery.albumUnfiled")}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>

            <Button variant="ghost" size="sm" onClick={clear} aria-label={t("gallery.batchClear")}>
              <X size={16} strokeWidth={1.65} />
              {t("gallery.batchClear")}
            </Button>
          </motion.div>
        )}
      </AnimatePresence>

      <ConfirmDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title={t("image.permanentConfirmTitle")}
        description={t("image.permanentConfirmDesc")}
        confirmText={t("gallery.batchPermanent")}
        danger
        loading={busy}
        onConfirm={() => {
          setConfirmOpen(false);
          void run("delete_permanently");
        }}
      />
    </>
  );
}

export function announceBatchResult(
  processed: number,
  failed: number,
): void {
  if (failed > 0) {
    toast.warning(t("gallery.batchDone", { ok: processed, fail: failed }));
  } else {
    toast.success(t("common.saved"), { duration: 1800 });
  }
}

export function invalidateImageQueries(): void {
  void queryClient.invalidateQueries({ queryKey: ["images"] });
  void queryClient.invalidateQueries({ queryKey: ["trash"] });
  void queryClient.invalidateQueries({ queryKey: ["albums"] });
  void queryClient.invalidateQueries({ queryKey: ["session"] });
}
