/** Rules 17 to 27: calls, from both ends. */

import assert from "node:assert/strict";
import { after, before, beforeEach, test } from "node:test";

import type { Call } from "../src/forms.ts";
import { App, good, NOW, refused, type Socket } from "./app.ts";
import { calls, count, denied, done, events, position, take, whole } from "./wire.ts";

const app = new App();
let user: Socket;
before(() => app.start());
beforeEach(async () => {
  await app.reset();
  user = (await app.live()).client;
});
after(() => app.end());

const start = async (contact_id = "con_1", kind = "voice"): Promise<Call> =>
  done(await user.ask("call", { contact_id, kind }));
const act = async (name: string, call_id: string): Promise<Call> =>
  done(await user.ask(name, { call_id }));
const other = async (name: string, contact_id = "con_1"): Promise<Call> =>
  good(await app.happen(name, { contact_id })) as Call;
const REAL = 30_000;

/** Every way to end a call, with what is true of it then. */
const ENDINGS: [string, () => Promise<{ id: string }>, boolean, number | null][] = [
  [
    "ended_by_user",
    async () => act("end", (await act("answer", (await app.ring()).id)).id),
    false,
    0,
  ],
  ["ended_by_user", async () => act("end", (await start(), await other("answer")).id), false, 0],
  [
    "ended_by_contact",
    async () => (await act("answer", (await app.ring()).id), other("hang_up")),
    false,
    0,
  ],
  [
    "ended_by_contact",
    async () => (await start(), await other("answer"), other("hang_up")),
    false,
    0,
  ],
  ["declined_by_user", async () => act("decline", (await app.ring()).id), false, null],
  ["declined_by_contact", async () => (await start(), other("decline")), false, null],
  ["missed", async () => rungOut(await app.ring()), true, null],
  ["not_answered", async () => rungOut(await start()), false, null],
  ["cancelled", async () => (await app.ring(), other("cancel")), true, null],
  ["cancelled", async () => act("end", (await start()).id), false, null],
];

function rungOut(call: Call): Call {
  app.wait(30);
  return call;
}

test("rule_17 and rule_25 each ending has its name, and an ended call never changes", async () => {
  for (const [ending, end, missed, seconds] of ENDINGS) {
    const { id } = await end();
    const call = await app.seeCall(id);
    assert.deepEqual(
      [call.state, call.ending, call.missed, call.seconds, call.ended_at],
      ["ended", ending, missed, seconds, NOW],
    );
    const was = await whole(app);
    for (const name of ["answer", "decline"]) {
      const wrong = call.direction === "outgoing" ? "wrong_side" : "not_ringing";
      denied(await user.ask(name, { call_id: id }), wrong);
    }
    denied(await user.ask("end", { call_id: id }), "not_connected");
    for (const name of ["cancel", "answer", "decline", "hang_up"]) {
      refused(await app.happen(name, { contact_id: "con_1" }), 409, "no_such_call");
    }
    app.wait(600);
    assert.equal(await whole(app), was);
  }
});

test("rule_18 a call rings for 30 real seconds, and at exactly that moment it is over", async () => {
  const { id, rings_until } = await app.ring();
  assert.equal(rings_until, "2027-03-22T08:00:30Z");
  app.clock += REAL - 1;
  assert.equal((await app.seeCall(id)).state, "ringing");
  app.clock += 1;
  assert.deepEqual(denied(await user.ask("answer", { call_id: id }), "not_ringing"), {
    state: "ended",
    ending: "missed",
  });
  const out = await start();
  app.clock += REAL - 1;
  assert.equal((await app.seeCall(out.id)).state, "ringing");
  app.clock += 1;
  refused(await app.happen("answer", { contact_id: "con_1" }), 409, "no_such_call");
  assert.equal((await app.seeCall(out.id)).ending, "not_answered");
});

test("rule_18 a call is picked up in the last moment of its ringing", async () => {
  const { id } = await app.ring();
  app.clock += REAL - 1;
  assert.equal((await act("answer", id)).state, "connected");
  app.wait(1000);
  await app.time("2027-03-22T10:00:00Z");
  assert.equal((await app.seeCall(id)).state, "connected");
});

test("rule_18 whatever is asked first after the ringing ran out finds it ended", async () => {
  const asks: [string, () => Promise<unknown>][] = [
    ["GET /calls/{id}", () => app.seeCall("call_1")],
    [
      "GET /calls",
      async () => {
        assert.equal((await calls(app)).calls[0]?.ending, "missed");
      },
    ],
    [
      "hello",
      async () => {
        assert.equal((await app.live()).hello.call, null);
      },
    ],
    [
      "hello of the contact",
      async () => {
        assert.equal((await app.contact("con_1")).hello.call, null);
      },
    ],
    [
      "GET /changes",
      async () => {
        const [change] = await app.changes();
        assert.equal((change?.after as Call).ending, "missed");
      },
    ],
    [
      "ring",
      async () => {
        assert.equal((await app.ring()).state, "ringing");
        await other("cancel");
      },
    ],
    ["call", async () => act("end", (await start()).id)],
    ["PUT /time", async () => app.time("2027-03-22T08:00:00Z")],
    ["decline", async () => user.ask("decline", { call_id: "call_1" })],
  ];
  for (const [name, ask] of asks) {
    await app.reset();
    user = (await app.live()).client;
    const { id } = await app.ring();
    app.clock += REAL;
    await ask();
    const { ending, ended_at } = await app.seeCall(id);
    assert.deepEqual([ending, ended_at], ["missed", NOW], name);
  }
});

test("rule_18 ring_seconds is 1 to 600", async () => {
  for (const [ring_seconds, until] of [
    [1, "2027-03-22T08:00:01Z"],
    [600, "2027-03-22T08:10:00Z"],
  ] as const) {
    const { id, rings_until } = await app.ring("con_1", { ring_seconds });
    assert.equal(rings_until, until);
    app.clock += ring_seconds * 1000 - 1;
    assert.equal((await app.seeCall(id)).state, "ringing");
    app.clock += 1;
    assert.equal((await app.seeCall(id)).ending, "missed");
  }
  const was = await whole(app);
  for (const ring_seconds of [0, 601, 1.5, "30", null, -1]) {
    const given = { contact_id: "con_1", kind: "voice", ring_seconds };
    refused(await app.happen("ring", given), 400, "malformed");
  }
  assert.equal(await whole(app), was);
});

test("rule_18 and rule_23 the app's time ends the ringing at rings_until", async () => {
  for (const [direction, ending] of [
    ["incoming", "missed"],
    ["outgoing", "not_answered"],
  ] as const) {
    for (const now of ["2027-03-22T08:00:30Z", "2027-03-25T08:00:00Z"]) {
      await app.reset();
      user = (await app.live()).client;
      const { id } = direction === "incoming" ? await app.ring() : await start();
      await app.time("2027-03-22T08:00:29Z");
      assert.equal((await app.seeCall(id)).state, "ringing");
      await app.time(now);
      const call = await app.seeCall(id);
      assert.deepEqual([call.ending, call.ended_at], [ending, "2027-03-22T08:00:30Z"]);
      const [, event] = await take(user, 2);
      assert.deepEqual(event, { type: "call_ended", position: 2, at: call.ended_at, call });
    }
  }
});

test("rule_18 the two clocks are not added up", async () => {
  const { id } = await app.ring();
  app.wait(20);
  await app.time("2027-03-22T08:00:20Z");
  assert.equal((await app.seeCall(id)).state, "ringing");
  app.wait(10);
  const { ending, ended_at } = await app.seeCall(id);
  assert.deepEqual([ending, ended_at], ["missed", "2027-03-22T08:00:20Z"]);
});

test("rule_18 ringing that ran out in real time ended before the app's time moved", async () => {
  const { id } = await app.ring();
  app.clock += REAL;
  await app.time("2027-03-22T09:00:00Z");
  assert.equal((await app.seeCall(id)).ended_at, NOW);
});

test("rule_19 only an incoming call that rings is picked up or declined by the user", async () => {
  const out = await start();
  for (const name of ["answer", "decline"]) {
    denied(await user.ask(name, { call_id: out.id }), "wrong_side");
  }
  await other("answer");
  for (const name of ["answer", "decline"]) {
    denied(await user.ask(name, { call_id: out.id }), "wrong_side");
  }
  await other("hang_up");
  const { id } = await app.ring();
  const call = await act("answer", id);
  assert.deepEqual([call.state, call.answered_at, call.ending], ["connected", NOW, null]);
  for (const name of ["answer", "decline"]) {
    const details = denied(await user.ask(name, { call_id: id }), "not_ringing");
    assert.deepEqual(details, { state: "connected", ending: null });
    denied(await user.ask(name, { call_id: "call_9" }), "not_found");
  }
  denied(await user.ask("end", { call_id: "call_9" }), "not_found");
});

test("rule_19 of many clients that act on a ringing call at once, one wins", async () => {
  const clients = await Promise.all(count(8).map(async () => (await app.live()).client));
  const contact = (await app.contact("con_1")).client;
  for (const round of count(15)) {
    const { id } = await app.ring();
    const from = (await position(app)) ?? 0;
    const replies = await Promise.all([
      ...clients.map((one, at) =>
        one.ask((at + round) % 2 ? "answer" : "decline", { call_id: id }),
      ),
      contact.ask("cancel"),
    ]);
    const won = replies.filter((one) => one.ok);
    assert.equal(won.length, 1);
    const call = won[0]?.call;
    for (const reply of replies.slice(0, 8).filter((one) => !one.ok)) {
      const details = denied(reply, "not_ringing");
      assert.deepEqual(details, { state: call?.state, ending: call?.ending });
    }
    assert.deepEqual(await app.seeCall(id), call);
    assert.equal(await position(app), from + 1);
    if (call?.state === "connected") {
      await act("end", id);
    }
  }
});

test("rule_19 of two ends that hang up at once, one wins", async () => {
  const contact = (await app.contact("con_1")).client;
  for (const round of count(20)) {
    const { id } = await app.ring();
    await act("answer", id);
    const asks = [() => user.ask("end", { call_id: id }), () => contact.ask("hang_up")];
    const order = round % 2 ? asks : asks.toReversed();
    const replies = await Promise.all(order.map((ask) => ask()));
    assert.deepEqual(replies.map((one) => one.ok).toSorted(), [false, true]);
    const loser = replies.find((one) => !one.ok);
    assert.ok(["not_connected", "no_such_call"].includes(loser?.error?.code ?? ""));
    assert.deepEqual(replies.find((one) => one.ok)?.call, await app.seeCall(id));
  }
});

test("rule_20 an incoming call that rings can't be ended, only declined", async () => {
  const { id } = await app.ring();
  denied(await user.ask("end", { call_id: id }), "not_connected");
  assert.equal((await app.seeCall(id)).state, "ringing");
});

test("rule_21 whoever rings while there is a call hears busy, and the call goes on", async () => {
  const contexts: [() => Promise<unknown>, string][] = [
    [() => app.ring(), "ringing"],
    [() => start(), "ringing"],
    [async () => act("answer", (await app.ring()).id), "connected"],
  ];
  for (const [begin, state] of contexts) {
    await app.reset();
    user = (await app.live()).client;
    await begin();
    const first = await app.seeCall("call_1");
    assert.equal(first.state, state);
    const from = (await position(app)) ?? 0;
    for (const [index, contact_id] of ["con_1", "con_2"].entries()) {
      const busy = await app.ring(contact_id, { kind: "video", ring_seconds: 5 });
      assert.deepEqual(busy, {
        id: `call_${String(index + 2)}`,
        contact_id,
        contact_name: contact_id === "con_1" ? "Anna Berg" : "Ben Krüger",
        chat_id: contact_id === "con_1" ? "chat_1" : "chat_2",
        kind: "video",
        direction: "incoming",
        state: "ended",
        started_at: NOW,
        rings_until: null,
        answered_at: null,
        ended_at: NOW,
        ending: "busy",
        missed: true,
        seconds: null,
      });
      assert.deepEqual((await events(app)).slice(from + index), [
        { type: "call_ended", position: from + index + 1, at: NOW, call: busy },
      ]);
    }
    const was = await whole(app);
    denied(await user.ask("call", { contact_id: "con_2", kind: "voice" }), "line_busy");
    denied(await user.ask("call", { contact_id: "con_1", kind: "voice" }), "line_busy");
    assert.equal(await whole(app), was);
    assert.deepEqual(await app.seeCall("call_1"), first);
  }
});

test("rule_21 of many calls begun at once, from both sides, one rings", async () => {
  const clients = await Promise.all(count(5).map(async () => (await app.live()).client));
  const ends = await Promise.all(
    ["con_1", "con_2", "con_3"].map(async (id) => (await app.contact(id)).client),
  );
  const [replies, rings] = await Promise.all([
    Promise.all(clients.map((one) => one.ask("call", { contact_id: "con_1", kind: "voice" }))),
    Promise.all(ends.map((one) => one.ask("ring", { kind: "voice" }))),
  ]);
  const all = (await calls(app)).calls;
  assert.equal(all.filter((one) => one.state === "ringing").length, 1);
  const started = replies.filter((one) => one.ok).length;
  assert.equal(all.length, started + 3);
  assert.equal(rings.filter((one) => one.call?.ending === "busy").length, 2 + started);
  for (const reply of replies.filter((one) => !one.ok)) {
    denied(reply, "line_busy");
  }
});

test("rule_22 a call is with a contact, never with a chat or a group", async () => {
  for (const contact_id of ["chat_4", "chat_1", "Club", "con_4", "", "con_01"]) {
    denied(await user.ask("call", { contact_id, kind: "voice" }), "not_found");
    refused(await app.happen("ring", { contact_id, kind: "voice" }), 404, "not_found");
  }
});

test("rule_23 a call's times and length are the app's", async () => {
  const { id } = await app.ring("con_2", { kind: "video" });
  await app.time("2027-03-22T08:00:07Z");
  app.wait(5);
  await act("answer", id);
  app.wait(5000);
  await app.time("2027-03-22T09:01:08Z");
  const connected = await app.seeCall(id);
  assert.deepEqual([connected.state, connected.seconds], ["connected", null]);
  assert.deepEqual(await act("end", id), {
    ...connected,
    state: "ended",
    ended_at: "2027-03-22T09:01:08Z",
    ending: "ended_by_user",
    seconds: 3661,
    answered_at: "2027-03-22T08:00:07Z",
    started_at: NOW,
  });
});

test("rule_24 a lost connection and a restart neither end nor answer a call", async () => {
  const { id } = await app.ring("con_1", { ring_seconds: 60 });
  user.socket.terminate();
  await app.stop();
  app.clock += 59_999;
  await app.start();
  const { hello, client } = await app.live();
  assert.deepEqual([hello.call?.state, hello.call?.["seconds_left" as keyof Call]], ["ringing", 1]);
  user = client;
  await act("answer", id);
  user.socket.terminate();
  await app.stop();
  app.clock += 600_000;
  await app.start();
  assert.equal((await app.seeCall(id)).state, "connected");
});

test("rule_24 ringing that ran out while the app was off ends when it is back, with its event", async () => {
  const { id } = await app.ring();
  await app.stop();
  app.clock += REAL;
  await app.start();
  const { hello } = await app.live();
  assert.deepEqual([hello.position, hello.call], [2, null]);
  const ended = (await events(app)).at(-1);
  assert.deepEqual(
    [ended?.type, ended?.at, ended?.call],
    ["call_ended", NOW, await app.seeCall(id)],
  );
});

test("rule_26 a call that rings or is connected is not missed", async () => {
  const { id, missed } = await app.ring();
  assert.equal(missed, false);
  assert.equal((await act("answer", id)).missed, false);
});

test("rule_27 the list has every call, newest first, narrowed by person and missed", async () => {
  for (const [, end] of ENDINGS) {
    await end();
  }
  await app.ring("con_2");
  await app.ring("con_3");
  const all = (await calls(app)).calls;
  assert.deepEqual(
    all.map((one) => one.id),
    count(12)
      .toReversed()
      .map((one) => `call_${String(one)}`),
  );
  for (const call of all) {
    assert.deepEqual(await app.seeCall(call.id), call);
  }
  for (const [query, keep] of [
    ["?missed=true", (one: Call) => one.missed],
    ["?missed=false", (one: Call) => !one.missed],
    ["?contact_id=con_1", (one: Call) => one.contact_id === "con_1"],
    ["?contact_id=con_1&missed=true", (one: Call) => one.missed && one.contact_id === "con_1"],
    ["?missed=true&before=call_9", (one: Call) => one.missed && Number(one.id.slice(5)) < 9],
  ] as const) {
    assert.deepEqual(await calls(app, query), { calls: all.filter(keep), next_before: null });
  }
  for (const query of ["?before=call_99", "?before=msg_1", "?contact_id=con_9"]) {
    refused(await app.call("GET", `/calls${query}`), 404, "not_found");
  }
  for (const missed of ["True", "1", "", "yes"]) {
    refused(await app.call("GET", `/calls?missed=${missed}`), 400, "malformed");
  }
});

test("rule_27 a page has 50 calls, and next_before only when there are more", async () => {
  await app.ring("con_1", { ring_seconds: 600 });
  for (const one of count(50)) {
    await app.ring(one % 2 ? "con_2" : "con_3");
  }
  const missed = await calls(app, "?missed=true");
  assert.deepEqual([missed.calls.length, missed.next_before], [50, null]);
  const first = await calls(app);
  assert.deepEqual([first.calls.length, first.next_before], [50, "call_2"]);
  const second = await calls(app, "?before=call_2");
  assert.deepEqual([second.calls.map((one) => one.state), second.next_before], [["ringing"], null]);
});
