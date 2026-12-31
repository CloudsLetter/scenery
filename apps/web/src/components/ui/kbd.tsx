import { cn } from "@/lib/utils";

/** 等宽快捷键徽标：subtle 底、1px 边框、5px 圆角。 */
export function Kbd({ className, ...props }: React.HTMLAttributes<HTMLElement>) {
  return (
    <kbd
      className={cn(
        "inline-flex h-5 min-w-5 select-none items-center justify-center rounded-sm border border-border bg-surface-subtle px-1.5 font-mono text-xs text-fg-secondary",
        className,
      )}
      {...props}
    />
  );
}
