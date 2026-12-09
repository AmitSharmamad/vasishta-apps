/** What the app reads in a text: its length, its words, and who is mentioned. */

import { Refused } from "./errors.ts";

const LONGEST = 4000;

/** The text's Unicode code points. */
export function signs(text: string): string[] {
  return Array.from(text);
}

export function checked(text: string): void {
  const length = signs(text).length;
  if (length > LONGEST) {
    throw new Refused("bad_text", `the text has ${length} characters; ${LONGEST} is the most`);
  }
  if (text.trim() === "") {
    throw new Refused("bad_text", "the text is only white space; write something");
  }
}

function isMark(sign: string): boolean {
  return sign >= "̀" && sign <= "ͯ";
}

/** One form for capital and small letters, the same wherever the letter stands: Σ, σ and ς are one. */
function folded(sign: string): string {
  return sign.toLowerCase().toUpperCase().toLowerCase();
}

/** Small letters without accents, so that "Atlântico" and "atlantico" are the same. */
export function plain(text: string): string {
  return signs(text.normalize("NFD"))
    .filter((sign) => !isMark(sign))
    .map(folded)
    .join("");
}

/** The parts of a text between white space. */
export function words(text: string): string[] {
  const spaced = signs(text)
    .map((sign) => (sign.trim() === "" ? " " : sign))
    .join("");
  return spaced.split(" ").filter((word) => word !== "");
}

function isLetterOrDigit(sign: string): boolean {
  return sign.toLowerCase() !== sign.toUpperCase() || (sign >= "0" && sign <= "9");
}

/** The name a person is mentioned by: their email before its @. */
function handle(email: string): string {
  return email.slice(0, email.indexOf("@")).toLowerCase();
}

/** Whose name starts at this place; the longest name that fits. */
function namedAt(text: string[], start: number, emails: string[]): string | undefined {
  return emails
    .filter((email) => {
      const end = start + handle(email).length;
      const after = text[end];
      const ends = after === undefined || !(isLetterOrDigit(after) || "_-@".includes(after));
      return ends && text.slice(start, end).join("").toLowerCase() === handle(email);
    })
    .sort((one, other) => handle(other).length - handle(one).length)[0];
}

/** Those mentioned, each once, in the order of first mention. */
export function mentions(text: string, emails: string[]): string[] {
  const read = signs(text);
  const found = read.map((sign, at) => {
    const isStart = sign === "@" && !isLetterOrDigit(read[at - 1] ?? "");
    return isStart ? namedAt(read, at + 1, emails) : undefined;
  });
  return [...new Set(found)].filter((email) => email !== undefined);
}
