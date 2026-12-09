/** The rules of the chat. Each call acts for one person, on a state that is dropped if it fails. */

import { Refused } from "./errors.ts";
import type {
  Conversation,
  Emoji,
  Message,
  Person,
  Scheduled,
  ShownConversation,
  ShownMessage,
  ShownScheduled,
  State,
} from "./shapes.ts";
import { checked, mentions, plain, words } from "./text.ts";
import { daysAfter, moment } from "./times.ts";

const LATEST_DAYS = 120;

/** A message to send: `to` a conversation or a person, or `thread` for a reply. */
export interface Draft {
  to?: string | undefined;
  thread?: string | undefined;
  text: string;
  also_in_conversation?: boolean | undefined;
}

type Place = Pick<Message, "conversation_id" | "thread_id">;

export function counted(state: State, prefix: string): string {
  const number = (state.counts[prefix] ?? 0) + 1;
  state.counts[prefix] = number;
  return `${prefix}_${number}`;
}

export function found<Item extends { id: string }>(items: Item[], id: string, what: string): Item {
  const item = items.find((one) => one.id === id);
  if (item === undefined) throw new Refused("not_found", `there is no ${what} with the id '${id}'`);
  return item;
}

/** The person with this email, in capital or small letters. */
export function personWith(state: State, email: string): Person {
  const person = state.people.find((one) => one.email.toLowerCase() === email.toLowerCase());
  if (person === undefined)
    throw new Refused("unknown_person", `nobody here has the email '${email}'`);
  return person;
}

function member(state: State, actor: string, conversationId: string): void {
  const conversation = found(state.conversations, conversationId, "conversation");
  if (!conversation.members.includes(actor)) {
    throw new Refused(
      "not_member",
      `${actor} is not in ${conversation.name} (${conversation.id}); join it first`,
    );
  }
}

/** The direct conversation of the user and another person, opened when there is none. */
function direct(state: State, actor: string, given: string): Conversation {
  const { email } = personWith(state, given);
  if (email === actor || (actor !== state.user && email !== state.user)) {
    throw new Refused(
      "unknown_person",
      "a direct message goes from the user to another person or back",
    );
  }
  const other = actor === state.user ? email : actor;
  const open = state.conversations.find(
    (one) => one.kind === "direct" && one.members.includes(other),
  );
  if (open !== undefined) return open;
  const opened: Conversation = {
    id: counted(state, "dm"),
    kind: "direct",
    name: personWith(state, other).name,
    topic: "",
    members: [state.user, other],
  };
  state.conversations.push(opened);
  return opened;
}

/** Where a message goes, once the person may write there. */
function place(state: State, actor: string, { to = "", thread }: Draft): Place {
  const answered = thread === undefined ? null : found(state.messages, thread, "message");
  const conversationId =
    answered?.conversation_id ??
    (to.includes("@") ? direct(state, actor, to) : found(state.conversations, to, "conversation"))
      .id;
  member(state, actor, conversationId);
  return {
    conversation_id: conversationId,
    thread_id: answered && (answered.thread_id ?? answered.id),
  };
}

function add(
  state: State,
  author: string,
  given: Pick<Message, "conversation_id" | "thread_id" | "also_in_conversation" | "text">,
): Message {
  const { conversation_id, thread_id, also_in_conversation, text } = given;
  const added: Message = {
    id: counted(state, "msg"),
    conversation_id,
    author,
    text,
    sent_at: state.now,
    edited_at: null,
    thread_id,
    also_in_conversation,
    reactions: [],
    deleted: false,
  };
  state.messages.push(added);
  return added;
}

export function send(state: State, actor: string, draft: Draft): Message {
  checked(draft.text);
  return add(state, actor, {
    ...place(state, actor, draft),
    also_in_conversation: draft.also_in_conversation ?? false,
    text: draft.text,
  });
}

/** A message that is still there, in a conversation the person is in. */
function touchable(state: State, actor: string, id: string): Message {
  const message = found(state.messages, id, "message");
  if (message.deleted) {
    throw new Refused("message_deleted", `message '${id}' is deleted; only its thread goes on`);
  }
  member(state, actor, message.conversation_id);
  return message;
}

function own(state: State, actor: string, id: string): Message {
  const message = touchable(state, actor, id);
  if (message.author !== actor) {
    throw new Refused(
      "not_author",
      `message '${id}' is by ${message.author}; only they can do this`,
    );
  }
  return message;
}

/** Whether the text changed. */
export function edit(state: State, actor: string, id: string, text: string): boolean {
  checked(text);
  const message = own(state, actor, id);
  if (message.text === text) return false;
  message.text = text;
  message.edited_at = state.now;
  return true;
}

function repliesTo(state: State, id: string): Message[] {
  return state.messages.filter((one) => one.thread_id === id);
}

/** A first message with replies leaves an empty place, which goes with its last reply. */
export function remove(state: State, actor: string, id: string): void {
  const message = own(state, actor, id);
  if (repliesTo(state, id).length > 0) {
    Object.assign(message, { text: "", reactions: [], deleted: true });
    return;
  }
  const first = state.messages.find((one) => one.id === message.thread_id);
  const emptied = first?.deleted === true && repliesTo(state, first.id).length === 1;
  state.messages = state.messages.filter((one) => one !== message && !(emptied && one === first));
}

/** Whether the reaction was added or taken back, and not already so. */
export function react(
  state: State,
  actor: string,
  id: string,
  { emoji, reacted }: { emoji: Emoji; reacted: boolean },
): boolean {
  const message = touchable(state, actor, id);
  const reaction = message.reactions.find((one) => one.emoji === emoji);
  if ((reaction?.people.includes(actor) ?? false) === reacted) return false;
  if (reaction === undefined) {
    message.reactions.push({ emoji, people: [actor] });
  } else if (reacted) {
    reaction.people.push(actor);
  } else {
    reaction.people = reaction.people.filter((one) => one !== actor);
    message.reactions = message.reactions.filter((one) => one.people.length > 0);
  }
  return true;
}

export function join(state: State, actor: string, id: string, wanted: boolean): Conversation {
  const channel = found(state.conversations, id, "conversation");
  if (channel.kind === "direct") {
    throw new Refused(
      "not_a_channel",
      `'${id}' is a direct conversation; only channels can be joined or left`,
    );
  }
  if (channel.members.includes(actor) !== wanted) {
    channel.members = wanted
      ? [...channel.members, actor]
      : channel.members.filter((one) => one !== actor);
  }
  return channel;
}

/** Scheduled messages are the user's alone. */
export function schedule(state: State, draft: Draft & { send_at: string }): Scheduled {
  checked(draft.text);
  const sendAt = moment(draft.send_at, "send_at");
  const latest = daysAfter(state.now, LATEST_DAYS);
  if (sendAt <= state.now || sendAt > latest) {
    throw new Refused(
      "bad_time",
      `send_at: ${sendAt} is not after now, ${state.now}, and by ${latest} at the latest`,
    );
  }
  const made: Scheduled = {
    id: counted(state, "sch"),
    ...place(state, state.user, draft),
    also_in_conversation: draft.also_in_conversation ?? false,
    text: draft.text,
    created_at: state.now,
    send_at: sendAt,
    status: "waiting",
    message_id: null,
    failure: null,
  };
  state.scheduled.push(made);
  return made;
}

export function cancel(state: State, id: string): Scheduled {
  const one = found(state.scheduled, id, "scheduled message");
  if (one.status !== "waiting") {
    throw new Refused("not_waiting", `'${id}' can't be cancelled: its status is ${one.status}`);
  }
  one.status = "cancelled";
  return one;
}

function goOut(state: State, one: Scheduled): void {
  const conversation = found(state.conversations, one.conversation_id, "conversation");
  if (one.thread_id !== null && !state.messages.some((first) => first.id === one.thread_id)) {
    Object.assign(one, { status: "failed", failure: "not_found" });
  } else if (!conversation.members.includes(state.user)) {
    Object.assign(one, { status: "failed", failure: "not_member" });
  } else {
    one.message_id = add(state, state.user, one).id;
    one.status = "sent";
  }
}

/** Moves the app's time, and sends what falls due on the way, each at its own time. */
export function forward(state: State, to: string): void {
  if (to < state.now) {
    throw new Refused("bad_time", `the time only moves forward, and it is ${state.now}`);
  }
  const due = bySendAt(state.scheduled).filter(
    (one) => one.status === "waiting" && one.send_at <= to,
  );
  for (const one of due) {
    state.now = one.send_at;
    goOut(state, one);
  }
  state.now = to;
}

/** Earliest first, then by id, since the list itself is in the order of ids. */
export function bySendAt(scheduled: Scheduled[]): Scheduled[] {
  return scheduled.toSorted((one, other) => Date.parse(one.send_at) - Date.parse(other.send_at));
}

/** What shows in the conversation itself, newest first. */
export function listed(state: State, conversationId: string): Message[] {
  const { id } = found(state.conversations, conversationId, "conversation");
  return state.messages
    .filter((one) => one.conversation_id === id)
    .filter((one) => one.thread_id === null || one.also_in_conversation)
    .reverse();
}

/** The whole thread that a message belongs to, the replies oldest first. */
export function thread(state: State, id: string): { first: Message; replies: Message[] } {
  const message = found(state.messages, id, "message");
  const first = found(state.messages, message.thread_id ?? id, "message");
  return { first, replies: repliesTo(state, first.id) };
}

export function search(
  state: State,
  { q, author, conversation_id }: { q: string; author?: string; conversation_id?: string },
): Message[] {
  if (conversation_id !== undefined) found(state.conversations, conversation_id, "conversation");
  const by = author === undefined ? undefined : personWith(state, author).email;
  const wanted = words(plain(q));
  return state.messages
    .filter((one) => !one.deleted && (by ?? one.author) === one.author)
    .filter((one) => (conversation_id ?? one.conversation_id) === one.conversation_id)
    .filter((one) => {
      const text = plain(one.text);
      return wanted.every((word) => text.includes(word));
    })
    .reverse();
}

export function showConversation(state: State, one: Conversation): ShownConversation {
  return { ...one, member: one.members.includes(state.user) };
}

export function showMessage(state: State, one: Message): ShownMessage {
  const replies = repliesTo(state, one.id);
  return {
    ...one,
    conversation_name: found(state.conversations, one.conversation_id, "conversation").name,
    author_name: personWith(state, one.author).name,
    replies: replies.length,
    last_reply_at: replies.at(-1)?.sent_at ?? null,
    mentions: mentions(
      one.text,
      state.people.map((person) => person.email),
    ),
  };
}

export function showScheduled(state: State, one: Scheduled): ShownScheduled {
  const { name } = found(state.conversations, one.conversation_id, "conversation");
  return { ...one, conversation_name: name };
}
