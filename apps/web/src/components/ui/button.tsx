"use client";

import { cva, type VariantProps } from "class-variance-authority";
import { forwardRef } from "react";
import { cn } from "@/lib/utils";

export const buttonVariants = cva(
  [
    "inline-flex select-none items-center justify-center gap-1.5 whitespace-nowrap rounded-sm",
    "text-sm font-medium",
    "transition-colors duration-150",
    "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
    "disabled:pointer-events-none disabled:opacity-50",
    "[&_svg]:pointer-events-none [&_svg]:shrink-0",
  ].join(" "),
  {
    variants: {
      variant: {
        /** 墨黑主操作（浅色黑底白字，深色反转）。 */
        primary: "bg-primary text-primary-fg hover:opacity-90",
        /** 表面 + 1px 边框次级操作。 */
        secondary:
          "border border-border bg-surface text-fg hover:bg-surface-subtle",
        /** 无边框幽灵操作。 */
        ghost: "text-fg-secondary hover:bg-surface-subtle hover:text-fg",
        /** 危险操作（danger 语义红）。 */
        danger:
          "bg-danger text-danger-fg hover:opacity-90",
        /** 危险操作（次级形态，用于表格行内等低强调场景）。 */
        dangerSecondary:
          "border border-danger/40 bg-surface text-danger hover:bg-danger-subtle",
      },
      size: {
        sm: "h-7 px-2.5 text-xs",
        md: "h-8 px-3",
        lg: "h-9 px-4 text-base",
        icon: "h-7 w-7",
        iconLg: "h-8 w-8",
      },
    },
    defaultVariants: { variant: "secondary", size: "md" },
  },
);

export interface ButtonProps
  extends React.ButtonHTMLAttributes<HTMLButtonElement>,
    VariantProps<typeof buttonVariants> {}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(
  ({ className, variant, size, type = "button", ...props }, ref) => (
    <button
      ref={ref}
      type={type}
      className={cn(buttonVariants({ variant, size }), className)}
      {...props}
    />
  ),
);
Button.displayName = "Button";
