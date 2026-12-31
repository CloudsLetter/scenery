import { create } from "zustand";

/**
 * 图库多选状态（仅前端选中集，服务端数据一律 TanStack Query）。
 * 支持 Shift 区间：gallery 网格把可见顺序传入 selectRange。
 */

interface SelectionState {
  /** 按点击顺序保存的 short_id 列表。 */
  selected: string[];
  /** Shift 区间选择的锚点索引（对应网格可见顺序）。 */
  anchorIndex: number | null;
  has: (shortId: string) => boolean;
  toggle: (shortId: string) => void;
  /** 单击（无修饰键）：独占选中或取消。 */
  selectOne: (shortId: string, index: number) => void;
  /** Shift+Click：选择 [anchor, index] 区间（以网格可见顺序为准）。 */
  selectRange: (index: number, orderedIds: string[]) => void;
  /** Ctrl/Cmd+Click：追加 / 移除。 */
  addOrRemove: (shortId: string, index: number) => void;
  removeMany: (shortIds: string[]) => void;
  clear: () => void;
}

export const useSelectionStore = create<SelectionState>((set, get) => ({
  selected: [],
  anchorIndex: null,

  has: (shortId) => get().selected.includes(shortId),

  toggle: (shortId) =>
    set((s) => ({
      selected: s.selected.includes(shortId)
        ? s.selected.filter((id) => id !== shortId)
        : [...s.selected, shortId],
    })),

  selectOne: (shortId, index) =>
    set((s) =>
      s.selected.length === 1 && s.selected[0] === shortId
        ? { selected: [], anchorIndex: null }
        : { selected: [shortId], anchorIndex: index },
    ),

  selectRange: (index, orderedIds) => {
    const { anchorIndex, selected } = get();
    const anchor = anchorIndex ?? index;
    const from = Math.min(anchor, index);
    const to = Math.max(anchor, index);
    const rangeIds = orderedIds.slice(from, to + 1);
    // 合并（保留原有顺序，追加新出现的区间项）。
    const merged = [...selected];
    for (const id of rangeIds) {
      if (!merged.includes(id)) merged.push(id);
    }
    set({ selected: merged });
  },

  addOrRemove: (shortId, index) => {
    const { selected } = get();
    set({
      selected: selected.includes(shortId)
        ? selected.filter((id) => id !== shortId)
        : [...selected, shortId],
      anchorIndex: index,
    });
  },

  removeMany: (shortIds) =>
    set((s) => ({
      selected: s.selected.filter((id) => !shortIds.includes(id)),
    })),

  clear: () => set({ selected: [], anchorIndex: null }),
}));
