/** A refusal: the one way a request is turned down, with its code and what to do about it. */

const STATUS = {
  malformed: 400,
  not_signed_in: 401,
  not_yours: 403,
  wrong_origin: 403,
  not_found: 404,
  wrong_method: 405,
  already_deleted: 409,
  too_late: 409,
  request_id_used: 409,
  line_busy: 409,
  not_ringing: 409,
  not_connected: 409,
  wrong_side: 409,
  media_taken: 409,
  no_media: 409,
  no_such_call: 409,
  wrong_chat: 422,
  bad_position: 422,
  not_in_chat: 422,
  bad_time: 422,
  bad_data: 422,
};

export type Code = keyof typeof STATUS;

export interface Problem {
  code: Code;
  message: string;
  details: Record<string, unknown>;
}

export class Refused extends Error {
  readonly code: Code;
  readonly details: Record<string, unknown>;

  constructor(code: Code, message: string, details: Record<string, unknown> = {}) {
    super(message);
    this.code = code;
    this.details = details;
  }

  get status(): number {
    return STATUS[this.code];
  }

  body(): { error: Problem } {
    return { error: { code: this.code, message: this.message, details: this.details } };
  }
}
