/** The API the agent calls: REST for everything that can wait, and the door to the WebSocket. */

import { asyncapi } from "./asyncapi.ts";
import * as forms from "./forms.ts";
import { route, type Given, type Serving } from "./http.ts";
import { deeds, live } from "./live.ts";
import type { Media } from "./media.ts";
import { openapi, type Operation } from "./openapi.ts";
import { filled, flag, form, list, said, text, whole, written, type Shape } from "./shapes.ts";
import { TICKET_SECONDS, type SignIn } from "./signin.ts";
import type { Store } from "./store.ts";

/** An operation: how it is described, and what it does once the request has the right form. */
function operation<Query = object, Body = object>(
  one: Pick<Operation, "method" | "path" | "name" | "summary" | "description" | "answer"> & {
    status?: number;
    query?: Shape<Query>;
    body?: Shape<Body>;
    act: (given: Given<Query, Body>) => unknown;
  },
): Operation {
  return { ...one, ...route(one) };
}

const beforeMessage = said("The next_before of the last answer, a message's id", text());
const beforeCall = said("The next_before of the last answer, a call's id", text());

function operations(store: Store, signin: SignIn, address: string): Operation[] {
  return [
    operation({
      method: "GET",
      path: "/contacts",
      name: "list_contacts",
      summary: "List everyone the user knows, with phone numbers",
      description:
        "Gives every contact with its id (such as con_3), name, phone, a note that says who it is " +
        "to the user, such as Mum, and chat_id, the chat with that person alone.",
      answer: form({ contacts: list(forms.Contact) }),
      act: () => ({ contacts: store.read((phone) => phone.contacts()) }),
    }),
    operation({
      method: "GET",
      path: "/chats",
      name: "list_chats",
      summary: "List all chats, with the last message and how many are unread",
      description:
        "Gives every chat, the one with the newest message first. kind is direct for a chat with " +
        "one person and group for a group. members are the others in it. unread counts the " +
        "received messages the user has not read. Listing and reading messages over this API " +
        "does not mark them as read.",
      answer: form({ chats: list(forms.Chat) }),
      act: () => ({ chats: store.read((phone) => phone.chats()) }),
    }),
    operation({
      method: "GET",
      path: "/chats/{id}/messages",
      name: "list_messages",
      summary: "Read the messages of one chat, newest first",
      description:
        "Takes a chat's id, such as chat_3, and gives 50 messages at most. While next_before is " +
        "not null there are earlier ones: ask again with before set to it. from_user is true for " +
        "the user's own messages; their tick is sent, delivered or read, and in a group it counts " +
        "only when it holds for all others. unread is true for a received message the user has " +
        "not read. answers is the earlier message that this one answers. A deleted message has " +
        "deleted_at and an empty text. Times are in UTC.",
      query: form({}, { before: beforeMessage }),
      answer: forms.Messages,
      act: ({ id, query }) => store.read((phone) => phone.messages(id, query.before)),
    }),
    operation({
      method: "POST",
      path: "/chats/{id}/messages",
      name: "send_message",
      summary: "Send a message to a person or a group",
      description:
        "Takes a chat's id, such as chat_3: for one person it is the contact's chat_id. text has 1 " +
        "to 4,000 characters of plain text. answers_id is the id of a message of the same chat " +
        "that this one answers; leave it out for an ordinary message. request_id is an id you " +
        "choose, up to 100 characters: when you are not sure that a message went out, send it " +
        "again with the same request_id, and it goes out only once. A message is sent at once; it " +
        "can be deleted for 60 minutes but not changed.",
      status: 201,
      body: forms.NewMessage,
      answer: forms.Message,
      act: ({ id, body }) => store.write((phone) => phone.send(id, body)),
    }),
    operation({
      method: "POST",
      path: "/chats/{id}/read",
      name: "mark_chat_read",
      summary: "Mark all messages of a chat as read",
      description:
        "Takes a chat's id, such as chat_3, and no body. The others can see that the user has read " +
        "their messages. This can't be undone. It gives the chat as it is then.",
      answer: forms.Chat,
      act: ({ id }) => store.write((phone) => phone.readChat(id)),
    }),
    operation({
      method: "GET",
      path: "/messages",
      name: "search_messages",
      summary: "Search messages by their words, in all chats or in one",
      description:
        "Finds messages whose text holds every word of q, in any order, newest first, 50 at most. " +
        "A word may be part of a longer one, so hik finds hiking. Capitals and accents don't " +
        "matter. Names are not searched: use chat_id, such as chat_3, for one chat. While " +
        "next_before is not null there are earlier ones: ask again with the same fields and before " +
        "set to it. Deleted messages are not found.",
      query: form(
        { q: said("One or more words", filled(200)) },
        { chat_id: text(), before: beforeMessage },
      ),
      answer: forms.Messages,
      act: ({ query }) => store.read((phone) => phone.search(query.q, query.chat_id, query.before)),
    }),
    operation({
      method: "GET",
      path: "/messages/{id}",
      name: "get_message",
      summary: "See one message, and who in the chat has got and read it",
      description:
        "Takes a message's id, such as msg_12. For a message of the user's, people lists each " +
        "other person in the chat with delivered_at and read_at, null as long as they have not " +
        "got or read it. For a received message people is empty.",
      answer: forms.MessageDetail,
      act: ({ id }) => store.read((phone) => phone.message(id)),
    }),
    operation({
      method: "DELETE",
      path: "/messages/{id}",
      name: "delete_message",
      summary: "Delete a message of the user's for everyone, within 60 minutes",
      description:
        "Takes a message's id, such as msg_12. Only the user's own messages can be deleted, until " +
        "60 minutes after they were sent. The text is gone for everyone in the chat, and an empty " +
        "message with deleted_at stays in its place. This can't be undone.",
      answer: forms.Message,
      act: ({ id }) => store.write((phone) => phone.delete(id)),
    }),
    operation({
      method: "GET",
      path: "/calls",
      name: "list_calls",
      summary: "List voice and video calls, newest first; only missed ones if wanted",
      description:
        "Gives 50 calls at most, one that rings or is connected now included. contact_id, such as " +
        "con_3, gives only calls with that person. missed true gives only incoming calls the user " +
        "missed, which rang out, were taken back by the caller, or came while the user had another " +
        "call; missed false gives only the others. ending says how a call ended, and seconds how " +
        "long it lasted. While next_before is not null there are earlier ones: ask again with the " +
        "same fields and before set to it.",
      query: form({}, { contact_id: text(), missed: written(flag), before: beforeCall }),
      answer: forms.Calls,
      act: ({ query }) =>
        store.read((phone) => phone.calls(query.contact_id, query.missed, query.before)),
    }),
    operation({
      method: "GET",
      path: "/calls/{id}",
      name: "get_call",
      summary: "See one call: with whom, whether it rings, is connected or has ended, and how",
      description:
        "Takes a call's id, such as call_12. Starting, picking up, declining and ending a call go " +
        "over the WebSocket: see POST /live-ticket.",
      answer: forms.Call,
      act: ({ id }) => store.read((phone) => phone.call(id)),
    }),
    operation({
      method: "POST",
      path: "/live-ticket",
      name: "get_live_ticket",
      summary: "Get a ticket for the WebSocket, to ring someone, pick up, decline or end a call",
      description:
        "Takes no body. Gives url, the whole WebSocket address with a new ticket in it. Connect " +
        "within 30 seconds; a ticket opens one connection. Add &after= and the last position you " +
        "saw, and &reset_id= from the hello message, to get everything missed since. The server sends every new message and call as it " +
        'happens. Send {"id": 1, "do": "call", "contact_id": "con_3", "kind": "voice"} to ring ' +
        'someone, and {"id": 2, "do": "answer", "call_id": "call_12"} to pick up; do can also be ' +
        `decline or end. ${address}/asyncapi.json describes all of it.`,
      status: 201,
      answer: form({
        ticket: text(),
        url: said("The address to connect to, with the ticket in it", text()),
        expires_in: said("How many seconds the ticket lives", whole(0)),
      }),
      act: () => {
        const ticket = signin.ticket();
        const url = new URL("/live", address);
        url.protocol = "ws:";
        url.searchParams.set("ticket", ticket);
        return { ticket, url: url.href, expires_in: TICKET_SECONDS };
      },
    }),
  ];
}

export function api(
  store: Store,
  signin: SignIn,
  media: Media,
  address: string,
): Pick<Serving, "routes" | "doors" | "now"> {
  const all = operations(store, signin, address);
  const rest = openapi(address, all);
  const socket = asyncapi(address, deeds(store, media));
  const guard = (authorization: string | undefined): void => {
    signin.check(authorization);
  };
  return {
    now: () => store.read((phone) => phone.state.now),
    routes: [
      ...all.map((one) => ({ ...one, guard })),
      route({ method: "GET", path: "/openapi.json", act: () => rest }),
      route({ method: "GET", path: "/asyncapi.json", act: () => socket }),
    ],
    doors: [live(store, signin, media)],
  };
}
