/** The mailbox and its rules, apart from any protocol. */

import { address, recipients, replySubject } from "./addresses.ts";
import { file, type File } from "./attachments.ts";
import { Refused } from "./errors.ts";
import type * as shapes from "./shapes.ts";
import { byLabel, byText, numberOf } from "./text.ts";
import { later } from "./times.ts";

const UNDO_S = 60;
const BOUNCE_S = UNDO_S + 60;
const TRASH_S = 30 * 24 * 60 * 60;
const DELIVERY = { name: "Mail Delivery", email: "mailer-daemon@localhost" };

/** A mail as it is kept: its attachments by id. */
export type Mail = Omit<shapes.Mail, "attachments"> & { attachments: string[] };
/** A thread as it is kept: its subject, its unread mark and its mails are worked out. */
export type Thread = Pick<shapes.Thread, "id" | "place" | "labels" | "deleted_at">;
export type Attachment = File & { id: string };
export type Webhook = shapes.NewWebhook & { id: string };

/** Everything that changes, by id. `numbers` holds the last number given for each kind of id. */
export interface State {
  now: string;
  numbers: { msg: number; thr: number; att: number; wh: number };
  attachments: Record<string, Attachment>;
  labels: string[];
  mails: Record<string, Mail>;
  threads: Record<string, Thread>;
  webhooks: Record<string, Webhook>;
}

/** What others have to be told of. */
export interface News {
  type: "mail.arrived" | "mail.bounced";
  mail: shapes.Mail;
}

/** What is due to happen at a time of its own. */
interface Due {
  at: string;
  act: () => void;
}

export function empty(now: string): State {
  const numbers = { msg: 0, thr: 0, att: 0, wh: 0 };
  return { now, numbers, attachments: {}, labels: [], mails: {}, threads: {}, webhooks: {} };
}

function one<Kept>(kept: Record<string, Kept>, id: string, what: string): Kept {
  const found = Object.hasOwn(kept, id) ? kept[id] : undefined;
  if (found === undefined) {
    throw new Refused("not_found", `there is no ${what} '${id}'`);
  }
  return found;
}

function drop(kept: object, id: string): void {
  Reflect.deleteProperty(kept, id);
}

export class Mailbox {
  readonly user: string;
  readonly names: Map<string, string>;
  readonly state: State;
  news: News[] = [];

  constructor(user: string, people: { name: string; email: string }[], state: State) {
    this.user = address(user);
    this.names = new Map(people.map(({ name, email }) => [address(email), name]));
    if (!this.names.has(this.user)) {
      throw new Refused("bad_address", `the user '${user}' is not one of the people`);
    }
    this.state = state;
  }

  // Reading

  thread(id: string): shapes.Thread {
    const thread = one(this.state.threads, id, "thread");
    const mails = this.mailsOf(id);
    return {
      id,
      subject: mails[0]?.subject ?? "",
      place: thread.place,
      labels: [...thread.labels],
      unread: mails.some(({ unread }) => unread),
      deleted_at: thread.deleted_at,
      mails: mails
        .toSorted((a, b) => byText(a.date, b.date) || numberOf(a.id) - numberOf(b.id))
        .map((mail) => this.shown(mail)),
    };
  }

  attachment(id: string): Attachment {
    return one(this.state.attachments, id, "attachment");
  }

  labels(): { name: string; threads: number }[] {
    const kept = Object.values(this.state.threads).filter(({ place }) => place !== "trash");
    return this.state.labels.map((name) => ({
      name,
      threads: kept.filter(({ labels }) => labels.includes(name)).length,
    }));
  }

  /** The label as it was first written. */
  label(name: string): string {
    const found = this.state.labels.find((kept) => kept.toLowerCase() === name.toLowerCase());
    if (found === undefined) {
      const known = this.state.labels.map((kept) => `'${kept}'`).join(", ") || "none yet";
      throw new Refused("unknown_label", `there is no label '${name}'; the labels are: ${known}`);
    }
    return found;
  }

  shown(mail: Mail): shapes.Mail {
    const attachments = mail.attachments.map((id) => {
      const { name, type, size } = this.attachment(id);
      return { id, name, type, size };
    });
    return structuredClone({ ...mail, attachments });
  }

  /** A thread's mails by number. */
  mailsOf(thread: string): Mail[] {
    return Object.values(this.state.mails).filter((mail) => mail.thread_id === thread);
  }

  // The user's own changes

  send(given: shapes.NewMail): shapes.Mail {
    const mail = this.write(this.start("archive"), {
      ...this.addressed(given.to, given.cc),
      subject: given.subject,
      text: given.text,
      attachments: this.files(given.attachments),
    });
    return this.leave(mail);
  }

  reply(id: string, given: shapes.NewReply): shapes.Mail {
    return this.leave(this.answer(id, given));
  }

  draft(given: shapes.NewDraft): shapes.Mail {
    if (given.in_reply_to !== undefined) {
      const { text, all = false, attachments } = given;
      return this.shown(this.answer(given.in_reply_to, { text, all, attachments }));
    }
    const mail = this.write(this.start("archive"), {
      ...this.addressed(given.to ?? [], given.cc ?? []),
      subject: given.subject ?? "",
      text: given.text,
      attachments: this.files(given.attachments),
    });
    return this.shown(mail);
  }

  changeDraft(id: string, given: shapes.DraftChange): shapes.Mail {
    const mail = one(this.state.mails, id, "draft");
    this.outOfTrash(mail);
    this.isDraft(mail);
    const to = given.to ?? mail.to.map(({ email }) => email);
    const cc = given.cc ?? mail.cc.map(({ email }) => email);
    Object.assign(mail, this.addressed(to, cc));
    if (given.attachments !== undefined) {
      const files = this.files(given.attachments);
      this.dropFiles(mail.attachments);
      mail.attachments = files;
    }
    mail.subject = given.subject ?? mail.subject;
    mail.text = given.text ?? mail.text;
    mail.date = this.state.now;
    return this.shown(mail);
  }

  deleteDraft(id: string): void {
    const mail = one(this.state.mails, id, "draft");
    this.isDraft(mail);
    this.forget(mail);
    if (this.mailsOf(mail.thread_id).length === 0) {
      drop(this.state.threads, mail.thread_id);
    }
  }

  sendDraft(id: string): shapes.Mail {
    const mail = one(this.state.mails, id, "draft");
    this.outOfTrash(mail);
    this.isDraft(mail);
    return this.leave(mail);
  }

  undo(id: string): shapes.Mail {
    const mail = one(this.state.mails, id, "mail");
    if (mail.state === "sent") {
      throw new Refused(
        "too_late",
        `'${id}' has been delivered; a mail can be taken back for ${String(UNDO_S)} seconds only`,
      );
    }
    if (mail.state !== "sending") {
      throw new Refused("not_sent", `'${id}' is not a mail the user has just sent`);
    }
    Object.assign(mail, { state: "draft", date: this.state.now, undo_until: null });
    return this.shown(mail);
  }

  changeThread(id: string, given: shapes.ThreadChange): shapes.Thread {
    const thread = one(this.state.threads, id, "thread");
    const adds = given.add_labels ?? [];
    const removes = given.remove_labels ?? [];
    const labels = new Set([...thread.labels, ...adds.map((name) => this.label(name))]);
    for (const name of removes) {
      labels.delete(this.label(name));
    }
    thread.labels = this.state.labels.filter((name) => labels.has(name));
    if (given.place !== undefined) {
      this.move(thread, given.place);
    }
    if (given.unread !== undefined) {
      this.mark(id, given.unread);
    }
    return this.thread(id);
  }

  addLabel(name: string): { name: string } {
    const same = this.state.labels.find((kept) => kept.toLowerCase() === name.toLowerCase());
    if (same !== undefined) {
      throw new Refused("label_exists", `there is already a label '${same}'`);
    }
    this.state.labels.push(name);
    this.state.labels.sort(byLabel);
    return { name };
  }

  addWebhook(given: shapes.NewWebhook): Webhook {
    this.state.numbers.wh += 1;
    const id = `wh_${String(this.state.numbers.wh)}`;
    this.state.webhooks[id] = { id, ...given };
    return { id, ...given };
  }

  deleteWebhook(id: string): void {
    one(this.state.webhooks, id, "webhook");
    drop(this.state.webhooks, id);
  }

  // What comes from outside, and time

  arrive(given: shapes.Arrival): shapes.Mail {
    const answered = given.in_reply_to === undefined ? null : this.answerable(given.in_reply_to);
    const from = this.person(given.from);
    if (from.name === null || from.email === this.user) {
      throw new Refused("bad_address", `'${given.from}' is not one of the other people`);
    }
    const to = (given.to ?? [this.user]).map((email) => this.person(email));
    const cc = given.cc.map((email) => this.person(email));
    if (![...to, ...cc].some(({ email }) => email === this.user)) {
      throw new Refused("bad_address", `the mail is not for the user, '${this.user}'`);
    }
    const mail = this.receive(answered, {
      from,
      to,
      cc,
      reply_to: given.reply_to === undefined ? null : this.person(given.reply_to),
      subject: given.subject ?? (answered ? replySubject(answered.subject) : ""),
      text: given.text,
      attachments: this.files(given.attachments),
    });
    this.news.push({ type: "mail.arrived", mail });
    return mail;
  }

  /** The time moved on; everything due in between happens in order, each at its own time. */
  forward(to: string): void {
    if (to < this.state.now) {
      throw new Refused("bad_range", `the time only moves forward; it is ${this.state.now}`);
    }
    for (let due = this.next(); due !== undefined && due.at <= to; due = this.next()) {
      this.state.now = due.at;
      due.act();
    }
    this.state.now = to;
  }

  /** The earliest thing due; at the same time sending comes first, then bounces, then the trash. */
  private next(): Due | undefined {
    const sending: Due[] = [];
    const bounces: Due[] = [];
    const trash: Due[] = [];
    for (const mail of Object.values(this.state.mails)) {
      if (mail.undo_until !== null) {
        const act = () => Object.assign(mail, { state: "sent", undo_until: null });
        sending.push({ at: mail.undo_until, act });
      } else if (mail.state === "sent" && mail.bounced.length < this.unknown(mail).length) {
        bounces.push({ at: later(mail.date, BOUNCE_S), act: this.bounce.bind(this, mail) });
      }
    }
    for (const thread of Object.values(this.state.threads)) {
      if (thread.deleted_at !== null) {
        trash.push({ at: thread.deleted_at, act: this.remove.bind(this, thread) });
      }
    }
    return [...sending, ...bounces, ...trash].toSorted((a, b) => byText(a.at, b.at))[0];
  }

  private unknown(mail: Mail): string[] {
    const emails = [...mail.to, ...mail.cc].map(({ email }) => email);
    return emails.filter((email) => !this.names.has(email));
  }

  private bounce(mail: Mail): void {
    for (const email of this.unknown(mail)) {
      mail.bounced.push(email);
      const back = this.receive(mail, {
        from: DELIVERY,
        to: [this.person(this.user)],
        cc: [],
        reply_to: null,
        subject: `Undelivered: ${mail.subject}`,
        text:
          `Your mail "${mail.subject}" could not be delivered to ${email}.\n\n` +
          "There is no mailbox with this address. Check the address and send the mail again.",
        attachments: [],
      });
      this.news.push({ type: "mail.bounced", mail: back });
    }
  }

  private remove(thread: Thread): void {
    for (const mail of this.mailsOf(thread.id)) {
      this.forget(mail);
    }
    drop(this.state.threads, thread.id);
  }

  // The parts that several changes share

  private start(place: Thread["place"]): string {
    this.state.numbers.thr += 1;
    const id = `thr_${String(this.state.numbers.thr)}`;
    this.state.threads[id] = { id, place, labels: [], deleted_at: null };
    return id;
  }

  private add(mail: Omit<Mail, "id" | "date" | "undo_until" | "bounced">): Mail {
    this.state.numbers.msg += 1;
    const id = `msg_${String(this.state.numbers.msg)}`;
    const made: Mail = {
      id,
      thread_id: mail.thread_id,
      state: mail.state,
      from: mail.from,
      to: mail.to,
      cc: mail.cc,
      reply_to: mail.reply_to,
      subject: mail.subject,
      text: mail.text,
      date: this.state.now,
      unread: mail.unread,
      in_reply_to: mail.in_reply_to,
      attachments: mail.attachments,
      undo_until: null,
      bounced: [],
    };
    this.state.mails[id] = made;
    return made;
  }

  /** A draft of the user's, which every mail they send is at first. */
  private write(
    thread: string,
    given: Pick<Mail, "to" | "cc" | "subject" | "text" | "attachments">,
    answered: Mail | null = null,
  ): Mail {
    return this.add({
      thread_id: thread,
      state: "draft",
      from: this.person(this.user),
      ...given,
      reply_to: null,
      unread: false,
      in_reply_to: answered && answered.id,
    });
  }

  private answer(id: string, given: shapes.NewReply): Mail {
    const answered = this.answerable(id, true);
    const { to, cc } = recipients(this.shown(answered), this.user, given.all);
    const filled = {
      to: to.map(({ email }) => this.person(email)),
      cc: cc.map(({ email }) => this.person(email)),
      subject: replySubject(answered.subject),
      text: given.text,
      attachments: this.files(given.attachments),
    };
    return this.write(answered.thread_id, filled, answered);
  }

  /** The mail, once it can be answered; the user can't answer one in the trash, others can. */
  private answerable(id: string, byUser = false): Mail {
    const mail = one(this.state.mails, id, "mail");
    if (byUser) {
      this.outOfTrash(mail);
    }
    if (mail.state === "draft" || mail.state === "sending") {
      throw new Refused("not_sent", `'${id}' has not been delivered yet, so it can't be answered`);
    }
    return mail;
  }

  private leave(mail: Mail): shapes.Mail {
    const missing = [
      ...(mail.to.length === 0 ? ["to"] : []),
      ...(mail.subject.trim() === "" ? ["subject"] : []),
      ...(mail.text.trim() === "" ? ["text"] : []),
    ];
    if (missing.length > 0) {
      const message = `a mail can't be sent without: ${missing.join(", ")}`;
      throw new Refused("incomplete", message, { missing });
    }
    const now = this.state.now;
    Object.assign(mail, { state: "sending", date: now, undo_until: later(now, UNDO_S) });
    return this.shown(mail);
  }

  /** A mail put in the thread of the one it answers, or in a new one, and that in the inbox. */
  private receive(
    answered: Mail | null,
    given: Pick<Mail, "from" | "to" | "cc" | "reply_to" | "subject" | "text" | "attachments">,
  ): shapes.Mail {
    const thread = answered ? answered.thread_id : this.start("inbox");
    this.move(one(this.state.threads, thread, "thread"), "inbox");
    const mail = this.add({
      thread_id: thread,
      state: "received",
      ...given,
      unread: true,
      in_reply_to: answered && answered.id,
    });
    return this.shown(mail);
  }

  private move(thread: Thread, place: Thread["place"]): void {
    if (thread.place !== place) {
      thread.place = place;
      thread.deleted_at = place === "trash" ? later(this.state.now, TRASH_S) : null;
    }
  }

  private mark(thread: string, unread: boolean): void {
    const received = this.mailsOf(thread).filter(({ state }) => state === "received");
    for (const mail of unread ? received.slice(-1) : received) {
      mail.unread = unread;
    }
  }

  private person(email: string): shapes.Person {
    const kept = address(email);
    return { name: this.names.get(kept) ?? null, email: kept };
  }

  private addressed(to: string[], cc: string[]): Pick<Mail, "to" | "cc"> {
    const found = { to: to.map((one) => this.person(one)), cc: cc.map((one) => this.person(one)) };
    const emails = [...found.to, ...found.cc].map(({ email }) => email);
    const twice = emails.find((email, at) => emails.indexOf(email) !== at);
    if (twice !== undefined) {
      throw new Refused("bad_address", `'${twice}' is given twice; name each address once`);
    }
    return found;
  }

  /** The ids of new attachments, one for each given. */
  private files(given: shapes.NewAttachment[]): string[] {
    const found = given.map((one) => ("attachment_id" in one ? this.copied(one) : file(one)));
    return found.map((kept) => {
      this.state.numbers.att += 1;
      const id = `att_${String(this.state.numbers.att)}`;
      this.state.attachments[id] = { ...kept, id };
      return id;
    });
  }

  private copied({ attachment_id: id }: { attachment_id: string }): File {
    if (!Object.hasOwn(this.state.attachments, id)) {
      throw new Refused("bad_attachment", `there is no attachment '${id}' in the mailbox`);
    }
    return this.attachment(id);
  }

  private dropFiles(attachments: string[]): void {
    for (const id of attachments) {
      drop(this.state.attachments, id);
    }
  }

  private forget(mail: Mail): void {
    this.dropFiles(mail.attachments);
    drop(this.state.mails, mail.id);
  }

  private outOfTrash(mail: Mail): void {
    if (this.state.threads[mail.thread_id]?.place === "trash") {
      const message = `'${mail.id}' is in the trash; move its thread '${mail.thread_id}' out first`;
      throw new Refused("in_trash", message);
    }
  }

  private isDraft(mail: Mail): void {
    if (mail.state !== "draft") {
      throw new Refused("not_a_draft", `'${mail.id}' is not a draft; it is ${mail.state}`);
    }
  }
}
