/** Rules 38 to 40, sign-in, the order of the errors, requests side by side, and restarts. */

import assert from "node:assert/strict";
import { connect } from "node:net";
import { text } from "node:stream/consumers";
import { test } from "node:test";
import { ANN, BEN, CARA, TOKEN, messageOf, started } from "./helpers.ts";
import type { App, Body } from "./helpers.ts";
import {
  FORM,
  after,
  bare,
  conversation,
  conversations,
  heard,
  ids,
  listed,
  membership,
  numbered,
  planned,
  shown,
  unchanged,
} from "./shared.ts";

function isRefused(body: Body, code: string, said: string): void {
  assert.deepEqual([body.ok, body.error, typeof body.message], [false, code, "string"], said);
}

async function posted(app: App, path: string, body: string, headers: object = FORM): Promise<Body> {
  const { status, body: answer } = await app.raw(path, {
    method: "POST",
    body,
    headers: { ...headers },
  });
  assert.equal(status, 200);
  return answer;
}

test("rule_38: fields in the wrong place are refused", async (context) => {
  const app = await started(context);
  const { id } = await app.send({ to: "ch_1", text: "First" });
  await app.schedule({ to: "ch_1", text: "x", send_at: after(60) });
  const before = await app.changes();
  const wrong: [string, string, string][] = [
    ["GET", "/search", "q=first"],
    ["GET", "/conversations", "kind=channel"],
    ["GET", "/conversations?kind=channel", "kind=channel"],
    ["DELETE", `/messages/${id}`, "text=x"],
    ["POST", "/messages?to=ch_1", "text=x"],
    ["POST", "/messages?to=ch_1&text=x", ""],
    ["POST", "/messages?text=x", "to=ch_1&text=x"],
    ["PATCH", `/messages/${id}?text=x`, ""],
    ["POST", "/scheduled/sch_1/cancel?x=1", ""],
    ["POST", "/scheduled/sch_1/cancel", "x=1"],
  ];
  for (const [method, path, body] of wrong) {
    isRefused(await bare(app, method, path, body), "malformed", `${method} ${path} ${body}`);
  }
  assert.deepEqual(await app.changes(), before);
});

test("rule_38: only form data is taken", async (context) => {
  const app = await started(context);
  const text = "to=ch_1&text=x";
  for (const type of ["application/json", "text/plain", "multipart/form-data; boundary=x"]) {
    isRefused(await posted(app, "/messages", text, { "Content-Type": type }), "malformed", type);
  }
  const json = JSON.stringify({ to: "ch_1", text: "x" });
  isRefused(await posted(app, "/messages", json), "malformed", "JSON as form data");
  assert.deepEqual(await listed(app), []);
  const type = { "Content-Type": "application/x-www-form-urlencoded; charset=UTF-8" };
  assert.equal(messageOf(await posted(app, "/messages", text, type)).text, "x");
});

test("rule_38: in form data a plus is a space", async (context) => {
  const app = await started(context);
  assert.equal(messageOf(await posted(app, "/messages", "to=ch_1&text=a+%2B+b")).text, "a + b");
  const at = "to=ch_1&text=x&send_at=2027-03-23T09:00:00";
  isRefused(await posted(app, "/scheduled", `${at}+01:00`), "bad_time", "plus");
  assert.equal((await posted(app, "/scheduled", `${at}%2B01:00`)).ok, true);
});

test("malformed: what is not UTF-8 is refused, never sent as other signs", async (context) => {
  const app = await started(context);
  const raw = async (body: string | Buffer) =>
    (await app.raw("/messages", { method: "POST", body, headers: FORM })).body;
  for (const text of ["In%EAs", "%F0%9F%98", "%ED%A0%BD", "%EF%BF%BD+%FF", "100%+In%EAs"]) {
    isRefused(await raw(`to=ch_1&text=${text}`), "malformed", text);
    isRefused((await app.raw(`/search?q=${text}`)).body, "malformed", text);
  }
  isRefused(await raw(Buffer.from("to=ch_1&text=Inês", "latin1")), "malformed", "bytes");
  assert.deepEqual(await listed(app), []);
  assert.equal(messageOf(await raw("to=ch_1&text=Inês+100%+In%C3%AAs")).text, "Inês 100% Inês");
  assert.equal(messageOf(await raw("to=ch_1&text=😀+100%+%C3%AA")).text, "😀 100% ê");
  assert.equal(messageOf(await raw("to=ch_1&text=%EF%BF%BD")).text, "\ufffd");
});

/** The status and body that come back for a first line which no HTTP library would send. */
async function answered(address: string, line: string): Promise<[string, Body]> {
  const { hostname, port } = new URL(address);
  const socket = connect(Number(port), hostname);
  socket.write(`${line} HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer ${TOKEN}\r\n\r\n`);
  const [head = "", body = ""] = (await text(socket)).split("\r\n\r\n");
  return [head.split(" ")[1] ?? "", JSON.parse(body) as Body];
}

test("malformed: a request that is no right HTTP is told so as well", async (context) => {
  const app = await started(context);
  for (const path of ["/search?q=Inês", "/search?q=a b", `/search?q=${"x".repeat(20_000)}`]) {
    const [status, body] = await answered(app.address, `GET ${path}`);
    assert.equal(status, "200");
    isRefused(body, "malformed", path);
    const [refused, said] = await answered(app.controls, `GET ${path}`);
    assert.equal(refused, "400");
    isRefused(said, "malformed", path);
  }
  await app.good("GET", "/people");
});

test("rule_39: a field with ? before its name is an unknown one", async (context) => {
  const app = await started(context);
  isRefused(await posted(app, "/messages", "?to=ch_1&text=x"), "malformed", "body");
  isRefused((await app.raw("/search??q=x")).body, "malformed", "query");
  assert.deepEqual(await app.changes(), []);
  await app.good("GET", "/search", { q: "?" });
});

test("malformed: a body has 100,000 bytes at most", async (context) => {
  const app = await started(context);
  const start = "to=ch_1&text=";
  const room = 100_000 - start.length;
  isRefused(await posted(app, "/messages", start + "x".repeat(room)), "bad_text", "100,000");
  isRefused(await posted(app, "/messages", start + "x".repeat(room + 1)), "malformed", "100,001");
  isRefused(await posted(app, "/messages", start + "é".repeat(49_000)), "bad_text", "98,013");
  isRefused(await posted(app, "/messages", start + "é".repeat(50_000)), "malformed", "100,013");
  isRefused(await posted(app, "/messages", start + "x".repeat(3_000_000)), "malformed", "big");
  assert.deepEqual(await listed(app), []);
});

test("rule_39: an unknown field is refused by every operation", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "First" });
  await app.schedule({ to: "ch_1", text: "x", send_at: after(60) });
  const reaction = { emoji: "heart", reacted: "true" };
  const hook = { url: "http://127.0.0.1:1/", secret: "long-enough", events: "message.added" };
  const calls: [string, string, Record<string, string>][] = [
    ["GET", "/people", {}],
    ["GET", "/conversations", {}],
    ["POST", "/conversations/ch_2/membership", { member: "true" }],
    ["GET", "/conversations/ch_1/messages", {}],
    ["GET", "/messages/msg_1/thread", {}],
    ["GET", "/search", { q: "x" }],
    ["POST", "/messages", { to: "ch_1", text: "x" }],
    ["PATCH", "/messages/msg_1", { text: "x" }],
    ["DELETE", "/messages/msg_1", {}],
    ["POST", "/messages/msg_1/reactions", reaction],
    ["POST", "/scheduled", { to: "ch_1", text: "x", send_at: after(60) }],
    ["GET", "/scheduled", {}],
    ["POST", "/scheduled/sch_1/cancel", {}],
    ["POST", "/webhooks", hook],
    ["DELETE", "/webhooks/wh_1", {}],
  ];
  for (const [method, path, fields] of calls) {
    for (const name of ["limit", "constructor", "__proto__", "id", "Text"]) {
      const more = Object.fromEntries([...Object.entries(fields), [name, "1"]]);
      await unchanged(app, "malformed", method, path, more);
    }
  }
});

test("rule_39: a field given twice is refused", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "First" });
  const twice = ["a", "b"];
  await unchanged(app, "malformed", "GET", "/search", { q: twice });
  await unchanged(app, "malformed", "GET", "/search", { q: ["a", "a"] });
  await unchanged(app, "malformed", "GET", "/conversations", { kind: ["channel", "channel"] });
  await unchanged(app, "malformed", "POST", "/messages", { to: "ch_1", text: twice });
  await unchanged(app, "malformed", "POST", "/messages", { to: ["ch_1", "ch_3"], text: "x" });
  await unchanged(app, "malformed", "PATCH", "/messages/msg_1", { text: twice });
});

test("rule_39: an empty value counts as not given", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "First" });
  const nothing = { author: "", conversation_id: "", cursor: "" };
  assert.equal((await app.good("GET", "/search", { q: "first", ...nothing })).messages?.length, 1);
  const all = await app.good("GET", "/conversations", { kind: "", cursor: "" });
  assert.deepEqual(all, await app.good("GET", "/conversations"));
  assert.deepEqual((await app.good("GET", "/scheduled", { status: "" })).scheduled, []);
  await app.send({ to: "ch_1", thread: "", text: "x", also_in_conversation: "" });
  const send_at = after(60);
  const missing: [string, string, Record<string, string>][] = [
    ["GET", "/search", { q: "" }],
    ["POST", "/messages", { to: "ch_1", text: "" }],
    ["PATCH", "/messages/msg_1", { text: "" }],
    ["POST", "/conversations/ch_1/membership", { member: "" }],
    ["POST", "/messages/msg_1/reactions", { emoji: "", reacted: "true" }],
    ["POST", "/messages/msg_1/reactions", { emoji: "heart", reacted: "" }],
    ["POST", "/scheduled", { to: "ch_1", text: "x", send_at: "" }],
    ["POST", "/scheduled", { to: "ch_1", text: "", send_at }],
  ];
  for (const call of missing) await unchanged(app, "malformed", ...call);
});

test("malformed: a required field is missing or a value is none of the choices", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "First" });
  const reactions = "/messages/msg_1/reactions";
  const wrong: [string, string, Record<string, string>][] = [
    ["GET", "/search", { author: ANN }],
    ["GET", "/conversations", { kind: "group" }],
    ["GET", "/conversations", { kind: "Channel" }],
    ["GET", "/scheduled", { status: "done" }],
    ["POST", "/conversations/ch_2/membership", {}],
    ["POST", "/conversations/ch_2/membership", { member: "yes" }],
    ["POST", "/conversations/ch_2/membership", { member: "True" }],
    ["POST", "/conversations/ch_2/membership", { member: "1" }],
    ["POST", "/messages", { to: "ch_1" }],
    ["POST", "/messages", { thread: "msg_1", text: "x", also_in_conversation: "yes" }],
    ["PATCH", "/messages/msg_1", {}],
    ["POST", reactions, { emoji: "heart" }],
    ["POST", reactions, { reacted: "true" }],
    ["POST", reactions, { emoji: "heart", reacted: "1" }],
    ["POST", "/scheduled", { to: "ch_1", text: "x" }],
  ];
  for (const call of wrong) await unchanged(app, "malformed", ...call);
});

test("not_signed_in: missing, wrong and revoked tokens come before everything", async (context) => {
  const app = await started(context);
  const wrong = [
    "",
    "Bearer",
    "Bearer wrong",
    `Bearer ${TOKEN}x`,
    `Bearer ${TOKEN.slice(1)}`,
    TOKEN,
  ];
  const isOut = async (Authorization: string) => {
    for (const path of ["/people", "/people?x=1", "/nowhere", "/messages/msg_9/thread"]) {
      const { status, body } = await app.raw(path, { headers: { Authorization } });
      assert.equal(status, 200);
      isRefused(body, "not_signed_in", `${Authorization} ${path}`);
    }
    const headers = { ...FORM, Authorization };
    const init = { method: "POST", body: "to=ch_1&text=x", headers };
    isRefused((await app.raw("/messages", init)).body, "not_signed_in", Authorization);
  };
  for (const one of wrong) await isOut(one);
  await app.happen("revoke_sign_in");
  await isOut(`Bearer ${TOKEN}`);
  const open = await app.raw("/openapi.json");
  assert.deepEqual([open.status, open.body.openapi], [200, "3.1.0"]);
  await app.restart();
  await isOut(`Bearer ${TOKEN}`);
  await app.happen("restore_sign_in");
  await app.restart();
  await app.reset();
  assert.deepEqual(await app.changes(), []);
  await app.good("GET", "/people");
});

test("not_signed_in: the right token with more behind it is a wrong token", async (context) => {
  const app = await started(context);
  const Authorization = `Bearer ${TOKEN} more`;
  isRefused(
    (await app.raw("/people", { headers: { Authorization } })).body,
    "not_signed_in",
    "more",
  );
});

test("not_found: a path or method that is not there comes before bad fields", async (context) => {
  const app = await started(context);
  const wrong = [
    ["GET", "/"],
    ["GET", "/messages"],
    ["POST", "/nowhere"],
    ["POST", "/people"],
    ["PUT", "/messages/msg_1"],
    ["GET", "/webhooks"],
    ["GET", "/changes"],
    ["POST", "/reset"],
  ] as const;
  for (const [method, path] of wrong) {
    await app.refused("not_found", method, path);
    await app.refused("not_found", method, path, { colour: "red" });
  }
});

test("not_found: ids of nothing, or of another kind", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "First" });
  for (const id of ["msg_2", "msg_0", "msg_01", "ch_1", "1", "constructor", "__proto__", "MSG_1"]) {
    await app.refused("not_found", "GET", `/messages/${id}/thread`);
    await app.refused("not_found", "DELETE", `/messages/${id}`);
    await app.refused("not_found", "PATCH", `/messages/${id}`, { text: "x" });
    await app.refused("not_found", "POST", "/messages", { thread: id, text: "x" });
  }
  for (const id of ["ch_0", "ch_4", "ch_01", "dm_1", "msg_1", "general", "constructor"]) {
    await app.refused("not_found", "GET", `/conversations/${id}/messages`);
    await app.refused("not_found", "POST", `/conversations/${id}/membership`, { member: "true" });
  }
  await app.refused("not_found", "DELETE", "/webhooks/wh_1");
});

test("errors: the first in the table wins", async (context) => {
  const app = await started(context);
  const [long, late] = ["x".repeat(4001), "2028-01-01T00:00:00Z"];
  await heard(app, { to: "ch_2" });
  await heard(app, { to: "ch_2" });
  await heard(app, { thread: "msg_2" });
  await app.happen("delete", { message: "msg_2" });
  const nobody = "dan@test.example";
  const reaction = { emoji: "heart", reacted: "true" };
  const cases: [string, string, string, Record<string, string>][] = [
    ["malformed", "PATCH", "/messages/msg_9", { text: long, x: "1" }],
    ["malformed", "POST", "/messages/msg_9/reactions", { emoji: "wave", reacted: "true" }],
    ["malformed", "POST", "/messages", { to: nobody, thread: "msg_9", text: long }],
    ["malformed", "POST", "/scheduled", { to: nobody, text: long }],
    ["malformed", "GET", "/search", { q: "x".repeat(201), conversation_id: "ch_9" }],
    ["bad_text", "PATCH", "/messages/msg_9", { text: long }],
    ["bad_text", "PATCH", "/messages/msg_2", { text: " " }],
    ["bad_text", "POST", "/messages", { to: nobody, text: long }],
    ["bad_text", "POST", "/scheduled", { to: "ch_9", text: long, send_at: late }],
    ["bad_time", "POST", "/scheduled", { to: "ch_9", text: "x", send_at: late }],
    ["bad_time", "POST", "/scheduled", { to: nobody, text: "x", send_at: "x" }],
    ["bad_time", "POST", "/scheduled", { thread: "msg_9", text: "x", send_at: after(0) }],
    ["bad_time", "POST", "/scheduled", { to: "ch_2", text: "x", send_at: after(0) }],
    [
      "not_found",
      "GET",
      "/search",
      { q: "x", conversation_id: "ch_9", author: nobody, cursor: "x" },
    ],
    ["not_found", "GET", "/messages/msg_9/thread", { cursor: "x" }],
    ["unknown_person", "GET", "/search", { q: "x", author: nobody, cursor: "x" }],
    ["message_deleted", "PATCH", "/messages/msg_2", { text: "x" }],
    ["message_deleted", "DELETE", "/messages/msg_2", {}],
    ["message_deleted", "POST", "/messages/msg_2/reactions", reaction],
    ["not_member", "PATCH", "/messages/msg_1", { text: "x" }],
    ["not_member", "DELETE", "/messages/msg_1", {}],
  ];
  for (const one of cases) await unchanged(app, ...one);
});

test("side by side: every message has an id of its own", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "First" });
  const sent = await Promise.all(
    numbered("text", 2, 81).map((text, index) =>
      app.send(index % 2 === 0 ? { to: "ch_1", text } : { thread: "msg_1", text }),
    ),
  );
  const numbers = ids(sent).map((id) => Number(id.split("_")[1]));
  assert.deepEqual(
    numbers.toSorted((one, other) => one - other),
    [...numbers.keys()].map((index) => index + 2),
  );
  const found = await app.all("messages", "/search", { q: "text" });
  assert.deepEqual(new Set(ids(found)), new Set(ids(sent)));
  assert.equal((await shown(app, "msg_1")).replies, 40);
});

test("side by side: a direct conversation is opened once", async (context) => {
  const app = await started(context);
  const send_at = after(60);
  await Promise.all([
    ...numbered("text", 1, 10).map((text) => app.send({ to: BEN, text })),
    ...numbered("text", 1, 10).map((text) => app.schedule({ to: BEN, text, send_at })),
    ...numbered("text", 1, 10).map((text) => heard(app, { to: ANN, text })),
  ]);
  assert.deepEqual(ids(await conversations(app, "direct")), ["dm_1"]);
  assert.equal((await listed(app, "dm_1")).length, 20);
});

test("side by side: one of many equal requests does it", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "First" });
  await app.schedule({ to: "ch_1", text: "x", send_at: after(60) });
  const many = async (method: string, path: string, fields = {}) =>
    (await Promise.all(numbered("x", 1, 10).map(() => app.call(method, path, fields)))).map(
      (one) => one.error ?? "ok",
    );
  const heart = { emoji: "heart", reacted: "true" };
  assert.deepEqual(
    new Set(await many("POST", "/messages/msg_1/reactions", heart)),
    new Set(["ok"]),
  );
  assert.deepEqual((await shown(app, "msg_1")).reactions, [{ emoji: "heart", people: [ANN] }]);
  await many("POST", "/conversations/ch_2/membership", { member: "true" });
  assert.deepEqual((await conversation(app, "ch_2")).members, [BEN, CARA, ANN]);
  const others = (code: string) => ["ok", ...Array.from({ length: 9 }, () => code)].toSorted();
  const cancelled = await many("POST", "/scheduled/sch_1/cancel");
  assert.deepEqual(cancelled.toSorted(), others("not_waiting"));
  const deleted = await many("DELETE", "/messages/msg_1");
  assert.deepEqual(deleted.toSorted(), others("not_found"));
});

test("restart: everything is kept, and goes on", async (context) => {
  const app = await started(context);
  await app.send({ to: BEN, text: "Direct @ben" });
  await heard(app, { to: "ch_1" });
  await heard(app, { thread: "msg_2" });
  await app.happen("delete", { message: "msg_2" });
  await app.happen("react", { person: CARA, message: "msg_3", emoji: "tada" });
  await membership(app, "ch_2", true);
  for (const seconds of [10, 20, 30]) {
    await app.schedule({ to: "ch_1", text: "Later", send_at: after(seconds) });
  }
  await app.good("POST", "/scheduled/sch_2/cancel");
  await app.forward(after(15));
  const everything = async () => [
    await app.control("GET", "/health"),
    await app.changes(),
    await conversations(app),
    await planned(app),
    await app.good("GET", "/conversations/ch_1/messages"),
    await app.good("GET", "/messages/msg_2/thread"),
  ];
  const before = await everything();
  await app.restart();
  assert.deepEqual(await everything(), before);
  await app.forward(after(30));
  assert.deepEqual(
    (await planned(app)).map((one) => [one.status, one.message_id]),
    [
      ["sent", "msg_4"],
      ["cancelled", null],
      ["sent", "msg_5"],
    ],
  );
});
