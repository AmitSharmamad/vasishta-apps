/** Who a mail goes to: what an address is, and the people a reply reaches. */

import { Refused } from "./errors.ts";
import { MOST, type Mail, type Person } from "./shapes.ts";
import { hasControl } from "./text.ts";

const NEVER = Array.from('<>()[],;:"\\');

/** The address in lower case, once it is an email and nothing else. */
export function address(text: string): string {
  const parts = text.split("@");
  const good =
    parts.length === 2 &&
    parts.every((part) => part !== "") &&
    Array.from(text).length <= 254 &&
    !hasControl(text) &&
    !Array.from(text).some((one) => one.trim() === "" || NEVER.includes(one));
  if (!good) {
    throw new Refused(
      "bad_address",
      `'${text}' is not an email address; give it alone, like anna@company.example`,
    );
  }
  return text.toLowerCase();
}

/** The people in their order, each once, without those left out. */
function distinct(people: Person[], leftOut: string[]): Person[] {
  const seen = new Set(leftOut);
  return people.filter(({ email }) => {
    const fresh = !seen.has(email);
    seen.add(email);
    return fresh;
  });
}

/** Who a reply reaches: never the user, nobody twice, To and Cc kept apart. */
export function recipients(mail: Mail, user: string, all: boolean): Pick<Mail, "to" | "cc"> {
  const answered = mail.state === "received" ? [mail.reply_to ?? mail.from] : mail.to;
  const to = distinct(all ? [...answered, ...mail.to] : answered, [user]);
  if (to.length > MOST) {
    throw new Refused(
      "bad_address",
      `the reply would have ${String(to.length)} addresses in to, and ${String(MOST)} is the most; ` +
        "save a draft of the reply without all, then set its to and cc",
    );
  }
  const cc = all ? distinct(mail.cc, [user, ...to.map(({ email }) => email)]) : [];
  return { to, cc };
}

export function replySubject(subject: string): string {
  return subject.toLowerCase().startsWith("re:") ? subject : `Re: ${subject}`;
}
