/** The app stands up: a signed-in user sends, reads and finds a message. */

import assert from "node:assert/strict";
import { test } from "node:test";
import { started } from "./helpers.ts";

test("a message is sent, listed, found and replied to", async (context) => {
  const app = await started(context);
  const sent = await app.send({ to: "ch_1", text: "Hello @ben" });
  assert.equal(sent.id, "msg_1");
  assert.equal(sent.sent_at, "2027-03-22T08:00:00Z");
  assert.deepEqual(sent.mentions, ["ben@test.example"]);
  assert.deepEqual((await app.good("GET", "/conversations/ch_1/messages")).messages, [sent]);
  assert.deepEqual((await app.good("GET", "/search", { q: "HELLO" })).messages, [sent]);

  const reply = await app.send({ thread: sent.id, text: "One more thing" });
  const thread = await app.good("GET", "/messages/msg_1/thread");
  assert.deepEqual(thread.replies, [reply]);
  assert.equal(thread.first?.replies, 1);
  const changes = await app.changes();
  assert.deepEqual(
    changes.map(({ kind, id, change }) => [kind, id, change]),
    [
      ["message", "msg_1", "added"],
      ["message", "msg_2", "added"],
    ],
  );
});

test("the API file describes every operation", async (context) => {
  const app = await started(context);
  const { body } = await app.raw("/openapi.json", { headers: { Authorization: "" } });
  assert.equal(body.openapi, "3.1.0");
  const paths = Object.values(body.paths as Record<string, Record<string, object>>);
  const operations = paths.flatMap((path) => Object.values(path));
  assert.equal(operations.length, 15);
  for (const one of operations) assert.ok("summary" in one && "description" in one);
});

test("the date of an answer is the app's own time", async (context) => {
  const app = await started(context);
  const { headers } = await fetch(`${app.address}/people`);
  assert.equal(headers.get("date"), "Mon, 22 Mar 2027 08:00:00 GMT");
});
