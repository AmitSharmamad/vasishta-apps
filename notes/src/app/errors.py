"""A refusal: the one way a request is turned down, with its code and what to do about it."""

STATUS = {
    "malformed": 400,
    "not_signed_in": 401,
    "not_found": 404,
    "request_id_used": 409,
    "page_deleted": 409,
    "not_deleted": 409,
    "old_version": 409,
    "bad_title": 422,
    "no_match": 422,
    "many_matches": 422,
    "too_long": 422,
    "unknown_page": 422,
    "bad_parent": 422,
    "too_many": 422,
    "too_deep": 422,
    "bad_position": 422,
    "bad_time": 422,
    "failed": 500,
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
