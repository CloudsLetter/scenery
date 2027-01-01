import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  BYTE_UNITS,
  type ByteSizeValue,
  type ByteUnit,
} from "@/lib/byte-size";
import { cn } from "@/lib/utils";

export interface ByteSizeFieldProps {
  id?: string;
  value: ByteSizeValue;
  onChange: (value: ByteSizeValue) => void;
  /** 单位下拉的无障碍标签（如「单位」）。 */
  unitLabel: string;
  placeholder?: string;
  disabled?: boolean;
  invalid?: boolean;
  autoFocus?: boolean;
  /** 字段下方的说明或错误文案；error 优先。 */
  hint?: React.ReactNode;
  error?: string;
  className?: string;
}

/** 数字 + 单位（GB / MB）组合的字节大小输入。 */
export function ByteSizeField({
  id,
  value,
  onChange,
  unitLabel,
  placeholder,
  disabled,
  invalid,
  autoFocus,
  hint,
  error,
  className,
}: ByteSizeFieldProps) {
  const messageId = id ? `${id}-message` : undefined;
  return (
    <div className={cn("flex min-w-0 flex-col gap-1.5", className)}>
      <div className="flex min-w-0 items-start gap-2">
        <Input
          id={id}
          type="text"
          inputMode="decimal"
          value={value.amount}
          onChange={(e) => onChange({ ...value, amount: e.target.value })}
          placeholder={placeholder}
          disabled={disabled}
          invalid={invalid || Boolean(error)}
          autoFocus={autoFocus}
          autoComplete="off"
          className="min-w-0 flex-1 font-mono"
          aria-describedby={messageId}
        />
        <Select
          value={value.unit}
          onValueChange={(unit) =>
            onChange({ ...value, unit: unit as ByteUnit })
          }
          disabled={disabled}
        >
          <SelectTrigger
            className={cn(
              "w-24 shrink-0",
              (invalid || Boolean(error)) && "border-danger",
            )}
            aria-label={unitLabel}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {BYTE_UNITS.map((unit) => (
              <SelectItem key={unit} value={unit}>
                {unit}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {error ? (
        <p id={messageId} className="text-xs text-danger" role="alert">
          {error}
        </p>
      ) : hint ? (
        <p id={messageId} className="text-xs text-fg-secondary">
          {hint}
        </p>
      ) : null}
    </div>
  );
}
