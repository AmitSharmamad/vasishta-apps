/** The test controls: what happens from outside, the time, the changes, reset, restart, the data. */

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { DatabaseSync } from "node:sqlite";
import test from "node:test";

import type { Mail } from "../src/shapes.ts";
import {
  ANN,
  BEN,
  CARA,
  good,
  NOBODY,
  refused,
  SMALL,
  started,
  type App,
  type Given,
} from "./app.ts";
import { at, changed, drafted, MONTH, range, replied, undone, unchanged } from "./tools.ts";

const FILE = { name: "a.txt", type: "text/plain", text: "a" } as const;
const REAL = JSON.parse(
  readFileSync(new URL("../data/mail.json", import.meta.url), "utf8"),
) as Given;

/** Everything there is, for comparing two moments. */
async function everything(app: App): Promise<unknown> {
  const threads = [];
  const lines = [];
  for (const search of [{}, { in: "drafts" }, { in: "trash" }]) {
    for (let page: string | null = ""; page !== null;) {
      const found = await app.page(page === "" ? search : { ...search, page });
      lines.push(...found.mails);
      page = found.next_page;
    }
  }
  for (const id of new Set(lines.map(({ thread_id }) => thread_id))) {
    threads.push(await app.thread(id));
  }
  const labels = good(await app.call("GET", "/labels"));
  const { now } = good(await app.control("GET", "/health")) as { now: string };
  return { now, lines, threads, labels, changes: await app.changes() };
}

/** Some of everything, with things still to come at 60, 120 and 30 days. */
async function busy(app: App): Promise<void> {
  const mail = await app.arrive({ to: [ANN, CARA], attachments: [FILE] });
  await replied(app, mail.id, { all: true, attachments: [{ attachment_id: "att_1" }] });
  await drafted(app, { in_reply_to: mail.id, text: "Later" });
  await app.send({ to: [NOBODY, BEN], cc: ["other@x"] });
  await app.time(at(30));
  const trashed = await app.send({ to: [NOBODY] });
  await changed(app, trashed.thread_id, { place: "trash", add_labels: ["Work"] });
  const gone = await app.arrive();
  await changed(app, gone.thread_id, { place: "trash" });
  good(await app.call("POST", "/labels", { name: "New" }));
}

test("a_mail_arrives_with_what_it_was_given", async (t) => {
  const app = await started(t);
  await app.time(at(9));
  const given = { to: [CARA, "x@y"], cc: ["ANN@test.example", BEN], reply_to: "Desk@x" };
  assert.deepEqual(await app.arrive({ ...given, attachments: [FILE] }), {
    ...{ id: "msg_1", thread_id: "thr_1", state: "received" },
    from: { name: "Ben Stone", email: BEN },
    to: [
      { name: "Cára Lund", email: CARA },
      { name: null, email: "x@y" },
    ],
    cc: [
      { name: "Ann", email: ANN },
      { name: "Ben Stone", email: BEN },
    ],
    ...{ reply_to: { name: null, email: "desk@x" }, subject: "Lunch", text: "At noon?" },
    ...{ date: at(9), unread: true, in_reply_to: null, undo_until: null, bounced: [] },
    attachments: [{ id: "att_1", name: "a.txt", type: "text/plain", size: 1 }],
  });
});

test("a_mail_from_outside_goes_to_the_user_and_may_repeat_and_miss_things", async (t) => {
  const app = await started(t);
  const plain = good(await app.happen("mail_arrives", { from: BEN, text: "" })) as Mail;
  assert.deepEqual([plain.to, plain.subject, plain.text], [[{ name: "Ann", email: ANN }], "", ""]);
  const repeated = await app.arrive({ to: [ANN, CARA, CARA, ANN], cc: [CARA, BEN], subject: "" });
  assert.equal(repeated.to.length + repeated.cc.length, 6);
  assert.equal(repeated.subject, "");
});

test("a_mail_from_outside_that_is_refused", async (t) => {
  const app = await started(t);
  await unchanged(app, async () => {
    for (const more of [
      ...[{ from: NOBODY }, { from: ANN }, { from: "ANN@test.example" }, { from: "ben" }],
      ...[{ to: [CARA] }, { to: [CARA], cc: [BEN] }, { to: [] }, { to: [ANN, "bad"] }],
      ...[{ cc: ["bad"] }, { reply_to: "bad" }],
    ]) {
      const given = { from: BEN, text: "T", ...more };
      refused(await app.happen("mail_arrives", given), 422, "bad_address");
    }
    refused(await app.happen("mail_arrives", { from: BEN }), 400, "malformed");
    refused(await app.happen("mail_arrives", { text: "T" }), 400, "malformed");
    refused(await app.happen("mail_arrives", { from: BEN, text: "T", bcc: [] }), 400, "malformed");
    refused(await app.happen("mail_leaves"), 400, "malformed");
    const answer = { from: BEN, text: "T", in_reply_to: "msg_9" };
    refused(await app.happen("mail_arrives", answer), 404, "not_found");
    const bad = { from: BEN, text: "T", attachments: [{ attachment_id: "att_9" }] };
    refused(await app.happen("mail_arrives", bad), 422, "bad_attachment");
  });
});

test("the_time_moves_forward_only", async (t) => {
  const app = await started(t);
  await app.time(at(10));
  await app.time("2027-03-22T09:00:10+01:00");
  await unchanged(app, async () => {
    refused(await app.control("PUT", "/time", { now: at(9) }), 422, "bad_range");
    for (const now of ["2027-03-22T09:00:00", "2027-03-22T09:00:00.0Z", "tomorrow", 5]) {
      refused(await app.control("PUT", "/time", { now }), 400, "malformed");
    }
  });
  assert.deepEqual(good(await app.control("GET", "/health")), { now: at(10) });
});

test("what_falls_due_at_the_same_time_happens_by_number_and_at_its_own_time", async (t) => {
  const app = await started(t);
  const first = await app.send({ to: [NOBODY, "a@x"] });
  const second = await app.send({ to: ["b@x"] });
  await undone(app, first.id);
  good(await app.call("POST", `/drafts/${first.id}/send`));
  await app.time(at(60));
  const third = await app.send({ to: ["c@x"] });
  await app.time(at(MONTH));
  const bounces = async (id: string): Promise<string[][]> =>
    (await app.thread(id)).mails.slice(1).map((mail) => [mail.id, mail.date]);
  assert.deepEqual(await bounces(first.thread_id), [
    ["msg_4", at(120)],
    ["msg_5", at(120)],
  ]);
  assert.deepEqual(await bounces(second.thread_id), [["msg_6", at(120)]]);
  assert.deepEqual(await bounces(third.thread_id), [["msg_7", at(180)]]);
});

test("one_big_step_of_time_gives_the_same_as_many_small_ones", async (t) => {
  const [big, small] = [await started(t), await started(t)];
  await busy(big);
  await busy(small);
  assert.deepEqual(await everything(big), await everything(small), "the same actions");
  await big.time(at(300));
  for (const second of range(271)) {
    await small.time(at(30 + second));
  }
  assert.deepEqual(await everything(big), await everything(small));
  await big.time(at(MONTH + 31));
  for (const time of [1000, MONTH, MONTH + 29, MONTH + 30, MONTH + 31]) {
    await small.time(at(time));
  }
  assert.deepEqual(await everything(big), await everything(small));
});

test("a_restart_keeps_everything_and_what_is_still_to_come", async (t) => {
  const [app, other] = [await started(t), await started(t)];
  await busy(app);
  await busy(other);
  const before = await everything(app);
  await app.stop();
  await app.start();
  assert.deepEqual(await everything(app), before);
  for (const one of [app, other]) {
    await one.time(at(MONTH + 30));
    await one.arrive({ attachments: [FILE] });
  }
  assert.deepEqual(await everything(app), await everything(other));
});

test("the_changes_are_in_order_and_show_each_kind", async (t) => {
  const app = await started(t);
  const mails: Given["mails"] = range(11).map(() => {
    return { at: at(-60), kind: "arrived" as const, from: BEN, text: "T", attachments: [FILE] };
  });
  mails.push({ at: at(-50), kind: "draft", draft: { text: "D", attachments: [FILE] } });
  await app.reset({ mails });
  assert.deepEqual(await app.changes(), []);
  await changed(app, "thr_10", { place: "archive", add_labels: ["Work"] });
  await changed(app, "thr_9", { unread: false });
  assert.equal((await app.call("DELETE", "/drafts/msg_12")).status, 204);
  for (const name of ["zoo", "Beach"]) {
    good(await app.call("POST", "/labels", { name }));
  }
  const { attachments, ...mail } = await app.arrive({ attachments: [{ ...FILE, text: "é" }] });
  const changes = await app.changes();
  assert.deepEqual(
    changes.map(({ kind, id, change }) => [kind, id, change]),
    [
      ["attachment", "att_12", "deleted"],
      ["attachment", "att_13", "added"],
      ["label", "Beach", "added"],
      ["label", "zoo", "added"],
      ["mail", "msg_9", "changed"],
      ["mail", "msg_12", "deleted"],
      ["mail", "msg_13", "added"],
      ["thread", "thr_10", "changed"],
      ["thread", "thr_12", "deleted"],
      ["thread", "thr_13", "added"],
    ],
  );
  assert.deepEqual(attachments.length, 1);
  assert.deepEqual(changes[6]?.after, { ...mail, attachments: ["att_13"] });
  assert.deepEqual([changes[6].before, changes[5]?.after], [null, null]);
  const { content } = changes[1]?.after as { content: string };
  assert.equal(Buffer.from(content, "base64").toString(), "é");
  assert.deepEqual(changes[7]?.before, {
    ...{ id: "thr_10", place: "inbox", labels: [], deleted_at: null },
  });
  assert.deepEqual(changes[7].after, {
    ...{ id: "thr_10", place: "archive", labels: ["Work"], deleted_at: null },
  });
});

test("a_reset_puts_back_the_starting_data_or_loads_what_it_is_given", async (t) => {
  const app = await started(t);
  const start = await everything(app);
  await busy(app);
  good(await app.control("POST", "/reset"));
  assert.deepEqual(await everything(app), start);
  assert.equal((await app.arrive()).id, "msg_1");
  await app.reset({ now: at(1000), labels: ["Only"] });
  assert.deepEqual(await app.changes(), []);
  assert.deepEqual(good(await app.call("GET", "/labels")), {
    labels: [{ name: "Only", threads: 0 }],
  });
  assert.equal((await app.arrive()).date, at(1000));
});

test("data_that_breaks_a_rule_is_refused_and_changes_nothing", async (t) => {
  const app = await started(t);
  await busy(app);
  const arrived = { at: at(-60), kind: "arrived", from: BEN, text: "T" };
  const sent = { at: at(-50), kind: "sent", to: [BEN], subject: "S", text: "T" };
  await unchanged(app, async () => {
    for (const mails of [
      [{ ...arrived, from: NOBODY }],
      [{ ...arrived, to: [CARA] }],
      [{ ...sent, to: ["bad"] }],
      [{ ...sent, to: [BEN, BEN] }],
      [{ ...sent, text: "" }],
      [{ ...arrived, in_reply_to: "msg_5" }],
      [{ ...arrived, mark: { add_labels: ["None"] } }],
      [sent, arrived],
      [{ ...arrived, at: at(1) }],
      [sent, { ...arrived, at: at(-1), in_reply_to: "msg_2" }],
      [sent, { ...arrived, at: at(9 - 50), in_reply_to: "msg_1" }],
    ]) {
      const asked = await app.control("POST", "/reset", { ...SMALL, mails });
      assert.ok(asked.status >= 400 && asked.status < 500, JSON.stringify(mails));
    }
  });
});

test("the_starting_data_is_played_through_the_rules", async (t) => {
  const app = await started(t);
  await app.reset({
    mails: [
      { at: at(-500), kind: "sent", to: [NOBODY], subject: "S", text: "T" },
      { at: at(-370), kind: "arrived", from: BEN, text: "T", mark: { place: "archive" } },
      { at: at(-300), kind: "reply", in_reply_to: "msg_3", text: "T", mark: { unread: false } },
      { at: at(-30), kind: "draft", draft: { in_reply_to: "msg_3" } },
      { at: at(-10), kind: "sent", to: [BEN], subject: "S", text: "T" },
    ],
  });
  const { mails } = await app.thread("thr_1");
  assert.deepEqual(
    mails.map(({ id, date }) => [id, date]),
    [
      ["msg_1", at(-500)],
      ["msg_2", at(-380)],
    ],
  );
  const thread = await app.thread("thr_2");
  assert.deepEqual([thread.place, thread.unread, thread.mails.length], ["archive", false, 3]);
  await undone(app, "msg_6");
});

test("the_real_starting_data_is_as_the_rules_say", async (t) => {
  const app = await started(t);
  await app.reset(REAL);
  assert.deepEqual(good(await app.control("GET", "/health")), { now: "2027-03-22T08:00:00Z" });
  assert.deepEqual(await app.changes(), []);
  const outside = await app.found();
  const drafts = await app.found({ in: "drafts" });
  const trash = await app.found({ in: "trash" });
  const all = new Set([...outside, ...drafts, ...trash]);
  assert.equal(all.size, outside.length + drafts.length + trash.length);
  assert.ok(all.size >= 285 && all.size <= 330, `${String(all.size)} mails`);
  assert.equal(drafts.length, 2);
  assert.deepEqual(new Set(all), new Set(range(all.size).map((one) => `msg_${String(one + 1)}`)));
  const threads = new Map<string, Awaited<ReturnType<App["thread"]>>>();
  for (const search of [{}, { in: "drafts" }, { in: "trash" }]) {
    for (let page: string | null = ""; page !== null;) {
      const found = await app.page(page === "" ? search : { ...search, page });
      for (const { thread_id: id } of found.mails) {
        threads.set(id, threads.get(id) ?? (await app.thread(id)));
      }
      page = found.next_page;
    }
  }
  assert.ok(threads.size >= 150 && threads.size <= 170, `${String(threads.size)} threads`);
  const trashed = [...threads.values()].filter(({ place }) => place === "trash");
  assert.ok(trashed.length >= 2 && trashed.length <= 8, `${String(trashed.length)} in the trash`);
  const mails = [...threads.values()].flatMap((thread) => thread.mails);
  assert.equal(
    mails
      .map(({ date }) => date)
      .toSorted()[0]
      ?.slice(0, 9),
    "2026-12-2",
  );
  const own = mails.find(({ state }) => state === "sent");
  assert.deepEqual(own?.from, { name: "Maya Lindqvist", email: "maya@halden.example" });
  const bounced = mails.filter((mail) => mail.bounced.length > 0);
  assert.equal(bounced.length, 1);
  assert.equal(await app.found({ from: "mailer-daemon" }).then((ids) => ids.length), 1);
  const again = mails.filter(
    ({ subject, state, id }) =>
      state === "sent" && subject === bounced[0]?.subject && id !== bounced[0].id,
  );
  assert.equal(again.length, 1, "the mail that bounced was sent again");
  assert.deepEqual(again[0]?.bounced, []);
});

test("the_real_starting_data_gives_the_same_each_time", async (t) => {
  const [one, other] = [await started(t), await started(t)];
  await one.reset(REAL);
  await busy(other);
  await other.reset(REAL);
  await other.stop();
  await other.start();
  for (const app of [one, other]) {
    const { mails } = await app.page({ in: "inbox" });
    await app.call("POST", `/mails/${mails[0]?.id ?? ""}/reply`, { text: "T", all: true });
  }
  await one.time("2027-06-01T00:00:00Z");
  for (const day of range(71)) {
    const time = new Date(Date.UTC(2027, 2, 23 + day)).toISOString().slice(0, 19);
    await other.time(`${time}Z`);
  }
  assert.deepEqual(await everything(one), await everything(other));
});

test("a_plain_reset_restores_the_apps_own_data_after_other_data_and_a_restart", async (t) => {
  const app = await started(t);
  const start = await everything(app);
  const other = { now: at(1000), labels: ["Only"] };
  await app.reset(other);
  good(await app.control("POST", "/reset"));
  assert.deepEqual(await everything(app), start);
  await app.reset(other);
  const loaded = await everything(app);
  await app.stop();
  await app.start();
  assert.deepEqual(await everything(app), loaded);
  good(await app.control("POST", "/reset"));
  assert.deepEqual(await everything(app), start);
});

test("a_reset_that_cant_be_saved_changes_nothing_and_the_next_one_works", async (t) => {
  const app = await started(t);
  await busy(app);
  const start = await everything(app);
  const other = new DatabaseSync(join(app["folder"], "mail.db"));
  other.exec("BEGIN IMMEDIATE");
  const errors = t.mock.method(console, "error", () => undefined);
  const asked = await app.control("POST", "/reset", { ...SMALL, labels: ["Only"] });
  other.close();
  assert.deepEqual([asked.status, errors.mock.callCount()], [500, 1]);
  assert.deepEqual(await everything(app), start);
  await app.reset({ labels: ["Only"] });
  const loaded = await everything(app);
  await app.stop();
  await app.start();
  assert.deepEqual(await everything(app), loaded);
});
