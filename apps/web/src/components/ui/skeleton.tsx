import { cn } from "@/lib/utils";

/**
 * Skeleton：surface-subtle 底 + 8% 明度脉冲。
 */
export function Skeleton({ className, ...props }: React.HTMLAttributes<HTMLDivElement>) {
  return (
    <div
      className={cn(
        "animate-pulse-soft rounded-md bg-surface-subtle",
        className,
      )}
      {...props}
    />
  );
}

/** 图库网格加载骨架（等高瓦片形状）。 */
export function GallerySkeleton({ count = 12 }: { count?: number }) {
  return (
    <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-4">
      {Array.from({ length: count }, (_, i) => (
        <div key={i} className="flex flex-col gap-2">
          <Skeleton className="aspect-[4/3] w-full rounded-md" />
          <Skeleton className="h-3.5 w-3/4" />
          <Skeleton className="h-3 w-1/3" />
        </div>
      ))}
    </div>
  );
}

/** 详情页分栏骨架。 */
export function InspectorSkeleton() {
  return (
    <div className="grid gap-6 lg:grid-cols-[68fr_32fr]">
      <Skeleton className="aspect-video w-full rounded-md" />
      <div className="flex flex-col gap-3">
        <Skeleton className="h-9 w-full" />
        <Skeleton className="h-9 w-full" />
        <Skeleton className="h-9 w-full" />
        <Skeleton className="h-9 w-full" />
        <Skeleton className="h-28 w-full" />
      </div>
    </div>
  );
}

/** 表格加载骨架。 */
export function TableSkeleton({ rows = 6, cols = 4 }: { rows?: number; cols?: number }) {
  return (
    <div className="flex flex-col gap-2">
      {Array.from({ length: rows }, (_, r) => (
        <div key={r} className="grid gap-3" style={{ gridTemplateColumns: `repeat(${cols}, 1fr)` }}>
          {Array.from({ length: cols }, (_, c) => (
            <Skeleton key={c} className="h-8 w-full" />
          ))}
        </div>
      ))}
    </div>
  );
}
