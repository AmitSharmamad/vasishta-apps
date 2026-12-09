/** The wire: form fields, sign-in, and refusals that are HTTP 200 and come in a fixed order. */

import assert from "node:assert/strict";
import { test } from "node:test";
import { ANN, BEN, CARA, TOKEN, messageOf, receiver, started, until } from "./helpers.ts";

const FORM = { "Content-Type": "application/x-www-form-urlencoded" };

test("fields are taken only as the rules say", async (context) => {
  const app = await started(context);
  const wrong: [string, RequestInit][] = [
    ["/messages", { method: "POST", body: '{"to":"ch_1","text":"x"}' }],
    ["/messages", { method: "POST", body: "to=ch_1&text=x&text=y", headers: FORM }],
    ["/messages", { method: "POST", body: "to=ch_1&text=x&colour=red", headers: FORM }],
    ["/messages", { method: "POST", body: "to=ch_1&text=", headers: FORM }],
    ["/messages", { method: "POST", body: `to=ch_1&text=${"x".repeat(100_000)}`, headers: FORM }],
    ["/messages", { method: "POST", body: "to=ch_1&text=x&colour=", headers: FORM }],
    ["/messages", { method: "POST", body: "to=ch_1&text=x&text=", headers: FORM }],
    ["/messages", { method: "POST", body: "to=ch_1&text=x&thread=&thread=", headers: FORM }],
    ["/people?events=", {}],
    ["/search?q=%CC%81+%CC%82", {}],
    ["/messages", { method: "POST" }],
    ["/messages?to=ch_1&text=x", { method: "POST" }],
    ["/people?page=2", {}],
    ["/messages/msg_1?x=1", { method: "DELETE" }],
    ["/messages/%E0%A4%A", { method: "DELETE" }],
  ];
  for (const [path, init] of wrong) {
    const { status, body } = await app.raw(path, init);
    assert.deepEqual([status, body.ok, body.error], [200, false, "malformed"], path);
  }
  assert.deepEqual(await app.changes(), []);
  const headers = { "Content-Type": "application/X-WWW-form-urlencoded; charset=utf-8" };
  const body = "to=ch_1&thread=&text=Ol%C3%A1+a+%2B+b%0A%F0%9F%98%80";
  const sent = messageOf((await app.raw("/messages", { method: "POST", body, headers })).body);
  assert.equal(sent.text, "Olá a + b\n😀");
});

test("the token is needed first, and can be revoked and brought back", async (context) => {
  const app = await started(context);
  const isRefused = async (Authorization: string, path = "/people"): Promise<void> => {
    const { status, body } = await app.raw(path, { headers: { Authorization } });
    assert.deepEqual([status, body.ok, body.error], [200, false, "not_signed_in"], Authorization);
  };
  for (const one of ["", TOKEN, "Bearer", "Bearer wrong", `Basic ${TOKEN}`, `Bearer ${TOKEN} more`])
    await isRefused(one);
  await isRefused("", "/nowhere");
  await app.refused("not_found", "GET", "/nowhere");
  await app.refused("not_found", "PUT", "/messages");

  await app.happen("revoke_sign_in");
  await app.restart();
  await app.reset();
  await isRefused(`Bearer ${TOKEN}`);
  await app.happen("restore_sign_in");
  await app.good("GET", "/people");
});

test("the first error in the table wins", async (context) => {
  const app = await started(context);
  const { id } = messageOf(await app.happen("message", { person: BEN, to: "ch_2", text: "Hi" }));
  const long = "x".repeat(4001);
  await app.refused("malformed", "POST", "/scheduled", { to: "ch_9", text: long });
  await app.refused("bad_text", "POST", "/scheduled", { to: "ch_9", text: long, send_at: "x" });
  await app.refused("bad_time", "POST", "/scheduled", { to: "ch_9", text: "x", send_at: "x" });
  await app.refused("not_found", "GET", "/conversations/ch_9/messages", { cursor: "x" });
  await app.refused("bad_cursor", "GET", "/conversations/ch_1/messages", { cursor: "x" });
  await app.refused("not_found", "GET", "/search", { q: "x", conversation_id: "x", author: "x" });
  await app.refused("not_member", "PATCH", `/messages/${id}`, { text: "x" });
  await app.good("POST", "/conversations/ch_2/membership", { member: "true" });
  await app.refused("not_author", "PATCH", `/messages/${id}`, { text: "x" });
});

test("others act by the same rules, and never as the user", async (context) => {
  const app = await started(context);
  const mine = await app.send({ to: "ch_1", text: "Mine" });
  const wrong: [string, object][] = [
    ["malformed", { name: "message", person: ANN, to: "ch_1", text: "x" }],
    ["malformed", { name: "edit", message: mine.id, text: "x" }],
    ["malformed", { name: "delete", message: mine.id }],
    ["malformed", { name: "dance" }],
    ["not_member", { name: "message", person: BEN, to: "ch_3", text: "x" }],
    ["unknown_person", { name: "message", person: BEN, to: CARA, text: "x" }],
    ["unknown_person", { name: "message", person: "dan@test.example", to: ANN, text: "x" }],
    ["not_found", { name: "webhook_repeat" }],
    ["not_found", { name: "webhook_delay", release: ["del_1"] }],
  ];
  for (const [code, body] of wrong) {
    const { status, error } = await app.control("POST", "/happen", body);
    assert.deepEqual([status, error], [400, code], JSON.stringify(body));
  }
  const direct = messageOf(await app.happen("message", { person: BEN, to: ANN, text: "Psst" }));
  assert.deepEqual([direct.conversation_id, direct.conversation_name], ["dm_1", "Ben"]);
  assert.equal((await app.send({ to: BEN, text: "Yes?" })).conversation_id, "dm_1");
});

test("events come only from where the user is, and only for real changes", async (context) => {
  const [app, to] = [await started(context), await receiver(context)];
  const events = ["message.added", "message.edited", "message.deleted", "reaction.added"];
  await app.good("POST", "/webhooks", { url: to.url, secret: "long-enough", events });
  const mine = await app.send({ to: "ch_1", text: "Mine" });
  await app.happen("message", { person: BEN, to: "ch_2", text: "Not for Ann" });
  const { id } = messageOf(await app.happen("message", { person: BEN, to: "ch_1", text: "Hi" }));
  await app.happen("react", { person: CARA, message: id, emoji: "heart" });
  for (const reacted of [true, true, false]) {
    await app.happen("react", { person: CARA, message: mine.id, emoji: "heart", reacted });
  }
  for (const text of ["Hello", "Hello"]) await app.happen("edit", { message: id, text });
  await app.happen("delete", { message: id });
  await until(() => to.events.length === 4);
  const sent = (await app.deliveries()).map(({ type, body }) => {
    const { message } = JSON.parse(body) as { message: { text: string } };
    return [type, message.text];
  });
  assert.deepEqual(sent, [
    ["message.added", "Hi"],
    ["reaction.added", "Mine"],
    ["message.edited", "Hello"],
    ["message.deleted", "Hello"],
  ]);
});

test("capitals in an email do not matter", async (context) => {
  const app = await started(context);
  const sent = await app.send({ to: "BEN@Test.example", text: "Hi" });
  assert.deepEqual([sent.conversation_id, sent.conversation_name], ["dm_1", "Ben"]);
  const answer = { person: "Ben@test.example", to: "ANN@test.example", text: "Hi Ann" };
  const { author, conversation_id } = messageOf(await app.happen("message", answer));
  assert.deepEqual([author, conversation_id], [BEN, "dm_1"]);
  const found = await app.all("messages", "/search", { q: "hi", author: "Ben@TEST.example" });
  assert.equal(found.length, 1);
  await app.refused("unknown_person", "POST", "/messages", { to: "ANN@test.example", text: "x" });
});

test("only also_in_conversation=true needs a thread", async (context) => {
  const app = await started(context);
  const fields = { to: "ch_1", text: "x" };
  await app.send({ ...fields, also_in_conversation: "false" });
  const wrong = { ...fields, also_in_conversation: "true" };
  await app.refused("malformed", "POST", "/messages", wrong);
});

test("a thread's cursor works through any message of the thread", async (context) => {
  const app = await started(context);
  const { id } = await app.send({ to: "ch_1", text: "First" });
  for (let count = 0; count < 31; count++) await app.send({ thread: id, text: "Reply" });
  const { next_cursor } = await app.good("GET", `/messages/${id}/thread`);
  assert.ok(next_cursor);
  const { replies } = await app.good("GET", "/messages/msg_5/thread", { cursor: next_cursor });
  assert.deepEqual(
    replies?.map((one) => one.id),
    ["msg_32"],
  );
});

test("others may react to the user's message", async (context) => {
  const app = await started(context);
  const { id } = await app.send({ to: "ch_1", text: "Mine" });
  const { message } = await app.happen("react", { person: BEN, message: id, emoji: "heart" });
  assert.deepEqual(message?.reactions, [{ emoji: "heart", people: [BEN] }]);
});
