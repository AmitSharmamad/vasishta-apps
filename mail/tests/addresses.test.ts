/** Rules 1 to 4: addresses. */

import assert from "node:assert/strict";
import test from "node:test";

import type { Mail } from "../src/shapes.ts";
import { ANN, BEN, CARA, NOBODY, refused, started } from "./app.ts";
import {
  at,
  drafted,
  emails,
  range,
  reached,
  redrafted,
  replied,
  shown,
  unchanged,
} from "./tools.ts";

const BAD = [
  ...["", "a", "@", "@b", "a@", "a@b@c", "a@@b", " a@b", "a@b ", "a b@c", "Ben <ben@test.example>"],
  ...[
    "<",
    ">",
    "(",
    ")",
    "[",
    "]",
    ",",
    ";",
    ":",
    '"',
    "\\",
    "\n",
    "\t",
    "\r",
    "\0",
    "\u007f",
  ].flatMap((sign) => [`a${sign}b@c`, `a@b${sign}c`]),
  `${"a".repeat(253)}@b`,
];

test("rule_1_a_bad_address_is_refused_in_to_and_in_cc", async (t) => {
  const app = await started(t);
  await unchanged(app, async () => {
    for (const bad of BAD) {
      for (const lists of [{ to: [bad] }, { to: [BEN], cc: [bad] }]) {
        const given = { ...lists, subject: "S", text: "T" };
        refused(await app.call("POST", "/mails", given), 422, "bad_address");
        refused(await app.call("POST", "/drafts", given), 422, "bad_address");
      }
    }
  });
});

test("rule_1_the_shortest_and_the_longest_address_are_accepted", async (t) => {
  const app = await started(t);
  const longest = `${"a".repeat(252)}@b`;
  assert.equal(longest.length, 254);
  assert.deepEqual(emails((await app.send({ to: ["a@b", longest] })).to), ["a@b", longest]);
});

test("rule_1_other_signs_are_accepted", async (t) => {
  const app = await started(t);
  const to = ["o'neil+tag@x-y.example", "a.b_c%d!#$&*/=?^`{|}~@z", "jörg@müller.example"];
  assert.deepEqual(emails((await app.send({ to })).to), to);
});

test("rule_1_capitals_are_dropped", async (t) => {
  const app = await started(t);
  const sent = await app.send({ to: ["BEN@Test.Example"], cc: ["NoBody@TEST.example"] });
  assert.deepEqual(reached(sent), [[BEN], [NOBODY]]);
  const arrived = await app.arrive({ from: "Ben@TEST.example", to: ["ANN@test.example"] });
  assert.deepEqual([arrived.from.email, emails(arrived.to)], [BEN, [ANN]]);
});

test("rule_2_a_known_address_gets_its_name_and_any_other_has_none", async (t) => {
  const app = await started(t);
  const sent = await app.send({ to: ["BEN@test.example", NOBODY], cc: [ANN] });
  assert.deepEqual(sent.from, { name: "Ann", email: ANN });
  assert.deepEqual(sent.to, [
    { name: "Ben Stone", email: BEN },
    { name: null, email: NOBODY },
  ]);
  assert.deepEqual(sent.cc, [{ name: "Ann", email: ANN }]);
});

test("rule_2_the_sender_of_a_bounce_is_not_on_the_list_and_has_no_name", async (t) => {
  const app = await started(t);
  const daemon = { name: null, email: "mailer-daemon@localhost" };
  const sent = await app.send({ to: [NOBODY], cc: [daemon.email] });
  assert.deepEqual(sent.cc, [daemon]);
  await app.time(at(120));
  const bounce = (await app.thread(sent.thread_id)).mails[1];
  assert.deepEqual((await replied(app, bounce?.id ?? "")).to, [daemon]);
});

test("rule_3_an_address_stands_once_in_to_and_cc_together", async (t) => {
  const app = await started(t);
  const draft = await drafted(app, { to: [BEN], cc: [CARA] });
  await unchanged(app, async () => {
    for (const lists of [
      { to: [BEN, BEN] },
      { to: [BEN, "BEN@test.example"] },
      { to: [BEN], cc: [BEN] },
      { to: [BEN], cc: [CARA, CARA] },
    ]) {
      const given = { ...lists, subject: "S", text: "T" };
      refused(await app.call("POST", "/mails", given), 422, "bad_address");
      refused(await app.call("POST", "/drafts", given), 422, "bad_address");
      refused(await app.call("PATCH", `/drafts/${draft.id}`, lists), 422, "bad_address");
    }
  });
});

test("rule_3_a_changed_list_is_checked_against_the_other_one_kept", async (t) => {
  const app = await started(t);
  const { id } = await drafted(app, { to: [BEN], cc: [CARA] });
  refused(await app.call("PATCH", `/drafts/${id}`, { to: [CARA] }), 422, "bad_address");
  refused(await app.call("PATCH", `/drafts/${id}`, { cc: [BEN] }), 422, "bad_address");
  assert.deepEqual(reached(await redrafted(app, id, { to: [CARA], cc: [BEN] })), [[CARA], [BEN]]);
});

test("rule_3_each_list_has_50_at_most", async (t) => {
  const app = await started(t);
  const to = range(51).map((one) => `to${String(one)}@x`);
  const cc = range(51).map((one) => `cc${String(one)}@x`);
  const sent = await app.send({ to: to.slice(1), cc: cc.slice(1) });
  assert.deepEqual(reached(sent), [to.slice(1), cc.slice(1)]);
  for (const lists of [{ to }, { to: [BEN], cc }]) {
    const given = { ...lists, subject: "S", text: "T" };
    refused(await app.call("POST", "/mails", given), 400, "malformed");
    refused(await app.call("POST", "/drafts", given), 400, "malformed");
  }
});

test("rule_4_a_mail_to_oneself_is_kept_once_and_nothing_arrives", async (t) => {
  const app = await started(t);
  const sent: Mail = await app.send({ to: ["ANN@test.example"], cc: [BEN] });
  await app.time(at(1000));
  assert.deepEqual(await app.found(), [sent.id]);
  const { state, unread, bounced } = await shown(app, sent);
  assert.deepEqual([state, unread, bounced], ["sent", false, []]);
  assert.equal((await app.thread(sent.thread_id)).place, "archive");
});

test("rule_6_a_reply_to_all_with_over_50_in_to_is_refused_whole", async (t) => {
  const app = await started(t);
  const others = range(50).map((one) => `to${String(one)}@x`);
  const most = await app.arrive({ to: others.slice(1), cc: [ANN] });
  const sent = await replied(app, most.id, { all: true });
  assert.deepEqual(reached(sent), [[BEN, ...others.slice(1)], []]);
  const over = await app.arrive({ to: others, cc: [ANN] });
  await unchanged(app, async () => {
    const reply = { text: "T", all: true };
    refused(await app.call("POST", `/mails/${over.id}/reply`, reply), 422, "bad_address");
    const draft = { ...reply, in_reply_to: over.id };
    refused(await app.call("POST", "/drafts", draft), 422, "bad_address");
  });
  assert.deepEqual(reached(await replied(app, over.id)), [[BEN], []]);
});
