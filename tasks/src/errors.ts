/** The one way a request is turned down. */

export type Code =
  | "MALFORMED"
  | "NOT_SIGNED_IN"
  | "NOT_FOUND"
  | "REQUEST_ID_USED"
  | "TASK_CLOSED"
  | "UNKNOWN_PERSON"
  | "NAME_TAKEN"
  | "BAD_DATE"
  | "TOO_EARLY"
  | "WRONG_STEP"
  | "BLOCKED"
  | "FOLLOWER_DONE"
  | "CIRCLE"
  | "ALREADY_LINKED"
  | "NOT_LINKED"
  | "INTERNAL";

export class Refused extends Error {
  readonly code: Code;
  readonly details: Record<string, unknown>;

  constructor(code: Code, message: string, details: Record<string, unknown> = {}) {
    super(message);
    this.code = code;
    this.details = details;
  }
}
