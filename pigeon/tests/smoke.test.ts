/** The app from end to end, once: messages, ticks, calls, events, a restart and a reset. */

import assert from "node:assert/strict";
import { once } from "node:events";
import type { IncomingMessage } from "node:http";
import { after, before, beforeEach, test } from "node:test";

import { WebSocket } from "ws";

import type { Call, Calls, Chat, Message, Messages } from "../src/forms.ts";
import { App, connect, good, NOW, refused } from "./app.ts";

const app = new App();
before(() => app.start());
beforeEach(() => app.reset());
after(() => app.end());

test("a message goes out once, gets its ticks and is deleted", async () => {
  const sent = await app.send("Shall we swim?", "chat_4", { request_id: "a" });
  assert.equal((await app.send("Shall we swim?", "chat_4", { request_id: "a" })).id, sent.id);
  good(await app.happen("read", { contact_id: "con_1", message_id: sent.id }));
  assert.equal((good(await app.call("GET", `/messages/${sent.id}`)) as Message).tick, "sent");
  good(await app.happen("delivered", { contact_id: "con_2", message_id: sent.id }));
  assert.equal((good(await app.call("GET", `/messages/${sent.id}`)) as Message).tick, "delivered");
  const found = good(await app.call("GET", "/messages?q=SWIM")) as Messages;
  assert.deepEqual(
    found.messages.map((one) => one.id),
    [sent.id],
  );
  await app.time("2027-03-22T09:00:00Z");
  assert.equal((good(await app.call("DELETE", `/messages/${sent.id}`)) as Message).text, "");
  refused(await app.call("DELETE", `/messages/${sent.id}`), 409, "already_deleted");
});

test("a received message is unread until the chat is read", async () => {
  await app.arrive("Hi");
  const [chat] = (good(await app.call("GET", "/chats")) as { chats: Chat[] }).chats;
  assert.deepEqual([chat?.name, chat?.unread], ["Anna Berg", 1]);
  assert.equal((good(await app.call("POST", "/chats/chat_1/read")) as Chat).unread, 0);
});

test("a call is picked up by one of two, and ended", async () => {
  const [one, other] = [(await app.live()).client, (await app.live()).client];
  const { id } = await app.ring();
  assert.equal((await one.next()).type, "call_ringing");
  const replies = await Promise.all([one, other].map((on) => on.ask("answer", { call_id: id })));
  assert.deepEqual(replies.map((reply) => reply.ok).toSorted(), [false, true]);
  assert.equal(replies.find((reply) => !reply.ok)?.error?.code, "not_ringing");
  assert.equal((await app.ring("con_2")).ending, "busy");
  await app.time("2027-03-22T08:05:00Z");
  assert.equal((await one.ask("end", { call_id: id })).call?.seconds, 300);
});

test("a ring runs out by the real clock, and by the app's", async () => {
  const first = await app.ring();
  app.wait(29.9);
  assert.equal((await app.seeCall(first.id)).state, "ringing");
  app.wait(0.1);
  const { ending, ended_at } = await app.seeCall(first.id);
  assert.deepEqual([ending, ended_at], ["missed", NOW]);
  const { client } = await app.live();
  const { call } = await client.ask("call", { contact_id: "con_1", kind: "video" });
  await app.time("2027-03-22T09:00:00Z");
  const second = await app.seeCall(call?.id ?? "");
  assert.deepEqual([second.ending, second.ended_at], ["not_answered", second.rings_until]);
  assert.equal((good(await app.call("GET", "/calls?missed=true")) as Calls).calls.length, 1);
});

test("what was missed comes in order, and a ring outlives a restart", async () => {
  const { client } = await app.live();
  await app.arrive("One");
  const { position } = await client.next();
  client.close();
  await app.arrive("Two");
  const { id } = await app.ring("con_1", { ring_seconds: 60 });
  await app.stop();
  await app.start();
  const { client: again, hello } = await app.live(position);
  assert.deepEqual([hello.call?.id, hello.position], [id, 3]);
  await app.send("Three");
  const types = [await again.next(), await again.next(), await again.next()].map((on) => on.type);
  assert.deepEqual(types, ["message_arrived", "call_ringing", "message_sent"]);
  await app.stop();
  app.clock += 60_000;
  await app.start();
  assert.equal((await app.seeCall(id)).ending, "missed");
});

test("a reset tells the clients and puts everything back", async () => {
  const { client } = await app.live();
  await app.arrive();
  assert.equal((await app.changes()).length, 1);
  await app.reset();
  assert.equal(await client.whenClosed(), 4001);
  assert.equal(client.heard.at(-1)?.type, "reset");
  assert.deepEqual(await app.changes(), []);
  const refusal = await connect(`${await app.liveUrl()}&after=1`);
  assert.ok("status" in refusal);
  refused(refusal, 422, "bad_position");
});

test("signals go between the two that hold the media, and to nobody else", async () => {
  const { client: user } = await app.live();
  const { client: second } = await app.live();
  const { client: contact } = await app.contact("con_1");
  const { call } = await contact.ask("ring", { kind: "video" });
  const on = { call_id: (call as Call).id };
  assert.equal((await user.ask("take_media", on)).error?.code, "not_connected");
  await second.ask("answer", on);
  assert.equal((await user.ask("take_media", on)).ok, true);
  assert.equal((await second.ask("take_media", on)).error?.code, "media_taken");
  assert.equal((await contact.ask("take_media")).ok, true);
  const ready = user.heard.at(-1);
  assert.deepEqual([ready?.type, ready?.["offer"]], ["media_ready", true]);
  const given = { round: ready?.["round"], signal: { sdp: "x" } };
  assert.deepEqual(await user.ask("signal", given), { type: "reply", id: 3, ok: true });
  await contact.ask("hang_up");
  const heard = contact.heard.filter((one) => one.type === "signal");
  assert.deepEqual(heard, [{ type: "signal", ...on, ...given }]);
  assert.equal((await user.ask("signal", given)).error?.code, "no_media");
});

test("the date of every answer is the app's own", async () => {
  await app.time("2027-03-22T09:00:00Z");
  for (const path of ["/chats", "/openapi.json", "/nothing"]) {
    const answer = await fetch(`${app.api}${path}`);
    assert.equal(answer.headers.get("date"), "Mon, 22 Mar 2027 09:00:00 GMT");
  }
  // Also when the WebSocket is refused, and when it stands.
  const turned = await connect(`${app.api.replace("http", "ws")}/live?ticket=wrong`);
  assert.ok("status" in turned);
  assert.equal(turned.headers.get("date"), "Mon, 22 Mar 2027 09:00:00 GMT");
  const socket = new WebSocket(await app.liveUrl());
  const [response] = (await once(socket, "upgrade")) as [IncomingMessage];
  assert.equal(response.headers.date, "Mon, 22 Mar 2027 09:00:00 GMT");
  socket.close();
});
