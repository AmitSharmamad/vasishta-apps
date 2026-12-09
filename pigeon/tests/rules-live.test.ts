/** Rules 32 to 41: tickets, positions, hello, events, requests and replies on the WebSocket. */

import assert from "node:assert/strict";
import { after, before, beforeEach, test } from "node:test";

import { WebSocket } from "ws";

import type { Call, Chat, Message } from "../src/forms.ts";
import { App, connect, good, NOW, open, refused, type Said, Socket } from "./app.ts";
import { count, denied, done, events, position, raw, see, take, turnedAway } from "./wire.ts";

const app = new App();
before(() => app.start());
beforeEach(() => app.reset());
after(() => app.end());

const positions = (all: Said[]): (number | undefined)[] => all.map((one) => one.position);
type Ticket = { ticket: string; url: string; expires_in: number };
/** A little under 20,000 bytes each time it is sent. */
const LONG = "😀".repeat(4000);

test("rule_32 a ticket opens one connection", async () => {
  const answer = await app.call("POST", "/live-ticket");
  assert.equal(answer.status, 201);
  const { ticket, url, expires_in } = good(answer) as Ticket;
  assert.equal(url, `${app.api.replace("http", "ws")}/live?ticket=${ticket}`);
  assert.equal(expires_in, 30);
  const first = open(await connect(url));
  await turnedAway(url, 401, "not_signed_in");
  first.close();
  await first.whenClosed();
  await turnedAway(url, 401, "not_signed_in");
});

test("rule_32 of many connections at once with one ticket, one is opened", async () => {
  const url = await app.liveUrl();
  const made = await Promise.all(count(15).map(() => connect(url)));
  assert.equal(made.filter((one) => one instanceof Socket).length, 1);
  for (const one of made) {
    if (!(one instanceof Socket)) {
      refused(one, 401, "not_signed_in");
    }
  }
});

test("rule_32 a ticket is good for less than 30 real seconds, whatever the app's time", async () => {
  const [last, late] = [await app.liveUrl(), await app.liveUrl()];
  await app.time("2028-03-22T08:00:00Z");
  app.clock += 29_999;
  open(await connect(last)).close();
  app.clock += 1;
  await turnedAway(late, 401, "not_signed_in");
});

test("rule_32 a wrong ticket is refused, and the token is no ticket", async () => {
  const live = `${app.api.replace("http", "ws")}/live`;
  for (const query of ["?ticket=", "?ticket=x", "?ticket=test-token"]) {
    await turnedAway(`${live}${query}`, 401, "not_signed_in");
  }
  await turnedAway((await app.liveUrl()).toUpperCase().replace("WS://", "ws://"), 404, "not_found");
  await turnedAway((await app.liveUrl()).replace("/live", "/live/"), 404, "not_found");
});

test("rule_32 a ticket outlives a reset but not a restart", async () => {
  const [one, two] = [await app.liveUrl(), await app.liveUrl()];
  await app.reset();
  open(await connect(one)).close();
  const { port } = new URL(two.replace("ws:", "http:"));
  await app.stop();
  await app.start();
  await turnedAway(two.replace(port, new URL(app.api).port), 401, "not_signed_in");
});

test("rule_31 a connection's sign-in comes before the form of its address", async () => {
  const live = `${app.api.replace("http", "ws")}/live`;
  for (const query of ["", "?after=0", "?ticket=x&after=x", "?ticket=x&strange=1"]) {
    await turnedAway(`${live}${query}`, 401, "not_signed_in");
  }
});

test("rule_28 and rule_32 a connection refused for its form or origin leaves the ticket good", async () => {
  const url = await app.liveUrl();
  await turnedAway(`${url}&after=x`, 400, "malformed");
  await turnedAway(url, 403, "wrong_origin", "http://evil.example");
  open(await connect(url)).close();
});

test("rule_28 and rule_32 a connection refused as bad_position leaves the ticket good", async () => {
  const url = await app.liveUrl();
  await turnedAway(`${url}&after=5`, 422, "bad_position");
  open(await connect(url)).close();
});

test("rule_33 positions count from 1 after a reset, and a restart goes on", async () => {
  assert.equal(await position(app), 0);
  await app.send();
  await app.arrive();
  await app.stop();
  await app.start();
  await app.arrive();
  assert.deepEqual(positions(await events(app)), [1, 2, 3]);
  await app.reset();
  assert.equal(await position(app), 0);
  await app.send();
  assert.deepEqual(positions(await events(app)), [1]);
});

test("rule_34 hello says the position, the time, the user and the call", async () => {
  const user = { name: "Kim Lund", phone: "+49 171 0000001", time_zone: "Europe/Berlin" };
  const { hello } = await app.live();
  const { reset_id, ...others } = hello;
  assert.equal(typeof reset_id, "string");
  assert.deepEqual(others, { type: "hello", position: 0, now: NOW, user, call: null });
  await app.time("2027-03-22T08:30:00Z");
  const ringing = await app.ring("con_1", { ring_seconds: 100 });
  const left = async (): Promise<unknown> => {
    const call = (await app.live()).hello.call as Call & { seconds_left?: number };
    const { seconds_left, ...rest } = call;
    assert.deepEqual(rest, ringing);
    return seconds_left;
  };
  assert.equal(await left(), 100);
  app.wait(0.001);
  assert.equal(await left(), 100);
  await app.time("2027-03-22T08:31:00Z");
  app.wait(0.999);
  assert.equal(await left(), 99);
  app.wait(98.999);
  assert.equal(await left(), 1);
  const { client, hello: last } = await app.live();
  assert.deepEqual([last.position, last["now"]], [1, "2027-03-22T08:31:00Z"]);
  const connected = done(await client.ask("answer", { call_id: ringing.id }));
  assert.deepEqual((await app.live()).hello.call, connected);
  await client.ask("end", { call_id: ringing.id });
  assert.equal((await app.live()).hello.call, null);
});

test("rule_35 after gives what was missed, then what is new; without it only what is new", async () => {
  for (const one of count(5)) {
    await app.arrive(String(one));
  }
  for (const [given, first] of [
    [0, 1],
    [1, 2],
    [4, 5],
    [5, 6],
    [undefined, 6],
  ] as const) {
    await app.reset();
    await Promise.all(count(5).map((one) => app.arrive(String(one))));
    const { client, hello } = await app.live(given);
    assert.equal(hello.position, 5);
    await app.arrive("6");
    assert.deepEqual(positions(await take(client, 7 - first)), count(7 - first, first));
  }
});

test("rule_35 and rule_41 an after beyond the last position or in a wrong form is refused", async () => {
  await app.arrive();
  await turnedAway(`${await app.liveUrl()}&after=2`, 422, "bad_position");
  open(await connect(`${await app.liveUrl()}&after=1`)).close();
  for (const more of [
    "after=-1",
    "after=1.0",
    "after=",
    "after=x",
    "after=01",
    "x=1",
    "after=0&after=0",
  ]) {
    await turnedAway(`${await app.liveUrl()}&${more}`, 400, "malformed");
  }
});

test("rule_35 clients that come at any moment while events happen get each once and in order", async () => {
  const total = 600;
  const writing = Promise.all(
    count(6).map(async (one) => {
      for (const each of count(total / 6)) {
        await (each % 2 ? app.arrive(LONG, `con_${String(1 + (one % 3))}`) : app.send("x"));
      }
    }),
  );
  const reading = count(25).map(async (one) => {
    await new Promise((ready) => setTimeout(ready, one * 8));
    const last = (await app.live()).hello.position ?? 0;
    const from = Math.floor((last * (one % 5)) / 4);
    const { client, hello } = await app.live(from);
    assert.ok((hello.position ?? 0) >= last);
    const all = await take(client, total - from);
    assert.deepEqual(positions(all), count(total - from, from + 1));
    return all.map((event) => JSON.stringify(event));
  });
  const heard = await Promise.all(reading);
  await writing;
  const saved = (await events(app)).map((one) => JSON.stringify(one));
  for (const all of heard) {
    assert.deepEqual(all, saved.slice(-all.length));
  }
});

test("rule_36 each event tells what REST shows at that moment", async () => {
  const { client } = await app.live();
  const { people: nobody, ...arrived } = await app.arrive("Hi", "con_2", { chat_id: "chat_4" });
  assert.deepEqual(nobody, []);
  assert.deepEqual(arrived, {
    id: "msg_1",
    chat_id: "chat_4",
    chat_name: "Club",
    from_user: false,
    from_id: "con_2",
    from_name: "Ben Krüger",
    text: "Hi",
    answers: null,
    sent_at: NOW,
    deleted_at: null,
    tick: null,
    delivered_at: null,
    read_at: null,
    unread: true,
  });
  const sent = await app.send("Hello", "chat_4", { request_id: "r" });
  assert.deepEqual([sent.from_user, sent.from_id, sent.from_name], [true, null, "Kim Lund"]);
  assert.equal(sent.unread, false);
  await app.send("Hello", "chat_4", { request_id: "r" });
  const deleted = good(await app.call("DELETE", `/messages/${sent.id}`)) as Message;
  good(await app.call("POST", "/chats/chat_4/read"));
  const ringing = await app.ring("con_3", { kind: "video" });
  const answered = done(await client.ask("answer", { call_id: ringing.id }));
  const ended = good(await app.happen("hang_up", { contact_id: "con_3" }));
  const told = [
    { type: "message_arrived", message: arrived },
    { type: "message_sent", message: sent },
    { type: "message_deleted", message: deleted },
    { type: "chat_read", chat_id: "chat_4", chat_name: "Club", message_ids: ["msg_1"] },
    { type: "call_ringing", call: ringing },
    { type: "call_answered", call: answered },
    { type: "call_ended", call: ended },
  ].map((one, index) => ({ ...one, position: index + 1, at: NOW }));
  assert.deepEqual(await take(client, 7), told);
  assert.deepEqual(await events(app), told);
});

test("rule_36 a person in a group who changes no tick makes no event", async () => {
  const { id } = await app.send("x", "chat_4");
  good(await app.happen("read", { contact_id: "con_1", message_id: id }));
  assert.equal(await position(app), 1);
  assert.equal((await see(app, id)).people[0]?.read_at, NOW);
});

test("rule_37 an id is a whole number from 0 or a text of 1 to 100 characters", async () => {
  const { client } = await app.live();
  const send = (id: unknown): Promise<Said> =>
    client.sendRaw(JSON.stringify({ id, do: "end", call_id: "call_1" }));
  for (const id of [0, 1, 4_000_000_000, "a", " ", "😀".repeat(100), "0"]) {
    const reply = await send(id);
    denied(reply, "not_found");
    assert.equal(reply.id, id);
  }
  for (const id of [-1, 1.5, "", "a".repeat(101), "😀".repeat(101), null, true, [1], {}]) {
    const reply = await send(id);
    denied(reply, "malformed");
    assert.equal(reply.id, null);
  }
});

test("rule_37 each request needs its own fields and takes no others", async () => {
  const { client } = await app.live();
  const wrong: [string, object][] = [
    ["answer", {}],
    ["decline", { call_id: 1 }],
    ["end", { call_id: "call_1", contact_id: "con_1" }],
    ["call", { contact_id: "con_1" }],
    ["call", { kind: "voice" }],
    ["call", { contact_id: "con_1", kind: "Voice" }],
    ["call", { contact_id: "con_1", kind: "voice", ring_seconds: 5 }],
    ["take_media", {}],
    ["signal", { round: 1 }],
    ["signal", { signal: {} }],
    ["signal", { round: "1", signal: {} }],
    ["signal", { round: 1, signal: [] }],
    ["signal", { round: 1, signal: "x" }],
    ["signal", { round: 1, signal: null }],
    ["ring", { kind: "voice" }],
    ["hang_up", {}],
    ["Answer", { call_id: "call_1" }],
    ["", {}],
    ["__proto__", {}],
  ];
  for (const [name, fields] of wrong) {
    const reply = await client.ask(name, fields);
    denied(reply, "malformed");
  }
  assert.equal(await position(app), 0);
});

test("rule_38 replies come in the order asked, one for each", async () => {
  const { client } = await app.live();
  for (const id of count(300)) {
    const asks = [
      { do: "call", contact_id: "con_1", kind: "voice" },
      { do: "end", call_id: `call_${String(Math.ceil(id / 4))}` },
      { do: "unknown" },
      { do: "end" },
    ];
    client.socket.send(JSON.stringify({ id: `n${String(id)}`, ...asks[(id - 1) % 4] }));
  }
  denied(await client.ask("end", { call_id: "call_999" }), "not_found");
  const replies = client.heard.filter((one) => one.type === "reply");
  assert.deepEqual(
    replies.map((one) => one.id),
    [...count(300).map((id) => `n${String(id)}`), 1],
  );
  assert.equal(replies.filter((one) => one.ok).length, 150);
});

test("rule_38 the events of an action come before its reply, and others hear them too", async () => {
  const { client } = await app.live();
  const { client: other } = await app.live();
  const call = done(await client.ask("call", { contact_id: "con_1", kind: "video" }));
  await client.ask("end", { call_id: call.id });
  const told = ["hello", "call_ringing", "reply", "call_ended", "reply"];
  assert.deepEqual(
    client.heard.map((one) => one.type),
    told,
  );
  assert.deepEqual(client.heard[1]?.call, call);
  await take(other, 2);
  assert.deepEqual(
    other.heard.map((one) => one.type),
    ["hello", "call_ringing", "call_ended"],
  );
});

test("rule_38 what is no JSON text gets malformed with id null, and the connection stays open", async () => {
  const { client } = await app.live();
  const { client: contact } = await app.contact("con_1");
  const request = '{"id":7,"do":"end","call_id":"call_1"}';
  const deep = `{"id":7,"do":"signal","round":1,"signal":${"[".repeat(30_000)}`;
  for (const socket of [client, contact]) {
    for (const text of ["", "x", "{", `${request}${request}`, "null", "7", '"x"', "[1]", deep]) {
      const reply = await socket.sendRaw(text);
      denied(reply, "malformed");
      assert.equal(reply.id, null);
    }
    for (const bytes of [Buffer.from(request), Buffer.from([0, 255]), Buffer.alloc(0)]) {
      const reply = await socket.sendRaw(bytes);
      denied(reply, "malformed");
      assert.equal(reply.id, null);
    }
    assert.equal(socket.closed, null);
  }
});

test("rule_38 a text that is no UTF-8 closes only that connection, with 1007", async () => {
  const { client: calm } = await app.live();
  const bytes = Buffer.from([...Buffer.from('{"id":"'), 0xff, ...Buffer.from('","do":"end"}')]);
  for (const make of [() => app.live(), () => app.contact("con_1")]) {
    const { client } = await make();
    client.socket.send(bytes, { binary: false });
    assert.equal(await client.whenClosed(), 1007);
  }
  denied(await calm.ask("end", { call_id: "call_1" }), "not_found");
});

test("rule_38 a text of 64,000 bytes is taken, and a longer one closes only that connection", async () => {
  const request = '{"id":7,"do":"end","call_id":"call_1"}';
  const { client: calm } = await app.live();
  for (const make of [() => app.live(), () => app.contact("con_1")]) {
    const { client } = await make();
    const reply = await client.sendRaw(request.padEnd(64_000));
    assert.equal(reply.id, 7);
    client.socket.send(request.padEnd(64_001));
    await client.whenClosed();
  }
  const { client } = await app.live();
  client.socket.send(`{"id":"${"😀".repeat(16_000)}"}`);
  await client.whenClosed();
  denied(await calm.ask("end", { call_id: "call_1" }), "not_found");
});

test("rule_39 a reset tells every client on both ports and closes with 4001", async () => {
  const clients = [
    (await app.live()).client,
    (await app.live(0)).client,
    (await app.contact("con_1")).client,
    (await app.contact("con_3")).client,
  ];
  await app.ring();
  const resetting = app.reset();
  for (const client of clients) {
    assert.equal(await client.whenClosed(), 4001);
    assert.deepEqual(client.heard.at(-1), { type: "reset" });
  }
  await resetting;
  const { hello } = await app.live();
  assert.deepEqual([hello.position, hello.call], [0, null]);
});

test("rule_39 a reset that is refused tells nobody", async () => {
  const { client } = await app.live();
  refused(await app.control("POST", "/reset", {}), 400, "malformed");
  await app.arrive();
  assert.equal((await client.next()).type, "message_arrived");
  assert.equal(client.closed, null);
});

test("rule_39 what a client asks before it has seen the reset does not touch the new data", async () => {
  for (const make of [() => app.live(), () => app.contact("con_1")]) {
    const { client } = await make();
    client.socket.pause();
    await app.reset();
    const about = { contact_id: "con_1", kind: "voice" };
    client.socket.send(JSON.stringify({ id: 1, do: "call", ...about }));
    client.socket.send(JSON.stringify({ id: 2, do: "ring", kind: "voice" }));
    await new Promise((ready) => setTimeout(ready, 100));
    assert.deepEqual(await app.changes(), []);
    client.socket.resume();
    assert.equal(await client.whenClosed(), 4001);
  }
});

test("rule_39 resets while clients connect, write and act leave one clean state", async () => {
  const writers = count(4).map(async (one) => {
    for (const each of count(40)) {
      await app.arrive(`${String(one)} ${String(each)}`);
    }
  });
  const readers = count(20).map(async () => {
    const { client, hello } = await app.live(0);
    await new Promise((ready) => setTimeout(ready, 5));
    client.close();
    await client.whenClosed();
    const heard = client.heard.filter((one) => one.position !== undefined).slice(1);
    assert.deepEqual(positions(heard), count(heard.length));
    assert.equal(hello.type, "hello");
  });
  for (const each of count(5)) {
    await new Promise((ready) => setTimeout(ready, each));
    await app.reset();
  }
  await Promise.all([...writers, ...readers]);
  const all = await events(app);
  assert.deepEqual(positions(all), count(all.length));
  assert.deepEqual(
    all.map((one) => one.message?.id),
    count(all.length).map((one) => `msg_${String(one)}`),
  );
});

test("rule_39 a client that was away during a reset: position above, at and below the new one", async () => {
  for (const each of count(5)) {
    await app.arrive(`old ${String(each)}`);
  }
  await app.reset();
  await turnedAway(`${await app.liveUrl()}&after=5`, 422, "bad_position");
  for (const each of count(7)) {
    await app.arrive(`new ${String(each)}`);
  }
  const { client, hello } = await app.live(5);
  assert.equal(hello.position, 7);
  const texts = (await take(client, 2)).map((one) => one.message?.text);
  assert.deepEqual(texts, ["new 6", "new 7"]);
  const { client: same } = await app.live(7);
  await app.arrive("new 8");
  assert.equal((await same.next()).message?.text, "new 8");
});

test("rule_39 reset_id changes with each reset and with nothing else", async () => {
  const id = async (): Promise<unknown> => (await app.live()).hello["reset_id"];
  const first = await id();
  await app.arrive();
  refused(await app.control("POST", "/reset", {}), 400, "malformed");
  await app.stop();
  await app.start();
  assert.equal(await id(), first);
  await app.reset();
  const second = await id();
  await app.reset();
  assert.equal(new Set([first, second, await id()]).size, 3);
});

test("rule_39 with reset_id a client that was away always notices a reset", async () => {
  const back = async (after: number, id: unknown): Promise<string> =>
    `${await app.liveUrl()}&after=${String(after)}&reset_id=${String(id)}`;
  await app.arrive("old");
  const { reset_id: old } = (await app.live()).hello;
  await app.arrive("missed");
  const client = open(await connect(await back(1, old)));
  const [hello, missed] = await take(client, 2);
  assert.deepEqual([hello?.["reset_id"], missed?.message?.text], [old, "missed"]);
  await app.reset();
  await app.arrive("new 1");
  await app.arrive("new 2");
  for (const after of [0, 1, 2]) {
    await turnedAway(await back(after, old), 422, "bad_position");
  }
  const { reset_id: now } = (await app.live()).hello;
  await turnedAway(await back(3, now), 422, "bad_position");
  open(await connect(await back(1, now))).close();
});

test("rule_40 a dead client is dropped after the second ping, on both ports, and others stay", async (t) => {
  const quick = new App();
  await quick.start({ pingMilliseconds: 150 });
  t.after(() => quick.end());
  const { client: alive } = await quick.live();
  const { client: contact } = await quick.contact("con_1");
  for (const url of [await quick.liveUrl(), quick.contactUrl("con_1")]) {
    const dead = new Socket(new WebSocket(url, { autoPong: false }));
    let pings = 0;
    dead.socket.on("ping", () => {
      pings += 1;
    });
    assert.equal(await dead.whenClosed(), 1006);
    assert.equal(pings, 1);
  }
  await quick.arrive();
  assert.equal((await alive.next()).type, "message_arrived");
  assert.equal(contact.closed, null);
});

test("rule_40 a client with less than 1,000,000 bytes waiting is kept and gets all", async () => {
  const { client } = await app.live();
  client.socket.pause();
  for (const each of count(55)) {
    await app.arrive(LONG, each % 2 ? "con_1" : "con_2");
  }
  client.socket.resume();
  assert.deepEqual(positions(await take(client, 55)), count(55));
});

test("rule_40 what waits is counted in bytes, also for letters of three bytes", async () => {
  const { client } = await app.live();
  client.socket.pause();
  // Over 2,700,000 bytes, but fewer than 1,000,000 characters.
  for (const each of count(220)) {
    await app.arrive("語".repeat(4000), each % 2 ? "con_1" : "con_2");
  }
  client.socket.resume();
  assert.equal(await client.whenClosed(), 1006);
});

test("rule_40 what was asked for with after does not count, and new events follow it", async () => {
  for (const each of count(260)) {
    await app.arrive(LONG, each % 2 ? "con_1" : "con_2");
  }
  const { client } = await app.live(0);
  client.socket.pause();
  for (const each of count(40)) {
    await app.arrive(LONG, each % 2 ? "con_1" : "con_2");
  }
  client.socket.resume();
  assert.deepEqual(positions(await take(client, 300)), count(300));
});

test("rule_40 once it has what it asked for, a client that came with after is dropped like any other", async () => {
  for (const each of count(300)) {
    await app.arrive(LONG, each % 2 ? "con_1" : "con_2");
  }
  const { client: plain } = await app.live();
  const { client: back } = await app.live(0);
  await take(back, 300);
  plain.socket.pause();
  back.socket.pause();
  for (const each of count(800)) {
    await app.arrive(LONG, each % 2 ? "con_1" : "con_2");
  }
  plain.socket.resume();
  back.socket.resume();
  assert.equal(await plain.whenClosed(), 1006);
  await new Promise((ready) => setTimeout(ready, 1000));
  assert.equal(back.closed, 1006, "it was kept with millions of bytes waiting");
});

test("rule_40 a slow client is dropped, and a quick one never waits for it", async () => {
  const { client: slow } = await app.live();
  const { client: quick } = await app.live();
  slow.socket.pause();
  for (const each of count(400)) {
    const began = performance.now();
    await app.arrive(LONG);
    assert.equal((await quick.next()).position, each);
    assert.ok(performance.now() - began < 1000);
  }
  slow.socket.resume();
  assert.equal(await slow.whenClosed(), 1006);
  const seen = slow.heard.at(-1)?.position ?? 0;
  assert.ok(seen < 400);
  const { client: back } = await app.live(seen);
  assert.deepEqual(positions(await take(back, 400 - seen)), count(400 - seen, seen + 1));
});

test("rule_41 a plain request to the WebSocket's path is answered and breaks nothing", async () => {
  for (const [base, path] of [
    [app.api, "/live"],
    [app.second, "/as/con_1"],
  ] as const) {
    const { status, text } = await raw(base, "GET", path);
    assert.ok(status >= 400 && status < 500, text);
    assert.ok("error" in (JSON.parse(text) as object));
  }
  await turnedAway(`${app.api.replace("http", "ws")}/nowhere`, 404, "not_found");
  const chat = good(await app.call("POST", "/chats/chat_1/read")) as Chat;
  assert.equal(chat.unread, 0);
});
