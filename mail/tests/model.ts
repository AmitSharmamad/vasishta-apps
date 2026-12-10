/** A simple mailbox of the tests' own, written from RULES.md, to compare the app with. */

import type { Mail, Person, Thread } from "../src/shapes.ts";
import { SMALL } from "./app.ts";
import { MONTH } from "./tools.ts";

export interface Kept extends Omit<Mail, "attachments"> {
  attachments: string[];
}
export type Place = Omit<Thread, "subject" | "unread" | "mails">;

type File = { text: string } | { attachment_id: string };

export interface Written {
  to?: string[];
  cc?: string[];
  subject?: string;
  text?: string;
  files?: File[];
  in_reply_to?: string;
  all?: boolean;
}

export const DAEMON = "mailer-daemon@localhost";

export function number(id: string): number {
  return Number(id.slice(id.indexOf("_") + 1));
}

export function after(time: string, seconds: number): string {
  return `${new Date(Date.parse(time) + seconds * 1000).toISOString().slice(0, 19)}Z`;
}

/** The emails without the user, each at its first place. */
function single(to: string[], cc: string[]): [string[], string[]] {
  const seen = new Set([SMALL.user]);
  const first = (email: string): boolean => {
    const isNew = !seen.has(email);
    seen.add(email);
    return isNew;
  };
  return [to.filter(first), cc.filter(first)];
}

/** Each action answers with null, or with the code it is refused with. */
export class Model {
  now = SMALL.now;
  mails = new Map<string, Kept>();
  threads = new Map<string, Place>();
  files = new Map<string, string>();
  private readonly waiting = new Map<string, string>();
  private counts = { msg: 0, thr: 0, att: 0 };

  person(email: string): Person {
    const known = SMALL.people.find((one) => one.email === email);
    return { name: known?.name ?? null, email };
  }

  ofThread(id: string): Kept[] {
    return [...this.mails.values()].filter((mail) => mail.thread_id === id);
  }

  isTrashed(mail: Kept): boolean {
    return this.threads.get(mail.thread_id)?.place === "trash";
  }

  send(given: Written): string | null {
    return (
      this.wrongLists(given.to ?? [], given.cc ?? []) ??
      this.wrongFiles(given.files) ??
      this.missing(given.to ?? [], given.subject ?? "", given.text ?? "") ??
      this.go(this.write(given))
    );
  }

  reply(id: string, text: string, all: boolean, files: File[]): string | null {
    const wrong = this.wrongAnswer(id) ?? this.wrongFiles(files);
    if (wrong !== null) {
      return wrong;
    }
    const filled = this.answer(id, all);
    return (
      this.missing(filled.to, filled.subject, text) ??
      this.go(this.write({ ...filled, text, files }))
    );
  }

  draft(given: Written): string | null {
    if (given.in_reply_to === undefined) {
      const wrong = this.wrongLists(given.to ?? [], given.cc ?? []) ?? this.wrongFiles(given.files);
      if (wrong === null) {
        this.write(given);
      }
      return wrong;
    }
    const wrong = this.wrongAnswer(given.in_reply_to) ?? this.wrongFiles(given.files);
    if (wrong === null) {
      this.write({ ...given, ...this.answer(given.in_reply_to, given.all ?? false) });
    }
    return wrong;
  }

  change(id: string, given: Written): string | null {
    const mail = this.mails.get(id);
    if (!mail) {
      return "not_found";
    }
    const emails = (people: Person[]): string[] => people.map(({ email }) => email);
    const to = given.to ?? emails(mail.to);
    const cc = given.cc ?? emails(mail.cc);
    const wrong = this.wrongDraft(mail) ?? this.wrongLists(to, cc) ?? this.wrongFiles(given.files);
    if (wrong !== null) {
      return wrong;
    }
    mail.to = to.map((email) => this.person(email));
    mail.cc = cc.map((email) => this.person(email));
    mail.subject = given.subject ?? mail.subject;
    mail.text = given.text ?? mail.text;
    mail.date = this.now;
    if (given.files) {
      const old = mail.attachments;
      mail.attachments = this.store(given.files);
      old.forEach((one) => this.files.delete(one));
    }
    return null;
  }

  remove(id: string): string | null {
    const mail = this.mails.get(id);
    if (mail?.state !== "draft") {
      return mail ? "not_a_draft" : "not_found";
    }
    this.drop(mail);
    if (this.ofThread(mail.thread_id).length === 0) {
      this.threads.delete(mail.thread_id);
    }
    return null;
  }

  sendDraft(id: string): string | null {
    const mail = this.mails.get(id);
    if (!mail) {
      return "not_found";
    }
    const to = mail.to.map(({ email }) => email);
    return this.wrongDraft(mail) ?? this.missing(to, mail.subject, mail.text) ?? this.go(mail);
  }

  undo(id: string): string | null {
    const mail = this.mails.get(id);
    if (!mail) {
      return "not_found";
    }
    if (mail.state !== "sending") {
      return mail.state === "sent" ? "too_late" : "not_sent";
    }
    Object.assign(mail, { state: "draft", undo_until: null, date: this.now });
    return null;
  }

  mark(
    id: string,
    given: {
      place?: Place["place"];
      unread?: boolean;
      add_labels?: string[];
      remove_labels?: string[];
    },
  ): string | null {
    const thread = this.threads.get(id);
    if (!thread) {
      return "not_found";
    }
    const {
      place = thread.place,
      unread,
      add_labels: adds = [],
      remove_labels: drops = [],
    } = given;
    if (adds.some((name) => !SMALL.labels.includes(name))) {
      return "unknown_label";
    }
    if (place !== thread.place) {
      thread.place = place;
      thread.deleted_at = place === "trash" ? after(this.now, MONTH) : null;
    }
    const labels = new Set([...thread.labels, ...adds]);
    thread.labels = [...labels].filter((name) => !drops.includes(name)).sort();
    const received = this.ofThread(id).filter(({ state }) => state === "received");
    if (unread === false) {
      received.forEach((mail) => (mail.unread = false));
    }
    const newest = received.sort((one, other) => this.newer(one, other))[0];
    if (unread === true && newest) {
      newest.unread = true;
    }
    return null;
  }

  arrive(from: string, given: Written & { reply_to?: string }): string | null {
    const { to = [SMALL.user], cc = [], reply_to, in_reply_to: answered } = given;
    const other = answered === undefined ? undefined : this.mails.get(answered);
    if (answered !== undefined && !other) {
      return "not_found";
    }
    if (other && (other.state === "draft" || other.state === "sending")) {
      return "not_sent";
    }
    const isKnown = this.person(from).name !== null && from !== SMALL.user;
    const all = [...to, ...cc, ...(reply_to === undefined ? [] : [reply_to])];
    const isFine = all.every((email) => email.includes("@"));
    if (!isKnown || !isFine || ![...to, ...cc].includes(SMALL.user)) {
      return "bad_address";
    }
    const wrong = this.wrongFiles(given.files);
    if (wrong === null) {
      const subject = given.subject ?? (other ? this.re(other.subject) : "");
      const mail = this.write({ ...given, to, cc, subject });
      mail.reply_to = reply_to === undefined ? null : this.person(reply_to);
      this.receive(mail, this.person(from));
    }
    return wrong;
  }

  /** Everything that falls due until then, in the order of RULES.md. */
  forward(to: string): void {
    for (;;) {
      const mails = [...this.mails.values()];
      const due: [string, number, number, () => void][] = [
        ...mails
          .filter(({ state }) => state === "sending")
          .map((mail): [string, number, number, () => void] => [
            ...([mail.undo_until ?? "", 0, number(mail.id)] as const),
            () => {
              Object.assign(mail, { state: "sent", undo_until: null });
              this.waiting.set(mail.id, after(mail.date, 120));
            },
          ]),
        ...[...this.waiting].map(([id, time]): [string, number, number, () => void] => [
          ...([time, 1, number(id)] as const),
          () => {
            this.bounce(id);
          },
        ]),
        ...[...this.threads.values()]
          .filter((thread) => thread.deleted_at !== null)
          .map(({ id, deleted_at }): [string, number, number, () => void] => [
            ...([deleted_at ?? "", 2, number(id)] as const),
            () => {
              this.ofThread(id).forEach((mail) => {
                this.drop(mail);
              });
              this.threads.delete(id);
            },
          ]),
      ];
      due.sort((one, other) =>
        one[0] === other[0] ? one[1] - other[1] || one[2] - other[2] : one[0] < other[0] ? -1 : 1,
      );
      const [next] = due;
      if (!next || next[0] > to) {
        this.now = to;
        return;
      }
      this.now = next[0];
      next[3]();
    }
  }

  newer(one: Kept, other: Kept): number {
    if (one.date === other.date) {
      return number(other.id) - number(one.id);
    }
    return one.date > other.date ? -1 : 1;
  }

  private bounce(id: string): void {
    this.waiting.delete(id);
    const mail = this.mails.get(id);
    for (const { name, email } of mail ? [...mail.to, ...mail.cc] : []) {
      if (mail && name === null) {
        mail.bounced.push(email);
        const subject = `Undelivered: ${mail.subject}`;
        const bounce = this.write({ to: [SMALL.user], subject, text: email, in_reply_to: id });
        this.receive(bounce, { name: "Mail Delivery", email: DAEMON });
      }
    }
  }

  private receive(mail: Kept, from: Person): void {
    Object.assign(mail, { from, state: "received", unread: true });
    const thread = this.threads.get(mail.thread_id);
    Object.assign(thread ?? {}, { place: "inbox", deleted_at: null });
  }

  private go(mail: Kept): null {
    const undo_until = after(this.now, 60);
    Object.assign(mail, { state: "sending", date: this.now, undo_until });
    return null;
  }

  private drop(mail: Kept): void {
    mail.attachments.forEach((one) => this.files.delete(one));
    this.mails.delete(mail.id);
  }

  private re(subject: string): string {
    return subject.slice(0, 3).toLowerCase() === "re:" ? subject : `Re: ${subject}`;
  }

  private answer(
    id: string,
    all: boolean,
  ): { to: string[]; cc: string[]; subject: string; in_reply_to: string } {
    const mail = this.mails.get(id);
    if (!mail) {
      throw new Error("checked before");
    }
    const to = mail.to.map(({ email }) => email);
    const cc = mail.cc.map(({ email }) => email);
    const back = mail.state === "sent" ? to : [(mail.reply_to ?? mail.from).email];
    const everyone = mail.state === "sent" || !all ? back : [...back, ...to];
    const [first, second] = single(everyone, all ? cc : []);
    return { to: first, cc: second, subject: this.re(mail.subject), in_reply_to: id };
  }

  /** A new draft, in the thread of the mail it answers or in one of its own. */
  private write(given: Written): Kept {
    const answered = this.mails.get(given.in_reply_to ?? "");
    const id = `msg_${String((this.counts.msg += 1))}`;
    const thread_id = answered?.thread_id ?? `thr_${String((this.counts.thr += 1))}`;
    if (!answered) {
      this.threads.set(thread_id, {
        id: thread_id,
        place: "archive",
        labels: [],
        deleted_at: null,
      });
    }
    const mail: Kept = {
      ...{ id, thread_id, state: "draft", from: this.person(SMALL.user), reply_to: null },
      to: (given.to ?? []).map((email) => this.person(email)),
      cc: (given.cc ?? []).map((email) => this.person(email)),
      ...{ subject: given.subject ?? "", text: given.text ?? "", date: this.now, unread: false },
      ...{ in_reply_to: answered?.id ?? null, attachments: this.store(given.files ?? []) },
      ...{ undo_until: null, bounced: [] },
    };
    this.mails.set(id, mail);
    return mail;
  }

  private store(files: File[]): string[] {
    const texts = files.map((file) =>
      "text" in file ? file.text : (this.files.get(file.attachment_id) ?? ""),
    );
    return texts.map((text) => {
      const id = `att_${String((this.counts.att += 1))}`;
      this.files.set(id, text);
      return id;
    });
  }

  private wrongAnswer(id: string): string | null {
    const mail = this.mails.get(id);
    if (!mail) {
      return "not_found";
    }
    if (this.isTrashed(mail)) {
      return "in_trash";
    }
    return mail.state === "received" || mail.state === "sent" ? null : "not_sent";
  }

  private wrongDraft(mail: Kept): string | null {
    if (mail.state !== "draft") {
      return "not_a_draft";
    }
    return this.isTrashed(mail) ? "in_trash" : null;
  }

  private wrongLists(to: string[], cc: string[]): string | null {
    const all = [...to, ...cc];
    const isFine = all.every((email) => email.includes("@")) && new Set(all).size === all.length;
    return isFine ? null : "bad_address";
  }

  private wrongFiles(files: File[] = []): string | null {
    const isFine = files.every((one) => "text" in one || this.files.has(one.attachment_id));
    return isFine ? null : "bad_attachment";
  }

  private missing(to: string[], subject: string, text: string): string | null {
    return to.length > 0 && !/^[ \r\n]*$/.test(subject) && !/^[ \r\n]*$/.test(text)
      ? null
      : "incomplete";
  }
}
