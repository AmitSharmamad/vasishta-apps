/** The test controls: what others do, the time, reset and changes. */

import assert from "node:assert/strict";
import { test } from "node:test";
import { ANN, BEN, CARA, SMALL, messageOf, started } from "./helpers.ts";
import type { App } from "./helpers.ts";
import {
  NOW,
  after,
  conversations,
  heard,
  hooked,
  ids,
  listed,
  membership,
  notes,
  numbered,
  planned,
  shown,
  stopped,
} from "./shared.ts";

async function now(app: App): Promise<unknown> {
  return (await app.control("GET", "/health")).now;
}

test("happen: others obey the rules of sending", async (context) => {
  const app = await started(context);
  await heard(app, { to: "ch_1" });
  const ben = { person: BEN, text: "x" };
  await stopped(app, "bad_text", "message", { ...ben, to: "ch_1", text: " " });
  await stopped(app, "bad_text", "message", { ...ben, to: "ch_1", text: "x".repeat(4001) });
  await stopped(app, "not_member", "message", { ...ben, to: "ch_3" });
  await stopped(app, "not_found", "message", { ...ben, to: "ch_9" });
  await stopped(app, "not_found", "message", { ...ben, thread: "msg_9" });
  await stopped(app, "malformed", "message", { ...ben, to: "ch_1", thread: "msg_1" });
  await stopped(app, "malformed", "message", ben);
  await stopped(app, "malformed", "message", { ...ben, to: "ch_1", also_in_conversation: true });
  await stopped(app, "malformed", "message", { ...ben, to: "ch_1", colour: "red" });
  await stopped(app, "malformed", "message", { ...ben, person: ANN, to: "ch_1" });
  await stopped(app, "unknown_person", "message", {
    ...ben,
    person: "dan@test.example",
    to: "ch_1",
  });
  await stopped(app, "unknown_person", "message", { ...ben, to: BEN });
  const reply = await heard(app, { thread: "msg_1", also_in_conversation: true });
  assert.deepEqual([reply.thread_id, reply.also_in_conversation], ["msg_1", true]);
});

test("happen: nobody acts in a direct conversation of two others", async (context) => {
  const app = await started(context);
  await heard(app, { to: ANN });
  const cara = { person: CARA, text: "x" };
  await stopped(app, null, "message", { ...cara, to: "dm_1" });
  await stopped(app, null, "message", { ...cara, thread: "msg_1" });
  await stopped(app, null, "message", { ...cara, to: BEN });
  await stopped(app, null, "react", { person: CARA, message: "msg_1", emoji: "heart" });
});

test("happen: others obey the rules of editing, deleting and reacting", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_3", text: "Mine" });
  const { id } = await heard(app, { to: "ch_1", text: "Theirs" });
  await stopped(app, "malformed", "edit", { message: "msg_1", text: "x" });
  await stopped(app, "malformed", "delete", { message: "msg_1" });
  await stopped(app, "bad_text", "edit", { message: id, text: "\n" });
  await stopped(app, "not_found", "edit", { message: "msg_9", text: "x" });
  await stopped(app, "not_found", "delete", { message: "msg_9" });
  await stopped(app, "malformed", "react", { person: ANN, message: id, emoji: "heart" });
  await stopped(app, "not_member", "react", { person: BEN, message: "msg_1", emoji: "heart" });
  await app.forward(after(5));
  const same = messageOf(await app.happen("edit", { message: id, text: "Theirs" }));
  assert.equal(same.edited_at, null);
  const edited = messageOf(await app.happen("edit", { message: id, text: "Ask @ann" }));
  assert.deepEqual([edited.edited_at, edited.mentions], [after(5), [ANN]]);
  await heard(app, { thread: id });
  assert.deepEqual(await app.happen("delete", { message: id }), { done: "delete" });
  await stopped(app, "message_deleted", "edit", { message: id, text: "x" });
  await stopped(app, "message_deleted", "delete", { message: id });
  await stopped(app, "message_deleted", "react", { person: CARA, message: id, emoji: "heart" });
});

test("happen: one who left a channel can't change their messages there", async (context) => {
  const app = await started(context);
  const channels = [{ name: "general", topic: "", members: [ANN], left: [BEN] }];
  await app.reset({ channels, messages: notes(1) });
  await stopped(app, "not_member", "edit", { message: "msg_1", text: "x" });
  await stopped(app, "not_member", "delete", { message: "msg_1" });
  await stopped(app, "not_member", "react", { person: BEN, message: "msg_1", emoji: "heart" });
  await stopped(app, "not_member", "message", { person: BEN, thread: "msg_1", text: "x" });
});

test("happen: the name must be known and the fields right", async (context) => {
  const app = await started(context);
  await stopped(app, "malformed", "dance", {});
  await stopped(app, "malformed", "webhook_repeat", { x: 1 });
  await stopped(app, "malformed", "revoke_sign_in", { x: 1 });
  const { status, error } = await app.control("GET", "/nowhere");
  assert.deepEqual([status, error], [400, "not_found"]);
  const broken = await fetch(`${app.controls}/happen`, { method: "POST", body: "{" });
  assert.equal(broken.status, 400);
  const body = Buffer.from(JSON.stringify({ name: "message", person: BEN, to: "ch_1", text: "é" }));
  const latin = Buffer.from(body.toString("utf8"), "latin1");
  assert.equal(
    (await fetch(`${app.controls}/happen`, { method: "POST", body: latin })).status,
    400,
  );
  assert.equal((await fetch(`${app.controls}/happen`, { method: "POST", body })).status, 200);
});

test("time: it goes forward, stays, and never goes back", async (context) => {
  const app = await started(context);
  assert.equal(await now(app), NOW);
  await app.forward("2027-03-22T10:00:00+01:00");
  assert.equal(await now(app), "2027-03-22T09:00:00Z");
  await app.forward("2027-03-22T09:00:00Z");
  for (const one of ["2027-03-22T08:59:59Z", "2027-03-22T09:59:59+01:00"]) {
    const { status, error } = await app.control("PUT", "/time", { now: one });
    assert.deepEqual([status, error], [400, "bad_time"], one);
  }
  for (const body of [{}, { now: after(9999), x: 1 }, { now: 5 }]) {
    const { status, error } = await app.control("PUT", "/time", body);
    assert.deepEqual([status, error], [400, "malformed"], JSON.stringify(body));
  }
  assert.equal(await now(app), "2027-03-22T09:00:00Z");
  assert.deepEqual(await app.changes(), []);
});

test("reset: the starting data is back, with its time and its numbers", async (context) => {
  const [app, to] = await hooked(context);
  await app.send({ to: BEN, text: "x" });
  await app.schedule({ to: "ch_1", text: "x", send_at: after(10) });
  await membership(app, "ch_2", true);
  await app.happen("webhook_delay");
  await heard(app, { to: "ch_1" });
  await app.forward(after(100));
  assert.equal((await app.control("POST", "/reset")).status, 200);
  assert.equal(await now(app), NOW);
  assert.deepEqual([await app.changes(), await app.deliveries(), await planned(app)], [[], [], []]);
  assert.deepEqual(ids(await conversations(app)), numbered("ch", 1, 3));
  assert.equal((await heard(app, { to: "ch_1" })).id, "msg_1");
  assert.deepEqual([await app.deliveries(), to.events], [[], []]);
  assert.equal((await app.schedule({ to: "ch_1", text: "x", send_at: after(10) })).id, "sch_1");
});

test("reset: given data replaces it, and an empty reset brings the first back", async (context) => {
  const app = await started(context);
  await app.reset({ messages: notes(2), now: "2027-04-01T00:00:00Z" });
  assert.deepEqual(await listed(app), ["msg_2", "msg_1"]);
  assert.deepEqual(await app.changes(), []);
  await app.happen("edit", { message: "msg_1", text: "Edited" });
  const changes = await app.changes();
  await app.restart();
  assert.deepEqual(await app.changes(), changes);
  assert.equal(await now(app), "2027-04-01T00:00:00Z");
  await app.control("POST", "/reset");
  assert.deepEqual([await listed(app), await now(app)], [[], NOW]);
});

test("reset: bad data is refused and changes nothing", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "Still here" });
  const before = await app.changes();
  const wrong = [
    {},
    { ...SMALL, colour: "red" },
    { ...SMALL, messages: [...notes(1), { ...notes(1)[0], to: "nowhere" }] },
    { ...SMALL, messages: [{ ...notes(1)[0], at: after(1) }] },
  ];
  for (const data of wrong) assert.equal((await app.control("POST", "/reset", data)).status, 400);
  for (const body of ["null", "0", "[]", " ", "{", Buffer.from([0x22, 0xff, 0x22])]) {
    const { status } = await fetch(`${app.controls}/reset`, { method: "POST", body });
    assert.equal(status, 400, String(body));
  }
  assert.deepEqual(await app.changes(), before);
});

test("changes: every kind, in order, with before and after", async (context) => {
  const [app, to] = await hooked(context);
  await app.reset({ messages: notes(12) });
  const events = ["message.added"];
  await app.good("POST", "/webhooks", { url: to.url, secret: "long-enough", events });
  await app.send({ to: CARA, text: "New" });
  await app.send({ thread: "msg_12", text: "Reply" });
  await app.schedule({ to: "ch_1", text: "Later", send_at: after(9) });
  await app.happen("edit", { message: "msg_2", text: "Edited" });
  await app.happen("delete", { message: "msg_10" });
  await membership(app, "ch_2", true);
  const changes = await app.changes();
  assert.deepEqual(
    changes.map((one) => [one.kind, one.id, one.change]),
    [
      ["conversation", "ch_2", "changed"],
      ["conversation", "dm_1", "added"],
      ["message", "msg_2", "changed"],
      ["message", "msg_10", "deleted"],
      ["message", "msg_13", "added"],
      ["message", "msg_14", "added"],
      ["scheduled", "sch_1", "added"],
      ["webhook", "wh_1", "added"],
    ],
  );
  const [sales, direct, edited, deleted, , reply, later, hook] = changes;
  const channel = { id: "ch_2", kind: "channel", name: "sales", topic: "" };
  assert.deepEqual(sales?.before, { ...channel, members: [BEN, CARA] });
  assert.deepEqual(sales.after, { ...channel, members: [BEN, CARA, ANN] });
  assert.deepEqual([direct?.before, deleted?.after], [null, null]);
  const record = {
    id: "msg_2",
    conversation_id: "ch_1",
    author: BEN,
    text: "Note 2",
    sent_at: "2027-03-01T09:01:00Z",
    edited_at: null,
    thread_id: null,
    also_in_conversation: false,
    reactions: [],
    deleted: false,
  };
  assert.deepEqual(edited?.before, record);
  assert.deepEqual(edited.after, { ...record, text: "Edited", edited_at: NOW });
  const written = { author: ANN, text: "Reply", sent_at: NOW, thread_id: "msg_12" };
  assert.deepEqual(reply?.after, { ...record, ...written, id: "msg_14" });
  assert.deepEqual(later?.after, {
    id: "sch_1",
    conversation_id: "ch_1",
    thread_id: null,
    also_in_conversation: false,
    text: "Later",
    created_at: NOW,
    send_at: after(9),
    status: "waiting",
    message_id: null,
    failure: null,
  });
  assert.deepEqual(hook?.after, { id: "wh_1", url: to.url, events });
});

test("changes: what was undone is no change", async (context) => {
  const app = await started(context);
  await app.reset({ messages: notes(1) });
  const path = "/messages/msg_1/reactions";
  await app.good("POST", path, { emoji: "heart", reacted: "true" });
  assert.equal((await app.changes()).length, 1);
  await app.good("POST", path, { emoji: "heart", reacted: "false" });
  await membership(app, "ch_2", true);
  await membership(app, "ch_2", false);
  assert.deepEqual(await app.changes(), []);
  await app.happen("edit", { message: "msg_1", text: "x" });
  await app.happen("edit", { message: "msg_1", text: "Note 1" });
  assert.equal((await shown(app, "msg_1")).edited_at, NOW);
  assert.equal((await app.changes()).length, 1);
});
