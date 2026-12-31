"use client";

import { AlertTriangle } from "lucide-react";
import { ApiError } from "@/lib/api/errors";
import { t } from "@/lib/i18n/messages";
import { cn } from "@/lib/utils";
import { Button } from "./button";

/** 错误态：错误码中文提示 + 重试（docs/DESIGN.md §10）。 */
export function ErrorState({
  error,
  onRetry,
  className,
}: {
  error: unknown;
  onRetry?: () => void;
  className?: string;
}) {
  const apiError = error instanceof ApiError ? error : null;
  const title = apiError ? apiError.message : t("error.unknown");
  return (
    <div
      className={cn(
        "flex flex-col items-center justify-center gap-2 px-6 py-16 text-center",
        className,
      )}
      role="alert"
    >
      <div className="flex h-10 w-10 items-center justify-center rounded-md border border-border bg-danger-subtle">
        <AlertTriangle
          size={20}
          strokeWidth={1.65}
          className="text-danger"
        />
      </div>
      <p className="mt-1 text-base font-medium text-fg">
        {t("state.errorTitle")}
      </p>
      <p className="max-w-sm break-all text-sm text-fg-secondary">
        {title}
        {apiError?.requestId && (
          <span className="ml-1 font-mono text-xs text-fg-secondary/70">
            ({apiError.requestId})
          </span>
        )}
      </p>
      {onRetry && (
        <Button variant="secondary" className="mt-3" onClick={onRetry}>
          {t("state.errorRetry")}
        </Button>
      )}
    </div>
  );
}
