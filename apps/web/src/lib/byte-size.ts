/**
 * 字节大小的人类可读输入转换（MB / GB，1024 进制）。
 * 后端接口仍接收/返回 bytes，前端仅在表单层做单位换算。
 */

export type ByteUnit = "MB" | "GB";

export interface ByteSizeValue {
  amount: string;
  unit: ByteUnit;
}

export const BYTE_UNIT_FACTOR: Record<ByteUnit, number> = {
  MB: 1024 * 1024,
  GB: 1024 * 1024 * 1024,
};

/** 下拉展示顺序：先 GB 后 MB。 */
export const BYTE_UNITS: readonly ByteUnit[] = ["GB", "MB"];

/** bytes → 表单值：≥ 1 GiB 用 GB，否则用 MB，去掉多余的小数尾零。 */
export function bytesToByteSize(
  bytes: number | null | undefined,
): ByteSizeValue {
  if (bytes == null || !Number.isFinite(bytes) || bytes <= 0) {
    return { amount: "", unit: "MB" };
  }
  const unit: ByteUnit = bytes >= BYTE_UNIT_FACTOR.GB ? "GB" : "MB";
  const value = bytes / BYTE_UNIT_FACTOR[unit];
  return { amount: String(Number(value.toFixed(4))), unit };
}

/** 表单值 → bytes；非正数、非数字或溢出时返回 null。 */
export function byteSizeToBytes({ amount, unit }: ByteSizeValue): number | null {
  const text = amount.trim();
  if (!/^\d+(\.\d*)?$/.test(text)) return null;
  const value = Number(text);
  if (!Number.isFinite(value) || value <= 0) return null;
  const bytes = Math.round(value * BYTE_UNIT_FACTOR[unit]);
  if (!Number.isSafeInteger(bytes) || bytes <= 0) return null;
  return bytes;
}
