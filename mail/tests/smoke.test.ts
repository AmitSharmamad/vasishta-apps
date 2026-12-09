/** The app stands up: a signed-in user gets, answers, finds and takes back a mail. */

import assert from "node:assert/strict";
import test from "node:test";

import type { Mail } from "../src/shapes.ts";
import { signature } from "../src/webhooks.ts";
import { ANN, BEN, CARA, good, NOBODY, Receiver, refused, started } from "./app.ts";

test("a mail arrives, is answered, found and taken back", async (t) => {
  const app = await started(t);
  const mail = await app.arrive({ to: [ANN, CARA], subject: "Trip" });
  const answer = await app.call("POST", `/mails/${mail.id}/reply`, { text: "Yes.", all: true });
  assert.equal(answer.status, 201, answer.text);
  const reply = answer.body as Mail;
  assert.deepEqual([reply.to.map(({ email }) => email), reply.cc], [[BEN, CARA], []]);
  assert.equal(reply.subject, "Re: Trip");
  assert.deepEqual((await app.thread(mail.thread_id)).mails, [mail, reply]);
  assert.deepEqual(await app.found(), [reply.id, mail.id]);
  assert.deepEqual(await app.found({ to: "cara", in: "inbox" }), [mail.id]);
  const back = good(await app.call("POST", `/mails/${reply.id}/undo`)) as Mail;
  assert.equal(back.state, "draft");
  assert.deepEqual(
    (await app.changes()).map(({ kind, id, change }) => [kind, id, change]),
    [
      ["mail", "msg_1", "added"],
      ["mail", "msg_2", "added"],
      ["thread", "thr_1", "added"],
    ],
  );
});

test("a bounce is told to a webhook, and all of it outlives a restart", async (t) => {
  const app = await started(t);
  const receiver = await new Receiver().start(t);
  const hook = { url: receiver.url, secret: "a-secret-of-the-test", events: ["mail.bounced"] };
  receiver.status = 500;
  refused(await app.call("POST", "/webhooks", hook), 422, "webhook_refused");
  receiver.status = 204;
  assert.equal((await app.call("POST", "/webhooks", hook)).status, 201);
  const sent = await app.send({ to: [NOBODY, BEN] });
  await app.time("2027-03-22T08:01:59Z");
  assert.equal((await app.thread(sent.thread_id)).mails.length, 1);
  await app.stop();
  await app.start();
  await app.time("2027-03-22T08:02:00Z");
  const [first, bounce] = (await app.thread(sent.thread_id)).mails;
  assert.deepEqual(first?.bounced, [NOBODY]);
  const told = (await receiver.until(3))[2];
  assert.deepEqual((JSON.parse(told?.body ?? "") as { mail: Mail }).mail, bounce);
  assert.equal(told?.headers["x-mail-signature"], signature(hook.secret, told?.body ?? ""));
});

test("the API file describes every operation", async (t) => {
  const app = await started(t);
  const file = good(await app.call("GET", "/openapi.json", undefined, "")) as {
    openapi: string;
    paths: Record<string, Record<string, { summary: string; description: string }>>;
  };
  assert.ok(file.openapi.startsWith("3.1"));
  const operations = Object.values(file.paths).flatMap((path) => Object.values(path));
  assert.equal(operations.length, 15);
  assert.ok(operations.every((one) => one.summary !== "" && one.description !== ""));
});

test("the date of an answer is the app's own time", async (t) => {
  const app = await started(t);
  const { headers } = await fetch(`${app.api}/labels`);
  assert.equal(headers.get("date"), "Mon, 22 Mar 2027 08:00:00 GMT");
});
