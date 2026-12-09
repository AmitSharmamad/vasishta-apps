/**
 * The rules once more, written from RULES.md alone and as plainly as they can be, to hold the app
 * against. Every action gives the code of its refusal, or null. Records are those of /changes.
 */

import { ANN, SMALL } from "./helpers.ts";
import type { Conversation, Emoji, Message, Scheduled } from "../src/shapes.ts";
import type { ShownMessage } from "../src/shapes.ts";

const DAY = 86_400;

export type Code = string | null;

export interface Place {
  to?: string;
  thread?: string;
  text: string;
  also: boolean;
}

export function numberOf({ id }: { id: string }): number {
  return Number(id.split("_")[1]);
}

/** Small letters without accents. */
function plain(text: string): string {
  const signs = Array.from(text.toLowerCase().normalize("NFD"));
  return signs.filter((sign) => sign < "̀" || sign > "ͯ").join("");
}

function isLetterOrDigit(sign: string): boolean {
  return (
    sign.toLowerCase() !== sign.toUpperCase() || (sign.length === 1 && "0123456789".includes(sign))
  );
}

function mentions(text: string): string[] {
  const signs = Array.from(text);
  const found: string[] = [];
  for (const [index, sign] of signs.entries()) {
    if (sign !== "@" || isLetterOrDigit(signs[index - 1] ?? " ")) continue;
    for (const { email } of SMALL.people as { email: string }[]) {
      const name = email.split("@")[0] ?? "";
      const end = index + 1 + name.length;
      const isNamed =
        signs
          .slice(index + 1, end)
          .join("")
          .toLowerCase() === name;
      const next = signs[end] ?? " ";
      const isOver = !isLetterOrDigit(next) && !["_", "-", "@"].includes(next);
      if (isNamed && isOver && !found.includes(email)) found.push(email);
    }
  }
  return found;
}

export class Model {
  now = Date.parse(SMALL.now) / 1000;
  conversations: Conversation[] = SMALL.channels.map(({ name, topic, members }, index) => ({
    id: `ch_${index + 1}`,
    kind: "channel",
    name,
    topic,
    members: [...members],
  }));
  messages: Message[] = [];
  scheduled: Scheduled[] = [];
  private counted = 0;

  time(seconds = this.now): string {
    return new Date(seconds * 1000).toISOString().replace(".000Z", "Z");
  }

  private message(id: string): Message | undefined {
    return this.messages.find((one) => one.id === id);
  }

  private isIn(person: string, id: string): boolean {
    return this.conversations.some((one) => one.id === id && one.members.includes(person));
  }

  replies(id: string): Message[] {
    return this.messages.filter((one) => one.thread_id === id);
  }

  nameOf(email: string): string {
    return (
      (SMALL.people as { name: string; email: string }[]).find((one) => one.email === email)
        ?.name ?? ""
    );
  }

  /** The conversation and thread that are meant, or the code of the refusal. */
  private placed(
    person: string,
    { to, thread }: Place,
  ): { id: string; first: string | null } | string {
    if (thread !== undefined) {
      const named = this.message(thread);
      if (named === undefined) return "not_found";
      if (!this.isIn(person, named.conversation_id)) return "not_member";
      return { id: named.conversation_id, first: named.thread_id ?? named.id };
    }
    if (to?.includes("@") !== true) {
      if (!this.conversations.some((one) => one.id === to)) return "not_found";
      return this.isIn(person, to ?? "") ? { id: to ?? "", first: null } : "not_member";
    }
    if (to === person || this.nameOf(to) === "") return "unknown_person";
    if (person !== ANN && to !== ANN) return "unknown_person";
    const other = person === ANN ? to : person;
    const direct = this.conversations.filter((one) => one.kind === "direct");
    const open = direct.find((one) => one.members.includes(other));
    if (open !== undefined) return { id: open.id, first: null };
    const id = `dm_${direct.length + 1}`;
    const members = [ANN, other];
    this.conversations.push({ id, kind: "direct", name: this.nameOf(other), topic: "", members });
    return { id, first: null };
  }

  private add(
    author: string,
    id: string,
    first: string | null,
    also: boolean,
    text: string,
  ): string {
    this.counted += 1;
    this.messages.push({
      id: `msg_${this.counted}`,
      conversation_id: id,
      author,
      text,
      sent_at: this.time(),
      edited_at: null,
      thread_id: first,
      also_in_conversation: also,
      reactions: [],
      deleted: false,
    });
    return `msg_${this.counted}`;
  }

  private wrong({ to, thread, text, also }: Place): Code {
    if ((to === undefined) === (thread === undefined)) return "malformed";
    if (to !== undefined && also) return "malformed";
    return text.trim() === "" ? "bad_text" : null;
  }

  send(person: string, given: Place): Code {
    const code = this.wrong(given);
    if (code !== null) return code;
    const place = this.placed(person, given);
    if (typeof place === "string") return place;
    this.add(person, place.id, place.first, given.also, given.text);
    return null;
  }

  schedule(given: Place, seconds: number): Code {
    const code = this.wrong(given);
    if (code !== null) return code;
    if (seconds <= this.now || seconds > this.now + 120 * DAY) return "bad_time";
    const place = this.placed(ANN, given);
    if (typeof place === "string") return place;
    this.scheduled.push({
      id: `sch_${this.scheduled.length + 1}`,
      conversation_id: place.id,
      thread_id: place.first,
      also_in_conversation: given.also,
      text: given.text,
      created_at: this.time(),
      send_at: this.time(seconds),
      status: "waiting",
      message_id: null,
      failure: null,
    });
    return null;
  }

  /** Why this person can't touch the message. `isOwn` says that only its author could. */
  private untouchable(person: string, id: string, isOwn: boolean): Code {
    const one = this.message(id);
    if (one === undefined) return "not_found";
    if (one.deleted) return "message_deleted";
    if (!this.isIn(person, one.conversation_id)) return "not_member";
    return isOwn && one.author !== person ? "not_author" : null;
  }

  edit(person: string, id: string, text: string): Code {
    const code = text.trim() === "" ? "bad_text" : this.untouchable(person, id, true);
    const one = this.message(id);
    if (code !== null || one === undefined || one.text === text) return code;
    one.text = text;
    one.edited_at = this.time();
    return null;
  }

  remove(person: string, id: string): Code {
    const code = this.untouchable(person, id, true);
    const one = this.message(id);
    if (code !== null || one === undefined) return code;
    if (this.replies(id).length > 0) {
      Object.assign(one, { text: "", reactions: [], deleted: true });
      return null;
    }
    this.messages = this.messages.filter((each) => each !== one);
    this.messages = this.messages.filter(
      (each) => !each.deleted || this.messages.some((reply) => reply.thread_id === each.id),
    );
    return null;
  }

  react(person: string, id: string, emoji: Emoji, reacted: boolean): Code {
    const code = this.untouchable(person, id, false);
    const one = this.message(id);
    if (code !== null || one === undefined) return code;
    const there = one.reactions.find((each) => each.emoji === emoji);
    if (!reacted) {
      if (there !== undefined) there.people = there.people.filter((each) => each !== person);
      one.reactions = one.reactions.filter((each) => each.people.length > 0);
    } else if (there === undefined) {
      one.reactions.push({ emoji, people: [person] });
    } else if (!there.people.includes(person)) {
      there.people.push(person);
    }
    return null;
  }

  member(id: string, member: boolean): Code {
    const one = this.conversations.find((each) => each.id === id);
    if (one === undefined) return "not_found";
    if (one.kind === "direct") return "not_a_channel";
    if (one.members.includes(ANN) === member) return null;
    one.members = member ? [...one.members, ANN] : one.members.filter((each) => each !== ANN);
    return null;
  }

  cancel(id: string): Code {
    const one = this.scheduled.find((each) => each.id === id);
    if (one === undefined) return "not_found";
    if (one.status !== "waiting") return "not_waiting";
    one.status = "cancelled";
    return null;
  }

  forward(seconds: number): void {
    for (const one of this.planned()) {
      const due = Date.parse(one.send_at) / 1000;
      if (one.status !== "waiting" || due > seconds) continue;
      this.now = due;
      const isGone = one.thread_id !== null && this.message(one.thread_id) === undefined;
      if (isGone || !this.isIn(ANN, one.conversation_id)) {
        one.status = "failed";
        one.failure = isGone ? "not_found" : "not_member";
        continue;
      }
      one.status = "sent";
      const { conversation_id, thread_id, also_in_conversation, text } = one;
      one.message_id = this.add(ANN, conversation_id, thread_id, also_in_conversation, text);
    }
    this.now = seconds;
  }

  /** The scheduled messages in the order of the list. */
  planned(status?: string): Scheduled[] {
    return this.scheduled
      .filter((one) => status === undefined || one.status === status)
      .sort((one, other) =>
        one.send_at === other.send_at
          ? numberOf(one) - numberOf(other)
          : Date.parse(one.send_at) - Date.parse(other.send_at),
      );
  }

  listed(id: string): Message[] {
    const isShown = (one: Message) => one.thread_id === null || one.also_in_conversation;
    return this.messages.filter((one) => one.conversation_id === id && isShown(one)).reverse();
  }

  found(q: string, author?: string, id?: string): Message[] {
    const words = q.split(" ").filter((word) => word !== "");
    return this.messages
      .filter((one) => !one.deleted)
      .filter((one) => words.every((word) => plain(one.text).includes(plain(word))))
      .filter((one) => author === undefined || one.author === author)
      .filter((one) => id === undefined || one.conversation_id === id)
      .reverse();
  }

  /** The message as the API shows it. */
  shown(one: Message): ShownMessage {
    const replies = this.replies(one.id);
    return {
      ...one,
      conversation_name:
        this.conversations.find((each) => each.id === one.conversation_id)?.name ?? "",
      author_name: this.nameOf(one.author),
      replies: replies.length,
      last_reply_at: replies.at(-1)?.sent_at ?? null,
      mentions: mentions(one.text),
    };
  }
}
