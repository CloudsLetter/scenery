
import {
  Album,
  HardDrive,
  Image as ImageIcon,
  KeyRound,
  LogOut,
  Menu,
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
  X,
} from "lucide-react";
import { useLocation, useNavigate } from "react-router-dom";
import { useEffect, useState } from "react";
import { isUnauthorized, useSession } from "@/lib/api/use-session";
import { formatBytes, quotaPercent } from "@/lib/format";
import { t } from "@/lib/i18n/messages";
import { cn } from "@/lib/utils";
import { Kbd } from "@/components/ui/kbd";
import { Skeleton } from "@/components/ui/skeleton";
import { useTheme } from "@/lib/theme/provider";
import { UploadDropzone } from "@/features/upload/dropzone";
import { UploadQueuePanel } from "@/features/upload/panel";

interface NavItem {
  href: string;
  label: string;
  icon: React.ReactNode;
}

const MAIN_NAV: NavItem[] = [
  { href: "/gallery", label: t("nav.gallery"), icon: <ImageIcon size={16} strokeWidth={1.65} /> },
  { href: "/albums", label: t("nav.albums"), icon: <Album size={16} strokeWidth={1.65} /> },
  { href: "/trash", label: t("nav.trash"), icon: <Trash2 size={16} strokeWidth={1.65} /> },
  { href: "/tokens", label: t("nav.tokens"), icon: <KeyRound size={16} strokeWidth={1.65} /> },
  { href: "/settings", label: t("nav.settings"), icon: <Settings size={16} strokeWidth={1.65} /> },
];

const ADMIN_NAV: NavItem[] = [
  { href: "/admin/users", label: t("nav.users"), icon: <User size={16} strokeWidth={1.65} /> },
  { href: "/admin/groups", label: t("nav.groups"), icon: <UsersRound size={16} strokeWidth={1.65} /> },
  { href: "/admin/sso", label: t("nav.sso"), icon: <ShieldCheck size={16} strokeWidth={1.65} /> },
  { href: "/admin/storage", label: t("nav.storage"), icon: <HardDrive size={16} strokeWidth={1.65} /> },
  { href: "/admin/settings", label: t("nav.systemSettings"), icon: <SlidersHorizontal size={16} strokeWidth={1.65} /> },
  { href: "/admin/audit-logs", label: t("nav.auditLogs"), icon: <ScrollText size={16} strokeWidth={1.65} /> },
];

function NavLink({
  item,
  onNavigate,
}: {
  item: NavItem;
  onNavigate?: () => void;
}) {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const active =
    pathname === item.href || pathname.startsWith(`${item.href}/`);
  return (
    <button
      onClick={() => {
        navigate(item.href);
        onNavigate?.();
      }}
      className={cn(
        "flex w-full items-center gap-2.5 rounded-sm px-2 py-1.5 text-base transition-colors duration-150",
        active
          ? "bg-surface-subtle font-medium text-fg"
          : "text-fg-secondary hover:bg-surface-subtle hover:text-fg",
        "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
      )}
    >
      <span className="shrink-0">{item.icon}</span>
      <span className="truncate">{item.label}</span>
    </button>
  );
}

function QuotaMeter({ used, quota }: { used: number; quota: number }) {
  const percent = quotaPercent(used, quota);
  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex items-center justify-between text-xs">
        <span className="text-fg-secondary">
          {quota < 0
            ? t("settings.quotaUnlimited", { used: formatBytes(used) })
            : t("settings.quotaUsed", {
                used: formatBytes(used),
                total: formatBytes(quota),
              })}
        </span>
        {percent != null && (
          <span className="font-mono text-fg-secondary">
            {percent.toFixed(0)}%
          </span>
        )}
      </div>
      <div className="h-1 w-full overflow-hidden rounded-full bg-surface-subtle">
        <div
          className={cn(
            "h-full transition-[width] duration-200",
            percent != null && percent >= 90 ? "bg-danger" : "bg-accent",
          )}
          style={{ width: percent == null ? "100%" : `${Math.min(100, percent)}%` }}
          title={percent == null ? t("common.unlimited") : undefined}
        />
      </div>
    </div>
  );
}

function SidebarContent({
  onNavigate,
}: {
  onNavigate?: () => void;
}) {
  const { user, isAdmin, logout } = useSession();

  return (
    <div className="flex h-full flex-col">
      <div className="flex h-12 shrink-0 items-center px-4">
        <span className="text-lg font-semibold tracking-tight text-fg">
          Scenery
        </span>
      </div>

      <nav className="flex flex-1 flex-col gap-0.5 overflow-y-auto scroll-slim px-2 py-2">
        {MAIN_NAV.map((item) => (
          <NavLink key={item.href} item={item} onNavigate={onNavigate} />
        ))}
        {isAdmin && (
          <>
            <p className="mt-4 px-2 pb-1 text-xs font-medium text-fg-secondary">
              {t("nav.admin")}
            </p>
            {ADMIN_NAV.map((item) => (
              <NavLink key={item.href} item={item} onNavigate={onNavigate} />
            ))}
          </>
        )}
      </nav>

      {/* 底部用户区：无头像首字母 + 配额。 */}
      <div className="shrink-0 border-t border-border p-3">
        <div className="flex items-center gap-2.5">
          <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-sm bg-surface-subtle text-sm font-semibold text-fg">
            {(user?.username ?? "?").slice(0, 1).toUpperCase()}
          </span>
          <div className="min-w-0 flex-1">
            <p className="truncate text-sm font-medium text-fg">
              {user?.username ?? "…"}
            </p>
            <p className="text-xs text-fg-secondary">
              {user?.role === "admin" ? t("role.admin") : t("role.member")}
            </p>
          </div>
          <button
            onClick={() => void logout()}
            aria-label={t("nav.logout")}
            title={t("nav.logout")}
            className="rounded-sm p-1.5 text-fg-secondary transition-colors duration-150 hover:bg-surface-subtle hover:text-fg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
          >
            <LogOut size={16} strokeWidth={1.65} />
          </button>
        </div>
        {user && (
          <div className="mt-3">
            <QuotaMeter used={user.used_bytes} quota={user.quota_bytes} />
          </div>
        )}
      </div>
    </div>
  );
}

/**
 * 工作台骨架：220px 极窄无框侧栏 + 顶部 48px 工具条。
 * 390px 视口下侧栏收敛为抽屉；全页拖拽与 Ctrl+V 上传全局生效。
 */
export function WorkspaceShell({ children }: { children: React.ReactNode }) {
  const { isLoading, isFetching, isError, error, user } = useSession();
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const { setPreference, resolved } = useTheme();
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [searchValue, setSearchValue] = useState("");

  // 仅在请求静止（非 fetching）且确认 401 时跳转，避免登录后旧缓存 401
  // 或正在重取的瞬间把用户弹回 /login。
  const authLost = isError && !isFetching && isUnauthorized(error);

  useEffect(() => {
    if (authLost) {
      navigate("/login", { replace: true });
    }
  }, [authLost, navigate]);

  // 路由变化时收起抽屉（渲染期状态调整）。
  const [lastPathname, setLastPathname] = useState(pathname);
  if (lastPathname !== pathname) {
    setLastPathname(pathname);
    setDrawerOpen(false);
  }

  // 会话未就绪：骨架占位，避免闪烁与错误渲染。
  if (isLoading || authLost || !user) {
    return (
      <div className="flex min-h-screen bg-bg">
        <div className="hidden w-[220px] shrink-0 border-r border-border bg-surface p-4 md:flex md:flex-col md:gap-3">
          <Skeleton className="h-6 w-24" />
          <Skeleton className="h-8 w-full" />
          <Skeleton className="h-8 w-full" />
          <Skeleton className="h-8 w-3/4" />
          <Skeleton className="mt-auto h-16 w-full" />
        </div>
        <div className="flex flex-1 flex-col">
          <div className="flex h-12 items-center gap-3 border-b border-border px-4">
            <Skeleton className="h-7 w-64" />
          </div>
          <div className="flex-1 p-6">
            <Skeleton className="h-full w-full rounded-md" />
          </div>
        </div>
      </div>
    );
  }

  const onSearchSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    const q = searchValue.trim();
    navigate(q ? `/gallery?q=${encodeURIComponent(q)}` : "/gallery");
  };

  return (
    <div className="flex min-h-screen bg-bg">
      {/* 桌面侧栏（≥ md）：220px 无框。 */}
      <aside className="hidden w-[220px] shrink-0 border-r border-border bg-surface md:block">
        <SidebarContent />
      </aside>

      {/* 移动端抽屉。 */}
      {drawerOpen && (
        <div className="fixed inset-0 z-50 md:hidden">
          <div
            className="absolute inset-0 bg-black/40"
            onClick={() => setDrawerOpen(false)}
          />
          <div className="absolute left-0 top-0 h-full w-[240px] max-w-[80vw] border-r border-border bg-surface pop-panel">
            <div className="flex h-full flex-col">
              <div className="flex h-12 shrink-0 items-center justify-between px-4">
                <span className="text-lg font-semibold text-fg">Scenery</span>
                <button
                  onClick={() => setDrawerOpen(false)}
                  aria-label={t("common.close")}
                  className="rounded-sm p-1 text-fg-secondary hover:bg-surface-subtle hover:text-fg"
                >
                  <X size={20} strokeWidth={1.65} />
                </button>
              </div>
              <div className="flex min-h-0 flex-1 flex-col">
                <SidebarContent onNavigate={() => setDrawerOpen(false)} />
              </div>
            </div>
          </div>
        </div>
      )}

      <div className="flex min-w-0 flex-1 flex-col">
        {/* 顶部 48px 工具条。 */}
        <header className="flex h-12 shrink-0 items-center gap-2 border-b border-border bg-bg px-3 md:px-4">
          <button
            onClick={() => setDrawerOpen(true)}
            aria-label={t("nav.menu")}
            className="rounded-sm p-1.5 text-fg-secondary transition-colors duration-150 hover:bg-surface-subtle hover:text-fg md:hidden"
          >
            <Menu size={20} strokeWidth={1.65} />
          </button>

          <form onSubmit={onSearchSubmit} className="min-w-0 flex-1 max-w-md">
            <div className="relative">
              <Search
                size={16}
                strokeWidth={1.65}
                className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-fg-secondary"
              />
              <input
                value={searchValue}
                onChange={(e) => setSearchValue(e.target.value)}
                placeholder={t("nav.searchPlaceholder")}
                className="h-8 w-full rounded-sm border border-border bg-surface pl-8 pr-3 text-base text-fg transition-colors duration-150 placeholder:text-fg-secondary/60 hover:border-fg-secondary/40 focus:border-accent focus:outline-2 focus:outline-offset-2 focus:outline-accent/30"
              />
            </div>
          </form>

          <div className="flex-1" />

          {/* ⌘K 提示按钮。 */}
          <button
            onClick={() => window.dispatchEvent(new CustomEvent("scenery:cmdk"))}
            className="hidden items-center gap-1.5 rounded-sm border border-border bg-surface px-2 py-1 text-xs text-fg-secondary transition-colors duration-150 hover:bg-surface-subtle sm:flex"
            aria-label={t("cmdk.open")}
          >
            <Kbd>⌘</Kbd>
            <Kbd>K</Kbd>
          </button>

          {/* 主题轮换。 */}
          <button
            onClick={() => setPreference(resolved === "dark" ? "light" : "dark")}
            aria-label={t("theme.toggle")}
            title={t("theme.toggle")}
            className="rounded-sm p-1.5 text-fg-secondary transition-colors duration-150 hover:bg-surface-subtle hover:text-fg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
          >
            {resolved === "dark" ? (
              <Sun size={16} strokeWidth={1.65} />
            ) : (
              <Moon size={16} strokeWidth={1.65} />
            )}
          </button>
        </header>

        <main className="min-w-0 flex-1">{children}</main>
      </div>

      {/* 全页拖拽 + 剪贴板上传 + 队列浮窗。 */}
      <UploadDropzone />
      <UploadQueuePanel />
    </div>
  );
}
