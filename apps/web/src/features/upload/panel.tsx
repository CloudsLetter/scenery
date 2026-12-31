"use client";

import {
  Check,
  ChevronDown,
  ChevronUp,
  FileImage,
  Loader2,
  RotateCcw,
  X,
} from "lucide-react";
import { AnimatePresence, motion } from "motion/react";
import { useEffect, useRef, useState } from "react";
import { formatBytes } from "@/lib/format";
import { t } from "@/lib/i18n/messages";
import {
  useUploadPanelVisible,
  useUploadQueue,
} from "@/stores/upload-queue";
import { cn } from "@/lib/utils";

/**
 * 上传队列浮窗（右下角）：总进度 + 单文件状态 + 失败重试。
 * 全部成功后 4 秒自动清理消失。
 */
export function UploadQueuePanel() {
  const visible = useUploadPanelVisible();
  const items = useUploadQueue((s) => s.items);
  const retry = useUploadQueue((s) => s.retry);
  const remove = useUploadQueue((s) => s.remove);
  const clearFinished = useUploadQueue((s) => s.clearFinished);
  const [collapsed, setCollapsed] = useState(false);

  const total = items.length;
  const doneCount = items.filter((it) => it.status === "done").length;
  const activeCount = items.filter(
    (it) => it.status === "uploading" || it.status === "queued",
  ).length;
  const failedCount = items.filter((it) => it.status === "error").length;
  const overall = total > 0 ? Math.round((doneCount / total) * 100) : 0;
  const allSettled = total > 0 && activeCount === 0;

  // 全部完成（无失败）4 秒后自动清理浮窗（副作用仅触达 store，安全）。
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(() => {
    if (allSettled && failedCount === 0) {
      timerRef.current = setTimeout(() => clearFinished(), 4000);
      return () => {
        if (timerRef.current) clearTimeout(timerRef.current);
      };
    }
  }, [allSettled, failedCount, clearFinished]);

  return (
    <AnimatePresence>
      {visible && (
        <motion.div
          initial={{ opacity: 0, y: 8, scale: 0.98 }}
          animate={{ opacity: 1, y: 0, scale: 1 }}
          exit={{ opacity: 0, y: 8, scale: 0.98 }}
          transition={{ duration: 0.16, ease: "easeOut" }}
          className="fixed bottom-4 right-4 z-40 w-80 max-w-[calc(100vw-2rem)] overflow-hidden rounded-lg border border-border bg-surface shadow-overlay"
          role="status"
          aria-label={t("upload.queueTitle")}
        >
          {/* 头部：总进度。 */}
          <div className="flex items-center gap-2 border-b border-border px-3 py-2">
            {allSettled && failedCount === 0 ? (
              <Check size={16} strokeWidth={1.65} className="shrink-0 text-accent" />
            ) : (
              <Loader2
                size={16}
                strokeWidth={1.65}
                className={cn(
                  "shrink-0 text-accent",
                  activeCount > 0 && "animate-spin",
                )}
              />
            )}
            <span className="text-sm font-medium text-fg">
              {t("upload.queueTitle")}
            </span>
            <span className="font-mono text-xs text-fg-secondary">
              {t("upload.progress", { done: doneCount, total })}
            </span>
            <div className="flex-1" />
            <button
              onClick={() => setCollapsed((v) => !v)}
              aria-label={collapsed ? t("common.details") : t("common.close")}
              className="rounded-sm p-1 text-fg-secondary transition-colors duration-150 hover:bg-surface-subtle hover:text-fg"
            >
              {collapsed ? (
                <ChevronUp size={16} strokeWidth={1.65} />
              ) : (
                <ChevronDown size={16} strokeWidth={1.65} />
              )}
            </button>
          </div>

          {/* 总进度条（Jade Teal 克制点缀）。 */}
          <div className="h-0.5 w-full bg-surface-subtle">
            <div
              className="h-full bg-accent transition-[width] duration-200"
              style={{ width: `${overall}%` }}
            />
          </div>

          {!collapsed && (
            <div className="max-h-56 overflow-y-auto scroll-slim">
              {items.map((item) => (
                <div
                  key={item.id}
                  className="flex items-center gap-2 border-b border-border/60 px-3 py-2 last:border-b-0"
                >
                  <span className="flex h-6 w-6 shrink-0 items-center justify-center">
                    {item.status === "done" ? (
                      <Check size={16} strokeWidth={1.65} className="text-accent" />
                    ) : item.status === "error" ? (
                      <X size={16} strokeWidth={1.65} className="text-danger" />
                    ) : item.status === "uploading" ? (
                      <Loader2
                        size={16}
                        strokeWidth={1.65}
                        className="animate-spin text-fg-secondary"
                      />
                    ) : (
                      <FileImage
                        size={16}
                        strokeWidth={1.65}
                        className="text-fg-secondary"
                      />
                    )}
                  </span>
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-sm text-fg">
                      {item.file.name}
                      <span className="ml-2 font-mono text-xs text-fg-secondary">
                        {formatBytes(item.file.size)}
                      </span>
                    </p>
                    {item.status === "uploading" && (
                      <div className="mt-1 h-0.5 w-full overflow-hidden rounded-full bg-surface-subtle">
                        <div
                          className="h-full bg-accent transition-[width] duration-200"
                          style={{ width: `${item.progress}%` }}
                        />
                      </div>
                    )}
                    {item.status === "queued" && (
                      <p className="text-xs text-fg-secondary">
                        {t("upload.pending")}
                      </p>
                    )}
                    {item.status === "error" && (
                      <p className="truncate text-xs text-danger">
                        {item.error ?? t("upload.failed")}
                      </p>
                    )}
                  </div>
                  {item.status === "error" && (
                    <button
                      onClick={() => retry(item.id)}
                      aria-label={t("upload.retry")}
                      title={t("upload.retry")}
                      className="rounded-sm p-1 text-fg-secondary transition-colors duration-150 hover:bg-surface-subtle hover:text-fg"
                    >
                      <RotateCcw size={16} strokeWidth={1.65} />
                    </button>
                  )}
                  <button
                    onClick={() => remove(item.id)}
                    aria-label={t("common.close")}
                    className="rounded-sm p-1 text-fg-secondary transition-colors duration-150 hover:bg-surface-subtle hover:text-fg"
                  >
                    <X size={16} strokeWidth={1.65} />
                  </button>
                </div>
              ))}
            </div>
          )}
        </motion.div>
      )}
    </AnimatePresence>
  );
}
