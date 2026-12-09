/** What the app keeps, what the API shows of it, and the events it can tell of. */

import * as z from "zod";

export const EMOJI = [
  "thumbs_up",
  "thumbs_down",
  "heart",
  "tada",
  "eyes",
  "check",
  "laugh",
  "thinking",
  "thanks",
  "rocket",
] as const;
export const EVENTS = [
  "message.added",
  "message.edited",
  "message.deleted",
  "reaction.added",
] as const;
export const KINDS = ["channel", "direct"] as const;
export const STATUSES = ["waiting", "sent", "cancelled", "failed"] as const;

const time = z.string().describe("UTC, like 2027-03-22T08:00:00Z");

export const person = z.strictObject({
  name: z.string().min(1),
  email: z.email(),
  role: z.string(),
  time_zone: z.string().describe("A named time zone, like Europe/Berlin"),
  works_from: z.string().describe("Local time in the person's own time zone"),
  works_to: z.string().describe("Local time in the person's own time zone"),
});

export const conversation = z.object({
  id: z.string(),
  kind: z.enum(KINDS),
  name: z.string().describe("The channel's name, or the other person's full name"),
  topic: z.string(),
  members: z.array(z.string()).describe("Emails, the earliest to join first"),
});

export const message = z.object({
  id: z.string(),
  conversation_id: z.string(),
  author: z.string().describe("An email"),
  text: z.string(),
  sent_at: time,
  edited_at: time.nullable().describe("When the text last changed; null if it never did"),
  thread_id: z.string().nullable().describe("For a reply, the id of the thread's first message"),
  also_in_conversation: z
    .boolean()
    .describe("For a reply, whether it also shows in the conversation itself"),
  reactions: z.array(z.object({ emoji: z.enum(EMOJI), people: z.array(z.string()) })),
  deleted: z.boolean().describe("A deleted first message whose replies are still there"),
});

export const scheduled = z.object({
  id: z.string(),
  conversation_id: z.string(),
  thread_id: z.string().nullable().describe("For a reply, the id of the thread's first message"),
  also_in_conversation: z.boolean(),
  text: z.string(),
  created_at: time,
  send_at: time,
  status: z.enum(STATUSES),
  message_id: z.string().nullable().describe("The message it became, once sent"),
  failure: z
    .enum(["not_member", "not_found"])
    .nullable()
    .describe("Why it was not sent: the user had left the channel, or the thread was gone"),
});

export const webhook = z.object({
  id: z.string(),
  url: z.string(),
  events: z.array(z.enum(EVENTS)),
});

export const shownConversation = conversation.extend({
  member: z.boolean().describe("Whether you are in it"),
});

export const shownMessage = message.extend({
  conversation_name: z.string(),
  author_name: z.string(),
  replies: z.number().int().describe("How many replies the thread it starts has; 0 for a reply"),
  last_reply_at: time.nullable(),
  mentions: z.array(z.string()).describe("Emails of the people the text mentions"),
});

export const shownScheduled = scheduled.extend({ conversation_name: z.string() });

export type Person = z.infer<typeof person>;
export type Conversation = z.infer<typeof conversation>;
export type Message = z.infer<typeof message>;
export type Scheduled = z.infer<typeof scheduled>;
export type Webhook = z.infer<typeof webhook> & { secret: string };
export type ShownConversation = z.infer<typeof shownConversation>;
export type ShownMessage = z.infer<typeof shownMessage>;
export type ShownScheduled = z.infer<typeof shownScheduled>;
export type Emoji = (typeof EMOJI)[number];
export type EventType = (typeof EVENTS)[number];

/** One event on its way to one address. */
export interface Delivery {
  id: string;
  webhook_id: string;
  type: EventType;
  body: string;
  status: "held" | "waiting" | "delivered" | "given_up";
  false_proof: boolean;
  tries: { at: string; status: number | null }[];
}

/** Everything the app holds. Each list is in the order of its ids. */
export interface State {
  now: string;
  user: string;
  people: Person[];
  conversations: Conversation[];
  messages: Message[];
  scheduled: Scheduled[];
  webhooks: Webhook[];
  deliveries: Delivery[];
  /** Whether new deliveries are held back. */
  holding: boolean;
  /** The last number given out for each kind of id. */
  counts: Record<string, number>;
}
