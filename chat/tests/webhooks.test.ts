/** The signature, the challenge, and deliveries that fail, wait, repeat or lie. */

import assert from "node:assert/strict";
import { createHmac } from "node:crypto";
import { test } from "node:test";
import type { TestContext } from "node:test";
import { signature } from "../src/webhooks.ts";
import { BEN, receiver, started, until } from "./helpers.ts";
import type { App, Received, Receiver } from "./helpers.ts";

const SECRET = "a-long-secret";

async function hooked(context: TestContext, again?: number[]): Promise<[App, Receiver]> {
  const [app, to] = [await started(context, again), await receiver(context)];
  const fields = { url: to.url, secret: SECRET, events: ["message.added", "reaction.added"] };
  const { webhook } = await app.good("POST", "/webhooks", fields);
  assert.deepEqual(webhook, { id: "wh_1", url: to.url, events: fields.events });
  return [app, to];
}

function isSigned({ headers, body }: Received): boolean {
  const signed = `v1:${String(headers["x-chat-time"])}:${body}`;
  const right = `v1=${createHmac("sha256", SECRET).update(signed).digest("hex")}`;
  return headers["x-chat-signature"] === right;
}

const hello = { person: BEN, to: "ch_1", text: "Olá" };

test("a signature is the one worked out by hand", () => {
  // printf 'v1:1800000000:{"a":"é"}' | openssl dgst -sha256 -hmac key
  assert.equal(
    signature("key", "1800000000", '{"a":"é"}'),
    "v1=733953640321371ac31e40d41255db3fa9be0191d53405aef6c252bd65b6aca5",
  );
});

test("an address that does not echo the challenge is refused", async (context) => {
  const [app, to] = [await started(context), await receiver(context)];
  to.echo = false;
  const fields = { url: to.url, secret: SECRET, events: "message.added" };
  await app.refused("address_refused", "POST", "/webhooks", fields);
  await app.refused("address_refused", "POST", "/webhooks", {
    ...fields,
    url: "http://127.0.0.1:1",
  });
  assert.deepEqual(await app.changes(), []);
});

test("another person's message is delivered and signed, the user's own is not", async (context) => {
  const [app, to] = await hooked(context);
  await app.send({ to: "ch_1", text: "Mine" });
  const { message } = await app.happen("message", hello);
  await until(() => to.events.length === 1);
  assert.ok(to.received.every(isSigned));
  const [event] = to.events;
  assert.ok(event);
  assert.equal(event.headers["x-chat-time"], "1800000000");
  assert.equal(event.headers["x-chat-delivery"], "del_1");
  const at = "2027-03-22T08:00:00Z";
  assert.deepEqual(JSON.parse(event.body), { id: "del_1", type: "message.added", at, message });
});

test("a failing delivery is tried three times under one id, then given up", async (context) => {
  const [app, to] = await hooked(context);
  to.status = 500;
  await app.happen("message", hello);
  await until(async () => (await app.deliveries())[0]?.status === "given_up");
  assert.deepEqual(
    to.events.map((one) => one.headers["x-chat-delivery"]),
    ["del_1", "del_1", "del_1"],
  );
  assert.equal((await app.deliveries())[0]?.tries.length, 3);
});

test("a waiting delivery goes on after a restart, and a reset drops it", async (context) => {
  const [app, to] = await hooked(context, [60_000, 60_000]);
  to.status = 500;
  await app.happen("message", hello);
  await until(async () => (await app.deliveries())[0]?.tries.length === 1);
  to.status = 200;
  await app.restart();
  await until(async () => (await app.deliveries())[0]?.status === "delivered");
  assert.equal(to.events.length, 2);
  await app.reset();
  assert.deepEqual(await app.deliveries(), []);
});

test("held deliveries go out in the order given", async (context) => {
  const [app, to] = await hooked(context);
  await app.happen("webhook_delay");
  for (let count = 0; count < 4; count++) await app.happen("message", hello);
  assert.equal(to.events.length, 0);
  assert.deepEqual(await app.happen("webhook_delay", { release: ["del_3", "del_1"] }), {
    held: [],
  });
  await until(() => to.events.length === 4);
  assert.deepEqual(
    to.events.map((one) => one.headers["x-chat-delivery"]),
    ["del_3", "del_1", "del_2", "del_4"],
  );
});

test("a repeat has the same id and body, and a false one a wrong signature", async (context) => {
  const [app, to] = await hooked(context);
  await app.happen("message", hello);
  await until(async () => (await app.deliveries())[0]?.status === "delivered");
  app.clock.at += 5000;
  await app.happen("webhook_repeat");
  await app.happen("webhook_false");
  const [first, again, wrong] = to.events;
  assert.ok(first && again && wrong);
  assert.equal(again.body, first.body);
  assert.equal(again.headers["x-chat-time"], "1800000005");
  assert.ok(isSigned(again));
  assert.ok(!isSigned(wrong));
  assert.equal(wrong.headers["x-chat-delivery"], "del_2");
});

test("a delivery that is already being tried is not held", async (context) => {
  const [app, to] = await hooked(context, [200, 200]);
  to.status = 500;
  await app.happen("message", hello);
  await until(async () => (await app.deliveries())[0]?.tries.length === 1);
  await app.happen("webhook_delay");
  await app.happen("message", hello);
  to.status = 200;
  await until(async () => (await app.deliveries())[0]?.status === "delivered");
  assert.equal((await app.deliveries())[1]?.status, "held");
});
