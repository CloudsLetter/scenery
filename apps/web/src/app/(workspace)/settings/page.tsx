"use client";

import { useSession } from "@/lib/api/use-session";
import { formatBytes, quotaPercent } from "@/lib/format";
import { t } from "@/lib/i18n/messages";
import { useHydrated, useTheme } from "@/lib/theme/provider";
import { cn } from "@/lib/utils";
import { Skeleton } from "@/components/ui/skeleton";

/**
 * 个人设置：账户信息 / 配额 / 主题偏好 / 修改密码（P1）。
 */
export default function SettingsPage() {
  const { user, isLoading } = useSession();
  const { preference, setPreference } = useTheme();
  const hydrated = useHydrated();

  const percent = user ? quotaPercent(user.used_bytes, user.quota_bytes) : null;

  return (
    <div className="flex flex-col gap-6 p-4 md:p-6">
      <h1 className="text-xl font-semibold text-fg">{t("settings.title")}</h1>

      {/* 账户信息。 */}
      <section className="flex flex-col gap-3 rounded-md border border-border bg-surface p-4">
        <p className="text-sm font-medium text-fg">{t("settings.accountTitle")}</p>
        {isLoading || !user ? (
          <div className="flex flex-col gap-2">
            <Skeleton className="h-6 w-48" />
            <Skeleton className="h-6 w-64" />
          </div>
        ) : (
          <dl className="grid gap-2 sm:grid-cols-[8rem_1fr] sm:gap-x-4">
            <dt className="text-sm text-fg-secondary">{t("settings.usernameLabel")}</dt>
            <dd className="text-sm font-medium text-fg">{user.username}</dd>
            <dt className="text-sm text-fg-secondary">{t("settings.emailLabel")}</dt>
            <dd className="break-all font-mono text-sm text-fg">{user.email}</dd>
            <dt className="text-sm text-fg-secondary">{t("settings.roleLabel")}</dt>
            <dd className="text-sm text-fg">
              {user.role === "admin" ? t("settings.roleAdmin") : t("settings.roleMember")}
            </dd>
          </dl>
        )}
      </section>

      {/* 存储配额。 */}
      <section className="flex flex-col gap-3 rounded-md border border-border bg-surface p-4">
        <p className="text-sm font-medium text-fg">{t("settings.quotaTitle")}</p>
        {user && (
          <>
            <div className="flex items-center justify-between text-sm">
              <span className="text-fg-secondary">
                {user.quota_bytes < 0
                  ? t("settings.quotaUnlimited", { used: formatBytes(user.used_bytes) })
                  : t("settings.quotaUsed", {
                      used: formatBytes(user.used_bytes),
                      total: formatBytes(user.quota_bytes),
                    })}
              </span>
              {percent != null && (
                <span className="font-mono text-fg-secondary">
                  {percent.toFixed(1)}%
                </span>
              )}
            </div>
            <div className="h-1.5 w-full overflow-hidden rounded-full bg-surface-subtle">
              <div
                className={cn(
                  "h-full transition-[width] duration-200",
                  percent != null && percent >= 90 ? "bg-danger" : "bg-accent",
                )}
                style={{ width: percent == null ? "100%" : `${Math.min(100, percent)}%` }}
              />
            </div>
          </>
        )}
      </section>

      {/* 主题偏好。 */}
      <section className="flex flex-col gap-3 rounded-md border border-border bg-surface p-4">
        <p className="text-sm font-medium text-fg">{t("settings.themeTitle")}</p>
        <div className="flex flex-wrap gap-2">
          {(["light", "dark", "system"] as const).map((mode) => (
            <button
              key={mode}
              onClick={() => setPreference(mode)}
              disabled={!hydrated}
              className={cn(
                "rounded-sm border px-3 py-1.5 text-sm transition-colors duration-150",
                hydrated && preference === mode
                  ? "border-accent bg-accent-subtle font-medium text-fg"
                  : "border-border bg-surface text-fg-secondary hover:bg-surface-subtle hover:text-fg",
              )}
            >
              {mode === "light"
                ? t("theme.light")
                : mode === "dark"
                  ? t("theme.dark")
                  : t("theme.system")}
            </button>
          ))}
        </div>
      </section>

      {/* 修改密码（P1）。 */}
      <section className="flex items-center justify-between gap-3 rounded-md border border-dashed border-border bg-surface p-4">
        <div>
          <p className="text-sm font-medium text-fg">{t("settings.passwordTitle")}</p>
          <p className="text-xs text-fg-secondary">{t("settings.passwordP1")}</p>
        </div>
        <span className="rounded-sm border border-border px-2 py-0.5 font-mono text-xs text-fg-secondary">
          P1
        </span>
      </section>
    </div>
  );
}
