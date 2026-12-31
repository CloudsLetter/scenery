import { AlbumDetailPage } from "./detail";

/** 构建期占位入口（见 image/[shortId]/page.tsx 说明）。 */
export function generateStaticParams() {
  return [{ shortId: "_shell" }];
}

export default function Page() {
  return <AlbumDetailPage />;
}
