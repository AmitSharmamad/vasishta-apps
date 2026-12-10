/** The API file for the WebSocket: AsyncAPI 3.0, made from the same shapes that check the requests. */

import type { Deed } from "./client.ts";
import { news, OpenCall, Call, type News } from "./forms.ts";
import { Address, Signal } from "./live.ts";
import { Problem } from "./openapi.ts";
import { choice, flag, form, nullable, said, text, time, whole, type Form } from "./shapes.ts";

const NOW = "2027-03-22T08:00:00Z";

const arrived = {
  id: "msg_12",
  chat_id: "chat_3",
  chat_name: "Anna Berg",
  from_user: false,
  from_id: "con_3",
  from_name: "Anna Berg",
  text: "Are you at home?",
  answers: null,
  sent_at: NOW,
  deleted_at: null,
  tick: null,
  delivered_at: null,
  read_at: null,
  unread: true,
};
const own = { ...arrived, from_user: true, from_id: null, from_name: "Kim Lund", unread: false };
const ringing = {
  id: "call_12",
  contact_id: "con_3",
  contact_name: "Anna Berg",
  chat_id: "chat_3",
  kind: "voice",
  direction: "incoming",
  state: "ringing",
  started_at: NOW,
  rings_until: "2027-03-22T08:00:30Z",
  answered_at: null,
  ended_at: null,
  ending: null,
  missed: false,
  seconds: null,
} as const;
const connected = { ...ringing, state: "connected", answered_at: NOW } as const;

/** Each type of event: what it means, and an example of what it tells. */
const EVENTS: { [One in News as One["type"]]: [string, Omit<One, "type">] } = {
  message_arrived: ["A contact wrote a message.", { message: arrived }],
  message_sent: [
    "The user wrote a message, from any device or program.",
    { message: { ...own, text: "Yes, come over.", tick: "sent" } },
  ],
  ticks_changed: [
    "Messages of the user's were delivered or read; in a group, by everyone.",
    {
      chat_id: "chat_3",
      chat_name: "Anna Berg",
      messages: [{ id: "msg_13", tick: "read", delivered_at: NOW, read_at: NOW }],
    },
  ],
  message_deleted: [
    "The user deleted a message for everyone.",
    { message: { ...own, text: "", tick: "sent", deleted_at: NOW } },
  ],
  chat_read: [
    "The user read a chat, on any device or program.",
    { chat_id: "chat_3", chat_name: "Anna Berg", message_ids: ["msg_12"] },
  ],
  call_ringing: [
    "A call began to ring. When direction is incoming the contact calls the user: answer or " +
      "decline it with its id. It rings for as many seconds of real time as rings_until is after " +
      "started_at, 30 unless the caller chose otherwise. When direction is outgoing the user " +
      "called, and the contact has to pick up.",
    { call: ringing },
  ],
  call_answered: ["The call was picked up and is connected now.", { call: connected }],
  call_ended: [
    "The call ended; ending says how. A contact who rang while there was another call has only " +
      "this event, with the ending busy.",
    {
      call: { ...connected, state: "ended", ended_at: NOW, ending: "ended_by_contact", seconds: 0 },
    },
  ],
};

const REQUESTS: Record<string, object> = {
  answer: { call_id: "call_12" },
  decline: { call_id: "call_12" },
  end: { call_id: "call_12" },
  call: { contact_id: "con_3", kind: "voice" },
  take_media: { call_id: "call_12" },
  signal: { round: 1, signal: { candidate: "candidate:1 1 udp 2122 127.0.0.1 50000 typ host" } },
};

/** One kind of message on the socket. */
interface Described {
  summary: string;
  shape: Form<unknown>;
  example: object;
}

function events(): Record<string, Described> {
  const all = Object.entries(EVENTS).map(([type, [summary, example]]): [string, Described] => {
    const { must } = news[type as keyof typeof news];
    const position = said("Counts up by one with each event; keep the last one you saw", whole(1));
    const shape = form({ type: choice(type), position, at: time, ...must });
    return [type, { summary, shape, example: { type, position: 41, at: NOW, ...example } }];
  });
  return Object.fromEntries(all);
}

const id = said("A whole number from 0, or a text of 1 to 100 characters, that you choose", {
  schema: { type: ["integer", "string"] },
  read: (given: unknown) => given,
});

/** What the server sends that is no event: it has no position and is never sent again. */
const OTHERS: Record<string, Described> = {
  hello: {
    summary:
      "The first message on every connection. call is the one that rings or is connected now, or " +
      "null. position is that of the last event: with after in the address, the events you missed " +
      "follow, up to this position.",
    shape: form({
      type: choice("hello"),
      reset_id: said(
        "Stays the same until all data is reset. Give it back in the address with after",
        text(),
      ),
      position: whole(0),
      now: said("The time in the app", time),
      user: form({ name: text(), phone: text(), time_zone: text() }),
      call: nullable(OpenCall),
    }),
    example: {
      type: "hello",
      reset_id: "reset_1",
      position: 40,
      now: NOW,
      user: { name: "Kim Lund", phone: "+49 171 0000001", time_zone: "Europe/Berlin" },
      call: { ...ringing, seconds_left: 21 },
    },
  },
  reply: {
    summary:
      "The one reply to each request, with its id. ok says whether it was done. If not, error has " +
      "a code and a message that says what is wrong, and nothing was changed. The events a " +
      "request causes come before its reply.",
    shape: form(
      {
        type: choice("reply"),
        id: said("The request's id; null if it had none", nullable(id)),
        ok: flag,
      },
      {
        call: said("The call as it is now, when ok; not for signal", Call),
        error: said("Only when not ok", Problem),
      },
    ),
    example: { type: "reply", id: 1, ok: true, call: connected },
  },
  reset: {
    summary:
      "All data was put back to an earlier state, and the server closes the connection with code " +
      "4001. Read everything again and connect without after and reset_id.",
    shape: form({ type: choice("reset") }),
    example: { type: "reset" },
  },
  media_ready: {
    summary:
      "Only after take_media: both ends of the call's sound and picture are there. Begin a new " +
      "WebRTC connection for this round; with offer true make the offer, with false wait for it.",
    shape: form({
      type: choice("media_ready"),
      call_id: text(),
      round: said("Give it with each signal", whole(1)),
      offer: flag,
    }),
    example: { type: "media_ready", call_id: "call_12", round: 1, offer: true },
  },
  signal: {
    summary: "Only after take_media: a WebRTC signal from the other end.",
    shape: form({ type: choice("signal"), call_id: text(), ...Signal.must }),
    example: { type: "signal", call_id: "call_12", ...REQUESTS["signal"] },
  },
  media_gone: {
    summary:
      "Only after take_media: the other end left, and the call goes on. media_ready comes when it " +
      "is back.",
    shape: form({ type: choice("media_gone"), call_id: text() }),
    example: { type: "media_gone", call_id: "call_12" },
  },
};

function requests(deeds: Record<string, Deed>): Record<string, Described> {
  const all = Object.entries(deeds).map(([name, { summary, fields }]): [string, Described] => {
    const shape = form({ id, do: choice(name), ...fields.must }, fields.may);
    const example = { id: 1, do: name, ...REQUESTS[name] };
    return [`do_${name}`, { summary: `${summary}.`, shape, example }];
  });
  return Object.fromEntries(all);
}

/** Every kind of message on the socket by name: what the server sends, and what it takes. */
export function messages(deeds: Record<string, Deed>): {
  sent: Record<string, Described>;
  taken: Record<string, Described>;
} {
  return { sent: { ...OTHERS, ...events() }, taken: requests(deeds) };
}

export function asyncapi(address: string, deeds: Record<string, Deed>): object {
  const { sent, taken } = messages(deeds);
  const all = Object.entries({ ...sent, ...taken }).map(([name, { summary, shape, example }]) => [
    name,
    {
      name,
      summary,
      contentType: "application/json",
      payload: shape.schema,
      examples: [{ payload: example }],
    },
  ]);
  const refs = (names: object, at: string): object[] =>
    Object.keys(names).map((name) => ({ $ref: `${at}/messages/${name}` }));
  const channel = "#/channels/live";
  const { reply, ...told } = sent;
  return {
    asyncapi: "3.0.0",
    info: {
      title: "Pigeon live",
      version: "1.0.0",
      description:
        "One WebSocket for what happens now in the user's messages and calls, and for acting on " +
        `calls. ${address}/openapi.json describes the rest: reading, searching and sending ` +
        "messages, and past calls. First call POST /live-ticket there with the bearer token and " +
        "connect to the url it gives within 30 seconds. All messages are JSON texts. The server " +
        "says hello, then sends each event once, in order, with a position that counts up. After " +
        "a lost connection get a new ticket and add after=<last position you saw> and " +
        "reset_id=<the one from hello> to the address to get what you missed; if the data was " +
        "reset meanwhile, that is refused as bad_position. A text that is not UTF-8 closes the " +
        "connection with code 1007, and one over 64,000 bytes with 1009. Objects and lists in a " +
        "request, its signal included, may be nested 100 levels deep at most, the request itself " +
        'counted. To act on a call send {"id": ..., "do": ...}; each request gets ' +
        "one reply with its id. There is one call at a time, and it goes on when a connection is " +
        "lost. take_media, signal, media_ready and media_gone are only for clients with sound and " +
        "picture: without them a call is picked up and ended all the same.",
    },
    servers: {
      pigeon: {
        host: new URL(address).host,
        protocol: "ws",
        security: [{ $ref: "#/components/securitySchemes/ticket" }],
      },
    },
    channels: {
      live: {
        address: "/live",
        summary: "Events from the server, requests from the client, and their replies",
        messages: Object.fromEntries(all) as object,
        bindings: { ws: { method: "GET", query: Address.schema } },
      },
    },
    operations: {
      tell: {
        action: "send",
        channel: { $ref: channel },
        summary: "The server tells the client what happens",
        messages: refs(told, channel),
      },
      ask: {
        action: "receive",
        channel: { $ref: channel },
        summary: "The client asks for something and gets one reply",
        messages: refs(taken, channel),
        reply: { channel: { $ref: channel }, messages: refs({ reply }, channel) },
      },
    },
    components: {
      securitySchemes: {
        ticket: {
          type: "httpApiKey",
          in: "query",
          name: "ticket",
          description:
            "From POST /live-ticket of the REST API; for one connection, within 30 seconds",
        },
      },
    },
  };
}
