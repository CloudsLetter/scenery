import { create } from "zustand";
import {
  clearCsrfToken,
  getCsrfToken,
  handleAuthFailure,
} from "@/lib/api/client";
import { messageForCode } from "@/lib/api/errors";
import { queryClient } from "@/lib/query-client";
import { t } from "@/lib/i18n/messages";
import { toast } from "@/components/ui/toast";

/**
 * 并发上传队列（Zustand）：全页拖拽 / Ctrl+V 共用。
 * - 并发上限 3；
 * - XHR 上传以获得单文件进度；
 * - 成功后失效图库 / 回收站 / 会话（配额）相关查询；
 * - 失败可重试；错误信封 → 中文提示。
 */

export type UploadStatus = "queued" | "uploading" | "done" | "error";

export interface UploadItem {
  id: string;
  file: File;
  status: UploadStatus;
  /** 0–100。 */
  progress: number;
  error?: string;
  shortId?: string;
}

interface UploadQueueState {
  items: UploadItem[];
  /** 并发槽位（防止 pump 重入）。 */
  activeCount: number;
  enqueue: (files: File[]) => void;
  retry: (id: string) => void;
  remove: (id: string) => void;
  clearFinished: () => void;
}

const MAX_CONCURRENCY = 3;
const xhrMap = new Map<string, XMLHttpRequest>();

function invalidateAfterUpload() {
  void queryClient.invalidateQueries({ queryKey: ["images"] });
  void queryClient.invalidateQueries({ queryKey: ["trash"] });
  void queryClient.invalidateQueries({ queryKey: ["albums"] });
  void queryClient.invalidateQueries({ queryKey: ["session"] });
}

function upload(item: UploadItem) {
  const { items } = useUploadQueue.getState();
  useUploadQueue.setState({
    items: items.map((it) =>
      it.id === item.id
        ? { ...it, status: "uploading", progress: 0, error: undefined }
        : it,
    ),
    activeCount: useUploadQueue.getState().activeCount + 1,
  });

  const form = new FormData();
  form.append("file", item.file, item.file.name);
  form.append("visibility", "public");

  const xhr = new XMLHttpRequest();
  xhrMap.set(item.id, xhr);
  xhr.open("POST", "/api/v1/images");

  const csrf = getCsrfToken();
  if (csrf) xhr.setRequestHeader("X-CSRF-Token", csrf);

  xhr.upload.onprogress = (e) => {
    if (!e.lengthComputable) return;
    const progress = Math.round((e.loaded / e.total) * 100);
    const cur = useUploadQueue.getState();
    useUploadQueue.setState({
      items: cur.items.map((it) =>
        it.id === item.id && it.status === "uploading"
          ? { ...it, progress }
          : it,
      ),
    });
  };

  xhr.onload = () => {
    xhrMap.delete(item.id);
    const cur = useUploadQueue.getState();
    const nextItems = cur.items.map((it) => {
      if (it.id !== item.id) return it;
      if (xhr.status >= 200 && xhr.status < 300) {
        try {
          const body = JSON.parse(xhr.responseText) as {
            data?: { short_id?: string };
          };
          return {
            ...it,
            status: "done" as const,
            progress: 100,
            shortId: body.data?.short_id,
          };
        } catch {
          return { ...it, status: "done" as const, progress: 100 };
        }
      }
      // 错误信封 → 中文提示。
      let code = "INTERNAL";
      let serverMessage = "";
      try {
        const body = JSON.parse(xhr.responseText) as {
          error?: { code?: string; message?: string };
        };
        code = body.error?.code ?? code;
        serverMessage = body.error?.message ?? "";
      } catch {
        // 非 JSON 错误体。
      }
      const message = serverMessage || messageForCode(code, xhr.status);
      if (xhr.status === 401 || code === "CSRF_FAILED") {
        clearCsrfToken();
        handleAuthFailure();
      }
      return { ...it, status: "error" as const, error: message };
    });
    useUploadQueue.setState({
      items: nextItems,
      activeCount: Math.max(0, cur.activeCount - 1),
    });
    pump();
    maybeAnnounceCompletion();
    if (xhr.status >= 200 && xhr.status < 300) invalidateAfterUpload();
  };

  xhr.onerror = () => {
    xhrMap.delete(item.id);
    const cur = useUploadQueue.getState();
    useUploadQueue.setState({
      items: cur.items.map((it) =>
        it.id === item.id
          ? { ...it, status: "error", error: t("error.network") }
          : it,
      ),
      activeCount: Math.max(0, cur.activeCount - 1),
    });
    pump();
    maybeAnnounceCompletion();
  };

  xhr.send(form);
}

function pump() {
  const state = useUploadQueue.getState();
  if (state.activeCount >= MAX_CONCURRENCY) return;
  const next = state.items.find((it) => it.status === "queued");
  if (!next) return;
  upload(next);
  // 并发槽位允许时继续取队。
  pump();
}

let announcedBatch = new Set<string>();

function maybeAnnounceCompletion() {
  const state = useUploadQueue.getState();
  const pending = state.items.filter(
    (it) => it.status === "queued" || it.status === "uploading",
  );
  if (pending.length > 0) {
    announcedBatch = new Set();
    return;
  }
  const failed = state.items.filter((it) => it.status === "error");
  const done = state.items.filter((it) => it.status === "done");
  const doneIds = done.map((d) => d.id);
  const newlyDone = doneIds.filter((id) => !announcedBatch.has(id));
  if (newlyDone.length === 0) return;
  for (const id of doneIds) announcedBatch.add(id);
  if (failed.length > 0) {
    toast.warning(t("upload.hasFailed", { n: failed.length }));
  } else if (done.length > 0) {
    toast.success(t("upload.allDone"), { duration: 2500 });
  }
}

export const useUploadQueue = create<UploadQueueState>((set, get) => ({
  items: [],
  activeCount: 0,

  enqueue: (files) => {
    const existing = get().items;
    const newItems: UploadItem[] = files.map((file) => ({
      id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
      file,
      status: "queued",
      progress: 0,
    }));
    set({ items: [...existing, ...newItems] });
    if (newItems.length > 0) {
      toast(t("upload.started"), { duration: 1800 });
    }
    pump();
  },

  retry: (id) => {
    const item = get().items.find((it) => it.id === id);
    if (!item || item.status === "uploading") return;
    set((s) => ({
      items: s.items.map((it) =>
        it.id === id
          ? { ...it, status: "queued" as const, progress: 0, error: undefined }
          : it,
      ),
    }));
    pump();
  },

  remove: (id) => {
    const xhr = xhrMap.get(id);
    if (xhr) {
      xhr.abort();
      xhrMap.delete(id);
      set((s) => ({ activeCount: Math.max(0, s.activeCount - 1) }));
    }
    set((s) => ({ items: s.items.filter((it) => it.id !== id) }));
  },

  clearFinished: () =>
    set((s) => ({
      items: s.items.filter(
        (it) => it.status === "queued" || it.status === "uploading" || it.status === "error",
      ),
    })),
}));

/** 队列非空即显示浮窗（全部完成后由面板计时自动清理）。 */
export function useUploadPanelVisible(): boolean {
  return useUploadQueue((s) => s.items.length > 0);
}
