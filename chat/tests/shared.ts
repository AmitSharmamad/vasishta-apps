/** What several of the rule tests need beside the helpers. */

import assert from "node:assert/strict";
import { createHmac } from "node:crypto";
import { createServer, request } from "node:http";
import type { ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";
import type { TestContext } from "node:test";
import { BEN, TOKEN, messageOf, receiver, started } from "./helpers.ts";
import type { App, Body, Received, Receiver } from "./helpers.ts";
import type { ShownConversation, ShownMessage, ShownScheduled } from "../src/shapes.ts";

export const NOW = "2027-03-22T08:00:00Z";
export const SECRET = "a-long-secret";
export const FORM = { "Content-Type": "application/x-www-form-urlencoded" };
export const EVENTS = ["message.added", "message.edited", "message.deleted", "reaction.added"];

type Fields = Record<string, string | string[]>;

export function ids(items: { id: string }[]): string[] {
  return items.map((one) => one.id);
}

/** From `first` to `last`, up or down: numbered("msg", 3, 1) is msg_3, msg_2, msg_1. */
export function numbered(kind: string, first: number, last: number): string[] {
  const step = first <= last ? 1 : -1;
  const count = Math.abs(last - first) + 1;
  return [...Array(count).keys()].map((index) => `${kind}_${first + index * step}`);
}

/** The app's time some seconds after the small data's. */
export function after(seconds: number): string {
  return new Date(Date.parse(NOW) + seconds * 1000).toISOString().replace(".000Z", "Z");
}

export function somebody(local: string): object {
  const email = `${local}@test.example`;
  const hours = { time_zone: "Europe/Berlin", works_from: "09:00", works_to: "17:00" };
  return { name: `Person ${local}`, email, role: "Tester", ...hours };
}

/** Starting data: this many messages by ben in ch_1, one a minute, "Note 1" first. */
export function notes(count: number): object[] {
  return [...Array(count).keys()].map((index) => ({
    at:
      new Date(Date.parse("2027-03-01T09:00:00Z") + index * 60_000).toISOString().slice(0, 19) +
      "Z",
    person: BEN,
    to: "general",
    text: `Note ${index + 1}`,
  }));
}

/** A message that ben sends. */
export async function heard(app: App, fields: object): Promise<ShownMessage> {
  return messageOf(await app.happen("message", { person: BEN, text: "From Ben", ...fields }));
}

export async function listed(app: App, id = "ch_1"): Promise<string[]> {
  return ids(await app.all("messages", `/conversations/${id}/messages`));
}

/** The message as the API shows it now. */
export async function shown(app: App, id: string): Promise<ShownMessage> {
  const { first, replies } = await app.good("GET", `/messages/${id}/thread`);
  const found = [first, ...(replies ?? [])].find((one) => one?.id === id);
  assert.ok(found, `${id} is not in its own thread`);
  return found;
}

export async function conversations(app: App, kind = ""): Promise<ShownConversation[]> {
  return (await app.all("conversations", "/conversations", { kind })) as ShownConversation[];
}

export async function conversation(app: App, id: string): Promise<ShownConversation> {
  const found = (await conversations(app)).find((one) => one.id === id);
  assert.ok(found, `${id} is not listed`);
  return found;
}

export async function planned(app: App, status = ""): Promise<ShownScheduled[]> {
  return (await app.all("scheduled", "/scheduled", { status })) as ShownScheduled[];
}

export async function plan(app: App, id: string): Promise<ShownScheduled> {
  const found = (await planned(app)).find((one) => one.id === id);
  assert.ok(found, `${id} is not listed`);
  return found;
}

export async function membership(app: App, id: string, member: boolean): Promise<Body> {
  return app.good("POST", `/conversations/${id}/membership`, { member: String(member) });
}

/** A refusal with this code that leaves the data as it was. */
export async function unchanged(
  app: App,
  code: string,
  method: string,
  path: string,
  fields: Fields = {},
): Promise<void> {
  const before = await app.changes();
  await app.refused(code, method, path, fields);
  assert.deepEqual(await app.changes(), before, `${method} ${path} changed something`);
}

/** A refusal of the test controls that leaves the data as it was. */
export async function stopped(
  app: App,
  code: string | null,
  name: string,
  fields: object,
): Promise<void> {
  const before = await app.changes();
  const { status, ok, error } = await app.control("POST", "/happen", { name, ...fields });
  const said = JSON.stringify({ name, ...fields, error });
  assert.deepEqual([status, ok], [400, false], said);
  if (code !== null) assert.equal(error, code, said);
  assert.deepEqual(await app.changes(), before, said);
}

/** A request that fetch would not send, such as a GET with a body. */
export async function bare(app: App, method: string, path: string, body: string): Promise<Body> {
  return new Promise((resolve, reject) => {
    const length = Buffer.byteLength(body);
    const headers = { ...FORM, Authorization: `Bearer ${TOKEN}`, "Content-Length": length };
    const sent = request(app.address + path, { method, headers }, (answer) => {
      const parts: Buffer[] = [];
      answer.on("data", (part: Buffer) => parts.push(part));
      answer.on("end", () => {
        resolve(JSON.parse(Buffer.concat(parts).toString("utf8")) as Body);
      });
    });
    sent.on("error", reject);
    sent.end(body);
  });
}

/** The proof, worked out here from the words of RULES.md. */
export function isSigned({ headers, body }: Received, secret = SECRET): boolean {
  const time = String(headers["x-chat-time"]);
  const proof = createHmac("sha256", secret).update(`v1:${time}:${body}`, "utf8").digest("hex");
  return headers["x-chat-signature"] === `v1=${proof}`;
}

/** A small app with a webhook for every event. */
export async function hooked(context: TestContext, again?: number[]): Promise<[App, Receiver]> {
  const [app, to] = [await started(context, again), await receiver(context)];
  await app.good("POST", "/webhooks", { url: to.url, secret: SECRET, events: EVENTS });
  return [app, to];
}

/** An address that answers every POST in its own way, and counts them. */
export async function address(
  context: TestContext,
  answer: (outgoing: ServerResponse, body: string) => void,
): Promise<{ url: string; bodies: string[] }> {
  const bodies: string[] = [];
  const server = createServer((incoming, outgoing) => {
    const parts: Buffer[] = [];
    incoming.on("data", (part: Buffer) => parts.push(part));
    incoming.on("end", () => {
      const body = Buffer.concat(parts).toString("utf8");
      bodies.push(body);
      answer(outgoing, body);
    });
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  context.after(() => {
    server.close().closeAllConnections();
  });
  return { url: `http://127.0.0.1:${(server.address() as AddressInfo).port}/`, bodies };
}

/** The challenge of a body, or undefined for a delivery. */
export function challengeOf(body: string): string | undefined {
  return (JSON.parse(body) as { challenge?: string }).challenge;
}
