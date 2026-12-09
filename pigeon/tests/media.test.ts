/** Real voice and video between two browser pages that find each other through the app. */

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createServer, type Server } from "node:http";
import { stripTypeScriptTypes } from "node:module";
import type { AddressInfo } from "node:net";
import { join } from "node:path";
import { after, afterEach, before, beforeEach, test } from "node:test";

import { chromium, type Browser, type Page } from "playwright-core";

import { App, type Socket } from "./app.ts";

const FOLDER = join(import.meta.dirname, "page");
/** A false camera that needs no permission, and sound without a click on the page first. */
const ARGS = [
  "--use-fake-device-for-media-stream",
  "--use-fake-ui-for-media-stream",
  "--autoplay-policy=no-user-gesture-required",
];

const app = new App();
let pages: Server;
let origin = "";
let browser: Browser;

before(async () => {
  const html = readFileSync(join(FOLDER, "page.html"));
  const script = stripTypeScriptTypes(readFileSync(join(FOLDER, "page.ts"), "utf8"));
  pages = createServer(({ url }, response) => {
    const isScript = url === "/page.js";
    response.setHeader("Content-Type", isScript ? "text/javascript" : "text/html");
    response.end(isScript ? script : html);
  });
  await new Promise<void>((done) => pages.listen(0, "127.0.0.1", done));
  origin = `http://127.0.0.1:${String((pages.address() as AddressInfo).port)}`;
  await app.start({ origins: [origin] });
  browser = await chromium.launch({ channel: "chrome", args: ARGS });
});
beforeEach(() => app.reset());
afterEach(async () => {
  await Promise.all(browser.contexts().map((one) => one.close()));
});
after(async () => {
  await browser.close();
  pages.close();
  await app.end();
});

/** The page of one end, in a fresh profile of its own. */
async function page(address: string, more = ""): Promise<Page> {
  const made = await (await browser.newContext()).newPage();
  await made.goto(`${origin}/?${address.includes("/as/") ? "contact" : more}#${address}`);
  return made;
}

/** Waits until the page says this of itself. */
async function until(on: Page, state: string): Promise<void> {
  await on.waitForFunction(`shown.state === ${JSON.stringify(state)}`, null, { timeout: 15_000 });
}

/** How much this page has got from the other: sound that is not silent, and pictures. */
interface Got {
  energy: number;
  frames: number;
  width: number;
  time: number;
}

function got(on: Page): Promise<Got> {
  return on.evaluate(`(async () => {
    const all = [...(await shown.peer.getStats()).values()];
    const of = (kind) => all.find((one) => one.type === "inbound-rtp" && one.kind === kind);
    const other = document.querySelector("#other");
    return {
      energy: of("audio")?.totalAudioEnergy ?? 0,
      frames: of("video")?.framesDecoded ?? 0,
      width: other.videoWidth,
      time: other.currentTime,
    };
  })()`);
}

/** Sound, and pictures where the call has them, arrive at this page and go on arriving. */
async function flows(on: Page, { pictures }: { pictures: boolean }): Promise<void> {
  await until(on, "connected");
  const first = await got(on);
  await assertSoon(async () => {
    const now = await got(on);
    const moves = now.energy > first.energy && now.time > first.time;
    return moves && (pictures ? now.frames > first.frames + 5 && now.width > 0 : now.frames === 0);
  });
}

async function assertSoon(holds: () => Promise<boolean>): Promise<void> {
  for (const end = Date.now() + 15_000; !(await holds());) {
    assert.ok(Date.now() < end, "it did not come true within 15 seconds");
    await new Promise((done) => setTimeout(done, 200));
  }
}

/** Anna rings, and a client without any media picks up; it is the one given back. */
async function pickedUp(kind: string): Promise<{ client: Socket; on: { call_id: string } }> {
  const { client } = await app.live();
  const on = { call_id: (await app.ring("con_1", { kind })).id };
  assert.equal((await client.ask("answer", on)).ok, true);
  return { client, on };
}

test("a plain client picks up a video call, and the open page joins by itself", async () => {
  const user = await page(await app.liveUrl());
  const contact = await page(app.contactUrl("con_1"));
  const { client, on } = await pickedUp("video");
  await Promise.all([user, contact].map((one) => flows(one, { pictures: true })));
  assert.equal((await client.ask("end", on)).call?.ending, "ended_by_user");
  await Promise.all([user, contact].map((one) => until(one, "ended")));
});

test("a voice call that the user starts has sound both ways and no picture", async () => {
  const user = await page(await app.liveUrl());
  const contact = await page(app.contactUrl("con_1"));
  const { client } = await app.live();
  assert.equal((await client.ask("call", { contact_id: "con_1", kind: "voice" })).ok, true);
  await app.happen("answer", { contact_id: "con_1" });
  await Promise.all([user, contact].map((one) => flows(one, { pictures: false })));
});

test("pages opened after the call was picked up join it, and one that comes back does too", async () => {
  await pickedUp("video");
  const user = await page(await app.liveUrl());
  const contact = await page(app.contactUrl("con_1"));
  await Promise.all([user, contact].map((one) => flows(one, { pictures: true })));
  await contact.reload();
  await Promise.all([user, contact].map((one) => flows(one, { pictures: true })));
  await contact.close();
  await until(user, "alone");
});

test("a second page of the user's is told that the media is taken", async () => {
  const contact = await page(app.contactUrl("con_1"));
  await pickedUp("video");
  const user = await page(await app.liveUrl());
  await flows(user, { pictures: true });
  const second = await page(await app.liveUrl());
  await until(second, "taken");
  await flows(contact, { pictures: true });
});

test("an end without sound and picture of its own still gets the other's", async () => {
  const user = await page(await app.liveUrl(), "bare");
  const contact = await page(app.contactUrl("con_1"));
  await pickedUp("video");
  await flows(user, { pictures: true });
  assert.deepEqual([(await got(contact)).energy, (await got(contact)).frames], [0, 0]);
});
