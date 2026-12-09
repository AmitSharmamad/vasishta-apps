/** The rules: what contacts and the user can do with messages and calls, and what it changes. */

import { Refused } from "./errors.ts";
import type * as forms from "./forms.ts";
import { byId, numberOf, plain, words } from "./text.ts";
import { between, later } from "./times.ts";

const PAGE = 50;
const RING_SECONDS = 30;
const DELETE_SECONDS = 60 * 60;

interface Contact {
  id: string;
  name: string;
  phone: string;
  note: string;
}

interface Chat {
  id: string;
  kind: "direct" | "group";
  name: string;
  contact_ids: string[];
}

/** How far a message of the user's got with one person. */
interface Receipt {
  id: string;
  delivered_at: string | null;
  read_at: string | null;
}

export interface Message {
  id: string;
  chat_id: string;
  /** Null when the user wrote it. */
  from_id: string | null;
  text: string;
  answers_id: string | null;
  request_id: string | null;
  sent_at: string;
  deleted_at: string | null;
  /** When the user read a received message. */
  read_at: string | null;
  /** One for each other person, when the user wrote it. */
  people: Receipt[];
}

export interface State {
  now: string;
  user: forms.Data["user"];
  contacts: Contact[];
  chats: Chat[];
  messages: Message[];
  calls: forms.Call[];
  /** The last event's. */
  position: number;
  /** When the call that rings runs out by the real clock, in milliseconds; null when none rings. */
  rings_out: number | null;
}

/** The last of the times, or null when one is missing. */
function last(times: (string | null)[]): string | null {
  return times.reduce((one, other) => (one && other ? (one > other ? one : other) : null));
}

function found<One>(one: One | undefined, what: string, id: string): One {
  if (one === undefined) {
    throw new Refused("not_found", `there is no ${what} ${id}`);
  }
  return one;
}

/** One page of a list, newest first, and where the next one starts. */
function page<One extends { id: string }>(
  list: One[],
  before: string | undefined,
  what: string,
  fits: (one: One) => boolean,
): { page: One[]; next_before: string | null } {
  const end =
    before === undefined ? list.length : numberOf(found(byId(list, before), what, before).id) - 1;
  const all = list.slice(0, end).filter(fits).toReversed();
  const given = all.slice(0, PAGE);
  return { page: given, next_before: all.length > PAGE ? (given.at(-1)?.id ?? null) : null };
}

export class Phone {
  readonly state: State;
  /** What happened and was not told yet. */
  readonly events: forms.Event[] = [];
  private readonly clock: () => number;

  /** The clock is the real one, in milliseconds: only the ringing goes by it. */
  constructor(state: State, clock: () => number) {
    this.state = state;
    this.clock = clock;
  }

  // Reading

  contacts(): forms.Contact[] {
    return this.state.contacts.map((one) => ({ ...one, chat_id: this.directChat(one).id }));
  }

  chats(): forms.Chat[] {
    const newest = (chat: forms.Chat): number =>
      chat.last_message ? numberOf(chat.last_message.id) : 0;
    return this.state.chats
      .map((chat) => this.chatView(chat))
      .toSorted((one, other) => newest(other) - newest(one));
  }

  messages(chatId: string, before?: string): forms.Messages {
    const chat = this.chat(chatId);
    return this.messagePage(before, (one) => one.chat_id === chat.id);
  }

  search(q: string, chatId?: string, before?: string): forms.Messages {
    const chat = chatId === undefined ? null : this.chat(chatId);
    const wanted = words(plain(q));
    if (wanted.length === 0) {
      throw new Refused("malformed", "q: give at least one word");
    }
    return this.messagePage(before, (one) => {
      const text = plain(one.text);
      return (
        (chat === null || one.chat_id === chat.id) &&
        one.deleted_at === null &&
        wanted.every((word) => text.includes(word))
      );
    });
  }

  message(id: string): forms.MessageDetail {
    const message = this.messageOf(id);
    const people = message.people.map((one) => ({ ...one, name: this.contact(one.id).name }));
    return { ...this.view(message), people };
  }

  calls(contactId?: string, missed?: boolean, before?: string): forms.Calls {
    const contact = contactId === undefined ? null : this.contact(contactId);
    const { page: calls, next_before } = page(
      this.state.calls,
      before,
      "call",
      (one) =>
        (contact === null || one.contact_id === contact.id) &&
        (missed === undefined || one.missed === missed),
    );
    return { calls, next_before };
  }

  call(id: string): forms.Call {
    return found(byId(this.state.calls, id), "call", id);
  }

  /** The call that rings or is connected; there is one at most, and it need not be the last. */
  openCall(): forms.OpenCall | null {
    const call = this.current();
    if (call === null || this.state.rings_out === null) {
      return call;
    }
    const left = Math.ceil((this.state.rings_out - this.clock()) / 1000);
    return { ...call, seconds_left: Math.max(0, left) };
  }

  contact(id: string): Contact {
    return found(byId(this.state.contacts, id), "contact", id);
  }

  // The user's messages

  send(chatId: string, { text, answers_id, request_id }: forms.NewMessage): forms.Message {
    const chat = this.chat(chatId);
    const first =
      request_id === undefined
        ? undefined
        : this.state.messages.find((one) => one.request_id === request_id);
    if (first) {
      const same =
        first.chat_id === chat.id &&
        first.text === text &&
        first.answers_id === (answers_id ?? null);
      if (!same) {
        const message = `request_id was used for another message, ${first.id}; choose a new one`;
        throw new Refused("request_id_used", message, { message_id: first.id });
      }
      return this.view(first);
    }
    const message = this.add(chat, null, text, answers_id, request_id);
    this.tell({ type: "message_sent", message });
    return message;
  }

  delete(id: string): forms.Message {
    const message = this.messageOf(id);
    if (message.from_id !== null) {
      throw new Refused("not_yours", `${id} was not written by the user, who can't delete it`);
    }
    this.mustStand(message);
    if (between(message.sent_at, this.state.now) > DELETE_SECONDS) {
      const text = `${id} was sent at ${message.sent_at}; it could be deleted for 60 minutes`;
      throw new Refused("too_late", text);
    }
    message.deleted_at = this.state.now;
    const view = this.view(message);
    this.tell({ type: "message_deleted", message: view });
    return view;
  }

  readChat(id: string): forms.Chat {
    const chat = this.chat(id);
    const unread = this.unread(chat);
    for (const one of unread) {
      one.read_at = this.state.now;
    }
    if (unread.length > 0) {
      const ids = unread.map((one) => one.id);
      this.tell({ type: "chat_read", chat_id: id, chat_name: chat.name, message_ids: ids });
    }
    return this.chatView(chat);
  }

  // The user's calls

  start(contactId: string, kind: forms.Kind): forms.Call {
    const contact = this.contact(contactId);
    const open = this.current();
    if (open) {
      const text = `${open.id} with ${open.contact_name} is ${open.state}; only one call at a time`;
      throw new Refused("line_busy", text, { call_id: open.id, state: open.state });
    }
    return this.ring(contact, kind, "outgoing", RING_SECONDS);
  }

  pickUp(id: string): forms.Call {
    return this.connect(this.ringingIn(id));
  }

  turnDown(id: string): forms.Call {
    return this.finish(this.ringingIn(id), "declined_by_user");
  }

  end(id: string): forms.Call {
    const call = this.call(id);
    if (call.state === "ringing" && call.direction === "outgoing") {
      return this.finish(call, "cancelled");
    }
    return this.finish(this.connected(id), "ended_by_user");
  }

  /** The call, once it is sure to be connected. */
  connected(id: string): forms.Call {
    const call = this.call(id);
    if (call.state !== "connected") {
      const text =
        call.state === "ringing"
          ? `${id} still rings and is not connected`
          : `${id} has ended already: ${String(call.ending)}`;
      throw new Refused("not_connected", text, { state: call.state, ending: call.ending });
    }
    return call;
  }

  // What contacts do

  arrive(contactId: string, text: string, chatId?: string, answersId?: string): string {
    const contact = this.contact(contactId);
    const chat = chatId === undefined ? this.directChat(contact) : this.chat(chatId);
    this.mustBeIn(chat, contact);
    const message = this.add(chat, contact.id, text, answersId);
    this.tell({ type: "message_arrived", message });
    return message.id;
  }

  /** The contact has, or has read, a message of the user's and all earlier ones in its chat. */
  receive(contactId: string, messageId: string, read: boolean): void {
    const contact = this.contact(contactId);
    const message = this.messageOf(messageId);
    const chat = this.chat(message.chat_id);
    this.mustBeIn(chat, contact);
    if (message.from_id !== null) {
      throw new Refused("not_yours", `${messageId} was not written by the user`);
    }
    const changed = this.state.messages
      .slice(0, numberOf(message.id))
      .filter((one) => one.chat_id === chat.id && one.deleted_at === null)
      .filter((one) => this.mark(one, contact.id, read))
      .map((one) => this.view(one))
      .map(({ id, tick, delivered_at, read_at }) => ({ id, tick, delivered_at, read_at }));
    if (changed.length > 0) {
      const { id: chat_id, name: chat_name } = chat;
      this.tell({ type: "ticks_changed", chat_id, chat_name, messages: changed });
    }
  }

  ringUser(contactId: string, kind: forms.Kind, seconds = RING_SECONDS): forms.Call {
    const contact = this.contact(contactId);
    if (this.current() === null) {
      return this.ring(contact, kind, "incoming", seconds);
    }
    const call = this.newCall(contact, kind, "incoming", null);
    this.state.calls.push(call);
    return this.close(call, "busy");
  }

  cancel(contactId: string): forms.Call {
    return this.finish(this.callWith(contactId, "ringing", "incoming"), "cancelled");
  }

  answer(contactId: string): forms.Call {
    return this.connect(this.callWith(contactId, "ringing", "outgoing"));
  }

  decline(contactId: string): forms.Call {
    return this.finish(this.callWith(contactId, "ringing", "outgoing"), "declined_by_contact");
  }

  hangUp(contactId: string): forms.Call {
    return this.finish(this.callWith(contactId, "connected"), "ended_by_contact");
  }

  /** The open call with this contact in this state, or a refusal that says there is none. */
  callWith(
    contactId: string,
    state: forms.Call["state"],
    direction?: forms.Call["direction"],
  ): forms.Call {
    const contact = this.contact(contactId);
    const call = this.current();
    if (
      call?.contact_id !== contact.id ||
      call.state !== state ||
      (direction !== undefined && call.direction !== direction)
    ) {
      const what = [direction, "call", "with", contact.name, "is", state].filter(Boolean).join(" ");
      throw new Refused("no_such_call", `no ${what} now`);
    }
    return call;
  }

  // Time

  forward(now: string): void {
    if (now < this.state.now) {
      throw new Refused("bad_time", `time only goes forward, and it is ${this.state.now} already`);
    }
    const call = this.current();
    if (call?.state === "ringing" && call.rings_until !== null && call.rings_until <= now) {
      this.state.now = call.rings_until;
      this.ringOut(call);
    }
    this.state.now = now;
  }

  /** Whether the call that rings has run out by the real clock. */
  isRungOut(): boolean {
    return this.state.rings_out !== null && this.clock() >= this.state.rings_out;
  }

  /** Ends the ringing that has run out by the real clock. */
  settle(): void {
    const call = this.current();
    if (call && this.isRungOut()) {
      this.ringOut(call);
    }
  }

  // Inside

  private tell(news: forms.News): void {
    this.state.position += 1;
    // A copy, since the call or message it shows goes on changing.
    this.events.push(
      structuredClone({ position: this.state.position, at: this.state.now, ...news }),
    );
  }

  private chat(id: string): Chat {
    return found(byId(this.state.chats, id), "chat", id);
  }

  private messageOf(id: string): Message {
    return found(byId(this.state.messages, id), "message", id);
  }

  private directChat(contact: Contact): Chat {
    const chat = this.state.chats.find(
      (one) => one.kind === "direct" && one.contact_ids.includes(contact.id),
    );
    return found(chat, "chat with", contact.id);
  }

  private mustBeIn(chat: Chat, contact: Contact): void {
    if (!chat.contact_ids.includes(contact.id)) {
      throw new Refused("not_in_chat", `${contact.name} is not in ${chat.id}, ${chat.name}`);
    }
  }

  private mustStand(message: Message): void {
    if (message.deleted_at !== null) {
      throw new Refused("already_deleted", `${message.id} was deleted at ${message.deleted_at}`);
    }
  }

  private unread(chat: Chat): Message[] {
    return this.state.messages.filter((one) => one.chat_id === chat.id && isUnread(one));
  }

  private chatView(chat: Chat): forms.Chat {
    const newest = this.state.messages.findLast((one) => one.chat_id === chat.id);
    return {
      id: chat.id,
      kind: chat.kind,
      name: chat.name,
      members: chat.contact_ids.map((id) => ({ id, name: this.contact(id).name })),
      unread: this.unread(chat).length,
      last_message: newest ? this.view(newest) : null,
    };
  }

  private messagePage(before: string | undefined, fits: (one: Message) => boolean): forms.Messages {
    const { page: given, next_before } = page(this.state.messages, before, "message", fits);
    return { messages: given.map((one) => this.view(one)), next_before };
  }

  private author({ from_id }: Message): string {
    return from_id === null ? this.state.user.name : this.contact(from_id).name;
  }

  /** A message as it is shown. */
  private view(message: Message): forms.Message {
    const answered = message.answers_id === null ? null : this.messageOf(message.answers_id);
    const mine = message.from_id === null;
    const delivered = mine ? last(message.people.map((one) => one.delivered_at)) : null;
    const read = mine ? last(message.people.map((one) => one.read_at)) : message.read_at;
    return {
      id: message.id,
      chat_id: message.chat_id,
      chat_name: this.chat(message.chat_id).name,
      from_user: mine,
      from_id: message.from_id,
      from_name: this.author(message),
      text: standing(message),
      answers: answered && {
        id: answered.id,
        from_name: this.author(answered),
        text: standing(answered),
      },
      sent_at: message.sent_at,
      deleted_at: message.deleted_at,
      tick: tickOf(mine, delivered, read),
      delivered_at: delivered,
      read_at: read,
      unread: isUnread(message),
    };
  }

  private add(
    chat: Chat,
    from: string | null,
    text: string,
    answersId?: string,
    requestId?: string,
  ): forms.Message {
    if (answersId !== undefined) {
      const answered = this.messageOf(answersId);
      if (answered.chat_id !== chat.id) {
        const place = this.chat(answered.chat_id).name;
        throw new Refused(
          "wrong_chat",
          `${answersId} is in the chat ${place}, not in ${chat.name}`,
        );
      }
      this.mustStand(answered);
    }
    const people = from === null ? chat.contact_ids : [];
    const message = {
      id: `msg_${String(this.state.messages.length + 1)}`,
      chat_id: chat.id,
      from_id: from,
      text,
      answers_id: answersId ?? null,
      request_id: requestId ?? null,
      sent_at: this.state.now,
      deleted_at: null,
      read_at: null,
      people: people.map((id) => ({ id, delivered_at: null, read_at: null })),
    };
    this.state.messages.push(message);
    return this.view(message);
  }

  /** Marks the user's message as delivered to this person, or read; says if its tick changed. */
  private mark(message: Message, contactId: string, read: boolean): boolean {
    const receipt = message.people.find((one) => one.id === contactId);
    if (!receipt) {
      return false;
    }
    const before = this.view(message).tick;
    receipt.delivered_at ??= this.state.now;
    if (read) {
      receipt.read_at ??= this.state.now;
    }
    return this.view(message).tick !== before;
  }

  private current(): forms.Call | null {
    return this.state.calls.findLast((one) => one.state !== "ended") ?? null;
  }

  private newCall(
    contact: Contact,
    kind: forms.Kind,
    direction: forms.Call["direction"],
    ringsUntil: string | null,
  ): forms.Call {
    return {
      id: `call_${String(this.state.calls.length + 1)}`,
      contact_id: contact.id,
      contact_name: contact.name,
      chat_id: this.directChat(contact).id,
      kind,
      direction,
      state: "ringing",
      started_at: this.state.now,
      rings_until: ringsUntil,
      answered_at: null,
      ended_at: null,
      ending: null,
      missed: false,
      seconds: null,
    };
  }

  private ring(
    contact: Contact,
    kind: forms.Kind,
    direction: forms.Call["direction"],
    seconds: number,
  ): forms.Call {
    const call = this.newCall(contact, kind, direction, later(this.state.now, seconds));
    this.state.calls.push(call);
    this.state.rings_out = this.clock() + seconds * 1000;
    this.tell({ type: "call_ringing", call });
    return call;
  }

  /** The call, once it is sure that it came in and still rings. */
  private ringingIn(id: string): forms.Call {
    const call = this.call(id);
    if (call.direction === "outgoing") {
      const text = `the user started ${id}, so only ${call.contact_name} can answer it; end takes it back`;
      throw new Refused("wrong_side", text);
    }
    if (call.state !== "ringing") {
      const how =
        call.state === "ended" ? `it has ended: ${String(call.ending)}` : "it was picked up";
      const details = { state: call.state, ending: call.ending };
      throw new Refused("not_ringing", `${id} no longer rings; ${how}`, details);
    }
    return call;
  }

  private connect(call: forms.Call): forms.Call {
    call.state = "connected";
    call.answered_at = this.state.now;
    this.state.rings_out = null;
    this.tell({ type: "call_answered", call });
    return call;
  }

  private ringOut(call: forms.Call): void {
    this.finish(call, call.direction === "incoming" ? "missed" : "not_answered");
  }

  /** Ends the open call. */
  private finish(call: forms.Call, ending: forms.Ending): forms.Call {
    this.state.rings_out = null;
    return this.close(call, ending);
  }

  private close(call: forms.Call, ending: forms.Ending): forms.Call {
    call.state = "ended";
    call.ended_at = this.state.now;
    call.ending = ending;
    call.missed = call.direction === "incoming" && ["missed", "busy", "cancelled"].includes(ending);
    call.seconds = call.answered_at === null ? null : between(call.answered_at, call.ended_at);
    this.tell({ type: "call_ended", call });
    return call;
  }
}

function isUnread(message: Message): boolean {
  return message.from_id !== null && message.read_at === null;
}

/** The text as long as the message stands. */
export function standing(message: Message): string {
  return message.deleted_at === null ? message.text : "";
}

function tickOf(mine: boolean, delivered: string | null, read: string | null): forms.Tick | null {
  if (!mine) {
    return null;
  }
  return read ? "read" : delivered ? "delivered" : "sent";
}
