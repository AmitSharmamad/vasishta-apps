/** Rules 1 to 16: chats, messages, search, deleting and ticks. */

import assert from "node:assert/strict";
import { after, before, beforeEach, test } from "node:test";

import type { Chat, Contact, Message } from "../src/forms.ts";
import { App, good, NOW, refused, SMALL } from "./app.ts";
import { allIds, chat, chats, count, events, page, position, see, take, whole } from "./wire.ts";

const app = new App();
before(() => app.start());
beforeEach(() => app.reset());
after(() => app.end());

const find = async (q: string, more = ""): Promise<string[]> =>
  allIds(app, `/messages?q=${encodeURIComponent(q)}${more}`);
const reach = async (name: "delivered" | "read", contact_id: string, message_id: string) =>
  good(await app.happen(name, { contact_id, message_id })) as Message;

test("rule_1 each contact has one chat alone with the user, and a group has two or more", async () => {
  const { contacts } = good(await app.call("GET", "/contacts")) as { contacts: Contact[] };
  assert.deepEqual(contacts[1], {
    id: "con_2",
    name: "Ben Krüger",
    phone: "+49 171 0000003",
    note: "",
    chat_id: "chat_2",
  });
  for (const { id, name, chat_id } of contacts) {
    const alone = { id: chat_id, kind: "direct", name, members: [{ id, name }] };
    assert.deepEqual(await chat(app, chat_id), { ...alone, unread: 0, last_message: null });
  }
  const { kind, name, members } = await chat(app, "chat_4");
  assert.deepEqual(
    [kind, name, members.map((one) => one.id)],
    ["group", "Club", ["con_1", "con_2"]],
  );
  assert.equal((await chats(app)).length, 4);
});

test("rule_1 a reset refuses a group with fewer than two contacts", async () => {
  await app.arrive();
  const was = await whole(app);
  for (const contact_ids of [[], ["con_1"], ["con_1", "con_1"], ["con_1", "con_9"]]) {
    const data = { ...SMALL, groups: [{ name: "Club", contact_ids }] };
    refused(await app.control("POST", "/reset", data), 422, "bad_data");
    assert.equal(await whole(app), was);
  }
});

test("rule_2 contacts and chats without messages go by the number in their id", async () => {
  const contacts = count(11).map((one) => ({ name: `P${String(one)}`, phone: "1", note: "" }));
  await app.reset({ contacts });
  const ids = count(11).map((one) => `con_${String(one)}`);
  const listed = good(await app.call("GET", "/contacts")) as { contacts: Contact[] };
  assert.deepEqual(
    listed.contacts.map((one) => one.id),
    ids,
  );
  await app.arrive("Hi", "con_10");
  const order = (await chats(app)).map((one) => one.id);
  const others = [1, 2, 3, 4, 5, 6, 7, 8, 9, 11, 12].map((one) => `chat_${String(one)}`);
  assert.deepEqual(order, ["chat_10", ...others]);
});

test("rule_2 the chat with the newest message comes first, also within one second", async () => {
  await app.send("a", "chat_3");
  await app.arrive("b", "con_1");
  const { id } = await app.send("c", "chat_4");
  const order = async (): Promise<string[]> => (await chats(app)).map((one) => one.id);
  assert.deepEqual(await order(), ["chat_4", "chat_1", "chat_3", "chat_2"]);
  good(await app.call("DELETE", `/messages/${id}`));
  assert.deepEqual(await order(), ["chat_4", "chat_1", "chat_3", "chat_2"]);
  await app.arrive("d", "con_3");
  assert.deepEqual(await order(), ["chat_3", "chat_4", "chat_1", "chat_2"]);
});

test("rule_3 unread counts only received messages that were not read", async () => {
  await app.arrive("1", "con_1", { chat_id: "chat_4" });
  await app.arrive("2", "con_2", { chat_id: "chat_4" });
  await app.send("3", "chat_4");
  await app.arrive("4", "con_1");
  assert.deepEqual(
    [(await chat(app, "chat_4")).unread, (await chat(app, "chat_1")).unread],
    [2, 1],
  );
});

test("rule_4 only reading the chat reads its messages, at the app's time and once", async () => {
  const { id } = await app.arrive("one");
  const { id: other } = await app.arrive("two", "con_2");
  await page(app, "/chats/chat_1/messages");
  await find("one");
  await see(app, id);
  await app.send("answer", "chat_1", { answers_id: id });
  assert.deepEqual([(await see(app, id)).unread, (await see(app, id)).read_at], [true, null]);
  await app.time("2027-03-22T08:10:00Z");
  const read = good(await app.call("POST", "/chats/chat_1/read")) as Chat;
  assert.deepEqual(read, await chat(app, "chat_1"));
  assert.equal(read.unread, 0);
  await app.time("2027-03-22T08:20:00Z");
  const was = await whole(app);
  good(await app.call("POST", "/chats/chat_1/read"));
  assert.equal(await whole(app), was);
  const { unread, read_at } = await see(app, id);
  assert.deepEqual([unread, read_at], [false, "2027-03-22T08:10:00Z"]);
  assert.equal((await see(app, other)).unread, true);
  assert.deepEqual((await events(app)).at(-1), {
    type: "chat_read",
    position: 4,
    at: "2027-03-22T08:10:00Z",
    chat_id: "chat_1",
    chat_name: "Anna Berg",
    message_ids: [id],
  });
});

test("rule_5 a text has 1 to 4,000 characters, counted as code points", async () => {
  for (const text of ["x", "😀".repeat(4000)]) {
    assert.equal((await app.send(text)).text, text);
    assert.equal((await app.arrive(text)).text, text);
  }
  const was = await whole(app);
  const wrong = ["", " ", "\n\t\r ", " 　", "x".repeat(4001), "😀".repeat(4001), 5, null];
  for (const text of wrong) {
    refused(await app.call("POST", "/chats/chat_1/messages", { text }), 400, "malformed");
    refused(await app.happen("message", { contact_id: "con_1", text }), 400, "malformed");
  }
  assert.equal(await whole(app), was);
});

test("rule_5 a text is kept exactly as given, also over a restart", async () => {
  const texts = ["  a \r\n\tb  ", "é é", "a\u0000b", "<b>&amp;</b> \\n \"'", "﻿x "];
  const sent: Message[] = [];
  for (const text of texts) {
    sent.push(await app.send(text));
  }
  await app.stop();
  await app.start();
  for (const [index, { id }] of sent.entries()) {
    assert.equal((await see(app, id)).text, texts[index]);
  }
});

test("rule_6 ids count up over all chats in the order of sending", async () => {
  const ids = [
    (await app.send("a", "chat_3")).id,
    (await app.arrive("b", "con_2")).id,
    (await app.arrive("c", "con_1", { chat_id: "chat_4" })).id,
    (await app.send("d", "chat_4")).id,
  ];
  assert.deepEqual(ids, ["msg_1", "msg_2", "msg_3", "msg_4"]);
  assert.deepEqual(await allIds(app, "/chats/chat_4/messages"), ["msg_4", "msg_3"]);
});

test("rule_6 messages sent at the same time each get their own id without a gap", async () => {
  const sent = await Promise.all([
    ...count(40).map((one) => app.send(String(one), `chat_${String(1 + (one % 4))}`)),
    ...count(40).map((one) => app.arrive(String(one), `con_${String(1 + (one % 3))}`)),
  ]);
  const numbers = sent.map((one) => Number(one.id.slice(4))).toSorted((a, b) => a - b);
  assert.deepEqual(numbers, count(80));
  assert.deepEqual(
    (await events(app)).map((one) => one.message?.id),
    count(80).map((one) => `msg_${String(one)}`),
  );
});

test("rule_7 a message answers an earlier one of its own chat, the user's or a received one", async () => {
  const got = await app.arrive("Question?", "con_1", { chat_id: "chat_4" });
  const own = await app.send("Mine", "chat_4", { answers_id: got.id });
  assert.deepEqual(own.answers, { id: got.id, from_name: "Anna Berg", text: "Question?" });
  const back = await app.arrive("Yours", "con_2", { chat_id: "chat_4", answers_id: own.id });
  assert.deepEqual(back.answers, { id: own.id, from_name: "Kim Lund", text: "Mine" });
  good(await app.call("DELETE", `/messages/${own.id}`));
  const gone = { id: own.id, from_name: "Kim Lund", text: "" };
  assert.deepEqual((await see(app, back.id)).answers, gone);
  assert.deepEqual((await chat(app, "chat_4")).last_message?.answers, gone);
  assert.deepEqual((await find("mine")).length, 0);
});

test("rule_7 an answer to another chat's, a deleted or an unknown message is refused", async () => {
  const { id: other } = await app.send("there", "chat_4");
  const { id: gone } = await app.send("gone");
  good(await app.call("DELETE", `/messages/${gone}`));
  const was = await whole(app);
  for (const [answers_id, status, code] of [
    [other, 422, "wrong_chat"],
    [gone, 409, "already_deleted"],
    ["msg_99", 404, "not_found"],
    ["msg_3", 404, "not_found"],
  ] as const) {
    const given = { text: "x", answers_id };
    refused(await app.call("POST", "/chats/chat_1/messages", given), status, code);
    refused(await app.happen("message", { contact_id: "con_1", ...given }), status, code);
  }
  assert.equal(await whole(app), was);
});

test("rule_8 the same request_id gives the first message back as it is now", async () => {
  const { id: asked } = await app.send("asked");
  const more = { request_id: "r", answers_id: asked };
  const { id } = await app.send("once", "chat_1", more);
  await reach("read", "con_1", id);
  good(await app.call("DELETE", `/messages/${asked}`));
  const was = await whole(app);
  const again = await app.call("POST", "/chats/chat_1/messages", { text: "once", ...more });
  assert.equal(again.status, 201);
  const { people, ...now } = await see(app, id);
  assert.equal(people.length, 1);
  assert.deepEqual(good(again), now);
  assert.deepEqual([now.tick, now.answers?.text], ["read", ""]);
  good(await app.call("DELETE", `/messages/${id}`));
  const last = await app.send("once", "chat_1", more);
  assert.deepEqual([last.id, last.text, last.deleted_at], [id, "", NOW]);
  assert.notEqual(await whole(app), was);
  assert.equal((await allIds(app, "/chats/chat_1/messages")).length, 2);
});

test("rule_8 a request_id with another chat, text or answer is request_id_used", async () => {
  const { id } = await app.send("first");
  const { id: second } = await app.send("second", "chat_1", { request_id: "r", answers_id: id });
  const was = await whole(app);
  for (const [to, body] of [
    ["chat_2", { text: "second", answers_id: id }],
    ["chat_1", { text: "Second", answers_id: id }],
    ["chat_1", { text: "second ", answers_id: id }],
    ["chat_1", { text: "second" }],
    ["chat_1", { text: "second", answers_id: second }],
    ["chat_1", { text: "second", answers_id: "msg_99" }],
  ] as const) {
    const answer = await app.call("POST", `/chats/${to}/messages`, { ...body, request_id: "r" });
    refused(answer, 409, "request_id_used");
  }
  assert.equal(await whole(app), was);
});

test("rule_8 a request_id has 1 to 100 characters, any of them", async () => {
  const ids = ["a", "😀".repeat(100), "__proto__", "constructor", " ", "A", "a\u0000"];
  const sent: string[] = [];
  for (const request_id of ids) {
    sent.push((await app.send("x", "chat_1", { request_id })).id);
  }
  assert.equal(new Set(sent).size, ids.length);
  for (const request_id of ["", "a".repeat(101), "😀".repeat(101), 5, null]) {
    const body = { text: "x", request_id };
    refused(await app.call("POST", "/chats/chat_1/messages", body), 400, "malformed");
  }
});

test("rule_8 the same request_id many times at once sends once", async () => {
  const same = await Promise.all(count(30).map(() => app.send("x", "chat_1", { request_id: "r" })));
  assert.deepEqual([...new Set(same.map((one) => one.id))], ["msg_1"]);
  const mixed = await Promise.all(
    count(30).map((one) =>
      app.call("POST", "/chats/chat_1/messages", { text: String(one % 3), request_id: "s" }),
    ),
  );
  const [first] = mixed.filter((one) => one.status === 201);
  assert.ok(first);
  assert.equal(mixed.filter((one) => one.status === 201).length, 10);
  for (const answer of mixed.filter((one) => one.status !== 201)) {
    refused(answer, 409, "request_id_used");
  }
  assert.equal(await position(app), 2);
});

test("rule_8 a refused message does not use its request_id, a restart keeps it and a reset forgets it", async () => {
  const request_id = "r";
  const refusal = { text: "x", request_id, answers_id: "msg_9" };
  refused(await app.call("POST", "/chats/chat_1/messages", refusal), 404, "not_found");
  const { id } = await app.send("y", "chat_2", { request_id });
  await app.stop();
  await app.start();
  assert.equal((await app.send("y", "chat_2", { request_id })).id, id);
  await app.reset();
  assert.equal((await app.send("z", "chat_3", { request_id })).text, "z");
});

test("rule_9 a page has 50 messages, and next_before only when there are more", async () => {
  for (const one of count(50)) {
    await app.send(`n ${String(one)}`);
  }
  const path = "/chats/chat_1/messages";
  for (const list of [path, "/messages?q=n"]) {
    const { messages, next_before } = await page(app, list);
    assert.deepEqual([messages.length, next_before], [50, null]);
  }
  await app.send("n 51");
  const { messages, next_before } = await page(app, path);
  assert.deepEqual([messages.length, messages[0]?.id, next_before], [50, "msg_51", "msg_2"]);
  const last = await page(app, `${path}?before=msg_2`);
  assert.deepEqual([last.messages.map((one) => one.id), last.next_before], [["msg_1"], null]);
  assert.deepEqual(await page(app, `${path}?before=msg_1`), { messages: [], next_before: null });
  assert.equal((await find("n")).length, 51);
});

test("rule_9 before takes any message's id and refuses an unknown one", async () => {
  await app.send("one");
  const { id: other } = await app.send("two", "chat_2");
  await app.send("three");
  good(await app.call("DELETE", `/messages/${other}`));
  for (const path of [
    "/chats/chat_1/messages?",
    "/messages?q=e&",
    "/messages?q=e&chat_id=chat_1&",
  ]) {
    const { messages } = await page(app, `${path}before=${other}`);
    assert.deepEqual(
      messages.map((one) => one.id),
      ["msg_1"],
    );
    for (const id of ["msg_4", "msg_0", "msg_01", "msg_1.0", "MSG_1", "call_1", "msg_-1", "1"]) {
      refused(await app.call("GET", `${path}before=${id}`), 404, "not_found");
    }
  }
});

test("rule_9 paging gives each older message once while new ones arrive", async () => {
  for (const one of count(220)) {
    await app.arrive(`n ${String(one)}`, "con_1");
  }
  const state = { writing: true };
  const writer = (async () => {
    while (state.writing) {
      await app.arrive("n new");
      await app.arrive("n other", "con_2");
    }
  })();
  for (const path of ["/chats/chat_1/messages", "/messages?q=n&chat_id=chat_1"]) {
    const ids = (await allIds(app, path)).map((id) => Number(id.slice(4)));
    assert.deepEqual(
      ids.filter((one) => one <= 220),
      count(220).toReversed(),
    );
    assert.deepEqual(
      ids,
      ids.toSorted((a, b) => b - a),
    );
  }
  state.writing = false;
  await writer;
});

test("rule_10 a search needs every word, in any place and order", async () => {
  const { id: first } = await app.send("We go hiking in Slovenia");
  const { id: second } = await app.arrive("Hiking boots?", "con_2");
  assert.deepEqual(await find("hik"), [second, first]);
  assert.deepEqual(await find("slov iking"), [first]);
  assert.deepEqual(await find(" we\n\tHIKING hiking "), [first]);
  assert.deepEqual(await find("hiking lisbon"), []);
  assert.deepEqual(await find("hikingin"), []);
  assert.deepEqual(await find("hiking", "&chat_id=chat_2"), [second]);
  refused(await app.call("GET", "/messages?q=x&chat_id=chat_9"), 404, "not_found");
});

test("rule_10 capitals and accents make no difference, on either side", async () => {
  const { id } = await app.send("Ein CAFÉ in Zürich, jalapeño, İzmir");
  for (const q of ["café", "cafe", "CAFÉ", "zurich", "ZÜRICH", "jalapeño", "JALAPENO", "izmir"]) {
    assert.deepEqual(await find(q), [id], q);
  }
});

test("rule_10 letters such as ß and ø are found as people write them without", async () => {
  const { id } = await app.send("Hauptstraße, søster, Łódź, cœur, Æble");
  for (const q of ["strasse", "STRASSE", "straße", "soster", "SØSTER", "lodz", "coeur", "aeble"]) {
    assert.deepEqual(await find(q), [id], q);
  }
});

test("rule_10 a capital Σ is the same as both small ones", async () => {
  const { id } = await app.send("κόσμος");
  for (const q of ["ΚΟΣ", "κοσ", "ΚΟΣΜΟΣ", "μοσ", "κοσμος"]) {
    assert.deepEqual(await find(q), [id], q);
  }
});

test("rule_8 a request_id in the history of a reset still counts after it", async () => {
  const entry = { at: "2027-03-21T10:00:00Z", name: "send", chat_id: "chat_1", text: "x" };
  await app.reset({ history: [{ ...entry, request_id: "r" }] });
  assert.equal((await app.send("x", "chat_1", { request_id: "r" })).id, "msg_1");
  const body = { text: "y", request_id: "r" };
  refused(await app.call("POST", "/chats/chat_1/messages", body), 409, "request_id_used");
});

test("rule_13 and rule_16 reading a deleted message counts only for the earlier ones", async () => {
  const { id: first } = await app.send("one");
  const { id: gone } = await app.send("two");
  good(await app.call("DELETE", `/messages/${gone}`));
  good(await app.happen("read", { contact_id: "con_1", message_id: gone }));
  assert.deepEqual([(await see(app, first)).tick, (await see(app, gone)).tick], ["read", "sent"]);
});

test("rule_10 signs in a search stand for themselves", async () => {
  const { id } = await app.send(`100% sure_thing "quoted" it's a*b (c) \\d [x] -no OR`);
  await app.send("plain words");
  for (const q of ["%", "_", '"', "'", "*", "(c)", "\\d", "[x]", "-no", "OR", '"quoted"']) {
    const found = await find(q);
    assert.deepEqual(found, q === "OR" ? ["msg_2", id] : [id], q);
  }
  assert.deepEqual(await find(".*"), []);
});

test("rule_10 names, quoted answers and deleted messages are not searched", async () => {
  const { id } = await app.arrive("tram");
  const { id: answer } = await app.send("ok", "chat_1", { answers_id: id });
  assert.deepEqual([await find("anna"), await find("kim"), await find("club")], [[], [], []]);
  assert.deepEqual(await find("tram"), [id]);
  good(await app.call("DELETE", `/messages/${answer}`));
  assert.deepEqual(await find("ok"), []);
});

test("rule_10 q has 1 to 200 characters and a word", async () => {
  const { id } = await app.send("😀".repeat(200));
  assert.deepEqual(await find("😀".repeat(200)), [id]);
  for (const q of ["", " ", "\n\t", "😀".repeat(201), "a".repeat(201)]) {
    refused(await app.call("GET", `/messages?q=${encodeURIComponent(q)}`), 400, "malformed");
  }
  refused(await app.call("GET", "/messages"), 400, "malformed");
});

test("rule_11 a message can be deleted until 60 minutes after, the last second included", async () => {
  const { id } = await app.send("one");
  const { id: late } = await app.send("two");
  const { client } = await app.live();
  await app.time("2027-03-22T09:00:00Z");
  const gone = good(await app.call("DELETE", `/messages/${id}`)) as Message;
  assert.deepEqual([gone.text, gone.deleted_at], ["", "2027-03-22T09:00:00Z"]);
  assert.deepEqual(await client.next(), {
    type: "message_deleted",
    position: 3,
    at: "2027-03-22T09:00:00Z",
    message: gone,
  });
  await app.time("2027-03-22T09:00:01Z");
  refused(await app.call("DELETE", `/messages/${late}`), 409, "too_late");
  assert.equal((await see(app, late)).text, "two");
});

test("rule_12 the errors of deleting win in their order", async () => {
  const { id: theirs } = await app.arrive();
  const { id: own } = await app.send();
  good(await app.call("DELETE", `/messages/${own}`));
  refused(await app.call("DELETE", `/messages/${theirs}`), 403, "not_yours");
  await app.time("2027-03-23T08:00:00Z");
  refused(await app.call("DELETE", "/messages/msg_9"), 404, "not_found");
  refused(await app.call("DELETE", `/messages/${theirs}`), 403, "not_yours");
  refused(await app.call("DELETE", `/messages/${own}`), 409, "already_deleted");
});

test("rule_12 deleting the same message many times at once works once", async () => {
  const { id } = await app.send();
  const answers = await Promise.all(count(20).map(() => app.call("DELETE", `/messages/${id}`)));
  assert.equal(answers.filter((one) => one.status === 200).length, 1);
  for (const answer of answers.filter((one) => one.status !== 200)) {
    refused(answer, 409, "already_deleted");
  }
  assert.equal(await position(app), 2);
});

test("rule_13 a deleted message keeps its place, and its ticks no longer change", async () => {
  const { id: before_it } = await app.send("before");
  const { id } = await app.send("gone");
  await reach("delivered", "con_1", id);
  const gone = good(await app.call("DELETE", `/messages/${id}`)) as Message;
  assert.equal(gone.tick, "delivered");
  assert.deepEqual((await chat(app, "chat_1")).last_message, gone);
  const was = await see(app, id);
  const { id: later } = await app.send("later");
  await reach("read", "con_1", later);
  assert.deepEqual(await see(app, id), was);
  assert.equal((await see(app, before_it)).tick, "read");
  assert.deepEqual(await allIds(app, "/chats/chat_1/messages"), [later, id, before_it]);
  const told = (await events(app)).at(-1) as { messages?: { id: string }[] };
  assert.deepEqual(
    told.messages?.map((one) => one.id),
    [before_it, later],
  );
});

test("rule_14 a tick goes forward once, with its times, and never back", async () => {
  const { id, tick, delivered_at, read_at } = await app.send();
  assert.deepEqual([tick, delivered_at, read_at], ["sent", null, null]);
  await app.time("2027-03-22T08:01:00Z");
  await reach("delivered", "con_1", id);
  await app.time("2027-03-22T08:02:00Z");
  await reach("delivered", "con_1", id);
  assert.equal((await see(app, id)).delivered_at, "2027-03-22T08:01:00Z");
  const read = await reach("read", "con_1", id);
  assert.deepEqual(read, await see(app, id));
  await app.time("2027-03-22T08:03:00Z");
  const was = await whole(app);
  await reach("read", "con_1", id);
  await reach("delivered", "con_1", id);
  assert.equal(await whole(app), was);
  assert.deepEqual(
    [read.tick, read.delivered_at, read.read_at],
    ["read", "2027-03-22T08:01:00Z", "2027-03-22T08:02:00Z"],
  );
});

test("rule_15 in a group a tick counts when all others have it, at the last one's time", async () => {
  const { id } = await app.send("all", "chat_4");
  const { client } = await app.live();
  await app.time("2027-03-22T08:01:00Z");
  await reach("read", "con_2", id);
  const first = await see(app, id);
  assert.deepEqual([first.tick, first.delivered_at, first.read_at], ["sent", null, null]);
  assert.deepEqual(first.people, [
    { id: "con_1", name: "Anna Berg", delivered_at: null, read_at: null },
    {
      id: "con_2",
      name: "Ben Krüger",
      delivered_at: "2027-03-22T08:01:00Z",
      read_at: "2027-03-22T08:01:00Z",
    },
  ]);
  await app.time("2027-03-22T08:02:00Z");
  await reach("delivered", "con_1", id);
  await app.time("2027-03-22T08:03:00Z");
  await reach("read", "con_1", id);
  const told = await take(client, 2);
  const at = ["2027-03-22T08:02:00Z", "2027-03-22T08:03:00Z"];
  const chat_name = { chat_id: "chat_4", chat_name: "Club" };
  assert.deepEqual(told, [
    {
      type: "ticks_changed",
      position: 2,
      at: at[0],
      ...chat_name,
      messages: [{ id, tick: "delivered", delivered_at: at[0], read_at: null }],
    },
    {
      type: "ticks_changed",
      position: 3,
      at: at[1],
      ...chat_name,
      messages: [{ id, tick: "read", delivered_at: at[0], read_at: at[1] }],
    },
  ]);
});

test("rule_16 a tick holds for all earlier messages of that chat and no later or other one", async () => {
  const one = await app.send("1", "chat_4");
  const other = await app.send("x", "chat_1");
  const two = await app.send("2", "chat_4");
  const three = await app.send("3", "chat_4");
  await reach("read", "con_1", one.id);
  await reach("delivered", "con_1", two.id);
  await reach("delivered", "con_2", one.id);
  const from = (await position(app)) ?? 0;
  await app.time("2027-03-22T08:05:00Z");
  await reach("read", "con_2", two.id);
  const ticks = await Promise.all([one, two, three, other].map(({ id }) => see(app, id)));
  assert.deepEqual(
    ticks.map((on) => on.tick),
    ["read", "delivered", "sent", "sent"],
  );
  const late = "2027-03-22T08:05:00Z";
  assert.deepEqual([ticks[0]?.delivered_at, ticks[0]?.read_at], [NOW, late]);
  const { client } = await app.live(from);
  assert.deepEqual((await client.next())["messages"], [
    { id: one.id, tick: "read", delivered_at: NOW, read_at: late },
    { id: two.id, tick: "delivered", delivered_at: late, read_at: null },
  ]);
});
