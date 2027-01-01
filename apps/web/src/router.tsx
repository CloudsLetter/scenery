import {
  lazy,
  Suspense,
  useEffect,
  type ComponentType,
  type ReactNode,
} from "react";
import { Outlet, Route, Routes, useNavigate } from "react-router-dom";
import { WorkspaceShell } from "@/components/workspace/shell";
import { GallerySkeleton, InspectorSkeleton, TableSkeleton } from "@/components/ui/skeleton";
import { isUnauthorized, useSession } from "@/lib/api/use-session";
import { t } from "@/lib/i18n/messages";

/** Route-level code splitting: every page is its own lazy chunk. */
const HomePage = lazy(() => import("./app/(public)/page"));
const LoginPage = lazy(() => import("./app/(auth)/login/page"));
const SetupPage = lazy(() => import("./app/(auth)/setup/page"));
const GalleryPage = lazy(() => import("./app/(workspace)/gallery/page"));
const ImageDetailPage = lazy(() =>
  import("./app/(workspace)/image/[shortId]/page"),
);
const AlbumsPage = lazy(() => import("./app/(workspace)/albums/page"));
const AlbumDetailPage = lazy(() =>
  import("./app/(workspace)/albums/[shortId]/page"),
);
const TrashPage = lazy(() => import("./app/(workspace)/trash/page"));
const TokensPage = lazy(() => import("./app/(workspace)/tokens/page"));
const SettingsPage = lazy(() => import("./app/(workspace)/settings/page"));
const AdminUsersPage = lazy(() => import("./app/(admin)/admin/users/page"));
const AdminGroupsPage = lazy(() => import("./app/(admin)/admin/groups/page"));
const AdminSsoPage = lazy(() => import("./app/(admin)/admin/sso/page"));
const AdminStoragePage = lazy(() => import("./app/(admin)/admin/storage/page"));
const AdminSettingsPage = lazy(() => import("./app/(admin)/admin/settings/page"));
const AdminAuditLogsPage = lazy(() => import("./app/(admin)/admin/audit-logs/page"));
const SharePage = lazy(() => import("./app/(public)/s/[code]/page"));
const NotFoundPage = lazy(() => import("./app/not-found"));

// Dev-only component showcase; the production build drops this branch.
const StylePage = import.meta.env.DEV
  ? lazy(() => import("./app/(dev)/style/page"))
  : null;

function WorkspaceFallback({ children }: { children: ReactNode }) {
  return <div className="p-4 md:p-6">{children}</div>;
}

function FullPageFallback() {
  return (
    <div className="flex min-h-screen items-center justify-center bg-bg">
      <p className="text-sm text-fg-secondary">{t("state.loading")}</p>
    </div>
  );
}

function WorkspaceLayout() {
  return (
    <WorkspaceShell>
      <Outlet />
    </WorkspaceShell>
  );
}

/**
 * 管理端守卫：复用工作台骨架，非 admin 角色回退图库。
 * 仅在请求静止（非 fetching）且确认 401 时跳登录，避免登录后旧缓存 401
 * 或正在重取的瞬间把用户弹回 /login。
 */
function AdminGuard() {
  const { isLoading, isFetching, isError, error, user, isAdmin } = useSession();
  const navigate = useNavigate();
  const authLost = isError && !isFetching && isUnauthorized(error);

  useEffect(() => {
    if (authLost) {
      navigate("/login", { replace: true });
    } else if (!isLoading && !authLost && user && !isAdmin) {
      navigate("/gallery", { replace: true });
    }
  }, [authLost, isLoading, user, isAdmin, navigate]);

  if (isLoading || authLost || !user || !isAdmin) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-bg">
        <p className="text-sm text-fg-secondary">{t("state.loading")}</p>
      </div>
    );
  }

  return (
    <WorkspaceShell>
      <Outlet />
    </WorkspaceShell>
  );
}

function routeElement(
  Component: ComponentType,
  fallback: ReactNode = <FullPageFallback />,
) {
  return (
    <Suspense fallback={fallback}>
      <Component />
    </Suspense>
  );
}

const workspaceFallback = (
  <WorkspaceFallback>
    <GallerySkeleton count={12} />
  </WorkspaceFallback>
);

const detailFallback = (
  <WorkspaceFallback>
    <InspectorSkeleton />
  </WorkspaceFallback>
);

const tableFallback = (
  <WorkspaceFallback>
    <TableSkeleton rows={6} cols={4} />
  </WorkspaceFallback>
);

/** 路由表：BrowserRouter 下由 main.tsx 挂载。 */
export function AppRoutes() {
  return (
    <Routes>
      <Route path="/" element={routeElement(HomePage)} />
      <Route path="/login" element={routeElement(LoginPage)} />
      <Route path="/setup" element={routeElement(SetupPage)} />
      <Route path="/s/:code" element={routeElement(SharePage)} />
      {StylePage && (
        <Route path="/style" element={routeElement(StylePage)} />
      )}

      <Route element={<WorkspaceLayout />}>
        <Route path="/gallery" element={routeElement(GalleryPage, workspaceFallback)} />
        <Route path="/image/:shortId" element={routeElement(ImageDetailPage, detailFallback)} />
        <Route path="/albums" element={routeElement(AlbumsPage, tableFallback)} />
        <Route path="/albums/:shortId" element={routeElement(AlbumDetailPage, detailFallback)} />
        <Route path="/trash" element={routeElement(TrashPage, workspaceFallback)} />
        <Route path="/tokens" element={routeElement(TokensPage, tableFallback)} />
        <Route path="/settings" element={routeElement(SettingsPage)} />
      </Route>

      <Route path="/admin" element={<AdminGuard />}>
        <Route path="/admin/users" element={routeElement(AdminUsersPage, tableFallback)} />
        <Route path="/admin/groups" element={routeElement(AdminGroupsPage, tableFallback)} />
        <Route path="/admin/sso" element={routeElement(AdminSsoPage)} />
        <Route path="/admin/storage" element={routeElement(AdminStoragePage, tableFallback)} />
        <Route path="/admin/settings" element={routeElement(AdminSettingsPage)} />
        <Route path="/admin/audit-logs" element={routeElement(AdminAuditLogsPage, tableFallback)} />
      </Route>

      <Route path="*" element={routeElement(NotFoundPage)} />
    </Routes>
  );
}

