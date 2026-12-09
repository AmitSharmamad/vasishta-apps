"""Captions as a WebVTT file (18)."""

from html import escape

from app.shapes import Caption


def clock(seconds: int) -> str:
    return f"{seconds // 3600:02}:{seconds // 60 % 60:02}:{seconds % 60:02}.000"


def webvtt(captions: list[Caption]) -> str:
    cues = [
        f"{clock(one.start)} --> {clock(one.end)}\n{escape(one.text, quote=False)}\n"
        for one in captions
    ]
    return "\n".join(["WEBVTT\n", *cues])
