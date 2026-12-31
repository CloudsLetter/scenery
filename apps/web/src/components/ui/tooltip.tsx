"use client";

import * as TooltipPrimitive from "@radix-ui/react-tooltip";
import { cn } from "@/lib/utils";

/** 提示浮层：subtle 底、小字号；等宽可选（kbd / 快捷键提示）。 */
export const TooltipProvider = TooltipPrimitive.Provider;

export function Tooltip({
  children,
  content,
  mono,
  side = "top",
}: {
  children: React.ReactNode;
  content: React.ReactNode;
  /** 参数 / 快捷键场景使用等宽字体。 */
  mono?: boolean;
  side?: "top" | "bottom" | "left" | "right";
}) {
  if (!content) return <>{children}</>;
  return (
    <TooltipPrimitive.Root delayDuration={300}>
      <TooltipPrimitive.Trigger asChild>{children}</TooltipPrimitive.Trigger>
      <TooltipPrimitive.Portal>
        <TooltipPrimitive.Content
          side={side}
          sideOffset={6}
          collisionPadding={8}
          className={cn(
            "pop-panel z-50 rounded-sm border border-border bg-surface-subtle px-2 py-1 text-xs text-fg shadow-overlay",
            mono && "font-mono",
          )}
        >
          {content}
        </TooltipPrimitive.Content>
      </TooltipPrimitive.Portal>
    </TooltipPrimitive.Root>
  );
}

export const TooltipContent = TooltipPrimitive.Content;
