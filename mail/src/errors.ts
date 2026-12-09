/** A refusal: the one way a request is turned down, with its code and what to do about it. */

const STATUS = {
  malformed: 400,
  bad_page: 400,
  not_signed_in: 401,
  not_found: 404,
  in_trash: 409,
  not_sent: 409,
  not_a_draft: 409,
  too_late: 409,
  label_exists: 409,
  bad_address: 422,
  bad_attachment: 422,
  incomplete: 422,
  unknown_label: 422,
  bad_range: 422,
  webhook_refused: 422,
};

export class Refused extends Error {
  readonly code: keyof typeof STATUS;
  readonly details: Record<string, unknown>;

  constructor(code: keyof typeof STATUS, message: string, details: Record<string, unknown> = {}) {
    super(message);
    this.code = code;
    this.details = details;
  }

  get status(): number {
    return STATUS[this.code];
  }

  body(): object {
    return { error: { code: this.code, message: this.message, details: this.details } };
  }
}
