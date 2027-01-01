"use client";

import {
  Check,
  Copy,
  EyeOff,
  ImagePlus,
  Layers,
  Link2,
  LockKeyhole,
  ShieldCheck,
} from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useRef, useState } from "react";
import { Kbd } from "@/components/ui/kbd";
import { toast } from "@/components/ui/toast";
import { Tooltip } from "@/components/ui/tooltip";
import * as api from "@/lib/api/client";
import { useSession } from "@/lib/api/use-session";
import { t } from "@/lib/i18n/messages";
import { cn } from "@/lib/utils";
import { UploadQueuePanel } from "@/features/upload/panel";
import { useUploadQueue } from "@/stores/upload-queue";

/** 首页演示素材（真实摄影图，public/demo，见 SOURCES.md）。 */
const DEMO_PHOTOS = [
  { file: "/demo/photo-1506905925346-21bda4d32df4.jpg", name: "aerial-foggy-mountains.jpg" },
  { file: "/demo/photo-1470770841072-f978cf4d019e.jpg", name: "boathouse-lake-braies.jpg" },
  { file: "/demo/photo-1433086966358-54859d0ed716.jpg", name: "bridge-waterfall.jpg" },
  { file: "/demo/photo-1441974231531-c6227db76b6e.jpg", name: "forest-trees.jpg" },
  { file: "/demo/photo-1469474968028-56623f02e42e.jpg", name: "sunrise-valley.jpg" },
  { file: "/demo/photo-1500530855697-b586d89ba3ee.jpg", name: "desert-road.jpg" },
  { file: "/demo/photo-1447752875215-b2761acb3c5d.jpg", name: "woodland-road.jpg" },
  { file: "/demo/photo-1470071459604-3b5ec3a7fe05.jpg", name: "misty-hills.jpg" },
] as const;

function CopyRow({
  label,
  value,
  copyValue,
}: {
  label: string;
  value: string;
  copyValue?: () => string;
}) {
  const [copied, setCopied] = useState(false);

  const onCopy = async () => {
    try {
      await navigator.clipboard.writeText(copyValue ? copyValue() : value);
      setCopied(true);
      toast.success(t("common.copied"), { duration: 1600 });
      setTimeout(() => setCopied(false), 1600);
    } catch {
      toast.error(t("common.copyFailed"));
    }
  };

  return (
    <div className="flex items-center gap-0 rounded-sm border border-border bg-surface">
      <span className="shrink-0 border-r border-border px-2.5 py-2 text-xs font-medium text-fg-secondary">
        {label}
      </span>
      <span className="min-w-0 flex-1 truncate px-2.5 font-mono text-sm text-fg">
        {value}
      </span>
      <Tooltip content={copied ? t("common.copied") : t("common.copy")} mono>
        <button
          onClick={onCopy}
          aria-label={`${t("common.copy")} ${label}`}
          className="flex h-full shrink-0 items-center border-l border-border px-2.5 text-fg-secondary transition-colors duration-150 hover:bg-surface-subtle hover:text-fg"
        >
          {copied ? (
            <Check size={16} strokeWidth={1.65} className="text-accent" />
          ) : (
            <Copy size={16} strokeWidth={1.65} />
          )}
        </button>
      </Tooltip>
    </div>
  );
}

function InstantUpload({ setupCompleted }: { setupCompleted?: boolean }) {
  const router = useRouter();
  const { user } = useSession();
  const enqueue = useUploadQueue((s) => s.enqueue);
  const inputRef = useRef<HTMLInputElement>(null);
  const [dragging, setDragging] = useState(false);

  const handleFiles = useCallback(
    (files: File[]) => {
      if (!user) {
        router.push("/login");
        return;
      }
      const images: File[] = [];
      let rejected = 0;
      for (const f of files) {
        if (f.size > 0 && (f.type.startsWith("image/") || f.type === "")) {
          images.push(f);
        } else {
          rejected += 1;
        }
      }
      if (rejected > 0) toast.error(t("upload.invalidType", { n: rejected }));
      if (images.length > 0) enqueue(images);
    },
    [user, enqueue, router],
  );

  useEffect(() => {
    const onPaste = (e: ClipboardEvent) => {
      const target = e.target;
      if (
        target instanceof HTMLElement &&
        (target.tagName === "INPUT" ||
          target.tagName === "TEXTAREA" ||
          target.isContentEditable)
      ) {
        return;
      }
      const files: File[] = [];
      for (const item of e.clipboardData?.items ?? []) {
        if (item.kind === "file") {
          const file = item.getAsFile();
          if (file && (file.type.startsWith("image/") || file.type === "")) {
            files.push(file);
          }
        }
      }
      if (files.length === 0) return;
      e.preventDefault();
      handleFiles(files);
    };
    window.addEventListener("paste", onPaste);
    return () => window.removeEventListener("paste", onPaste);
  }, [handleFiles]);

  if (setupCompleted === false) {
    return (
      <div className="flex flex-col gap-2 rounded-md border border-border bg-surface px-5 py-6">
        <p className="text-sm font-medium text-fg">
          {t("home.setupRequiredTitle")}
        </p>
        <p className="text-sm text-fg-secondary">
          {t("home.setupRequiredDesc")}
        </p>
        <Link
          href="/setup"
          className="inline-flex h-8 w-fit items-center rounded-sm bg-primary px-3 text-sm font-medium text-primary-fg transition-opacity duration-150 hover:opacity-90"
        >
          {t("home.goSetup")}
        </Link>
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center gap-2 text-sm text-fg-secondary">
        <ImagePlus size={16} strokeWidth={1.65} className="text-accent" />
        <span className="font-medium text-fg">{t("home.dropzoneTitle")}</span>
        <span className="hidden items-center gap-1 sm:flex">
          <Kbd>Ctrl</Kbd>
          <Kbd>V</Kbd>
        </span>
      </div>

      <div
        role="button"
        tabIndex={0}
        onClick={() => {
          if (!user) {
            router.push("/login");
            return;
          }
          inputRef.current?.click();
        }}
        onKeyDown={(e) => {
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            if (!user) {
              router.push("/login");
              return;
            }
            inputRef.current?.click();
          }
        }}
        onDragOver={(e) => {
          if (e.dataTransfer.types.includes("Files")) {
            e.preventDefault();
            setDragging(true);
          }
        }}
        onDragLeave={() => setDragging(false)}
        onDrop={(e) => {
          e.preventDefault();
          setDragging(false);
          handleFiles(Array.from(e.dataTransfer.files ?? []));
        }}
        className={cn(
          "flex cursor-pointer flex-col items-center justify-center gap-1.5 rounded-md border border-dashed bg-surface px-6 py-8",
          "transition-colors duration-150 hover:border-accent",
          dragging ? "border-accent bg-surface-subtle" : "border-border",
        )}
      >
        <input
          ref={inputRef}
          type="file"
          accept="image/jpeg,image/png,image/webp,image/avif,image/gif,image/heic"
          multiple
          className="sr-only"
          onChange={(e) => {
            handleFiles(Array.from(e.target.files ?? []));
            e.target.value = "";
          }}
        />
        <p className="text-sm text-fg-secondary">
          {user ? t("home.dropzoneHint") : t("home.dropzoneHintAnon")}
        </p>
        <span className="mt-1 inline-flex h-8 items-center rounded-sm border border-border bg-surface px-3 text-sm font-medium text-fg transition-colors duration-150 hover:bg-surface-subtle">
          {user ? t("home.dropzoneUploadButton") : t("home.dropzoneLoginButton")}
        </span>
      </div>
    </div>
  );
}

const FEATURES = [
  {
    icon: <ShieldCheck size={20} strokeWidth={1.65} className="text-accent" />,
    title: t("home.featurePrivacyTitle"),
    desc: t("home.featurePrivacyDesc"),
  },
  {
    icon: <Link2 size={20} strokeWidth={1.65} className="text-accent" />,
    title: t("home.featureFormatsTitle"),
    desc: t("home.featureFormatsDesc"),
  },
  {
    icon: <LockKeyhole size={20} strokeWidth={1.65} className="text-accent" />,
    title: t("home.featureShareTitle"),
    desc: t("home.featureShareDesc"),
  },
  {
    icon: <Layers size={20} strokeWidth={1.65} className="text-accent" />,
    title: t("home.featurePipelineTitle"),
    desc: t("home.featurePipelineDesc"),
  },
];

export default function HomePage() {
  const { user } = useSession();
  const { data: bootstrap } = useQuery({
    queryKey: ["bootstrap"],
    queryFn: () => api.getBootstrap(),
    staleTime: 60_000,
    retry: 1,
  });

  const [demoIndex, setDemoIndex] = useState(0);
  const demo = DEMO_PHOTOS[demoIndex];
  // 渲染统一用相对路径，保证 SSR 与客户端首帧一致；复制时再补全绝对地址。
  const buildLinks = (url: string) => ({
    raw: url,
    markdown: `![${demo.name}](${url})`,
    html: `<img src="${url}" alt="${demo.name}" />`,
    bbcode: `[img]${url}[/img]`,
  });
  const links = buildLinks(demo.file);
  const copyLinks = () => buildLinks(`${window.location.origin}${demo.file}`);

  return (
    <div className="min-h-screen bg-bg">
      <div className="mx-auto flex max-w-5xl flex-col gap-16 px-6 py-14 sm:py-20">
        {/* 顶部导航。 */}
        <header className="flex items-center justify-between">
          <span className="text-lg font-semibold tracking-tight text-fg">
            Scenery
          </span>
          <nav className="flex items-center gap-3 text-sm">
            {user ? (
              <Link href="/gallery" className="text-fg-secondary hover:text-fg">
                {t("home.heroCta")}
              </Link>
            ) : (
              <>
                <Link href="/login" className="text-fg-secondary hover:text-fg">
                  {t("login.submit")}
                </Link>
                <Link
                  href="/login"
                  className="rounded-sm bg-primary px-3 py-1.5 font-medium text-primary-fg transition-opacity duration-150 hover:opacity-90"
                >
                  {t("home.heroCtaLogin")}
                </Link>
              </>
            )}
          </nav>
        </header>

        {/* 产品叙事 + 即时上传舱。 */}
        <section className="grid gap-8 md:grid-cols-[3fr_2fr] md:items-center">
          <div className="flex flex-col gap-4">
            <h1 className="text-3xl font-semibold leading-tight text-fg sm:text-3xl">
              {t("home.heroTitle")}
            </h1>
            <p className="max-w-md text-base text-fg-secondary">
              {t("home.heroSubtitle")}
            </p>
            <div className="flex flex-wrap items-center gap-3 text-sm text-fg-secondary">
              <span className="flex items-center gap-1.5">
                <EyeOff size={16} strokeWidth={1.65} />
                EXIF {t("home.featurePrivacyTitle")}
              </span>
              {bootstrap && (
                <span className="font-mono text-xs">
                  {bootstrap.allowed_mimes.length} MIME · {t("admin.settingsKeepOriginal")}
                </span>
              )}
            </div>
            <div className="mt-2">
              <Link
                href={user ? "/gallery" : "/login"}
                className="inline-flex h-9 items-center rounded-sm bg-primary px-4 text-base font-medium text-primary-fg transition-opacity duration-150 hover:opacity-90"
              >
                {user ? t("home.heroCta") : t("home.heroCtaLogin")}
              </Link>
            </div>
          </div>

          <InstantUpload setupCompleted={bootstrap?.setup_completed} />
          {user && <UploadQueuePanel />}
        </section>

        {/* 特性网格。 */}
        <section className="flex flex-col gap-5">
          <h2 className="text-xl font-semibold text-fg">
            {t("home.featuresTitle")}
          </h2>
          <div className="grid gap-px overflow-hidden rounded-md border border-border bg-border sm:grid-cols-2">
            {FEATURES.map((f) => (
              <div
                key={f.title}
                className="flex flex-col gap-2 bg-surface p-5"
              >
                {f.icon}
                <p className="text-base font-medium text-fg">{f.title}</p>
                <p className="text-sm text-fg-secondary">{f.desc}</p>
              </div>
            ))}
          </div>
        </section>

        {/* 四格式秒拷演示条。 */}
        <section className="flex flex-col gap-5">
          <div className="flex flex-col gap-1">
            <h2 className="text-xl font-semibold text-fg">
              {t("home.demoTitle")}
            </h2>
            <p className="text-sm text-fg-secondary">{t("home.demoSubtitle")}</p>
          </div>

          <div className="grid gap-4 md:grid-cols-[2fr_3fr]">
            {/* 演示图片选择。 */}
            <div className="grid grid-cols-4 gap-1.5">
              {DEMO_PHOTOS.map((photo, i) => (
                <button
                  key={photo.file}
                  onClick={() => setDemoIndex(i)}
                  aria-label={photo.name}
                  className={cn(
                    "overflow-hidden rounded-sm border transition-colors duration-150",
                    i === demoIndex ? "border-accent" : "border-border hover:border-fg-secondary/40",
                  )}
                >
                  {/* eslint-disable-next-line @next/next/no-img-element */}
                  <img
                    src={photo.file}
                    alt={photo.name}
                    className="aspect-square w-full object-cover"
                    loading="lazy"
                  />
                </button>
              ))}
            </div>

            <div className="flex flex-col gap-2">
              <CopyRow label={t("home.demoFormatRaw")} value={links.raw} copyValue={() => copyLinks().raw} />
              <CopyRow label={t("home.demoFormatMarkdown")} value={links.markdown} copyValue={() => copyLinks().markdown} />
              <CopyRow label={t("home.demoFormatHtml")} value={links.html} copyValue={() => copyLinks().html} />
              <CopyRow label={t("home.demoFormatBbcode")} value={links.bbcode} copyValue={() => copyLinks().bbcode} />
              <p className="text-xs text-fg-secondary">
                {demo.name} · {t("home.footerLicense")}
              </p>
            </div>
          </div>
        </section>

        <footer className="border-t border-border pt-6 text-sm text-fg-secondary">
          {t("home.footerLicense")}
        </footer>
      </div>
    </div>
  );
}
