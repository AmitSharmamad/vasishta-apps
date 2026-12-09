/** Rules 29 to 34: when scheduled messages go out, fail, or are cancelled. */

import assert from "node:assert/strict";
import { test } from "node:test";
import { ANN, BEN, CARA, started } from "./helpers.ts";
import type { App } from "./helpers.ts";
import {
  after,
  conversation,
  heard,
  ids,
  listed,
  membership,
  numbered,
  plan,
  planned,
  shown,
  unchanged,
} from "./shared.ts";

const hello = { to: "ch_1", text: "Hello" };

/** What became of a scheduled message. */
async function outcome(app: App, id: string): Promise<(string | null)[]> {
  const { status, message_id, failure } = await plan(app, id);
  return [status, message_id, failure];
}

test("rule_29: the time comes back in UTC", async (context) => {
  const app = await started(context);
  const times = [
    ["2027-03-23T09:00:00+01:00", "2027-03-23T08:00:00Z"],
    ["2027-03-23T09:00:00Z", "2027-03-23T09:00:00Z"],
    ["2027-03-23T01:00:00+05:30", "2027-03-22T19:30:00Z"],
    ["2027-03-31T20:15:07-07:00", "2027-04-01T03:15:07Z"],
  ];
  for (const [send_at = "", utc] of times) {
    assert.equal((await app.schedule({ ...hello, send_at })).send_at, utc);
  }
});

test("rule_29: a time written otherwise is refused", async (context) => {
  const app = await started(context);
  const wrong = [
    "2027-03-23T09:00:00",
    "2027-03-23T09:00Z",
    "2027-03-23",
    "2027-03-23T09:00:00.000Z",
    "2027-03-23 09:00:00Z",
    "2027-03-23T09:00:00 01:00",
    "2027-04-31T09:00:00Z",
    "2027-13-01T09:00:00Z",
    "2027-03-23T25:00:00Z",
    "2027-03-23T09:60:00Z",
    "2027-03-23T09:00:60Z",
    "2027-03-23T09:00:00+01:60",
    "2027-3-23T09:00:00Z",
    " 2027-03-23T09:00:00Z",
    "2027-03-23T09:00:00Z\n",
    "1805792400",
    "tomorrow",
  ];
  for (const send_at of wrong) {
    await unchanged(app, "bad_time", "POST", "/scheduled", { ...hello, send_at });
    const { status, error } = await app.control("PUT", "/time", { now: send_at });
    assert.deepEqual([status, error], [400, "bad_time"], send_at);
  }
});

test("rule_29: later than now, and 120 days at most", async (context) => {
  const app = await started(context);
  for (const send_at of [
    "2027-03-22T08:00:01Z",
    "2027-07-20T08:00:00Z",
    "2027-07-20T10:00:00+02:00",
  ]) {
    await app.schedule({ ...hello, send_at });
  }
  const wrong = [
    "2027-03-22T07:59:59Z",
    "2027-03-22T08:00:00Z",
    "2027-03-22T09:00:00+01:00",
    "2027-03-22T13:29:00+05:30",
    "2027-07-20T08:00:01Z",
    "2027-07-20T08:00:00-00:01",
  ];
  for (const send_at of wrong) {
    await unchanged(app, "bad_time", "POST", "/scheduled", { ...hello, send_at });
  }
  await app.forward(after(1));
  await app.schedule({ ...hello, send_at: "2027-07-20T08:00:01Z" });
});

test("rule_30: it goes out when its time is reached, not a second before", async (context) => {
  const app = await started(context);
  const made = await app.schedule({ ...hello, send_at: after(60) });
  const wanted = {
    id: "sch_1",
    conversation_id: "ch_1",
    conversation_name: "general",
    thread_id: null,
    also_in_conversation: false,
    text: "Hello",
    created_at: after(0),
    send_at: after(60),
    status: "waiting",
    message_id: null,
    failure: null,
  };
  assert.deepEqual(made, wanted);
  await app.forward(after(59));
  assert.deepEqual([await plan(app, "sch_1"), await listed(app)], [made, []]);
  await app.forward(after(60));
  assert.deepEqual(await plan(app, "sch_1"), { ...wanted, status: "sent", message_id: "msg_1" });
  const { sent_at, author, text, edited_at } = await shown(app, "msg_1");
  assert.deepEqual([sent_at, author, text, edited_at], [after(60), ANN, "Hello", null]);
});

test("rule_30: in one big step each has its own time, in the right order", async (context) => {
  const app = await started(context);
  for (const seconds of [30, 10, 20, 10, 30, 10]) {
    await app.schedule({ to: "ch_1", text: "Due", send_at: after(seconds) });
  }
  await app.forward(after(1000));
  const sent = (await planned(app)).map((one) => [one.id, one.message_id, one.send_at]);
  assert.deepEqual(sent, [
    ["sch_2", "msg_1", after(10)],
    ["sch_4", "msg_2", after(10)],
    ["sch_6", "msg_3", after(10)],
    ["sch_3", "msg_4", after(20)],
    ["sch_1", "msg_5", after(30)],
    ["sch_5", "msg_6", after(30)],
  ]);
  for (const [, id, at] of sent) assert.equal((await shown(app, id ?? "")).sent_at, at);
});

test("rule_30: more than ten due at once go out by number", async (context) => {
  const app = await started(context);
  for (const text of numbered("text", 1, 12)) {
    await app.schedule({ to: "ch_1", text, send_at: after(10) });
  }
  await app.forward(after(10));
  const { messages } = await app.good("GET", "/conversations/ch_1/messages");
  assert.deepEqual(
    messages?.map((one) => one.text),
    numbered("text", 12, 1),
  );
});

test("rule_30: a scheduled reply goes to its thread, and to the conversation", async (context) => {
  const app = await started(context);
  await heard(app, { to: "ch_1" });
  const reply = { thread: "msg_1", text: "Hi @cara", send_at: after(10) };
  await app.schedule({ ...reply, also_in_conversation: "true" });
  await app.schedule(reply);
  await app.forward(after(10));
  const { first, replies } = await app.good("GET", "/messages/msg_1/thread");
  assert.deepEqual([first?.replies, first?.last_reply_at], [2, after(10)]);
  assert.deepEqual(
    replies?.map((one) => [one.id, one.thread_id, one.also_in_conversation, one.mentions[0]]),
    [
      ["msg_2", "msg_1", true, CARA],
      ["msg_3", "msg_1", false, CARA],
    ],
  );
  assert.deepEqual(await listed(app), ["msg_2", "msg_1"]);
});

test("rule_30: a sent message can be changed and deleted like any other", async (context) => {
  const app = await started(context);
  await app.schedule({ ...hello, send_at: after(10) });
  await app.forward(after(10));
  await app.good("PATCH", "/messages/msg_1", { text: "Changed" });
  assert.equal((await plan(app, "sch_1")).text, "Hello");
  await app.good("DELETE", "/messages/msg_1");
  assert.deepEqual(await outcome(app, "sch_1"), ["sent", "msg_1", null]);
});

test("rule_31: out of the channel, it fails with not_member", async (context) => {
  const app = await started(context);
  await heard(app, { to: "ch_1" });
  await app.schedule({ ...hello, send_at: after(10) });
  await app.schedule({ thread: "msg_1", text: "Reply", send_at: after(10) });
  await membership(app, "ch_1", false);
  await app.forward(after(10));
  assert.deepEqual(await outcome(app, "sch_1"), ["failed", null, "not_member"]);
  assert.deepEqual(await outcome(app, "sch_2"), ["failed", null, "not_member"]);
  assert.deepEqual(await listed(app), ["msg_1"]);
});

test("rule_31: with the first message gone, a reply fails with not_found", async (context) => {
  const app = await started(context);
  await heard(app, { to: "ch_1" });
  await app.schedule({ thread: "msg_1", text: "Reply", send_at: after(10) });
  await app.schedule({ thread: "msg_1", text: "Reply", send_at: after(20) });
  await app.happen("delete", { message: "msg_1" });
  await app.forward(after(10));
  assert.deepEqual(await outcome(app, "sch_1"), ["failed", null, "not_found"]);
  assert.deepEqual(await outcome(app, "sch_2"), ["waiting", null, null]);
  await membership(app, "ch_1", false);
  await app.forward(after(20));
  assert.deepEqual(await outcome(app, "sch_2"), ["failed", null, "not_found"]);
});

test("rule_31: an empty place does not stop a reply", async (context) => {
  const app = await started(context);
  await heard(app, { to: "ch_1" });
  await heard(app, { thread: "msg_1" });
  await app.schedule({ thread: "msg_2", text: "Reply", send_at: after(10) });
  await app.happen("delete", { message: "msg_1" });
  await app.schedule({ thread: "msg_1", text: "Reply", send_at: after(10) });
  await app.forward(after(10));
  assert.deepEqual(await outcome(app, "sch_1"), ["sent", "msg_3", null]);
  assert.deepEqual(await outcome(app, "sch_2"), ["sent", "msg_4", null]);
  assert.equal((await shown(app, "msg_1")).replies, 3);
});

test("rule_31: a waiting reply does not keep an empty place", async (context) => {
  const app = await started(context);
  await heard(app, { to: "ch_1" });
  await heard(app, { thread: "msg_1" });
  await app.schedule({ thread: "msg_2", text: "Reply", send_at: after(10) });
  await app.happen("delete", { message: "msg_1" });
  await app.happen("delete", { message: "msg_2" });
  assert.deepEqual(await listed(app), []);
  await app.forward(after(10));
  assert.deepEqual(await outcome(app, "sch_1"), ["failed", null, "not_found"]);
});

test("rule_31: only the first message counts, not the reply that was named", async (context) => {
  const app = await started(context);
  await heard(app, { to: "ch_1" });
  await heard(app, { thread: "msg_1" });
  await app.schedule({ thread: "msg_2", text: "Reply", send_at: after(10) });
  await app.happen("delete", { message: "msg_2" });
  await app.forward(after(10));
  assert.deepEqual(await outcome(app, "sch_1"), ["sent", "msg_3", null]);
});

test("rule_32: a failed message is never tried again", async (context) => {
  const app = await started(context);
  await app.schedule({ ...hello, send_at: after(10) });
  await membership(app, "ch_1", false);
  await app.forward(after(10));
  await membership(app, "ch_1", true);
  await app.restart();
  await app.forward(after(1000));
  assert.deepEqual(await outcome(app, "sch_1"), ["failed", null, "not_member"]);
  assert.deepEqual(await listed(app), []);
});

test("rule_32: a user who is back in time has it sent", async (context) => {
  const app = await started(context);
  await app.schedule({ ...hello, send_at: after(10) });
  await membership(app, "ch_1", false);
  await app.forward(after(9));
  assert.deepEqual(await outcome(app, "sch_1"), ["waiting", null, null]);
  await membership(app, "ch_1", true);
  await app.forward(after(10));
  assert.deepEqual(await outcome(app, "sch_1"), ["sent", "msg_1", null]);
});

test("rule_33: only a waiting message can be cancelled", async (context) => {
  const app = await started(context);
  for (const seconds of [10, 20, 30]) await app.schedule({ ...hello, send_at: after(seconds) });
  const before = await plan(app, "sch_3");
  const { scheduled } = await app.good("POST", "/scheduled/sch_3/cancel");
  assert.deepEqual(scheduled, { ...before, status: "cancelled" });
  await app.forward(after(10));
  await membership(app, "ch_1", false);
  await app.forward(after(30));
  const all = (await planned(app)).map((one) => [one.status, one.message_id, one.failure]);
  assert.deepEqual(all, [
    ["sent", "msg_1", null],
    ["failed", null, "not_member"],
    ["cancelled", null, null],
  ]);
  for (const id of numbered("sch", 1, 3)) {
    await unchanged(app, "not_waiting", "POST", `/scheduled/${id}/cancel`);
  }
  await unchanged(app, "not_found", "POST", "/scheduled/sch_4/cancel");
  await unchanged(app, "not_found", "POST", "/scheduled/msg_1/cancel");
});

test("rule_33: one for a channel the user has left can be cancelled", async (context) => {
  const app = await started(context);
  await app.schedule({ ...hello, send_at: after(10) });
  await membership(app, "ch_1", false);
  await app.good("POST", "/scheduled/sch_1/cancel");
  await membership(app, "ch_1", true);
  await app.forward(after(1000));
  assert.deepEqual(await outcome(app, "sch_1"), ["cancelled", null, null]);
  assert.deepEqual(await listed(app), []);
});

test("rule_34: every status stays in the list, by time and then by number", async (context) => {
  const app = await started(context);
  for (const seconds of [50, 40, 40, 10, 40, 40, 40, 40, 40, 40, 40]) {
    await app.schedule({ ...hello, send_at: after(seconds) });
  }
  await app.good("POST", "/scheduled/sch_3/cancel");
  await app.forward(after(10));
  const rest = ["sch_2", ...numbered("sch", 5, 11), "sch_1"];
  assert.deepEqual(ids(await planned(app)), ["sch_4", "sch_2", "sch_3", ...rest.slice(1)]);
  assert.deepEqual(ids(await planned(app, "waiting")), rest);
  assert.deepEqual(ids(await planned(app, "sent")), ["sch_4"]);
  assert.deepEqual(ids(await planned(app, "cancelled")), ["sch_3"]);
  assert.deepEqual(ids(await planned(app, "failed")), []);
  await unchanged(app, "not_found", "PATCH", "/scheduled/sch_1", { text: "x" });
  await unchanged(app, "not_found", "DELETE", "/scheduled/sch_1");
});

test("rule_30: one big time step is equal to many small ones", async (context) => {
  const ends = [];
  for (const steps of [[100], [1, 9, 10, 11, 29, 30, 31, 50, 99, 100]]) {
    const app = await started(context);
    await heard(app, { to: "ch_1" });
    await heard(app, { to: "ch_1" });
    for (const seconds of [50, 10, 30, 10, 31]) {
      await app.schedule({ ...hello, send_at: after(seconds) });
      await app.schedule({ thread: "msg_2", text: "Reply", send_at: after(seconds) });
      await app.schedule({ to: BEN, text: "Direct", send_at: after(seconds) });
      await app.schedule({ to: "ch_3", text: "Design", send_at: after(seconds) });
    }
    await app.good("POST", "/scheduled/sch_5/cancel");
    await app.happen("delete", { message: "msg_2" });
    await membership(app, "ch_3", false);
    for (const seconds of steps) await app.forward(after(seconds));
    ends.push([
      await app.changes(),
      await planned(app),
      await listed(app),
      await listed(app, "dm_1"),
    ]);
    assert.equal((await planned(app, "waiting")).length, 0);
  }
  assert.deepEqual(ends[0], ends[1]);
});

test("rule_2: scheduling needs the user in the channel at that moment", async (context) => {
  const app = await started(context);
  await membership(app, "ch_1", false);
  await unchanged(app, "not_member", "POST", "/scheduled", { ...hello, send_at: after(10) });
  assert.equal((await conversation(app, "ch_1")).member, false);
});
