/** Finding mails: what matches, newest first, and pages that hold while the mailbox changes. */

import { createHmac } from "node:crypto";

import { Refused } from "./errors.ts";
import type { Mail, Mailbox, Thread } from "./mailbox.ts";
import type { Found, Person, Search } from "./shapes.ts";
import { byText, numberOf, plain, singleSpaced } from "./text.ts";

const PAGE = 25;
const PREVIEW = 100;

/** Signs the pages. It never changes, so a page given before a restart still works after it. */
const KEY = "pages of the mailbox";

/** Where a page ended: the last mail's date and number. */
type End = [string, number];

type Test = (mail: Mail, thread: Thread) => boolean;

const IN: Record<NonNullable<Search["in"]>, Test> = {
  inbox: (mail, { place }) => mail.state === "received" && place === "inbox",
  archive: (mail, { place }) => mail.state === "received" && place === "archive",
  sent: (mail, { place }) => ["sending", "sent"].includes(mail.state) && place !== "trash",
  drafts: (mail, { place }) => mail.state === "draft" && place !== "trash",
  trash: (_, { place }) => place === "trash",
};

function named(people: Person[], piece: string): boolean {
  return people.some(({ name, email }) => [name ?? "", email].some((one) => has(one, piece)));
}

function has(text: string, piece: string): boolean {
  return plain(text).includes(piece);
}

/** One test for each field asked for; a mail is found when it passes them all. */
function tests(box: Mailbox, asked: Search): Test[] {
  const { after, before } = asked;
  const found: Test[] = [
    asked.in === undefined
      ? (mail, { place }) => mail.state !== "draft" && place !== "trash"
      : IN[asked.in],
  ];
  if (asked.label !== undefined) {
    const label = box.label(asked.label.trim());
    found.push((_, { labels }) => labels.includes(label));
  }
  if (after !== undefined && before !== undefined && after >= before) {
    throw new Refused("bad_range", "after must be earlier than before");
  }
  if (after !== undefined) {
    found.push(({ date }) => date >= after);
  }
  if (before !== undefined) {
    found.push(({ date }) => date < before);
  }
  if (asked.unread !== undefined) {
    found.push(({ unread }) => unread === asked.unread);
  }
  if (asked.has_attachment !== undefined) {
    found.push(({ attachments }) => attachments.length > 0 === asked.has_attachment);
  }
  return [...found, ...pieces(asked)];
}

function pieces(asked: Search): Test[] {
  const found: Test[] = [];
  const { from, to, subject, text } = asked;
  if (from !== undefined) {
    const piece = plain(from);
    found.push((mail) => named([mail.from], piece));
  }
  if (to !== undefined) {
    const piece = plain(to);
    found.push((mail) => named([...mail.to, ...mail.cc], piece));
  }
  if (subject !== undefined) {
    const piece = plain(subject);
    found.push((mail) => has(mail.subject, piece));
  }
  if (text !== undefined) {
    const piece = plain(text);
    found.push((mail) => has(mail.text, piece));
  }
  return found;
}

/** The end of a page, signed together with the search it belongs to. */
function signed(end: string, asked: Search): string {
  const fields = JSON.stringify({ ...asked, page: undefined });
  const proof = createHmac("sha256", KEY).update(`${end}.${fields}`).digest("base64url");
  return `${end}.${proof}`;
}

function token(mail: Mail, asked: Search): string {
  const end: End = [mail.date, numberOf(mail.id)];
  return signed(Buffer.from(JSON.stringify(end)).toString("base64url"), asked);
}

/** Whether a mail comes after the page that ended with this token. */
function following(page: string, asked: Search): (mail: Mail) => boolean {
  const [end = ""] = page.split(".");
  if (page !== signed(end, asked)) {
    throw new Refused(
      "bad_page",
      "page must be the next_page of the same search; leave it out to start again",
    );
  }
  const [date, number] = JSON.parse(Buffer.from(end, "base64url").toString()) as End;
  return (mail) => mail.date < date || (mail.date === date && numberOf(mail.id) < number);
}

export function search(box: Mailbox, asked: Search): Found {
  const left = asked.page === undefined ? () => true : following(asked.page, asked);
  const wanted = tests(box, asked);
  const { mails, threads } = box.state;
  const found = Object.values(mails)
    .flatMap((mail) => {
      const thread = threads[mail.thread_id];
      return thread && left(mail) && wanted.every((test) => test(mail, thread))
        ? [{ mail, thread }]
        : [];
    })
    .toSorted(
      (a, b) => byText(b.mail.date, a.mail.date) || numberOf(b.mail.id) - numberOf(a.mail.id),
    );
  const shown = found.slice(0, PAGE);
  const last = shown.at(-1);
  return {
    mails: shown.map(({ mail, thread }) => line(mail, thread)),
    next_page: last && found.length > PAGE ? token(last.mail, asked) : null,
  };
}

function line(mail: Mail, thread: Thread): Found["mails"][number] {
  const { id, thread_id, state, from, to, subject, date, unread } = mail;
  return {
    ...{ id, thread_id, state, from, to, subject, date, unread },
    place: thread.place,
    labels: thread.labels,
    has_attachment: mail.attachments.length > 0,
    preview: Array.from(singleSpaced(mail.text)).slice(0, PREVIEW).join(""),
  };
}
