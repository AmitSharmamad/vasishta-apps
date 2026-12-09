"""A picture to draw on in the film's own measures, 640 by 360, with smooth edges."""

import math
from collections.abc import Sequence
from functools import cache

from PIL import Image, ImageColor, ImageDraw, ImageFont

WIDTH, HEIGHT = 640, 360
#: Everything is drawn this much larger and then made smaller, which smooths the edges.
FINE = 2
#: A font of the machine that draws the films; it is not part of this folder.
FONT = "/System/Library/Fonts/Avenir Next.ttc"
BOLD, MEDIUM = 0, 5

Point = tuple[float, float]


def mix(one: str, other: str, share: float) -> str:
    """The colour between two, from 0 for the first to 1 for the other."""
    part = min(max(share, 0.0), 1.0)
    pairs = zip(ImageColor.getrgb(one)[:3], ImageColor.getrgb(other)[:3], strict=True)
    return "#" + "".join(f"{round(a + (b - a) * part):02x}" for a, b in pairs)


def ease(share: float) -> float:
    """From 0 to 1, slow at both ends."""
    part = min(max(share, 0.0), 1.0)
    return part * part * (3 - 2 * part)


def wave(at: float, every: float, size: float = 1.0) -> float:
    return size * math.sin(2 * math.pi * at / every)


def turned(x: float, y: float, length: float, degrees: float) -> Point:
    """The point this far from another, where 0 degrees is up and 90 is to the right."""
    angle = math.radians(degrees)
    return x + length * math.sin(angle), y - length * math.cos(angle)


@cache
def font(size: int, face: int) -> ImageFont.FreeTypeFont:
    return ImageFont.truetype(FONT, size * FINE, index=face)


@cache
def sky(top: str, bottom: str) -> Image.Image:
    """A background that goes from one colour to another."""
    column = Image.new("RGB", (1, HEIGHT * FINE))
    for y in range(HEIGHT * FINE):
        colour = ImageColor.getrgb(mix(top, bottom, y / (HEIGHT * FINE)))
        column.putpixel((0, y), colour)
    return column.resize((WIDTH * FINE, HEIGHT * FINE))


class Canvas:
    def __init__(self, top: str, bottom: str) -> None:
        self.fill(top, bottom)

    def fill(self, top: str, bottom: str) -> None:
        self.image = sky(top, bottom).copy()
        self.pen = ImageDraw.Draw(self.image)

    def box(
        self, x: float, y: float, width: float, height: float, colour: str, round_: float = 0
    ) -> None:
        if min(width, height) * FINE >= 1:
            ends = (x * FINE, y * FINE, (x + width) * FINE - 1, (y + height) * FINE - 1)
            self.pen.rounded_rectangle(ends, round_ * FINE, colour)

    def oval(self, x: float, y: float, wide: float, high: float, colour: str) -> None:
        """`wide` and `high` are from the middle to the edge."""
        if wide > 0 and high > 0:
            ends = ((x - wide) * FINE, (y - high) * FINE, (x + wide) * FINE, (y + high) * FINE)
            self.pen.ellipse(ends, colour)

    def dot(self, x: float, y: float, size: float, colour: str) -> None:
        self.oval(x, y, size, size, colour)

    def ring(self, x: float, y: float, size: float, colour: str, width: float) -> None:
        self.arc(x, y, size, 0, 360, colour, width)

    def arc(
        self, x: float, y: float, size: float, start: float, end: float, colour: str, width: float
    ) -> None:
        """Part of a ring; 0 degrees is to the right, and it goes clockwise."""
        ends = ((x - size) * FINE, (y - size) * FINE, (x + size) * FINE, (y + size) * FINE)
        self.pen.arc(ends, start, end, colour, round(width * FINE))

    def shape(self, points: Sequence[Point], colour: str) -> None:
        self.pen.polygon([(x * FINE, y * FINE) for x, y in points], colour)

    def line(self, points: Sequence[Point], colour: str, width: float) -> None:
        """A line with round ends and corners."""
        large = [(x * FINE, y * FINE) for x, y in points]
        self.pen.line(large, colour, round(width * FINE), joint="curve")
        for x, y in (points[0], points[-1]):
            self.dot(x, y, width / 2 - 0.25, colour)

    def text(
        self,
        x: float,
        y: float,
        words: str,
        size: int,
        colour: str,
        face: int = BOLD,
        anchor: str = "mm",
    ) -> None:
        self.pen.text((x * FINE, y * FINE), words, colour, font(size, face), anchor)

    def drop(self, x: float, y: float, size: float, colour: str) -> None:
        self.dot(x, y, size, colour)
        self.shape(
            [
                (x - size * 0.9, y - size * 0.4),
                (x, y - size * 2.2),
                (x + size * 0.9, y - size * 0.4),
            ],
            colour,
        )

    def finished(self) -> Image.Image:
        return self.image.reduce(FINE)
