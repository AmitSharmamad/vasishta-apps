/** Rules 5 to 11: who a reply reaches, its subject and its text. */

import assert from "node:assert/strict";
import test from "node:test";

import type { Mail } from "../src/shapes.ts";
import { ANN, BEN, CARA, DEV, good, NOBODY, refused, started, type App } from "./app.ts";
import { at, changed, drafted, reached, replied, shown, undone, unchanged } from "./tools.ts";

/** What a reply and a draft of a reply to the mail reach, which must be the same. */
async function reach(app: App, { id }: Mail, all: boolean): Promise<string[][]> {
  const found = reached(await replied(app, id, { all }));
  assert.deepEqual(reached(await drafted(app, { in_reply_to: id, all })), found);
  return found;
}

/** A mail of the user that counts as sent. */
async function sent(app: App, more: object): Promise<Mail> {
  const mail = await app.send(more);
  await app.time(mail.undo_until ?? "");
  return mail;
}

test("rule_5_a_reply_goes_to_the_sender_alone", async (t) => {
  const app = await started(t);
  const mail = await app.arrive({ to: [ANN, CARA], cc: [DEV] });
  assert.deepEqual(await reach(app, mail, false), [[BEN], []]);
  assert.deepEqual(reached(await replied(app, mail.id)), [[BEN], []], "all is false when left out");
});

test("rule_5_a_reply_goes_to_the_reply_to_address_alone", async (t) => {
  const app = await started(t);
  const mail = await app.arrive({ to: [ANN, CARA], cc: [DEV], reply_to: "DESK@test.example" });
  assert.deepEqual(mail.reply_to, { name: null, email: "desk@test.example" });
  assert.deepEqual(await reach(app, mail, false), [["desk@test.example"], []]);
});

const ALL: [string, object, string[][]][] = [
  ["the user alone", {}, [[BEN], []]],
  ["others in to and cc", { to: [CARA, ANN, DEV], cc: [NOBODY] }, [[BEN, CARA, DEV], [NOBODY]]],
  ["the user in cc", { to: [CARA], cc: [ANN, DEV] }, [[BEN, CARA], [DEV]]],
  ["the sender in to", { to: [CARA, BEN, ANN] }, [[BEN, CARA], []]],
  ["the sender in cc", { to: [ANN, CARA], cc: [BEN, DEV] }, [[BEN, CARA], [DEV]]],
  ["twice in to", { to: [CARA, ANN, DEV, CARA] }, [[BEN, CARA, DEV], []]],
  ["in to and cc", { to: [ANN, CARA], cc: [DEV, CARA, DEV] }, [[BEN, CARA], [DEV]]],
  ["reply_to", { to: [ANN, CARA], cc: [DEV], reply_to: NOBODY }, [[NOBODY, CARA], [DEV]]],
  ["reply_to, sender in to", { to: [ANN, BEN], reply_to: NOBODY }, [[NOBODY, BEN], []]],
  ["reply_to, sender in cc", { cc: [BEN], reply_to: NOBODY }, [[NOBODY], [BEN]]],
  ["reply_to is in to", { to: [CARA, ANN, DEV], reply_to: DEV }, [[DEV, CARA], []]],
  [
    "reply_to is in cc",
    { to: [CARA, ANN], cc: [DEV, NOBODY], reply_to: DEV },
    [[DEV, CARA], [NOBODY]],
  ],
  ["reply_to is the sender", { to: [ANN, CARA], reply_to: BEN }, [[BEN, CARA], []]],
  ["reply_to is the user", { to: [ANN, CARA], cc: [DEV], reply_to: ANN }, [[CARA], [DEV]]],
];

for (const [name, given, expected] of ALL) {
  test(`rule_6_and_8_a_reply_to_all_with_${name}`, async (t) => {
    const app = await started(t);
    assert.deepEqual(await reach(app, await app.arrive(given), true), expected);
  });
}

test("rule_7_a_reply_to_a_sent_mail_goes_to_its_to", async (t) => {
  const app = await started(t);
  const mail = await sent(app, { to: [CARA, BEN], cc: [DEV] });
  assert.deepEqual(await reach(app, mail, false), [[CARA, BEN], []]);
  assert.deepEqual(await reach(app, mail, true), [[CARA, BEN], [DEV]]);
});

test("rule_7_and_8_the_user_is_left_out_of_a_reply_to_a_sent_mail", async (t) => {
  const app = await started(t);
  const inTo = await sent(app, { to: [CARA, ANN, BEN], cc: [DEV] });
  assert.deepEqual(await reach(app, inTo, false), [[CARA, BEN], []]);
  assert.deepEqual(await reach(app, inTo, true), [[CARA, BEN], [DEV]]);
  const inCc = await sent(app, { to: [CARA], cc: [ANN, DEV] });
  assert.deepEqual(await reach(app, inCc, true), [[CARA], [DEV]]);
});

test("rule_8_and_12_a_reply_that_reaches_nobody_in_to_is_incomplete", async (t) => {
  const app = await started(t);
  const own = await sent(app, { to: [ANN], cc: [BEN] });
  const back = await app.arrive({ reply_to: ANN });
  for (const [id, all] of [
    [own.id, false],
    [own.id, true],
    [back.id, false],
    [back.id, true],
  ] as const) {
    const asked = await unchanged(app, () =>
      app.call("POST", `/mails/${id}/reply`, { text: "T", all }),
    );
    assert.deepEqual(refused(asked, 422, "incomplete")["missing"], ["to"]);
  }
  const draft = await drafted(app, { in_reply_to: own.id, all: true });
  assert.deepEqual(reached(draft), [[], [BEN]]);
});

test("rule_7_a_reply_to_a_changed_reply_goes_to_what_was_sent", async (t) => {
  const app = await started(t);
  const { id } = await app.arrive({ to: [ANN, CARA] });
  const draft = await drafted(app, { in_reply_to: id, all: true, text: "T" });
  good(await app.call("PATCH", `/drafts/${draft.id}`, { to: [DEV], cc: [BEN] }));
  good(await app.call("POST", `/drafts/${draft.id}/send`));
  await app.time(at(60));
  assert.deepEqual(await reach(app, draft, true), [[DEV], [BEN]]);
});

test("rule_9_the_subject_gets_one_re", async (t) => {
  const app = await started(t);
  for (const [subject, expected] of [
    ["Plan", "Re: Plan"],
    ["Re: Plan", "Re: Plan"],
    ["RE:Plan", "RE:Plan"],
    ["re: re: Plan", "re: re: Plan"],
    ["Re:", "Re:"],
    ["Re", "Re: Re"],
    ["Regards", "Re: Regards"],
    ["Re : Plan", "Re: Re : Plan"],
    ["Fwd: Re: Plan", "Re: Fwd: Re: Plan"],
    ["AW: Plan", "Re: AW: Plan"],
    ["", "Re: "],
  ]) {
    const { id } = await app.arrive({ subject });
    assert.equal((await replied(app, id)).subject, expected);
    assert.equal((await drafted(app, { in_reply_to: id })).subject, expected);
    assert.equal((await app.arrive({ in_reply_to: id, subject: undefined })).subject, expected);
  }
});

test("rule_9_the_subject_is_that_of_the_mail_answered_not_of_the_thread", async (t) => {
  const app = await started(t);
  const first = await app.arrive({ subject: "One" });
  const second = await app.arrive({ subject: "Two", in_reply_to: first.id });
  assert.equal((await replied(app, second.id)).subject, "Re: Two");
  assert.equal((await app.thread(first.thread_id)).subject, "One");
});

test("rule_10_a_draft_and_a_mail_still_sending_cant_be_answered_by_anybody", async (t) => {
  const app = await started(t);
  const draft = await drafted(app, { to: [BEN], text: "T" });
  const sending = await app.send();
  const answers = async (id: string): Promise<void> => {
    await unchanged(app, async () => {
      refused(await app.call("POST", `/mails/${id}/reply`, { text: "T" }), 409, "not_sent");
      refused(await app.call("POST", "/drafts", { in_reply_to: id }), 409, "not_sent");
      const arrival = { from: BEN, text: "T", in_reply_to: id };
      refused(await app.happen("mail_arrives", arrival), 409, "not_sent");
    });
  };
  await answers(draft.id);
  await answers(sending.id);
  await app.time(at(59));
  await answers(sending.id);
  await app.time(at(60));
  assert.equal((await app.arrive({ in_reply_to: sending.id })).thread_id, sending.thread_id);
  assert.equal((await replied(app, sending.id)).thread_id, sending.thread_id);
});

test("rule_10_a_mail_taken_back_cant_be_answered", async (t) => {
  const app = await started(t);
  const { id } = await app.send();
  await undone(app, id);
  await app.time(at(500));
  refused(await app.call("POST", `/mails/${id}/reply`, { text: "T" }), 409, "not_sent");
});

test("rule_10_a_bounce_can_be_answered_and_the_answer_bounces", async (t) => {
  const app = await started(t);
  const mail = await app.send({ to: [NOBODY] });
  await app.time(at(120));
  const bounce = (await app.thread(mail.thread_id)).mails[1];
  assert.ok(bounce);
  const answer = await replied(app, bounce.id, { all: true });
  assert.deepEqual(reached(answer), [["mailer-daemon@localhost"], []]);
  assert.equal(answer.subject, "Re: Undelivered: Plan");
  await app.time(at(240));
  assert.deepEqual((await shown(app, answer)).bounced, ["mailer-daemon@localhost"]);
});

test("rule_11_and_21_a_reply_has_only_the_text_given_and_names_the_mail_answered", async (t) => {
  const app = await started(t);
  const mail = await app.arrive({ text: "A long question" });
  const text = "  Yes,\n\nat noon. ";
  const reply = await replied(app, mail.id, { text });
  assert.deepEqual(
    [reply.text, reply.in_reply_to, reply.thread_id, reply.state, reply.attachments],
    [text, mail.id, mail.thread_id, "sending", []],
  );
});

test("rule_29_a_mail_in_the_trash_cant_be_answered_until_it_is_taken_out", async (t) => {
  const app = await started(t);
  const mail = await app.arrive();
  await changed(app, mail.thread_id, { place: "trash" });
  await unchanged(app, async () => {
    refused(await app.call("POST", `/mails/${mail.id}/reply`, { text: "T" }), 409, "in_trash");
    refused(await app.call("POST", "/drafts", { in_reply_to: mail.id }), 409, "in_trash");
  });
  await changed(app, mail.thread_id, { place: "archive" });
  await replied(app, mail.id);
});
