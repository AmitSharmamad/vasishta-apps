/** The form and limits of everything given to the app and everything it shows. */

import { Refused } from "./errors.ts";
import {
  anything,
  choice,
  filled,
  flag,
  form,
  list,
  nullable,
  oneOf,
  said,
  text,
  time,
  whole,
  type Of,
  type Shape,
} from "./shapes.ts";

const id = text();

export const Kind = choice("voice", "video");
export type Kind = Of<typeof Kind>;

export const Contact = form({
  id: said("Such as con_3", id),
  name: text(),
  phone: text(),
  note: said("Who this is to the user, such as Mum", text()),
  chat_id: said("The chat with this person alone", id),
});
export type Contact = Of<typeof Contact>;

const Tick = choice("sent", "delivered", "read");
export type Tick = Of<typeof Tick>;

const Answered = form({
  id,
  from_name: text(),
  text: said("Empty when that message was deleted", text()),
});

const message = {
  id: said("Such as msg_12", id),
  chat_id: id,
  chat_name: text(),
  from_user: said("True when the user wrote it", flag),
  from_id: said("The contact who wrote it; null when the user did", nullable(id)),
  from_name: text(),
  text: said("Empty when the message was deleted", text()),
  answers: said("The earlier message this one answers, or null", nullable(Answered)),
  sent_at: time,
  deleted_at: nullable(time),
  tick: said(
    "How far a message of the user's got: delivered or read only when that holds for everyone " +
      "else in the chat. Null for a received message",
    nullable(Tick),
  ),
  delivered_at: said(
    "When the last of the others had the user's message; null for a received message",
    nullable(time),
  ),
  read_at: said(
    "When the last of the others had read the user's message, or when the user had read a " +
      "received one",
    nullable(time),
  ),
  unread: said("True for a received message the user has not read", flag),
};
export const Message = form(message);
export type Message = Of<typeof Message>;

const Receipt = form({
  id: said("The contact's id", id),
  name: text(),
  delivered_at: nullable(time),
  read_at: nullable(time),
});

export const MessageDetail = form({
  ...message,
  people: said(
    "How far the user's message got with each other person in the chat; empty for a received one",
    list(Receipt),
  ),
});
export type MessageDetail = Of<typeof MessageDetail>;

export const Chat = form({
  id: said("Such as chat_3", id),
  kind: choice("direct", "group"),
  name: said("The other person's name, or the group's", text()),
  members: said("Everyone in it but the user", list(form({ id, name: text() }))),
  unread: said("How many received messages the user has not read", whole(0)),
  last_message: nullable(Message),
});
export type Chat = Of<typeof Chat>;

const Ending = choice(
  "ended_by_user",
  "ended_by_contact",
  "declined_by_user",
  "declined_by_contact",
  "missed",
  "not_answered",
  "cancelled",
  "busy",
);
export type Ending = Of<typeof Ending>;

const call = {
  id: said("Such as call_12", id),
  contact_id: id,
  contact_name: text(),
  chat_id: said("The chat with this contact", id),
  kind: Kind,
  direction: said(
    "incoming when the contact rang, outgoing when the user did",
    choice("incoming", "outgoing"),
  ),
  state: choice("ringing", "connected", "ended"),
  started_at: said("When it began to ring", time),
  rings_until: said("When it stops ringing; null for a busy call", nullable(time)),
  answered_at: nullable(time),
  ended_at: nullable(time),
  ending: said(
    "How it ended, null until then. missed: an incoming call rang out. not_answered: an outgoing " +
      "call rang out. cancelled: the caller took it back while it rang. busy: the contact rang " +
      "while the user had another call",
    nullable(Ending),
  ),
  missed: said(
    "True for an incoming call that ended as missed, busy or cancelled; false for all others",
    flag,
  ),
  seconds: said("Its length from answered to ended; null when it has none", nullable(whole(0))),
};
export const Call = form(call);
export type Call = Of<typeof Call>;

export const OpenCall = form(call, {
  seconds_left: said("Only while it rings: how many real seconds it still rings", whole(0)),
});
export type OpenCall = Of<typeof OpenCall>;

const nextBefore = said("Give it as before to get the next ones; null when there are no more", {
  ...nullable(id),
});
export const Messages = form({ messages: list(Message), next_before: nextBefore });
export type Messages = Of<typeof Messages>;
export const Calls = form({ calls: list(Call), next_before: nextBefore });
export type Calls = Of<typeof Calls>;

/** What each type of event tells, beside its type, position and time. */
export const news = {
  message_arrived: form({ message: Message }),
  message_sent: form({ message: Message }),
  ticks_changed: form({
    chat_id: id,
    chat_name: text(),
    messages: said(
      "The user's messages whose tick changed, as they are now",
      list(
        form({ id, tick: nullable(Tick), delivered_at: nullable(time), read_at: nullable(time) }),
      ),
    ),
  }),
  message_deleted: form({ message: Message }),
  chat_read: form({
    chat_id: id,
    chat_name: text(),
    message_ids: said("The received messages that were unread until now", list(id)),
  }),
  call_ringing: form({ call: Call }),
  call_answered: form({ call: Call }),
  call_ended: form({ call: Call }),
};
export type News = {
  [Type in keyof typeof news]: { type: Type } & Of<(typeof news)[Type]>;
}[keyof typeof news];
export type Event = { position: number; at: string } & News;

const words = filled(4000);
const more = {
  answers_id: said("The id of an earlier message of this chat that this one answers", id),
  request_id: said(
    "An id you choose. The same one sent again sends nothing and gives the first message back",
    text(1, 100),
  ),
};
export const NewMessage = form({ text: words }, more);
export type NewMessage = Of<typeof NewMessage>;

/** What a contact does, each with the contact_id of who does it. */
export const happenings = {
  message: form({ contact_id: id, text: words }, { chat_id: id, answers_id: id }),
  delivered: form({ contact_id: id, message_id: id }),
  read: form({ contact_id: id, message_id: id }),
  ring: form({ contact_id: id, kind: Kind }, { ring_seconds: whole(1, 600) }),
  cancel: form({ contact_id: id }),
  answer: form({ contact_id: id }),
  decline: form({ contact_id: id }),
  hang_up: form({ contact_id: id }),
};
export const Happening = oneOf("name", happenings);
export type Happening = Of<typeof Happening>;

/** What contacts and the user did, as the history of the starting data tells it. */
const Deed = oneOf("name", {
  ...happenings,
  send: form({ chat_id: id, text: words }, more),
  delete: form({ message_id: id }),
  read_chat: form({ chat_id: id }),
  call: form({ contact_id: id, kind: Kind }),
  pick_up: form({ call_id: id }),
  turn_down: form({ call_id: id }),
  end: form({ call_id: id }),
});
export type Deed = Of<typeof Deed>;

const Entry: Shape<{ at: string; deed: Deed }> = {
  schema: {},
  read: (given, at) => {
    const { at: when, ...rest } = anything.read(given, at);
    return { at: time.read(when, `${at}.at`), deed: Deed.read(rest, at) };
  },
};

/** Whatever is wrong with the history is bad_data, whether its form or what it tells. */
const History: Shape<Of<typeof Entry>[]> = {
  schema: {},
  read: (given, at) => {
    try {
      return list(Entry).read(given, at);
    } catch (error) {
      throw error instanceof Refused ? new Refused("bad_data", error.message) : error;
    }
  },
};

const name = filled(100);
export const Data = form({
  now: time,
  user: form({ name, email: name, phone: name, time_zone: name }),
  contacts: list(form({ name, phone: name, note: text(0, 100) })),
  groups: list(form({ name, contact_ids: list(id) })),
  history: History,
});
export type Data = Of<typeof Data>;
