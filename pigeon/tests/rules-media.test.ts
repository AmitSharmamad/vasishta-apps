/** Rules 42 to 46, and the contact's end on the controls port. */

import assert from "node:assert/strict";
import { after, before, beforeEach, test } from "node:test";

import type { Call } from "../src/forms.ts";
import { App, good, NOW, type Said, type Socket } from "./app.ts";
import { count, denied, done, events, position, take, turnedAway } from "./wire.ts";

const app = new App();
let user: Socket;
let contact: Socket;
before(() => app.start());
beforeEach(async () => {
  await app.reset();
  user = (await app.live()).client;
  contact = (await app.contact("con_1")).client;
});
after(() => app.end());

const of = (client: Socket, type: string): Said[] =>
  client.heard.filter((one) => one.type === type);
const succeeds = (reply: Said): void => {
  assert.equal(reply.ok, true, JSON.stringify(reply));
};
/** Waits for the next message of this type that was not there before. */
async function until(client: Socket, type: string): Promise<Said> {
  for (;;) {
    const one = await client.next();
    if (one.type === type) {
      return one;
    }
  }
}

async function connected(): Promise<{ call_id: string }> {
  const { id } = done(await contact.ask("ring", { kind: "video" }));
  done(await user.ask("answer", { call_id: id }));
  return { call_id: id };
}

/** A connected call with both ends held, and its round. */
async function held(): Promise<{ call_id: string; round: number }> {
  const on = await connected();
  succeeds(await user.ask("take_media", on));
  succeeds(await contact.ask("take_media"));
  const { round } = await until(user, "media_ready");
  assert.equal((await until(contact, "media_ready"))["round"], round);
  return { ...on, round: Number(round) };
}

test("rule_42 only a connected call's sound and picture can be taken", async () => {
  denied(await user.ask("take_media", { call_id: "call_1" }), "not_found");
  denied(await contact.ask("take_media"), "no_such_call");
  const { id } = done(await contact.ask("ring", { kind: "voice" }));
  denied(await user.ask("take_media", { call_id: id }), "not_connected");
  denied(await contact.ask("take_media"), "no_such_call");
  await user.ask("answer", { call_id: id });
  const { call } = await user.ask("take_media", { call_id: id });
  assert.deepEqual(call, await app.seeCall(id));
  await user.ask("end", { call_id: id });
  denied(await user.ask("take_media", { call_id: id }), "not_connected");
  denied(await contact.ask("take_media"), "no_such_call");
});

test("rule_42 the wrong call is refused and leaves the holder's end alone", async () => {
  const first = await connected();
  await user.ask("end", first);
  const { call_id, round } = await held();
  denied(await user.ask("take_media", first), "not_connected");
  denied(await user.ask("take_media", { call_id: "call_9" }), "not_found");
  const { client: ben } = await app.contact("con_2");
  denied(await ben.ask("take_media"), "no_such_call");
  assert.equal(of(user, "media_ready").length, 1);
  succeeds(await user.ask("signal", { round, signal: {} }));
  assert.equal((await until(contact, "signal"))["call_id"], call_id);
});

test("rule_42 one client holds an end at a time, whoever picked up, until it leaves", async () => {
  const { call_id } = await held();
  const { client: second } = await app.live();
  const { client: other } = await app.contact("con_1");
  denied(await second.ask("take_media", { call_id }), "media_taken");
  denied(await other.ask("take_media"), "media_taken");
  user.close();
  await until(contact, "media_gone");
  succeeds(await second.ask("take_media", { call_id }));
  contact.socket.terminate();
  await until(second, "media_gone");
  succeeds(await other.ask("take_media"));
  assert.equal((await until(second, "media_ready"))["offer"], true);
  assert.equal((await app.seeCall(call_id)).state, "connected");
});

test("rule_42 of many clients that take an end at once, one gets it", async () => {
  const on = await connected();
  const clients = await Promise.all(count(10).map(async () => (await app.live()).client));
  const replies = await Promise.all(clients.map((one) => one.ask("take_media", on)));
  assert.equal(replies.filter((one) => one.ok).length, 1);
  for (const reply of replies.filter((one) => !one.ok)) {
    denied(reply, "media_taken");
  }
});

test("rule_42 a client that vanished counts only until it is dropped", async (t) => {
  const quick = new App();
  await quick.start({ pingMilliseconds: 200 });
  t.after(() => quick.end());
  const { client: gone } = await quick.live();
  const { client: next } = await quick.live();
  const { id } = await quick.ring();
  await gone.ask("answer", { call_id: id });
  succeeds(await gone.ask("take_media", { call_id: id }));
  gone.socket.pause();
  denied(await next.ask("take_media", { call_id: id }), "media_taken");
  await new Promise((ready) => setTimeout(ready, 600));
  succeeds(await next.ask("take_media", { call_id: id }));
});

test("rule_43 both are told when both ends are held, in either order", async () => {
  for (const contactFirst of [true, false]) {
    const on = await connected();
    const asks = [() => user.ask("take_media", on), () => contact.ask("take_media")];
    const [first, last] = contactFirst ? asks.toReversed() : asks;
    const before = of(user, "media_ready").length;
    succeeds((await first?.()) as Said);
    succeeds((await first?.()) as Said);
    assert.equal(of(user, "media_ready").length + of(contact, "media_ready").length, 2 * before);
    succeeds((await last?.()) as Said);
    const told = await Promise.all([until(user, "media_ready"), until(contact, "media_ready")]);
    const ready = { type: "media_ready", ...on, round: told[0]["round"] };
    assert.deepEqual(told, [
      { ...ready, offer: true },
      { ...ready, offer: false },
    ]);
    assert.ok(Number(ready.round) >= 1);
    await user.ask("end", on);
  }
});

test("rule_43 taking an end again starts a new round, and the old one is over", async () => {
  const { call_id, round } = await held();
  const rounds = [round];
  for (const again of [
    () => user.ask("take_media", { call_id }),
    () => contact.ask("take_media"),
  ]) {
    succeeds(await again());
    const told = await until(user, "media_ready");
    assert.equal((await until(contact, "media_ready"))["round"], told["round"]);
    for (const old of rounds) {
      denied(await user.ask("signal", { round: old, signal: {} }), "no_media");
      denied(await contact.ask("signal", { round: old, signal: {} }), "no_media");
    }
    rounds.push(Number(told["round"]));
    succeeds(await contact.ask("signal", { round: told["round"], signal: {} }));
  }
  assert.equal(new Set(rounds).size, 3);
  assert.equal(of(contact, "signal").length, 0);
});

test("rule_44 signals reach the other end exactly and in order, both ways", async () => {
  const { call_id, round } = await held();
  const signals = [
    {},
    { sdp: "v=0\r\n é 😀", list: [1, null, true, { a: [] }] },
    JSON.parse('{"__proto__": {"a": 1}, "type": "reset", "call_id": "x", "round": 9}') as object,
    { big: "x".repeat(60_000) },
    ...count(200).map((n) => ({ n })),
  ];
  for (const [from, to] of [
    [user, contact],
    [contact, user],
  ] as const) {
    const replies = await Promise.all(
      signals.map((signal) => from.ask("signal", { round, signal })),
    );
    for (const { type, id, ...rest } of replies) {
      assert.deepEqual([type, typeof id, rest], ["reply", "number", { ok: true }]);
    }
    for (const signal of signals) {
      const heard = await until(to, "signal");
      assert.equal(JSON.stringify(heard["signal"]), JSON.stringify(signal));
      assert.deepEqual([heard["call_id"], heard["round"]], [call_id, round]);
    }
    assert.equal(of(from, "signal").length, from === user ? 0 : signals.length);
  }
});

test("rule_44 a signal may be nested 99 levels deep, and a deeper one is refused", async () => {
  const { round } = await held();
  const send = (levels: number): Promise<Said> => {
    const deep = `{"a":${"[".repeat(levels - 1)}${"]".repeat(levels - 1)}}`;
    return user.sendRaw(`{"id":"deep","do":"signal","round":${String(round)},"signal":${deep}}`);
  };
  for (const levels of [100, 30_000]) {
    const reply = await send(levels);
    denied(reply, "malformed");
    assert.equal(reply.id, null);
    assert.ok(reply.error?.message.includes("100 levels"), reply.error?.message);
  }
  assert.deepEqual(await send(99), { type: "reply", id: "deep", ok: true });
  assert.equal((await until(contact, "signal")).type, "signal");
});

test("rule_44 a signal without an end, from another client or to nobody is no_media", async () => {
  const signal = { round: 1, signal: {} };
  denied(await user.ask("signal", signal), "no_media");
  denied(await contact.ask("signal", signal), "no_media");
  const on = await connected();
  denied(await user.ask("signal", signal), "no_media");
  succeeds(await user.ask("take_media", on));
  denied(await user.ask("signal", signal), "no_media");
  succeeds(await contact.ask("take_media"));
  const { round } = await until(user, "media_ready");
  const { client: second } = await app.live();
  const { client: other } = await app.contact("con_1");
  const { client: ben } = await app.contact("con_2");
  for (const client of [second, other, ben]) {
    denied(await client.ask("signal", { round, signal: {} }), "no_media");
  }
  denied(await user.ask("signal", { round: Number(round) + 1, signal: {} }), "no_media");
  contact.close();
  await until(user, "media_gone");
  denied(await user.ask("signal", { round, signal: {} }), "no_media");
  succeeds(await other.ask("take_media"));
  denied(await user.ask("signal", { round, signal: {} }), "no_media");
});

test("rule_45 the one that stays keeps its end, and a new other end starts a new round", async () => {
  const { call_id, round } = await held();
  contact.close();
  assert.deepEqual(await until(user, "media_gone"), { type: "media_gone", call_id });
  contact = (await app.contact("con_1")).client;
  succeeds(await contact.ask("take_media"));
  const next = await until(user, "media_ready");
  assert.notEqual(next["round"], round);
  succeeds(await user.ask("signal", { round: next["round"], signal: { a: 1 } }));
  assert.deepEqual((await until(contact, "signal"))["signal"], { a: 1 });
});

test("rule_45 a client without an end that leaves is no media_gone", async () => {
  await held();
  const { client: second } = await app.live();
  const { client: other } = await app.contact("con_1");
  for (const one of [second, other]) {
    one.close();
    await one.whenClosed();
  }
  await app.arrive();
  await until(user, "message_arrived");
  succeeds(await contact.ask("take_media"));
  assert.deepEqual([of(user, "media_gone"), of(contact, "media_gone")], [[], []]);
});

test("rule_45 when the call ends both ends are free, and only call_ended says so", async () => {
  const { call_id, round } = await held();
  done(await contact.ask("hang_up"));
  await until(user, "call_ended");
  for (const client of [user, contact]) {
    denied(await client.ask("signal", { round, signal: {} }), "no_media");
    assert.deepEqual(of(client, "media_gone"), []);
  }
  denied(await user.ask("take_media", { call_id }), "not_connected");
  const { client: second } = await app.live();
  const on = await connected();
  succeeds(await contact.ask("take_media"));
  assert.equal(of(user, "media_ready").length, 1);
  succeeds(await second.ask("take_media", on));
  const ready = await until(second, "media_ready");
  assert.deepEqual([ready["call_id"], ready["offer"]], [on.call_id, true]);
  assert.equal(of(user, "media_ready").length, 1);
});

test("rule_40 and rule_45 a holder that takes nothing in is dropped, and the other is told", async () => {
  const { round } = await held();
  contact.socket.pause();
  const signal = { big: "x".repeat(60_000) };
  let refusal: Said | undefined;
  for (let each = 0; each < 400 && refusal === undefined; each += 1) {
    const reply = await user.ask("signal", { round, signal });
    refusal = reply.ok ? undefined : reply;
  }
  assert.ok(refusal, "the slow one was never dropped");
  denied(refusal, "no_media");
  await until(user, "media_gone");
});

test("rule_46 media messages have no position, are not saved and change nothing", async () => {
  const { round } = await held();
  await user.ask("signal", { round, signal: { a: 1 } });
  contact.close();
  await until(user, "media_gone");
  assert.deepEqual(
    (await events(app)).map((one) => one.type),
    ["call_ringing", "call_answered"],
  );
  assert.equal(await position(app), 2);
  for (const type of ["media_ready", "signal", "media_gone"]) {
    assert.ok([...of(user, type), ...of(contact, type)].every((one) => !("position" in one)));
  }
});

test("rule_46 after a restart a connected call's ends are free", async () => {
  const on = await connected();
  succeeds(await user.ask("take_media", on));
  await app.stop();
  await app.start();
  user = (await app.live()).client;
  contact = (await app.contact("con_1")).client;
  succeeds(await user.ask("take_media", on));
  succeeds(await contact.ask("take_media"));
  assert.equal((await until(contact, "media_ready"))["offer"], false);
});

test("contact's end: hello has only the open call with this contact", async () => {
  const { hello } = await app.contact("con_1");
  assert.deepEqual([hello.type, hello["now"], hello.call], ["hello", NOW, null]);
  assert.equal((hello["contact"] as { id: string }).id, "con_1");
  const { id } = await app.ring();
  assert.equal((await app.contact("con_1")).hello.call?.id, id);
  assert.equal((await app.contact("con_2")).hello.call, null);
  await user.ask("answer", { call_id: id });
  assert.equal((await app.contact("con_1")).hello.call?.state, "connected");
  await user.ask("end", { call_id: id });
  assert.equal((await app.contact("con_1")).hello.call, null);
});

test("contact's end: it hears only of calls with this contact, also busy ones", async () => {
  const { client: ben } = await app.contact("con_2");
  await app.send();
  await app.arrive();
  const { call_id } = await connected();
  const busy = done(await ben.ask("ring", { kind: "voice" }));
  assert.equal(busy.ending, "busy");
  await user.ask("end", { call_id });
  const told = await take(contact, 3);
  assert.deepEqual(
    told.map((one) => [one.type, one.call?.id]),
    [
      ["call_ringing", call_id],
      ["call_answered", call_id],
      ["call_ended", call_id],
    ],
  );
  const saved = (await events(app)).filter((one) => one.call?.id === call_id);
  assert.deepEqual(told, saved);
  assert.deepEqual(
    ben.heard.slice(1).map((one) => [one.type, one.call?.id]),
    [
      ["call_ended", busy.id],
      ["reply", busy.id],
    ],
  );
});

test("contact's end: what each side can do in each state of a call", async () => {
  const NAMES = ["cancel", "answer", "decline", "hang_up"] as const;
  const begin: Record<string, [() => Promise<Call>, readonly string[]]> = {
    "incoming, ringing": [
      async () => done(await contact.ask("ring", { kind: "voice" })),
      ["cancel"],
    ],
    "outgoing, ringing": [
      async () => done(await user.ask("call", { contact_id: "con_1", kind: "voice" })),
      ["answer", "decline"],
    ],
    "incoming, connected": [async () => app.seeCall((await connected()).call_id), ["hang_up"]],
    "outgoing, connected": [
      async () => {
        await user.ask("call", { contact_id: "con_1", kind: "voice" });
        return done(await contact.ask("answer"));
      },
      ["hang_up"],
    ],
  };
  for (const [name, [make, can]] of Object.entries(begin)) {
    for (const deed of NAMES) {
      await app.reset();
      user = (await app.live()).client;
      contact = (await app.contact("con_1")).client;
      const { client: ben } = await app.contact("con_2");
      denied(await contact.ask(deed), "no_such_call");
      const { id } = await make();
      denied(await ben.ask(deed), "no_such_call");
      const reply = await contact.ask(deed);
      if (can.includes(deed)) {
        assert.deepEqual(done(reply), await app.seeCall(id), `${name}: ${deed}`);
      } else {
        denied(reply, "no_such_call");
      }
    }
  }
});

test("contact's end: wrong fields, names and addresses are refused", async () => {
  for (const [name, fields] of [
    ["ring", {}],
    ["ring", { kind: "voice", ring_seconds: 0 }],
    ["ring", { kind: "voice", ring_seconds: 601 }],
    ["ring", { kind: "voice", contact_id: "con_1" }],
    ["answer", { call_id: "call_1" }],
    ["take_media", { call_id: "call_1" }],
    ["message", { text: "x" }],
    ["call", { contact_id: "con_1", kind: "voice" }],
    ["end", { call_id: "call_1" }],
    ["signal", { round: 1, signal: [] }],
  ] as const) {
    denied(await contact.ask(name, fields), "malformed");
  }
  await turnedAway(`${app.contactUrl("con_1")}?after=0`, 400, "malformed");
  await turnedAway(app.contactUrl("con_9"), 404, "not_found");
  await turnedAway(app.contactUrl("con_01"), 404, "not_found");
  await turnedAway(app.contactUrl("chat_1"), 404, "not_found");
  assert.equal(
    done(await contact.ask("ring", { kind: "voice", ring_seconds: 600 })).state,
    "ringing",
  );
  good(await app.happen("cancel", { contact_id: "con_1" }));
});

test("contact's end: hello shows the contact as RULES.md describes one", async () => {
  const { contacts } = good(await app.call("GET", "/contacts")) as { contacts: object[] };
  assert.deepEqual((await app.contact("con_1")).hello["contact"], contacts[0]);
});
