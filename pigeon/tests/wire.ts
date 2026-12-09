/** Requests as they go over the wire, refused connections, and short ways to read the app. */

import assert from "node:assert/strict";
import { request } from "node:http";
import { createServer, type AddressInfo } from "node:net";

import type { Call, Calls, Chat, MessageDetail, Messages } from "../src/forms.ts";
import { type App, connect, good, refused, type Reply, type Said, type Socket } from "./app.ts";

export interface Sent {
  headers?: Record<string, string>;
  body?: string | Buffer;
}

/** Sends a request with exactly this path and body, where fetch would tidy up both. */
export function raw(base: string, method: string, path: string, sent: Sent = {}): Promise<Reply> {
  const { hostname, port } = new URL(base);
  const body = Buffer.from(sent.body ?? "");
  const length = sent.body === undefined ? {} : { "Content-Length": String(body.length) };
  return new Promise((done, fail) => {
    const headers = { ...sent.headers, ...length };
    const asked = request({ hostname, port, method, path, headers, agent: false }, (answer) => {
      const chunks: Buffer[] = [];
      answer.on("data", (chunk: Buffer) => chunks.push(chunk));
      answer.on("end", () => {
        const { statusCode: status = 0 } = answer;
        done({ status, headers: new Headers(), text: Buffer.concat(chunks).toString() });
      });
    });
    asked.on("error", fail);
    asked.end(body);
  });
}

/** Expects that a connection is refused, with a normal error. */
export async function turnedAway(
  url: string,
  status: number,
  code: string,
  origin?: string,
): Promise<void> {
  const answer = await connect(url, origin);
  assert.ok("status" in answer, `a connection was made, not refused with ${code}: ${url}`);
  refused(answer, status, code);
}

/** Expects that a request over a WebSocket is refused, and gives the details. */
export function denied(reply: Said, code: string): Record<string, unknown> {
  assert.deepEqual([reply.type, reply.ok, reply.error?.code], ["reply", false, code]);
  assert.notEqual(reply.error?.message, "");
  return reply.error?.details ?? {};
}

/** The call in a reply that must be a success. */
export function done(reply: Said): Call {
  assert.equal(reply.ok, true, JSON.stringify(reply));
  assert.ok(reply.call);
  return reply.call;
}

export async function page(app: App, path: string): Promise<Messages> {
  return good(await app.call("GET", path)) as Messages;
}

/** The ids on every page of a list of messages, from the first to the last. */
export async function allIds(app: App, path: string): Promise<string[]> {
  const ids: string[] = [];
  const mark = path.includes("?") ? "&" : "?";
  let next: string | null = null;
  do {
    const one = await page(app, next === null ? path : `${path}${mark}before=${next}`);
    ids.push(...one.messages.map((message) => message.id));
    next = one.next_before;
  } while (next !== null);
  return ids;
}

export async function see(app: App, id: string): Promise<MessageDetail> {
  return good(await app.call("GET", `/messages/${id}`)) as MessageDetail;
}

export async function chats(app: App): Promise<Chat[]> {
  return (good(await app.call("GET", "/chats")) as { chats: Chat[] }).chats;
}

export async function chat(app: App, id: string): Promise<Chat> {
  const found = (await chats(app)).find((one) => one.id === id);
  assert.ok(found, id);
  return found;
}

export async function calls(app: App, query = ""): Promise<Calls> {
  return good(await app.call("GET", `/calls${query}`)) as Calls;
}

/** The last position, from a new connection's hello. */
export async function position(app: App): Promise<number | undefined> {
  const { client, hello } = await app.live();
  client.close();
  return hello.position;
}

/** Every event since the reset. */
export async function events(app: App): Promise<Said[]> {
  const { client, hello } = await app.live(0);
  const all = await take(client, hello.position ?? 0);
  client.close();
  return all;
}

export async function take(client: Socket, count: number): Promise<Said[]> {
  const all: Said[] = [];
  while (all.length < count) {
    all.push(await client.next());
  }
  return all;
}

/** Whole numbers from `first`, so many of them. */
export function count(many: number, first = 1): number[] {
  return Array.from({ length: many }, (_, index) => first + index);
}

/** Everything the app shows of its data, to compare before and after. */
export async function whole(app: App): Promise<string> {
  const paths = ["/contacts", "/chats", "/calls"];
  const answers = await Promise.all(paths.map((path) => app.call("GET", path)));
  const shown = answers.map((one) => good(one));
  return JSON.stringify([shown, await app.changes(), await position(app)]);
}

export async function freePort(): Promise<number> {
  const probe = createServer();
  await new Promise<void>((ready) => probe.listen(0, "127.0.0.1", ready));
  const { port } = probe.address() as AddressInfo;
  await new Promise((closed) => probe.close(closed));
  return port;
}
