/** The starting data loads through the rules, and data that breaks one is refused. */

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { loaded } from "../src/data.ts";
import { ANN, BEN, CARA, SMALL } from "./helpers.ts";

const AT = "2027-03-01T09:00:00Z";
const hello = { at: AT, person: BEN, to: "general", text: "Hello" };

test("the starting data is what RULES.md says", () => {
  const file = new URL("../data/chat.json", import.meta.url);
  const state = loaded(JSON.parse(readFileSync(file, "utf8")));
  const direct = state.conversations.filter((one) => one.kind === "direct");
  assert.equal(state.now, "2027-03-22T08:00:00Z");
  assert.deepEqual([state.people.length, state.conversations.length, direct.length], [8, 13, 5]);
  const out = state.conversations.filter((one) => !one.members.includes(state.user));
  assert.deepEqual(
    out.map((one) => one.name),
    ["engineering", "sales"],
  );
  assert.equal(state.messages.length, 256);
  assert.equal(state.messages.filter((one) => one.deleted).length, 1);
  assert.deepEqual(
    state.scheduled.map((one) => one.status),
    ["sent", "cancelled", "waiting", "waiting", "waiting"],
  );
});

test("data is played in the order of its times, whatever its order in the file", () => {
  const state = loaded({
    ...SMALL,
    messages: [
      { at: "2027-03-03T09:00:00Z", person: ANN, thread: "first", text: "Third" },
      {
        ...hello,
        key: "first",
        edits: [{ at: "2027-03-04T09:00:00Z", text: "Hello all" }],
        reactions: { heart: [CARA, ANN] },
      },
    ],
    scheduled: [{ at: AT, to: BEN, text: "Second", send_at: "2027-03-02T09:00:00+01:00" }],
  });
  const [first, second, third] = state.messages;
  assert.deepEqual([first?.text, second?.text, third?.text], ["Hello all", "Second", "Third"]);
  assert.equal(first?.edited_at, "2027-03-04T09:00:00Z");
  assert.deepEqual(first.reactions, [{ emoji: "heart", people: [CARA, ANN] }]);
  assert.equal(second?.sent_at, "2027-03-02T08:00:00Z");
  assert.equal(third?.thread_id, "msg_1");
});

test("a person who left a channel was a member until the end", () => {
  const channels = [{ name: "general", topic: "", members: [ANN], left: [BEN] }];
  const state = loaded({ ...SMALL, channels, messages: [hello] });
  assert.deepEqual(state.conversations[0]?.members, [ANN]);
  assert.equal(state.messages.length, 1);
});

test("capitals in a writer's email do not open a second direct conversation", () => {
  const direct = { ...hello, to: ANN };
  const state = loaded({ ...SMALL, messages: [direct, { ...direct, person: "Ben@test.example" }] });
  assert.deepEqual(
    state.messages.map((one) => [one.conversation_id, one.author]),
    [
      ["dm_1", BEN],
      ["dm_1", BEN],
    ],
  );
});

test("impossible data is refused", () => {
  const wrong: [string, object][] = [
    ["not_member", { messages: [{ ...hello, to: "design" }] }],
    ["not_found", { messages: [{ ...hello, to: "nowhere" }] }],
    ["unknown_person", { messages: [{ ...hello, to: CARA }] }],
    ["bad_text", { messages: [{ ...hello, text: " " }] }],
    ["bad_time", { messages: [{ ...hello, at: "2027-03-22T08:00:01Z" }] }],
    ["bad_time", { messages: [{ ...hello, at: "yesterday" }] }],
    ["bad_time", { scheduled: [{ at: AT, to: BEN, text: "x", send_at: AT }] }],
    ["malformed", { messages: [{ ...hello, to: undefined, thread: "none" }] }],
    ["malformed", { messages: [{ ...hello, thread: "none" }] }],
    ["malformed", { messages: [{ ...hello, also_in_conversation: true }] }],
    ["malformed", { messages: [{ ...hello, colour: "red" }] }],
    ["malformed", { messages: [{ ...hello, reactions: { wave: [ANN] } }] }],
    ["malformed", { user: "dan@test.example" }],
    ["malformed", { channels: [...SMALL.channels, SMALL.channels[0]] }],
    ["malformed", { people: [{ ...SMALL.people[0], time_zone: "Mars/Base" }] }],
  ];
  for (const [code, parts] of wrong) {
    assert.throws(() => loaded({ ...SMALL, ...parts }), { code }, JSON.stringify(parts));
  }
});
