/** Text compared and shown: spaces made single, capitals and accents dropped. */

/** Whether a text holds a character that can't be seen, such as a line break. */
export function hasControl(text: string): boolean {
  return Array.from(text).some((one) => one < " " || (one >= "\u007f" && one < " "));
}

/** Whether a text is none (rule 12): only spaces and line breaks count as none, not tabs. */
export function blank(text: string): boolean {
  return /^[ \r\n]*$/.test(text);
}

/** Each run of spaces and line breaks as one space, and none at either end. */
export function singleSpaced(text: string): string {
  let out = "";
  let space = false;
  for (const one of text) {
    if (one.trim() === "") {
      space = out !== "";
    } else {
      out += space ? ` ${one}` : one;
      space = false;
    }
  }
  return out;
}

/** A text as search compares it; the Greek ς is the σ that ends a word. */
export function plain(text: string): string {
  const letters = Array.from(text.normalize("NFD")).filter((one) => one < "̀" || one > "ͯ");
  return singleSpaced(letters.join("").toLowerCase().replaceAll("ς", "σ"));
}

/** The order of the alphabet, the same on every machine. */
export function byText(one: string, other: string): number {
  return one < other ? -1 : one > other ? 1 : 0;
}

/** The order of labels: capitals make no difference, and É stands beside E. */
export function byLabel(one: string, other: string): number {
  return byText(plain(one), plain(other)) || byText(one.toLowerCase(), other.toLowerCase());
}

/** The number in an id: 12 in msg_12. */
export function numberOf(id: string): number {
  return Number(id.slice(id.indexOf("_") + 1));
}
