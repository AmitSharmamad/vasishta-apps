/** Webhooks: the challenge, what is told and when, the proof, and deliveries that go wrong. */

import assert from "node:assert/strict";
import { test } from "node:test";
import { ANN, App, BEN, CARA, SMALL, messageOf, receiver, started, until } from "./helpers.ts";
import type { Received } from "./helpers.ts";
import {
  EVENTS,
  SECRET,
  address,
  after,
  challengeOf,
  heard,
  hooked,
  isSigned,
  membership,
  numbered,
  shown,
  stopped,
  unchanged,
} from "./shared.ts";

const hook = { secret: SECRET, events: "message.added" };

function idOf(one: Received | undefined): string {
  return String(one?.headers["x-chat-delivery"]);
}

async function statuses(app: App): Promise<string[]> {
  return (await app.deliveries()).map((one) => one.status);
}

/** Waits until every delivery that is not held has come to its end. */
async function settled(app: App): Promise<void> {
  await until(async () => !(await statuses(app)).includes("waiting"));
}

test("webhooks: the fields have their limits, checked before the challenge", async (context) => {
  const [app, to] = [await started(context), await receiver(context)];
  const good = { ...hook, url: to.url };
  const wrong: Record<string, string | string[]>[] = [
    { ...good, secret: "x".repeat(7) },
    { ...good, secret: "x".repeat(201) },
    { ...good, events: [] },
    { ...good, events: "message.sent" },
    { ...good, events: ["message.added", "message.added"] },
    { ...good, events: ["message.added", "all"] },
    { ...good, url: to.url.replace("http://", "ftp://") },
    { ...good, url: to.url.replace("http://", "") },
    { ...good, url: `${to.url}?${"x".repeat(2000 - to.url.length)}` },
    { secret: SECRET, events: "message.added" },
    { url: to.url, events: "message.added" },
  ];
  for (const fields of wrong) await unchanged(app, "malformed", "POST", "/webhooks", fields);
  assert.equal(to.received.length, 0);
  const longest = `${to.url}?${"x".repeat(1999 - to.url.length)}`;
  const { webhook } = await app.good("POST", "/webhooks", { ...hook, url: longest });
  assert.deepEqual(webhook, { id: "wh_1", url: longest, events: ["message.added"] });
  for (const secret of ["x".repeat(8), "é".repeat(200)]) {
    await app.good("POST", "/webhooks", { ...good, secret });
    const [last] = to.received.slice(-1);
    assert.ok(last && isSigned(last, secret));
  }
});

test("webhooks: the challenge is signed and comes before anything is saved", async (context) => {
  const app = await started(context);
  const seen: unknown[] = [];
  const to = await address(context, (outgoing, body) => {
    void app.changes().then((changes) => {
      seen.push(changes);
      outgoing.statusCode = 201;
      outgoing.end(JSON.stringify({ challenge: challengeOf(body), more: 1 }));
    });
  });
  await app.good("POST", "/webhooks", { ...hook, url: to.url });
  assert.deepEqual(seen, [[]]);
  const asked = JSON.parse(to.bodies[0] ?? "") as Record<string, string>;
  assert.deepEqual([Object.keys(asked), asked.type], [["type", "challenge"], "challenge"]);
  const echo = await receiver(context);
  await app.good("POST", "/webhooks", { ...hook, url: echo.url });
  const [challenge] = echo.received;
  assert.ok(challenge && isSigned(challenge));
  assert.equal(challenge.headers["x-chat-event"], "challenge");
  assert.equal(challenge.headers["x-chat-time"], "1800000000");
  assert.notEqual(challengeOf(challenge.body), asked.challenge);
  assert.deepEqual(await app.deliveries(), []);
  const changes = await app.changes();
  assert.deepEqual(changes[0]?.after, { id: "wh_1", url: to.url, events: ["message.added"] });
});

test("address_refused: any other answer, after one try", async (context) => {
  const app = await started(context);
  const echo = await receiver(context);
  const answers: [number, (challenge: string) => string][] = [
    [200, () => "{}"],
    [200, (challenge) => challenge],
    [200, (challenge) => JSON.stringify(challenge)],
    [200, (challenge) => JSON.stringify({ challenge: `${challenge}x` })],
    [200, () => "null"],
    [200, () => ""],
    [500, (challenge) => JSON.stringify({ challenge })],
    [404, (challenge) => JSON.stringify({ challenge })],
    [307, (challenge) => JSON.stringify({ challenge })],
  ];
  for (const [status, answer] of answers) {
    const to = await address(context, (outgoing, body) => {
      outgoing.writeHead(status, { Location: echo.url });
      outgoing.end(answer(challengeOf(body) ?? ""));
    });
    await unchanged(app, "address_refused", "POST", "/webhooks", { ...hook, url: to.url });
    assert.equal(to.bodies.length, 1);
  }
  assert.equal(echo.received.length, 0);
});

test("webhooks: an address has 10 seconds to answer", async (context) => {
  const app = await started(context, [60_000, 60_000]);
  const slow = async (wait: number) =>
    address(context, (outgoing, body) => {
      setTimeout(() => outgoing.end(JSON.stringify({ challenge: challengeOf(body) })), wait);
    });
  const [inTime, late] = [await slow(8500), await slow(11_500)];
  const deaf = await address(context, (outgoing, body) => {
    const challenge = challengeOf(body);
    if (challenge !== undefined) outgoing.end(JSON.stringify({ challenge }));
  });
  await app.good("POST", "/webhooks", { ...hook, url: deaf.url });
  await heard(app, { to: "ch_1" });
  const [good, bad] = await Promise.all([
    app.call("POST", "/webhooks", { ...hook, url: inTime.url }),
    app.call("POST", "/webhooks", { ...hook, url: late.url }),
  ]);
  assert.deepEqual([good.ok, bad.error], [true, "address_refused"]);
  await until(async () => (await app.deliveries())[0]?.tries.length === 1);
  const [first] = await app.deliveries();
  assert.deepEqual([first?.status, first?.tries[0]?.status], ["waiting", null]);
});

test("webhooks: each event tells what happened", async (context) => {
  const [app, to] = await hooked(context);
  const mine = await app.send({ to: "ch_1", text: "Mine" });
  await app.forward(after(5));
  const added = await heard(app, { thread: mine.id, text: "Olá @ann 😀" });
  const edited = messageOf(await app.happen("edit", { message: added.id, text: "Oi" }));
  await app.happen("react", { person: CARA, message: mine.id, emoji: "heart" });
  const reacted = await shown(app, mine.id);
  await app.happen("delete", { message: added.id });
  await until(() => to.events.length === 4);
  const at = after(5);
  const bodies = (await app.deliveries()).map((one) => JSON.parse(one.body) as object);
  const who = { person: CARA, person_name: "Cara" };
  assert.deepEqual(bodies, [
    { id: "del_1", type: "message.added", at, message: added },
    { id: "del_2", type: "message.edited", at, message: edited },
    { id: "del_3", type: "reaction.added", at, message: reacted, emoji: "heart", ...who },
    { id: "del_4", type: "message.deleted", at, message: edited },
  ]);
  for (const one of to.events) {
    const body = JSON.parse(one.body) as { id: string; type: string };
    assert.deepEqual([body.id, body.type], [idOf(one), one.headers["x-chat-event"]]);
    assert.ok(isSigned(one) && !isSigned(one, "another-secret"));
  }
});

test("webhooks: a deleted first message is told as it was, and its place not again", async (context) => {
  const [app, to] = await hooked(context);
  await heard(app, { to: "ch_1", text: "First" });
  await heard(app, { thread: "msg_1", text: "Reply" });
  const first = await shown(app, "msg_1");
  await app.happen("delete", { message: "msg_1" });
  await app.happen("delete", { message: "msg_2" });
  await until(() => to.events.length === 4);
  await settled(app);
  const deliveries = await app.deliveries();
  const told = deliveries.slice(2).map((one) => JSON.parse(one.body) as { message: object });
  assert.deepEqual(told[0]?.message, first);
  assert.equal(told.length, 2);
});

test("webhooks: these things send nothing", async (context) => {
  const [app] = await hooked(context);
  await app.send({ to: "ch_1", text: "Mine" });
  await app.good("PATCH", "/messages/msg_1", { text: "Mine, edited" });
  await app.good("POST", "/messages/msg_1/reactions", { emoji: "eyes", reacted: "true" });
  await app.schedule({ to: "ch_1", text: "Goes out", send_at: after(10) });
  await app.schedule({ to: "ch_3", text: "Fails", send_at: after(10) });
  await membership(app, "ch_3", false);
  await app.forward(after(10));
  await app.happen("react", { person: BEN, message: "msg_1", emoji: "heart", reacted: false });
  await heard(app, { to: "ch_2", text: "Where Ann is not" });
  await app.happen("edit", { message: "msg_3", text: "Edited" });
  await app.happen("delete", { message: "msg_3" });
  await stopped(app, "not_member", "message", { person: BEN, to: "ch_3", text: "x" });
  await app.good("DELETE", "/messages/msg_1");
  assert.deepEqual(await app.deliveries(), []);
});

test("webhooks: the user must be there at that moment", async (context) => {
  const [app] = await hooked(context);
  await app.send({ to: "ch_1", text: "Mine" });
  await heard(app, { to: "ch_1" });
  await membership(app, "ch_1", false);
  await app.happen("edit", { message: "msg_2", text: "Unseen" });
  await app.happen("react", { person: CARA, message: "msg_1", emoji: "heart" });
  await membership(app, "ch_1", true);
  await app.happen("edit", { message: "msg_2", text: "Seen" });
  await app.happen("edit", { message: "msg_2", text: "Seen" });
  await app.happen("react", { person: CARA, message: "msg_1", emoji: "heart" });
  await heard(app, { to: ANN });
  const told = (await app.deliveries()).map((one) => one.type);
  assert.deepEqual(told, ["message.added", "message.edited", "message.added"]);
});

test("webhooks: each gets only the events it asked for", async (context) => {
  const [app, all] = await hooked(context);
  const some = await receiver(context);
  const events = ["reaction.added", "message.deleted"];
  const { webhook } = await app.good("POST", "/webhooks", {
    url: some.url,
    secret: "other-secret",
    events,
  });
  assert.deepEqual(webhook, { id: "wh_2", url: some.url, events });
  await heard(app, { to: "ch_1" });
  await app.happen("delete", { message: "msg_1" });
  await until(() => all.events.length === 2 && some.events.length === 1);
  const [only] = some.events;
  assert.ok(only && isSigned(only, "other-secret"));
  assert.equal(only.headers["x-chat-event"], "message.deleted");
  const deliveries = await app.deliveries();
  assert.deepEqual(
    deliveries.map((one) => one.id),
    numbered("del", 1, 3),
  );
  assert.deepEqual(deliveries.map((one) => one.webhook_id).toSorted(), ["wh_1", "wh_1", "wh_2"]);
});

test("webhooks: a refused delivery comes again with a new time and proof", async (context) => {
  const [app, to] = await hooked(context, [150, 150]);
  to.status = 503;
  await heard(app, { to: "ch_1" });
  await until(() => to.events.length === 1);
  app.clock.at += 10_000;
  await until(() => to.events.length === 2);
  app.clock.at += 60_000;
  to.status = 204;
  await settled(app);
  assert.deepEqual(
    to.events.map((one) => one.headers["x-chat-time"]),
    ["1800000000", "1800000010", "1800000070"],
  );
  const [first] = to.events;
  for (const one of to.events) {
    assert.ok(isSigned(one));
    assert.deepEqual([one.body, idOf(one)], [first?.body, "del_1"]);
  }
  const [delivery] = await app.deliveries();
  assert.equal(delivery?.status, "delivered");
  assert.equal(delivery.false_proof, false);
  assert.equal(delivery.body, first?.body);
  assert.deepEqual(
    delivery.tries.map((one) => [Date.parse(one.at), one.status]),
    [
      [1_800_000_000_000, 503],
      [1_800_000_010_000, 503],
      [1_800_000_070_000, 204],
    ],
  );
});

test("webhooks: after a restart the wait of a delivery starts again", async (context) => {
  const [app, to] = await hooked(context, [60_000, 60_000]);
  to.status = 500;
  await heard(app, { to: "ch_1" });
  await until(async () => (await app.deliveries())[0]?.tries.length === 1);
  to.status = 200;
  const begun = Date.now();
  await app.restart([400, 60_000]);
  await until(() => to.events.length === 2);
  assert.ok(Date.now() - begun >= 390);
  const [first, second] = to.events;
  assert.deepEqual([idOf(second), second?.body], ["del_1", first?.body]);
});

test("webhooks: a redirect is not followed and counts as a failure", async (context) => {
  const app = await started(context);
  const other = await receiver(context);
  const to = await address(context, (outgoing, body) => {
    const challenge = challengeOf(body);
    outgoing.writeHead(challenge === undefined ? 302 : 200, { Location: other.url });
    outgoing.end(JSON.stringify({ challenge }));
  });
  await app.good("POST", "/webhooks", { ...hook, url: to.url });
  await heard(app, { to: "ch_1" });
  await settled(app);
  const [delivery] = await app.deliveries();
  assert.equal(delivery?.status, "given_up");
  assert.deepEqual(
    delivery.tries.map((one) => one.status),
    [302, 302, 302],
  );
  assert.equal(other.received.length, 0);
});

test("webhooks: with the app's own waits the second try comes after 10 seconds", async (context) => {
  const [app, to] = [new App(), await receiver(context)];
  // With no waits given, the sender has its own.
  await app.start(SMALL, undefined as unknown as number[]);
  context.after(() => {
    app.end();
  });
  await app.good("POST", "/webhooks", { ...hook, url: to.url });
  to.status = 500;
  const begun = Date.now();
  await heard(app, { to: "ch_1" });
  while (to.events.length < 2 && Date.now() - begun < 13_000) {
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  const waited = Date.now() - begun;
  assert.equal(to.events.length, 2);
  assert.ok(waited > 9500 && waited < 11_500, `${waited} ms`);
});

test("webhooks: deleting one stops it and gives up what is not delivered", async (context) => {
  // Long enough that the delete comes before the second try, also on a busy machine.
  const [app, to] = await hooked(context, [1000, 1000]);
  await heard(app, { to: "ch_1" });
  await settled(app);
  to.status = 500;
  await heard(app, { to: "ch_1" });
  await until(() => to.events.length === 2);
  await app.happen("webhook_delay");
  await heard(app, { to: "ch_1" });
  assert.deepEqual(await app.good("DELETE", "/webhooks/wh_1"), { ok: true });
  assert.deepEqual(await statuses(app), ["delivered", "given_up", "given_up"]);
  await heard(app, { to: "ch_1" });
  await new Promise((resolve) => setTimeout(resolve, 1200));
  assert.equal(to.events.length, 2);
  assert.equal((await app.deliveries()).length, 3);
  assert.deepEqual((await app.control("GET", "/deliveries")).held, []);
  await unchanged(app, "not_found", "DELETE", "/webhooks/wh_1");
  await stopped(app, "not_found", "webhook_repeat", {});
  await stopped(app, "not_found", "webhook_false", {});
  const { webhook } = await app.good("POST", "/webhooks", { ...hook, url: to.url });
  assert.equal((webhook as { id: string }).id, "wh_2");
});

test("webhook_delay: released ones go out in the order named, the others by number", async (context) => {
  const [app, to] = await hooked(context);
  assert.deepEqual(await app.happen("webhook_delay"), { held: [] });
  for (let count = 0; count < 12; count++) await heard(app, { to: "ch_1" });
  const all = numbered("del", 1, 12);
  assert.deepEqual((await app.control("GET", "/deliveries")).held, all);
  assert.deepEqual(await app.happen("webhook_delay"), { held: all });
  await stopped(app, "not_found", "webhook_delay", { release: ["del_2", "del_13"] });
  await stopped(app, "malformed", "webhook_delay", { release: ["del_2", "del_2"] });
  assert.deepEqual((await app.control("GET", "/deliveries")).held, all);
  assert.equal(to.events.length, 0);
  assert.deepEqual(await app.happen("webhook_delay", { release: ["del_11", "del_3"] }), {
    held: [],
  });
  await until(() => to.events.length === 12);
  const rest = all.filter((id) => id !== "del_11" && id !== "del_3");
  assert.deepEqual(to.events.map(idOf), ["del_11", "del_3", ...rest]);
  assert.ok(to.events.every((one) => isSigned(one)));
  await heard(app, { to: "ch_1" });
  await until(() => to.events.length === 13);
});

test("webhook_delay: holding outlives a restart", async (context) => {
  const [app, to] = await hooked(context);
  await app.happen("webhook_delay");
  await heard(app, { to: "ch_1" });
  await app.restart();
  await heard(app, { to: "ch_1" });
  assert.deepEqual(await statuses(app), ["held", "held"]);
  assert.equal(to.events.length, 0);
  await app.happen("webhook_delay", { release: [] });
  await until(() => to.events.length === 2);
  assert.deepEqual(to.events.map(idOf), ["del_1", "del_2"]);
});

test("webhook_repeat: the last delivered one again, with the same id and body", async (context) => {
  const [app, to] = await hooked(context);
  await stopped(app, "not_found", "webhook_repeat", {});
  await heard(app, { to: "ch_1", text: "One" });
  await heard(app, { to: "ch_1", text: "Two" });
  await settled(app);
  to.status = 500;
  await heard(app, { to: "ch_1", text: "Never delivered" });
  await settled(app);
  to.status = 200;
  app.clock.at += 7000;
  const before = to.events.length;
  assert.deepEqual(await app.happen("webhook_false"), { done: "webhook_false" });
  assert.deepEqual(await app.happen("webhook_repeat"), { done: "webhook_repeat" });
  await until(() => to.events.length === before + 2);
  const original = to.events.find((one) => idOf(one) === "del_2");
  const [wrong, again] = to.events.slice(before);
  assert.ok(original && wrong && again);
  assert.deepEqual([idOf(again), again.body], ["del_2", original.body]);
  assert.equal(again.headers["x-chat-time"], "1800000007");
  assert.ok(isSigned(again));
  assert.equal(idOf(wrong), "del_4");
  assert.ok(!isSigned(wrong));
  const bodies = [original, wrong].map((one) => JSON.parse(one.body) as object);
  assert.deepEqual(bodies[1], { ...bodies[0], id: "del_4" });
  assert.equal(String(wrong.headers["x-chat-signature"]).length, "v1=".length + 64);
  const last = (await app.deliveries()).find((one) => one.id === "del_4");
  assert.equal(last?.false_proof, true);
});

test("webhook_repeat: those of a deleted webhook are left out", async (context) => {
  const [app, to] = await hooked(context);
  await heard(app, { to: "ch_1" });
  await settled(app);
  const second = await receiver(context);
  await app.good("POST", "/webhooks", { ...hook, events: EVENTS, url: second.url });
  await heard(app, { to: "ch_1" });
  await settled(app);
  await app.good("DELETE", "/webhooks/wh_2");
  const before = to.events.length;
  await app.happen("webhook_repeat");
  await until(() => to.events.length === before + 1);
  const sent = (await app.deliveries()).filter((one) => one.webhook_id === "wh_1");
  assert.equal(idOf(to.events.at(-1)), sent.at(-1)?.id);
  assert.equal(second.events.length, 1);
});
