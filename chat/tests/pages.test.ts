/** Cursors: 30 to a page, for one call only, and steady while the list changes. */

import assert from "node:assert/strict";
import { test } from "node:test";
import { page } from "../src/pages.ts";
import type { Page } from "../src/pages.ts";

const numbers = Array.from({ length: 61 }, (_, index) => index);

function pageOf(items: number[], cursor?: string | null, call = "numbers"): Page<number> {
  return page(items, (one) => [-5, one], call, cursor ?? undefined);
}

test("pages hold 30, and the last one has no cursor", () => {
  const first = pageOf(numbers);
  const second = pageOf(numbers, first.next_cursor);
  const third = pageOf(numbers, second.next_cursor);
  assert.deepEqual([...first.items, ...second.items, ...third.items], numbers);
  assert.equal(third.next_cursor, null);
  assert.equal(pageOf(numbers.slice(0, 30)).next_cursor, null);
  assert.deepEqual(pageOf([]), { items: [], next_cursor: null });
});

test("a cursor goes on when the item it ended with is gone", () => {
  const { next_cursor } = pageOf(numbers);
  const left = numbers.filter((one) => one !== 29);
  assert.equal(pageOf(left, next_cursor).items[0], 30);
});

test("a cursor of another call or a changed one is refused", () => {
  const { next_cursor } = pageOf(numbers);
  assert.ok(next_cursor);
  for (const cursor of [`${next_cursor}_1`, next_cursor.replace("29", "28"), "x", "", "__"]) {
    assert.throws(() => pageOf(numbers, cursor), { code: "bad_cursor" }, cursor);
  }
  assert.throws(() => pageOf(numbers, next_cursor, "others"), { code: "bad_cursor" });
});
