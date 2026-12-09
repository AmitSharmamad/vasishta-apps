/** Rules 28 to 31, the sign-in, origins and the form of errors, on both ports. */

import assert from "node:assert/strict";
import { after, before, beforeEach, test } from "node:test";

import { App, connect, good, open, refused, type Reply, TOKEN } from "./app.ts";
import { count, denied, events, page, raw, type Sent, turnedAway, whole } from "./wire.ts";

const ORIGIN = "http://127.0.0.1:8080";
const app = new App();
before(() => app.start({ origins: [ORIGIN, "https://ok.example"] }));
beforeEach(() => app.reset());
after(() => app.end());

const headers = { Authorization: `Bearer ${TOKEN}` };
const ask = (method: string, path: string, sent: Sent = {}): Promise<Reply> =>
  raw(app.api, method, path, { headers, ...sent });

/** Each operation with ids that exist once there is a message, a deletable one and a call. */
const OPERATIONS: [string, string][] = [
  ["GET", "/contacts"],
  ["GET", "/chats"],
  ["GET", "/chats/chat_1/messages"],
  ["POST", "/chats/chat_1/messages"],
  ["POST", "/chats/chat_1/read"],
  ["GET", "/messages?q=x"],
  ["GET", "/messages/msg_1"],
  ["DELETE", "/messages/msg_1"],
  ["GET", "/calls"],
  ["GET", "/calls/call_1"],
  ["POST", "/live-ticket"],
];
const SEND = "/chats/chat_1/messages";

async function fill(): Promise<string> {
  await app.send();
  await app.arrive();
  await app.ring();
  return whole(app);
}

test("rule_28 a request that is refused, for any reason, changes nothing", async () => {
  const was = await fill();
  const { client } = await app.live();
  const { client: contact } = await app.contact("con_2");
  refused(await app.call("POST", SEND, { text: "x", answers_id: "msg_9" }), 404, "not_found");
  refused(await app.call("POST", "/chats/chat_9/read"), 404, "not_found");
  refused(await app.call("DELETE", "/messages/msg_2"), 403, "not_yours");
  refused(await app.control("PUT", "/time", { now: "2027-03-22T07:59:59Z" }), 422, "bad_time");
  refused(await app.control("POST", "/reset", { now: "x" }), 400, "malformed");
  refused(await app.happen("hang_up", { contact_id: "con_1" }), 409, "no_such_call");
  denied(await client.ask("call", { contact_id: "con_1", kind: "voice" }), "line_busy");
  denied(await contact.ask("answer"), "no_such_call");
  assert.equal(await whole(app), was);
});

test("rule_29 an unknown field in the address is refused by every operation", async () => {
  const was = await fill();
  for (const [method, path] of OPERATIONS) {
    const mark = path.includes("?") ? "&" : "?";
    const sent = path === SEND && method === "POST" ? { body: '{"text":"x"}' } : {};
    for (const more of ["limit=5", "Q=x", "toString=1", "token=x"]) {
      refused(await ask(method, `${path}${mark}${more}`, sent), 400, "malformed");
    }
  }
  assert.equal(await whole(app), was);
});

test("rule_29 a field given twice in the address is refused, also with the same value", async () => {
  await fill();
  for (const path of [
    "/messages?q=x&q=x",
    "/messages?q=x&q=y",
    "/messages?q=x&chat_id=chat_1&chat_id=chat_1",
    "/messages?q=x&%71=x",
    "/calls?missed=true&missed=true",
    "/calls?before=call_1&before=call_1",
    "/chats/chat_1/messages?before=msg_1&before=msg_1",
  ]) {
    refused(await ask("GET", path), 400, "malformed");
  }
});

test("rule_29 a GET or DELETE takes no body at all", async () => {
  const was = await fill();
  for (const [method, path] of OPERATIONS.filter(([one]) => one !== "POST")) {
    for (const body of ["{}", "null", "x"]) {
      refused(await ask(method, path, { body }), 400, "malformed");
    }
  }
  assert.equal(await whole(app), was);
});

test("rule_29 a POST without fields takes no body or an empty object", async () => {
  for (const path of ["/chats/chat_1/read", "/live-ticket"]) {
    for (const sent of [{}, { body: "{}" }, { body: " {\n} " }]) {
      good(await ask("POST", path, sent));
    }
    for (const body of ['{"a":1}', "[]", '""', "0", "x", "{"]) {
      refused(await ask("POST", path, { body }), 400, "malformed");
    }
  }
});

test("rule_29 a POST without fields refuses null as its body", async () => {
  refused(await ask("POST", "/chats/chat_1/read", { body: "null" }), 400, "malformed");
  refused(await ask("POST", "/live-ticket", { body: "null" }), 400, "malformed");
});

test("rule_29 a body that is no JSON object with the known fields is refused", async () => {
  const was = await fill();
  for (const body of [
    "",
    "x",
    "[]",
    "null",
    "{}",
    '{"text":"x"',
    '{"text":"x"}}',
    "{'text':'x'}",
    '{"text":"x","chat_id":"chat_1"}',
    '{"text":"x","__proto__":{}}',
    '{"text":["x"]}',
    '{"text":"x","answers_id":null}',
    '{"text":"x","answers_id":1}',
    "[".repeat(400_000),
    "[".repeat(400_000) + "]".repeat(400_000),
    `{"text":${"[".repeat(400_000)}${"]".repeat(400_000)}}`,
  ]) {
    refused(await ask("POST", SEND, { body }), 400, "malformed");
  }
  refused(await ask("POST", SEND), 400, "malformed");
  assert.equal(await whole(app), was);
});

test("rule_29 a body has 1,000,000 bytes at most, on both ports", async () => {
  const body = '{"text":"x"}';
  const time = '{"now":"2027-03-22T08:00:00Z"}';
  good(await ask("POST", SEND, { body: body.padEnd(1_000_000) }));
  good(await raw(app.second, "PUT", "/time", { body: time.padEnd(1_000_000) }));
  const was = await whole(app);
  refused(await ask("POST", SEND, { body: body.padEnd(1_000_001) }), 400, "malformed");
  refused(
    await raw(app.second, "PUT", "/time", { body: time.padEnd(1_000_001) }),
    400,
    "malformed",
  );
  assert.equal(await whole(app), was);
});

test("rule_29 a body that is no UTF-8 or has half a character is refused", async () => {
  const was = await whole(app);
  for (const body of [
    Buffer.from([...Buffer.from('{"text":"a'), 0xff, ...Buffer.from('"}')]),
    Buffer.from([...Buffer.from('{"text":"a'), 0xed, 0xa0, 0xbd, ...Buffer.from('"}')]),
    Buffer.from('{"text":"é"}', "latin1"),
    Buffer.from('{"text":"é"}', "utf16le"),
    '{"text":"\\ud83d"}',
    '{"text":"\\ude00\\ud83d"}',
    '{"text":"a","request_id":"\\ud83d"}',
    '{"text":"a","\\ud83d":1}',
  ]) {
    refused(await ask("POST", SEND, { body }), 400, "malformed");
  }
  const half = '{"name":"message","contact_id":"con_1","text":"\\ud83d"}';
  refused(await raw(app.second, "POST", "/happen", { body: half }), 400, "malformed");
  assert.equal(await whole(app), was);
  const paired = good(await ask("POST", SEND, { body: '{"text":"\\ud83d\\ude00"}' }));
  assert.equal((paired as { text: string }).text, "😀");
});

test("rule_29 an address with half a character or a broken escape is refused", async () => {
  for (const q of ["%ED%A0%BD", "%FF", "%C3", "%", "%4", "%zz"]) {
    refused(await ask("GET", `/messages?q=${q}`), 400, "malformed");
  }
  assert.deepEqual((await page(app, "/messages?q=%F0%9F%98%80")).messages, []);
});

test("rule_30 a path is compared as it was sent", async () => {
  await fill();
  for (const path of [
    "//chats",
    "/chats/",
    "/x/../chats",
    "/./chats",
    "/chats/.",
    "/Chats",
    "/%63hats",
    "/chats//messages",
    "/chats/chat_1/messages/",
    "/chats/chat%5F1/messages",
    "/messages/msg_1/",
    "/messages/msg%5F1",
    "/messages/",
    "/messages/%2e%2e",
    "/",
    "/live/",
    "/toString",
    "/health",
    "/changes",
  ]) {
    refused(await ask("GET", path), 404, "not_found");
  }
  for (const path of ["//health", "/health/", "/x/../health", "/as/con_1/", "/chats"]) {
    refused(await raw(app.second, "GET", path), 404, "not_found");
  }
});

test("rule_31 the first that applies wins", async () => {
  const body = "{";
  const origin = { Origin: "http://evil.example" };
  const steps: [string, string, Sent, number, string][] = [
    ["PATCH", "/nowhere?x=1", { headers: origin, body }, 403, "wrong_origin"],
    ["PATCH", "/nowhere?x=1", { headers: {}, body }, 404, "not_found"],
    ["PATCH", `${SEND}?x=1`, { headers: {}, body }, 405, "wrong_method"],
    ["POST", `${SEND}?x=1`, { headers: {}, body }, 401, "not_signed_in"],
    ["POST", "/chats/chat_9/messages", { body }, 400, "malformed"],
    ["POST", "/chats/chat_9/messages?x=1", { body: '{"text":"x"}' }, 400, "malformed"],
    ["POST", "/chats/chat_9/messages", { body: '{"text":"x"}' }, 404, "not_found"],
    ["GET", "/chats/chat_9/messages?x=1", {}, 400, "malformed"],
  ];
  for (const [method, path, sent, status, code] of steps) {
    refused(await ask(method, path, sent), status, code);
  }
  const [byAddress, byBody] = await Promise.all([
    ask("POST", `${SEND}?strange=1`, { body: '{"text":"x","odd":1}' }),
    ask("POST", SEND, { body: '{"text":"x","odd":1}' }),
  ]);
  assert.ok(byAddress.text.includes("strange") && !byAddress.text.includes("odd"), byAddress.text);
  assert.ok(byBody.text.includes("odd"), byBody.text);
});

test("rule_31 an unknown id in the path comes before one in the fields", async () => {
  await app.send("x", "chat_1", { request_id: "r" });
  const used = { text: "y", answers_id: "msg_8", request_id: "r" };
  for (const answer of [
    await app.call("POST", "/chats/chat_9/messages", used),
    await app.call("POST", "/chats/chat_9/messages", { text: "y", answers_id: "msg_8" }),
    await app.call("GET", "/chats/chat_9/messages?before=msg_8"),
  ]) {
    refused(answer, 404, "not_found");
    assert.ok(answer.text.includes("chat_9") && !answer.text.includes("msg_8"), answer.text);
  }
});

test("errors: a path with another method is wrong_method, on both ports", async () => {
  for (const [method, path] of [
    ["POST", "/contacts"],
    ["POST", "/chats"],
    ["DELETE", "/chats/chat_1/messages"],
    ["GET", "/chats/chat_1/read"],
    ["PATCH", "/messages/msg_1"],
    ["PUT", "/messages"],
    ["DELETE", "/calls/call_1"],
    ["POST", "/calls"],
    ["GET", "/live-ticket"],
    ["POST", "/openapi.json"],
    ["POST", "/asyncapi.json"],
  ] as const) {
    refused(await ask(method, path), 405, "wrong_method");
  }
  for (const [method, path] of [
    ["POST", "/health"],
    ["GET", "/reset"],
    ["POST", "/time"],
    ["DELETE", "/changes"],
    ["GET", "/happen"],
  ] as const) {
    refused(await raw(app.second, method, path), 405, "wrong_method");
  }
});

test("sign-in: a missing or wrong token is refused by every operation", async () => {
  const was = await fill();
  const wrong = [
    {},
    { Authorization: "" },
    { Authorization: "Bearer" },
    { Authorization: "Bearer " },
    { Authorization: TOKEN },
    { Authorization: `Basic ${TOKEN}` },
    { Authorization: `Bearer ${TOKEN}x` },
    { Authorization: `Bearer ${TOKEN.slice(1)}` },
    { Authorization: `Bearer ${TOKEN.toUpperCase()}` },
    { Cookie: `token=${TOKEN}` },
  ];
  for (const [method, path] of OPERATIONS) {
    for (const given of wrong) {
      refused(await ask(method, path, { headers: given }), 401, "not_signed_in");
    }
  }
  assert.equal(await whole(app), was);
});

test("sign-in: the token does not run out and outlives a reset and a restart", async () => {
  app.wait(10 * 365 * 86_400);
  await app.time("2037-03-22T08:00:00Z");
  good(await app.call("GET", "/chats"));
  await app.reset();
  good(await app.call("GET", "/chats"));
  await app.stop();
  await app.start({ origins: [ORIGIN, "https://ok.example"] });
  good(await app.call("GET", "/chats"));
});

test("sign-in: the API files need none, and name each other and every operation", async () => {
  const open_file = good(await app.call("GET", "/openapi.json", undefined, "")) as {
    openapi: string;
    info: { description: string };
    servers: { url: string }[];
    paths: Record<string, Record<string, { summary: string; description: string }>>;
  };
  assert.equal(open_file.openapi, "3.1.0");
  assert.deepEqual(open_file.servers, [{ url: app.api }]);
  assert.ok(open_file.info.description.includes("/asyncapi.json"));
  const named = Object.entries(open_file.paths).flatMap(([path, methods]) =>
    Object.entries(methods).map(([method, { summary, description }]) => {
      assert.ok(summary !== "" && description !== "", path);
      return `${method.toUpperCase()} ${path}`;
    }),
  );
  assert.deepEqual(named.toSorted(), [
    "DELETE /messages/{id}",
    "GET /calls",
    "GET /calls/{id}",
    "GET /chats",
    "GET /chats/{id}/messages",
    "GET /contacts",
    "GET /messages",
    "GET /messages/{id}",
    "POST /chats/{id}/messages",
    "POST /chats/{id}/read",
    "POST /live-ticket",
  ]);
  const live_file = good(await app.call("GET", "/asyncapi.json", undefined, "")) as {
    asyncapi: string;
    channels: { live: { messages: object } };
  };
  assert.equal(live_file.asyncapi, "3.0.0");
  const told = Object.keys(live_file.channels.live.messages);
  for (const name of [
    "hello",
    "reply",
    "reset",
    "message_arrived",
    "message_sent",
    "ticks_changed",
    "message_deleted",
    "chat_read",
    "call_ringing",
    "call_answered",
    "call_ended",
    "media_ready",
    "media_gone",
    "signal",
    "do_answer",
    "do_decline",
    "do_end",
    "do_call",
    "do_take_media",
    "do_signal",
  ]) {
    assert.ok(told.includes(name), name);
  }
  refused(await app.call("GET", "/openapi.json?x=1"), 400, "malformed");
});

test("origins: only those allowed are let in, for every path on both ports", async () => {
  const was = await fill();
  const wrong = [
    "http://127.0.0.1:8081",
    "https://127.0.0.1:8080",
    "http://localhost:8080",
    "null",
    app.api,
    app.second,
    "http://127.0.0.1:8080.evil.example",
    "http://ok.example",
  ];
  for (const origin of wrong) {
    for (const path of ["/chats", "/openapi.json", "/asyncapi.json", "/nowhere"]) {
      const sent = { headers: { ...headers, Origin: origin } };
      refused(await raw(app.api, "GET", path, sent), 403, "wrong_origin");
    }
    const sent = { headers: { Origin: origin } };
    refused(await raw(app.second, "POST", "/reset", sent), 403, "wrong_origin");
    refused(await raw(app.second, "GET", "/health", sent), 403, "wrong_origin");
    await turnedAway(await app.liveUrl(), 403, "wrong_origin", origin);
    await turnedAway(app.contactUrl("con_1"), 403, "wrong_origin", origin);
  }
  assert.equal(await whole(app), was);
  for (const origin of [ORIGIN, "https://ok.example"]) {
    const answer = await fetch(`${app.api}/chats`, { headers: { ...headers, Origin: origin } });
    assert.equal(answer.status, 200);
    const names = [...answer.headers.keys()];
    assert.deepEqual(
      names.filter((name) => name.startsWith("access-control")),
      [],
    );
    good(await raw(app.second, "GET", "/health", { headers: { Origin: origin } }));
    open(await connect(await app.liveUrl(), origin)).close();
    open(await connect(app.contactUrl("con_1"), origin)).close();
  }
});

test("requests that are broken off do not hold up or harm others", async () => {
  const broken = count(20).map(async () => {
    const stop = new AbortController();
    const body = JSON.stringify({ text: "x".repeat(3000) });
    const asked = fetch(`${app.api}${SEND}`, {
      method: "POST",
      headers,
      body,
      signal: stop.signal,
    });
    setImmediate(() => {
      stop.abort();
    });
    await asked.then(
      (answer) => answer.text(),
      () => "",
    );
  });
  await Promise.allSettled(broken);
  await app.send("after");
  const all = await events(app);
  assert.deepEqual(
    all.map((one) => one.position),
    count(all.length),
  );
  assert.equal(all.at(-1)?.message?.text, "after");
});

test("operations: a program that also offers HTTP/2, as Java does, gets a normal answer", async () => {
  const offer = { Connection: "Upgrade, HTTP2-Settings", Upgrade: "h2c", "HTTP2-Settings": "AAMA" };
  const { contacts } = good(
    await ask("GET", "/contacts", { headers: { ...headers, ...offer } }),
  ) as {
    contacts: object[];
  };
  assert.equal(contacts.length, 3);
});
