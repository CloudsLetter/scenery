import { SharePage } from "./share";

/** 构建期占位入口（见 image/[shortId]/page.tsx 说明）。 */
export function generateStaticParams() {
  return [{ code: "_shell" }];
}

export default function Page() {
  return <SharePage />;
}
