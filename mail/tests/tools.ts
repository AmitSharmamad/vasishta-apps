/** Short ways to do and read the usual things, for the tests of the rules. */

import assert from "node:assert/strict";
import { createServer, type RequestListener } from "node:http";
import type { AddressInfo } from "node:net";
import type { TestContext } from "node:test";

import type { Mail, Person, Thread } from "../src/shapes.ts";
import { good, type App, type Reply } from "./app.ts";

/** Seconds in the 30 days a thread stays in the trash. */
export const MONTH = 30 * 24 * 3600;

const START = Date.parse("2027-03-22T08:00:00Z");

/** The time this many seconds after the small mailbox starts. */
export function at(seconds: number): string {
  return `${new Date(START + seconds * 1000).toISOString().slice(0, 19)}Z`;
}

export function range(count: number): number[] {
  return [...Array(count).keys()];
}

export function emails(people: Person[]): string[] {
  return people.map(({ email }) => email);
}

/** The emails in `to`, then those in `cc`. */
export function reached(mail: Mail): string[][] {
  return [emails(mail.to), emails(mail.cc)];
}

export async function replied(app: App, id: string, more: object = {}): Promise<Mail> {
  return good(await app.call("POST", `/mails/${id}/reply`, { text: "Yes.", ...more })) as Mail;
}

export async function drafted(app: App, given: object = {}): Promise<Mail> {
  return good(await app.call("POST", "/drafts", given)) as Mail;
}

export async function redrafted(app: App, id: string, given: object): Promise<Mail> {
  return good(await app.call("PATCH", `/drafts/${id}`, given)) as Mail;
}

export async function undone(app: App, id: string): Promise<Mail> {
  return good(await app.call("POST", `/mails/${id}/undo`)) as Mail;
}

export async function changed(app: App, thread: string, given: object): Promise<Thread> {
  return good(await app.call("PATCH", `/threads/${thread}`, given)) as Thread;
}

/** The mail as its thread shows it now. */
export async function shown(app: App, { id, thread_id }: Mail): Promise<Mail> {
  const found = (await app.thread(thread_id)).mails.find((mail) => mail.id === id);
  assert.ok(found, `${id} is not in ${thread_id}`);
  return found;
}

/** A request to the API with any body and headers, signed in. */
export function raw(
  app: App,
  method: string,
  path: string,
  body?: string | Uint8Array<ArrayBuffer>,
): Promise<Response> {
  const headers = { Authorization: `Bearer ${app.tokens.access_token}` };
  return fetch(`${app["api"]}${path}`, { method, headers, ...(body !== undefined && { body }) });
}

export async function answer(response: Response): Promise<Reply> {
  const text = await response.text();
  const body: unknown = text === "" ? null : JSON.parse(text);
  return { status: response.status, headers: response.headers, text, body };
}

/** Does it, and checks that the data is the same afterwards. */
export async function unchanged<Result>(app: App, act: () => Promise<Result>): Promise<Result> {
  const before = await app.changes();
  const result = await act();
  assert.deepEqual(await app.changes(), before);
  return result;
}

/** An address answered by `act`, until the test ends. */
export async function listener(t: TestContext, act: RequestListener): Promise<string> {
  const server = createServer(act);
  await new Promise<void>((done) => server.listen(0, "127.0.0.1", done));
  t.after(() => {
    server.closeAllConnections();
    server.close();
  });
  return `http://127.0.0.1:${String((server.address() as AddressInfo).port)}`;
}
