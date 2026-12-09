"""A refusal: the one way a request is turned down, with its code and what to do about it."""

STATUS = {
    "malformed": 400,
    "not_signed_in": 401,
    "not_found": 404,
    "request_id_used": 409,
    "already_claimed": 409,
    "already_sent": 409,
    "already_appealed": 409,
    "claim_closed": 409,
    "not_decided": 409,
    "unknown_policy": 422,
    "unknown_cover": 422,
    "event_in_future": 422,
    "outside_policy": 422,
    "too_late": 422,
    "bad_document": 422,
    "too_many_documents": 422,
    "appeal_too_late": 422,
    "bad_time": 422,
}


class Refused(Exception):
    def __init__(self, code: str, message: str, details: dict[str, object] | None = None) -> None:
        super().__init__(message)
        self.code = code
        self.message = message
        self.details = details or {}

    @property
    def status(self) -> int:
        return STATUS[self.code]

    def body(self) -> dict[str, object]:
        return {"error": {"code": self.code, "message": self.message, "details": self.details}}
