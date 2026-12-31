"use client";

import { ImageOff, Plus, RefreshCw } from "lucide-react";
import { redirect } from "next/navigation";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { EmptyState } from "@/components/ui/empty-state";
import { ErrorState } from "@/components/ui/error-state";
import { Input, } from "@/components/ui/input";
import { Kbd } from "@/components/ui/kbd";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { GallerySkeleton, InspectorSkeleton, Skeleton, TableSkeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { toast, toastError, toastSuccess } from "@/components/ui/toast";
import { Tooltip } from "@/components/ui/tooltip";
import { useTheme } from "@/lib/theme/provider";
import { t } from "@/lib/i18n/messages";
import { ApiError } from "@/lib/api/errors";

/**
 * 组件陈列页（仅开发环境视觉自检，生产构建访问即重定向）。
 */
export default function StylePage() {
  if (process.env.NODE_ENV === "production") {
    redirect("/");
  }

  const { preference, setPreference, resolved } = useTheme();
  const [switchOn, setSwitchOn] = useState(true);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [selectValue, setSelectValue] = useState("a");

  return (
    <main className="mx-auto flex max-w-4xl flex-col gap-10 px-6 py-10">
      <header className="flex flex-col gap-1">
        <h1 className="text-3xl font-semibold">Precision Studio · 组件陈列</h1>
        <p className="text-sm text-fg-secondary">
          当前主题：{preference}（生效 {resolved}）· 仅开发环境可见
        </p>
      </header>

      <section className="flex flex-col gap-3">
        <h2 className="text-xl font-semibold">色彩 Token</h2>
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
          {(
            [
              ["bg", "var(--bg)"],
              ["surface", "var(--surface)"],
              ["surface-subtle", "var(--surface-subtle)"],
              ["border", "var(--border)"],
              ["fg", "var(--fg)"],
              ["fg-secondary", "var(--fg-secondary)"],
              ["primary", "var(--primary)"],
              ["accent (Jade Teal)", "var(--accent)"],
              ["danger", "var(--danger)"],
              ["warning", "var(--warning)"],
            ] as const
          ).map(([name, value]) => (
            <div key={name} className="flex flex-col gap-1">
              <div
                className="h-10 rounded-md border border-border"
                style={{ background: value }}
              />
              <code className="font-mono text-xs text-fg-secondary">{name}</code>
            </div>
          ))}
        </div>
      </section>

      <section className="flex flex-col gap-3">
        <h2 className="text-xl font-semibold">字体刻度</h2>
        <div className="flex flex-col gap-1 border-l-2 border-border pl-4">
          <span className="text-3xl font-semibold">28 / 标题 600</span>
          <span className="text-2xl font-semibold">22 / 标题 600</span>
          <span className="text-xl">18 / 正文</span>
          <span className="text-lg">16 / 正文</span>
          <span className="text-base">14 / 正文 400</span>
          <span className="text-sm text-fg-secondary">13 / 次级</span>
          <span className="text-xs text-fg-secondary">12 / 标签</span>
          <code className="font-mono text-sm">
            等宽参数 1234567890 · tabular-nums
          </code>
        </div>
      </section>

      <section className="flex flex-col gap-3">
        <h2 className="text-xl font-semibold">按钮（5px 圆角 · 焦点环 2px Jade offset 2px）</h2>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="primary" size="lg">主操作</Button>
          <Button variant="primary">主操作</Button>
          <Button variant="secondary">次级</Button>
          <Button variant="ghost">幽灵</Button>
          <Button variant="danger">危险</Button>
          <Button variant="dangerSecondary">危险次级</Button>
          <Button disabled>禁用</Button>
          <Button variant="secondary" size="sm">
            <Plus size={16} strokeWidth={1.65} /> 新建
          </Button>
        </div>
      </section>

      <section className="grid gap-3 sm:grid-cols-2">
        <div className="flex flex-col gap-3">
          <h2 className="text-xl font-semibold">输入控件</h2>
          <Input placeholder="文本输入" />
          <Input placeholder="校验失败" invalid defaultValue="bad" />
          <Textarea placeholder="多行文本" />
          <Select value={selectValue} onValueChange={setSelectValue}>
            <SelectTrigger>
              <SelectValue placeholder="选择…" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="a">选项 A</SelectItem>
              <SelectItem value="b">选项 B</SelectItem>
            </SelectContent>
          </Select>
        </div>
        <div className="flex flex-col gap-4">
          <h2 className="text-xl font-semibold">开关 / Tabs / Kbd</h2>
          <label className="flex items-center gap-2 text-sm">
            <Switch checked={switchOn} onCheckedChange={setSwitchOn} />
            开关状态：{String(switchOn)}
          </label>
          <Tabs defaultValue="one">
            <TabsList>
              <TabsTrigger value="one">标签一</TabsTrigger>
              <TabsTrigger value="two">标签二</TabsTrigger>
            </TabsList>
            <TabsContent value="one">下划线式标签内容一</TabsContent>
            <TabsContent value="two">下划线式标签内容二</TabsContent>
          </Tabs>
          <p className="flex items-center gap-1.5 text-sm text-fg-secondary">
            <Kbd>⌘</Kbd>
            <Kbd>K</Kbd>
            命令面板
          </p>
        </div>
      </section>

      <section className="flex flex-col gap-3">
        <h2 className="text-xl font-semibold">浮层</h2>
        <div className="flex flex-wrap gap-2">
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="secondary">下拉菜单</Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent>
              <DropdownMenuItem>普通项</DropdownMenuItem>
              <DropdownMenuItem danger>危险项</DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem disabled>禁用项</DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
          <Dialog>
            <DialogTrigger asChild>
              <Button variant="secondary">模态框</Button>
            </DialogTrigger>
            <DialogContent className="max-w-sm">
              <DialogHeader>
                <DialogTitle>模态标题</DialogTitle>
                <DialogDescription>10px 圆角浮层 + 浮层阴影。</DialogDescription>
              </DialogHeader>
              <DialogFooter>
                <DialogClose asChild>
                  <Button variant="secondary">关闭</Button>
                </DialogClose>
              </DialogFooter>
            </DialogContent>
          </Dialog>
          <Tooltip content="提示文本（subtle 底）">
            <Button variant="ghost">悬停提示</Button>
          </Tooltip>
          <Button variant="secondary" onClick={() => toastSuccess("成功提示")}>
            成功 Toast
          </Button>
          <Button
            variant="secondary"
            onClick={() =>
              toastError(new ApiError("QUOTA_EXCEEDED", "配额不足", 413, "req_demo"))
            }
          >
            错误 Toast
          </Button>
          <Button variant="secondary" onClick={() => setConfirmOpen(true)}>
            确认弹窗
          </Button>
          <ConfirmDialog
            open={confirmOpen}
            onOpenChange={setConfirmOpen}
            title="彻底删除这张图片？"
            description="该操作不可恢复。"
            confirmText="彻底删除"
            danger
            onConfirm={() => {
              toastSuccess("已删除（演示）");
              setConfirmOpen(false);
            }}
          />
        </div>
      </section>

      <section className="flex flex-col gap-3">
        <h2 className="text-xl font-semibold">主题三态</h2>
        <div className="flex gap-2">
          {(["light", "dark", "system"] as const).map((mode) => (
            <Button
              key={mode}
              variant={preference === mode ? "primary" : "secondary"}
              onClick={() => setPreference(mode)}
            >
              {mode === "light"
                ? t("theme.light")
                : mode === "dark"
                  ? t("theme.dark")
                  : t("theme.system")}
            </Button>
          ))}
        </div>
      </section>

      <section className="flex flex-col gap-3">
        <h2 className="text-xl font-semibold">三态</h2>
        <div className="flex flex-col gap-4">
          <div className="rounded-md border border-border p-4">
            <GallerySkeleton count={4} />
          </div>
          <div className="rounded-md border border-border p-4">
            <InspectorSkeleton />
          </div>
          <div className="rounded-md border border-border p-4">
            <TableSkeleton rows={3} cols={3} />
          </div>
          <div className="rounded-md border border-border">
            <EmptyState
              icon={ImageOff}
              title="还没有图片"
              description="拖拽图片到页面任意位置，或 Ctrl+V 粘贴开始上传。"
              action={<Button variant="primary">选择图片</Button>}
            />
          </div>
          <div className="rounded-md border border-border">
            <ErrorState
              error={new ApiError("NETWORK", "网络异常", 503)}
              onRetry={() => toast("已重试（演示）")}
            />
          </div>
          <div className="flex items-center gap-2">
            <Skeleton className="h-8 w-8 rounded-sm" />
            <RefreshCw size={16} strokeWidth={1.65} className="text-fg-secondary" />
            <span className="text-sm text-fg-secondary">Skeleton 脉冲 + 图标</span>
          </div>
        </div>
      </section>
    </main>
  );
}
