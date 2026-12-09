/** Random actions on the mailbox and its file, with what must always hold checked after each one. */

import assert from "node:assert/strict";
import test from "node:test";

import fc from "fast-check";

import { Refused } from "../src/errors.ts";
import type { Mailbox, State } from "../src/mailbox.ts";
import { search } from "../src/search.ts";
import { Data, type Found, type NewAttachment, type Search } from "../src/shapes.ts";
import { Store, type Change } from "../src/store.ts";
import { later } from "../src/times.ts";
import { ANN, BEN, CARA, NOBODY, SMALL } from "./app.ts";

type Act = (box: Mailbox) => void;

const email = fc.constantFrom(ANN, BEN, CARA, NOBODY, "not an address");
const emails = fc.array(email, { maxLength: 3 });
const id = fc.integer({ min: 1, max: 12 }).map((number) => `msg_${String(number)}`);
const thread = fc.integer({ min: 1, max: 8 }).map((number) => `thr_${String(number)}`);
const files = fc.constantFrom<NewAttachment[]>(
  [],
  [{ name: "a.txt", type: "text/plain", text: "a" }],
  [{ attachment_id: "att_1" }],
);
const place = fc.constantFrom("inbox" as const, "archive" as const, "trash" as const);
const word = fc.constantFrom("", "Hello");

const act: fc.Arbitrary<Act> = fc.oneof(
  fc.tuple(emails, emails, word, files).map(([to, cc, text, attachments]): Act => (box) => {
    box.send({ to, cc, subject: "S", text, attachments });
  }),
  fc.tuple(id, fc.boolean(), files).map(([one, all, attachments]): Act => (box) => {
    const { to, cc } = box.reply(one, { text: "T", all, attachments });
    const reached = [...to, ...cc].map((person) => person.email);
    assert.equal(new Set(reached).size, reached.length);
    assert.ok(!reached.includes(ANN));
  }),
  fc.tuple(id, fc.boolean()).map(([one, all]): Act => (box) => {
    box.draft({ in_reply_to: one, all, text: "", attachments: [] });
  }),
  fc.tuple(emails, word).map(([to, text]): Act => (box) => {
    box.draft({ to, text, subject: "D", attachments: [] });
  }),
  fc.tuple(id, emails, word, files).map(([one, to, text, attachments]): Act => (box) => {
    box.changeDraft(one, { to, text, attachments });
  }),
  id.map((one): Act => (box) => {
    box.deleteDraft(one);
  }),
  id.map((one): Act => (box) => {
    box.sendDraft(one);
  }),
  id.map((one): Act => (box) => {
    box.undo(one);
  }),
  fc.tuple(thread, place, fc.boolean()).map(([one, where, unread]): Act => (box) => {
    box.changeThread(one, { place: where, unread, add_labels: ["work"] });
  }),
  fc
    .tuple(fc.option(id, { nil: undefined }), emails, files)
    .map(([one, cc, attachments]): Act => (box) => {
      const answered = one === undefined ? {} : { in_reply_to: one };
      box.arrive({ from: BEN, cc, text: "A", attachments, ...answered });
    }),
);
const seconds = fc.constantFrom(0, 1, 59, 60, 61, 120, 1_000, 30 * 24 * 3600);
const steps = fc.array(fc.tuple(act, seconds), { maxLength: 25 });

function holds(state: State): void {
  const mails = Object.values(state.mails);
  const threads = Object.values(state.threads);
  assert.deepEqual(
    new Set(mails.map((mail) => mail.thread_id)),
    new Set(Object.keys(state.threads)),
  );
  for (const mail of mails) {
    assert.equal(mail.state === "sending", mail.undo_until !== null);
    assert.ok(mail.undo_until === null || state.now < mail.undo_until);
    const bounces = mails.filter(
      (one) => one.in_reply_to === mail.id && one.from.email === "mailer-daemon@localhost",
    );
    assert.equal(bounces.length, mail.bounced.length);
  }
  for (const { place, deleted_at } of threads) {
    assert.equal(place === "trash", deleted_at !== null);
    assert.ok(deleted_at === null || state.now < deleted_at);
  }
  const used = mails.flatMap((mail) => mail.attachments).toSorted();
  assert.deepEqual(used, Object.keys(state.attachments).toSorted());
}

function pages(box: Mailbox, asked: Search): string[] {
  const ids: string[] = [];
  let seen: Found = search(box, asked);
  ids.push(...seen.mails.map((mail) => mail.id));
  while (seen.next_page !== null) {
    seen = search(box, { ...asked, page: seen.next_page });
    ids.push(...seen.mails.map((mail) => mail.id));
  }
  return ids;
}

/** The records of one kind after the changes. */
function applied(before: object, changes: Change[], kind: string): object {
  const records = new Map<string, object>(Object.entries(before));
  for (const { id, after } of changes.filter((one) => one.kind === kind)) {
    if (after) {
      records.set(id, after);
    } else {
      records.delete(id);
    }
  }
  return Object.fromEntries(records);
}

function fresh(): Store {
  return new Store(":memory:", Data.parse(SMALL), () => undefined);
}

function now(store: Store): string {
  return store.read((box) => JSON.stringify(box.state));
}

/** The act done; a refused one must leave everything as it was. */
function attempt(store: Store, one: Act): void {
  const before = now(store);
  try {
    store.write(one);
  } catch (error) {
    assert.ok(error instanceof Refused, String(error));
    assert.equal(now(store), before);
  }
}

function forward(store: Store, by: number): void {
  store.write((box) => {
    box.forward(later(box.state.now, by));
  });
}

test("what must always hold holds after every action", () => {
  fc.assert(
    fc.property(steps, (given) => {
      const store = fresh();
      const first = JSON.parse(now(store)) as State;
      for (const [one, by] of given) {
        attempt(store, one);
        forward(store, by);
        store.read((box) => {
          holds(box.state);
          const changes = store.changes();
          assert.deepEqual(applied(first.mails, changes, "mail"), box.state.mails);
          assert.deepEqual(applied(first.threads, changes, "thread"), box.state.threads);
          assert.deepEqual(
            applied(first.attachments, changes, "attachment"),
            box.state.attachments,
          );
        });
      }
      store.close();
    }),
    { numRuns: 1000 },
  );
});

test("the same actions give the same data, with the time moved at once or in steps", () => {
  fc.assert(
    fc.property(steps, (given) => {
      const [one, other] = [fresh(), fresh()];
      for (const [act, by] of given) {
        attempt(one, act);
        attempt(other, act);
        forward(one, by);
        for (const part of by > 130 ? [1, 59, 1, 60, by - 121] : Array<number>(by).fill(1)) {
          forward(other, part);
        }
      }
      assert.equal(now(one), now(other));
      one.close();
      other.close();
    }),
    { numRuns: 200 },
  );
});

test("the pages give each mail once, newest first, while others come and go", () => {
  const store = fresh();
  const hello = { from: BEN, cc: [], text: "Hello", attachments: [] };
  for (let count = 0; count < 60; count += 1) {
    store.write((box) => box.arrive(hello));
    forward(store, count % 3);
  }
  const wanted = Array.from({ length: 60 }, (_, at) => `msg_${String(60 - at)}`);
  assert.deepEqual(
    store.read((box) => pages(box, { text: "hello" })),
    wanted,
  );
  const first = store.read((box) => search(box, { in: "inbox" }));
  store.write((box) => {
    box.arrive(hello);
    box.changeThread("thr_60", { place: "archive" });
    box.changeThread("thr_36", { place: "archive" });
  });
  const asked = { in: "inbox" as const, page: first.next_page ?? "" };
  assert.deepEqual(
    store.read((box) => search(box, asked)).mails.map((mail) => mail.id),
    wanted.slice(25, 50),
  );
  assert.throws(() => store.read((box) => search(box, { ...asked, in: "archive" })), Refused);
  store.close();
});
