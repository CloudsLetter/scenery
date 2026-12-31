"use client";

import {
  Copy,
  Image as ImageIcon,
  Maximize2,
  MoreHorizontal,
  PencilLine,
  Trash2,
} from "lucide-react";
import { useRef } from "react";
import type { schemas } from "@/lib/api/client";
import { formatBytes, pickThumbUrl } from "@/lib/format";
import { t } from "@/lib/i18n/messages";
import { cn } from "@/lib/utils";
import {
  ContextMenu,
  ContextMenuItem,
  ContextMenuContent,
  ContextMenuSeparator,
  ContextMenuTrigger,
} from "@/components/ui/context-menu";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Tooltip } from "@/components/ui/tooltip";
import { toast } from "@/components/ui/toast";
import { useSelectionStore } from "@/stores/selection";

export type GalleryImage = schemas["Image"];

interface ImageGridProps {
  images: GalleryImage[];
  onOpenLightbox: (index: number) => void;
  onOpenDetail: (shortId: string) => void;
  /** Delete / 回收站动作语义（相册页为「移出相册」）。 */
  onTrash: (image: GalleryImage) => void;
  /** 多选状态下的批量回收站动作；缺省时逐个调用 onTrash。 */
  onTrashMany?: (images: GalleryImage[]) => void;
  trashLabel?: string;
  onRename: (image: GalleryImage) => void;
}

/**
 * 4 列紧凑等高精密网格（390px 双列）。
 * ↑↓←→ 焦点游走、Space/Enter 开灯箱、Shift+Click 区间、
 * Ctrl+Click 增选、Delete 入回收站、右键菜单、hover 快速操作。
 */
export function ImageGrid({
  images,
  onOpenLightbox,
  onOpenDetail,
  onTrash,
  onTrashMany,
  trashLabel,
  onRename,
}: ImageGridProps) {
  const trashText = trashLabel ?? t("gallery.actionTrash");
  const gridRef = useRef<HTMLDivElement>(null);
  const tileRefs = useRef<(HTMLDivElement | null)[]>([]);
  const selected = useSelectionStore((s) => s.selected);
  const selectRange = useSelectionStore((s) => s.selectRange);
  const addOrRemove = useSelectionStore((s) => s.addOrRemove);
  const clear = useSelectionStore((s) => s.clear);

  const orderedIds = images.map((img) => img.short_id);

  const focusTile = (index: number) => {
    tileRefs.current[index]?.focus();
  };

  const columnCount = (): number => {
    const el = gridRef.current;
    if (!el) return 1;
    const cols = getComputedStyle(el).gridTemplateColumns.split(" ").length;
    return Math.max(1, cols);
  };

  const trashSelectedOrFocused = (focusedIndex: number) => {
    if (selected.length > 0) {
      const chosen = images.filter((x) => selected.includes(x.short_id));
      if (chosen.length === 0) return;
      if (onTrashMany) {
        onTrashMany(chosen);
      } else {
        for (const img of chosen) onTrash(img);
      }
    } else if (focusedIndex >= 0) {
      onTrash(images[focusedIndex]);
    }
  };

  const onGridKeyDown = (e: React.KeyboardEvent) => {
    const focusedIndex = tileRefs.current.findIndex(
      (el) => el === document.activeElement,
    );
    const cols = columnCount();

    if (e.key === "ArrowRight") {
      e.preventDefault();
      if (focusedIndex >= 0) focusTile(Math.min(focusedIndex + 1, images.length - 1));
    } else if (e.key === "ArrowLeft") {
      e.preventDefault();
      if (focusedIndex >= 0) focusTile(Math.max(focusedIndex - 1, 0));
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      if (focusedIndex >= 0) focusTile(Math.min(focusedIndex + cols, images.length - 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      if (focusedIndex >= 0) focusTile(Math.max(focusedIndex - cols, 0));
    } else if (e.key === " " || e.key === "Enter") {
      if (focusedIndex >= 0) {
        e.preventDefault();
        onOpenLightbox(focusedIndex);
      }
    } else if (e.key === "Delete" || e.key === "Backspace") {
      if (images.length === 0) return;
      e.preventDefault();
      trashSelectedOrFocused(focusedIndex);
    } else if (e.key === "Escape") {
      clear();
    }
  };

  const copyMarkdown = (image: GalleryImage) => {
    navigator.clipboard
      .writeText(image.links.markdown)
      .then(() => toast.success(t("common.copied"), { duration: 1800 }))
      .catch(() => toast.error(t("common.copyFailed")));
  };

  return (
    <div
      ref={gridRef}
      tabIndex={-1}
      onKeyDown={onGridKeyDown}
      className="grid grid-cols-2 content-start gap-3 md:grid-cols-3 xl:grid-cols-4"
      role="grid"
      aria-label={t("gallery.title")}
    >
      {images.map((image, index) => {
        const isSelected = selected.includes(image.short_id);
        return (
          <ContextMenu key={image.short_id}>
            <ContextMenuTrigger asChild>
              <div
                ref={(el) => {
                  tileRefs.current[index] = el;
                }}
                tabIndex={0}
                role="gridcell"
                aria-selected={isSelected}
                onClick={(e) => {
                  if (e.shiftKey) {
                    selectRange(index, orderedIds);
                  } else if (e.metaKey || e.ctrlKey) {
                    addOrRemove(image.short_id, index);
                  } else {
                    onOpenDetail(image.short_id);
                  }
                }}
                className={cn(
                  "group relative flex cursor-pointer flex-col gap-1.5 rounded-md border bg-surface p-1.5",
                  "transition-colors duration-150",
                  "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
                  isSelected
                    ? "border-accent"
                    : "border-border hover:border-fg-secondary/40",
                )}
              >
                <div className="relative aspect-[4/3] w-full overflow-hidden rounded-sm bg-surface-subtle">
                  {/* eslint-disable-next-line @next/next/no-img-element */}
                  <img
                    src={pickThumbUrl(image.variants)}
                    alt={image.title || image.original_filename}
                    loading="lazy"
                    draggable={false}
                    className={cn(
                      "h-full w-full object-cover transition-transform duration-200",
                      "group-hover:scale-[1.02]",
                      isSelected && "opacity-90",
                    )}
                  />

                  {/* 私有角标。 */}
                  {image.visibility === "private" && (
                    <span className="absolute left-1.5 top-1.5 rounded-[3px] bg-black/55 px-1.5 py-0.5 text-xs font-medium text-white/90">
                      {t("common.private")}
                    </span>
                  )}

                  {/* 选中序号角标。 */}
                  {isSelected && (
                    <span className="absolute right-1.5 top-1.5 flex h-5 min-w-5 items-center justify-center rounded-[3px] bg-accent px-1 font-mono text-xs font-semibold text-accent-fg">
                      {selected.indexOf(image.short_id) + 1}
                    </span>
                  )}

                  {/* hover 快速操作。 */}
                  <div
                    className="absolute inset-x-1.5 bottom-1.5 flex items-center justify-end gap-1 opacity-0 transition-opacity duration-150 group-hover:opacity-100 focus-within:opacity-100"
                    onClick={(e) => e.stopPropagation()}
                  >
                    <Tooltip content={t("gallery.actionCopyMarkdown")}>
                      <button
                        aria-label={t("gallery.actionCopyMarkdown")}
                        onClick={() => copyMarkdown(image)}
                        className="rounded-[4px] bg-black/55 p-1.5 text-white/90 transition-colors duration-120 hover:bg-black/75"
                      >
                        <Copy size={16} strokeWidth={1.65} />
                      </button>
                    </Tooltip>
                    <Tooltip content={t("gallery.actionOpenLightbox")}>
                      <button
                        aria-label={t("gallery.actionOpenLightbox")}
                        onClick={() => onOpenLightbox(index)}
                        className="rounded-[4px] bg-black/55 p-1.5 text-white/90 transition-colors duration-120 hover:bg-black/75"
                      >
                        <Maximize2 size={16} strokeWidth={1.65} />
                      </button>
                    </Tooltip>
                    <DropdownMenu>
                      <DropdownMenuTrigger asChild>
                        <button
                          aria-label={t("common.more")}
                          className="rounded-[4px] bg-black/55 p-1.5 text-white/90 transition-colors duration-120 hover:bg-black/75 data-[state=open]:bg-black/75"
                        >
                          <MoreHorizontal size={16} strokeWidth={1.65} />
                        </button>
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end">
                        <DropdownMenuItem onSelect={() => onOpenDetail(image.short_id)}>
                          <ImageIcon size={16} strokeWidth={1.65} />
                          {t("gallery.actionOpenDetail")}
                        </DropdownMenuItem>
                        <DropdownMenuItem onSelect={() => onRename(image)}>
                          <PencilLine size={16} strokeWidth={1.65} />
                          {t("gallery.actionRename")}
                        </DropdownMenuItem>
                        <DropdownMenuSeparator />
                        <DropdownMenuItem danger onSelect={() => onTrash(image)}>
                          <Trash2 size={16} strokeWidth={1.65} />
                          {trashText}
                        </DropdownMenuItem>
                      </DropdownMenuContent>
                    </DropdownMenu>
                  </div>
                </div>

                <p className="truncate px-1 text-sm text-fg">
                  {image.title || image.original_filename}
                </p>
                <p className="flex items-center gap-1.5 truncate px-1 font-mono text-xs text-fg-secondary">
                  <span>{image.format.toUpperCase()}</span>
                  <span>{formatBytes(image.size_bytes)}</span>
                  {image.albums.length > 0 && (
                    <span className="truncate text-fg-secondary/70">
                      {image.albums.map((a) => a.name).join(" / ")}
                    </span>
                  )}
                </p>
              </div>
            </ContextMenuTrigger>

            {/* 右键菜单。 */}
            <ContextMenuContent>
              <ContextMenuItem onSelect={() => onOpenDetail(image.short_id)}>
                <ImageIcon size={16} strokeWidth={1.65} />
                {t("gallery.actionOpenDetail")}
              </ContextMenuItem>
              <ContextMenuItem onSelect={() => copyMarkdown(image)}>
                <Copy size={16} strokeWidth={1.65} />
                {t("gallery.actionCopyMarkdown")}
              </ContextMenuItem>
              <ContextMenuItem onSelect={() => onRename(image)}>
                <PencilLine size={16} strokeWidth={1.65} />
                {t("gallery.actionRename")}
              </ContextMenuItem>
              <ContextMenuSeparator />
              <ContextMenuItem danger onSelect={() => onTrash(image)}>
                <Trash2 size={16} strokeWidth={1.65} />
                {trashText}
              </ContextMenuItem>
            </ContextMenuContent>
          </ContextMenu>
        );
      })}
    </div>
  );
}
