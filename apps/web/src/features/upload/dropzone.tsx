"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { useUploadQueue } from "@/stores/upload-queue";
import { t } from "@/lib/i18n/messages";
import { toast } from "@/components/ui/toast";
import { formatBytes } from "@/lib/format";
import { cn } from "@/lib/utils";

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  return (
    tag === "INPUT" ||
    tag === "TEXTAREA" ||
    tag === "SELECT" ||
    target.isContentEditable
  );
}

/**
 * 全页拖拽 Dropzone + Ctrl+V 剪贴板捕获（工作台任意位置生效，
 * 文本输入框内不拦截原生粘贴）。
 */
export function UploadDropzone() {
  const enqueue = useUploadQueue((s) => s.enqueue);
  const [dragging, setDragging] = useState(false);
  const dragDepth = useRef(0);

  const handleFiles = useCallback(
    (files: File[]) => {
      // 空 MIME（如部分 .heic）交由服务端魔数校验；明确的非图片类型给出提示。
      const images: File[] = [];
      let rejected = 0;
      for (const f of files) {
        if (f.size > 0 && (f.type.startsWith("image/") || f.type === "")) {
          images.push(f);
        } else {
          rejected += 1;
        }
      }
      if (rejected > 0) toast.error(t("upload.invalidType", { n: rejected }));
      if (images.length > 0) enqueue(images);
    },
    [enqueue],
  );

  useEffect(() => {
    const onDragEnter = (e: DragEvent) => {
      if (!e.dataTransfer?.types.includes("Files")) return;
      e.preventDefault();
      dragDepth.current += 1;
      setDragging(true);
    };
    const onDragOver = (e: DragEvent) => {
      if (!e.dataTransfer?.types.includes("Files")) return;
      // 允许 drop。
      e.preventDefault();
    };
    const onDragLeave = (e: DragEvent) => {
      e.preventDefault();
      dragDepth.current = Math.max(0, dragDepth.current - 1);
      if (dragDepth.current === 0) setDragging(false);
    };
    const onDrop = (e: DragEvent) => {
      e.preventDefault();
      dragDepth.current = 0;
      setDragging(false);
      const files = Array.from(e.dataTransfer?.files ?? []);
      handleFiles(files);
    };

    window.addEventListener("dragenter", onDragEnter);
    window.addEventListener("dragover", onDragOver);
    window.addEventListener("dragleave", onDragLeave);
    window.addEventListener("drop", onDrop);
    return () => {
      window.removeEventListener("dragenter", onDragEnter);
      window.removeEventListener("dragover", onDragOver);
      window.removeEventListener("dragleave", onDragLeave);
      window.removeEventListener("drop", onDrop);
    };
  }, [handleFiles]);

  // Ctrl+V：非文本焦点处捕获剪贴板位图入队。
  useEffect(() => {
    const onPaste = (e: ClipboardEvent) => {
      if (isEditableTarget(e.target)) return;
      const files: File[] = [];
      for (const item of e.clipboardData?.items ?? []) {
        if (item.kind === "file") {
          const file = item.getAsFile();
          if (file && (file.type.startsWith("image/") || file.type === "")) files.push(file);
        }
      }
      if (files.length === 0) return;
      e.preventDefault();
      handleFiles(files);
    };
    window.addEventListener("paste", onPaste);
    return () => window.removeEventListener("paste", onPaste);
  }, [handleFiles]);

  if (!dragging) return null;

  return (
    <div className="pointer-events-none fixed inset-0 z-[70] flex items-center justify-center bg-black/30 p-6">
      <div
        className={cn(
          "flex flex-col items-center justify-center gap-2 rounded-lg border-2 border-dashed",
          "border-accent bg-surface/95 px-12 py-10 shadow-overlay",
        )}
      >
        <p className="text-lg font-semibold text-fg">{t("upload.dropzoneTitle")}</p>
        <p className="text-sm text-fg-secondary">{t("upload.dropzoneHint")}</p>
      </div>
    </div>
  );
}

export function formatFileSize(bytes: number): string {
  return formatBytes(bytes);
}
