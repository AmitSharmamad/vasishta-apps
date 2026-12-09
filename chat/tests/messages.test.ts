/** Rules 7 to 18: texts, editing, threads, and what a deleted message leaves. */

import assert from "node:assert/strict";
import { test } from "node:test";
import { BEN, CARA, messageOf, started } from "./helpers.ts";
import { after, heard, ids, listed, numbered, shown, unchanged } from "./shared.ts";

test("rule_7: a text has 1 to 4000 code points", async (context) => {
  const app = await started(context);
  for (const text of ["x", "é".repeat(4000), "😀".repeat(4000), `${" ".repeat(3999)}x`]) {
    assert.equal((await app.send({ to: "ch_1", text })).text, text);
  }
  for (const text of ["x".repeat(4001), "😀".repeat(4001), `${" ".repeat(4000)}x`]) {
    await unchanged(app, "bad_text", "POST", "/messages", { to: "ch_1", text });
    await unchanged(app, "bad_text", "PATCH", "/messages/msg_1", { text });
  }
});

test("rule_7: white space alone is no text", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "x" });
  for (const text of [" ", "\n", "\t \r\n", "\u00a0", "\u3000", "\u2003\u2028"]) {
    await unchanged(app, "bad_text", "POST", "/messages", { to: "ch_1", text });
    await unchanged(app, "bad_text", "PATCH", "/messages/msg_1", { text });
    const later = { to: "ch_1", text, send_at: after(60) };
    await unchanged(app, "bad_text", "POST", "/scheduled", later);
  }
});

test("rule_7: a text is kept exactly, also over a restart", async (context) => {
  const app = await started(context);
  const texts = [
    "  two spaces, and a tab\t",
    "\r\nline\rline\n",
    "e\u0301 is not é",
    "a+b & c=d; 100%41 #x ?y",
    "<b>\"'\\</b>",
    "nul \u0000 inside",
    "👩‍💻 العربية",
  ];
  for (const text of texts) assert.equal((await app.send({ to: "ch_1", text })).text, text);
  await app.restart();
  const { messages } = await app.good("GET", "/conversations/ch_1/messages");
  assert.deepEqual(messages?.map((one) => one.text).reverse(), texts);
});

test("rule_8: messages have the app's time and ids that count up", async (context) => {
  const app = await started(context);
  await app.schedule({ to: "ch_1", text: "Later", send_at: after(10) });
  await app.schedule({ to: "ch_1", text: "Sooner", send_at: after(5) });
  const first = await app.send({ to: "ch_1", text: "Now" });
  await app.forward(after(20));
  const last = await app.send({ to: "ch_1", text: "Last" });
  assert.deepEqual([first.id, first.sent_at], ["msg_1", after(0)]);
  assert.deepEqual([last.id, last.sent_at], ["msg_4", after(20)]);
  const { messages } = await app.good("GET", "/conversations/ch_1/messages");
  assert.deepEqual(
    messages?.map((one) => one.text),
    ["Last", "Later", "Sooner", "Now"],
  );
});

test("rule_8: the id of a deleted message is not given again", async (context) => {
  const app = await started(context);
  const { id } = await app.send({ to: "ch_1", text: "Gone" });
  await app.good("DELETE", `/messages/${id}`);
  await app.restart();
  assert.equal((await app.send({ to: "ch_1", text: "Next" })).id, "msg_2");
});

test("rule_9: only the author can edit or delete", async (context) => {
  const app = await started(context);
  const { id, text } = await heard(app, { to: "ch_1" });
  await unchanged(app, "not_author", "PATCH", `/messages/${id}`, { text: "x" });
  await unchanged(app, "not_author", "PATCH", `/messages/${id}`, { text });
  await unchanged(app, "not_author", "DELETE", `/messages/${id}`);
});

test("rule_9: there is no time limit", async (context) => {
  const app = await started(context);
  const { id } = await app.send({ to: "ch_1", text: "Old" });
  await app.forward("2031-01-01T00:00:00Z");
  const edited = messageOf(await app.good("PATCH", `/messages/${id}`, { text: "New" }));
  assert.deepEqual([edited.sent_at, edited.edited_at], [after(0), "2031-01-01T00:00:00Z"]);
  await app.good("DELETE", `/messages/${id}`);
});

test("rule_10: an edit changes only the text, the mentions and edited_at", async (context) => {
  const app = await started(context);
  const { id } = await app.send({ to: "ch_1", text: "Ask @ben" });
  await app.good("POST", `/messages/${id}/reactions`, { emoji: "eyes", reacted: "true" });
  await heard(app, { thread: id });
  const before = await shown(app, id);
  await app.forward(after(60));
  const edited = messageOf(await app.good("PATCH", `/messages/${id}`, { text: "Ask @cara" }));
  const wanted = { text: "Ask @cara", mentions: [CARA], edited_at: after(60) };
  assert.deepEqual(edited, { ...before, ...wanted });
  assert.deepEqual(await shown(app, id), edited);
});

test("rule_10: the same text again changes nothing", async (context) => {
  const app = await started(context);
  const sent = await app.send({ to: "ch_1", text: "Same" });
  await app.forward(after(60));
  const path = `/messages/${sent.id}`;
  assert.deepEqual(messageOf(await app.good("PATCH", path, { text: "Same" })), sent);
  await app.good("PATCH", path, { text: "Same " });
  await app.forward(after(120));
  const again = messageOf(await app.good("PATCH", path, { text: "Same " }));
  assert.deepEqual([again.text, again.edited_at], ["Same ", after(60)]);
  const back = messageOf(await app.good("PATCH", path, { text: "Same" }));
  assert.equal(back.edited_at, after(120));
});

test("rule_11: a conversation lists its messages and the replies also sent to it", async (context) => {
  const app = await started(context);
  const { id } = await app.send({ to: "ch_1", text: "First" });
  await app.send({ thread: id, text: "Hidden" });
  const both = await app.send({ thread: id, text: "Both", also_in_conversation: "true" });
  await app.send({ thread: id, text: "Hidden", also_in_conversation: "false" });
  await app.send({ to: "ch_3", text: "Elsewhere" });
  assert.deepEqual(await listed(app), [both.id, id]);
});

test("rule_12: a reply stays in the conversation of its thread", async (context) => {
  const app = await started(context);
  const { id } = await heard(app, { to: "ch_1" });
  await app.send({ to: BEN, text: "Direct" });
  const reply = await app.send({ thread: "msg_2", text: "Direct reply" });
  assert.deepEqual([reply.conversation_id, reply.conversation_name], ["dm_1", "Ben"]);
  const other = await app.send({ thread: id, text: "Channel reply" });
  assert.deepEqual([other.conversation_id, other.thread_id], ["ch_1", id]);
});

test("rule_13: any message of a thread stands for the thread", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "First" });
  await app.send({ thread: "msg_1", text: "Reply" });
  const third = await app.send({ thread: "msg_2", text: "To the reply" });
  assert.equal(third.thread_id, "msg_1");
  const later = await app.schedule({ thread: "msg_3", text: "Later", send_at: after(9) });
  assert.equal(later.thread_id, "msg_1");
  const whole = await app.good("GET", "/messages/msg_1/thread");
  assert.deepEqual(
    whole.replies?.map((one) => one.id),
    ["msg_2", "msg_3"],
  );
  assert.deepEqual(
    whole.replies.map((one) => one.replies),
    [0, 0],
  );
  assert.equal(whole.first?.replies, 2);
  for (const id of ["msg_2", "msg_3"]) {
    assert.deepEqual(await app.good("GET", `/messages/${id}/thread`), whole);
  }
});

test("rule_14: a message has a place or a thread, never both or neither", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "First" });
  const places: Record<string, string>[] = [
    {},
    { to: "ch_1", thread: "msg_1" },
    { to: "", thread: "" },
  ];
  for (const place of places) {
    await unchanged(app, "malformed", "POST", "/messages", { ...place, text: "x" });
    const later = { ...place, text: "x", send_at: after(60) };
    await unchanged(app, "malformed", "POST", "/scheduled", later);
  }
  assert.equal((await app.send({ to: "", thread: "msg_1", text: "x" })).thread_id, "msg_1");
});

test("rule_15: also_in_conversation=true is only for a reply", async (context) => {
  const app = await started(context);
  const wrong = { to: "ch_1", text: "x", also_in_conversation: "true" };
  await unchanged(app, "malformed", "POST", "/messages", wrong);
  await unchanged(app, "malformed", "POST", "/scheduled", { ...wrong, send_at: after(60) });
});

test("rule_15: a reply in two places is one message", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "First" });
  const left = await app.send({ thread: "msg_1", text: "Left out" });
  assert.equal(left.also_in_conversation, false);
  const reply = await app.send({ thread: "msg_1", text: "Both", also_in_conversation: "true" });
  const path = `/messages/${reply.id}`;
  const fields = { text: "x", also_in_conversation: "false" };
  await unchanged(app, "malformed", "PATCH", path, fields);
  const edited = messageOf(await app.good("PATCH", path, { text: "Both, edited" }));
  assert.equal(edited.also_in_conversation, true);
  assert.deepEqual(await shown(app, reply.id), edited);
  const { messages } = await app.good("GET", "/conversations/ch_1/messages");
  assert.deepEqual(messages?.[0], edited);
  assert.equal((await app.all("messages", "/search", { q: "both" })).length, 1);
  await app.good("DELETE", path);
  assert.deepEqual(await listed(app), ["msg_1"]);
  assert.equal((await shown(app, "msg_1")).replies, 1);
});

test("rule_16: a deleted message is gone everywhere", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "Alone" });
  await app.good("DELETE", "/messages/msg_1");
  await unchanged(app, "not_found", "GET", "/messages/msg_1/thread");
  await unchanged(app, "not_found", "PATCH", "/messages/msg_1", { text: "x" });
  await unchanged(app, "not_found", "DELETE", "/messages/msg_1");
  await unchanged(app, "not_found", "POST", "/messages", { thread: "msg_1", text: "x" });
  const later = { thread: "msg_1", text: "x", send_at: after(60) };
  await unchanged(app, "not_found", "POST", "/scheduled", later);
  const heart = { emoji: "heart", reacted: "true" };
  await unchanged(app, "not_found", "POST", "/messages/msg_1/reactions", heart);
  assert.deepEqual(await listed(app), []);
  assert.deepEqual(await app.all("messages", "/search", { q: "alone" }), []);
});

test("rule_16: a deleted reply is in no count", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "First" });
  for (const seconds of [10, 20, 30]) {
    await app.forward(after(seconds));
    await app.send({ thread: "msg_1", text: "Reply" });
  }
  const counted = async () => {
    const { replies, last_reply_at } = await shown(app, "msg_1");
    return [replies, last_reply_at];
  };
  assert.deepEqual(await counted(), [3, after(30)]);
  await app.good("DELETE", "/messages/msg_2");
  assert.deepEqual(await counted(), [2, after(30)]);
  await app.good("DELETE", "/messages/msg_4");
  assert.deepEqual(await counted(), [1, after(20)]);
  await app.good("DELETE", "/messages/msg_3");
  assert.deepEqual(await counted(), [0, null]);
  await app.good("DELETE", "/messages/msg_1");
  assert.deepEqual(await listed(app), []);
});

test("rule_17: a first message with replies leaves an empty place", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "Secret @ben" });
  await app.forward(after(10));
  await app.good("PATCH", "/messages/msg_1", { text: "Secret @cara" });
  await app.happen("react", { person: BEN, message: "msg_1", emoji: "heart" });
  await heard(app, { thread: "msg_1" });
  const before = await shown(app, "msg_1");
  await app.forward(after(20));
  const gone = await app.good("DELETE", "/messages/msg_1");
  assert.deepEqual(gone, { ok: true });
  const empty = { ...before, text: "", mentions: [], reactions: [], deleted: true };
  assert.equal(empty.edited_at, after(10));
  const thread = await app.good("GET", "/messages/msg_2/thread");
  assert.deepEqual([thread.first, thread.replies?.length], [empty, 1]);
  assert.deepEqual((await app.good("GET", "/conversations/ch_1/messages")).messages, [empty]);
});

test("rule_17: a thread without its first message is read and replied to as before", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "First" });
  await heard(app, { thread: "msg_1" });
  await app.good("DELETE", "/messages/msg_1");
  for (const thread of ["msg_1", "msg_2"]) {
    const reply = await app.send({ thread, text: "More", also_in_conversation: "true" });
    assert.deepEqual([reply.thread_id, reply.deleted], ["msg_1", false]);
  }
  const { first, replies } = await app.good("GET", "/messages/msg_1/thread");
  assert.deepEqual([first?.replies, first?.deleted], [3, true]);
  assert.deepEqual(ids(replies ?? []), numbered("msg", 2, 4));
  assert.deepEqual(await listed(app), ["msg_4", "msg_3", "msg_1"]);
});

test("rule_18: an empty place can't be edited, deleted, reacted to or found", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "First" });
  await heard(app, { to: "ch_1", text: "First" });
  for (const thread of ["msg_1", "msg_2"]) await heard(app, { thread, text: "Reply" });
  await app.good("DELETE", "/messages/msg_1");
  await app.happen("delete", { message: "msg_2" });
  for (const path of ["/messages/msg_1", "/messages/msg_2"]) {
    await unchanged(app, "message_deleted", "PATCH", path, { text: "x" });
    await unchanged(app, "message_deleted", "DELETE", path);
    for (const reacted of ["true", "false"]) {
      const heart = { emoji: "heart", reacted };
      await unchanged(app, "message_deleted", "POST", `${path}/reactions`, heart);
    }
  }
  assert.deepEqual(await app.all("messages", "/search", { q: "first" }), []);
  const found = await app.all("messages", "/search", { q: "e", author: BEN });
  assert.deepEqual(ids(found), ["msg_4", "msg_3"]);
});

test("rule_18: an empty place goes with its last reply", async (context) => {
  const app = await started(context);
  await app.send({ to: "ch_1", text: "First" });
  await app.send({ thread: "msg_1", text: "Mine" });
  await heard(app, { thread: "msg_1" });
  await app.good("DELETE", "/messages/msg_1");
  await app.good("DELETE", "/messages/msg_2");
  assert.deepEqual(await listed(app), ["msg_1"]);
  assert.equal((await shown(app, "msg_1")).replies, 1);
  await app.happen("delete", { message: "msg_3" });
  assert.deepEqual(await listed(app), []);
  await unchanged(app, "not_found", "GET", "/messages/msg_1/thread");
  await unchanged(app, "not_found", "POST", "/messages", { thread: "msg_1", text: "x" });
  await unchanged(app, "not_found", "PATCH", "/messages/msg_1", { text: "x" });
  assert.deepEqual(await app.changes(), []);
});
