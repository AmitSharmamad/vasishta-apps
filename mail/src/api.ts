/** The API the agent calls, and the sign-in in front of it. */

import { z } from "zod";

import { Refused } from "./errors.ts";
import { fields, json, parsed, shaped, text, type Answer, type Asked, type Route } from "./http.ts";
import type { Attachment } from "./mailbox.ts";
import { openapi, type Described } from "./openapi.ts";
import { search } from "./search.ts";
import * as shapes from "./shapes.ts";
import { Denied, type SignIn } from "./signin.ts";
import type { Store } from "./store.ts";
import type { Sender } from "./webhooks.ts";

const Nothing = z.strictObject({});

type Operation = Described & Route;

/** An operation: how it is described, and what it does once the request has the right shape. */
function operation<Query extends z.ZodObject, Body extends z.ZodType>(
  one: Pick<Described, "method" | "path" | "name" | "summary" | "description" | "answer"> & {
    query?: Query;
    body?: Body;
    status?: number;
    act: (given: { id: string; query: z.output<Query>; body: z.output<Body> }) => unknown;
  },
): Operation {
  const status = one.status ?? 200;
  const act = async (asked: Asked): Promise<Answer> => {
    const query = shaped(one.query ?? Nothing, fields(asked.query)) as z.output<Query>;
    const body = shaped(one.body ?? Nothing.optional(), parsed(asked)) as z.output<Body>;
    const made = await one.act({ id: asked.params["id"] ?? "", query, body });
    if (one.answer === "file") {
      return download(made as Attachment);
    }
    return one.answer ? json(made, status) : { status, headers: {}, body: "" };
  };
  return { ...one, query: one.query ?? null, body: one.body ?? null, status, act };
}

function download({ name, type, content }: Attachment): Answer {
  const plainType = type === "application/pdf" ? type : `${type}; charset=utf-8`;
  const disposition = `attachment; filename*=UTF-8''${encoded(name)}`;
  return {
    status: 200,
    headers: { "Content-Type": plainType, "Content-Disposition": disposition },
    body: Buffer.from(content, "base64"),
  };
}

/** A file name as a header can carry it; the marks below are the ones the encoder leaves. */
function encoded(name: string): string {
  const left = { "'": "%27", "(": "%28", ")": "%29", "*": "%2A" };
  return Object.entries(left).reduce(
    (text, [mark, code]) => text.replaceAll(mark, code),
    encodeURIComponent(name.toWellFormed()),
  );
}

function operations(store: Store, sender: Sender): Operation[] {
  return [
    operation({
      method: "GET",
      path: "/mails",
      name: "search_mails",
      summary: "Search the mailbox, or list the inbox, sent mails, drafts or trash",
      description:
        "Gives mails newest first, 25 to a page, each with the id of its thread and the start of " +
        "its text. While next_page is not null there are more: ask again with the same fields " +
        "and page set to it. All fields can be combined, and a mail must match every one. from " +
        "matches part of the sender's name or email; to, part of a name or email in to or cc; " +
        "subject, part of the subject; text, part of the mail's text but not of its subject. " +
        "These four are looked for as one piece, and capitals and accents don't matter. label is a " +
        "label's whole name. has_attachment and unread are true or false. after (included) and " +
        "before (not included) are times such as 2027-03-01T00:00:00Z. in is inbox, archive " +
        "(received mails put away), sent, drafts or trash; without it, all received and sent " +
        "mails outside the trash are searched, and no drafts. The date of a mail is in UTC.",
      query: shapes.Search,
      answer: shapes.Found,
      act: ({ query }) => store.read((box) => search(box, query)),
    }),
    operation({
      method: "GET",
      path: "/threads/{id}",
      name: "get_thread",
      summary: "Read a thread: all its mails in full, oldest first, with their attachments",
      description:
        "Takes a thread's id, such as thr_5. Every mail comes with its whole text, its people, " +
        "its attachments' ids and its state: received, draft, sending (it can still be taken " +
        "back until undo_until) or sent. Drafts in the thread are included. bounced lists " +
        "addresses a sent mail could not be delivered to. Reading does not mark a mail as read.",
      answer: shapes.Thread,
      act: ({ id }) => store.read((box) => box.thread(id)),
    }),
    operation({
      method: "PATCH",
      path: "/threads/{id}",
      name: "change_thread",
      summary: "Label, archive, trash or restore a thread, or mark it read or unread",
      description:
        "Changes the whole thread; only the fields given change. add_labels and remove_labels " +
        "are lists of names of labels that exist already. place is inbox, archive or trash: a " +
        "thread in the trash is deleted for good after 30 days, and is restored by giving inbox " +
        "or archive. unread false marks all its mails as read, and true marks the newest " +
        "received one as unread.",
      body: shapes.ThreadChange,
      answer: shapes.Thread,
      act: ({ id, body }) => store.write((box) => box.changeThread(id, body)),
    }),
    operation({
      method: "POST",
      path: "/mails",
      name: "send_mail",
      summary: "Send a new mail, which starts a new thread",
      description:
        "to and cc are lists of emails alone, without names, each address once. subject is one " +
        "line and text is plain text. The mail can be taken back for 60 seconds. One to an " +
        "address that does not exist comes back as a mail in the same thread. To answer a mail, " +
        "use the reply operation instead. Each attachment is either name, type (text/plain or " +
        "text/csv) and text; or name, type (application/pdf too) and content, the file in " +
        "base64; or attachment_id alone, which attaches a copy of one already in the mailbox. " +
        "There are 5 at most, each of 65,536 bytes at most.",
      body: shapes.NewMail,
      answer: shapes.Mail,
      status: 201,
      act: ({ body }) => store.write((box) => box.send(body)),
    }),
    operation({
      method: "POST",
      path: "/mails/{id}/reply",
      name: "reply_to_mail",
      summary: "Reply to a mail's sender, or to everyone in it, and send the reply now",
      description:
        "Takes the id of the mail to answer, such as msg_12. The people and the subject are " +
        "filled in: without all, the reply goes to the sender, or to the address the sender set " +
        "for replies; with all true, also to everyone in to and cc, but never to the user. A " +
        "reply to a mail the user sent goes to the people it was sent to. text is only the new " +
        "text. attachments are given as when sending a mail: name, type and text; or name, type " +
        "and content in base64; or attachment_id alone. To choose other people, save a draft " +
        "with in_reply_to, change it and send it. The reply can be taken back for 60 seconds.",
      body: shapes.NewReply,
      answer: shapes.Mail,
      status: 201,
      act: ({ id, body }) => store.write((box) => box.reply(id, body)),
    }),
    operation({
      method: "POST",
      path: "/mails/{id}/undo",
      name: "undo_send",
      summary: "Take back a mail sent less than 60 seconds ago",
      description:
        "Works before the mail's undo_until. Nobody gets the mail, and it becomes a draft with " +
        "the same id, which can be changed, sent or deleted.",
      answer: shapes.Mail,
      act: ({ id }) => store.write((box) => box.undo(id)),
    }),
    operation({
      method: "POST",
      path: "/drafts",
      name: "create_draft",
      summary: "Save a draft of a new mail or of a reply, without sending it",
      description:
        "For a new mail, give any of to, cc, subject, text and attachments, as when sending a " +
        "mail. For a reply, give in_reply_to, the id of the mail it answers, with text and " +
        "attachments, and all true to answer everyone: to, cc and subject are then filled in and " +
        "must be left out, and can be changed afterwards. The answer's id, such as msg_12, is " +
        "the draft's id.",
      body: shapes.NewDraft,
      answer: shapes.Mail,
      status: 201,
      act: ({ body }) => store.write((box) => box.draft(body)),
    }),
    operation({
      method: "PATCH",
      path: "/drafts/{id}",
      name: "change_draft",
      summary: "Change a draft; only the fields given change",
      description:
        "to, cc and attachments each replace the whole list. To keep an attachment while adding " +
        "another, list it with its attachment_id. Drafts are found by searching with in=drafts.",
      body: shapes.DraftChange,
      answer: shapes.Mail,
      act: ({ id, body }) => store.write((box) => box.changeDraft(id, body)),
    }),
    operation({
      method: "DELETE",
      path: "/drafts/{id}",
      name: "delete_draft",
      summary: "Delete a draft for good",
      description: "The draft does not go to the trash and can't be brought back.",
      answer: null,
      status: 204,
      act: ({ id }) => {
        store.write((box) => {
          box.deleteDraft(id);
        });
      },
    }),
    operation({
      method: "POST",
      path: "/drafts/{id}/send",
      name: "send_draft",
      summary: "Send a draft as it is saved",
      description:
        "The draft needs at least one address in to, a subject and a text. It keeps its id and " +
        "its thread, and can be taken back for 60 seconds.",
      answer: shapes.Mail,
      act: ({ id }) => store.write((box) => box.sendDraft(id)),
    }),
    operation({
      method: "GET",
      path: "/labels",
      name: "list_labels",
      summary: "List the labels, with how many threads have each one",
      description: "Threads in the trash are not counted.",
      answer: shapes.Labels,
      act: () => ({ labels: store.read((box) => box.labels()) }),
    }),
    operation({
      method: "POST",
      path: "/labels",
      name: "create_label",
      summary: "Make a new label",
      description:
        "name has 40 characters at most. Names that differ only in capitals are the same label. " +
        "To put the label on a thread, change the thread.",
      body: shapes.NewLabel,
      answer: shapes.MadeLabel,
      status: 201,
      act: ({ body }) => store.write((box) => box.addLabel(body.name)),
    }),
    operation({
      method: "GET",
      path: "/attachments/{id}",
      name: "get_attachment",
      summary: "Download an attachment: the file itself, not JSON",
      description:
        "Takes an attachment's id, such as att_3, from the mail in its thread. The file is a " +
        "plain text, a CSV or a PDF.",
      answer: "file",
      act: ({ id }) => store.read((box) => box.attachment(id)),
    }),
    operation({
      method: "POST",
      path: "/webhooks",
      name: "create_webhook",
      summary: "Be told at an address when a mail arrives or bounces",
      description:
        "events lists mail.arrived, mail.bounced or both. A test event of the type webhook.test " +
        "goes to url first, and url must answer it with a 2xx status. The body of a delivery is " +
        "JSON with id, type and, except in the test event, mail, the mail in full. Its type is " +
        "in X-Mail-Event too, its id in X-Mail-Delivery and, in X-Mail-Signature, sha256= and the " +
        "HMAC-SHA256 of the raw body under secret (16 to 100 characters), in hex.",
      body: shapes.NewWebhook,
      answer: shapes.Webhook,
      status: 201,
      act: async ({ body }) => {
        await sender.test(body);
        const { id, url, events } = store.write((box) => box.addWebhook(body));
        return { id, url, events };
      },
    }),
    operation({
      method: "DELETE",
      path: "/webhooks/{id}",
      name: "delete_webhook",
      summary: "Stop sending events to an address",
      description: "Takes the webhook's id, such as wh_1, from when it was made.",
      answer: null,
      status: 204,
      act: ({ id }) => {
        store.write((box) => {
          box.deleteWebhook(id);
        });
        sender.stop(id);
      },
    }),
  ];
}

/** An operation only for those signed in. */
function guarded(signin: SignIn, { method, path, act }: Operation): Route {
  return {
    method,
    path,
    act: (asked) => {
      if (!signin.valid(asked.authorization)) {
        const message = "sign in again: the token is missing, wrong, expired or revoked";
        throw new Refused("not_signed_in", message);
      }
      return act(asked);
    },
  };
}

/** A sign-in step, with OAuth's own form of error. */
function step(method: string, path: string, act: (given: Map<string, string>) => Answer): Route {
  return {
    method,
    path,
    act: (asked) => {
      try {
        const given = fields(method === "GET" ? asked.query : text(asked));
        return act(new Map(Object.entries(given)));
      } catch (error) {
        if (error instanceof Denied) {
          return json({ error: error.message }, error.message === "invalid_client" ? 401 : 400);
        }
        if (error instanceof Refused) {
          return json({ error: "invalid_request" }, 400);
        }
        throw error;
      }
    },
  };
}

function need(given: Map<string, string>, name: string): string {
  const value = given.get(name);
  if (value === undefined || value === "") {
    throw new Denied("invalid_request");
  }
  return value;
}

function signinRoutes(signin: SignIn): Route[] {
  const client = (given: Map<string, string>): void => {
    signin.client(given.get("client_id") ?? "", given.get("client_secret") ?? "");
  };
  return [
    step("GET", "/oauth/authorize", (given) => {
      if (need(given, "response_type") !== "code") {
        throw new Denied("unsupported_response_type");
      }
      const redirect = need(given, "redirect_uri");
      const code = signin.authorize(
        need(given, "client_id"),
        redirect,
        need(given, "code_challenge"),
        need(given, "code_challenge_method"),
      );
      const back = new URL(redirect);
      back.searchParams.append("code", code);
      const state = given.get("state");
      if (state !== undefined) {
        back.searchParams.append("state", state);
      }
      return { status: 302, headers: { Location: back.href }, body: "" };
    }),
    step("POST", "/oauth/token", (given) => {
      client(given);
      switch (need(given, "grant_type")) {
        case "authorization_code":
          return json(
            signin.exchange(
              need(given, "code"),
              need(given, "redirect_uri"),
              need(given, "code_verifier"),
            ),
          );
        case "refresh_token":
          return json(signin.renew(need(given, "refresh_token")));
        default:
          throw new Denied("unsupported_grant_type");
      }
    }),
    step("POST", "/oauth/revoke", (given) => {
      client(given);
      signin.revoke(need(given, "token"));
      return { status: 200, headers: {}, body: "" };
    }),
  ];
}

export function api(store: Store, signin: SignIn, sender: Sender, address: string): Route[] {
  const all = operations(store, sender);
  const file = openapi(address, all);
  return [
    ...all.map((one) => guarded(signin, one)),
    ...signinRoutes(signin),
    { method: "GET", path: "/openapi.json", act: () => json(file) },
  ];
}
