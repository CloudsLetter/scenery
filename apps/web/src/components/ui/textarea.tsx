"use client";

import { forwardRef } from "react";
import { cn } from "@/lib/utils";

const fieldClass = [
  "w-full rounded-sm border border-border bg-surface px-2.5 text-base text-fg",
  "placeholder:text-fg-secondary/60",
  "transition-[border-color,box-shadow] duration-150",
  "hover:border-fg-secondary/40",
  "focus:border-accent focus:outline-2 focus:outline-offset-2 focus:outline-accent/30",
  "disabled:cursor-not-allowed disabled:opacity-50",
].join(" ");

export interface TextareaProps
  extends React.TextareaHTMLAttributes<HTMLTextAreaElement> {
  invalid?: boolean;
}

export const Textarea = forwardRef<HTMLTextAreaElement, TextareaProps>(
  ({ className, invalid, ...props }, ref) => (
    <textarea
      ref={ref}
      aria-invalid={invalid || undefined}
      className={cn(
        fieldClass,
        "min-h-20 resize-y py-2 leading-relaxed",
        invalid && "border-danger focus:border-danger focus:outline-danger/30",
        className,
      )}
      {...props}
    />
  ),
);
Textarea.displayName = "Textarea";
