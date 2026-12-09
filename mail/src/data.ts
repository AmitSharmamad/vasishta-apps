/** The starting data played through the mailbox's own rules, so data that breaks one is refused. */

import { Refused } from "./errors.ts";
import { empty, Mailbox } from "./mailbox.ts";
import type * as shapes from "./shapes.ts";

type Entry = shapes.Data["mails"][number];

export function loaded(data: shapes.Data): Mailbox {
  const box = new Mailbox(data.user, data.people, empty(data.mails[0]?.at ?? data.now));
  for (const name of data.labels) {
    box.addLabel(name);
  }
  for (const [index, entry] of data.mails.entries()) {
    try {
      play(box, entry);
    } catch (error) {
      if (error instanceof Refused) {
        const message = `mails.${String(index)} at ${entry.at}: ${error.message}`;
        throw new Refused(error.code, message, error.details);
      }
      throw error;
    }
  }
  box.forward(data.now);
  box.news = [];
  return box;
}

function play(box: Mailbox, entry: Entry): void {
  box.forward(entry.at);
  const { thread_id: thread } = made(box, entry);
  if (entry.mark !== undefined) {
    box.changeThread(thread, entry.mark);
  }
}

function made(box: Mailbox, entry: Entry): shapes.Mail {
  switch (entry.kind) {
    case "arrived":
      return box.arrive(entry);
    case "sent":
      return box.send(entry);
    case "reply":
      return box.reply(entry.in_reply_to, entry);
    case "draft":
      return box.draft(entry.draft);
  }
}
