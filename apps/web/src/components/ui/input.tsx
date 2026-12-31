"use client";

import { forwardRef } from "react";
import { cn } from "@/lib/utils";

/**
 * Precision Studio 输入控件：14px 字、5px 圆角、1px 边框，
 * focus 边框 Jade Teal + 2px 焦点环 offset 2px。
 */
const fieldClass = [
  "w-full rounded-sm border border-border bg-surface px-2.5 text-base text-fg",
  "placeholder:text-fg-secondary/60",
  "transition-[border-color,box-shadow] duration-150",
  "hover:border-fg-secondary/40",
  "focus:border-accent focus:outline-2 focus:outline-offset-2 focus:outline-accent/30",
  "disabled:cursor-not-allowed disabled:opacity-50",
].join(" ");

export interface InputProps
  extends React.InputHTMLAttributes<HTMLInputElement> {
  invalid?: boolean;
}

export const Input = forwardRef<HTMLInputElement, InputProps>(
  ({ className, invalid, ...props }, ref) => (
    <input
      ref={ref}
      aria-invalid={invalid || undefined}
      className={cn(
        fieldClass,
        "h-8",
        invalid && "border-danger focus:border-danger focus:outline-danger/30",
        className,
      )}
      {...props}
    />
  ),
);
Input.displayName = "Input";
