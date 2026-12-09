"""A refusal: the one way a request is turned down, with its code and what to do about it."""

STATUS = {
    "malformed": 400,
    "not_signed_in": 401,
    "bad_link": 403,
    "link_expired": 403,
    "not_found": 404,
    "not_out_yet": 409,
    "not_coming": 409,
    "has_left": 410,
    "bad_range": 422,
    "bad_search": 422,
    "bad_time": 422,
    "unknown_channel": 422,
    "unknown_series": 422,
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
