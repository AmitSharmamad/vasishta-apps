/** The test controls: what happens from outside, time, changes and reset; and the starting data. */

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { after, before, beforeEach, test } from "node:test";

import type { Call, Contact, Message } from "../src/forms.ts";
import { App, good, NOW, refused, SMALL } from "./app.ts";
import { later, Model } from "./model.ts";
import { allIds, calls, chats, count, events, position, see, whole } from "./wire.ts";

const app = new App();
before(() => app.start());
beforeEach(() => app.reset());
after(() => app.end());

type Data = typeof SMALL;
const FILE = join(import.meta.dirname, "..", "data", "pigeon.json");
const REAL = JSON.parse(readFileSync(FILE, "utf8")) as Data;

test("happen: each name needs its own fields and takes no others", async () => {
  const was = await whole(app);
  const contact_id = "con_1";
  for (const [name, fields] of [
    ["message", { contact_id }],
    ["message", { text: "x" }],
    ["message", { contact_id, text: "x", request_id: "r" }],
    ["delivered", { contact_id }],
    ["read", { message_id: "msg_1" }],
    ["ring", { contact_id }],
    ["ring", { contact_id, kind: "phone" }],
    ["cancel", {}],
    ["answer", { contact_id, call_id: "call_1" }],
    ["decline", { contact_id, kind: "voice" }],
    ["hang_up", { contact_id: 1 }],
    ["send", { chat_id: "chat_1", text: "x" }],
    ["delete", { message_id: "msg_1" }],
    ["pick_up", { call_id: "call_1" }],
    ["Message", { contact_id, text: "x" }],
  ] as const) {
    refused(await app.happen(name, fields), 400, "malformed");
  }
  refused(await app.control("POST", "/happen"), 400, "malformed");
  refused(await app.control("POST", "/happen", {}), 400, "malformed");
  assert.equal(await whole(app), was);
});

test("happen: an unknown contact, chat or message is not_found", async () => {
  await app.send();
  for (const [name, fields] of [
    ["message", { text: "x" }],
    ["delivered", { message_id: "msg_1" }],
    ["read", { message_id: "msg_1" }],
    ["ring", { kind: "voice" }],
    ["cancel", {}],
    ["answer", {}],
    ["decline", {}],
    ["hang_up", {}],
  ] as const) {
    refused(await app.happen(name, { contact_id: "con_9", ...fields }), 404, "not_found");
  }
  const contact_id = "con_1";
  const away = { contact_id, text: "x", chat_id: "chat_9" };
  refused(await app.happen("message", away), 404, "not_found");
  refused(await app.happen("read", { contact_id, message_id: "msg_9" }), 404, "not_found");
});

test("happen: a contact acts only in chats they are in, and on the user's messages", async () => {
  const { id } = await app.send("x", "chat_4");
  const { id: theirs } = await app.arrive();
  const was = await whole(app);
  for (const chat_id of ["chat_4", "chat_1"]) {
    const given = { contact_id: "con_3", text: "x", chat_id };
    refused(await app.happen("message", given), 422, "not_in_chat");
  }
  for (const name of ["delivered", "read"]) {
    const other = { contact_id: "con_3", message_id: id };
    refused(await app.happen(name, other), 422, "not_in_chat");
    const own = { contact_id: "con_1", message_id: theirs };
    refused(await app.happen(name, own), 403, "not_yours");
  }
  assert.equal(await whole(app), was);
  assert.equal((await app.arrive("y", "con_3")).chat_id, "chat_3");
});

test("happen: the answer is the message as REST shows it, or the call", async () => {
  const arrived = await app.arrive();
  assert.deepEqual(arrived, await see(app, arrived.id));
  const { id } = await app.send("x", "chat_4");
  const read = good(await app.happen("read", { contact_id: "con_2", message_id: id }));
  assert.deepEqual(read, await see(app, id));
  const call = await app.ring();
  assert.deepEqual(call, await app.seeCall(call.id));
});

test("happen: nothing of it happens by itself", async () => {
  const { id } = await app.send();
  app.wait(86_400);
  await app.time("2027-06-01T00:00:00Z");
  assert.deepEqual([(await see(app, id)).tick, await position(app)], ["sent", 1]);
});

test("time: only forward, and the same time changes nothing", async () => {
  await app.ring();
  const was = await whole(app);
  assert.deepEqual(good(await app.control("PUT", "/time", { now: NOW })), { now: NOW });
  refused(await app.control("PUT", "/time", { now: "2027-03-22T07:59:59Z" }), 422, "bad_time");
  for (const body of [{}, { now: "tomorrow" }, { now: 5 }, { now: NOW, more: 1 }, undefined]) {
    refused(await app.control("PUT", "/time", body), 400, "malformed");
  }
  assert.equal(await whole(app), was);
  const next = good(await app.control("PUT", "/time", { now: "2027-03-22T08:00:01Z" }));
  assert.deepEqual(next, { now: "2027-03-22T08:00:01Z" });
  assert.deepEqual(good(await app.control("GET", "/health")), next);
});

test("time: one big step gives the same data as many small ones", async () => {
  const play = async (steps: number): Promise<string> => {
    await app.reset();
    await app.send();
    await app.ring("con_1", { ring_seconds: 600 });
    for (const step of count(steps)) {
      await app.time(later(NOW, (step * 1200) / steps));
    }
    return whole(app);
  };
  const big = await play(1);
  assert.equal(await play(1200), big);
  assert.equal(await play(4), big);
});

test("changes: calls then messages, each by its number, with what was before", async () => {
  const history = [
    { at: "2027-03-22T07:30:00Z", name: "send", chat_id: "chat_1", text: "old" },
    { at: "2027-03-22T07:30:00Z", name: "message", contact_id: "con_1", text: "unread" },
    { at: "2027-03-22T07:30:00Z", name: "ring", contact_id: "con_1", kind: "voice" },
    { at: "2027-03-22T07:30:05Z", name: "pick_up", call_id: "call_1" },
  ];
  await app.reset({ history });
  assert.deepEqual(await app.changes(), []);
  const before = await app.seeCall("call_1");
  assert.equal(before.state, "connected");
  good(await app.happen("read", { contact_id: "con_1", message_id: "msg_1" }));
  good(await app.call("POST", "/chats/chat_1/read"));
  good(await app.happen("hang_up", { contact_id: "con_1" }));
  for (const each of count(9)) {
    await app.arrive(String(each), "con_2");
  }
  const people = [{ id: "con_1", delivered_at: null, read_at: null }];
  const sent = {
    id: "msg_1",
    chat_id: "chat_1",
    from_id: null,
    text: "old",
    answers_id: null,
    sent_at: "2027-03-22T07:30:00Z",
    deleted_at: null,
    read_at: null,
    people,
  };
  const got = { ...sent, id: "msg_2", from_id: "con_1", text: "unread", people: [] };
  const all = await app.changes();
  assert.deepEqual(all.slice(0, 3), [
    { kind: "call", id: "call_1", change: "changed", before, after: await app.seeCall("call_1") },
    {
      kind: "message",
      id: "msg_1",
      change: "changed",
      before: sent,
      after: { ...sent, people: [{ id: "con_1", delivered_at: NOW, read_at: NOW }] },
    },
    {
      kind: "message",
      id: "msg_2",
      change: "changed",
      before: got,
      after: { ...got, read_at: NOW },
    },
  ]);
  assert.deepEqual(
    all.slice(3).map((one) => [one.id, one.change, one.before]),
    count(9, 3).map((one) => [`msg_${String(one)}`, "added", null]),
  );
  await app.stop();
  await app.start();
  assert.deepEqual(await app.changes(), all);
});

test("reset: with nothing it loads the app's own data, whatever was there", async () => {
  await app.reset({ contacts: SMALL.contacts.slice(0, 2), now: "2030-01-01T00:00:00Z" });
  assert.equal((await chats(app)).length, 3);
  assert.deepEqual(good(await app.control("POST", "/reset")), { now: NOW });
  assert.deepEqual([(await chats(app)).length, await position(app)], [4, 0]);
});

test("reset: bad data is refused and changes nothing", async () => {
  await app.arrive();
  await app.ring();
  const was = await whole(app);
  const entry = { at: "2027-03-21T08:00:00Z", name: "message", contact_id: "con_1", text: "x" };
  for (const data of [
    {},
    { ...SMALL, more: 1 },
    { ...SMALL, now: "x" },
    { ...SMALL, user: {} },
    { ...SMALL, contacts: [{ name: "A" }] },
    { ...SMALL, groups: [{ name: "G", contact_ids: "con_1" }] },
    { ...SMALL, history: [{ ...entry, text: "" }] },
    { ...SMALL, history: [{ ...entry, name: "unknown" }] },
    { ...SMALL, history: [entry, { ...entry, contact_id: "con_9" }] },
    { ...SMALL, history: [entry, { ...entry, chat_id: "chat_2" }] },
    { ...SMALL, history: [entry, { ...entry, at: "2027-03-20T08:00:00Z" }] },
    { ...SMALL, history: [entry, { ...entry, at: "2027-03-23T08:00:00Z" }] },
    { ...SMALL, history: [{ at: entry.at, name: "hang_up", contact_id: "con_1" }] },
  ]) {
    const { status, text } = await app.control("POST", "/reset", data);
    assert.ok(status >= 400 && status < 500, text);
    assert.ok("error" in (JSON.parse(text) as object));
    assert.equal(await whole(app), was);
  }
});

test("reset: whatever is wrong in the history is bad_data, and the text says where", async () => {
  const entry = { at: "2027-03-21T08:00:00Z", name: "message", contact_id: "con_1", text: "x" };
  for (const wrong of [
    { ...entry, text: "" },
    { ...entry, name: "unknown" },
    { ...entry, at: "x" },
    { ...entry, more: 1 },
    { ...entry, contact_id: "con_9" },
    { ...entry, chat_id: "chat_2" },
    { ...entry, at: "2027-03-20T08:00:00Z" },
    { ...entry, at: "2027-03-23T08:00:00Z" },
    { at: entry.at, name: "hang_up", contact_id: "con_1" },
    null,
  ]) {
    const answer = await app.control("POST", "/reset", { ...SMALL, history: [entry, wrong] });
    refused(answer, 422, "bad_data");
    assert.ok(answer.text.includes("history.1"), answer.text);
  }
});

test("reset: the history is played through the rules, each entry at its time", async () => {
  const at = (minute: string): string => `2027-03-21T10:${minute}Z`;
  const history = [
    { at: at("00:00"), name: "ring", contact_id: "con_1", kind: "voice" },
    { at: at("05:00"), name: "call", contact_id: "con_2", kind: "video" },
    { at: at("05:10"), name: "ring", contact_id: "con_1", kind: "voice" },
    { at: at("05:20"), name: "answer", contact_id: "con_2" },
    { at: at("06:20"), name: "end", call_id: "call_2" },
    { at: at("07:00"), name: "ring", contact_id: "con_3", kind: "voice" },
    { at: at("07:05"), name: "turn_down", call_id: "call_4" },
    { at: at("08:00"), name: "send", chat_id: "chat_4", text: "hi" },
    { at: at("09:00"), name: "delete", message_id: "msg_1" },
    { at: at("10:00"), name: "call", contact_id: "con_1", kind: "voice" },
  ];
  await app.reset({ history });
  const all = (await calls(app)).calls.toReversed();
  assert.deepEqual(
    all.map((one) => [one.ending, one.ended_at, one.seconds]),
    [
      ["missed", at("00:30"), null],
      ["ended_by_user", at("06:20"), 60],
      ["busy", at("05:10"), null],
      ["declined_by_user", at("07:05"), null],
      ["not_answered", at("10:30"), null],
    ],
  );
  assert.equal((await see(app, "msg_1")).deleted_at, at("09:00"));
});

/** Every message in order, and every call. */
async function everything(): Promise<[Message[], Call[]]> {
  const numbers: number[] = [];
  for (const { id } of await chats(app)) {
    const ids = await allIds(app, `/chats/${id}/messages`);
    numbers.push(...ids.map((one) => Number(one.slice(4))));
  }
  const messages: Message[] = [];
  for (const number of numbers.toSorted((a, b) => a - b)) {
    messages.push(await see(app, `msg_${String(number)}`));
  }
  return [messages, (await calls(app)).calls];
}

test("starting data: the counts and facts that RULES.md states", async () => {
  await app.reset(REAL);
  assert.deepEqual(good(await app.control("GET", "/health")), { now: "2027-03-22T08:00:00Z" });
  const { contacts } = good(await app.call("GET", "/contacts")) as { contacts: Contact[] };
  assert.equal(contacts.length, 7);
  const rooms = await chats(app);
  assert.equal(rooms.filter((one) => one.kind === "direct").length, 7);
  assert.equal(rooms.filter((one) => one.kind === "group").length, 3);
  const [messages, all] = await everything();
  assert.ok(messages.length >= 330 && messages.length <= 350, String(messages.length));
  assert.ok(messages.every((one) => one.sent_at >= "2026-12-01T00:00:00Z" && one.sent_at <= NOW));
  const inMonth = count(4).map((one) => {
    const month = ["2026-12", "2027-01", "2027-02", "2027-03"][one - 1] ?? "";
    return messages.filter((message) => message.sent_at.startsWith(month)).length;
  });
  assert.equal(Math.max(...inMonth), inMonth[3]);
  assert.ok(rooms.some((one) => one.unread > 0));
  assert.ok(all.every((one) => one.state === "ended"));
  const { hello } = await app.live();
  assert.deepEqual([hello.call, hello.position], [null, 0]);
  assert.deepEqual([...new Set(all.map((one) => one.ending))].sort(), [
    "busy",
    "cancelled",
    "declined_by_contact",
    "declined_by_user",
    "ended_by_contact",
    "ended_by_user",
    "missed",
    "not_answered",
  ]);
  assert.deepEqual(await app.changes(), []);
});

test("starting data: the broken phone from the evening of 1 March to the evening of 3 March", async () => {
  await app.reset(REAL);
  const [messages, all] = await everything();
  const off = (time: string | null): boolean =>
    time !== null && time > "2027-03-01T19:30:00Z" && time < "2027-03-03T16:30:00Z";
  assert.equal(messages.filter((one) => one.from_user && off(one.sent_at)).length, 0);
  assert.equal(messages.filter((one) => !one.from_user && off(one.read_at)).length, 0);
  const then = all.filter((one) => off(one.started_at));
  assert.ok(then.length > 0 && then.every((one) => one.missed && one.direction === "incoming"));
  const waited = messages.filter((one) => !one.from_user && off(one.sent_at));
  assert.ok(waited.length > 0);
  const late = messages.filter((one) => waited.some((early) => early.id === one.answers?.id));
  assert.ok(late.length > 0 && late.every((one) => one.sent_at > "2027-03-03T16:30:00Z"));
});

test("starting data: the history played by the model gives the same data", async () => {
  await app.reset(REAL);
  const model = new Model(REAL);
  assert.deepEqual(await chats(app), model.chats());
  assert.deepEqual((await calls(app)).calls, model.calls.toReversed().slice(0, 50));
  for (const { id } of model.rooms) {
    assert.deepEqual(
      await allIds(app, `/chats/${id}/messages`),
      model.of(id).map((one) => one.id),
    );
  }
  for (const note of model.notes) {
    const { people, ...message } = await see(app, note.id);
    assert.deepEqual(message, model.shown(note));
    assert.deepEqual(
      people.map(({ id, delivered_at, read_at }) => ({ id, delivered_at, read_at })),
      note.people,
    );
  }
  assert.deepEqual(await events(app), []);
});

test("starting data: loading it twice gives the same, also after other things happened", async () => {
  await app.reset(REAL);
  const first = JSON.stringify([await whole(app), await everything()]);
  await app.arrive();
  await app.ring();
  await app.time("2027-04-01T00:00:00Z");
  await app.reset(REAL);
  assert.equal(JSON.stringify([await whole(app), await everything()]), first);
});
