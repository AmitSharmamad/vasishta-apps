/** Rules 25 to 28: which messages a search finds, and their order. */

import assert from "node:assert/strict";
import { test } from "node:test";
import { ANN, BEN, CARA, started } from "./helpers.ts";
import type { App } from "./helpers.ts";
import { after, heard, ids, membership, numbered, unchanged } from "./shared.ts";

async function found(app: App, q: string, more: Record<string, string> = {}): Promise<string[]> {
  return ids(await app.all("messages", "/search", { q, ...more }));
}

async function isFound(app: App, text: string, q: string): Promise<boolean> {
  const { id } = await app.send({ to: "ch_1", text });
  return (await found(app, q)).includes(id);
}

test("rule_25: q has 1 to 200 code points", async (context) => {
  const app = await started(context);
  const { id } = await app.send({ to: "ch_1", text: `${"x".repeat(201)} ${"😀".repeat(201)}` });
  assert.deepEqual(await found(app, "x"), [id]);
  assert.deepEqual(await found(app, "x".repeat(200)), [id]);
  assert.deepEqual(await found(app, "😀".repeat(200)), [id]);
  for (const q of ["", "x".repeat(201), "😀".repeat(201)]) {
    await unchanged(app, "malformed", "GET", "/search", { q });
  }
  await unchanged(app, "malformed", "GET", "/search");
});

test("rule_25: every word must be there, in any order, also inside another", async (context) => {
  const app = await started(context);
  const text = "The new icons are ready";
  for (const q of ["icon", "ready new", "con", "new new", " icons  the ", "new\tready\nare", "e"]) {
    assert.ok(await isFound(app, text, q), q);
  }
  for (const q of ["iconss", "new old", "thenew", "new-icons"]) {
    assert.ok(!(await isFound(app, text, q)), q);
  }
  assert.ok(await isFound(app, text, "new\u00a0icons\u3000ready"));
});

test("rule_25: no sign has a special meaning", async (context) => {
  const app = await started(context);
  const text = 'It is 50% (a_b) "so" *now* c:\\x -no #tag @ben [z] ^ $5 a.c';
  const signs = ["50%", "a_b", '"so"', "*now*", "c:\\x", "-no", "#tag", "@ben", "[z]", "^", "$5"];
  for (const q of signs) assert.ok(await isFound(app, text, q), q);
  for (const q of ["5%0", "a_c", '"is so"', "n*w", "-yes", "a?b", ".*", "from:ann", "so OR zz"]) {
    assert.ok(!(await isFound(app, text, q)), q);
  }
});

test("rule_26: capital letters and accents make no difference on either side", async (context) => {
  const app = await started(context);
  const pairs: [string, string][] = [
    ["Atlântico Foods", "atlantico"],
    ["Atlantico Foods", "ATLÂNTICO"],
    ["Atla\u0302ntico", "atlântico"],
    ["Atlântico", "atla\u0302ntico"],
    ["INÊS", "inês"],
    ["Ines", "INÊS"],
    ["ПРИВЕТ", "привет"],
    ["Ünïcödé", "unicode"],
    ["façade", "FACADE"],
  ];
  for (const [text, q] of pairs) assert.ok(await isFound(app, text, q), `${q} in ${text}`);
});

test("rule_26: capitals inside a longer word of capitals are found", async (context) => {
  const app = await started(context);
  assert.ok(await isFound(app, "ΟΔΟΣΗΜΑ", "ΟΔΟΣ"));
});

test("rule_27: only texts are searched", async (context) => {
  const app = await started(context);
  await heard(app, { to: "ch_1", text: "Nothing" });
  await app.happen("react", { person: CARA, message: "msg_1", emoji: "rocket" });
  for (const q of ["ben", "general", "everything", "rocket", "msg_1", "2027"]) {
    assert.deepEqual(await found(app, q), [], q);
  }
});

test("rule_27: replies, every channel and the direct conversations are searched", async (context) => {
  const app = await started(context);
  await heard(app, { to: "ch_2", text: "plan" });
  await heard(app, { thread: "msg_1", text: "plan" });
  await heard(app, { to: ANN, text: "plan" });
  await app.send({ to: "ch_3", text: "plan" });
  await membership(app, "ch_3", false);
  assert.deepEqual(await found(app, "plan"), numbered("msg", 4, 1));
});

test("rule_27: a scheduled message is found only once it went out", async (context) => {
  const app = await started(context);
  await app.schedule({ to: "ch_1", text: "Surprise", send_at: after(60) });
  await app.schedule({ to: "ch_1", text: "Surprise off", send_at: after(60) });
  await app.good("POST", "/scheduled/sch_2/cancel");
  await app.forward(after(59));
  assert.deepEqual(await found(app, "surprise"), []);
  await app.forward(after(60));
  assert.deepEqual(await found(app, "surprise"), ["msg_1"]);
});

test("rule_27: an edited text is searched as it is now", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "Monday" });
  await app.good("PATCH", "/messages/msg_1", { text: "Tuesday" });
  assert.deepEqual([await found(app, "monday"), await found(app, "tuesday")], [[], ["msg_1"]]);
});

test("rule_28: author and conversation narrow the search, together too", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "plan" });
  await heard(app, { to: "ch_1", text: "plan" });
  await heard(app, { to: ANN, text: "plan" });
  await app.send({ to: BEN, text: "plan" });
  assert.deepEqual(await found(app, "plan", { author: BEN }), ["msg_3", "msg_2"]);
  assert.deepEqual(await found(app, "plan", { author: ANN }), ["msg_4", "msg_1"]);
  assert.deepEqual(await found(app, "plan", { conversation_id: "ch_1" }), ["msg_2", "msg_1"]);
  assert.deepEqual(await found(app, "plan", { conversation_id: "dm_1" }), ["msg_4", "msg_3"]);
  const both = { author: BEN, conversation_id: "dm_1" };
  assert.deepEqual(await found(app, "plan", both), ["msg_3"]);
  assert.deepEqual(await found(app, "plan", { author: CARA }), []);
});

test("rule_28: an unknown author or conversation is refused", async (context) => {
  const app = await started(context);
  const path = "/search";
  await unchanged(app, "unknown_person", "GET", path, { q: "x", author: "dan@test.example" });
  await unchanged(app, "not_found", "GET", path, { q: "x", conversation_id: "ch_4" });
  await unchanged(app, "not_found", "GET", path, { q: "x", conversation_id: "dm_1" });
});

test("rule_28: the newest comes first, by number where the time is the same", async (context) => {
  const app = await started(context);
  for (const id of numbered("msg", 1, 12)) {
    await app.send(id === "msg_5" ? { thread: "msg_1", text: "n" } : { to: "ch_1", text: "n" });
  }
  await app.good("PATCH", "/messages/msg_2", { text: "n, edited later" });
  assert.deepEqual(await found(app, "n"), numbered("msg", 12, 1));
});
