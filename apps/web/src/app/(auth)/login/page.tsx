
import { Loader2, LogIn } from "lucide-react";
import { Link, useNavigate } from "react-router-dom";
import { useEffect, useState } from "react";
import { queryClient } from "@/lib/query-client";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import * as api from "@/lib/api/client";
import { ApiError } from "@/lib/api/errors";
import { t } from "@/lib/i18n/messages";

/**
 * 极简登录页：identifier + password；注册开放时提供注册切换。
 */
export default function LoginPage() {
  const navigate = useNavigate();
  const [mode, setMode] = useState<"login" | "register">("login");
  const [registrationOpen, setRegistrationOpen] = useState(false);
  const [setupDone, setSetupDone] = useState(true);
  const [ssoEnabled, setSsoEnabled] = useState(false);
  const [ssoDisplayName, setSsoDisplayName] = useState("SSO");

  const [identifier, setIdentifier] = useState("");
  const [username, setUsername] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(() => {
    const ssoError = new URLSearchParams(window.location.search).get("sso_error");
    return ssoError ? ssoError : null;
  });
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    let cancelled = false;
    api
      .getBootstrap()
      .then((b) => {
        if (cancelled) return;
        setRegistrationOpen(b.registration_enabled);
        setSetupDone(b.setup_completed);
        setSsoEnabled(b.sso_enabled);
        setSsoDisplayName(b.sso_display_name || "SSO");
        if (!b.setup_completed) navigate("/setup", { replace: true });
      })
      .catch(() => {
        // bootstrap 失败时保持登录默认形态。
      });
    return () => {
      cancelled = true;
    };
  }, [navigate]);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      const session =
        mode === "login"
          ? await api.login({ identifier: identifier.trim(), password })
          : await api.register({
              username: username.trim(),
              email: email.trim(),
              password,
            });
      // 公开页可能已把 /auth/me 的 401 写入共享缓存；登录/注册后清除旧状态
      // 并写入新会话，避免工作台立即被旧的 401 弹回 /login。
      queryClient.removeQueries({ queryKey: ["session"] });
      queryClient.setQueryData(["session"], session.user);
      navigate("/gallery", { replace: true });
    } catch (err) {
      if (err instanceof ApiError) {
        // 注册开关关闭等 403 场景给出明确提示。
        if (err.status === 403 && mode === "register") {
          setRegistrationOpen(false);
          setMode("login");
        }
        setError(err.message);
      } else {
        setError(t("error.network"));
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <main className="flex min-h-screen items-center justify-center bg-bg px-4">
      <div className="w-full max-w-sm">
        <div className="mb-8 flex flex-col gap-1.5">
          <p className="text-sm font-medium text-fg-secondary">
            {t("common.appName")}
          </p>
          <h1 className="text-2xl font-semibold text-fg">
            {mode === "login" ? t("login.title") : t("register.title")}
          </h1>
          <p className="text-sm text-fg-secondary">
            {mode === "login"
              ? t("login.subtitle")
              : t("register.subtitle")}
          </p>
        </div>

        <form onSubmit={submit} className="flex flex-col gap-3" noValidate>
          {mode === "login" ? (
            <>
              <div className="flex flex-col gap-1.5">
                <label
                  htmlFor="identifier"
                  className="text-sm font-medium text-fg"
                >
                  {t("login.identifier")}
                </label>
                <Input
                  id="identifier"
                  value={identifier}
                  onChange={(e) => setIdentifier(e.target.value)}
                  autoComplete="username"
                  required
                  autoFocus
                />
              </div>
            </>
          ) : (
            <>
              <div className="flex flex-col gap-1.5">
                <label
                  htmlFor="reg-username"
                  className="text-sm font-medium text-fg"
                >
                  {t("register.username")}
                </label>
                <Input
                  id="reg-username"
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                  autoComplete="username"
                  minLength={3}
                  maxLength={32}
                  required
                  autoFocus
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <label
                  htmlFor="reg-email"
                  className="text-sm font-medium text-fg"
                >
                  {t("register.email")}
                </label>
                <Input
                  id="reg-email"
                  type="email"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  autoComplete="email"
                  required
                />
              </div>
            </>
          )}

          <div className="flex flex-col gap-1.5">
            <label htmlFor="password" className="text-sm font-medium text-fg">
              {t("login.password")}
            </label>
            <Input
              id="password"
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder={
                mode === "register" ? t("register.passwordHint") : undefined
              }
              autoComplete={
                mode === "login" ? "current-password" : "new-password"
              }
              minLength={mode === "register" ? 10 : undefined}
              required
            />
          </div>

          {error && <p className="text-sm text-danger">{error}</p>}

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
            {submitting
              ? mode === "login"
                ? t("login.submitting")
                : t("register.submitting")
              : mode === "login"
                ? t("login.submit")
                : t("register.submit")}
          </Button>
        </form>

        {ssoEnabled && (
          <>
            <div className="my-4 flex items-center gap-3 text-xs text-fg-secondary">
              <span className="h-px flex-1 bg-border" />
              {t("login.or")}
              <span className="h-px flex-1 bg-border" />
            </div>
            <a
              href="/api/v1/auth/sso/start"
              className="inline-flex h-9 w-full items-center justify-center gap-2 rounded-sm border border-border bg-surface text-base font-medium text-fg transition-colors duration-150 hover:bg-surface-subtle"
            >
              <LogIn size={16} strokeWidth={1.65} />
              {t("login.sso", { provider: ssoDisplayName })}
            </a>
          </>
        )}

        <div className="mt-4 flex items-center justify-between text-sm">
          {registrationOpen ? (
            <button
              onClick={() => {
                setMode(mode === "login" ? "register" : "login");
                setError(null);
              }}
              className="rounded-sm text-fg-secondary transition-colors duration-150 hover:text-fg"
            >
              {mode === "login"
                ? t("login.toRegister")
                : t("register.backToLogin")}
            </button>
          ) : (
            <span />
          )}
          <div className="flex items-center gap-3">
            {!setupDone && (
              <Link to="/setup" className="text-fg-secondary hover:text-fg">
                {t("login.toSetup")}
              </Link>
            )}
            <Link to="/" className="text-fg-secondary hover:text-fg">
              {t("login.backHome")}
            </Link>
          </div>
        </div>
      </div>
    </main>
  );
}
