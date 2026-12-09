/** Thousands of random calls from fixed seeds, the app compared with the tests' own mailbox. */

import assert from "node:assert/strict";
import test from "node:test";

import { ANN, BEN, CARA, DEV, good, NOBODY, SMALL, started, type App, type Reply } from "./app.ts";
import { after, DAEMON, Model, number, type Kept, type Place, type Written } from "./model.ts";
import { MONTH, range } from "./tools.ts";

const EMAILS = [ANN, BEN, CARA, DEV, NOBODY, "other@test.example", "bad"];
const SUBJECTS = ["", "Plan", "Re: Plan", "RE:Plan", "Órder", " "];
const TEXTS = ["", "Hello  there", "an\nÓrder", " \n", "hello", "Plan"];
const STEPS = [...range(8).map(() => 0), 1, 1, 30, 59, 60, 61, 119, 120, 5000, MONTH - 60, MONTH];

/** Numbers that look random and are the same for the same seed. */
class Dice {
  private state: number;

  constructor(seed: number) {
    this.state = seed;
  }

  below(count: number): number {
    this.state = (Math.imul(this.state, 1_664_525) + 1_013_904_223) >>> 0;
    return Math.floor((this.state / 2 ** 32) * count);
  }

  one<Item>(items: readonly Item[]): Item {
    const item = items[this.below(items.length)];
    if (item === undefined) {
      throw new Error("nothing to choose from");
    }
    return item;
  }

  some<Item>(items: readonly Item[], most: number): Item[] {
    return range(this.below(most + 1)).map(() => this.one(items));
  }

  /** The value most of the time, or else nothing. */
  maybe<Item extends object>(item: Item): Partial<Item> {
    return this.below(3) > 0 ? item : {};
  }
}

interface Step {
  method: string;
  path: string;
  body?: object;
  expect: (model: Model) => string | null;
}

/** Some addresses, each once and all good, except now and then. */
function people(dice: Dice, most: number, without: string[] = []): string[] {
  const some = dice.some(EMAILS, most);
  return dice.below(8) === 0
    ? some
    : [...new Set(some)].filter((email) => email !== "bad" && !without.includes(email));
}

function files(dice: Dice, model: Model): NonNullable<Written["files"]> {
  if (dice.below(3) > 0) {
    return [];
  }
  const known = ["att_999", ...range(4).flatMap(() => [...model.files.keys()])];
  return range(1 + dice.below(2)).map(() =>
    dice.below(2) === 0 ? { text: "file" } : { attachment_id: dice.one(known) },
  );
}

function sent({ files: given, ...rest }: Written): object {
  const attachments = (given ?? []).map((file) =>
    "text" in file ? { name: "a.txt", type: "text/plain", ...file } : file,
  );
  return given ? { ...rest, attachments } : rest;
}

/** A new mail from outside goes to the test controls; its path says so. */
const HAPPEN = "/happen";

function next(dice: Dice, model: Model): Step {
  const recent = [...model.mails.keys()].slice(-12);
  const drafts = [...model.mails.values()].filter(({ state }) => state === "draft");
  const id = dice.one([...recent, ...recent, ...recent, ...recent, "msg_999"]);
  const draft =
    dice.below(5) === 0
      ? id
      : dice.one(drafts.length > 0 ? drafts.map((one) => one.id) : recent.concat("msg_999"));
  const thread = dice.one([...[...model.threads.keys()].slice(-12), "thr_999"]);
  const given = files(dice, model);
  const to = people(dice, 4);
  const cc = people(dice, 2, to);
  const subject = dice.one(SUBJECTS);
  const text = dice.one(TEXTS);
  const all = dice.below(2) === 0;
  switch (dice.below(12)) {
    case 0:
    case 1: {
      const mail = { to, cc, subject: subject || "Plan", text: text || "Hello", files: given };
      return { method: "POST", path: "/mails", body: sent(mail), expect: (one) => one.send(mail) };
    }
    case 2:
    case 3:
      return {
        ...{ method: "POST", path: `/mails/${id}/reply`, body: sent({ text, all, files: given }) },
        expect: (one) => one.reply(id, text, all, given),
      };
    case 4: {
      const mail = dice.below(2)
        ? { in_reply_to: id, all, text, files: given }
        : { ...dice.maybe({ to }), ...dice.maybe({ cc }), ...dice.maybe({ subject }), text };
      return {
        method: "POST",
        path: "/drafts",
        body: sent(mail),
        expect: (one) => one.draft(mail),
      };
    }
    case 5: {
      const some = { ...dice.maybe({ to }), ...dice.maybe({ subject }), ...dice.maybe({ text }) };
      const change = { ...some, ...dice.maybe({ files: given }), cc };
      return {
        ...{ method: "PATCH", path: `/drafts/${draft}`, body: sent(change) },
        expect: (one) => one.change(draft, change),
      };
    }
    case 6:
      return { method: "DELETE", path: `/drafts/${draft}`, expect: (one) => one.remove(draft) };
    case 7:
      return {
        ...{ method: "POST", path: `/drafts/${draft}/send` },
        expect: (one) => one.sendDraft(draft),
      };
    case 8:
      return { method: "POST", path: `/mails/${id}/undo`, expect: (one) => one.undo(id) };
    case 9: {
      const [add, drop] = dice.below(2) ? ["Home", "Work"] : ["Work", "Home"];
      const change = {
        ...dice.maybe({ place: dice.one(["inbox", "archive", "trash"] as const) }),
        ...dice.maybe({ unread: all }),
        ...dice.maybe({ add_labels: dice.below(9) === 0 ? ["None"] : [add] }),
        remove_labels: dice.below(2) ? [drop] : [],
      };
      return {
        ...{ method: "PATCH", path: `/threads/${thread}`, body: change },
        expect: (one) => one.mark(thread, change),
      };
    }
    default: {
      const from = dice.one([BEN, CARA, DEV, BEN, CARA, DEV, ANN, NOBODY]);
      const mail = {
        ...dice.maybe({ to: [ANN, ...to] }),
        ...(dice.below(3) === 0 && { reply_to: dice.one(EMAILS) }),
        ...dice.maybe({ subject }),
        ...(dice.below(2) === 0 && { in_reply_to: id }),
        ...{ cc, text, files: given },
      };
      return {
        ...{ method: "POST", path: HAPPEN },
        body: { name: "mail_arrives", from, ...sent(mail) },
        expect: (one) => one.arrive(from, mail),
      };
    }
  }
}

/** In the trash, RULES.md does not say which of two errors a mail that is no draft gets. */
function isUnclear({ method, path }: Step, model: Model): boolean {
  const mail = model.mails.get(path.split("/")[2] ?? "");
  const isDraftCall = path.startsWith("/drafts/") && method !== "DELETE";
  return isDraftCall && mail !== undefined && mail.state !== "draft" && model.isTrashed(mail);
}

async function doStep(app: App, { method, path, body }: Step): Promise<Reply> {
  return path === HAPPEN ? app.control(method, path, body) : app.call(method, path, body);
}

/** The records of a kind that the changes give, the start having none. */
async function records(app: App): Promise<Record<"mail" | "thread" | "attachment", object[]>> {
  const changes = await app.changes();
  assert.ok(changes.every(({ change, before }) => change === "added" && before === null));
  const of = (kind: string): object[] =>
    changes.filter((one) => one.kind === kind).map((one) => one.after ?? {});
  return { mail: of("mail"), thread: of("thread"), attachment: of("attachment") };
}

function byNumber<Item extends { id: string }>(items: Iterable<Item>): Item[] {
  return [...items].sort((one, other) => number(one.id) - number(other.id));
}

async function same(app: App, model: Model): Promise<void> {
  const found = await records(app);
  const mails = (found.mail as Kept[]).map((mail) => {
    const isBounce = mail.from.email === DAEMON;
    const named = model.mails.get(mail.id)?.text ?? "";
    return isBounce && mail.text.includes(named) ? { ...mail, text: named } : mail;
  });
  assert.deepEqual(mails, byNumber(model.mails.values()));
  assert.deepEqual(found.thread, byNumber<Place>(model.threads.values()));
  const files = (found.attachment as { id: string; content: string }[]).map(
    ({ id, content }) => [id, Buffer.from(content, "base64").toString()] as const,
  );
  assert.deepEqual(new Map(files), model.files);
}

function folded(text: string): string {
  const spaced = text.replaceAll("\n", " ").replaceAll("  ", " ");
  return spaced.toLowerCase().replaceAll("ó", "o").replaceAll("á", "a");
}

function holds(people: { name: string | null; email: string }[], piece: string): boolean {
  return people.some(
    ({ name, email }) => folded(name ?? "").includes(piece) || email.includes(piece),
  );
}

function matches(model: Model, mail: Kept, asked: Record<string, string>): boolean {
  const thread = model.threads.get(mail.thread_id);
  const place = thread?.place ?? "";
  const isOwn = mail.state === "sending" || mail.state === "sent";
  const where: Record<string, boolean> = {
    inbox: place === "inbox" && mail.state === "received",
    archive: place === "archive" && mail.state === "received",
    sent: place !== "trash" && isOwn,
    drafts: place !== "trash" && mail.state === "draft",
    trash: place === "trash",
    none: place !== "trash" && mail.state !== "draft",
  };
  const tests: Record<string, (value: string) => boolean> = {
    in: (value) => where[value] === true,
    from: (value) => holds([mail.from], value),
    to: (value) => holds([...mail.to, ...mail.cc], value),
    subject: (value) => folded(mail.subject).includes(value),
    text: (value) => folded(mail.text).includes(value),
    label: (value) => thread?.labels.includes(value) === true,
    has_attachment: (value) => String(mail.attachments.length > 0) === value,
    unread: (value) => String(mail.unread) === value,
    after: (value) => mail.date >= value,
    before: (value) => mail.date < value,
  };
  return Object.entries({ in: "none", ...asked }).every(
    ([field, value]) => tests[field]?.(value) === true,
  );
}

async function searched(app: App, model: Model, dice: Dice): Promise<void> {
  const fields = {
    ...{ from: ["ben", "ann", "cara lund", "daemon"], to: ["ben", "nobody", "ann", "dev r"] },
    ...{ subject: ["plan", "re:", "order", "undelivered"], text: ["hello there", "an order", "l"] },
    ...{ label: ["Home", "Work"], has_attachment: ["true", "false"], unread: ["true", "false"] },
    ...{ in: ["inbox", "archive", "sent", "drafts", "trash"], after: [after(model.now, -5000)] },
    before: [model.now, after(model.now, -60)],
  };
  const names = Object.keys(fields) as (keyof typeof fields)[];
  const asked: Record<string, string> = {};
  for (const name of dice.some(names, 3)) {
    asked[name] = dice.one(fields[name]);
  }
  const expected = [...model.mails.values()]
    .filter((mail) => matches(model, mail, asked))
    .sort((one, other) => model.newer(one, other))
    .map(({ id }) => id);
  assert.deepEqual(await app.found(asked), expected, JSON.stringify(asked));
}

async function threadShown(app: App, model: Model, dice: Dice): Promise<void> {
  const id = dice.one(["", ...model.threads.keys()]);
  if (id === "") {
    return;
  }
  const thread = await app.thread(id);
  const mails = model.ofThread(id);
  assert.equal(thread.subject, byNumber(mails)[0]?.subject);
  assert.equal(
    thread.unread,
    mails.some(({ unread }) => unread),
  );
  assert.deepEqual(
    thread.mails.map((mail) => mail.id),
    mails.sort((one, other) => model.newer(other, one)).map((mail) => mail.id),
  );
}

/** What must always hold, checked on the app's own data. */
async function alwaysHolds(app: App): Promise<void> {
  const { now } = good(await app.control("GET", "/health")) as { now: string };
  const found = await records(app);
  const mails = found.mail as Kept[];
  const threads = found.thread as Place[];
  const homes = new Set(mails.map((mail) => mail.thread_id));
  assert.deepEqual(homes, new Set(threads.map(({ id }) => id)));
  for (const mail of mails) {
    assert.equal(mail.state === "sending", mail.undo_until !== null);
    assert.ok(mail.undo_until === null || now < mail.undo_until);
    const bounces = mails.filter(
      (one) => one.in_reply_to === mail.id && one.from.name === "Mail Delivery",
    );
    assert.equal(bounces.length, mail.bounced.length);
  }
  for (const { place, deleted_at } of threads) {
    assert.equal(place === "trash", deleted_at !== null);
    assert.ok(deleted_at === null || now < deleted_at);
  }
}

/** One random action on the app and the model, and the time moved. Answers with its code. */
async function acted(app: App, model: Model, dice: Dice): Promise<string | null> {
  const step = next(dice, model);
  if (isUnclear(step, model)) {
    return "unclear";
  }
  const before = await app.changes();
  const answer = await doStep(app, step);
  const expected = step.expect(model);
  const told = `${step.method} ${step.path} ${JSON.stringify(step.body)} ${answer.text}`;
  const isRefused = answer.status >= 300;
  const code = isRefused ? (answer.body as { error: { code: string } }).error.code : null;
  assert.equal(code, expected, told);
  if (isRefused) {
    assert.deepEqual(await app.changes(), before, told);
  } else if (step.path.endsWith("/reply")) {
    const { to, cc } = answer.body as Kept;
    const reached = [...to, ...cc].map(({ email }) => email);
    assert.ok(!reached.includes(ANN) && new Set(reached).size === reached.length, told);
  }
  return code;
}

for (const seed of range(8)) {
  test(`random_actions_agree_with_the_model_from_seed_${String(seed)}`, async (t) => {
    const app = await started(t);
    const dice = new Dice(seed * 7919 + 1);
    const codes = new Map<string | null, number>();
    for (const round of range(6)) {
      await app.reset();
      const model = new Model();
      for (const count of range(100)) {
        const code = await acted(app, model, dice);
        codes.set(code, (codes.get(code) ?? 0) + 1);
        await same(app, model);
        // The last rounds let the mails pile up, so that a search has several pages.
        const step = dice.one(round < 3 ? STEPS : STEPS.slice(0, -2));
        model.forward(after(model.now, step));
        await app.time(model.now);
        await same(app, model);
        await alwaysHolds(app);
        if (count % 4 === 0) {
          await searched(app, model, dice);
          await threadShown(app, model, dice);
        }
      }
    }
    assert.ok((codes.get(null) ?? 0) > 200, JSON.stringify([...codes]));
    assert.ok(codes.size >= 9, JSON.stringify([...codes]));
  });
}

test("the_same_random_actions_give_the_same_data_with_the_time_in_one_step_or_many", async (t) => {
  const [one, other] = [await started(t), await started(t)];
  for (const seed of range(10)) {
    const dice = new Dice(seed + 100);
    const model = new Model();
    assert.equal(model.now, SMALL.now);
    await one.reset();
    await other.reset();
    for (const count of range(50)) {
      const step = next(dice, model);
      step.expect(model);
      const [first, second] = [await doStep(one, step), await doStep(other, step)];
      assert.deepEqual([first.status, first.body], [second.status, second.body]);
      const by = dice.one(STEPS);
      const start = model.now;
      model.forward(after(start, by));
      await one.time(model.now);
      for (const part of by > 200 ? [1, 59, 60, 61, 119, 120, by - 1, by] : range(by + 1)) {
        await other.time(after(start, part));
      }
      assert.deepEqual(
        await one.changes(),
        await other.changes(),
        `seed ${String(seed)}, ${String(count)}`,
      );
    }
  }
});
