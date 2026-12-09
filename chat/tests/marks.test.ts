/** Rules 19 to 24: mentions and reactions. */

import assert from "node:assert/strict";
import { test } from "node:test";
import { ANN, BEN, CARA, SMALL, messageOf, started } from "./helpers.ts";
import type { App } from "./helpers.ts";
import { conversation, heard, shown, somebody, stopped, unchanged } from "./shared.ts";

const EMOJI = [
  "thumbs_up",
  "thumbs_down",
  "heart",
  "tada",
  "eyes",
  "check",
  "laugh",
  "thinking",
  "thanks",
  "rocket",
];

async function mentioned(app: App, text: string): Promise<string[]> {
  return (await app.send({ to: "ch_1", text })).mentions;
}

test("rule_19: capital and small letters are the same in a mention", async (context) => {
  const app = await started(context);
  for (const text of ["@ben", "@BEN", "@bEn"]) {
    assert.deepEqual(await mentioned(app, text), [BEN], text);
  }
  for (const text of ["ben", "@ ben", "@be", "Ben@test.example", "＠ben"]) {
    assert.deepEqual(await mentioned(app, text), [], text);
  }
});

test("rule_20: the sign before a mention is no letter and no digit", async (context) => {
  const app = await started(context);
  for (const before of ["(", " ", "\n", "_", "-", "@", ".", "😀", "中", "٣", "#"]) {
    assert.deepEqual(await mentioned(app, `x ${before}@ben`), [BEN], before);
  }
  for (const before of ["a", "Z", "0", "9", "é", "ж", "Ω"]) {
    assert.deepEqual(await mentioned(app, `x ${before}@ben`), [], before);
  }
});

test("rule_20: the sign after a mention is no letter, digit, _, - or @", async (context) => {
  const app = await started(context);
  for (const next of [",", "'s", ")", ".", " x", "\n", "😀", "中", "٣", ":", "/", "+"]) {
    assert.deepEqual(await mentioned(app, `@ben${next}`), [BEN], next);
  }
  for (const next of ["s", "S", "0", "9", "_", "-", "@", "@test.example", "é", "ж"]) {
    assert.deepEqual(await mentioned(app, `@ben${next}`), [], next);
  }
});

test("rule_20: a letter of two code units is a letter too", async (context) => {
  const app = await started(context);
  assert.equal("𐐨".toUpperCase(), "𐐀");
  const found = [await mentioned(app, "𐐨@ben"), await mentioned(app, "@ben𐐨")];
  assert.deepEqual(found, [[], []]);
});

test("rule_20: a failed mention does not hide a good one after it", async (context) => {
  const app = await started(context);
  assert.deepEqual(await mentioned(app, "@bens and @ben"), [BEN]);
  assert.deepEqual(await mentioned(app, "x@ben, @ben-x, (@ben)"), [BEN]);
  assert.deepEqual(await mentioned(app, "@ben@ben"), []);
});

test("rule_20: a name that begins another is not mentioned by it", async (context) => {
  const app = await started(context);
  const people = [...SMALL.people, ...["benny", "ben-o", "ben_2"].map(somebody)];
  await app.reset({ people });
  assert.deepEqual(await mentioned(app, "@benny"), ["benny@test.example"]);
  assert.deepEqual(await mentioned(app, "@Ben-O"), ["ben-o@test.example"]);
  assert.deepEqual(await mentioned(app, "@ben_2, @ben"), ["ben_2@test.example", BEN]);
});

test("rule_21: each person is named once, in the order of first mention", async (context) => {
  const app = await started(context);
  assert.deepEqual(await mentioned(app, "@cara @ben @CARA @ann @ben"), [CARA, BEN, ANN]);
});

test("rule_21: a person who is no member can be mentioned, and is not added", async (context) => {
  const app = await started(context);
  const sent = await app.send({ to: "ch_3", text: "Ask @ben" });
  assert.deepEqual(sent.mentions, [BEN]);
  assert.deepEqual((await conversation(app, "ch_3")).members, [CARA, ANN]);
});

test("rule_22: these ten emoji and no other", async (context) => {
  const app = await started(context);
  const { id } = await heard(app, { to: "ch_1" });
  const path = `/messages/${id}/reactions`;
  for (const emoji of EMOJI) await app.good("POST", path, { emoji, reacted: "true" });
  const wanted = EMOJI.map((emoji) => ({ emoji, people: [ANN] }));
  assert.deepEqual((await shown(app, id)).reactions, wanted);
  for (const emoji of ["wave", "Heart", ":heart:", "❤️", "constructor", "heart "]) {
    await unchanged(app, "malformed", "POST", path, { emoji, reacted: "true" });
    await stopped(app, "malformed", "react", { person: BEN, message: id, emoji });
  }
});

test("rule_23: asking for what is already so changes nothing", async (context) => {
  const app = await started(context);
  const { id } = await heard(app, { to: "ch_1" });
  const path = `/messages/${id}/reactions`;
  const none = messageOf(await app.good("POST", path, { emoji: "heart", reacted: "false" }));
  assert.deepEqual(none.reactions, []);
  await app.good("POST", path, { emoji: "heart", reacted: "true" });
  await app.happen("react", { person: BEN, message: id, emoji: "heart" });
  const again = messageOf(await app.good("POST", path, { emoji: "heart", reacted: "true" }));
  assert.deepEqual(again.reactions, [{ emoji: "heart", people: [ANN, BEN] }]);
  const other = messageOf(await app.good("POST", path, { emoji: "tada", reacted: "false" }));
  assert.deepEqual(other, again);
  assert.equal(again.edited_at, null);
});

test("rule_24: emoji and people are in the order in which they came", async (context) => {
  const app = await started(context);
  const { id } = await app.send({ to: "ch_1", text: "Vote" });
  const reactions = async (person: string, emoji: string, reacted = true) => {
    const path = `/messages/${id}/reactions`;
    const answer = await (person === ANN
      ? app.good("POST", path, { emoji, reacted: String(reacted) })
      : app.happen("react", { person, message: id, emoji, reacted }));
    return messageOf(answer).reactions.map((one) => [one.emoji, ...one.people]);
  };
  await reactions(CARA, "rocket");
  await reactions(BEN, "heart");
  await reactions(BEN, "rocket");
  assert.deepEqual(await reactions(ANN, "rocket"), [
    ["rocket", CARA, BEN, ANN],
    ["heart", BEN],
  ]);
  assert.deepEqual(await reactions(CARA, "rocket", false), [
    ["rocket", BEN, ANN],
    ["heart", BEN],
  ]);
  assert.deepEqual(await reactions(CARA, "rocket"), [
    ["rocket", BEN, ANN, CARA],
    ["heart", BEN],
  ]);
  for (const person of [ANN, BEN]) await reactions(person, "rocket", false);
  assert.deepEqual(await reactions(CARA, "rocket", false), [["heart", BEN]]);
  assert.deepEqual(await reactions(ANN, "rocket"), [
    ["heart", BEN],
    ["rocket", ANN],
  ]);
});

test("rule_24: replies have reactions of their own", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "First" });
  await heard(app, { thread: "msg_1" });
  await app.good("POST", "/messages/msg_2/reactions", { emoji: "eyes", reacted: "true" });
  assert.deepEqual((await shown(app, "msg_2")).reactions, [{ emoji: "eyes", people: [ANN] }]);
  assert.deepEqual((await shown(app, "msg_1")).reactions, []);
});
