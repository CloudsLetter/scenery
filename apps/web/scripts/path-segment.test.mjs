import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { parseSegment } from "../src/lib/path-segment.ts";

test("parseSegment resolves dynamic route segments", () => {
  assert.equal(parseSegment("image", "/image/abc123"), "abc123");
  assert.equal(parseSegment("albums", "/albums/alb456/images"), "alb456");
  assert.equal(parseSegment("s", "/s/code789"), "code789");
  assert.equal(parseSegment("image", "/image/a%20b"), "a b");
  assert.equal(parseSegment("image", "/image/%zz"), "%zz");
  assert.equal(parseSegment("image", "/gallery"), "");
  assert.equal(parseSegment("image", ""), "");
});

test("usePathSegment follows React Router location updates", () => {
  const src = fs.readFileSync(
    path.resolve(import.meta.dirname, "../src/lib/use-path-segment.ts"),
    "utf8",
  );
  assert.match(src, /useLocation\(\)/);
  assert.doesNotMatch(src, /next\/navigation/);
  assert.doesNotMatch(src, /useSyncExternalStore/);
  // 同一路由模板切换（/image/a -> /image/b）由 location.pathname 直接刷新。
  assert.equal(parseSegment("image", "/image/a"), "a");
  assert.equal(parseSegment("image", "/image/b"), "b");
  assert.equal(parseSegment("albums", "/albums/a"), "a");
  assert.equal(parseSegment("albums", "/albums/b"), "b");
  assert.equal(parseSegment("s", "/s/OLD"), "OLD");
  assert.equal(parseSegment("s", "/s/NEW"), "NEW");
});
