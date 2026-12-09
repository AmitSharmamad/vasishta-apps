/** Thousands of random actions from a fixed seed, with "What must always hold" checked after each. */

import assert from "node:assert/strict";
import { test } from "node:test";
import fc from "fast-check";
import { ANN, BEN, CARA, started } from "./helpers.ts";
import type { App } from "./helpers.ts";
import { Model, numberOf } from "./model.ts";
import type { Code, Place } from "./model.ts";
import type { Change } from "../src/store.ts";
import type { Conversation, Message, Scheduled, ShownMessage } from "../src/shapes.ts";
import { ids } from "./shared.ts";

const TEXTS = [
  "The icons are ready",
  "Atlântico: ask @ben, then @Cara",
  "atlantico @bens x@ann",
  "ICON 100% a_b",
  "(@ann) and @BEN's é@cara",
  "Ready?  \n",
  " ",
];
const QUERIES = ["icon", "ATLANTICO", "ready the", "@ben", "%", "a", "é", "nowhere"];
const PEOPLE = [ANN, BEN, CARA];
const PLACES = [
  "ch_1",
  "ch_1",
  "ch_2",
  "ch_3",
  "dm_1",
  "dm_2",
  "ch_9",
  "dan@test.example",
  ...PEOPLE,
];
const GAPS = [-1, 0, 1, 5, 5, 60, 600, 120 * 86_400, 120 * 86_400 + 1];

const step = fc.record({
  what: fc.oneof(
    { weight: 8, arbitrary: fc.constant("send" as const) },
    { weight: 8, arbitrary: fc.constant("reply" as const) },
    { weight: 4, arbitrary: fc.constant("schedule" as const) },
    { weight: 2, arbitrary: fc.constant("edit" as const) },
    { weight: 6, arbitrary: fc.constant("delete" as const) },
    { weight: 5, arbitrary: fc.constant("react" as const) },
    { weight: 2, arbitrary: fc.constant("member" as const) },
    { weight: 1, arbitrary: fc.constant("cancel" as const) },
    { weight: 3, arbitrary: fc.constant("time" as const) },
  ),
  person: fc.constantFrom(...PEOPLE),
  place: fc.constantFrom(...PLACES),
  text: fc.constantFrom(...TEXTS),
  emoji: fc.constantFrom("heart" as const, "tada" as const, "eyes" as const),
  gap: fc.constantFrom(...GAPS),
  /** How far back the message or scheduled message is that the step is about. */
  back: fc.oneof(fc.nat(5), fc.nat(60)),
  isSo: fc.boolean(),
  isReply: fc.boolean(),
  q: fc.constantFrom(...QUERIES),
});
type Step = typeof step extends fc.Arbitrary<infer Made> ? Made : never;

/** The user's call or somebody else's doing; gives the code of the refusal, or null. */
async function asked(
  app: App,
  person: string,
  call: [string, string, Record<string, string>],
  name: string,
  fields: object,
): Promise<Code> {
  if (person === ANN) return (await app.call(...call)).error ?? null;
  const { status, error } = await app.control("POST", "/happen", { name, ...fields });
  return status === 200 ? null : (error ?? "");
}

/** Does one step in the app and in the model, and gives both answers. */
async function taken(app: App, model: Model, one: Step): Promise<[Code, Code]> {
  const { person, text, emoji, isSo } = one;
  const id = model.messages.at(-1 - one.back)?.id ?? "msg_0";
  const isReply = one.what === "reply" || (one.what === "schedule" && one.isReply);
  const where: { to?: string; thread?: string } = isReply ? { thread: id } : { to: one.place };
  const given: Place = { ...where, text, also: isReply && isSo };
  const fields = { ...where, text };
  const path = `/messages/${id}`;
  switch (one.what) {
    case "send":
    case "reply": {
      const also = given.also ? { also_in_conversation: "true" } : {};
      const theirs = { ...fields, person, ...(given.also && { also_in_conversation: true }) };
      const call = ["POST", "/messages", { ...fields, ...also }] as [string, string, typeof fields];
      return [await asked(app, person, call, "message", theirs), model.send(person, given)];
    }
    case "schedule": {
      const send_at = model.time(model.now + one.gap);
      const also = String(given.also);
      const sent = { ...fields, send_at, ...(isReply && { also_in_conversation: also }) };
      const { error } = await app.call("POST", "/scheduled", sent);
      return [error ?? null, model.schedule(given, model.now + one.gap)];
    }
    case "edit":
    case "delete": {
      // From outside, a message is always changed by its own author.
      const author = model.messages.at(-1 - one.back)?.author ?? ANN;
      const who = person === ANN ? ANN : author;
      if (one.what === "delete") {
        const code = await asked(app, who, ["DELETE", path, {}], "delete", { message: id });
        return [code, model.remove(who, id)];
      }
      const code = await asked(app, who, ["PATCH", path, { text }], "edit", { message: id, text });
      return [code, model.edit(who, id, text)];
    }
    case "react": {
      const mine = { emoji, reacted: String(isSo) };
      const theirs = { person, message: id, emoji, reacted: isSo };
      const code = await asked(app, person, ["POST", `${path}/reactions`, mine], "react", theirs);
      return [code, model.react(person, id, emoji, isSo)];
    }
    case "member": {
      const to = one.place.includes("@") ? "ch_2" : one.place;
      const { error } = await app.call("POST", `/conversations/${to}/membership`, {
        member: String(isSo),
      });
      return [error ?? null, model.member(to, isSo)];
    }
    case "cancel": {
      const plan = model.scheduled.at(-1 - one.back)?.id ?? "sch_0";
      const { error } = await app.call("POST", `/scheduled/${plan}/cancel`);
      return [error ?? null, model.cancel(plan)];
    }
    case "time": {
      const seconds = model.now + Math.min(one.gap, 600);
      const { status, error } = await app.control("PUT", "/time", { now: model.time(seconds) });
      if (seconds < model.now) return [error ?? null, "bad_time"];
      model.forward(seconds);
      return [status === 200 ? null : (error ?? ""), null];
    }
  }
}

interface Records {
  conversation: Conversation[];
  message: Message[];
  scheduled: Scheduled[];
}

/** The changes put on the starting data, which is three channels and nothing else. */
function applied(changes: Change[]): Records {
  const start = new Model();
  const records = new Map<string, object>(start.conversations.map((one) => [one.id, one]));
  for (const { id, change, before, after } of changes) {
    assert.deepEqual(before, records.get(id) ?? null, `${id} before`);
    assert.equal(change, before === null ? "added" : after === null ? "deleted" : "changed");
    assert.notDeepEqual(before, after);
    if (after === null) records.delete(id);
    else records.set(id, after);
  }
  const ofKind = (kind: string) =>
    [...records].filter(([id]) => id.startsWith(kind)).map(([, record]) => record);
  return {
    conversation: [...ofKind("ch_"), ...ofKind("dm_")] as Conversation[],
    message: ofKind("msg_") as Message[],
    scheduled: ofKind("sch_") as Scheduled[],
  };
}

/** 1 to 5 of "What must always hold", from the app's data alone. */
function holds({ message, scheduled }: Records, now: number): void {
  const byId = new Map(message.map((one) => [one.id, one]));
  const withReplies = new Set(message.map((one) => one.thread_id));
  let last: Message | undefined;
  for (const one of message) {
    if (one.thread_id !== null) {
      const first = byId.get(one.thread_id);
      assert.deepEqual([first?.thread_id, first?.conversation_id], [null, one.conversation_id]);
    }
    for (const { people } of one.reactions) {
      assert.ok(people.length > 0 && new Set(people).size === people.length, one.id);
    }
    if (one.deleted) assert.ok(withReplies.has(one.id), `${one.id} is empty with no reply`);
    if (last !== undefined) {
      assert.ok(numberOf(one) > numberOf(last) && one.sent_at >= last.sent_at, one.id);
    }
    last = one;
  }
  const sent = scheduled.filter((one) => one.status === "sent").map((one) => one.message_id);
  assert.equal(new Set(sent).size, sent.length);
  for (const one of scheduled) {
    if (one.status === "waiting") assert.ok(Date.parse(one.send_at) > now * 1000, one.id);
    assert.equal(one.message_id !== null, one.status === "sent", one.id);
    assert.equal(one.failure !== null, one.status === "failed", one.id);
    const became = byId.get(one.message_id ?? "");
    if (became !== undefined) assert.equal(became.sent_at, one.send_at);
  }
}

/** Every page of some lists against the model: 6 of "What must always hold". */
async function isListed(
  app: App,
  model: Model,
  { place, q, person, back, isSo }: Step,
): Promise<void> {
  const id = model.conversations.some((one) => one.id === place) ? place : "ch_1";
  const wanted = (messages: Message[]): ShownMessage[] => messages.map((one) => model.shown(one));
  const path = `/conversations/${id}/messages`;
  assert.deepEqual(await app.all("messages", path), wanted(model.listed(id)));
  const narrow: Record<string, string> = isSo ? { author: person, conversation_id: id } : {};
  const found = model.found(q, narrow.author, narrow.conversation_id);
  assert.deepEqual(await app.all("messages", "/search", { q, ...narrow }), wanted(found));
  const named = model.messages.at(-1 - back);
  if (named !== undefined) {
    const first = model.messages.find((one) => one.id === (named.thread_id ?? named.id));
    assert.ok(first);
    const thread = `/messages/${named.id}/thread`;
    assert.deepEqual((await app.good("GET", thread)).first, model.shown(first));
    assert.deepEqual(await app.all("replies", thread), wanted(model.replies(first.id)));
  }
  const status = (["waiting", "sent", "cancelled", "failed"] as const)[back];
  const fields: Record<string, string> = status === undefined ? {} : { status };
  assert.deepEqual(
    ids(await app.all("scheduled", "/scheduled", fields)),
    ids(model.planned(status)),
  );
  assert.deepEqual(ids(await app.all("conversations", "/conversations")), ids(model.conversations));
}

/** The order of a direct conversation's two members is not fixed by the rules used here. */
function settled(conversations: Conversation[]): Conversation[] {
  return conversations.map((one) =>
    one.kind === "direct" ? { ...one, members: one.members.toSorted() } : one,
  );
}

test("random: the app and a simple model agree after every one of 6000 actions", async (context) => {
  const app = await started(context);
  const seen = new Map<string, number>();
  const steps = fc.array(step, { minLength: 300, maxLength: 300 });
  const runs = fc.asyncProperty(steps, async (all) => {
    await app.reset();
    const model = new Model();
    let before = await app.changes();
    for (const [index, one] of all.entries()) {
      const said = `${index}: ${JSON.stringify(one)}`;
      const [got, wanted] = await taken(app, model, one);
      // Which error wins is fixed only for the user's own calls.
      const isFixed =
        one.person === ANN || ["schedule", "member", "cancel", "time"].includes(one.what);
      if (isFixed) assert.equal(got, wanted, said);
      else assert.equal(got === null, wanted === null, `${said} ${got ?? "ok"} ${wanted ?? "ok"}`);
      seen.set(
        `${one.what} ${wanted ?? "ok"}`,
        (seen.get(`${one.what} ${wanted ?? "ok"}`) ?? 0) + 1,
      );
      if (index % 100 === 99) await app.restart();
      const changes = await app.changes();
      if (wanted !== null) assert.deepEqual(changes, before, said);
      before = changes;
      const records = applied(changes);
      holds(records, model.now);
      assert.deepEqual(settled(records.conversation), settled(model.conversations), said);
      assert.deepEqual(records.message, model.messages, said);
      assert.deepEqual(records.scheduled, model.scheduled, said);
      await isListed(app, model, one);
    }
  });
  await fc.assert(runs, { seed: 20_270_322, numRuns: 20, endOnFailure: false });
  for (const outcome of [
    "send not_member",
    "reply not_found",
    "schedule bad_time",
    "delete message_deleted",
    "delete not_author",
    "cancel not_waiting",
    "member not_a_channel",
  ]) {
    assert.ok((seen.get(outcome) ?? 0) > 0, `no step ended with ${outcome}`);
  }
});

test("random: the same actions give the same data", async (context) => {
  const [all] = fc.sample(fc.array(step, { minLength: 300, maxLength: 300 }), {
    seed: 5,
    numRuns: 1,
  });
  assert.ok(all);
  const ends = [];
  for (const round of [1, 2]) {
    const app = await started(context);
    const model = new Model();
    for (const one of all) await taken(app, model, one);
    ends.push(await app.changes());
    assert.ok((ends.at(-1)?.length ?? 0) > 20, String(round));
  }
  assert.deepEqual(ends[0], ends[1]);
});
