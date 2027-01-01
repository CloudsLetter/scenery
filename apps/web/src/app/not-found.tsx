import { Link } from "react-router-dom";
import { t } from "@/lib/i18n/messages";

/** SPA 404 页：未知路径由路由星号兜底，不再需要静态 404.html。 */
export default function NotFoundPage() {
  return (
    <main className="flex min-h-screen items-center justify-center bg-bg px-4">
      <div className="flex max-w-sm flex-col items-center gap-3 text-center">
        <p className="font-mono text-xs text-fg-secondary">404</p>
        <h1 className="text-2xl font-semibold text-fg">
          {t("notFound.title")}
        </h1>
        <p className="text-sm text-fg-secondary">{t("notFound.desc")}</p>
        <Link
          to="/"
          className="mt-2 inline-flex h-8 items-center rounded-sm bg-primary px-3 text-sm font-medium text-primary-fg transition-opacity duration-150 hover:opacity-90"
        >
          {t("notFound.backHome")}
        </Link>
      </div>
    </main>
  );
}
