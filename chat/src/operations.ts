/** The operations of the API: what each takes, what it gives back, and what it is for. */

import * as z from "zod";
import * as chat from "./chat.ts";
import { number, page } from "./pages.ts";
import type { Page } from "./pages.ts";
import { parse, placed } from "./parse.ts";
import {
  EMOJI,
  EVENTS,
  KINDS,
  STATUSES,
  person,
  shownConversation,
  shownMessage,
  shownScheduled,
  webhook,
} from "./shapes.ts";
import type { Message, State } from "./shapes.ts";
import type { Store } from "./store.ts";
import { plain, signs, words } from "./text.ts";
import { removeWebhook } from "./webhooks.ts";
import type { Sender } from "./webhooks.ts";

export interface Operation {
  method: "GET" | "POST" | "PATCH" | "DELETE";
  path: string;
  name: string;
  summary: string;
  description: string;
  given: z.ZodObject;
  reply: z.ZodObject;
  /** `raw` holds the fields as they came, and `id` what stands in the path for {id}. */
  run: (raw: object, id: string) => object | Promise<object>;
}

const choice = z.enum(["true", "false"]).transform((word) => word === "true");
const cursor = z
  .string()
  .optional()
  .describe("The next_cursor of the page before, to get the next one");
const text = z.string().describe("Plain text, 1 to 4000 characters; @maya mentions Maya");

/** Where a message goes and what it says; the same for one sent now and one sent later. */
const draft = {
  to: z
    .string()
    .optional()
    .describe(
      "For a new message: a conversation's id, like ch_2 or dm_1, or the email of a person for a " +
        "direct message. Leave it out for a reply",
    ),
  thread: z
    .string()
    .optional()
    .describe("For a reply: the id of any message in the thread. Leave it out for a new message"),
  text,
  also_in_conversation: choice
    .optional()
    .describe("Only for a reply: true also shows it in the conversation itself"),
};

function isWebAddress(url: string): boolean {
  return (url.startsWith("http://") || url.startsWith("https://")) && URL.canParse(url);
}

function isEachOnce(values: string[]): boolean {
  return new Set(values).size === values.length;
}

/** Ties what an operation takes and gives back to the types of what it does. */
function operation<Given extends z.ZodObject, Reply extends z.ZodObject>(
  one: Omit<Operation, "given" | "reply" | "run"> & {
    given: Given;
    reply: Reply;
    act: (given: z.output<Given>, id: string) => z.input<Reply> | Promise<z.input<Reply>>;
  },
): Operation {
  const { act, ...rest } = one;
  return { ...rest, run: (raw, id) => act(parse(one.given, raw), id) };
}

const next_cursor = z.string().nullable().describe("Null on the last page");
const nothing = z.strictObject({});

/** Messages from new to old. */
function newest(one: Message): [number, number] {
  return [-number(one.id), 0];
}

function showMessages(
  state: State,
  { items, next_cursor }: Page<Message>,
): {
  messages: z.input<typeof shownMessage>[];
  next_cursor: string | null;
} {
  return { messages: items.map((one) => chat.showMessage(state, one)), next_cursor };
}

function reading(store: Store): Operation[] {
  return [
    operation({
      method: "GET",
      path: "/people",
      name: "list_people",
      summary: "List the people of the team",
      description:
        "Everyone in the team, you included, with their full name, email, role, time zone and " +
        "working hours in that time zone.",
      given: z.strictObject({ cursor }),
      reply: z.object({ people: z.array(person), next_cursor }),
      act: (given) =>
        store.read((state) => {
          const { items, next_cursor } = page(
            state.people,
            (one) => [state.people.indexOf(one), 0],
            "people",
            given.cursor,
          );
          return { people: items, next_cursor };
        }),
    }),
    operation({
      method: "GET",
      path: "/conversations",
      name: "list_conversations",
      summary: "List the channels and your direct conversations",
      description:
        "Every channel, also those you are not in, and then your direct conversations with one " +
        "person each. Use it to find a channel's id by its name. `member` says whether you are in it.",
      given: z.strictObject({
        kind: z.enum(KINDS).optional().describe("Only channels, or only direct conversations"),
        cursor,
      }),
      reply: z.object({ conversations: z.array(shownConversation), next_cursor }),
      act: ({ kind, cursor }) =>
        store.read((state) => {
          const { items, next_cursor } = page(
            state.conversations.filter((one) => (kind ?? one.kind) === one.kind),
            (one) => [KINDS.indexOf(one.kind), number(one.id)],
            `conversations ${kind ?? ""}`,
            cursor,
          );
          const conversations = items.map((one) => chat.showConversation(state, one));
          return { conversations, next_cursor };
        }),
    }),
    operation({
      method: "GET",
      path: "/conversations/{id}/messages",
      name: "list_messages",
      summary: "Read the messages of a channel or a direct conversation",
      description:
        "The messages of one conversation, newest first. Replies in threads are left out unless " +
        "they were also sent to the conversation; a message with `replies` above 0 has a thread, " +
        "to be read with GET /messages/{id}/thread. Works for every channel, also one you are not in.",
      given: z.strictObject({ cursor }),
      reply: z.object({ messages: z.array(shownMessage), next_cursor }),
      act: ({ cursor }, id) =>
        store.read((state) =>
          showMessages(state, page(chat.listed(state, id), newest, `messages ${id}`, cursor)),
        ),
    }),
    operation({
      method: "GET",
      path: "/messages/{id}/thread",
      name: "read_thread",
      summary: "Read a thread, or a single message",
      description:
        "The thread that a message belongs to: its first message under `first`, then the replies, " +
        "oldest first. The id may be that of the first message or of any reply. A message with no " +
        "thread comes back alone.",
      given: z.strictObject({ cursor }),
      reply: z.object({ first: shownMessage, replies: z.array(shownMessage), next_cursor }),
      act: ({ cursor }, id) =>
        store.read((state) => {
          const { first, replies } = chat.thread(state, id);
          const { items, next_cursor } = page(
            replies,
            (one) => [number(one.id), 0],
            `thread ${first.id}`,
            cursor,
          );
          return {
            first: chat.showMessage(state, first),
            replies: items.map((one) => chat.showMessage(state, one)),
            next_cursor,
          };
        }),
    }),
    operation({
      method: "GET",
      path: "/search",
      name: "search_messages",
      summary: "Search messages and replies",
      description:
        "Messages and replies that hold every word of `q`, in any order, newest first, from every " +
        "channel and all your direct conversations. A word is also found inside a longer one. " +
        "Capital letters and accents make no difference, and no sign has a special meaning. " +
        "Search for @maya to find where Maya is mentioned.",
      given: z.strictObject({
        q: z
          .string()
          .refine((q) => signs(q).length <= 200, "has more than 200 characters")
          .refine((q) => words(plain(q)).length > 0, "has no word in it")
          .describe("The words to look for, 200 characters at most"),
        author: z.string().optional().describe("Only messages by the person with this email"),
        conversation_id: z
          .string()
          .optional()
          .describe("Only this conversation, like ch_2 or dm_1"),
        cursor,
      }),
      reply: z.object({ messages: z.array(shownMessage), next_cursor }),
      act: ({ cursor, ...asked }) =>
        store.read((state) => {
          const call = `search ${JSON.stringify([asked.q, asked.author?.toLowerCase(), asked.conversation_id])}`;
          return showMessages(state, page(chat.search(state, asked), newest, call, cursor));
        }),
    }),
    operation({
      method: "GET",
      path: "/scheduled",
      name: "list_scheduled",
      summary: "List your scheduled messages",
      description:
        "Your scheduled messages of every status, the earliest `send_at` first: waiting, sent, " +
        "cancelled, or failed, with the reason under `failure`.",
      given: z.strictObject({
        status: z.enum(STATUSES).optional().describe("Only those with this status"),
        cursor,
      }),
      reply: z.object({ scheduled: z.array(shownScheduled), next_cursor }),
      act: ({ status, cursor }) =>
        store.read((state) => {
          const { items, next_cursor } = page(
            chat.bySendAt(state.scheduled).filter((one) => (status ?? one.status) === one.status),
            (one) => [Date.parse(one.send_at), number(one.id)],
            `scheduled ${status ?? ""}`,
            cursor,
          );
          return { scheduled: items.map((one) => chat.showScheduled(state, one)), next_cursor };
        }),
    }),
  ];
}

/** Every change here is made as the user. */
function changing(store: Store): Operation[] {
  const changed = z.object({ message: shownMessage });
  return [
    operation({
      method: "POST",
      path: "/messages",
      name: "send_message",
      summary: "Send a message or a reply now",
      description:
        "Sends at once, as you. Give `to` for a new message in a channel or to a person, or " +
        "`thread` for a reply in a thread, never both. You must be in the channel. An email in " +
        "`to` opens the direct conversation if there is none yet.",
      given: placed(z.strictObject(draft)),
      reply: changed,
      act: (given) =>
        store.write((state) => ({
          message: chat.showMessage(state, chat.send(state, state.user, given)),
        })),
    }),
    operation({
      method: "PATCH",
      path: "/messages/{id}",
      name: "edit_message",
      summary: "Change the text of your own message",
      description:
        "Replaces the whole text of a message or reply that you wrote, and marks it as edited. " +
        "Others' messages can't be changed.",
      given: z.strictObject({ text }),
      reply: changed,
      act: (given, id) =>
        store.write((state) => {
          chat.edit(state, state.user, id, given.text);
          return { message: chat.showMessage(state, chat.found(state.messages, id, "message")) };
        }),
    }),
    operation({
      method: "DELETE",
      path: "/messages/{id}",
      name: "delete_message",
      summary: "Delete your own message",
      description:
        "Deletes a message or reply that you wrote, for everyone and for good. If it is the first " +
        "of a thread with replies, the replies stay and an empty place marked `deleted` is left.",
      given: nothing,
      reply: nothing,
      act: (given, id) =>
        store.write((state) => {
          chat.remove(state, state.user, id);
          return given;
        }),
    }),
    operation({
      method: "POST",
      path: "/messages/{id}/reactions",
      name: "react_to_message",
      summary: "Add or take back your reaction to a message",
      description:
        "With `reacted` true you have this emoji on the message, with false you don't. Asking for " +
        "what is already so changes nothing. Your other reactions stay.",
      given: z.strictObject({
        emoji: z.enum(EMOJI).describe("The emoji, by its name"),
        reacted: choice.describe("true adds the reaction, false takes it back"),
      }),
      reply: changed,
      act: (given, id) =>
        store.write((state) => {
          chat.react(state, state.user, id, given);
          return { message: chat.showMessage(state, chat.found(state.messages, id, "message")) };
        }),
    }),
    operation({
      method: "POST",
      path: "/conversations/{id}/membership",
      name: "join_or_leave_channel",
      summary: "Join or leave a channel",
      description:
        "With `member` true you are in the channel, with false you are not. You can write, edit, " +
        "delete and react only in channels you are in; every channel can be read without joining. " +
        "A message you scheduled for a channel fails if you are not in it at that time.",
      given: z.strictObject({ member: choice.describe("true joins the channel, false leaves it") }),
      reply: z.object({ conversation: shownConversation }),
      act: ({ member }, id) =>
        store.write((state) => ({
          conversation: chat.showConversation(state, chat.join(state, state.user, id, member)),
        })),
    }),
    operation({
      method: "POST",
      path: "/scheduled",
      name: "schedule_message",
      summary: "Schedule a message or a reply for later",
      description:
        "Sends it as you at `send_at`, unless you cancel it before. Give `to` for a new message or " +
        "`thread` for a reply, never both. A scheduled message can't be changed: cancel it and " +
        "schedule another.",
      given: placed(
        z.strictObject({
          ...draft,
          send_at: z
            .string()
            .describe(
              "When to send it, with Z or an offset, like 2027-03-23T09:00:00+01:00; later than now " +
                "and at most 120 days ahead",
            ),
        }),
      ),
      reply: z.object({ scheduled: shownScheduled }),
      act: (given) =>
        store.write((state) => ({
          scheduled: chat.showScheduled(state, chat.schedule(state, given)),
        })),
    }),
    operation({
      method: "POST",
      path: "/scheduled/{id}/cancel",
      name: "cancel_scheduled",
      summary: "Cancel a scheduled message",
      description:
        "The message will not be sent. Only one that is still waiting can be cancelled; to take " +
        "back one that was sent, delete the message itself.",
      given: nothing,
      reply: z.object({ scheduled: shownScheduled }),
      act: (_, id) =>
        store.write((state) => ({
          scheduled: chat.showScheduled(state, chat.cancel(state, id)),
        })),
    }),
  ];
}

function webhooks(store: Store, sender: Sender): Operation[] {
  return [
    operation({
      method: "POST",
      path: "/webhooks",
      name: "add_webhook",
      summary: "Be told at a web address when others write, edit, delete or react",
      description:
        "Events of other people, from the conversations you are in, are posted to `url` as JSON. " +
        'The address is tested during this call: it gets {"type": "challenge", "challenge": ' +
        '"<text>"} and must answer within 10 seconds with the JSON {"challenge": "<the same ' +
        'text>"}. Every post is signed: X-Chat-Signature is "v1=" and the hex HMAC-SHA256, with ' +
        '`secret` as the key, of "v1:", the value of X-Chat-Time, ":" and the raw body. ' +
        "X-Chat-Event is the type and X-Chat-Delivery the id, which stays the same when a delivery " +
        "is sent again.",
      given: z.strictObject({
        url: z
          .string()
          .max(2000)
          .refine(isWebAddress, "give a web address that starts with http:// or https://")
          .describe("Where events are posted, starting with http:// or https://"),
        secret: z.string().min(8).max(200).describe("8 to 200 characters of your own, for signing"),
        events: z
          .array(z.enum(EVENTS))
          .min(1)
          .refine(isEachOnce, "give each event once")
          .describe(
            "The events wanted, the field repeated for each; reaction.added is only for reactions " +
              "to your own messages",
          ),
      }),
      reply: z.object({ webhook }),
      act: async ({ url, secret, events }) => {
        await sender.challenge(url, secret);
        return store.write((state) => {
          const id = chat.counted(state, "wh");
          state.webhooks.push({ id, url, events, secret });
          return { webhook: { id, url, events } };
        });
      },
    }),
    operation({
      method: "DELETE",
      path: "/webhooks/{id}",
      name: "delete_webhook",
      summary: "Stop sending events to an address",
      description: "Deletes a webhook by its id, like wh_1. Nothing more is sent to its address.",
      given: nothing,
      reply: nothing,
      act: (given, id) =>
        store.write((state) => {
          removeWebhook(state, id);
          return given;
        }),
    }),
  ];
}

export function operations(store: Store, sender: Sender): Operation[] {
  return [...reading(store), ...changing(store), ...webhooks(store, sender)];
}
