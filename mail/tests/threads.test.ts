/** Rules 20 to 34: threads, trash and labels. */

import assert from "node:assert/strict";
import test from "node:test";

import type { Labels } from "../src/shapes.ts";
import type { z } from "zod";
import { BEN, CARA, good, NOBODY, refused, started, type App, type Reply } from "./app.ts";
import {
  at,
  changed,
  drafted,
  MONTH,
  redrafted,
  replied,
  shown,
  undone,
  unchanged,
} from "./tools.ts";

const FILE = { name: "a.txt", type: "text/plain", text: "a" };

async function label(app: App, name: string): Promise<void> {
  const made = await app.call("POST", "/labels", { name });
  assert.equal(made.status, 201, made.text);
  assert.deepEqual(made.body, { name });
}

async function labels(app: App): Promise<[string, number][]> {
  const found = good(await app.call("GET", "/labels")) as z.infer<typeof Labels>;
  return found.labels.map(({ name, threads }) => [name, threads]);
}

test("rule_20_a_new_mail_starts_a_thread_in_the_archive", async (t) => {
  const app = await started(t);
  const one = await app.send({ subject: "Same" });
  const other = await app.send({ subject: "Same" });
  const draft = await drafted(app, { subject: "Same" });
  const arrived = await app.arrive({ subject: "Re: Same" });
  assert.deepEqual(
    [one, other, draft, arrived].map((mail) => mail.thread_id),
    ["thr_1", "thr_2", "thr_3", "thr_4"],
  );
  assert.deepEqual(await app.thread("thr_1"), {
    ...{ id: "thr_1", subject: "Same", place: "archive", labels: [], unread: false },
    ...{ deleted_at: null, mails: [one] },
  });
  assert.equal((await app.thread("thr_3")).place, "archive");
  assert.equal((await app.thread("thr_4")).place, "inbox");
});

test("rule_21_and_22_only_an_answer_joins_a_thread", async (t) => {
  const app = await started(t);
  const mail = await app.arrive();
  const reply = await replied(app, mail.id);
  const draft = await drafted(app, { in_reply_to: mail.id });
  const answer = await app.arrive({ in_reply_to: mail.id, subject: "Something else" });
  const apart = await app.arrive({ subject: "Re: Lunch" });
  assert.deepEqual(
    (await app.thread(mail.thread_id)).mails.map(({ id }) => id),
    [mail.id, reply.id, draft.id, answer.id],
  );
  assert.equal(answer.in_reply_to, mail.id);
  assert.notEqual(apart.thread_id, mail.thread_id);
});

test("rule_23_an_arriving_mail_brings_its_thread_to_the_inbox", async (t) => {
  const app = await started(t);
  const mail = await app.arrive();
  assert.deepEqual([mail.state, mail.unread, mail.date], ["received", true, at(0)]);
  for (const place of ["inbox", "archive", "trash"]) {
    await changed(app, mail.thread_id, { place, unread: false, add_labels: ["Home"] });
    const next = await app.arrive({ in_reply_to: mail.id });
    const thread = await app.thread(mail.thread_id);
    assert.deepEqual([thread.place, thread.deleted_at, thread.unread], ["inbox", null, true]);
    assert.deepEqual(thread.labels, ["Home"]);
    assert.deepEqual(
      thread.mails.filter(({ unread }) => unread).map(({ id }) => id),
      [next.id],
    );
  }
  await app.time(at(MONTH + 5));
  assert.equal((await app.thread(mail.thread_id)).mails.length, 4);
});

test("rule_24_reading_changes_nothing", async (t) => {
  const app = await started(t);
  const mail = await app.arrive({ attachments: [FILE] });
  await unchanged(app, async () => {
    await app.thread(mail.thread_id);
    await app.found();
    good(await app.call("GET", `/attachments/${mail.attachments[0]?.id ?? ""}`));
  });
  assert.ok((await shown(app, mail)).unread);
});

test("rule_24_marking_a_thread_as_read_and_unread", async (t) => {
  const app = await started(t);
  const first = await app.arrive();
  await app.arrive({ in_reply_to: first.id });
  await app.time(at(1));
  await app.arrive({ in_reply_to: first.id });
  await app.arrive({ in_reply_to: first.id });
  await app.time(at(2));
  await replied(app, first.id);
  await drafted(app, { in_reply_to: first.id });
  const marks = async (unread: boolean): Promise<boolean[]> =>
    (await changed(app, first.thread_id, { unread })).mails.map((mail) => mail.unread);
  assert.deepEqual(await marks(true), [true, true, true, true, false, false]);
  assert.deepEqual(await marks(false), [false, false, false, false, false, false]);
  assert.equal((await app.thread(first.thread_id)).unread, false);
  assert.deepEqual(await marks(true), [false, false, false, true, false, false]);
  assert.equal((await app.thread(first.thread_id)).unread, true);
});

test("rule_24_a_thread_without_a_received_mail_is_never_unread", async (t) => {
  const app = await started(t);
  const mail = await app.send();
  await unchanged(app, async () => {
    assert.equal((await changed(app, mail.thread_id, { unread: true })).unread, false);
  });
});

test("rule_24_a_bounce_can_be_marked_as_unread", async (t) => {
  const app = await started(t);
  const mail = await app.send({ to: [NOBODY] });
  await app.time(at(120));
  await changed(app, mail.thread_id, { unread: false });
  const thread = await changed(app, mail.thread_id, { unread: true });
  assert.deepEqual(
    thread.mails.map(({ unread }) => unread),
    [false, true],
  );
});

test("rule_25_a_thread_is_gone_with_its_last_mail", async (t) => {
  const app = await started(t);
  const draft = await drafted(app);
  const sent = await app.send();
  await undone(app, sent.id);
  for (const one of [draft, sent]) {
    assert.equal((await app.call("DELETE", `/drafts/${one.id}`)).status, 204);
    refused(await app.call("GET", `/threads/${one.thread_id}`), 404, "not_found");
    refused(
      await app.call("PATCH", `/threads/${one.thread_id}`, { unread: true }),
      404,
      "not_found",
    );
  }
  const mail = await app.arrive();
  const answer = await drafted(app, { in_reply_to: mail.id });
  assert.equal((await app.call("DELETE", `/drafts/${answer.id}`)).status, 204);
  assert.deepEqual((await app.thread(mail.thread_id)).mails, [mail]);
});

test("a_thread_has_the_subject_of_its_lowest_number_and_lists_by_date_then_number", async (t) => {
  const app = await started(t);
  const draft = await drafted(app, { subject: "First", to: [BEN], text: "T" });
  assert.equal((await app.thread(draft.thread_id)).subject, "First");
  await redrafted(app, draft.id, { subject: "Changed" });
  assert.equal((await app.thread(draft.thread_id)).subject, "Changed");
  const mail = await app.arrive({ subject: "Ask" });
  const early = await drafted(app, { in_reply_to: mail.id });
  const late = await replied(app, mail.id);
  await app.time(at(10));
  await redrafted(app, early.id, { subject: "Later" });
  const thread = await app.thread(mail.thread_id);
  assert.deepEqual(
    [thread.subject, thread.mails.map(({ id }) => id)],
    ["Ask", [mail.id, late.id, early.id]],
  );
});

test("rule_26_the_trash_takes_the_whole_thread_and_only_in_trash_finds_it", async (t) => {
  const app = await started(t);
  const mail = await app.arrive({ attachments: [FILE] });
  const draft = await drafted(app, { in_reply_to: mail.id });
  const reply = await replied(app, mail.id);
  const before = await app.thread(mail.thread_id);
  const thread = await changed(app, mail.thread_id, { place: "trash" });
  assert.deepEqual(thread, { ...before, place: "trash", deleted_at: at(MONTH) });
  assert.deepEqual(await app.thread(mail.thread_id), thread);
  const file = await app.call("GET", `/attachments/${mail.attachments[0]?.id ?? ""}`);
  assert.deepEqual([file.status, file.text], [200, "a"]);
  assert.deepEqual(await app.found({ in: "trash" }), [reply.id, draft.id, mail.id]);
  for (const search of [{}, { in: "inbox" }, { in: "archive" }, { in: "sent" }, { in: "drafts" }]) {
    assert.deepEqual(await app.found(search), []);
  }
});

test("rule_27_a_thread_goes_for_good_after_30_days_to_the_second", async (t) => {
  const app = await started(t);
  const mail = await app.arrive({ attachments: [FILE] });
  const file = `/attachments/${mail.attachments[0]?.id ?? ""}`;
  await app.time(at(7));
  await changed(app, mail.thread_id, { place: "trash" });
  await app.time(at(1000));
  await unchanged(app, () => changed(app, mail.thread_id, { place: "trash" }));
  await app.time(at(MONTH + 6));
  assert.equal((await app.thread(mail.thread_id)).deleted_at, at(MONTH + 7));
  good(await app.call("GET", file));
  await app.time(at(MONTH + 7));
  refused(await app.call("GET", `/threads/${mail.thread_id}`), 404, "not_found");
  refused(await app.call("GET", file), 404, "not_found");
  refused(await app.call("POST", `/mails/${mail.id}/reply`, { text: "T" }), 404, "not_found");
  assert.deepEqual(await app.found({ in: "trash" }), []);
  assert.deepEqual(await app.changes(), []);
  assert.equal((await app.arrive()).id, "msg_2", "a number is not used again");
});

test("rule_27_and_28_a_thread_taken_out_stays_and_a_second_stay_counts_anew", async (t) => {
  const app = await started(t);
  const mail = await app.arrive();
  const draft = await drafted(app, { in_reply_to: mail.id });
  const { thread_id: id } = mail;
  const before = await app.thread(id);
  for (const place of ["inbox", "archive"] as const) {
    await changed(app, id, { place: "trash" });
    assert.deepEqual(await changed(app, id, { place }), { ...before, place, deleted_at: null });
  }
  await app.time(at(100));
  assert.equal((await changed(app, id, { place: "trash" })).deleted_at, at(MONTH + 100));
  await app.time(at(MONTH));
  await changed(app, id, { place: "inbox" });
  await app.time(at(3 * MONTH));
  assert.deepEqual((await app.thread(id)).mails, [mail, draft]);
});

test("rule_29_what_can_and_cant_be_done_in_the_trash", async (t) => {
  const app = await started(t);
  const mail = await app.arrive();
  const draft = await drafted(app, { in_reply_to: mail.id, text: "T" });
  const reply = await replied(app, mail.id);
  await changed(app, mail.thread_id, { place: "trash" });
  await unchanged(app, async () => {
    const path = `/drafts/${draft.id}`;
    refused(await app.call("PATCH", path, { text: "U" }), 409, "in_trash");
    refused(await app.call("POST", `${path}/send`), 409, "in_trash");
  });
  const marked = await changed(app, mail.thread_id, { add_labels: ["Work"], unread: false });
  assert.deepEqual([marked.labels, marked.unread, marked.place], [["Work"], false, "trash"]);
  const back = await undone(app, reply.id);
  assert.equal(back.state, "draft");
  assert.equal((await app.thread(mail.thread_id)).place, "trash");
  refused(await app.call("POST", `/drafts/${reply.id}/send`), 409, "in_trash");
  assert.equal((await app.call("DELETE", `/drafts/${draft.id}`)).status, 204);
  assert.equal((await app.call("DELETE", `/drafts/${reply.id}`)).status, 204);
  assert.deepEqual((await app.thread(mail.thread_id)).mails, [{ ...mail, unread: false }]);
});

test("rule_30_a_mail_still_goes_out_from_the_trash", async (t) => {
  const app = await started(t);
  const mail = await app.send();
  await changed(app, mail.thread_id, { place: "trash" });
  await app.time(at(60));
  assert.equal((await shown(app, mail)).state, "sent");
  refused(await app.call("POST", `/mails/${mail.id}/undo`), 409, "too_late");
  assert.equal((await app.thread(mail.thread_id)).place, "trash");
});

test("rule_31_which_names_a_label_may_have", async (t) => {
  const app = await started(t);
  for (const name of ["a", "b".repeat(40), "Two  words / more", "42"]) {
    await label(app, name);
  }
  for (const name of ["", " ", " a", "a ", "a\nb", "a\tb", "a\0b", "c".repeat(41)]) {
    await unchanged(app, async () => {
      refused(await app.call("POST", "/labels", { name }), 400, "malformed");
    });
  }
});

test("rule_31_capitals_make_the_same_label_but_accents_do_not", async (t) => {
  const app = await started(t);
  await label(app, "Café");
  for (const name of ["café", "CAFÉ", "Café", "WORK"]) {
    refused(await app.call("POST", "/labels", { name }), 409, "label_exists");
  }
  await label(app, "Cafe");
  const { thread_id: id } = await app.arrive();
  assert.deepEqual((await changed(app, id, { add_labels: ["CAFÉ", "wORK"] })).labels, [
    "Café",
    "Work",
  ]);
  assert.deepEqual((await changed(app, id, { remove_labels: ["cafÉ"] })).labels, ["Work"]);
});

test("rule_31_a_label_may_be_called_like_a_part_of_the_language", async (t) => {
  const app = await started(t);
  const { thread_id: id } = await app.arrive();
  for (const name of ["constructor", "toString", "__proto__"]) {
    refused(
      await app.call("PATCH", `/threads/${id}`, { add_labels: [name] }),
      422,
      "unknown_label",
    );
    await label(app, name);
    assert.ok((await changed(app, id, { add_labels: [name] })).labels.includes(name));
    assert.deepEqual(await app.found({ label: name }), ["msg_1"]);
    assert.ok((await labels(app)).some(([one, threads]) => one === name && threads === 1));
    assert.ok((await app.changes()).some((one) => one.kind === "label" && one.id === name));
  }
});

test("rule_32_a_label_holds_for_the_whole_thread_and_must_be_made_first", async (t) => {
  const app = await started(t);
  const mail = await app.arrive();
  const { thread_id: id } = mail;
  await unchanged(app, async () => {
    const given = { add_labels: ["Work", "New"], place: "archive", unread: false };
    refused(await app.call("PATCH", `/threads/${id}`, given), 422, "unknown_label");
  });
  await label(app, "New");
  await changed(app, id, { add_labels: ["New"] });
  const later = await app.arrive({ in_reply_to: mail.id });
  assert.deepEqual(await app.found({ label: "new" }), [later.id, mail.id]);
});

test("rule_33_adding_twice_and_removing_what_is_not_there_change_nothing", async (t) => {
  const app = await started(t);
  const { thread_id: id } = await app.arrive();
  const given = { add_labels: ["work", "Home", "WORK"] };
  assert.deepEqual((await changed(app, id, given)).labels, ["Home", "Work"]);
  await unchanged(app, () => changed(app, id, given));
  assert.deepEqual((await changed(app, id, { remove_labels: ["home", "Home"] })).labels, ["Work"]);
  await unchanged(app, () => changed(app, id, { remove_labels: ["Home"] }));
  const swapped = { add_labels: ["Home"], remove_labels: ["Work"] };
  assert.deepEqual((await changed(app, id, swapped)).labels, ["Home"]);
  await unchanged(app, async () => {
    for (const remove of ["Work", "wORK"]) {
      const both = { add_labels: ["Work"], remove_labels: [remove] };
      refused(await app.call("PATCH", `/threads/${id}`, both), 400, "malformed");
    }
  });
});

test("rule_34_the_labels_are_in_order_and_count_threads_outside_the_trash", async (t) => {
  const app = await started(t);
  for (const name of ["zoo", "apple", "Banana", "HOMES", "cherry"]) {
    await label(app, name);
  }
  const inbox = await app.arrive({ from: CARA });
  await app.arrive({ in_reply_to: inbox.id });
  const archive = await app.arrive();
  const trash = await app.arrive();
  for (const [{ thread_id }, place] of [
    [inbox, "inbox"],
    [archive, "archive"],
    [trash, "trash"],
  ] as const) {
    const thread = await changed(app, thread_id, { place, add_labels: ["zoo", "Home", "Banana"] });
    assert.deepEqual(thread.labels, ["Banana", "Home", "zoo"]);
  }
  const counts = (count: number): [string, number][] => [
    ...([
      ["apple", 0],
      ["Banana", count],
      ["cherry", 0],
      ["Home", count],
    ] as [string, number][]),
    ...([
      ["HOMES", 0],
      ["Work", 0],
      ["zoo", count],
    ] as [string, number][]),
  ];
  assert.deepEqual(await labels(app), counts(2));
  await changed(app, trash.thread_id, { place: "archive" });
  assert.deepEqual(await labels(app), counts(3));
});

test("rule_29_a_mail_in_the_trash_that_is_no_draft_is_refused_as_in_trash", async (t) => {
  const app = await started(t);
  const { id, thread_id } = await app.arrive();
  const change = (): Promise<Reply> => app.call("PATCH", `/drafts/${id}`, { text: "U" });
  const send = (): Promise<Reply> => app.call("POST", `/drafts/${id}/send`);
  for (const act of [change, send]) {
    refused(await act(), 409, "not_a_draft");
  }
  await changed(app, thread_id, { place: "trash" });
  for (const act of [change, send]) {
    refused(await act(), 409, "in_trash");
  }
  refused(await app.call("DELETE", `/drafts/${id}`), 409, "not_a_draft");
});

test("rule_33_removing_a_label_never_made_is_refused", async (t) => {
  const app = await started(t);
  const { thread_id } = await app.arrive();
  await unchanged(app, async () => {
    const given = { remove_labels: ["Never"], unread: false };
    refused(await app.call("PATCH", `/threads/${thread_id}`, given), 422, "unknown_label");
  });
});

test("rule_34_labels_have_one_order_everywhere", async (t) => {
  const app = await started(t);
  const order = ["Eagle", "école", "Édition", "egg", "Éric", "Fox"];
  await app.reset({ labels: [] });
  for (const name of order.toReversed()) {
    await label(app, name);
  }
  const { thread_id } = await app.arrive();
  const thread = await changed(app, thread_id, { add_labels: ["Fox", "egg", "Éric", "Eagle"] });
  assert.deepEqual(thread.labels, ["Eagle", "egg", "Éric", "Fox"]);
  assert.deepEqual(
    (await labels(app)).map(([name]) => name),
    order,
  );
  const added = (await app.changes()).filter(({ kind }) => kind === "label");
  assert.deepEqual(
    added.map(({ id }) => id),
    order,
  );
});
