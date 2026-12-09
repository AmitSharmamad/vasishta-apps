/** Rules 35 to 37: pages of 30, cursors for one call only, and lists that change meanwhile. */

import assert from "node:assert/strict";
import { test } from "node:test";
import type { TestContext } from "node:test";
import { ANN, BEN, SMALL, started } from "./helpers.ts";
import type { App, Body } from "./helpers.ts";
import { after, heard, ids, notes, numbered, somebody, unchanged } from "./shared.ts";

const GENERAL = "/conversations/ch_1/messages";

async function noted(context: TestContext, count: number): Promise<App> {
  const app = await started(context);
  await app.reset({ messages: notes(count) });
  return app;
}

function cursorOf(page: Body): string {
  assert.equal(typeof page.next_cursor, "string");
  return page.next_cursor ?? "";
}

test("rule_35: every list gives 30 at a time", async (context) => {
  const app = await started(context);
  const people = [...SMALL.people, ...numbered("p", 1, 28).map(somebody)];
  const channels = numbered("room", 1, 31).map((name) => ({ name, topic: "", members: [ANN] }));
  await app.reset({ people, channels });
  for (let count = 0; count < 31; count++) {
    await app.send(count === 0 ? { to: "ch_1", text: "n" } : { thread: "msg_1", text: "n" });
    await app.send({ to: "ch_2", text: "n" });
    await app.schedule({ to: "ch_1", text: "n", send_at: after(60) });
  }
  const lists: [string, string, Record<string, string>, number][] = [
    ["people", "/people", {}, 31],
    ["conversations", "/conversations", {}, 31],
    ["conversations", "/conversations", { kind: "channel" }, 31],
    ["messages", "/conversations/ch_2/messages", {}, 31],
    ["scheduled", "/scheduled", {}, 31],
    ["scheduled", "/scheduled", { status: "waiting" }, 31],
    ["messages", "/search", { q: "n" }, 62],
    ["replies", "/messages/msg_1/thread", {}, 30],
  ];
  for (const [list, path, fields, count] of lists) {
    const first = await app.good("GET", path, fields);
    assert.equal((first[list] as object[]).length, 30, path);
    assert.equal(first.next_cursor === null, count === 30, path);
    const all = await app.all(list, path, fields);
    const keys = all.map((one) => JSON.stringify(one));
    assert.deepEqual([all.length, new Set(keys).size], [count, count], path);
  }
});

test("rule_35: the last page has no cursor, also when it is full", async (context) => {
  const app = await noted(context, 60);
  const first = await app.good("GET", GENERAL);
  const second = await app.good("GET", GENERAL, { cursor: cursorOf(first) });
  assert.deepEqual(ids(first.messages ?? []), numbered("msg", 60, 31));
  assert.deepEqual(ids(second.messages ?? []), numbered("msg", 30, 1));
  assert.equal(second.next_cursor, null);
  assert.deepEqual(await app.good("GET", "/conversations/ch_3/messages"), {
    ok: true,
    messages: [],
    next_cursor: null,
  });
});

test("rule_35: a thread's first message is on every page", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "First" });
  for (let count = 0; count < 31; count++) await heard(app, { thread: "msg_1" });
  await app.good("DELETE", "/messages/msg_1");
  const path = "/messages/msg_1/thread";
  const one = await app.good("GET", path);
  const two = await app.good("GET", path, { cursor: cursorOf(one) });
  assert.deepEqual(ids(one.replies ?? []), numbered("msg", 2, 31));
  assert.deepEqual(ids(two.replies ?? []), ["msg_32"]);
  assert.deepEqual([one.first?.id, one.first?.replies], ["msg_1", 31]);
  assert.deepEqual(two.first, one.first);
});

test("rule_36: a cursor of another call is refused", async (context) => {
  const app = await noted(context, 40);
  for (let count = 0; count < 31; count++) {
    await app.schedule({ to: "ch_1", text: "x", send_at: after(60) });
  }
  const search = { q: "note" };
  const calls: [string, Record<string, string>][] = [
    [GENERAL, {}],
    ["/conversations/ch_2/messages", {}],
    ["/search", search],
    ["/search", { q: "not" }],
    ["/search", { ...search, author: BEN }],
    ["/search", { ...search, conversation_id: "ch_1" }],
    ["/search", { ...search, author: BEN, conversation_id: "ch_1" }],
    ["/scheduled", {}],
    ["/scheduled", { status: "waiting" }],
    ["/scheduled", { status: "sent" }],
    ["/people", {}],
    ["/conversations", {}],
    ["/conversations", { kind: "channel" }],
    ["/messages/msg_1/thread", {}],
  ];
  for (const [from, [path, fields]] of calls.entries()) {
    const { next_cursor } = await app.good("GET", path, fields);
    if (typeof next_cursor !== "string") continue;
    await app.good("GET", path, { ...fields, cursor: next_cursor });
    for (const [to, [other, more]] of calls.entries()) {
      if (to === from) continue;
      await unchanged(app, "bad_cursor", "GET", other, { ...more, cursor: next_cursor });
    }
  }
});

test("rule_36: a cursor that was never given is refused", async (context) => {
  const app = await noted(context, 40);
  const cursor = cursorOf(await app.good("GET", GENERAL));
  const wrong = [
    "x",
    "0",
    "msg_11",
    `${cursor}x`,
    `x${cursor}`,
    cursor.slice(1),
    cursor.slice(0, -1),
  ];
  for (const one of wrong) await unchanged(app, "bad_cursor", "GET", GENERAL, { cursor: one });
  const { messages } = await app.good("GET", GENERAL, { cursor: "" });
  assert.equal(messages?.[0]?.id, "msg_40");
});

test("rule_36: a cursor still works after a restart", async (context) => {
  const app = await noted(context, 40);
  const cursor = cursorOf(await app.good("GET", GENERAL));
  await app.restart();
  const { messages } = await app.good("GET", GENERAL, { cursor });
  assert.deepEqual(ids(messages ?? []), numbered("msg", 10, 1));
});

test("rule_37: newer messages never move an older page", async (context) => {
  const app = await noted(context, 70);
  for (const [path, fields] of [
    [GENERAL, {}],
    ["/search", { q: "note" }],
  ] as const) {
    const start = await app.good("GET", path, fields);
    const newest = Number(start.messages?.[0]?.id.split("_")[1]);
    await heard(app, { to: "ch_1", text: "Note, new" });
    const next = await app.good("GET", path, { ...fields, cursor: cursorOf(start) });
    assert.deepEqual(ids(next.messages ?? []), numbered("msg", newest - 30, newest - 59));
    await heard(app, { to: "ch_1", text: "Note, newer" });
    const last = await app.good("GET", path, { ...fields, cursor: cursorOf(next) });
    assert.deepEqual(ids(last.messages ?? []), numbered("msg", newest - 60, 1));
  }
});

test("rule_37: a cursor goes on when the messages around it are deleted", async (context) => {
  const app = await noted(context, 40);
  const cursor = cursorOf(await app.good("GET", GENERAL));
  for (const message of ["msg_40", "msg_11", "msg_12", "msg_10"]) {
    await app.happen("delete", { message });
  }
  const rest = await app.good("GET", GENERAL, { cursor });
  assert.deepEqual(ids(rest.messages ?? []), numbered("msg", 9, 1));
  for (const message of numbered("msg", 9, 1)) await app.happen("delete", { message });
  const none = await app.good("GET", GENERAL, { cursor });
  assert.deepEqual([none.messages, none.next_cursor], [[], null]);
});

test("rule_37: replies that arrive come at the end of the thread", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "First" });
  for (let count = 0; count < 31; count++) await heard(app, { thread: "msg_1" });
  const path = "/messages/msg_1/thread";
  const cursor = cursorOf(await app.good("GET", path));
  await app.happen("delete", { message: "msg_31" });
  await app.happen("delete", { message: "msg_5" });
  await heard(app, { thread: "msg_1" });
  const { replies, first } = await app.good("GET", path, { cursor });
  assert.deepEqual(ids(replies ?? []), ["msg_32", "msg_33"]);
  assert.equal(first?.replies, 30);
});

test("rule_37: scheduled pages hold while messages go out and others are added", async (context) => {
  const app = await started(context);
  for (const [index] of numbered("x", 1, 32).entries()) {
    await app.schedule({ to: "ch_1", text: "x", send_at: after(index < 29 ? 10 : 20) });
  }
  const start = await app.good("GET", "/scheduled");
  for (const text of ["Before", "the cursor"]) {
    await app.schedule({ to: "ch_1", text, send_at: after(15) });
  }
  const rest = await app.good("GET", "/scheduled", { cursor: cursorOf(start) });
  assert.deepEqual(ids(rest.scheduled as { id: string }[]), ["sch_31", "sch_32"]);
  const cursor = cursorOf(await app.good("GET", "/scheduled", { status: "waiting" }));
  await app.forward(after(10));
  const page = await app.good("GET", "/scheduled", { status: "waiting", cursor });
  const now = await app.all("scheduled", "/scheduled", { status: "waiting" });
  assert.deepEqual(ids(now), ["sch_33", "sch_34", "sch_30", "sch_31", "sch_32"]);
  assert.deepEqual(ids(page.scheduled as { id: string }[]), [
    "sch_34",
    "sch_30",
    "sch_31",
    "sch_32",
  ]);
});

test("rule_37: the pages of conversations go from channels to direct ones", async (context) => {
  const app = await started(context);
  const channels = numbered("room", 1, 30).map((name) => ({ name, topic: "", members: [ANN] }));
  await app.reset({ channels });
  await app.send({ to: BEN, text: "Hi" });
  const first = await app.good("GET", "/conversations");
  assert.deepEqual(ids(first.conversations as { id: string }[]), numbered("ch", 1, 30));
  await app.send({ to: "cara@test.example", text: "Hi" });
  const rest = await app.good("GET", "/conversations", { cursor: cursorOf(first) });
  assert.deepEqual(ids(rest.conversations as { id: string }[]), ["dm_1", "dm_2"]);
});
