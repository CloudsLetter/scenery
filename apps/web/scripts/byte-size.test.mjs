import test from "node:test";
import assert from "node:assert/strict";
import {
  byteSizeToBytes,
  bytesToByteSize,
} from "../src/lib/byte-size.ts";

test("bytesToByteSize picks readable unit", () => {
  assert.deepEqual(bytesToByteSize(5 * 1024 ** 3), { amount: "5", unit: "GB" });
  assert.deepEqual(bytesToByteSize(50 * 1024 ** 2), { amount: "50", unit: "MB" });
  assert.deepEqual(bytesToByteSize(0), { amount: "", unit: "MB" });
  assert.deepEqual(bytesToByteSize(-1), { amount: "", unit: "MB" });
});

test("byteSizeToBytes converts MB/GB to bytes", () => {
  assert.equal(byteSizeToBytes({ amount: "5", unit: "GB" }), 5 * 1024 ** 3);
  assert.equal(byteSizeToBytes({ amount: "500", unit: "MB" }), 500 * 1024 ** 2);
  assert.equal(byteSizeToBytes({ amount: "1.5", unit: "GB" }), 1.5 * 1024 ** 3);
});

test("byteSizeToBytes rejects invalid input", () => {
  assert.equal(byteSizeToBytes({ amount: "", unit: "GB" }), null);
  assert.equal(byteSizeToBytes({ amount: "0", unit: "GB" }), null);
  assert.equal(byteSizeToBytes({ amount: "-5", unit: "GB" }), null);
  assert.equal(byteSizeToBytes({ amount: "abc", unit: "MB" }), null);
});
