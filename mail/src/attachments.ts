/** An attachment's bytes, checked: small, and what its type says. */

import { isUtf8 } from "node:buffer";

import { Refused } from "./errors.ts";
import type { NewAttachment } from "./shapes.ts";

const MOST_BYTES = 65_536;

/** A file as it is kept, with its bytes in base64. */
export interface File {
  name: string;
  type: string;
  size: number;
  content: string;
}

export function file(given: Exclude<NewAttachment, { attachment_id: string }>): File {
  const { name, type } = given;
  const bytes = "text" in given ? Buffer.from(given.text) : decoded(name, given.content);
  if (bytes.length === 0 || bytes.length > MOST_BYTES) {
    throw new Refused(
      "bad_attachment",
      `'${name}' has ${String(bytes.length)} bytes; an attachment has 1 to ${String(MOST_BYTES)}`,
    );
  }
  if (type === "application/pdf" ? !bytes.toString("latin1").startsWith("%PDF-") : !isUtf8(bytes)) {
    throw new Refused("bad_attachment", `what '${name}' holds is not ${type}`);
  }
  return { name, type, size: bytes.length, content: bytes.toString("base64") };
}

function decoded(name: string, content: string): Buffer {
  const bytes = Buffer.from(content, "base64");
  if (bytes.toString("base64") !== content) {
    throw new Refused("bad_attachment", `the content of '${name}' is not base64 with its padding`);
  }
  return bytes;
}
