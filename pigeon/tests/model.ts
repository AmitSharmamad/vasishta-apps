/** The rules once more, written from RULES.md alone: simple, slow, and compared with the app. */

import type { Call, Chat, Message } from "../src/forms.ts";
import type { Change } from "../src/store.ts";
import type { SMALL } from "./app.ts";

/** A refusal, with every code that the rules allow for it. */
export class No extends Error {
  readonly codes: string[];

  constructor(...codes: string[]) {
    super(codes.join(" or "));
    this.codes = codes;
  }
}

interface Person {
  id: string;
  delivered_at: string | null;
  read_at: string | null;
}

/** A message as `GET /changes` shows it. */
interface Note {
  id: string;
  chat_id: string;
  from_id: string | null;
  text: string;
  answers_id: string | null;
  sent_at: string;
  deleted_at: string | null;
  read_at: string | null;
  people: Person[];
}

type Fields = Record<string, string | number | undefined>;
type Contact = { id: string; chat_id: string } & (typeof SMALL)["contacts"][number];

const seconds = (time: string): number => Date.parse(time) / 1000;
export const later = (time: string, more: number): string =>
  `${new Date((seconds(time) + more) * 1000).toISOString().slice(0, 19)}Z`;

export class Model {
  now: string;
  readonly contacts: Contact[];
  readonly rooms: { id: string; kind: "direct" | "group"; name: string; members: string[] }[];
  notes: Note[] = [];
  calls: Call[] = [];
  events: object[] = [];
  private readonly user: string;
  private readonly requests = new Map<string, { asked: string; id: string }>();
  /** Real milliseconds until the open call stops ringing. */
  private left = 0;
  private start = new Map<string, object>();

  constructor(data: typeof SMALL) {
    this.contacts = data.contacts.map((one, index) => ({
      ...one,
      id: `con_${String(index + 1)}`,
      chat_id: `chat_${String(index + 1)}`,
    }));
    const direct = this.contacts.map(({ id, chat_id, name }) => {
      return { id: chat_id, kind: "direct" as const, name, members: [id] };
    });
    const groups = data.groups.map(({ name, contact_ids }, index) => {
      const id = `chat_${String(direct.length + index + 1)}`;
      return { id, kind: "group" as const, name, members: contact_ids };
    });
    this.rooms = [...direct, ...groups];
    this.user = data.user.name;
    const history = data.history as ({ at: string; name: string } & Fields)[];
    this.now = history[0]?.at ?? data.now;
    for (const { at, name, ...fields } of history) {
      this.time(at);
      this.act(name, fields);
    }
    this.time(data.now);
    this.events = [];
    this.start = this.saved();
  }

  /** Does one thing by its name in `/happen` or in the history. */
  act(name: string, fields: Fields): Message | Call | Chat {
    const {
      contact_id = "",
      message_id = "",
      call_id = "",
      chat_id,
      text = "",
    } = fields as Record<string, string | undefined>;
    const { answers_id, request_id, kind = "voice" } = fields as Record<string, string | undefined>;
    const open = this.open();
    const theirs = open?.contact_id === contact_id ? open : undefined;
    switch (name) {
      case "send":
        return this.send(chat_id ?? "", text, answers_id, request_id);
      case "message":
        return this.arrive(contact_id, text, chat_id, answers_id);
      case "delivered":
      case "read":
        return this.reach(contact_id, message_id, name === "read");
      case "delete":
        return this.delete(message_id);
      case "read_chat":
        return this.readChat(chat_id ?? "");
      case "ring":
        return this.ring(contact_id, kind, "incoming", Number(fields["ring_seconds"] ?? 30));
      case "call":
        if (open) {
          throw new No("line_busy");
        }
        return this.ring(contact_id, kind, "outgoing", 30);
      case "cancel":
        return this.close(this.is(theirs, "incoming", "ringing"), "cancelled");
      case "answer":
        return this.connect(this.is(theirs, "outgoing", "ringing"));
      case "decline":
        return this.close(this.is(theirs, "outgoing", "ringing"), "declined_by_contact");
      case "hang_up":
        return this.close(this.is(theirs, theirs?.direction, "connected"), "ended_by_contact");
      case "pick_up":
        return this.connect(this.mine(call_id));
      case "turn_down":
        return this.close(this.mine(call_id), "declined_by_user");
      case "end":
        return this.end(call_id);
      default:
        throw new Error(name);
    }
  }

  /** Moves the app's time. */
  time(now: string): void {
    const open = this.open();
    const until = open?.state === "ringing" ? open.rings_until : null;
    if (open && until !== null && until <= now) {
      this.now = until;
      this.close(open, open.direction === "incoming" ? "missed" : "not_answered");
    }
    this.now = now;
  }

  /** Lets real time pass. */
  wait(milliseconds: number): void {
    const open = this.open();
    this.left -= milliseconds;
    if (open?.state === "ringing" && this.left <= 0) {
      this.close(open, open.direction === "incoming" ? "missed" : "not_answered");
    }
  }

  open(): Call | undefined {
    return this.calls.find((one) => one.state !== "ended");
  }

  shown(note: Note): Message {
    const own = note.from_id === null;
    const earlier = this.notes.find((one) => one.id === note.answers_id);
    const last = (times: (string | null)[]): string | null =>
      !own || times.includes(null) ? null : (times.toSorted().at(-1) ?? null);
    const delivered_at = last(note.people.map((one) => one.delivered_at));
    const read_at = last(note.people.map((one) => one.read_at));
    const reached = delivered_at === null ? "sent" : "delivered";
    return {
      id: note.id,
      chat_id: note.chat_id,
      chat_name: this.room(note.chat_id).name,
      from_user: own,
      from_id: note.from_id,
      from_name: this.named(note.from_id),
      text: note.text,
      answers: earlier
        ? { id: earlier.id, from_name: this.named(earlier.from_id), text: earlier.text }
        : null,
      sent_at: note.sent_at,
      deleted_at: note.deleted_at,
      tick: own ? (read_at === null ? reached : "read") : null,
      delivered_at,
      read_at: own ? read_at : note.read_at,
      unread: !own && note.read_at === null,
    };
  }

  of(chat_id: string): Message[] {
    const all = this.notes.filter((one) => one.chat_id === chat_id).toReversed();
    return all.map((one) => this.shown(one));
  }

  chat(id: string): Chat {
    const { kind, name, members } = this.room(id);
    const messages = this.of(id);
    return {
      id,
      kind,
      name,
      members: members.map((one) => ({ id: one, name: this.named(one) })),
      unread: messages.filter((one) => one.unread).length,
      last_message: messages[0] ?? null,
    };
  }

  chats(): Chat[] {
    const last = (one: Chat): number => Number(one.last_message?.id.slice(4) ?? 0);
    return this.rooms.map((one) => this.chat(one.id)).sort((a, b) => last(b) - last(a));
  }

  changes(): Change[] {
    const now = [...this.saved()];
    return now.flatMap(([id, after]): Change[] => {
      const before = this.start.get(id) ?? null;
      const kind = id.startsWith("call") ? "call" : "message";
      const change = before === null ? "added" : "changed";
      const same = JSON.stringify(before) === JSON.stringify(after);
      return same ? [] : [{ kind, id, change, before, after }];
    });
  }

  private saved(): Map<string, object> {
    return new Map([...this.calls, ...this.notes].map((one) => [one.id, structuredClone(one)]));
  }

  private room(id: string): Model["rooms"][number] {
    const found = this.rooms.find((one) => one.id === id);
    if (!found) {
      throw new No("not_found");
    }
    return found;
  }

  private named(id: string | null): string {
    return id === null ? this.user : (this.contacts.find((one) => one.id === id)?.name ?? "");
  }

  private tell(type: string, more: object): void {
    const position = this.events.length + 1;
    this.events.push(structuredClone({ type, position, at: this.now, ...more }));
  }

  private add(chat_id: string, from_id: string | null, text: string, answers_id?: string): Note {
    const others = from_id === null ? this.room(chat_id).members : [];
    const note = {
      id: `msg_${String(this.notes.length + 1)}`,
      chat_id,
      from_id,
      text,
      answers_id: answers_id ?? null,
      sent_at: this.now,
      deleted_at: null,
      read_at: null,
      people: others.map((id) => ({ id, delivered_at: null, read_at: null })),
    };
    this.notes.push(note);
    return note;
  }

  /** What is wrong with answering this message in this chat. */
  private faults(chat_id: string, answers_id?: string): string[] {
    if (answers_id === undefined) {
      return [];
    }
    const earlier = this.notes.find((one) => one.id === answers_id);
    if (!earlier) {
      return ["not_found"];
    }
    return [
      ...(earlier.chat_id === chat_id ? [] : ["wrong_chat"]),
      ...(earlier.deleted_at === null ? [] : ["already_deleted"]),
    ];
  }

  private send(chat: string, text: string, answers_id?: string, request_id?: string): Message {
    const asked = JSON.stringify([chat, text, answers_id]);
    const known = request_id === undefined ? undefined : this.requests.get(request_id);
    if (known) {
      const first = this.notes.find((one) => one.id === known.id);
      if (!first || known.asked !== asked) {
        throw new No("request_id_used");
      }
      return this.shown(first);
    }
    const faults = this.faults(chat, answers_id);
    if (faults.length > 0) {
      throw new No(...faults);
    }
    const note = this.add(chat, null, text, answers_id);
    if (request_id !== undefined) {
      this.requests.set(request_id, { asked, id: note.id });
    }
    this.tell("message_sent", { message: this.shown(note) });
    return this.shown(note);
  }

  private arrive(from: string, text: string, chat_id?: string, answers_id?: string): Message {
    const chat = chat_id ?? this.contacts.find((one) => one.id === from)?.chat_id ?? "";
    const member = this.room(chat).members.includes(from);
    const faults = [...(member ? [] : ["not_in_chat"]), ...this.faults(chat, answers_id)];
    if (faults.length > 0) {
      throw new No(...faults);
    }
    const note = this.add(chat, from, text, answers_id);
    this.tell("message_arrived", { message: this.shown(note) });
    return this.shown(note);
  }

  private reach(contact_id: string, id: string, read: boolean): Message {
    const note = this.notes.find((one) => one.id === id);
    if (!note) {
      throw new No("not_found");
    }
    const { name, members } = this.room(note.chat_id);
    const faults = [
      ...(note.from_id === null ? [] : ["not_yours"]),
      ...(members.includes(contact_id) ? [] : ["not_in_chat"]),
    ];
    if (faults.length > 0) {
      throw new No(...faults);
    }
    const moved: Message[] = [];
    for (const one of this.notes.slice(0, this.notes.indexOf(note) + 1)) {
      const person = one.people.find((each) => each.id === contact_id);
      if (one.chat_id === note.chat_id && one.deleted_at === null && person) {
        const { tick } = this.shown(one);
        person.delivered_at ??= this.now;
        person.read_at ??= read ? this.now : null;
        moved.push(...(this.shown(one).tick === tick ? [] : [this.shown(one)]));
      }
    }
    if (moved.length > 0) {
      const messages = moved.map(({ id: each, tick, delivered_at, read_at }) => {
        return { id: each, tick, delivered_at, read_at };
      });
      this.tell("ticks_changed", { chat_id: note.chat_id, chat_name: name, messages });
    }
    return this.shown(note);
  }

  private delete(id: string): Message {
    const note = this.notes.find((one) => one.id === id);
    if (!note) {
      throw new No("not_found");
    }
    if (note.from_id !== null) {
      throw new No("not_yours");
    }
    if (note.deleted_at !== null) {
      throw new No("already_deleted");
    }
    if (seconds(this.now) - seconds(note.sent_at) > 3600) {
      throw new No("too_late");
    }
    note.deleted_at = this.now;
    note.text = "";
    this.tell("message_deleted", { message: this.shown(note) });
    return this.shown(note);
  }

  private readChat(chat_id: string): Chat {
    const { name } = this.room(chat_id);
    const unread = this.notes.filter(
      (one) => one.chat_id === chat_id && one.from_id !== null && one.read_at === null,
    );
    for (const one of unread) {
      one.read_at = this.now;
    }
    if (unread.length > 0) {
      const message_ids = unread.map((one) => one.id);
      this.tell("chat_read", { chat_id, chat_name: name, message_ids });
    }
    return this.chat(chat_id);
  }

  private ring(id: string, kind: string, direction: Call["direction"], length: number): Call {
    const contact = this.contacts.find((one) => one.id === id);
    if (!contact) {
      throw new No("not_found");
    }
    const busy = this.open() !== undefined;
    const call: Call = {
      id: `call_${String(this.calls.length + 1)}`,
      contact_id: id,
      contact_name: contact.name,
      chat_id: contact.chat_id,
      kind: kind as Call["kind"],
      direction,
      state: "ringing",
      started_at: this.now,
      rings_until: busy ? null : later(this.now, length),
      answered_at: null,
      ended_at: null,
      ending: null,
      missed: false,
      seconds: null,
    };
    this.calls.push(call);
    if (busy) {
      return this.close(call, "busy");
    }
    this.left = length * 1000;
    this.tell("call_ringing", { call });
    return call;
  }

  private connect(call: Call): Call {
    call.state = "connected";
    call.answered_at = this.now;
    this.tell("call_answered", { call });
    return call;
  }

  private close(call: Call, ending: NonNullable<Call["ending"]>): Call {
    const lost = ["missed", "busy", "cancelled"].includes(ending);
    call.state = "ended";
    call.ended_at = this.now;
    call.ending = ending;
    call.missed = lost && call.direction === "incoming";
    const { answered_at } = call;
    call.seconds = answered_at === null ? null : seconds(this.now) - seconds(answered_at);
    this.tell("call_ended", { call });
    return call;
  }

  private is(call: Call | undefined, direction?: string, state?: string): Call {
    if (call?.direction !== direction || call?.state !== state || !call) {
      throw new No("no_such_call");
    }
    return call;
  }

  private found(id: string): Call {
    const call = this.calls.find((one) => one.id === id);
    if (!call) {
      throw new No("not_found");
    }
    return call;
  }

  /** An incoming call that rings, for the user to pick up or decline. */
  private mine(id: string): Call {
    const call = this.found(id);
    if (call.direction === "outgoing") {
      throw new No("wrong_side");
    }
    if (call.state !== "ringing") {
      throw new No("not_ringing");
    }
    return call;
  }

  private end(id: string): Call {
    const call = this.found(id);
    if (call.state === "connected") {
      return this.close(call, "ended_by_user");
    }
    if (call.state === "ringing" && call.direction === "outgoing") {
      return this.close(call, "cancelled");
    }
    throw new No("not_connected");
  }
}
