/** Rules 48 to 50, how characters are counted, every error and its place in the order. */

import assert from "node:assert/strict";
import { connect } from "node:net";
import { text } from "node:stream/consumers";
import test from "node:test";

import type { Found, Mail } from "../src/shapes.ts";
import { ANN, BEN, good, refused, started, type App, type Reply } from "./app.ts";
import { answer, at, changed, drafted, range, raw, replied, unchanged } from "./tools.ts";

const FILE = { name: "a.txt", type: "text/plain", text: "a" };
const MAIL = { to: [BEN], subject: "S", text: "T" };
const HOOK = { url: "http://127.0.0.1:9", secret: "s".repeat(16), events: ["mail.arrived"] };

const OPERATIONS: [string, string, number][] = [
  ["GET", "/mails", 200],
  ["GET", "/threads/{id}", 200],
  ["PATCH", "/threads/{id}", 200],
  ["POST", "/mails", 201],
  ["POST", "/mails/{id}/reply", 201],
  ["POST", "/mails/{id}/undo", 200],
  ["POST", "/drafts", 201],
  ["PATCH", "/drafts/{id}", 200],
  ["DELETE", "/drafts/{id}", 204],
  ["POST", "/drafts/{id}/send", 200],
  ["GET", "/labels", 200],
  ["POST", "/labels", 201],
  ["GET", "/attachments/{id}", 200],
  ["POST", "/webhooks", 201],
  ["DELETE", "/webhooks/{id}", 204],
];

/** Mail 1 arrived, mail 2 is a draft to send, mail 3 was sent, mail 4 is sending. */
async function filled(app: App): Promise<void> {
  await app.arrive({ attachments: [FILE] });
  await drafted(app, MAIL);
  await app.send();
  await app.time(at(60));
  await app.send();
}

test("the_api_file_has_the_operations_and_answers_of_the_table", async (t) => {
  const app = await started(t);
  const { paths } = good(await app.call("GET", "/openapi.json")) as {
    paths: Record<string, Record<string, { responses: Record<string, unknown> }>>;
  };
  const found = Object.entries(paths).flatMap(([path, methods]) =>
    Object.entries(methods).map(([method, { responses }]) =>
      [method.toUpperCase(), path, ...Object.keys(responses).filter((one) => one !== "4XX")].join(),
    ),
  );
  assert.deepEqual(found.sort(), OPERATIONS.map((one) => one.join()).sort());
});

test("each_call_answers_with_the_status_of_the_table", async (t) => {
  const app = await started(t);
  await filled(app);
  const statuses: [string, string, unknown, number][] = [
    ["GET", "/mails", undefined, 200],
    ["GET", "/threads/thr_1", undefined, 200],
    ["PATCH", "/threads/thr_1", { unread: false }, 200],
    ["POST", "/mails", MAIL, 201],
    ["POST", "/mails/msg_1/reply", { text: "T" }, 201],
    ["POST", "/mails/msg_4/undo", undefined, 200],
    ["POST", "/drafts", {}, 201],
    ["PATCH", "/drafts/msg_2", { text: "U" }, 200],
    ["POST", "/drafts/msg_2/send", undefined, 200],
    ["DELETE", "/drafts/msg_4", undefined, 204],
    ["GET", "/labels", undefined, 200],
    ["POST", "/labels", { name: "L" }, 201],
    ["GET", "/attachments/att_1", undefined, 200],
  ];
  for (const [method, path, body, status] of statuses) {
    assert.equal((await app.call(method, path, body)).status, status, `${method} ${path}`);
  }
});

test("an_emoji_counts_as_one_character_in_every_limit", async (t) => {
  const app = await started(t);
  const given: [string, (text: string) => object, number][] = [
    ["/labels", (name) => ({ name }), 40],
    ["/drafts", (subject) => ({ subject }), 200],
    ["/drafts", (text) => ({ text }), 20_000],
    ["/drafts", (name) => ({ attachments: [{ ...FILE, name }] }), 100],
  ];
  for (const [path, body, limit] of given) {
    const longest = "😀".repeat(limit);
    good(await app.call("POST", path, body(longest)));
    refused(await app.call("POST", path, body(`${longest}😀`)), 400, "malformed");
  }
  const to = (count: number): object => ({ to: [`${"😀".repeat(count)}@x`] });
  good(await app.call("POST", "/drafts", to(252)));
  refused(await app.call("POST", "/drafts", to(253)), 422, "bad_address");
  const hook = (more: object): Promise<Reply> =>
    app.call("POST", "/webhooks", { ...HOOK, ...more });
  for (const [count, status, code] of [
    [15, 400, "malformed"],
    [16, 422, "webhook_refused"],
    [100, 422, "webhook_refused"],
    [101, 400, "malformed"],
  ] as const) {
    refused(await hook({ secret: "😀".repeat(count) }), status, code);
  }
  const start = `${HOOK.url}/`;
  const url = (length: number): string => start + "😀".repeat(length - start.length);
  refused(await hook({ url: url(500) }), 422, "webhook_refused");
  refused(await hook({ url: url(501) }), 400, "malformed");
});

test("rule_48_a_refused_request_uses_no_number", async (t) => {
  const app = await started(t);
  await filled(app);
  const bad = { attachment_id: "att_99" };
  await unchanged(app, async () => {
    const mail = { ...MAIL, attachments: [FILE, bad] };
    refused(await app.call("POST", "/mails", mail), 422, "bad_attachment");
    const reply = { text: "", attachments: [FILE] };
    refused(await app.call("POST", "/mails/msg_1/reply", reply), 422, "incomplete");
    const change = { to: [ANN], text: "U", attachments: [FILE, bad] };
    refused(await app.call("PATCH", "/drafts/msg_2", change), 422, "bad_attachment");
  });
  const { id, thread_id, attachments } = await app.send({ attachments: [FILE] });
  assert.deepEqual([id, thread_id, attachments[0]?.id], ["msg_5", "thr_5", "att_2"]);
});

test("rule_49_an_unknown_field_is_refused_everywhere", async (t) => {
  const app = await started(t);
  await filled(app);
  const bodies: [string, string, object][] = [
    ["PATCH", "/threads/thr_1", { unread: false }],
    ["POST", "/mails", MAIL],
    ["POST", "/mails/msg_1/reply", { text: "T" }],
    ["POST", "/mails/msg_4/undo", {}],
    ["POST", "/drafts", {}],
    ["PATCH", "/drafts/msg_2", { text: "U" }],
    ["POST", "/drafts/msg_2/send", {}],
    ["POST", "/labels", { name: "L" }],
    ["POST", "/webhooks", HOOK],
  ];
  await unchanged(app, async () => {
    for (const [method, path, body] of bodies) {
      refused(await app.call(method, path, { ...body, bcc: [] }), 400, "malformed");
    }
    for (const [method, path, body] of [
      ...bodies.map(([method, path, body]) => [method, path, body] as const),
      ...["/mails", "/threads/thr_1", "/labels", "/attachments/att_1"].map(
        (path) => ["GET", path, undefined] as const,
      ),
      ["DELETE", "/drafts/msg_2", undefined] as const,
    ]) {
      const empty = body !== undefined && Object.keys(body).length === 0 && path !== "/drafts";
      const asked = await app.call(method, `${path}?colour=red`, empty ? undefined : body);
      refused(asked, 400, "malformed");
    }
    refused(await app.call("GET", "/mails?From=ben"), 400, "malformed");
  });
});

test("rule_49_an_unknown_field_is_refused_also_when_named_like_a_part_of_the_language", async (t) => {
  const app = await started(t);
  await unchanged(app, async () => {
    for (const name of ["constructor", "toString", "__proto__"]) {
      refused(await app.call("GET", `/labels?${name}=1`), 400, "malformed");
      refused(await app.call("GET", `/mails?${name}=1`), 400, "malformed");
      const body = `{"name": "New", "${name}": 1}`;
      refused(await answer(await raw(app, "POST", "/labels", body)), 400, "malformed");
    }
  });
});

test("rule_49_a_query_field_given_twice_and_an_empty_patch_are_refused", async (t) => {
  const app = await started(t);
  await filled(app);
  refused(await app.call("GET", "/mails?from=ben&from=ben"), 400, "malformed");
  refused(await app.call("GET", "/mails?in=inbox&from=a&in=sent"), 400, "malformed");
  refused(await app.call("PATCH", "/threads/thr_1", {}), 400, "malformed");
  refused(await app.call("PATCH", "/drafts/msg_2", {}), 400, "malformed");
});

test("rule_50_a_body_has_a_million_bytes_at_most", async (t) => {
  const app = await started(t);
  const mail = JSON.stringify({ ...MAIL, text: "é" });
  const padded = (size: number): string => mail + " ".repeat(size - Buffer.byteLength(mail));
  assert.equal((await raw(app, "POST", "/mails", padded(1_000_000))).status, 201);
  await unchanged(app, async () => {
    for (const size of [1_000_001, 3_000_000]) {
      const asked = await answer(await raw(app, "POST", "/mails", padded(size)));
      refused(asked, 400, "malformed");
    }
  });
});

test("malformed_for_a_body_that_is_no_json_object_or_has_the_wrong_kinds", async (t) => {
  const app = await started(t);
  await filled(app);
  await unchanged(app, async () => {
    for (const body of ["", "{", "to=ben", "[]", "null", '"a"', "1"]) {
      refused(await answer(await raw(app, "POST", "/mails", body)), 400, "malformed");
    }
    const letters = new Uint8Array([0x7b, 0x22, 0xff, 0x22, 0x3a, 0x31, 0x7d]);
    refused(await answer(await raw(app, "POST", "/mails", letters)), 400, "malformed");
    for (const more of [
      ...[{ to: BEN }, { to: [1] }, { to: null }, { to: [{ email: BEN }] }, { to: undefined }],
      ...[{ subject: undefined }, { subject: 1 }, { text: undefined }, { text: null }],
      ...[{ cc: "a@b" }, { attachments: FILE }, { attachments: ["att_1"] }],
    ]) {
      refused(await app.call("POST", "/mails", { ...MAIL, ...more }), 400, "malformed");
    }
    for (const body of [{}, { text: "T", all: "true" }, { text: "T", to: [BEN] }]) {
      refused(await app.call("POST", "/mails/msg_1/reply", body), 400, "malformed");
    }
    for (const body of [{ place: "spam" }, { unread: "false" }, { add_labels: "Work" }]) {
      refused(await app.call("PATCH", "/threads/thr_1", body), 400, "malformed");
    }
    refused(await app.call("POST", "/labels", {}), 400, "malformed");
  });
});

test("malformed_for_a_body_with_a_broken_letter_or_half_a_character", async (t) => {
  const app = await started(t);
  const draft = await drafted(app, MAIL);
  await unchanged(app, async () => {
    const latin = new Uint8Array(Buffer.from(JSON.stringify({ ...MAIL, text: "café" }), "latin1"));
    refused(await answer(await raw(app, "POST", "/mails", latin)), 400, "malformed");
    const half = "a\ud83d";
    for (const more of [
      ...[{ subject: half }, { text: half }, { to: [`${half}@x`] }],
      ...[{ attachments: [{ ...FILE, text: half }] }, { attachments: [{ ...FILE, name: half }] }],
    ]) {
      refused(await app.call("POST", "/mails", { ...MAIL, ...more }), 400, "malformed");
      refused(await app.call("PATCH", `/drafts/${draft.id}`, more), 400, "malformed");
    }
    refused(await app.call("POST", "/labels", { name: half }), 400, "malformed");
    refused(await app.happen("mail_arrives", { from: BEN, text: half }), 400, "malformed");
  });
  const whole = JSON.stringify({ ...MAIL, text: "X" }).replace("X", "\\ud83d\\ude00");
  const sent = (await answer(await raw(app, "POST", "/mails", whole))).body as Mail;
  assert.equal(sent.text, "😀");
});

test("malformed_for_a_query_with_a_broken_letter", async (t) => {
  const app = await started(t);
  const broken = await app.arrive({ text: "caf\ufffd 100%" });
  for (const query of ["text=caf%E9", "from=In%EAs", "label=%ED%A0%BD", "%E9=a"]) {
    refused(await app.call("GET", `/mails?${query}`), 400, "malformed");
  }
  for (const query of ["text=caf%EF%BF%BD", "text=caf%ef%bf%bd", "text=100%"]) {
    const { mails } = good(await app.call("GET", `/mails?${query}`)) as Found;
    assert.deepEqual(
      mails.map(({ id }) => id),
      [broken.id],
    );
  }
});

test("rule_50_a_query_with_a_broken_letter_beside_the_sign_for_one_is_malformed", async (t) => {
  const app = await started(t);
  refused(await app.call("GET", "/mails?text=%EF%BF%BD%FF"), 400, "malformed");
  refused(await app.call("GET", "/mails?text=%ef%bf%bd&from=%FF"), 400, "malformed");
  good(await app.call("GET", "/mails?text=%EF%BF%BD&from=%ef%bf%bd"));
});

test("headers_that_node_refuses_by_itself_get_the_one_error_shape_and_no_real_date", async (t) => {
  const app = await started(t);
  for (const headers of ["Connection: close", "Host: a\r\nExpect: something"]) {
    const socket = connect(Number(new URL(app.api).port), "127.0.0.1");
    socket.write(`GET /labels HTTP/1.1\r\n${headers}\r\n\r\n`);
    const [head = "", body = ""] = (await text(socket)).split("\r\n\r\n");
    assert.match(head, /^HTTP\/1\.1 400 /);
    assert.doesNotMatch(head, /^date:/im);
    const { error } = JSON.parse(body) as { error: { code: string } };
    assert.equal(error.code, "malformed");
  }
});

test("a_request_that_cant_be_read_gets_the_one_error_shape", async (t) => {
  const app = await started(t);
  for (const query of ["from=Inês", `text=${"a".repeat(20_000)}`]) {
    const socket = connect(Number(new URL(app["api"]).port), "127.0.0.1");
    socket.end(`GET /mails?${query} HTTP/1.1\r\nHost: x\r\n\r\n`);
    const [head = "", body = ""] = (await text(socket)).split("\r\n\r\n");
    assert.ok(head.startsWith("HTTP/1.1 400 "), head);
    assert.ok(head.includes(`Content-Length: ${String(Buffer.byteLength(body))}`), head);
    const read: unknown = JSON.parse(body);
    refused({ status: 400, headers: new Headers(), text: body, body: read }, 400, "malformed");
  }
  good(await app.call("GET", "/mails"));
});

test("malformed_for_a_body_nested_very_deeply", async (t) => {
  const app = await started(t);
  const deep = `{"to": ${"[".repeat(400_000)}${"]".repeat(400_000)}}`;
  refused(await answer(await raw(app, "POST", "/mails", deep)), 400, "malformed");
});

test("not_found_for_an_unknown_path_or_id", async (t) => {
  const app = await started(t);
  await filled(app);
  const ids = ["msg_9", "thr_9", "constructor", "__proto__", "msg_01", "MSG_1", "1", "%20"];
  await unchanged(app, async () => {
    for (const id of ids) {
      for (const [method, path, body] of [
        ["GET", `/threads/${id}`, undefined],
        ["PATCH", `/threads/${id}`, { unread: true }],
        ["POST", `/mails/${id}/reply`, { text: "T" }],
        ["POST", `/mails/${id}/undo`, undefined],
        ["PATCH", `/drafts/${id}`, { text: "T" }],
        ["DELETE", `/drafts/${id}`, undefined],
        ["POST", `/drafts/${id}/send`, undefined],
        ["GET", `/attachments/${id}`, undefined],
        ["DELETE", `/webhooks/${id}`, undefined],
      ] as const) {
        refused(await app.call(method, path, body), 404, "not_found");
      }
      refused(await app.call("POST", "/drafts", { in_reply_to: id }), 404, "not_found");
    }
    for (const path of ["/", "/mail", "/mails/msg_1", "/mails/msg_1/forward", "/reset", "/time"]) {
      refused(await app.call("GET", path), 404, "not_found");
    }
    assert.ok((await app.call("GET", "/threads/%zz")).status < 500);
  });
});

test("405_for_a_path_without_the_method", async (t) => {
  const app = await started(t);
  for (const [method, path] of [
    ["PUT", "/mails"],
    ["DELETE", "/mails"],
    ["DELETE", "/threads/thr_1"],
    ["GET", "/mails/msg_1/reply"],
    ["GET", "/mails/msg_1/undo"],
    ["GET", "/drafts"],
    ["GET", "/drafts/msg_1"],
    ["GET", "/drafts/msg_1/send"],
    ["DELETE", "/labels"],
    ["DELETE", "/attachments/att_1"],
    ["GET", "/webhooks"],
    ["GET", "/webhooks/1"],
  ] as const) {
    refused(await app.call(method, path), 405, "malformed");
    refused(await app.call(method, path, undefined, ""), 405, "malformed");
  }
});

test("the_first_error_in_the_order_wins", async (t) => {
  const app = await started(t);
  await filled(app);
  const trashed = await app.arrive();
  const inTrash = await drafted(app, { in_reply_to: trashed.id });
  await changed(app, trashed.thread_id, { place: "trash" });
  const badFile = { attachments: [{ attachment_id: "att_99" }] };
  const unknown = { bcc: [] };
  const cases: [string, string, unknown, number, string][] = [
    ["PATCH", "/drafts/msg_99", unknown, 400, "malformed"],
    ["POST", "/mails/msg_99/reply", {}, 400, "malformed"],
    ["GET", "/threads/thr_99?colour=red", undefined, 400, "malformed"],
    ["GET", "/mails?page=x&unread=maybe", undefined, 400, "malformed"],
    ["GET", "/mails?page=x&label=None", undefined, 400, "bad_page"],
    ["GET", `/mails?page=x&after=${at(1)}&before=${at(0)}`, undefined, 400, "bad_page"],
    ["POST", "/mails/msg_99/reply", { text: "", ...badFile }, 404, "not_found"],
    ["POST", "/drafts", { in_reply_to: "msg_99", ...badFile }, 404, "not_found"],
    ["PATCH", "/drafts/msg_99", { to: ["bad"] }, 404, "not_found"],
    ["PATCH", "/threads/thr_99", { add_labels: ["None"] }, 404, "not_found"],
    ["POST", `/mails/${inTrash.id}/reply`, { text: "" }, 409, "in_trash"],
    ["POST", "/drafts", { in_reply_to: inTrash.id, ...badFile }, 409, "in_trash"],
    ["PATCH", `/drafts/${inTrash.id}`, { to: ["bad"] }, 409, "in_trash"],
    ["POST", `/drafts/${inTrash.id}/send`, undefined, 409, "in_trash"],
    ["POST", "/mails/msg_2/reply", { text: "", ...badFile }, 409, "not_sent"],
    ["POST", "/drafts", { in_reply_to: "msg_4", ...badFile }, 409, "not_sent"],
    ["PATCH", "/drafts/msg_1", { to: ["bad"], ...badFile }, 409, "not_a_draft"],
    ["POST", "/mails", { to: ["bad"], subject: "", text: "", ...badFile }, 422, "bad_address"],
    ["POST", "/mails", { to: [], subject: "", text: "", ...badFile }, 422, "bad_attachment"],
    ["POST", "/mails", { to: [BEN, BEN], subject: "", text: "" }, 422, "bad_address"],
    ["POST", "/mails/msg_1/reply", { text: "", ...badFile }, 422, "bad_attachment"],
    ["PATCH", "/drafts/msg_2", { to: ["bad"], ...badFile }, 422, "bad_address"],
  ];
  await unchanged(app, async () => {
    for (const [method, path, body, status, code] of cases) {
      refused(await app.call(method, path, body), status, code);
      refused(await app.call(method, path, body, ""), 401, "not_signed_in");
    }
    refused(await app.call("GET", "/nowhere", undefined, ""), 404, "not_found");
    const bad = { from: "nobody", text: "T", in_reply_to: "msg_99" };
    refused(await app.happen("mail_arrives", bad), 404, "not_found");
    const early = { from: "nobody", text: "T", in_reply_to: "msg_2" };
    refused(await app.happen("mail_arrives", early), 409, "not_sent");
  });
});

test("requests_at_the_same_time_are_each_done_whole", async (t) => {
  const app = await started(t);
  const sent = await Promise.all(range(40).map(() => app.send({ attachments: [FILE, FILE] })));
  assert.equal(new Set(sent.map(({ id }) => id)).size, 40);
  assert.equal(new Set(sent.map(({ thread_id }) => thread_id)).size, 40);
  const files = sent.flatMap(({ attachments }) => attachments.map(({ id }) => id));
  assert.equal(new Set(files).size, 80);
  assert.equal((await app.found()).length, 40);
});

test("of_the_same_requests_at_the_same_time_one_succeeds", async (t) => {
  const app = await started(t);
  const draft = await drafted(app, MAIL);
  const twenty = async (method: string, path: string, body?: unknown): Promise<string[]> => {
    const answers = await Promise.all(range(20).map(() => app.call(method, path, body)));
    const codes = answers
      .filter(({ status }) => status >= 300)
      .map((one) => (one.body as { error: { code: string } }).error.code);
    assert.equal(codes.length, 19, `${method} ${path}`);
    return [...new Set(codes)];
  };
  assert.deepEqual(await twenty("POST", `/drafts/${draft.id}/send`), ["not_a_draft"]);
  assert.deepEqual(await twenty("POST", `/mails/${draft.id}/undo`), ["not_sent"]);
  assert.deepEqual(await twenty("DELETE", `/drafts/${draft.id}`), ["not_found"]);
  assert.deepEqual(await twenty("POST", "/labels", { name: "New" }), ["label_exists"]);
});

test("replies_and_arrivals_at_the_same_time_all_join_the_thread", async (t) => {
  const app = await started(t);
  const mail: Mail = await app.arrive();
  await Promise.all([
    ...range(15).map(() => replied(app, mail.id)),
    ...range(15).map(() => app.arrive({ in_reply_to: mail.id })),
  ]);
  assert.deepEqual(
    (await app.thread(mail.thread_id)).mails.map(({ id }) => id),
    range(31).map((one) => `msg_${String(one + 1)}`),
  );
});
