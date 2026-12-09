/** The real starting data, as RULES.md describes it: counts and structure, never wording. */

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import type { TestContext } from "node:test";
import { messageOf, started } from "./helpers.ts";
import type { App } from "./helpers.ts";
import { conversations, ids, numbered, planned } from "./shared.ts";
import type { Person, ShownMessage } from "../src/shapes.ts";

const MAYA = "maya@halden.example";
const FILE = new URL("../data/chat.json", import.meta.url);

async function real(context: TestContext): Promise<App> {
  const app = await started(context);
  const data = JSON.parse(readFileSync(FILE, "utf8")) as object;
  const { status, now } = await app.control("POST", "/reset", data);
  assert.deepEqual([status, now], [200, "2027-03-22T08:00:00Z"]);
  return app;
}

/** Every message there is, from the threads of every conversation. */
async function everyMessage(app: App): Promise<ShownMessage[]> {
  const found = new Map<string, ShownMessage>();
  for (const { id } of await conversations(app)) {
    const here = (await app.all("messages", `/conversations/${id}/messages`)) as ShownMessage[];
    for (const one of here) {
      found.set(one.id, one);
      const replies = await app.all("replies", `/messages/${one.id}/thread`);
      for (const reply of replies as ShownMessage[]) found.set(reply.id, reply);
    }
  }
  const number = ({ id }: ShownMessage) => Number(id.split("_")[1]);
  return [...found.values()].sort((one, other) => number(one) - number(other));
}

test("start: eight people in four cities, and Maya is the user", async (context) => {
  const app = await real(context);
  const people = (await app.all("people", "/people")) as unknown as Person[];
  assert.equal(people.length, 8);
  assert.deepEqual(
    new Set(people.map((one) => one.time_zone)),
    new Set(["Europe/Berlin", "Europe/London", "Asia/Kolkata", "America/New_York"]),
  );
  const maya = people.find((one) => one.email === MAYA);
  assert.deepEqual([maya?.name, maya?.role], ["Maya Lindqvist", "Product lead"]);
  const sent = messageOf(await app.good("POST", "/messages", { to: "ch_1", text: "x" }));
  assert.equal(sent.author, MAYA);
});

test("start: eight channels, two without Maya, and five direct conversations", async (context) => {
  const app = await real(context);
  const channels = await conversations(app, "channel");
  const direct = await conversations(app, "direct");
  assert.deepEqual(ids(channels), numbered("ch", 1, 8));
  assert.deepEqual(ids(direct), numbered("dm", 1, 5));
  assert.equal(channels.filter((one) => !one.member).length, 2);
  for (const one of direct) assert.ok(one.members.length === 2 && one.members.includes(MAYA));
  assert.equal(new Set(direct.flatMap((one) => one.members)).size, 6);
  const { messages } = await app.good("GET", "/search", { q: "a", author: MAYA });
  assert.equal(messages?.length, 30);
  const written = [];
  for (const { id } of channels.filter((one) => !one.member)) {
    const fields = { q: "e", author: MAYA, conversation_id: id };
    written.push((await app.all("messages", "/search", fields)).length > 0);
  }
  assert.deepEqual(written.toSorted(), [false, true]);
});

test("start: about 250 messages since 1 March that keep the rules", async (context) => {
  const app = await real(context);
  const all = await everyMessage(app);
  assert.ok(all.length >= 240 && all.length <= 260, String(all.length));
  const members = new Map((await conversations(app)).map((one) => [one.id, one.members]));
  let last = "2027-03-01T00:00:00Z";
  for (const one of all) {
    assert.ok(one.sent_at >= last, one.id);
    last = one.sent_at;
    const isIn = members.get(one.conversation_id)?.includes(one.author) ?? false;
    assert.ok(isIn || one.author === MAYA, one.id);
  }
  assert.ok(last <= "2027-03-22T08:00:00Z");
  assert.ok(all.some((one) => one.edited_at !== null));
  assert.ok(all.some((one) => one.reactions.length > 0));
  assert.ok(all.some((one) => one.mentions.includes(MAYA)));
  const empty = all.filter((one) => one.deleted);
  assert.equal(empty.length, 1);
  assert.ok((empty[0]?.replies ?? 0) > 0 && empty[0]?.text === "");
});

test("start: three scheduled messages wait, one was sent and one cancelled", async (context) => {
  const app = await real(context);
  const all = await planned(app);
  assert.deepEqual(all.map((one) => one.status).toSorted(), [
    "cancelled",
    "sent",
    "waiting",
    "waiting",
    "waiting",
  ]);
  const sent = all.find((one) => one.status === "sent");
  const thread = await app.good("GET", `/messages/${sent?.message_id ?? ""}/thread`);
  assert.deepEqual([thread.first?.sent_at, thread.first?.text], [sent?.send_at, sent?.text]);
  for (const one of all) {
    if (one.status === "waiting") assert.ok(one.send_at > "2027-03-22T08:00:00Z");
  }
});

test("start: loading it twice gives the same", async (context) => {
  const ends = [];
  for (const round of [1, 2]) {
    const app = await real(context);
    assert.deepEqual(await app.changes(), [], String(round));
    await app.forward("2027-06-01T00:00:00Z");
    ends.push([await everyMessage(app), await planned(app), await app.changes()]);
  }
  assert.deepEqual(ends[0], ends[1]);
});
