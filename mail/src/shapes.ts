/** The shape and limits of everything given to the app and everything it shows. */

import { z } from "zod";

import { hasControl, plain } from "./text.ts";
import { shown } from "./times.ts";

/** The types an attachment may have; the first two are text. */
const TEXT_TYPES = ["text/plain", "text/csv"] as const;
const TYPES = [...TEXT_TYPES, "application/pdf"] as const;

/** How many addresses `to` and `cc` may each have. */
export const MOST = 50;

const Addresses = z
  .array(z.string())
  .max(MOST)
  .describe("Emails alone, such as anna@company.example, with no name around them");
const Subject = z
  .string()
  .max(200)
  .refine((text) => !hasControl(text), "must be one line");
const Text = z.string().max(20_000).describe("Plain text");
const Label = z
  .string()
  .min(1)
  .max(40)
  .refine((name) => name.trim() === name && !hasControl(name), "no space at either end, one line");
const FileName = z
  .string()
  .min(1)
  .max(100)
  .refine(
    (name) => !name.includes("/") && !name.includes("\\") && !hasControl(name),
    "a file name with no slash",
  );

export const Moment = z.iso
  .datetime({ offset: true, precision: 0, error: "write it like 2027-03-22T08:00:00Z" })
  .transform((time) => shown(new Date(time)))
  .refine((time) => time >= "1971" && time < "2999", "give a year from 1971 to 2998, in UTC")
  .describe("A time with Z or an offset, such as 2027-03-22T08:00:00Z");

export const NewAttachment = z
  .union(
    [
      z.strictObject({
        name: FileName,
        type: z.enum(TEXT_TYPES),
        text: z.string().describe("What a text file holds"),
      }),
      z.strictObject({
        name: FileName,
        type: z.enum(TYPES),
        content: z.string().describe("The file's bytes in base64"),
      }),
      z.strictObject({
        attachment_id: z.string().describe("Copies an attachment already in the mailbox"),
      }),
    ],
    {
      error:
        "give name, type and text for a text file (text/plain or text/csv); or name, type and " +
        "content in base64 (application/pdf too); or attachment_id alone",
    },
  )
  .describe("A text file, a file in base64, or one already in the mailbox");
export type NewAttachment = z.infer<typeof NewAttachment>;
const NewAttachments = z.array(NewAttachment).max(5);

export const NewMail = z.strictObject({
  to: Addresses,
  cc: Addresses.default([]),
  subject: Subject,
  text: Text,
  attachments: NewAttachments.default([]),
});
export type NewMail = z.infer<typeof NewMail>;

export const NewReply = z.strictObject({
  text: Text,
  all: z
    .boolean()
    .default(false)
    .describe("True answers everyone in the mail, not only its sender"),
  attachments: NewAttachments.default([]),
});
export type NewReply = z.infer<typeof NewReply>;

export const NewDraft = z
  .strictObject({
    to: Addresses.optional(),
    cc: Addresses.optional(),
    subject: Subject.optional(),
    text: Text.default(""),
    attachments: NewAttachments.default([]),
    in_reply_to: z.string().optional().describe("The id of the mail this draft answers"),
    all: z.boolean().optional().describe("Only with in_reply_to: answer everyone in the mail"),
  })
  .refine(
    (one) =>
      one.in_reply_to === undefined
        ? one.all === undefined
        : one.to === undefined && one.cc === undefined && one.subject === undefined,
    "with in_reply_to leave out to, cc and subject, which the reply fills in; all needs in_reply_to",
  );
export type NewDraft = z.infer<typeof NewDraft>;

function notEmpty(given: object): boolean {
  return Object.values(given).some((value) => value !== undefined);
}

export const DraftChange = z
  .strictObject({
    to: Addresses.optional(),
    cc: Addresses.optional(),
    subject: Subject.optional(),
    text: Text.optional(),
    attachments: NewAttachments.optional(),
  })
  .refine(notEmpty, "give at least one field to change");
export type DraftChange = z.infer<typeof DraftChange>;

const Place = z.enum(["inbox", "archive", "trash"]);

export const ThreadChange = z
  .strictObject({
    add_labels: z.array(Label).optional(),
    remove_labels: z.array(Label).optional(),
    place: Place.optional(),
    unread: z.boolean().optional(),
  })
  .refine(notEmpty, "give at least one field to change")
  .refine(({ add_labels: adds = [], remove_labels: removes = [] }) => {
    const added = adds.map((name) => name.toLowerCase());
    return !removes.some((name) => added.includes(name.toLowerCase()));
  }, "a label is in both add_labels and remove_labels");
export type ThreadChange = z.infer<typeof ThreadChange>;

export const NewLabel = z.strictObject({ name: Label });

function isWebAddress(url: string): boolean {
  return URL.canParse(url) && ["http:", "https:"].includes(new URL(url).protocol);
}

export const EVENTS = ["mail.arrived", "mail.bounced"] as const;

export const NewWebhook = z.strictObject({
  url: z.string().max(500).refine(isWebAddress, "give an http or https address"),
  secret: z.string().min(16).max(100).describe("Signs each delivery"),
  events: z
    .array(z.enum(EVENTS))
    .min(1)
    .refine((events) => new Set(events).size === events.length, "name each event once"),
});
export type NewWebhook = z.infer<typeof NewWebhook>;

const Piece = z
  .string()
  .refine((text) => plain(text) !== "", "must not be empty")
  .optional();
const YesNo = z
  .enum(["true", "false"])
  .transform((word) => word === "true")
  .optional();

export const Search = z.strictObject({
  from: Piece.describe("Part of the sender's name or email"),
  to: Piece.describe("Part of a name or email in to or cc"),
  subject: Piece.describe("Part of the subject"),
  text: Piece.describe("Part of the mail's text, as one piece; the subject is not searched"),
  label: Piece.describe("A label's whole name"),
  has_attachment: YesNo,
  after: Moment.optional().describe("This time or later, such as 2027-03-01T00:00:00Z"),
  before: Moment.optional().describe("Earlier than this time, such as 2027-03-08T00:00:00Z"),
  unread: YesNo,
  in: z.enum(["inbox", "archive", "sent", "drafts", "trash"]).optional(),
  page: z.string().optional().describe("next_page of the page before, with the same search"),
});
export type Search = z.infer<typeof Search>;

export const Person = z.object({ name: z.string().nullable(), email: z.string() });
export type Person = z.infer<typeof Person>;

const State = z.enum(["received", "draft", "sending", "sent"]);

export const Mail = z.object({
  id: z.string(),
  thread_id: z.string(),
  state: State,
  from: Person,
  to: z.array(Person),
  cc: z.array(Person),
  reply_to: Person.nullable().describe("Where the sender wants replies to go"),
  subject: z.string(),
  text: z.string(),
  date: z.string().describe("When it arrived, was sent, or was last saved as a draft, in UTC"),
  unread: z.boolean(),
  in_reply_to: z.string().nullable(),
  attachments: z.array(
    z.object({
      id: z.string(),
      name: z.string(),
      type: z.string(),
      size: z.int().describe("In bytes"),
    }),
  ),
  undo_until: z.string().nullable().describe("The mail can be taken back before this time"),
  bounced: z.array(z.string()).describe("Addresses it could not be delivered to"),
});
export type Mail = z.infer<typeof Mail>;

export const Thread = z.object({
  id: z.string(),
  subject: z.string(),
  place: Place,
  labels: z.array(z.string()),
  unread: z.boolean(),
  deleted_at: z.string().nullable().describe("In the trash: when it goes for good"),
  mails: z.array(Mail),
});
export type Thread = z.infer<typeof Thread>;

const Line = Mail.pick({
  id: true,
  thread_id: true,
  state: true,
  from: true,
  to: true,
  subject: true,
  date: true,
  unread: true,
}).extend({
  place: Place,
  labels: z.array(z.string()),
  has_attachment: z.boolean(),
  preview: z.string().describe("The first 100 characters of the text"),
});

export const Found = z.object({
  mails: z.array(Line),
  next_page: z.string().nullable().describe("Give it as page for the next ones; null at the end"),
});
export type Found = z.infer<typeof Found>;

export const Labels = z.object({
  labels: z.array(
    z.object({ name: z.string(), threads: z.int().describe("How many threads have it") }),
  ),
});

export const MadeLabel = z.object({ name: z.string() });

export const Webhook = z.object({
  id: z.string(),
  url: z.string(),
  events: z.array(z.enum(EVENTS)),
});

export const Problem = z.object({
  error: z.object({
    code: z.string(),
    message: z.string().describe("What is wrong and what to give"),
    details: z.record(z.string(), z.unknown()),
  }),
});

/** A mail from another person. */
export const Arrival = z.strictObject({
  from: z.string(),
  to: Addresses.optional(),
  cc: Addresses.default([]),
  reply_to: z.string().optional(),
  subject: Subject.optional(),
  text: Text,
  attachments: NewAttachments.default([]),
  in_reply_to: z.string().optional(),
});
export type Arrival = z.infer<typeof Arrival>;

/** What every entry of the data has: when it was, and what was then done to its thread. */
const entry = { at: Moment, mark: ThreadChange.optional() };

/** The starting data: who there is, and what happened, oldest first. */
export const Data = z.strictObject({
  now: Moment,
  user: z.string(),
  people: z.array(z.strictObject({ name: z.string(), email: z.string() })),
  labels: z.array(Label),
  mails: z.array(
    z.discriminatedUnion("kind", [
      Arrival.extend({ ...entry, kind: z.literal("arrived") }),
      NewMail.extend({ ...entry, kind: z.literal("sent") }),
      NewReply.extend({ ...entry, kind: z.literal("reply"), in_reply_to: z.string() }),
      z.strictObject({ ...entry, kind: z.literal("draft"), draft: NewDraft }),
    ]),
  ),
});
export type Data = z.infer<typeof Data>;
