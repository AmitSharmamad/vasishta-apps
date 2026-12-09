/** Webhooks: the test event, what is sent, its proof, and deliveries that go wrong. */

import assert from "node:assert/strict";
import { createHmac } from "node:crypto";
import test, { type TestContext } from "node:test";

import type { Mail } from "../src/shapes.ts";
import { Sender } from "../src/webhooks.ts";
import { good, NOBODY, Receiver, refused, started, type App, type Received } from "./app.ts";
import { at, drafted, listener, range, replied, undone, unchanged } from "./tools.ts";

const SECRET = "a secret of 24 characters";
const BOTH = ["mail.arrived", "mail.bounced"];

interface Delivery {
  id: string;
  type: string;
  url: string;
  tries: { at: string; status: number | null }[];
}

interface Event {
  id: string;
  type: string;
  mail: Mail;
}

function event({ body }: Received): Event {
  return JSON.parse(body) as Event;
}

function id({ headers }: Received): string {
  return String(headers["x-mail-delivery"]);
}

function proof(body: string, secret = SECRET): string {
  return `sha256=${createHmac("sha256", secret).update(body).digest("hex")}`;
}

/** Waits a while and checks that nothing more came. */
async function quiet(receiver: Receiver, count: number): Promise<void> {
  await new Promise((done) => setTimeout(done, 400));
  assert.equal(receiver.received.length, count);
}

async function hooked(app: App, url: string, events = BOTH, secret = SECRET): Promise<string> {
  const made = await app.call("POST", "/webhooks", { url, secret, events });
  assert.equal(made.status, 201, made.text);
  return (made.body as { id: string }).id;
}

/** The app with one webhook for both events, its receiver having got the test event only. */
async function ready(t: TestContext): Promise<{ app: App; receiver: Receiver; hook: string }> {
  const app = await started(t);
  const receiver = await new Receiver().start(t);
  const hook = await hooked(app, receiver.url);
  return { app, receiver, hook };
}

async function deliveries(app: App): Promise<{ deliveries: Delivery[]; held: string[] }> {
  return good(await app.control("GET", "/deliveries")) as {
    deliveries: Delivery[];
    held: string[];
  };
}

/** The delivery once it has this many tries, each with its answer. */
async function tried(app: App, wanted: string, count: number): Promise<Delivery> {
  for (const left of range(300).reverse()) {
    const found = (await deliveries(app)).deliveries.find((one) => one.id === wanted);
    if (found?.tries.length === count || left === 0) {
      assert.ok(found, `${wanted} is not listed`);
      assert.equal(found.tries.length, count);
      return found;
    }
    await new Promise((done) => setTimeout(done, 10));
  }
  throw new Error("not reached");
}

test("a_webhook_is_made_after_one_signed_test_event", async (t) => {
  const app = await started(t);
  const receiver = await new Receiver().start(t);
  const given = { url: receiver.url, secret: SECRET, events: ["mail.bounced"] };
  const made = await app.call("POST", "/webhooks", given);
  assert.equal(made.status, 201);
  const hook = made.body as { id: string };
  assert.deepEqual(made.body, { id: hook.id, url: receiver.url, events: ["mail.bounced"] });
  const [first] = await receiver.until(1);
  assert.ok(first);
  assert.deepEqual(JSON.parse(first.body), { id: id(first), type: "webhook.test" });
  assert.equal(first.headers["x-mail-event"], "webhook.test");
  assert.equal(first.headers["x-mail-signature"], proof(first.body));
  await quiet(receiver, 1);
});

test("without_a_good_answer_no_webhook_is_made_and_the_test_is_not_repeated", async (t) => {
  const app = await started(t);
  const receiver = await new Receiver().start(t);
  const given = { secret: SECRET, events: BOTH };
  const statuses = [302, 400, 404, 500];
  await unchanged(app, async () => {
    for (const status of statuses) {
      receiver.status = status;
      const asked = await app.call("POST", "/webhooks", { ...given, url: receiver.url });
      refused(asked, 422, "webhook_refused");
    }
    const closed = await app.call("POST", "/webhooks", { ...given, url: "http://127.0.0.1:9" });
    refused(closed, 422, "webhook_refused");
  });
  receiver.status = 200;
  await app.arrive();
  await quiet(receiver, statuses.length);
});

test("an_address_that_does_not_answer_within_10_seconds_is_refused", async (t) => {
  const app = await started(t);
  const url = await listener(t, () => undefined);
  const start = Date.now();
  const asked = await app.call("POST", "/webhooks", { url, secret: SECRET, events: BOTH });
  refused(asked, 422, "webhook_refused");
  const passed = Date.now() - start;
  assert.ok(passed > 9_500 && passed < 12_000, String(passed));
});

test("the_fields_of_a_webhook_have_limits", async (t) => {
  const app = await started(t);
  const receiver = await new Receiver().start(t);
  const right = { url: receiver.url, secret: SECRET, events: BOTH };
  const long = (length: number): string => `${receiver.url}/`.padEnd(length, "a");
  for (const more of [
    { url: long(500) },
    { secret: "s".repeat(16) },
    { secret: "s".repeat(100) },
    { events: ["mail.arrived"] },
  ]) {
    assert.equal((await app.call("POST", "/webhooks", { ...right, ...more })).status, 201);
  }
  await unchanged(app, async () => {
    for (const more of [
      ...[{ url: long(501) }, { url: "ftp://127.0.0.1/" }, { url: "nowhere" }, { url: "" }],
      ...[{ secret: "s".repeat(15) }, { secret: "s".repeat(101) }, { secret: undefined }],
      ...[{ events: [] }, { events: ["mail.sent"] }, { events: ["mail.arrived", "mail.arrived"] }],
      ...[{ events: undefined }, { events: ["webhook.test"] }, { url: undefined }],
    ]) {
      refused(await app.call("POST", "/webhooks", { ...right, ...more }), 400, "malformed");
    }
  });
  await quiet(receiver, 4);
});

test("mail_arrived_carries_the_mail_and_a_proof", async (t) => {
  const { app, receiver } = await ready(t);
  const mail = await app.arrive({ subject: "Grüße 😀", text: "ö" });
  const told = (await receiver.until(2))[1];
  assert.ok(told);
  assert.deepEqual(event(told), { id: id(told), type: "mail.arrived", mail });
  assert.equal(told.headers["x-mail-event"], "mail.arrived");
  assert.equal(told.headers["x-mail-signature"], proof(told.body));
  const { tries, ...rest } = await tried(app, id(told), 1);
  assert.deepEqual(rest, { id: id(told), type: "mail.arrived", url: receiver.url });
  assert.equal(tries[0]?.status, 200);
  assert.ok(Math.abs(Date.parse(tries[0].at) - Date.now()) < 5_000, "the time is the real one");
});

test("mail_bounced_comes_once_for_each_bad_address", async (t) => {
  const { app, receiver } = await ready(t);
  const sent = await app.send({ to: [NOBODY, "other@x"] });
  await app.time(at(1000));
  const told = (await receiver.until(3)).slice(1).map(event);
  const { mails } = await app.thread(sent.thread_id);
  assert.deepEqual(new Set(told.map(({ type }) => type)), new Set(["mail.bounced"]));
  assert.deepEqual(
    told.map(({ mail }) => mail).toSorted((one, other) => (one.id < other.id ? -1 : 1)),
    mails.slice(1),
  );
  await quiet(receiver, 3);
});

test("each_webhook_gets_only_its_events_with_its_own_secret", async (t) => {
  const { app, receiver: both } = await ready(t);
  const [arrived, bounced] = [await new Receiver().start(t), await new Receiver().start(t)];
  await hooked(app, arrived.url, ["mail.arrived"], "another secret 1");
  await hooked(app, bounced.url, ["mail.bounced"], "another secret 2");
  await app.arrive();
  await app.send({ to: [NOBODY] });
  await app.time(at(120));
  await both.until(3);
  const types = (one: Receiver): string[] => one.received.slice(1).map((told) => event(told).type);
  await quiet(arrived, 2);
  assert.deepEqual([types(arrived), types(bounced)], [["mail.arrived"], ["mail.bounced"]]);
  const body = arrived.received[1]?.body ?? "";
  assert.equal(arrived.received[1]?.headers["x-mail-signature"], proof(body, "another secret 1"));
});

test("the_users_own_calls_send_nothing", async (t) => {
  const { app, receiver } = await ready(t);
  const mail = await app.arrive();
  await receiver.until(2);
  await replied(app, mail.id);
  const sent = await app.send();
  await undone(app, sent.id);
  await drafted(app, { in_reply_to: mail.id });
  good(await app.call("PATCH", `/threads/${mail.thread_id}`, { place: "trash", unread: false }));
  good(await app.call("POST", `/drafts/${sent.id}/send`));
  await app.time(at(5000));
  await quiet(receiver, 2);
});

test("a_refused_delivery_is_sent_twice_more_with_the_same_id_and_body", async (t) => {
  const { app, receiver } = await ready(t);
  receiver.status = 500;
  await app.arrive();
  const [, first, second, third] = await receiver.until(4);
  assert.ok(first && second && third);
  for (const again of [second, third]) {
    assert.equal(again.body, first.body);
    assert.equal(id(again), id(first));
    assert.equal(again.headers["x-mail-signature"], proof(first.body));
  }
  const { tries } = await tried(app, id(first), 3);
  assert.deepEqual(
    tries.map(({ status }) => status),
    [500, 500, 500],
  );
  await quiet(receiver, 4);
});

test("a_delivery_taken_at_the_second_try_is_not_sent_again", async (t) => {
  const { app, receiver } = await ready(t);
  receiver.status = 503;
  await app.arrive();
  await receiver.until(2);
  receiver.status = 204;
  await receiver.until(3);
  await quiet(receiver, 3);
});

test("a_redirect_is_not_followed_and_counts_as_a_failure", async (t) => {
  const app = await started(t);
  const target = await new Receiver().start(t);
  let moved = false;
  const url = await listener(t, (request, response) => {
    request.resume();
    response.writeHead(moved ? 307 : 200, { Location: target.url }).end();
  });
  await hooked(app, url);
  moved = true;
  await app.arrive();
  const last = (await deliveries(app)).deliveries.find(({ type }) => type === "mail.arrived");
  const { tries } = await tried(app, last?.id ?? "", 3);
  assert.deepEqual(
    tries.map(({ status }) => status),
    [307, 307, 307],
  );
  assert.equal(target.received.length, 0);
});

test("a_slow_receiver_holds_up_no_other_delivery", async (t) => {
  const app = await started(t);
  let silent = false;
  const url = await listener(t, (request, response) => {
    request.resume();
    if (!silent) {
      response.writeHead(200).end();
    }
  });
  await hooked(app, url);
  const other = await new Receiver().start(t);
  await hooked(app, other.url);
  silent = true;
  await app.arrive();
  await app.arrive();
  await other.until(3);
});

test("a_broken_connection_is_a_try_with_no_status", async (t) => {
  const app = await started(t);
  let broken = false;
  const url = await listener(t, (request, response) => {
    if (broken) {
      request.socket.destroy();
    } else {
      response.writeHead(200).end();
    }
  });
  await hooked(app, url);
  broken = true;
  await app.arrive();
  const last = (await deliveries(app)).deliveries.find(({ type }) => type === "mail.arrived");
  const { tries } = await tried(app, last?.id ?? "", 3);
  assert.deepEqual(
    tries.map(({ status }) => status),
    [null, null, null],
  );
});

test("deleting_a_webhook_drops_its_held_deliveries_and_no_others", async (t) => {
  const { app, receiver, hook } = await ready(t);
  const other = await new Receiver().start(t);
  await hooked(app, other.url);
  good(await app.happen("webhook_delay"));
  const mail = await app.arrive();
  assert.equal((await deliveries(app)).held.length, 2);
  const gone = await app.call("DELETE", `/webhooks/${hook}`);
  assert.deepEqual([gone.status, gone.text], [204, ""]);
  refused(await app.call("DELETE", `/webhooks/${hook}`), 404, "not_found");
  assert.equal((await deliveries(app)).held.length, 1);
  good(await app.happen("webhook_delay", { release: [] }));
  const told = (await other.until(2))[1];
  assert.deepEqual(told && event(told).mail, mail);
  await app.arrive();
  await other.until(3);
  await quiet(receiver, 1);
});

test("deleting_a_webhook_stops_the_tries_still_to_come", async (t) => {
  const { app, receiver, hook } = await ready(t);
  receiver.status = 500;
  await app.arrive();
  await receiver.until(2);
  assert.equal((await app.call("DELETE", `/webhooks/${hook}`)).status, 204);
  await quiet(receiver, 2);
  await app.reset();
  receiver.status = 200;
  assert.equal(await hooked(app, receiver.url), hook);
  await app.arrive();
  await receiver.until(4);
});

test("an_answer_in_pieces_that_takes_too_long_in_all_is_a_failed_try", async (t) => {
  const url = await listener(t, (_, response) => {
    response.writeHead(200);
    const pieces = setInterval(() => response.write("piece"), 50);
    response.on("close", () => {
      clearInterval(pieces);
    });
  });
  const sender = new Sender([], 0.3);
  await assert.rejects(sender.test({ url, secret: SECRET, events: ["mail.arrived"] }), {
    code: "webhook_refused",
  });
  assert.deepEqual(
    sender.shown().deliveries[0]?.tries.map(({ status }) => status),
    [null],
  );
});

test("a_strange_address_never_breaks_the_sender", async (t) => {
  const { app, receiver } = await ready(t);
  for (const url of [
    ...["http://a..invalid/x", "https://a..invalid/x", "http://.../", "http://me:pw@127.0.0.1:9/"],
    `https://${"a".repeat(300)}/`,
  ]) {
    const asked = await app.call("POST", "/webhooks", { url, secret: SECRET, events: BOTH });
    refused(asked, 422, "webhook_refused");
  }
  await app.arrive();
  await receiver.until(2);
});

test("held_deliveries_go_out_in_the_order_asked_for", async (t) => {
  const { app, receiver } = await ready(t);
  assert.deepEqual(good(await app.happen("webhook_delay")), { held: [] });
  const mails = [await app.arrive(), await app.arrive(), await app.arrive(), await app.arrive()];
  const { held } = await deliveries(app);
  assert.equal(held.length, 4);
  assert.deepEqual(good(await app.happen("webhook_delay")), { held });
  refused(await app.happen("webhook_delay", { release: [held[1], "other"] }), 404, "not_found");
  await quiet(receiver, 1);
  assert.deepEqual((await deliveries(app)).held, held);
  const release = [held[3], held[1]];
  assert.deepEqual(good(await app.happen("webhook_delay", { release })), { held: [] });
  const told = (await receiver.until(5)).slice(1);
  assert.deepEqual(told.map(id), [held[3], held[1], held[0], held[2]]);
  assert.deepEqual(
    told.map((one) => event(one).mail.id),
    [mails[3]?.id, mails[1]?.id, mails[0]?.id, mails[2]?.id],
  );
  assert.ok(told.every((one) => one.headers["x-mail-signature"] === proof(one.body)));
  await app.arrive();
  await receiver.until(6);
});

test("a_held_delivery_shows_the_mail_as_it_was_when_it_arrived", async (t) => {
  const { app, receiver } = await ready(t);
  good(await app.happen("webhook_delay"));
  const mail = await app.arrive();
  good(await app.call("PATCH", `/threads/${mail.thread_id}`, { unread: false }));
  good(await app.happen("webhook_delay", { release: [] }));
  const told = (await receiver.until(2))[1];
  assert.deepEqual(told && event(told).mail, mail);
});

test("the_test_event_is_sent_also_while_deliveries_are_held", async (t) => {
  const app = await started(t);
  good(await app.happen("webhook_delay"));
  const receiver = await new Receiver().start(t);
  await hooked(app, receiver.url);
  await quiet(receiver, 1);
});

test("a_repeat_has_the_same_id_and_body_and_a_right_proof", async (t) => {
  const { app, receiver } = await ready(t);
  await app.arrive();
  await receiver.until(2);
  good(await app.happen("webhook_repeat"));
  const [, first, again] = await receiver.until(3);
  assert.ok(first && again);
  assert.deepEqual([id(again), again.body], [id(first), first.body]);
  assert.equal(again.headers["x-mail-signature"], proof(first.body));
  await tried(app, id(first), 2);
});

test("a_false_delivery_has_a_new_id_the_old_body_and_a_wrong_proof", async (t) => {
  const { app, receiver } = await ready(t);
  await app.arrive();
  await receiver.until(2);
  good(await app.happen("webhook_false"));
  const [, first, wrong] = await receiver.until(3);
  assert.ok(first && wrong);
  assert.equal(wrong.body, first.body);
  assert.notEqual(id(wrong), id(first));
  assert.notEqual(wrong.headers["x-mail-signature"], proof(first.body));
  assert.ok(String(wrong.headers["x-mail-signature"]).startsWith("sha256="));
  assert.equal((await tried(app, id(wrong), 1)).type, "mail.arrived");
  good(await app.happen("webhook_repeat"));
  const last = (await receiver.until(4))[3];
  assert.ok(last);
  assert.equal(id(last), id(first), "a false delivery is never the last one");
  assert.equal(last.headers["x-mail-signature"], proof(first.body));
});

test("without_a_delivery_begun_there_is_nothing_to_repeat", async (t) => {
  const { app, receiver } = await ready(t);
  refused(await app.happen("webhook_repeat"), 404, "not_found");
  refused(await app.happen("webhook_false"), 404, "not_found");
  good(await app.happen("webhook_delay"));
  await app.arrive();
  refused(await app.happen("webhook_repeat"), 404, "not_found");
  refused(await app.happen("webhook_false"), 404, "not_found");
  await quiet(receiver, 1);
});

test("the_tests_repeats_and_false_ones_are_listed", async (t) => {
  const { app, receiver } = await ready(t);
  await app.arrive();
  await receiver.until(2);
  good(await app.happen("webhook_false"));
  await receiver.until(3);
  const { deliveries: all, held } = await deliveries(app);
  assert.deepEqual(
    [all.map(({ type }) => type), held],
    [["webhook.test", "mail.arrived", "mail.arrived"], []],
  );
  assert.equal(new Set(all.map((one) => one.id)).size, 3);
});

test("tries_to_come_are_lost_in_a_reset_and_the_webhooks_go_with_the_data", async (t) => {
  const { app, receiver } = await ready(t);
  receiver.status = 500;
  await app.arrive();
  await receiver.until(2);
  await app.reset();
  await quiet(receiver, 2);
  await app.arrive();
  await quiet(receiver, 2);
});

test("delivery_ids_are_not_counted_again_after_a_reset", async (t) => {
  const { app, receiver } = await ready(t);
  await app.arrive();
  await receiver.until(2);
  await app.reset();
  await hooked(app, receiver.url);
  await app.arrive();
  const told = await receiver.until(4);
  assert.equal(new Set(told.map(id)).size, 4);
});

test("the_list_of_deliveries_does_not_show_the_secret", async (t) => {
  const { app } = await ready(t);
  assert.ok(!JSON.stringify(await deliveries(app)).includes(SECRET));
});
