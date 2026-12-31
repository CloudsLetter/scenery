"use client";

import type { LucideIcon } from "lucide-react";
import { cn } from "@/lib/utils";

export function EmptyState({
  icon: Icon,
  title,
  description,
  action,
  className,
}: {
  icon: LucideIcon;
  title: string;
  description?: string;
  /** 单一主操作（零虚假按钮红线）。 */
  action?: React.ReactNode;
  className?: string;
}) {
  return (
    <div
      className={cn(
        "flex flex-col items-center justify-center gap-2 px-6 py-16 text-center",
        className,
      )}
    >
      <div className="flex h-10 w-10 items-center justify-center rounded-md border border-border bg-surface-subtle">
        <Icon size={20} strokeWidth={1.65} className="text-fg-secondary" />
      </div>
      <p className="mt-1 text-base font-medium text-fg">{title}</p>
      {description && (
        <p className="max-w-xs text-sm text-fg-secondary">{description}</p>
      )}
      {action && <div className="mt-3">{action}</div>}
    </div>
  );
}
