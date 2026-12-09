/** The inner parts on their own: addresses, replies, text, attachments, signatures, the data. */

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import fc from "fast-check";

import { address, recipients, replySubject } from "../src/addresses.ts";
import { file } from "../src/attachments.ts";
import { loaded } from "../src/data.ts";
import { Refused } from "../src/errors.ts";
import { Data, Moment, type Mail, type Person } from "../src/shapes.ts";
import { plain, singleSpaced } from "../src/text.ts";
import { signature } from "../src/webhooks.ts";

const USER = "me@x.example";

function people(...emails: string[]): Person[] {
  return emails.map((email) => ({ name: null, email }));
}

function mail(more: Partial<Mail>): Mail {
  return {
    ...{ id: "msg_1", thread_id: "thr_1", state: "received", from: { name: null, email: "a@x" } },
    ...{ to: people(USER), cc: [], reply_to: null, subject: "", text: "", date: "", unread: true },
    ...{ in_reply_to: null, attachments: [], undo_until: null, bounced: [] },
    ...more,
  };
}

function reached(one: Mail, all: boolean): string[][] {
  const { to, cc } = recipients(one, USER, all);
  return [to, cc].map((list) => list.map(({ email }) => email));
}

function refusedWith(code: string): (error: unknown) => boolean {
  return (error) => error instanceof Refused && error.code === code;
}

test("a reply reaches the reply-to address, and all keeps To and Cc apart", () => {
  const one = mail({ to: people("b@x", USER, "c@x"), cc: people("d@x", "b@x", USER) });
  assert.deepEqual(reached(one, false), [["a@x"], []]);
  assert.deepEqual(reached(one, true), [["a@x", "b@x", "c@x"], ["d@x"]]);
  const elsewhere = { ...one, reply_to: { name: null, email: "d@x" } };
  assert.deepEqual(reached(elsewhere, false), [["d@x"], []]);
  assert.deepEqual(reached(elsewhere, true), [["d@x", "b@x", "c@x"], []]);
  const own = mail({ state: "sent", to: people("b@x", USER), cc: people("c@x") });
  assert.deepEqual(reached(own, false), [["b@x"], []]);
  assert.deepEqual(reached(own, true), [["b@x"], ["c@x"]]);
});

test("no reply reaches the user or anybody twice", () => {
  const one = fc.constantFrom(USER, "a@x", "b@x", "c@x").map((email) => ({ name: null, email }));
  const list = fc.array(one, { maxLength: 6 });
  const replyTo = fc.option(one);
  const state = fc.constantFrom<Mail["state"]>("received", "sent");
  fc.assert(
    fc.property(list, list, replyTo, state, fc.boolean(), (to, cc, reply_to, state, all) => {
      const found = reached(mail({ to, cc, reply_to, state }), all).flat();
      assert.equal(new Set(found).size, found.length);
      assert.ok(!found.includes(USER));
    }),
  );
});

test("an address is an email alone", () => {
  assert.equal(address("Ann@Test.Example"), "ann@test.example");
  assert.equal(address(`${"a".repeat(252)}@b`).length, 254);
  const bad = ["", "a", "@b", "a@", "a@b@c", "a b@c", "A <a@b>", "a@b,c@d", "a@b\n", " a@b"];
  for (const text of [...bad, `${"a".repeat(253)}@b`]) {
    assert.throws(() => address(text), refusedWith("bad_address"), text);
  }
});

test("a subject gets one Re:", () => {
  assert.equal(replySubject("Plan"), "Re: Plan");
  assert.equal(replySubject("RE: Plan"), "RE: Plan");
  assert.equal(replySubject("Regards"), "Re: Regards");
});

test("text is compared without capitals, accents and extra spaces", () => {
  assert.equal(plain(" Inês\n\n  DUARTE "), "ines duarte");
  assert.equal(singleSpaced("\n a \t b\r\n"), "a b");
});

test("an attachment is checked against its type and size", () => {
  const pdf = Buffer.from("%PDF-1.4\n").toString("base64");
  assert.equal(file({ name: "a.pdf", type: "application/pdf", content: pdf }).size, 9);
  assert.equal(file({ name: "a", type: "text/plain", text: "é".repeat(32_768) }).size, 65_536);
  const bad = [
    { name: "a", type: "text/plain", text: "" },
    { name: "a", type: "text/plain", text: "a".repeat(65_537) },
    { name: "a", type: "text/plain", content: "/w==" },
    { name: "a", type: "text/plain", content: "YQ" },
    { name: "a", type: "application/pdf", content: "YQ==" },
  ] as const;
  for (const given of bad) {
    assert.throws(() => file(given), refusedWith("bad_attachment"));
  }
});

test("a time is read with its offset", () => {
  assert.equal(Moment.parse("2027-03-22T09:00:00+01:00"), "2027-03-22T08:00:00Z");
  for (const text of [
    "2027-03-22",
    "2027-03-22T09:00:00",
    "2027-02-30T09:00:00Z",
    "3000-01-01T00:00:00Z",
  ]) {
    assert.ok(!Moment.safeParse(text).success, text);
  }
});

test("the signature is the known HMAC-SHA256 of the body", () => {
  // The second test case of RFC 4231.
  const known = "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843";
  assert.equal(signature("Jefe", "what do ya want for nothing?"), `sha256=${known}`);
});

test("the starting data passes the rules", () => {
  const text = readFileSync(new URL("../data/mail.json", import.meta.url), "utf8");
  const { state, user } = loaded(Data.parse(JSON.parse(text)));
  assert.deepEqual([user, state.now], ["maya@halden.example", "2027-03-22T08:00:00Z"]);
  const mails = Object.values(state.mails);
  assert.equal(mails.filter((one) => one.state === "draft").length, 2);
  assert.ok(mails.length >= 300 && Object.keys(state.threads).length >= 150);
});

test("the tables of the test reports say what their mails say", () => {
  const text = readFileSync(new URL("../data/mail.json", import.meta.url), "utf8");
  const { state } = loaded(Data.parse(JSON.parse(text)));
  const reports = Object.values(state.mails).filter(({ subject }) =>
    subject.startsWith("Test report, week "),
  );
  assert.equal(reports.length, 10);
  // Failures outside import and search that the mail names: printing, the map view, the menu.
  const others: Record<string, number> = { "week 2": 5, "week 6": 4, "week 10": 3 };
  for (const { subject, text, attachments } of reports) {
    const { content = "" } = state.attachments[attachments[0] ?? ""] ?? {};
    const rows = Buffer.from(content, "base64").toString().trim().split("\n").slice(1);
    const cells = rows.map((row) => row.split(","));
    const sum = (column: number): number =>
      cells.reduce((total, row) => total + Number(row[column]), 0);
    assert.ok(text.includes(`Tests run: ${String(sum(1))}\n`), subject);
    assert.ok(text.includes(`Failed: ${String(sum(2))}\n`), subject);
    const other = Number(cells.find(([part]) => part === "other")?.[2]);
    assert.ok(other >= (others[subject.slice("Test report, ".length)] ?? 0), subject);
  }
});
