/** Text as search compares it, the words in it, and the numbers in ids. */

/** Letters that are no plain letter with an accent, and how people write them without. */
const SPELLED = new Map([
  ["ß", "ss"],
  ["æ", "ae"],
  ["œ", "oe"],
  ["ø", "o"],
  ["đ", "d"],
  ["ł", "l"],
  ["ı", "i"],
  // A capital Σ becomes ς at the end of a word and σ elsewhere.
  ["ς", "σ"],
]);

/** Capitals and accents dropped, so that É, é and e are one, and ß is ss. */
export function plain(text: string): string {
  return Array.from(text.toLowerCase().normalize("NFD"))
    .filter((one) => one < "\u0300" || one > "\u036f")
    .map((one) => SPELLED.get(one) ?? one)
    .join("");
}

/** What white space separates. */
export function words(text: string): string[] {
  const found = [""];
  for (const one of text) {
    if (one.trim() === "") {
      found.push("");
    } else {
      found.push(`${found.pop() ?? ""}${one}`);
    }
  }
  return found.filter((word) => word !== "");
}

/** The number in an id: 12 in msg_12. */
export function numberOf(id: string): number {
  return Number(id.slice(id.indexOf("_") + 1));
}

/** The record with this id in a list whose ids count up from 1. */
export function byId<One extends { id: string }>(list: One[], id: string): One | undefined {
  const found = list[numberOf(id) - 1];
  return found?.id === id ? found : undefined;
}
