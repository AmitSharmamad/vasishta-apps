/** Rules 35 to 43: drafts and attachments. */

import assert from "node:assert/strict";
import test from "node:test";

import type { Mail } from "../src/shapes.ts";
import { ANN, BEN, CARA, DEV, good, NOBODY, refused, started, type App } from "./app.ts";
import {
  at,
  changed,
  drafted,
  raw,
  range,
  reached,
  redrafted,
  replied,
  shown,
  unchanged,
} from "./tools.ts";

const LIMIT = 65_536;
const FILE = { name: "a.txt", type: "text/plain", text: "a" };

function base64(bytes: string | number[]): string {
  return (typeof bytes === "string" ? Buffer.from(bytes) : Buffer.from(bytes)).toString("base64");
}

async function bytes(app: App, id: string): Promise<Buffer> {
  const response = await raw(app, "GET", `/attachments/${id}`);
  assert.equal(response.status, 200);
  return Buffer.from(await response.arrayBuffer());
}

function ids({ attachments }: Mail): string[] {
  return attachments.map(({ id }) => id);
}

test("rule_35_a_draft_may_miss_anything", async (t) => {
  const app = await started(t);
  const made = await app.call("POST", "/drafts", {});
  assert.equal(made.status, 201);
  assert.deepEqual(made.body, {
    ...{ id: "msg_1", thread_id: "thr_1", state: "draft", from: { name: "Ann", email: ANN } },
    ...{ to: [], cc: [], reply_to: null, subject: "", text: "", date: at(0), unread: false },
    ...{ in_reply_to: null, attachments: [], undo_until: null, bounced: [] },
  });
});

test("rule_35_a_thread_may_have_several_drafts_and_every_field_changes", async (t) => {
  const app = await started(t);
  const mail = await app.arrive();
  const one = await drafted(app, { in_reply_to: mail.id });
  const other = await drafted(app, { in_reply_to: mail.id });
  const given = { subject: "New", text: "Text", attachments: [FILE] };
  const draft = await redrafted(app, one.id, { ...given, to: [CARA, ANN], cc: [DEV, NOBODY] });
  assert.deepEqual(reached(draft), [
    [CARA, ANN],
    [DEV, NOBODY],
  ]);
  assert.deepEqual([draft.subject, draft.text, draft.attachments.length], ["New", "Text", 1]);
  assert.deepEqual([draft.thread_id, draft.in_reply_to], [mail.thread_id, mail.id]);
  assert.deepEqual(await shown(app, other), other);
});

test("rule_35_only_a_draft_can_be_changed_deleted_or_sent", async (t) => {
  const app = await started(t);
  const sending = await app.send();
  const received = await app.arrive();
  const sent = await drafted(app, { to: [BEN], subject: "S", text: "T" });
  good(await app.call("POST", `/drafts/${sent.id}/send`));
  for (const time of [at(0), at(60)]) {
    await app.time(time);
    await unchanged(app, async () => {
      for (const { id } of [sending, received, sent]) {
        refused(await app.call("PATCH", `/drafts/${id}`, { text: "T" }), 409, "not_a_draft");
        refused(await app.call("DELETE", `/drafts/${id}`), 409, "not_a_draft");
        refused(await app.call("POST", `/drafts/${id}/send`), 409, "not_a_draft");
      }
    });
  }
});

test("rule_36_a_draft_of_a_reply_is_filled_in_once", async (t) => {
  const app = await started(t);
  const mail = await app.arrive({ to: [ANN, CARA], cc: [DEV] });
  const given = { in_reply_to: mail.id, all: true, text: "T", attachments: [FILE] };
  const draft = await drafted(app, given);
  assert.deepEqual(reached(draft), [[BEN, CARA], [DEV]]);
  assert.deepEqual(
    [draft.subject, draft.in_reply_to, draft.thread_id, draft.text, draft.attachments.length],
    ["Re: Lunch", mail.id, mail.thread_id, "T", 1],
  );
  assert.deepEqual(reached(await drafted(app, { in_reply_to: mail.id })), [[BEN], []]);
  const changed = await redrafted(app, draft.id, { to: [NOBODY], cc: [], subject: "Other" });
  assert.deepEqual([reached(changed), changed.subject], [[[NOBODY], []], "Other"]);
  const sent = good(await app.call("POST", `/drafts/${draft.id}/send`)) as Mail;
  assert.deepEqual([reached(sent), sent.thread_id], [[[NOBODY], []], mail.thread_id]);
});

test("rule_36_fields_that_do_not_go_together_are_malformed", async (t) => {
  const app = await started(t);
  const { id } = await app.arrive();
  const draft = await drafted(app);
  await unchanged(app, async () => {
    for (const given of [
      { in_reply_to: id, to: [BEN] },
      { in_reply_to: id, cc: [] },
      { in_reply_to: id, subject: "S" },
      { all: true },
      { all: false, to: [BEN] },
    ]) {
      refused(await app.call("POST", "/drafts", given), 400, "malformed");
    }
    for (const given of [{ all: true }, { in_reply_to: id }]) {
      refused(await app.call("PATCH", `/drafts/${draft.id}`, given), 400, "malformed");
    }
  });
});

test("rule_37_a_change_gives_the_whole_list_keeps_the_rest_and_sets_the_date", async (t) => {
  const app = await started(t);
  const given = { to: [BEN, CARA], cc: [DEV], subject: "S", text: "T", attachments: [FILE] };
  let draft = await drafted(app, given);
  const changes: [object, (string | string[])[]][] = [
    [{ to: [NOBODY] }, [[NOBODY], [DEV], "S", "T"]],
    [{ cc: [] }, [[NOBODY], [], "S", "T"]],
    [{ subject: "" }, [[NOBODY], [], "", "T"]],
    [{ text: "U" }, [[NOBODY], [], "", "U"]],
    [{ to: [] }, [[], [], "", "U"]],
    [{ to: [] }, [[], [], "", "U"]],
  ];
  for (const [step, [change, expected]] of changes.entries()) {
    await app.time(at(step + 1));
    const next = await redrafted(app, draft.id, change);
    assert.deepEqual([...reached(next), next.subject, next.text], expected);
    assert.deepEqual([next.date, next.attachments], [at(step + 1), draft.attachments]);
    draft = next;
  }
  assert.deepEqual((await redrafted(app, draft.id, { attachments: [] })).attachments, []);
});

test("rule_38_a_deleted_draft_is_gone_with_its_attachments", async (t) => {
  const app = await started(t);
  const draft = await drafted(app, { attachments: [FILE] });
  const gone = await app.call("DELETE", `/drafts/${draft.id}`);
  assert.deepEqual([gone.status, gone.text], [204, ""]);
  refused(await app.call("DELETE", `/drafts/${draft.id}`), 404, "not_found");
  refused(await app.call("POST", `/drafts/${draft.id}/send`), 404, "not_found");
  refused(await app.call("GET", `/attachments/${ids(draft)[0] ?? ""}`), 404, "not_found");
});

test("rule_39_a_mail_has_5_attachments_at_most", async (t) => {
  const app = await started(t);
  const five = range(5).map(() => FILE);
  assert.deepEqual(ids(await app.send({ attachments: five })), [
    ...["att_1", "att_2", "att_3", "att_4", "att_5"],
  ]);
  const { id } = await app.arrive({ attachments: five });
  const draft = await drafted(app, { attachments: five });
  const attachments = [...five, FILE];
  await unchanged(app, async () => {
    const mail = { to: [BEN], subject: "S", text: "T", attachments };
    refused(await app.call("POST", "/mails", mail), 400, "malformed");
    const reply = { text: "T", attachments };
    refused(await app.call("POST", `/mails/${id}/reply`, reply), 400, "malformed");
    refused(await app.call("POST", "/drafts", { attachments }), 400, "malformed");
    refused(await app.call("PATCH", `/drafts/${draft.id}`, { attachments }), 400, "malformed");
  });
});

test("rule_39_the_smallest_and_the_largest_attachment", async (t) => {
  const app = await started(t);
  const pdf = `%PDF-${"a".repeat(LIMIT - 5)}`;
  const mail = await app.send({
    attachments: [
      { name: "1", type: "text/plain", text: "a" },
      { name: "2", type: "text/csv", text: "é".repeat(LIMIT / 2) },
      { name: "3", type: "application/pdf", content: base64(pdf) },
      { name: "4", type: "application/pdf", content: base64("%PDF-") },
      { name: "5", type: "text/csv", content: base64("a,b\r\n") },
    ],
  });
  assert.deepEqual(
    mail.attachments.map(({ size }) => size),
    [1, LIMIT, LIMIT, 5, 5],
  );
  assert.equal((await bytes(app, "att_3")).toString(), pdf);
  assert.equal((await bytes(app, "att_2")).toString(), "é".repeat(LIMIT / 2));
});

const BAD_FILES: [string, object][] = [
  ["empty text", { type: "text/plain", text: "" }],
  ["empty content", { type: "text/plain", content: "" }],
  ["text too large", { type: "text/plain", text: "a".repeat(LIMIT + 1) }],
  ["text too large in bytes", { type: "text/csv", text: `${"é".repeat(LIMIT / 2)}a` }],
  ["content too large", { type: "text/plain", content: base64("a".repeat(LIMIT + 1)) }],
  ["a pdf that is none", { type: "application/pdf", content: base64("%pdf-1.4") }],
  ["a pdf that starts later", { type: "application/pdf", content: base64(" %PDF-1.4") }],
  ["a cut pdf mark", { type: "application/pdf", content: base64("%PDF") }],
  ["text that is not UTF-8", { type: "text/plain", content: base64([0x61, 0xff]) }],
  ["text that ends inside a letter", { type: "text/csv", content: base64([0xc3]) }],
  ["base64 without its padding", { type: "text/plain", content: "YQ" }],
  ["base64 with too much padding", { type: "text/plain", content: "YWJj=" }],
  ["base64 with a line break", { type: "text/plain", content: "YWJj\nYWJj" }],
  ["base64 with a space", { type: "text/plain", content: "YWJj " }],
  ["base64 for web addresses", { type: "application/pdf", content: "JVBERi0-Pz8_" }],
  ["no base64 at all", { type: "text/plain", content: "!!!!" }],
];

for (const [name, given] of BAD_FILES) {
  test(`rule_39_and_40_bad_attachment_for_${name}`, async (t) => {
    const app = await started(t);
    const attachments = [FILE, { name: "a", ...given }];
    await unchanged(app, async () => {
      const mail = { to: [BEN], subject: "S", text: "T", attachments };
      refused(await app.call("POST", "/mails", mail), 422, "bad_attachment");
      refused(await app.call("POST", "/drafts", { attachments }), 422, "bad_attachment");
    });
  });
}

test("rule_40_an_attachment_is_given_in_one_of_three_ways_only", async (t) => {
  const app = await started(t);
  await app.arrive({ attachments: [FILE] });
  await unchanged(app, async () => {
    for (const given of [
      {},
      { name: "a", type: "text/plain" },
      { name: "a", text: "a" },
      { type: "text/plain", text: "a" },
      { name: "a", type: "text/plain", text: "a", content: "YQ==" },
      { name: "a", type: "application/pdf", text: "%PDF-" },
      { name: "a", type: "image/png", content: "YQ==" },
      { name: "a", type: "text/html", text: "a" },
      { attachment_id: "att_1", name: "b" },
      { ...FILE, attachment_id: "att_1" },
      { ...FILE, size: 1 },
    ]) {
      refused(await app.call("POST", "/drafts", { attachments: [given] }), 400, "malformed");
    }
    for (const id of ["att_2", "", "constructor", "msg_1"]) {
      const attachments = [{ attachment_id: id }];
      refused(await app.call("POST", "/drafts", { attachments }), 422, "bad_attachment");
    }
  });
});

test("rule_40_and_41_a_copy_has_its_own_id_and_outlives_the_first", async (t) => {
  const app = await started(t);
  const mail = await app.arrive({ attachments: [{ ...FILE, text: "Ünique" }] });
  await changed(app, mail.thread_id, { place: "trash" });
  const copy = { attachment_id: "att_1" };
  const draft = await drafted(app, { attachments: [copy, FILE, copy] });
  assert.deepEqual(draft.attachments, [
    { id: "att_2", name: "a.txt", type: "text/plain", size: 7 },
    { id: "att_3", name: "a.txt", type: "text/plain", size: 1 },
    { id: "att_4", name: "a.txt", type: "text/plain", size: 7 },
  ]);
  await app.time(at(30 * 24 * 3600));
  refused(await app.call("GET", "/attachments/att_1"), 404, "not_found");
  assert.equal((await bytes(app, "att_2")).toString(), "Ünique");
  const other = await app.call("POST", "/drafts", { attachments: [copy] });
  refused(other, 422, "bad_attachment");
});

test("rule_37_and_41_a_changed_list_gets_new_ids_also_for_what_it_keeps", async (t) => {
  const app = await started(t);
  const { id } = await drafted(app, { attachments: [FILE, { ...FILE, text: "bb" }] });
  const kept = { attachment_id: "att_2" };
  const draft = await redrafted(app, id, { attachments: [kept, kept] });
  assert.deepEqual(ids(draft), ["att_3", "att_4"]);
  assert.equal((await bytes(app, "att_3")).toString(), "bb");
  refused(await app.call("GET", "/attachments/att_1"), 404, "not_found");
  refused(await app.call("GET", "/attachments/att_2"), 404, "not_found");
});

test("rule_41_a_reply_and_an_arriving_mail_take_attachments_too", async (t) => {
  const app = await started(t);
  const mail = await app.arrive({ attachments: [FILE] });
  const reply = await replied(app, mail.id, { attachments: [{ attachment_id: "att_1" }] });
  const other = await app.arrive({ attachments: [{ attachment_id: "att_2" }, FILE] });
  assert.deepEqual([ids(reply), ids(other)], [["att_2"], ["att_3", "att_4"]]);
});

test("rule_42_the_name_of_an_attachment", async (t) => {
  const app = await started(t);
  const longest = "n".repeat(100);
  const draft = await drafted(app, {
    attachments: ["a", longest, longest].map((name) => ({ ...FILE, name })),
  });
  assert.deepEqual(
    draft.attachments.map(({ name }) => name),
    ["a", longest, longest],
  );
  for (const name of ["", `${longest}n`, "a/b", "a\\b", "a\nb", "a\0", "a\u007f"]) {
    const attachments = [{ ...FILE, name }];
    refused(await app.call("POST", "/drafts", { attachments }), 400, "malformed");
  }
});

/** The file name a browser would take from the header. */
function saved(header: string): string {
  const parts = header.split(";").map((part) => part.trim());
  const coded = parts.find((part) => part.toLowerCase().startsWith("filename*=utf-8''"));
  if (coded !== undefined) {
    return decodeURIComponent(coded.slice("filename*=utf-8''".length));
  }
  const simple = parts.find((part) => part.startsWith("filename=")) ?? "";
  return simple.slice("filename=".length).replaceAll('"', "");
}

test("rule_43_a_download_gives_the_bytes_the_type_and_the_name", async (t) => {
  const app = await started(t);
  const pdf = [...Buffer.from("%PDF-1.4\n"), 0, 0xff, 0xfe, 13, 10];
  const marked = "﻿a,ö\r\n";
  const draft = await drafted(app, {
    attachments: [
      { name: "a b.pdf", type: "application/pdf", content: base64(pdf) },
      { name: "Übersicht 日本 😀.csv", type: "text/csv", content: base64(marked) },
      { name: `it's "100%" (new)*.txt`, type: "text/plain", text: marked },
    ],
  });
  const expected = [Buffer.from(pdf), Buffer.from(marked), Buffer.from(marked)];
  for (const [one, { id, name, type, size }] of draft.attachments.entries()) {
    const response = await raw(app, "GET", `/attachments/${id}`);
    assert.equal(response.status, 200);
    const found = Buffer.from(await response.arrayBuffer());
    assert.deepEqual(found, expected[one]);
    assert.equal(size, found.length);
    assert.equal(response.headers.get("content-type")?.split(";")[0], type);
    assert.equal(saved(response.headers.get("content-disposition") ?? ""), name);
  }
});
