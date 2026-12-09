/** What a text may hold: each kind's length, and whether it may have several lines. */
import { Refused } from "./errors.ts";

export const LIMITS = {
  title: { least: 1, most: 200, lines: false },
  name: { least: 1, most: 100, lines: false },
  description: { least: 0, most: 10_000, lines: true },
  text: { least: 1, most: 5_000, lines: true },
  requestId: { least: 1, most: 100, lines: false },
  search: { least: 0, most: 200, lines: false },
} as const;

function allowed(sign: string, lines: boolean): boolean {
  if (lines && (sign === "\n" || sign === "\r" || sign === "\t")) return true;
  return sign >= " " && sign !== "\u007f";
}

/** The text as it is stored, or a refusal. */
export function tidy(kind: keyof typeof LIMITS, given: string): string {
  const { least, most, lines } = LIMITS[kind];
  const text = given.trim().normalize("NFC");
  const signs = Array.from(text);
  if (signs.length < least || signs.length > most) {
    throw new Refused(
      "MALFORMED",
      `${kind} must have ${String(least)} to ${String(most)} characters, not ${String(signs.length)}`,
    );
  }
  if (!text.isWellFormed() || !signs.every((sign) => allowed(sign, lines))) {
    const where = lines ? "" : " or line breaks";
    throw new Refused("MALFORMED", `${kind} can't have control characters${where}`);
  }
  return text;
}
