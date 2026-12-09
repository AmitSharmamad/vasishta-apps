/** A refusal: the one way a request is turned down, with its code and what to do about it. */

export type Code =
  | "not_signed_in"
  | "malformed"
  | "bad_text"
  | "bad_time"
  | "not_found"
  | "unknown_person"
  | "not_a_channel"
  | "message_deleted"
  | "not_member"
  | "not_author"
  | "not_waiting"
  | "bad_cursor"
  | "address_refused";

export class Refused extends Error {
  readonly code: Code;

  constructor(code: Code, message: string) {
    super(message);
    this.code = code;
  }

  body(): { ok: false; error: Code; message: string } {
    return { ok: false, error: this.code, message: this.message };
  }
}
