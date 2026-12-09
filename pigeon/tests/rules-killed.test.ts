/** The app in its own process: killed in the middle of writes, and ringing and pings in real time. */

import assert from "node:assert/strict";
import { type ChildProcess, spawn } from "node:child_process";
import { once } from "node:events";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test, type TestContext } from "node:test";

import { WebSocket } from "ws";

import type { Message } from "../src/forms.ts";
import { App, type Said, Socket } from "./app.ts";
import { chats, count, events, freePort, see } from "./wire.ts";

/** The same helpers as for the app in the tests' own process, on one that can be killed. */
class Alone extends App {
  private child: ChildProcess | null = null;
  private readonly place = mkdtempSync(join(tmpdir(), "pigeon-alone-"));

  override async start(): Promise<void> {
    const [port, second] = [String(await freePort()), String(await freePort())];
    this.api = `http://127.0.0.1:${port}`;
    this.second = `http://127.0.0.1:${second}`;
    const program = join(import.meta.dirname, "alone.ts");
    const args = ["--disable-warning=ExperimentalWarning", program];
    const given = [join(this.place, "pigeon.db"), port, second];
    const child = spawn(process.execPath, [...args, ...given], {
      stdio: ["ignore", "pipe", "inherit"],
    });
    this.child = child;
    await once(child.stdout, "data");
  }

  override async stop(): Promise<void> {
    const { child } = this;
    this.child = null;
    if (child) {
      const gone = once(child, "exit");
      child.kill("SIGKILL");
      await gone;
    }
  }

  override async end(): Promise<void> {
    await super.end();
    rmSync(this.place, { recursive: true });
  }
}

async function started(t: TestContext): Promise<Alone> {
  const app = new Alone();
  await app.start();
  t.after(() => app.end());
  return app;
}

const pause = (milliseconds: number): Promise<void> =>
  new Promise((ready) => setTimeout(ready, milliseconds));

test("a hard kill during writes loses nothing that was answered and saves nothing by half", async (t) => {
  const app = await started(t);
  const known = new Map<string, Message>();
  const asked = new Map<string, string>();
  const heard = new Map<number, string>();
  for (const round of count(10)) {
    const { client } = await app.live();
    const writers = count(8).map(async (writer) => {
      for (let each = 0; ; each += 1) {
        const request_id = [round, writer, each].join("-");
        const to = `chat_${String(1 + (writer % 4))}`;
        asked.set(request_id, to);
        try {
          const sent = await app.send(request_id, to, { request_id });
          known.set(sent.id, sent);
          const got = await app.arrive("hi", `con_${String(1 + (writer % 3))}`);
          known.set(got.id, got);
        } catch {
          return;
        }
      }
    });
    await pause(40 + round * 17);
    await app.stop();
    await Promise.all(writers);
    for (const one of client.heard.filter((each) => each.type !== "hello")) {
      heard.set(Number(one.position), JSON.stringify(one));
    }
    await app.start();
    const all = await events(app);
    assert.deepEqual(
      all.map((one) => one.position),
      count(all.length),
    );
    for (const [at, one] of heard) {
      assert.equal(JSON.stringify(all[at - 1]), one);
    }
    const ids = all.map((one) => one.message?.id);
    assert.deepEqual(
      ids,
      count(all.length).map((one) => `msg_${String(one)}`),
    );
    assert.equal((await app.changes()).length, all.length);
    for (const id of known.keys()) {
      assert.ok(ids.includes(id), `${id} was answered and is lost`);
    }
  }
  assert.ok(known.size > 100, String(known.size));
  for (const [request_id, to] of asked) {
    await app.send(request_id, to, { request_id });
  }
  const texts = (await events(app))
    .filter((one) => one.type === "message_sent")
    .map((one) => one.message?.text);
  assert.deepEqual(texts.toSorted(), [...asked.keys()].toSorted());
  for (const { id, text } of [...known.values()].slice(-50)) {
    assert.equal((await see(app, id)).text, text);
  }
});

test("a hard kill during resets leaves either the old data or the new, whole", async (t) => {
  const app = await started(t);
  for (const round of count(12)) {
    await app.reset();
    const before = await Promise.all(count(5).map(() => app.arrive("old")));
    assert.equal(before.length, 5);
    const history = count(300).map(() => {
      return { at: "2027-03-01T08:00:00Z", name: "message", contact_id: "con_2", text: "new" };
    });
    const resetting = app.reset({ history }).catch(() => undefined);
    await pause(round * 2);
    await app.stop();
    await resetting;
    await app.start();
    const [first] = await chats(app);
    const [all, changes] = [await events(app), await app.changes()];
    const state = [first?.id, first?.unread, all.length, changes.length];
    const whole = first?.id === "chat_1" ? ["chat_1", 5, 5, 5] : ["chat_2", 300, 0, 0];
    assert.deepEqual(state, whole);
  }
});

test("rule_18 ringing ends by itself in real time, and everyone hears it", async (t) => {
  const app = await started(t);
  const { client } = await app.live();
  const { client: contact } = await app.contact("con_1");
  const began = performance.now();
  const { id } = await app.ring("con_1", { ring_seconds: 2 });
  await client.next();
  await contact.next();
  const [one, other] = await Promise.all([client.next(), contact.next()]);
  const took = performance.now() - began;
  assert.ok(took > 1900 && took < 2600, String(took));
  assert.deepEqual([one.type, one.call?.id, one.call?.ending], ["call_ended", id, "missed"]);
  assert.deepEqual(other, one);
});

test("rule_24 a kill does not stretch the ringing", async (t) => {
  const app = await started(t);
  const began = performance.now();
  await app.ring("con_1", { ring_seconds: 3 });
  await app.stop();
  await pause(800);
  await app.start();
  const { client, hello } = await app.live();
  assert.equal(hello.call?.state, "ringing");
  assert.equal((await client.next()).call?.ending, "missed");
  const took = performance.now() - began;
  assert.ok(took > 2900 && took < 3700, String(took));
});

test("rule_40 the server pings every 20 seconds and drops who did not answer the last ping", async (t) => {
  const app = await started(t);
  const { client: alive } = await app.live();
  const url = await app.liveUrl();
  const began = performance.now();
  const dead = new Socket(new WebSocket(url, { autoPong: false }));
  const pings: number[] = [];
  alive.socket.on("ping", () => pings.push(performance.now() - began));
  const closed = once(dead.socket, "close");
  const ring = await app.ring();
  const heard: Said[] = [await alive.next()];
  await closed;
  const took = performance.now() - began;
  assert.ok(took > 19_000 && took <= 41_000, String(took));
  assert.equal(alive.closed, null);
  const [first = 0, second = 0] = pings;
  assert.ok(Math.abs(second - first - 20_000) < 500, pings.join(" "));
  heard.push(await alive.next());
  assert.deepEqual(
    heard.map((one) => [one.type, one.call?.id]),
    [
      ["call_ringing", ring.id],
      ["call_ended", ring.id],
    ],
  );
});
