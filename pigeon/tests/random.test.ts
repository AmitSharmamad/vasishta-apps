/** Thousands of random steps straight on the rules, with what must always hold after each one. */

import assert from "node:assert/strict";
import { test } from "node:test";

import fc from "fast-check";

import { happen } from "../src/deeds.ts";
import { Refused } from "../src/errors.ts";
import type { Call, Event } from "../src/forms.ts";
import type { Phone } from "../src/phone.ts";
import { later } from "../src/times.ts";
import { Store } from "../src/store.ts";
import { SMALL } from "./app.ts";

const contact_id = fc.constantFrom("con_1", "con_2", "con_3");
const chat = fc.constantFrom("chat_1", "chat_2", "chat_3", "chat_4");
const message_id = fc.nat({ max: 15 }).map((one) => `msg_${String(one)}`);
const call_id = fc.nat({ max: 8 }).map((one) => `call_${String(one)}`);
const kind = fc.constantFrom("voice" as const, "video" as const);
const seconds = fc.constantFrom(1, 29, 30, 31, 3600);

/** One step: real seconds that pass, or something done. */
type Step = { wait: number } | { do: (phone: Phone) => unknown };

const steps: fc.Arbitrary<Step>[] = [
  seconds.map((wait) => ({ wait })),
  seconds.map((one) => ({
    do: (phone) => {
      phone.forward(later(phone.state.now, one));
    },
  })),
  fc.record({ contact_id, kind }).map((one) => ({
    do: (phone) => happen(phone, { is: "ring", with: one }),
  })),
  fc
    .record({ is: fc.constantFrom("cancel", "answer", "decline", "hang_up"), contact_id })
    .map(({ is, contact_id: id }) => ({
      do: (phone) => happen(phone, { is, with: { contact_id: id } }),
    })),
  fc
    .record({ is: fc.constantFrom("delivered", "read"), contact_id, message_id })
    .map(({ is, ...one }) => ({ do: (phone) => happen(phone, { is, with: one }) })),
  fc.record({ contact_id, chat }).map((one) => ({
    do: (phone) => phone.arrive(one.contact_id, "x", one.chat),
  })),
  fc.record({ chat, answers_id: message_id }).map(({ chat: id, answers_id }) => ({
    do: (phone) => phone.send(id, { text: "y", answers_id }),
  })),
  chat.map((id) => ({ do: (phone) => phone.send(id, { text: "z" }) })),
  chat.map((id) => ({ do: (phone) => phone.readChat(id) })),
  message_id.map((id) => ({ do: (phone) => phone.delete(id) })),
  fc.record({ contact_id, kind }).map((one) => ({
    do: (phone) => phone.start(one.contact_id, one.kind),
  })),
  call_id.map((id) => ({ do: (phone) => phone.pickUp(id) })),
  call_id.map((id) => ({ do: (phone) => phone.turnDown(id) })),
  call_id.map((id) => ({ do: (phone) => phone.end(id) })),
];

function holds(phone: Phone): void {
  const { calls } = phone.state;
  assert.ok(calls.filter((one) => one.state !== "ended").length <= 1);
  for (const one of calls) {
    assert.equal(one.state === "ended", one.ending !== null);
    assert.equal(one.seconds !== null, one.state === "ended" && one.answered_at !== null);
  }
  for (const { id, unread } of phone.chats()) {
    const { messages } = phone.messages(id);
    assert.equal(unread, messages.filter((one) => one.unread).length);
  }
  for (const { id } of phone.state.messages) {
    for (const { delivered_at, read_at } of phone.message(id).people) {
      assert.ok(read_at === null || (delivered_at !== null && delivered_at <= read_at));
    }
  }
}

/** Plays the steps on a new store, checks each, and gives all that came of it. */
function play(all: Step[]): string {
  let clock = 0;
  const store = new Store(":memory:", SMALL, () => clock);
  const events: Event[] = [];
  store.listeners.push({ changed: (more) => events.push(...more), reset: () => undefined });
  const ended = new Map<string, string>();
  for (const step of all) {
    if ("wait" in step) {
      clock += step.wait * 1000;
      store.settle();
    } else {
      store.settle();
      const before = JSON.stringify(store.read((phone) => phone.state));
      try {
        store.write(step.do);
      } catch (error) {
        assert.ok(error instanceof Refused, String(error));
        assert.equal(JSON.stringify(store.read((phone) => phone.state)), before);
      }
    }
    store.read(holds);
    for (const call of store.read((phone): Call[] => phone.state.calls)) {
      if (call.state === "ended") {
        assert.equal(ended.get(call.id) ?? JSON.stringify(call), JSON.stringify(call));
        ended.set(call.id, JSON.stringify(call));
      }
    }
  }
  assert.deepEqual(
    events.map((one) => one.position),
    events.map((_, index) => index + 1),
  );
  assert.deepEqual(
    store.after(0),
    events.map((one) => JSON.stringify(one)),
  );
  const result = JSON.stringify([store.changes(), events]);
  store.close();
  return result;
}

test("random steps break no rule, and the same steps give the same data", () => {
  const some = fc.array(fc.oneof(...steps), { minLength: 20, maxLength: 60 });
  fc.assert(
    fc.property(some, (all) => {
      assert.equal(play(all), play(all));
    }),
    { numRuns: 200 },
  );
});
