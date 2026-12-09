/** Rules 1 to 6: who can do what where, joining, direct conversations and the order of lists. */

import assert from "node:assert/strict";
import { test } from "node:test";
import { ANN, BEN, CARA, SMALL, started } from "./helpers.ts";
import {
  after,
  conversation,
  conversations,
  heard,
  ids,
  listed,
  membership,
  numbered,
  shown,
  somebody,
  unchanged,
} from "./shared.ts";

test("rule_1: a channel the user is not in can be read and searched", async (context) => {
  const app = await started(context);
  const first = await heard(app, { to: "ch_2", text: "Renewal" });
  const reply = await heard(app, { thread: first.id, text: "Renewal signed" });
  assert.equal((await conversation(app, "ch_2")).member, false);
  assert.deepEqual(await listed(app, "ch_2"), [first.id]);
  assert.deepEqual((await app.good("GET", `/messages/${first.id}/thread`)).replies, [reply]);
  const found = await app.all("messages", "/search", { q: "renewal", conversation_id: "ch_2" });
  assert.deepEqual(ids(found), [reply.id, first.id]);
});

test("rule_2: one who was never in a channel can do nothing in it", async (context) => {
  const app = await started(context);
  const { id } = await heard(app, { to: "ch_2" });
  const send_at = after(60);
  await unchanged(app, "not_member", "POST", "/messages", { to: "ch_2", text: "x" });
  await unchanged(app, "not_member", "POST", "/messages", { thread: id, text: "x" });
  await unchanged(app, "not_member", "POST", "/scheduled", { to: "ch_2", text: "x", send_at });
  await unchanged(app, "not_member", "POST", "/scheduled", { thread: id, text: "x", send_at });
  const heart = { emoji: "heart", reacted: "true" };
  await unchanged(app, "not_member", "POST", `/messages/${id}/reactions`, heart);
});

test("rule_2: one who left can't change even their own messages", async (context) => {
  const app = await started(context);
  const { id } = await app.send({ to: "ch_1", text: "Mine" });
  const reactions = `/messages/${id}/reactions`;
  await app.good("POST", reactions, { emoji: "heart", reacted: "true" });
  await membership(app, "ch_1", false);
  await unchanged(app, "not_member", "PATCH", `/messages/${id}`, { text: "x" });
  await unchanged(app, "not_member", "PATCH", `/messages/${id}`, { text: "Mine" });
  await unchanged(app, "not_member", "DELETE", `/messages/${id}`);
  await unchanged(app, "not_member", "POST", reactions, { emoji: "heart", reacted: "false" });
  await membership(app, "ch_1", true);
  await app.good("PATCH", `/messages/${id}`, { text: "x" });
  await app.good("DELETE", `/messages/${id}`);
});

test("rule_3: joining puts the user last, and leaving takes them out", async (context) => {
  const app = await started(context);
  const joined = await membership(app, "ch_2", true);
  const sales = { id: "ch_2", kind: "channel", name: "sales", topic: "" };
  assert.deepEqual(joined.conversation, { ...sales, members: [BEN, CARA, ANN], member: true });
  const left = await membership(app, "ch_2", false);
  assert.deepEqual(left.conversation, { ...sales, members: [BEN, CARA], member: false });
  assert.deepEqual(await app.changes(), []);
  await membership(app, "ch_1", false);
  await membership(app, "ch_1", true);
  assert.deepEqual((await conversation(app, "ch_1")).members, [BEN, CARA, ANN]);
});

test("rule_3: joining or leaving again changes nothing", async (context) => {
  const app = await started(context);
  const first = await conversation(app, "ch_1");
  assert.deepEqual((await membership(app, "ch_1", true)).conversation, first);
  const second = await conversation(app, "ch_2");
  assert.deepEqual((await membership(app, "ch_2", false)).conversation, second);
  assert.deepEqual(await app.changes(), []);
});

test("rule_4: a direct conversation can't be joined or left", async (context) => {
  const app = await started(context);
  await app.send({ to: BEN, text: "Hi" });
  for (const member of ["true", "false"]) {
    await unchanged(app, "not_a_channel", "POST", "/conversations/dm_1/membership", { member });
  }
});

test("rule_4: each person has one direct conversation, whoever wrote first", async (context) => {
  const app = await started(context);
  assert.equal((await heard(app, { to: ANN })).conversation_id, "dm_1");
  assert.equal((await app.send({ to: BEN, text: "a" })).conversation_id, "dm_1");
  assert.equal((await app.send({ to: "dm_1", text: "b" })).conversation_id, "dm_1");
  assert.equal((await heard(app, { to: "dm_1" })).conversation_id, "dm_1");
  assert.equal((await app.send({ to: CARA, text: "c" })).conversation_id, "dm_2");
  const direct = await conversations(app, "direct");
  assert.deepEqual(
    direct.map(({ id, kind, name, topic, member }) => [id, kind, name, topic, member]),
    [
      ["dm_1", "direct", "Ben", "", true],
      ["dm_2", "direct", "Cara", "", true],
    ],
  );
  assert.deepEqual(direct[0]?.members.toSorted(), [ANN, BEN]);
});

test("rule_5: only scheduling also opens the direct conversation", async (context) => {
  const app = await started(context);
  const { conversation_id, conversation_name } = await app.schedule({
    to: CARA,
    text: "Later",
    send_at: after(60),
  });
  assert.deepEqual([conversation_id, conversation_name], ["dm_1", "Cara"]);
  assert.deepEqual(ids(await conversations(app, "direct")), ["dm_1"]);
  assert.deepEqual(await listed(app, "dm_1"), []);
});

test("rule_5: a refused call opens no conversation", async (context) => {
  const app = await started(context);
  await unchanged(app, "bad_text", "POST", "/messages", { to: BEN, text: " " });
  await unchanged(app, "bad_time", "POST", "/scheduled", { to: BEN, text: "x", send_at: after(0) });
  await unchanged(app, "unknown_person", "POST", "/messages", { to: ANN, text: "x" });
  await unchanged(app, "unknown_person", "POST", "/messages", {
    to: "dan@test.example",
    text: "x",
  });
  await unchanged(app, "not_found", "POST", "/messages", { to: "ch_4", text: "x" });
  await unchanged(app, "not_found", "POST", "/messages", { to: "dm_1", text: "x" });
  assert.deepEqual(await conversations(app, "direct"), []);
});

test("rule_6: ids are in the order of their number, channels first", async (context) => {
  const app = await started(context);
  const others = numbered("p", 1, 12).map(somebody);
  const channels = numbered("room", 1, 12).map((name) => ({ name, topic: "", members: [ANN] }));
  await app.reset({ people: [...others, ...SMALL.people], channels });
  for (const local of numbered("p", 12, 1)) {
    await app.send({ to: `${local}@test.example`, text: "Hi" });
  }
  const [rooms, direct] = [numbered("ch", 1, 12), numbered("dm", 1, 12)];
  assert.deepEqual(ids(await conversations(app)), [...rooms, ...direct]);
  assert.deepEqual(ids(await conversations(app, "channel")), rooms);
  assert.deepEqual(ids(await conversations(app, "direct")), direct);
  const people = await app.all("people", "/people");
  assert.deepEqual(people, [...others, ...SMALL.people]);
});

test("rule_6: a person is shown with every field", async (context) => {
  const app = await started(context);
  const { people, next_cursor } = await app.good("GET", "/people");
  assert.deepEqual([people, next_cursor], [SMALL.people, null]);
});

test("rule_2: replies in a channel that the user is in keep every field", async (context) => {
  const app = await started(context);
  const first = await heard(app, { to: "ch_1", text: "Hi @ann" });
  const reply = await app.send({ thread: first.id, text: "Yes", also_in_conversation: "true" });
  assert.deepEqual(reply, {
    id: "msg_2",
    conversation_id: "ch_1",
    conversation_name: "general",
    author: ANN,
    author_name: "Ann",
    text: "Yes",
    sent_at: after(0),
    edited_at: null,
    thread_id: "msg_1",
    also_in_conversation: true,
    replies: 0,
    last_reply_at: null,
    mentions: [],
    reactions: [],
    deleted: false,
  });
  const now = await shown(app, first.id);
  assert.deepEqual(now, { ...first, replies: 1, last_reply_at: after(0) });
  assert.deepEqual(first.mentions, [ANN]);
});
