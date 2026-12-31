"use client";

import { AnimatePresence, motion } from "motion/react";
import { ChevronLeft, ChevronRight, X } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { formatBytes } from "@/lib/format";
import { t } from "@/lib/i18n/messages";
import { cn } from "@/lib/utils";
import { toast } from "@/components/ui/toast";
import { Kbd } from "@/components/ui/kbd";

export interface LightboxImage {
  shortId: string;
  title: string;
  filename: string;
  format: string;
  sizeBytes: number;
  width: number;
  height: number;
  /** 预览变体 URL（preview_1200 / webp）。 */
  previewUrl: string;
  /** Markdown 链接（C 键秒拷）。 */
  markdownLink: string;
}

interface LightboxProps {
  images: LightboxImage[];
  index: number;
  onIndexChange: (index: number) => void;
  onClose: () => void;
}

/**
 * 沉浸式全屏灯箱：背景纯黑、图片居中、顶栏文件名 / 元数据。
 * ← → 切换 · C 拷贝 Markdown · Esc 退出 · 滚轮缩放（1–5x，可拖拽平移）。
 */
export function Lightbox({ images, index, onIndexChange, onClose }: LightboxProps) {
  const current = images[index];
  const [scale, setScale] = useState(1);
  const [offset, setOffset] = useState({ x: 0, y: 0 });
  const [dragging, setDragging] = useState(false);
  const dragState = useRef<{ x: number; y: number; ox: number; oy: number } | null>(null);
  const canvasRef = useRef<HTMLDivElement>(null);

  // 切换图片时复位缩放（渲染期状态调整，index 由外部驱动）。
  const [lastIndex, setLastIndex] = useState(index);
  if (lastIndex !== index) {
    setLastIndex(index);
    setScale(1);
    setOffset({ x: 0, y: 0 });
  }

  // 键盘：← → 切换、C 秒拷、Esc 退出。
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        onClose();
      } else if (e.key === "ArrowRight" && index < images.length - 1) {
        e.preventDefault();
        onIndexChange(index + 1);
      } else if (e.key === "ArrowLeft" && index > 0) {
        e.preventDefault();
        onIndexChange(index - 1);
      } else if (e.key.toLowerCase() === "c") {
        e.preventDefault();
        const link = current?.markdownLink;
        if (!link) return;
        navigator.clipboard
          .writeText(link)
          .then(() => toast.success(t("lightbox.copyMarkdown"), { duration: 2000 }))
          .catch(() => toast.error(t("common.copyFailed")));
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [index, images.length, current, onClose, onIndexChange]);

  // 滚轮缩放（非 passive，阻止页面滚动）。
  useEffect(() => {
    const el = canvasRef.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      const factor = e.deltaY > 0 ? 0.9 : 1.1;
      setScale((s) => Math.min(5, Math.max(1, s * factor)));
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
  }, []);

  // 缩放回 1x 时复位平移（渲染期状态调整）。
  if (scale <= 1 && (offset.x !== 0 || offset.y !== 0)) {
    setOffset({ x: 0, y: 0 });
  }

  const resetView = useCallback(() => {
    setScale(1);
    setOffset({ x: 0, y: 0 });
  }, []);

  const onPointerDown = (e: React.PointerEvent) => {
    if (scale <= 1) return;
    dragState.current = { x: e.clientX, y: e.clientY, ox: offset.x, oy: offset.y };
    setDragging(true);
    (e.target as HTMLElement).setPointerCapture(e.pointerId);
  };

  const onPointerMove = (e: React.PointerEvent) => {
    const d = dragState.current;
    if (!d) return;
    setOffset({ x: d.ox + (e.clientX - d.x), y: d.oy + (e.clientY - d.y) });
  };

  const onPointerUp = () => {
    dragState.current = null;
    setDragging(false);
  };

  return (
    <AnimatePresence>
      <motion.div
        initial={{ opacity: 0 }}
        animate={{ opacity: 1 }}
        exit={{ opacity: 0 }}
        transition={{ duration: 0.15 }}
        className="fixed inset-0 z-[60] flex flex-col bg-black"
        role="dialog"
        aria-modal="true"
        aria-label={current?.title || t("lightbox.close")}
      >
        {/* 顶栏：文件名 + 元数据 + 关闭。 */}
        <div className="flex h-12 shrink-0 items-center justify-between gap-4 border-b border-white/10 px-4">
          <div className="flex min-w-0 items-center gap-3">
            <p className="truncate text-sm font-medium text-white/90">
              {current?.title || current?.filename}
            </p>
            {current && (
              <p className="hidden shrink-0 items-center gap-2 font-mono text-xs text-white/50 sm:flex">
                <span>{current.format.toUpperCase()}</span>
                <span>
                  {current.width}×{current.height}
                </span>
                <span>{formatBytes(current.sizeBytes)}</span>
                <span>
                  {index + 1}/{images.length}
                </span>
              </p>
            )}
          </div>
          <div className="flex shrink-0 items-center gap-2">
            {scale > 1 && (
              <span className="font-mono text-xs text-white/50">
                {scale.toFixed(1)}x
              </span>
            )}
            <button
              onClick={onClose}
              aria-label={t("lightbox.close")}
              className="rounded-sm p-1.5 text-white/70 transition-colors duration-150 hover:bg-white/10 hover:text-white"
            >
              <X size={20} strokeWidth={1.65} />
            </button>
          </div>
        </div>

        {/* 画布。 */}
        <div
          ref={canvasRef}
          className={cn(
            "relative flex min-h-0 flex-1 items-center justify-center overflow-hidden",
            scale > 1 ? "cursor-grab active:cursor-grabbing" : "cursor-zoom-in",
          )}
          onClick={(e) => {
            if (e.target === e.currentTarget) {
              // 点击空白处：已放大则复位，否则放大。
              if (scale > 1) resetView();
              else setScale(2);
            }
          }}
          onPointerDown={onPointerDown}
          onPointerMove={onPointerMove}
          onPointerUp={onPointerUp}
        >
          {current && (
            // eslint-disable-next-line @next/next/no-img-element
            <img
              key={current.shortId}
              src={current.previewUrl}
              alt={current.title || current.filename}
              draggable={false}
              className="max-h-full max-w-full select-none object-contain"
              style={{
                transform: `translate(${offset.x}px, ${offset.y}px) scale(${scale})`,
                transition: dragging ? "none" : "transform 160ms ease-out",
              }}
            />
          )}

          {/* 左右切换。 */}
          {index > 0 && (
            <button
              aria-label={t("lightbox.prev")}
              onClick={() => onIndexChange(index - 1)}
              className="absolute left-3 top-1/2 -translate-y-1/2 rounded-md bg-white/8 p-2 text-white/80 transition-colors duration-150 hover:bg-white/15 hover:text-white"
            >
              <ChevronLeft size={20} strokeWidth={1.65} />
            </button>
          )}
          {index < images.length - 1 && (
            <button
              aria-label={t("lightbox.next")}
              onClick={() => onIndexChange(index + 1)}
              className="absolute right-3 top-1/2 -translate-y-1/2 rounded-md bg-white/8 p-2 text-white/80 transition-colors duration-150 hover:bg-white/15 hover:text-white"
            >
              <ChevronRight size={20} strokeWidth={1.65} />
            </button>
          )}
        </div>

        {/* 底部快捷键提示。 */}
        <div className="flex h-9 shrink-0 items-center justify-center gap-2 border-t border-white/10 text-xs text-white/40">
          <Kbd className="border-white/20 bg-white/8 text-white/60">←</Kbd>
          <Kbd className="border-white/20 bg-white/8 text-white/60">→</Kbd>
          <span>{t("lightbox.hint")}</span>
        </div>
      </motion.div>
    </AnimatePresence>
  );
}
