
import { Loader2 } from "lucide-react";
import { useNavigate } from "react-router-dom";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { ErrorState } from "@/components/ui/error-state";
import { Input } from "@/components/ui/input";
import * as api from "@/lib/api/client";
import { ApiError } from "@/lib/api/errors";
import { t } from "@/lib/i18n/messages";

/**
 * 首次运行初始化向导：bootstrap 显示已完成则直接跳登录。
 */
export default function SetupPage() {
  const navigate = useNavigate();
  const [checking, setChecking] = useState(true);
  const [bootstrapError, setBootstrapError] = useState<unknown>(null);
  const [completed, setCompleted] = useState(false);

  const [siteName, setSiteName] = useState("");
  const [username, setUsername] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [fieldError, setFieldError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [serverError, setServerError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    api
      .getBootstrap()
      .then((b) => {
        if (cancelled) return;
        if (b.setup_completed) {
          navigate("/login", { replace: true });
          return;
        }
        setSiteName(b.site_name ?? "Scenery");
        setChecking(false);
      })
      .catch((err) => {
        if (!cancelled) setBootstrapError(err);
      });
    return () => {
      cancelled = true;
    };
  }, [navigate]);

  const onSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setServerError(null);
    setFieldError(null);
    if (username.trim().length < 3) {
      setFieldError(t("common.required"));
      return;
    }
    if (!email.includes("@")) {
      setFieldError(t("common.required"));
      return;
    }
    if (password.length < 10) {
      setFieldError(t("register.passwordHint"));
      return;
    }
    setSubmitting(true);
    try {
      await api.setup({
        username: username.trim(),
        email: email.trim(),
        password,
        site_name: siteName.trim() || undefined,
      });
      setCompleted(true);
      navigate("/login", { replace: true });
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.code === "SETUP_COMPLETED") {
          navigate("/login", { replace: true });
          return;
        }
        setServerError(err.message);
      } else {
        setServerError(t("error.unknown"));
      }
    } finally {
      setSubmitting(false);
    }
  };

  if (bootstrapError) {
    return (
      <main className="flex min-h-screen items-center justify-center bg-bg px-4">
        <div className="w-full max-w-sm">
          <ErrorState error={bootstrapError} onRetry={() => location.reload()} />
        </div>
      </main>
    );
  }

  return (
    <main className="flex min-h-screen items-center justify-center bg-bg px-4">
      <div className="w-full max-w-sm">
        <div className="mb-8 flex flex-col gap-1.5">
          <p className="text-sm font-medium text-fg-secondary">
            {t("common.appName")}
          </p>
          <h1 className="text-2xl font-semibold text-fg">
            {t("setup.title")}
          </h1>
          <p className="text-sm text-fg-secondary">{t("setup.subtitle")}</p>
        </div>

        {checking || completed ? (
          <div className="flex items-center gap-2 text-sm text-fg-secondary">
            <Loader2 size={16} strokeWidth={1.65} className="animate-spin" />
            {completed ? t("setup.success") : t("state.loading")}
          </div>
        ) : (
          <form onSubmit={onSubmit} className="flex flex-col gap-3" noValidate>
            <div className="flex flex-col gap-1.5">
              <label htmlFor="site-name" className="text-sm font-medium text-fg">
                {t("setup.siteName")}
                <span className="ml-1 font-normal text-fg-secondary">
                  {t("common.optional")}
                </span>
              </label>
              <Input
                id="site-name"
                value={siteName}
                onChange={(e) => setSiteName(e.target.value)}
                placeholder={t("setup.siteNamePlaceholder")}
                maxLength={64}
                autoComplete="off"
              />
            </div>

            <div className="flex flex-col gap-1.5">
              <label htmlFor="username" className="text-sm font-medium text-fg">
                {t("setup.username")}
              </label>
              <Input
                id="username"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                autoComplete="username"
                minLength={3}
                maxLength={32}
                required
              />
            </div>

            <div className="flex flex-col gap-1.5">
              <label htmlFor="email" className="text-sm font-medium text-fg">
                {t("setup.email")}
              </label>
              <Input
                id="email"
                type="email"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                autoComplete="email"
                required
              />
            </div>

            <div className="flex flex-col gap-1.5">
              <label htmlFor="password" className="text-sm font-medium text-fg">
                {t("setup.password")}
              </label>
              <Input
                id="password"
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder={t("setup.passwordHint")}
                autoComplete="new-password"
                minLength={10}
                required
              />
              <p className="text-xs text-fg-secondary">
                {t("setup.passwordHint")}
              </p>
            </div>

            {fieldError && (
              <p className="text-sm text-danger">{fieldError}</p>
            )}
            {serverError && (
              <p className="text-sm text-danger">{serverError}</p>
            )}

            <Button
              type="submit"
              variant="primary"
              size="lg"
              disabled={submitting}
              className="mt-2"
            >
              {submitting && (
                <Loader2 size={16} strokeWidth={1.65} className="animate-spin" />
              )}
              {submitting ? t("setup.submitting") : t("setup.submit")}
            </Button>
          </form>
        )}
      </div>
    </main>
  );
}
