
import { useQuery } from "@tanstack/react-query";
import {
  Album,
  ArrowRight,
  HardDrive,
  Image as ImageIcon,
  KeyRound,
  Loader2,
  Moon,
  ScrollText,
  Search,
  Settings,
  ShieldCheck,
  SlidersHorizontal,
  Sun,
  Trash2,
  User,
  UsersRound,
} from "lucide-react";
import { useLocation, useNavigate } from "react-router-dom";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import * as api from "@/lib/api/client";
import { isProtectedPathname, useSession } from "@/lib/api/use-session";
import { pickThumbUrl } from "@/lib/format";
import { registerHotkey } from "@/lib/hotkeys";
import { t } from "@/lib/i18n/messages";
import { useTheme } from "@/lib/theme/provider";
import { cn } from "@/lib/utils";
import { Kbd } from "@/components/ui/kbd";
import { Skeleton } from "@/components/ui/skeleton";

/**
 * ⌘K / Ctrl+K 命令面板（自研轻量实现：浮层 + 过滤列表，不引入 cmdk 包）。
 * 键盘 ↑↓ 选择、Enter 执行、Esc 关闭；列表滚动跟随焦点。
 */

interface Command {
  id: string;
  group: string;
  label: string;
  hint?: string;
  icon: React.ReactNode;
  thumb?: string;
  run: () => void;
}

export function CommandPalette() {
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const { user, isAdmin } = useSession({
    enabled: isProtectedPathname(pathname),
  });
  const { resolved, setPreference } = useTheme();

  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLDivElement>(null);

  // ⌘K / Ctrl+K 全局开关（输入框内同样生效）；顶栏提示按钮通过
  // 自定义事件触发同一入口。
  useEffect(() => {
    const open = () => {
      setQuery("");
      setActive(0);
      setOpen(true);
      requestAnimationFrame(() => inputRef.current?.focus());
    };
    const toggle = () => {
      setOpen((v) => {
        if (!v) {
          setQuery("");
          setActive(0);
          requestAnimationFrame(() => inputRef.current?.focus());
        }
        return !v;
      });
    };
    const disposers = [
      registerHotkey("cmdk-open", { code: "KeyK", meta: true }, toggle),
    ];
    window.addEventListener("scenery:cmdk", open);
    disposers.push(() => window.removeEventListener("scenery:cmdk", open));
    return () => {
      for (const dispose of disposers) dispose();
    };
  }, []);

  const trimmed = query.trim();

  // 输入即检索图片（登录态下；未登录静默跳过）。
  const imageSearch = useQuery({
    queryKey: ["cmdk-images", trimmed],
    queryFn: () => api.listImages({ q: trimmed, limit: 6 }),
    enabled: open && trimmed.length > 0 && !!user,
    staleTime: 10_000,
    retry: false,
  });

  // 相册检索（登录态；输入即按名称过滤）。
  const albumSearch = useQuery({
    queryKey: ["cmdk-albums"],
    queryFn: () => api.listAlbums(),
    enabled: open && !!user,
    staleTime: 30_000,
    retry: false,
  });

  const commands = useMemo<Command[]>(() => {
    const items: Command[] = [];
    if (user) {
      items.push(
        { id: "nav:gallery", group: t("cmdk.groupNavigate"), label: t("nav.gallery"), icon: <ImageIcon size={16} strokeWidth={1.65} />, run: () => navigate("/gallery") },
        { id: "nav:albums", group: t("cmdk.groupNavigate"), label: t("nav.albums"), icon: <Album size={16} strokeWidth={1.65} />, run: () => navigate("/albums") },
        { id: "nav:trash", group: t("cmdk.groupNavigate"), label: t("nav.trash"), icon: <Trash2 size={16} strokeWidth={1.65} />, run: () => navigate("/trash") },
        { id: "nav:tokens", group: t("cmdk.groupNavigate"), label: t("nav.tokens"), icon: <KeyRound size={16} strokeWidth={1.65} />, run: () => navigate("/tokens") },
        { id: "nav:settings", group: t("cmdk.groupNavigate"), label: t("nav.settings"), icon: <Settings size={16} strokeWidth={1.65} />, run: () => navigate("/settings") },
      );
    }

    if (isAdmin) {
      items.push(
        { id: "nav:admin-users", group: t("cmdk.groupNavigate"), label: t("nav.users"), icon: <User size={16} strokeWidth={1.65} />, run: () => navigate("/admin/users") },
        { id: "nav:admin-groups", group: t("cmdk.groupNavigate"), label: t("nav.groups"), icon: <UsersRound size={16} strokeWidth={1.65} />, run: () => navigate("/admin/groups") },
        { id: "nav:admin-sso", group: t("cmdk.groupNavigate"), label: t("nav.sso"), icon: <ShieldCheck size={16} strokeWidth={1.65} />, run: () => navigate("/admin/sso") },
        { id: "nav:admin-storage", group: t("cmdk.groupNavigate"), label: t("nav.storage"), icon: <HardDrive size={16} strokeWidth={1.65} />, run: () => navigate("/admin/storage") },
        { id: "nav:admin-settings", group: t("cmdk.groupNavigate"), label: t("nav.systemSettings"), icon: <SlidersHorizontal size={16} strokeWidth={1.65} />, run: () => navigate("/admin/settings") },
        { id: "nav:admin-audit", group: t("cmdk.groupNavigate"), label: t("nav.auditLogs"), icon: <ScrollText size={16} strokeWidth={1.65} />, run: () => navigate("/admin/audit-logs") },
      );
    }

    items.push({
      id: "action:theme",
      group: t("cmdk.groupActions"),
      label: t("cmdk.toggleTheme"),
      icon: resolved === "dark" ? <Sun size={16} strokeWidth={1.65} /> : <Moon size={16} strokeWidth={1.65} />,
      run: () => setPreference(resolved === "dark" ? "light" : "dark"),
    });

    if (user) {
      items.push({
        id: "action:new-token",
        group: t("cmdk.groupActions"),
        label: t("cmdk.newToken"),
        icon: <KeyRound size={16} strokeWidth={1.65} />,
        run: () => navigate("/tokens?create=1"),
      });
    }

    for (const album of albumSearch.data?.data ?? []) {
      items.push({
        id: `album:${album.short_id}`,
        group: t("cmdk.groupAlbums"),
        label: album.name,
        hint: album.short_id,
        icon: <Album size={16} strokeWidth={1.65} />,
        run: () => navigate(`/albums/${album.short_id}`),
      });
    }

    for (const img of imageSearch.data?.data ?? []) {
      items.push({
        id: `image:${img.short_id}`,
        group: t("cmdk.groupImages"),
        label: img.title || img.original_filename,
        hint: img.short_id,
        icon: <ImageIcon size={16} strokeWidth={1.65} />,
        thumb: pickThumbUrl(img.variants),
        run: () => navigate(`/image/${img.short_id}`),
      });
    }

    return items;
  }, [navigate, isAdmin, resolved, setPreference, user, imageSearch.data, albumSearch.data]);

  // 文本过滤：命令按标签匹配；图片结果已经 API 过滤。
  const filtered = useMemo(() => {
    if (!trimmed) {
      return commands.filter(
        (c) => !c.id.startsWith("image:") && !c.id.startsWith("album:"),
      );
    }
    const lower = trimmed.toLowerCase();
    return commands.filter(
      (c) =>
        c.id.startsWith("image:") ||
        c.label.toLowerCase().includes(lower) ||
        (c.hint?.toLowerCase().includes(lower) ?? false),
    );
  }, [commands, trimmed]);

  // 输入变化时重置选中项（渲染期状态调整，规避 effect 级联）。
  const [lastQuery, setLastQuery] = useState(trimmed);
  if (lastQuery !== trimmed) {
    setLastQuery(trimmed);
    setActive(0);
  }

  // 列表收缩时夹紧活动索引。
  const activeIndex = Math.min(active, Math.max(0, filtered.length - 1));

  const runCommand = useCallback((cmd: Command) => {
    setOpen(false);
    cmd.run();
  }, []);

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setActive(Math.min(activeIndex + 1, filtered.length - 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setActive(Math.max(activeIndex - 1, 0));
    } else if (e.key === "Enter") {
      e.preventDefault();
      const cmd = filtered[activeIndex];
      if (cmd) runCommand(cmd);
    } else if (e.key === "Escape") {
      e.stopPropagation();
      setOpen(false);
    }
  };

  // 活动项滚动进可视区。
  useEffect(() => {
    listRef.current
      ?.querySelector<HTMLElement>(`[data-index="${activeIndex}"]`)
      ?.scrollIntoView({ block: "nearest" });
  }, [activeIndex]);

  if (!open) return null;

  let lastGroup = "";

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/42 pt-[12vh]"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) setOpen(false);
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={t("cmdk.open")}
        onKeyDown={onKeyDown}
        className="pop-panel fixed left-1/2 top-[12vh] z-50 w-[calc(100vw-2rem)] max-w-md -translate-x-1/2 overflow-hidden rounded-lg border border-border bg-surface shadow-overlay"
      >
        <div className="flex items-center gap-2 border-b border-border px-3">
          <Search size={16} strokeWidth={1.65} className="shrink-0 text-fg-secondary" />
          <input
            ref={inputRef}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t("cmdk.placeholder")}
            className="h-11 w-full bg-transparent text-base text-fg outline-none placeholder:text-fg-secondary/60"
          />
          <Kbd>Esc</Kbd>
        </div>
        <div ref={listRef} className="max-h-72 overflow-y-auto scroll-slim p-1">
          {filtered.length === 0 && !imageSearch.isFetching && (
            <p className="px-3 py-8 text-center text-sm text-fg-secondary">
              {t("cmdk.noResults")}
            </p>
          )}
          {filtered.map((cmd, i) => {
            const showGroup = cmd.group !== lastGroup;
            lastGroup = cmd.group;
            return (
              <div key={cmd.id}>
                {showGroup && (
                  <p className="px-2 pb-1 pt-2 text-xs font-medium text-fg-secondary">
                    {cmd.group}
                  </p>
                )}
                <button
                  data-index={i}
                  onMouseMove={() => setActive(i)}
                  onClick={() => runCommand(cmd)}
                  className={cn(
                    "flex w-full items-center gap-2.5 rounded-sm px-2 py-2 text-left text-base text-fg transition-colors duration-120",
                    i === activeIndex && "bg-surface-subtle",
                  )}
                >
                  {cmd.thumb ? (
                    <img
                      src={cmd.thumb}
                      alt=""
                      className="h-6 w-6 shrink-0 rounded-[3px] object-cover"
                    />
                  ) : (
                    <span className="flex h-6 w-6 shrink-0 items-center justify-center text-fg-secondary">
                      {cmd.icon}
                    </span>
                  )}
                  <span className="min-w-0 flex-1 truncate">{cmd.label}</span>
                  {cmd.hint && (
                    <span className="font-mono text-xs text-fg-secondary">
                      {cmd.hint}
                    </span>
                  )}
                  {i === activeIndex && (
                    <ArrowRight size={16} strokeWidth={1.65} className="shrink-0 text-fg-secondary" />
                  )}
                </button>
              </div>
            );
          })}
          {imageSearch.isFetching && (
            <div className="flex items-center gap-2 px-2 py-2">
              <Skeleton className="h-6 w-6 rounded-[3px]" />
              <Skeleton className="h-4 w-32" />
            </div>
          )}
        </div>
        <div className="flex items-center justify-between border-t border-border px-3 py-1.5 text-xs text-fg-secondary">
          <span className="flex items-center gap-1.5">
            <Kbd>↑</Kbd>
            <Kbd>↓</Kbd>
            <span>{t("common.actions")}</span>
            <Kbd>Enter</Kbd>
          </span>
          <span className="hidden items-center gap-1.5 sm:flex">
            {imageSearch.isFetching ? (
              <Loader2 size={12} strokeWidth={1.65} className="animate-spin" />
            ) : null}
            {t("cmdk.uploadHint")}
          </span>
        </div>
      </div>
    </div>
  );
}
