"use client";

import { Toaster as SonnerToaster, toast } from "sonner";

/**
 * Toast（sonner 包装，底部浮出 + Precision Studio 视觉）。
 * 用法：`import { toast } from "@/components/ui/toast"`。
 */
export { toast };

export function Toaster() {
  return (
    <SonnerToaster
      position="bottom-right"
      gap={8}
      toastOptions={{
        classNames: {
          toast:
            "!rounded-lg !border !border-border !bg-surface !text-fg !text-base !shadow-overlay",
          description: "!text-fg-secondary !text-sm",
          actionButton:
            "!rounded-sm !bg-primary !text-primary-fg !text-sm !font-medium",
          cancelButton:
            "!rounded-sm !bg-surface !border !border-border !text-fg !text-sm",
        },
      }}
    />
  );
}

/** 错误 toast：优先展示 ApiError 的中文信息。 */
export function toastError(err: unknown) {
  const message =
    err instanceof Error ? err.message : "发生未知错误，请稍后重试";
  toast.error(message);
}

/** 成功 toast（统一 2s）。 */
export function toastSuccess(message: string) {
  toast.success(message, { duration: 2000 });
}
