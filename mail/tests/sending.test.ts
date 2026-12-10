/** Rules 12 to 19: sending, undo and bounces. */

import assert from "node:assert/strict";
import test from "node:test";

import type { Mail } from "../src/shapes.ts";
import { ANN, BEN, CARA, DEV, good, NOBODY, refused, started } from "./app.ts";
import {
  at,
  changed,
  drafted,
  range,
  redrafted,
  replied,
  shown,
  undone,
  unchanged,
} from "./tools.ts";

const FILE = { name: "a.txt", type: "text/plain", text: "a" };
const OTHER = "other@test.example";
const THIRD = "third@test.example";

test("rule_12_what_is_missing_is_listed_in_order", async (t) => {
  const app = await started(t);
  const full = { to: [BEN], subject: "S", text: "T" };
  const cases: [object, string[]][] = [
    [{ to: [] }, ["to"]],
    [{ to: [], cc: [BEN] }, ["to"]],
    [{ subject: "" }, ["subject"]],
    [{ subject: "   " }, ["subject"]],
    [{ text: "" }, ["text"]],
    [{ text: " \n\r\n " }, ["text"]],
    [{ text: "", to: [] }, ["to", "text"]],
    [{ text: " ", subject: " ", to: [] }, ["to", "subject", "text"]],
  ];
  for (const [without, missing] of cases) {
    const given = { ...full, ...without };
    const draft = await drafted(app, given);
    await unchanged(app, async () => {
      const mail = await app.call("POST", "/mails", given);
      assert.deepEqual(refused(mail, 422, "incomplete")["missing"], missing);
      const sent = await app.call("POST", `/drafts/${draft.id}/send`);
      assert.deepEqual(refused(sent, 422, "incomplete")["missing"], missing);
    });
  }
  const { id } = await app.arrive();
  const reply = await app.call("POST", `/mails/${id}/reply`, { text: "\n" });
  assert.deepEqual(refused(reply, 422, "incomplete")["missing"], ["text"]);
});

test("rule_12_only_spaces_and_line_breaks_count_as_none", async (t) => {
  const app = await started(t);
  for (const text of ["\t", "\u00a0", " \u2003 "]) {
    const sent = await app.send({ subject: "S", text });
    assert.equal(sent.text, text);
  }
});

test("rule_12_the_longest_subject_and_text", async (t) => {
  const app = await started(t);
  const subject = "é".repeat(200);
  const text = "a".repeat(20_000);
  const sent = await app.send({ subject, text });
  assert.deepEqual([sent.subject, sent.text], [subject, text]);
  const { id } = await app.arrive();
  assert.equal((await replied(app, id, { text })).text, text);
  const draft = await drafted(app, { subject, text });
  for (const more of [
    { subject: `${subject}a` },
    { text: `${text}a` },
    { subject: "two\nlines" },
    { subject: "two\rlines" },
  ]) {
    const given = { to: [BEN], subject: "S", text: "T", ...more };
    refused(await app.call("POST", "/mails", given), 400, "malformed");
    refused(await app.call("POST", "/drafts", given), 400, "malformed");
    refused(await app.call("PATCH", `/drafts/${draft.id}`, more), 400, "malformed");
  }
  const long = await app.call("POST", `/mails/${id}/reply`, { text: `${text}a` });
  refused(long, 400, "malformed");
});

test("rule_12_re_may_make_a_subject_longer", async (t) => {
  const app = await started(t);
  const subject = "a".repeat(200);
  const { id } = await app.arrive({ subject });
  assert.equal((await replied(app, id)).subject, `Re: ${subject}`);
  const draft = await drafted(app, { in_reply_to: id });
  await redrafted(app, draft.id, { text: "T" });
  const sent = good(await app.call("POST", `/drafts/${draft.id}/send`)) as Mail;
  assert.equal(sent.subject, `Re: ${subject}`);
});

test("rule_13_a_mail_is_sending_for_60_seconds_and_then_sent", async (t) => {
  const app = await started(t);
  await app.time(at(5));
  const mail = await app.send({ cc: [CARA] });
  assert.deepEqual(mail, {
    ...{ id: "msg_1", thread_id: "thr_1", state: "sending", from: { name: "Ann", email: ANN } },
    ...{ to: [{ name: "Ben Stone", email: BEN }], cc: [{ name: "Cára Lund", email: CARA }] },
    ...{ reply_to: null, subject: "Plan", text: "Here it is.", date: at(5), unread: false },
    ...{ in_reply_to: null, attachments: [], undo_until: at(65), bounced: [] },
  });
  await app.time(at(64));
  assert.deepEqual(await shown(app, mail), mail);
  await app.time(at(65));
  assert.deepEqual(await shown(app, mail), { ...mail, state: "sent", undo_until: null });
});

test("rule_13_a_draft_that_is_sent_keeps_its_id_and_gets_a_new_date", async (t) => {
  const app = await started(t);
  const draft = await drafted(app, { to: [BEN], subject: "S", text: "T", attachments: [FILE] });
  await app.time(at(100));
  const sent = good(await app.call("POST", `/drafts/${draft.id}/send`)) as Mail;
  assert.deepEqual(sent, { ...draft, state: "sending", date: at(100), undo_until: at(160) });
});

for (const seconds of [0, 59]) {
  test(`rule_14_and_15_undo_works_after_${String(seconds)}_seconds`, async (t) => {
    const app = await started(t);
    const mail = await app.send({ to: [BEN, NOBODY], cc: [CARA], attachments: [FILE] });
    await app.time(at(seconds));
    const draft = await undone(app, mail.id);
    assert.deepEqual(draft, { ...mail, state: "draft", date: at(seconds), undo_until: null });
    await app.time(at(500));
    assert.deepEqual((await app.thread(mail.thread_id)).mails, [draft]);
    assert.deepEqual(await app.found(), []);
    assert.deepEqual(await app.found({ in: "drafts" }), [mail.id]);
  });
}

for (const seconds of [60, 61, 500]) {
  test(`rule_14_undo_is_too_late_after_${String(seconds)}_seconds`, async (t) => {
    const app = await started(t);
    const { id } = await app.send();
    await app.time(at(seconds));
    await unchanged(app, async () => {
      refused(await app.call("POST", `/mails/${id}/undo`), 409, "too_late");
    });
  });
}

test("rule_14_only_a_mail_the_user_sent_can_be_taken_back", async (t) => {
  const app = await started(t);
  const mail = await app.arrive();
  const draft = await drafted(app);
  const sent = await app.send();
  await undone(app, sent.id);
  for (const { id } of [mail, draft, sent]) {
    refused(await app.call("POST", `/mails/${id}/undo`), 409, "not_sent");
  }
});

test("rule_15_a_reply_taken_back_is_a_draft_in_the_same_thread", async (t) => {
  const app = await started(t);
  const mail = await app.arrive();
  const reply = await replied(app, mail.id);
  const draft = await undone(app, reply.id);
  assert.deepEqual([draft.thread_id, draft.in_reply_to], [mail.thread_id, mail.id]);
});

test("rule_15_and_18_a_mail_taken_back_and_sent_again_bounces_once", async (t) => {
  const app = await started(t);
  const mail = await app.send({ to: [NOBODY] });
  await app.time(at(50));
  await undone(app, mail.id);
  await app.time(at(55));
  const again = good(await app.call("POST", `/drafts/${mail.id}/send`)) as Mail;
  assert.deepEqual([again.date, again.undo_until], [at(55), at(115)]);
  await app.time(at(114));
  assert.equal((await shown(app, mail)).state, "sending");
  await app.time(at(174));
  assert.equal((await app.thread(mail.thread_id)).mails.length, 1);
  await app.time(at(175));
  assert.equal((await app.thread(mail.thread_id)).mails.length, 2);
  await app.time(at(5000));
  assert.equal((await app.thread(mail.thread_id)).mails.length, 2);
});

test("rule_16_sending_does_not_move_mark_or_label_the_thread", async (t) => {
  const app = await started(t);
  for (const place of ["inbox", "archive"]) {
    const mail = await app.arrive();
    const before = await changed(app, mail.thread_id, { place, add_labels: ["Work"] });
    await replied(app, mail.id);
    const draft = await drafted(app, { in_reply_to: mail.id, text: "T" });
    good(await app.call("POST", `/drafts/${draft.id}/send`));
    const after = await app.thread(mail.thread_id);
    assert.deepEqual({ ...after, mails: after.mails.slice(0, 1) }, before);
    assert.deepEqual([after.place, after.unread, after.labels], [place, true, ["Work"]]);
  }
});

test("rule_17_nobody_known_bounces", async (t) => {
  const app = await started(t);
  const mail = await app.send({ to: [BEN, ANN], cc: [CARA, DEV] });
  await app.time(at(500));
  assert.deepEqual((await app.thread(mail.thread_id)).mails, [
    { ...mail, state: "sent", undo_until: null },
  ]);
});

test("rule_17_to_19_each_bad_address_bounces_in_order_after_120_seconds", async (t) => {
  const app = await started(t);
  const mail = await app.send({ to: [THIRD, BEN, NOBODY], cc: [ANN, OTHER] });
  await changed(app, mail.thread_id, { add_labels: ["Work"] });
  await app.time(at(119));
  assert.deepEqual((await app.thread(mail.thread_id)).mails.length, 1);
  assert.deepEqual((await shown(app, mail)).bounced, []);
  await app.time(at(120));
  const thread = await app.thread(mail.thread_id);
  assert.deepEqual([thread.place, thread.unread, thread.labels], ["inbox", true, ["Work"]]);
  const [first, ...bounces] = thread.mails;
  const bad = [THIRD, NOBODY, OTHER];
  assert.deepEqual(first, { ...mail, state: "sent", undo_until: null, bounced: bad });
  assert.equal(bounces.length, 3);
  for (const [one, email] of bad.entries()) {
    const bounce = bounces[one];
    assert.ok(bounce);
    assert.ok(bounce.text.includes(email));
    assert.ok(bad.every((other) => other === email || !bounce.text.includes(other)));
    assert.deepEqual(bounce, {
      ...{ id: `msg_${String(one + 2)}`, thread_id: mail.thread_id, state: "received" },
      ...{ from: { name: "Mail Delivery", email: "mailer-daemon@localhost" }, cc: [] },
      ...{ to: [{ name: "Ann", email: ANN }], reply_to: null, subject: "Undelivered: Plan" },
      ...{ text: bounce.text, date: at(120), unread: true, in_reply_to: mail.id },
      ...{ attachments: [], undo_until: null, bounced: [] },
    });
  }
});

test("rule_18_a_hundred_bad_addresses_bounce", async (t) => {
  const app = await started(t);
  const to = range(50).map((one) => `to${String(one)}@x`);
  const cc = range(50).map((one) => `cc${String(one)}@x`);
  const mail = await app.send({ to, cc });
  await app.time(at(120));
  assert.deepEqual((await shown(app, mail)).bounced, [...to, ...cc]);
  assert.equal((await app.thread(mail.thread_id)).mails.length, 101);
});

test("rule_19_the_subject_of_a_bounce_may_be_longer_than_200", async (t) => {
  const app = await started(t);
  const mail = await app.send({ to: [NOBODY], subject: "a".repeat(200) });
  await app.time(at(120));
  const bounce = (await app.thread(mail.thread_id)).mails[1];
  assert.equal(bounce?.subject, `Undelivered: ${"a".repeat(200)}`);
});

test("rule_19_and_23_a_bounce_brings_its_thread_back_to_the_inbox", async (t) => {
  const app = await started(t);
  for (const place of ["archive", "trash"]) {
    const { now } = good(await app.control("GET", "/health")) as { now: string };
    const mail = await app.send({ to: [NOBODY] });
    await changed(app, mail.thread_id, { place });
    await app.time(at((Date.parse(now) - Date.parse(at(0))) / 1000 + 120));
    const thread = await app.thread(mail.thread_id);
    assert.deepEqual([thread.place, thread.deleted_at, thread.unread], ["inbox", null, true]);
  }
});
