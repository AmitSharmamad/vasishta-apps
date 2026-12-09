/** The WebSocket at its edges: dead and slow clients, lost connections, bad requests, web pages. */

import assert from "node:assert/strict";
import { once } from "node:events";
import type { AddressInfo } from "node:net";
import { after, before, beforeEach, test } from "node:test";

import { WebSocket, WebSocketServer } from "ws";

import { Client } from "../src/client.ts";
import { App, connect, open, refused, Socket, type Said } from "./app.ts";

const ORIGIN = "http://127.0.0.1:8080";
const app = new App();
before(() => app.start({ origins: [ORIGIN], pingMilliseconds: 200 }));
beforeEach(() => app.reset());
after(() => app.end());

test("a client that answers no ping is dropped, and one that does stays", async () => {
  const { client: good } = await app.live();
  const dead = new Socket(new WebSocket(await app.liveUrl(), { autoPong: false }));
  assert.equal(await dead.whenClosed(), 1006);
  assert.equal(good.closed, null);
});

test("a client that takes nothing in is dropped, and the others get everything", async (t) => {
  // Pinged so rarely that only what waits for the slow one can be the reason.
  const calm = new App();
  await calm.start();
  t.after(() => calm.end());
  const { client: quick } = await calm.live();
  const { client: slow } = await calm.live();
  slow.socket.pause();
  const { client: steady } = await calm.live();
  const text = "😀".repeat(4000);
  for (let count = 0; count < 250; count += 1) {
    await calm.arrive(text);
  }
  const positions = quick.heard.slice(1).map((one) => one.position);
  assert.deepEqual(
    positions,
    Array.from({ length: 250 }, (_, index) => index + 1),
  );
  assert.equal(steady.closed, null);
  slow.socket.resume();
  assert.equal(await slow.whenClosed(), 1006);
  assert.ok(slow.heard.length < 250);

  // All of it is more than may wait, but what a client asks for is not held against it.
  const { client: back } = await calm.live(0);
  const first = await calm.arrive("new");
  const all: Said[] = [];
  while (all.length < 251) {
    all.push(await back.next());
  }
  assert.deepEqual([all.at(-1)?.position, all.at(-1)?.message?.id], [251, first.id]);
});

test("whoever comes back with the last position has missed nothing and gets nothing twice", async () => {
  const seen: (number | undefined)[] = [];
  const writing = (async () => {
    for (let count = 0; count < 200; count += 1) {
      await app.arrive(String(count));
    }
  })();
  while (seen.length < 200) {
    const { client } = await app.live(seen.length);
    for (let count = 0; count < 7 && seen.length < 200; count += 1) {
      seen.push((await client.next()).position);
    }
    client.socket.terminate();
  }
  await writing;
  assert.deepEqual(
    seen,
    Array.from({ length: 200 }, (_, index) => index + 1),
  );
});

test("a bad request gets one refusal, and the connection stays open", async () => {
  const { client } = await app.live();
  const bad: [string | Buffer, unknown][] = [
    ["nonsense", null],
    ["[]", null],
    ["{}", null],
    ['{"id":-1,"do":"answer","call_id":"call_1"}', null],
    ['{"id":1.5,"do":"answer","call_id":"call_1"}', null],
    ['{"id":"","do":"answer","call_id":"call_1"}', null],
    ['{"id":"a"}', "a"],
    ['{"id":0,"do":"toString"}', 0],
    ['{"id":2,"do":"answer"}', 2],
    ['{"id":3,"do":"answer","call_id":"call_1","more":1}', 3],
    ['{"id":4,"do":"answer","call_id":"\\ud83d"}', null],
    [Buffer.from('{"id":5,"do":"answer","call_id":"call_1"}'), null],
  ];
  for (const [sent, id] of bad) {
    const { type, id: given, ok, error } = await client.sendRaw(sent);
    assert.deepEqual(
      [type, given, ok, error?.code],
      ["reply", id, false, "malformed"],
      String(sent),
    );
  }
  const { error } = await client.ask("answer", { call_id: "call_1" });
  assert.equal(error?.code, "not_found");
  client.socket.send(" ".repeat(64_001));
  assert.equal(await client.whenClosed(), 1009);
});

test("a ticket opens one connection within 30 seconds, and only allowed pages may use it", async () => {
  const url = await app.liveUrl();
  open(await connect(url, ORIGIN));
  for (const [address, origin, status, code] of [
    [url, undefined, 401, "not_signed_in"],
    [await app.liveUrl(), "http://127.0.0.1:8081", 403, "wrong_origin"],
    [app.contactUrl("con_1"), "null", 403, "wrong_origin"],
    [app.contactUrl("con_9"), undefined, 404, "not_found"],
  ] as const) {
    const refusal = await connect(address, origin);
    assert.ok("status" in refusal);
    refused(refusal, status, code);
  }
  const old = await app.liveUrl();
  app.wait(30);
  const refusal = await connect(old);
  assert.ok("status" in refusal);
  refused(refusal, 401, "not_signed_in");
});

test("what a client missed counts only until it was taken in", async (t) => {
  const listening = new WebSocketServer({ port: 0, host: "127.0.0.1" });
  t.after(() => {
    listening.close();
  });
  await once(listening, "listening");
  const coming = once(listening, "connection") as Promise<[WebSocket]>;
  const { port } = listening.address() as AddressInfo;
  const far = new WebSocket(`ws://127.0.0.1:${String(port)}`);
  t.after(() => {
    far.terminate();
  });
  const [near] = await coming;
  const isOpen = (): boolean => near.readyState === near.OPEN;
  const client = new Client(near);
  const megabyte = "x".repeat(1_000_000);
  let taken = 0;
  const all = new Promise<void>((done) => {
    far.on("message", () => {
      taken += 1;
      if (taken === 41) {
        done();
      }
    });
  });
  client.sendMissed(Array.from({ length: 40 }, () => megabyte));
  client.sendText("new");
  await all;
  assert.equal(isOpen(), true);
  far.pause();
  // The system itself holds some megabytes, so far more than the limit is sent.
  for (let sent = 0; sent < 30; sent += 1) {
    client.sendText(megabyte);
    await new Promise((ready) => setTimeout(ready, 10));
  }
  assert.equal(isOpen(), false);
});
