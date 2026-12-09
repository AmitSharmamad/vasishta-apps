/** The two API files against what the app really sends, checked by a reader of their schemas. */

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import { App, good, type Said } from "./app.ts";
import { done } from "./wire.ts";

const app = new App();
before(() => app.start());
after(() => app.end());

interface Schema {
  type?: string | string[];
  enum?: unknown[];
  anyOf?: Schema[];
  items?: Schema;
  properties?: Record<string, Schema>;
  required?: string[];
  additionalProperties?: boolean;
}

function typeOf(value: unknown): string {
  if (value === null) {
    return "null";
  }
  if (Array.isArray(value)) {
    return "array";
  }
  return Number.isInteger(value) ? "integer" : typeof value;
}

/** What in the value is not as the schema says, each with its place. */
function faults(schema: Schema, value: unknown, at: string): string[] {
  if (schema.anyOf) {
    const all = schema.anyOf.map((one) => faults(one, value, at));
    return all.some((one) => one.length === 0) ? [] : all.flat();
  }
  if (schema.type !== undefined && ![schema.type].flat().includes(typeOf(value))) {
    return [`${at} is ${typeOf(value)}`];
  }
  if (schema.enum && !schema.enum.includes(value)) {
    return [`${at} is ${String(value)}`];
  }
  if (Array.isArray(value)) {
    return value.flatMap((one) => faults(schema.items ?? {}, one, `${at}[]`));
  }
  if (typeof value !== "object" || value === null) {
    return [];
  }
  const { properties = {}, required = [], additionalProperties = true } = schema;
  const missing = required.filter((name) => !(name in value)).map((name) => `${at}.${name} misses`);
  const inside = Object.entries(value).flatMap(([name, one]) => {
    const known = properties[name];
    if (known) {
      return faults(known, one, `${at}.${name}`);
    }
    return additionalProperties ? [] : [`${at}.${name} is not described`];
  });
  return [...missing, ...inside];
}

async function fill(): Promise<Said[]> {
  const { client } = await app.live();
  const { client: contact } = await app.contact("con_1");
  const { id } = await app.arrive();
  const sent = await app.send("x", "chat_1", { answers_id: id });
  good(await app.happen("read", { contact_id: "con_1", message_id: sent.id }));
  good(await app.call("POST", "/chats/chat_1/read"));
  good(await app.call("DELETE", `/messages/${sent.id}`));
  const { id: call_id } = done(await contact.ask("ring", { kind: "video" }));
  const { client: second, hello } = await app.live();
  second.close();
  done(await client.ask("answer", { call_id }));
  await client.ask("answer", { call_id });
  await client.ask("take_media", { call_id });
  await contact.ask("take_media");
  await contact.ask("signal", { round: 1, signal: { a: 1 } });
  await client.sendRaw("x");
  contact.close();
  while ((await client.next()).type !== "media_gone") {
    // Goes on to the last message of the sound and picture.
  }
  await client.ask("end", { call_id });
  await app.reset();
  await client.whenClosed();
  return [...client.heard, hello];
}

test("the AsyncAPI file describes every message that is sent, with all its fields", async () => {
  const { channels } = good(await app.call("GET", "/asyncapi.json", undefined, "")) as {
    channels: { live: { messages: Record<string, { payload: Schema }> } };
  };
  const heard = await fill();
  for (const one of heard) {
    const payload = channels.live.messages[one.type]?.payload;
    assert.ok(payload, one.type);
    assert.deepEqual(faults(payload, one, one.type), []);
  }
  assert.equal(new Set(heard.map((one) => one.type)).size, 14);
});

test("the OpenAPI file describes every answer, good or refused", async () => {
  const { paths } = good(await app.call("GET", "/openapi.json", undefined, "")) as {
    paths: Record<
      string,
      Record<string, { responses: Record<string, { content: Record<string, { schema: Schema }> }> }>
    >;
  };
  await app.send("x");
  await app.arrive("x");
  await app.ring();
  for (const [method, path, given, body] of [
    ["GET", "/contacts", ""],
    ["GET", "/chats", ""],
    ["GET", "/chats/{id}/messages", "chat_1"],
    ["POST", "/chats/{id}/messages", "chat_1", { text: "y" }],
    ["POST", "/chats/{id}/read", "chat_1"],
    ["GET", "/messages", "?q=x"],
    ["GET", "/messages/{id}", "msg_1"],
    ["DELETE", "/messages/{id}", "msg_1"],
    ["GET", "/calls", ""],
    ["GET", "/calls/{id}", "call_1"],
    ["POST", "/live-ticket", ""],
  ] as const) {
    const responses = paths[path]?.[method.toLowerCase()]?.responses ?? {};
    const to = path.includes("{id}") ? path.replace("{id}", given) : `${path}${given}`;
    for (const [token, kind] of [
      ["wrong", "4XX"],
      [undefined, ""],
    ] as const) {
      const { status, text } = await app.call(method, to, body, token);
      const schema = responses[kind || String(status)]?.content["application/json"]?.schema;
      assert.ok(schema, `${method} ${path} ${String(status)}`);
      assert.deepEqual(faults(schema, JSON.parse(text), path), []);
    }
  }
});
