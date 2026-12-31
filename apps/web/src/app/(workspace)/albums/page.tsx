"use client";

import { FolderPlus, LockKeyhole, Share2 } from "lucide-react";
import { useMutation, useQuery } from "@tanstack/react-query";
import Link from "next/link";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { EmptyState } from "@/components/ui/empty-state";
import { ErrorState } from "@/components/ui/error-state";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { TableSkeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import { toast, toastError } from "@/components/ui/toast";
import * as api from "@/lib/api/client";
import { t } from "@/lib/i18n/messages";
import { queryClient } from "@/lib/query-client";
import { cn } from "@/lib/utils";

function CreateAlbumDialog() {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [visibility, setVisibility] = useState<"public" | "private">("private");

  const createMutation = useMutation({
    mutationFn: () =>
      api.createAlbum({
        name: name.trim(),
        description: description.trim() || undefined,
        visibility,
      }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["albums"] });
      toast.success(t("common.saved"), { duration: 1800 });
      setOpen(false);
      setName("");
      setDescription("");
    },
    onError: (err) => toastError(err),
  });

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="primary">
          <FolderPlus size={16} strokeWidth={1.65} />
          {t("albums.createTitle")}
        </Button>
      </DialogTrigger>
      <DialogContent className="max-w-sm">
        <DialogHeader>
          <DialogTitle>{t("albums.createTitle")}</DialogTitle>
        </DialogHeader>
        <div className="flex flex-col gap-3 px-5">
          <div className="flex flex-col gap-1.5">
            <label htmlFor="album-name" className="text-sm font-medium text-fg">
              {t("albums.createName")}
            </label>
            <Input
              id="album-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder={t("albums.createNamePlaceholder")}
              maxLength={128}
              autoFocus
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <label
              htmlFor="album-desc"
              className="text-sm font-medium text-fg"
            >
              {t("albums.createDesc")}
              <span className="ml-1 font-normal text-fg-secondary">
                {t("common.optional")}
              </span>
            </label>
            <Textarea
              id="album-desc"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              maxLength={1024}
              rows={3}
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <label className="text-sm font-medium text-fg">
              {t("albums.createVisibility")}
            </label>
            <Select value={visibility} onValueChange={(v) => setVisibility(v as "public" | "private")}>
              <SelectTrigger className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="private">{t("common.private")}</SelectItem>
                <SelectItem value="public">{t("common.public")}</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>
        <DialogFooter>
          <Button variant="secondary" onClick={() => setOpen(false)}>
            {t("common.cancel")}
          </Button>
          <Button
            variant="primary"
            disabled={!name.trim() || createMutation.isPending}
            onClick={() => createMutation.mutate()}
          >
            {t("albums.createSubmit")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export default function AlbumsPage() {
  const albumsQuery = useQuery({
    queryKey: ["albums"],
    queryFn: () => api.listAlbums(),
  });

  const albums = albumsQuery.data?.data ?? [];

  return (
    <div className="flex flex-col gap-4 p-4 md:p-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-xl font-semibold text-fg">{t("albums.title")}</h1>
        <CreateAlbumDialog />
      </div>

      {albumsQuery.isPending ? (
        <TableSkeleton rows={2} cols={3} />
      ) : albumsQuery.isError ? (
        <ErrorState
          error={albumsQuery.error}
          onRetry={() => void albumsQuery.refetch()}
        />
      ) : albums.length === 0 ? (
        <EmptyState
          icon={FolderPlus}
          title={t("albums.emptyTitle")}
          description={t("albums.emptyDesc")}
        />
      ) : (
        <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-4">
          {albums.map((album) => (
            <Link
              key={album.short_id}
              href={`/albums/${album.short_id}`}
              className={cn(
                "group flex flex-col gap-2 rounded-md border border-border bg-surface p-2 transition-colors duration-150",
                "hover:border-fg-secondary/40 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
              )}
            >
              <div className="aspect-[4/3] w-full overflow-hidden rounded-sm bg-surface-subtle">
                {album.cover?.thumb_url ? (
                  // eslint-disable-next-line @next/next/no-img-element
                  <img
                    src={album.cover.thumb_url}
                    alt={album.name}
                    loading="lazy"
                    className="h-full w-full object-cover transition-transform duration-200 group-hover:scale-[1.02]"
                  />
                ) : (
                  <div className="flex h-full w-full items-center justify-center text-xs text-fg-secondary">
                    {t("albums.noCover")}
                  </div>
                )}
              </div>
              <div className="flex items-center justify-between gap-2 px-1">
                <p className="truncate text-sm font-medium text-fg">
                  {album.name}
                </p>
                <span className="shrink-0 font-mono text-xs text-fg-secondary">
                  {t("albums.imageCount", { n: album.image_count })}
                </span>
              </div>
              <div className="flex items-center gap-1.5 px-1 pb-0.5">
                <span
                  className={cn(
                    "rounded-[3px] border px-1.5 py-0.5 text-xs",
                    album.visibility === "public"
                      ? "border-border text-fg-secondary"
                      : "border-border text-fg-secondary",
                  )}
                >
                  {album.visibility === "public"
                    ? t("common.public")
                    : t("common.private")}
                </span>
                {album.share_code && (
                  <span className="flex items-center gap-1 rounded-[3px] border border-accent/40 px-1.5 py-0.5 text-xs text-accent">
                    {album.share_protected ? (
                      <LockKeyhole size={12} strokeWidth={1.65} />
                    ) : (
                      <Share2 size={12} strokeWidth={1.65} />
                    )}
                    {album.share_protected
                      ? t("albums.protectedBadge")
                      : t("albums.sharedBadge")}
                  </span>
                )}
              </div>
            </Link>
          ))}
        </div>
      )}
    </div>
  );
}
