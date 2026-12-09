"""A refusal: the one way a request is turned down, with its code and what to do about it."""

STATUS = {
    "malformed": 400,
    "not_signed_in": 401,
    "not_organiser": 403,
    "not_invited": 403,
    "not_found": 404,
    "room_taken": 409,
    "already_cancelled": 409,
    "request_id_used": 409,
    "bad_time": 422,
    "bad_repeat": 422,
    "room_too_small": 422,
    "unknown_person": 422,
    "unknown_room": 422,
    "bad_range": 422,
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
