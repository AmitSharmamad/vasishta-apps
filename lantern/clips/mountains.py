"""Scenes of walks in the mountains."""

from itertools import pairwise

from canvas import Canvas, Point, ease, mix, turned, wave
from travel import walker

INK, WHITE, SNOW = "#26394d", "#ffffff", "#f4f8fb"
#: The names on a map that stand for a hut.
HUTS = ("hut", "1", "2", "3", "4")


def peaks(c: Canvas, shift: float, ground: float, high: float, colour: str, snow: bool) -> None:
    """A row of mountains that passes by slowly."""
    for place in range(-1, 6):
        number = place + int(shift // 150)
        x = place * 150 - shift % 150
        top = ground - high * (0.7 + number * 29 % 10 / 25)
        left, right = (x - 60, ground), (x + 230, ground)
        c.shape([left, (x + 75, top), right], colour)
        c.shape([(x + 75, top), right, (x + 100, ground)], mix(colour, INK, 0.12))
        if snow:
            deep = (ground - top) * 0.24
            a, b = x + 75 - 135 * 0.24, x + 75 + 155 * 0.24
            teeth: list[Point] = [(b, top + deep), (x + 90, top + deep * 0.75)]
            teeth += [(x + 75, top + deep * 1.2), (x + 60, top + deep * 0.75), (a, top + deep)]
            c.shape([(x + 75, top), *teeth], SNOW)


def trees(c: Canvas, shift: float, ground: float, colour: str) -> None:
    for place in range(-1, 17):
        number = place + int(shift // 42)
        x = place * 42 - shift % 42
        high = 34 + number * 13 % 22
        for layer in range(3):
            y = ground - high * layer * 0.3
            wide = 15 - layer * 3.5
            c.shape([(x - wide, y), (x, y - high * 0.5), (x + wide, y)], colour)


def map_of(c: Canvas, at: float, stops: list[tuple[float, float, str]]) -> None:
    """A walk drawn on a paper map, from stop to stop."""
    c.fill("#e6eed8", "#d3e2bf")
    for ring in range(7):
        for x, y in ((190.0, 110.0), (440.0, 190.0)):
            size = 150 - ring * 21
            c.oval(x, y, size * 1.3, size * 0.8, mix("#d3e2bf", "#b98d62", ring / 9))
            c.oval(x, y, size * 1.3 - 2, size * 0.8 - 2, mix("#e0ead0", "#d9bd98", ring / 7))
    c.oval(96, 262, 60, 17, "#69b3d6")
    points = [(x, y) for x, y, _ in stops]
    for start, end in pairwise(points):
        for dash in range(12):
            x, y = (a + (b - a) * dash / 12 for a, b in zip(start, end, strict=True))
            c.dot(x, y, 2.5, INK)
    gone = min(at / 2, len(stops) - 1.001)
    done = points[: int(gone) + 1]
    share = ease(gone % 1)
    start, end = points[int(gone)], points[int(gone) + 1]
    here = (start[0] + (end[0] - start[0]) * share, start[1] + (end[1] - start[1]) * share)
    c.line([*done, here], "#e2583e", 5)
    for x, y, name in stops:
        if name in HUTS:
            c.shape([(x - 12, y), (x, y - 12), (x + 12, y)], "#a63d29")
            c.box(x - 9, y - 1, 18, 11, "#fff6e3")
        else:
            c.dot(x, y, 6, INK)
        c.text(x, y - 24 if y < 225 else y + 24, name, 15, INK)
    c.dot(*here, 9, WHITE)
    c.dot(*here, 6, "#e2583e")


def map_one(c: Canvas, at: float) -> None:
    map_of(
        c,
        at,
        [
            (110, 240, "Bohinj"),
            (200, 150, "1"),
            (320, 110, "2"),
            (430, 80, "3"),
            (500, 170, "4"),
            (570, 240, "Trenta"),
        ],
    )


def map_three(c: Canvas, at: float) -> None:
    map_of(
        c,
        at,
        [
            (150, 200, "hut"),
            (240, 252, ""),
            (360, 262, "the way around"),
            (480, 220, ""),
            (520, 130, "hut"),
        ],
    )
    c.line([(150, 188), (260, 100), (380, 70), (520, 122)], "#8d99a6", 4)
    c.text(330, 62, "the ridge", 15, "#5d6b7a")


def backpack(c: Canvas, at: float) -> None:
    c.fill("#fbe9cf", "#f2cfa0")
    c.box(0, 276, 640, 84, "#c08a58")
    c.arc(320, 92, 34, 180, 360, "#2f6b4c", 12)
    c.box(236, 92, 168, 190, "#3f8f66", 40)
    c.box(258, 180, 124, 84, "#2f6b4c", 16)
    c.box(236, 120, 168, 14, "#2f6b4c")
    c.box(310, 112, 20, 32, "#e0a93b", 4)
    things = (
        (90, 150, "#5aa7c7", "water"),
        (112, 238, "#e2583e", "sleeping bag"),
        (538, 150, "#f6c026", "cash"),
        (520, 238, "#8d6cb0", "jacket"),
    )
    for number, (x, y, colour, name) in enumerate(things):
        grown = ease((at - 1 - number * 1.4) * 1.5)
        if grown > 0:
            sway = wave(at + number, 4, 3)
            c.box(x - 44 * grown, y - 24 * grown + sway, 88 * grown, 36 * grown, colour, 12)
            c.box(x - 34 * grown, y - 17 * grown + sway, 68 * grown, 5, mix(colour, WHITE, 0.5), 2)
            c.text(x, y + 28 + sway, name, 16, INK)


def climb(c: Canvas, at: float) -> None:
    c.fill("#86c5e6", "#fdebd0")
    c.dot(520, 70, 28, "#fff0ad")
    peaks(c, at * 4 + 40, 250, 190, "#93a9ba", True)
    peaks(c, at * 12 + 500, 270, 110, "#6f9a86", False)
    c.box(0, 268, 640, 92, "#6f9a86")
    c.shape([(0, 300), (640, 200), (640, 360), (0, 360)], "#5c8d5d")
    c.shape([(0, 306), (640, 206), (640, 222), (0, 322)], "#d9c19a")
    for stone in range(8):
        x = (stone * 97 - at * 34) % 776 - 60
        c.oval(x, 330 - x * 0.156, 13, 7, "#7d8f86")
    for number, coat in enumerate(("#e2583e", "#f6c026")):
        x = 250 + number * 72
        walker(c, x, 313 - x * 0.156, at + number * 0.3, coat)


def hut(c: Canvas, x: float, y: float, wall: str, roof: str, light: str) -> None:
    c.box(x, y - 70, 150, 72, wall)
    for plank in range(6):
        c.box(x, y - 60 + plank * 12, 150, 1.5, mix(wall, INK, 0.3))
    c.box(x + 106, y - 126, 16, 40, "#6b5f5a")
    c.shape([(x - 18, y - 66), (x + 75, y - 126), (x + 168, y - 66)], roof)
    for window in (18, 98):
        c.box(x + window, y - 50, 34, 26, light, 2)
        c.box(x + window + 16, y - 50, 2, 26, wall)
    c.box(x + 62, y - 44, 26, 46, mix(wall, INK, 0.5))


def smoke(c: Canvas, x: float, y: float, at: float, colour: str, back: str) -> None:
    for puff in range(4):
        rise = (at * 0.28 + puff / 4) % 1
        c.dot(
            x + rise * 30 + wave(rise, 1, 6), y - rise * 70, 5 + rise * 11, mix(colour, back, rise)
        )


def hut_night(c: Canvas, at: float) -> None:
    c.fill("#121c3d", "#43508a")
    for star in range(46):
        x, y = star * 137 % 640, star * 71 % 190
        bright = 0.5 + wave(at + star, 3 + star % 4, 0.4)
        c.dot(x, y, 0.9 + star % 3 * 0.4, mix("#43508a", WHITE, bright))
    c.dot(520, 66, 24, "#f5efcf")
    c.dot(510, 60, 22, "#1b2649")
    peaks(c, 70, 270, 170, "#2b3767", True)
    c.box(0, 262, 640, 100, "#1c2a3d")
    trees(c, 10, 272, "#16222f")
    smoke(c, 358, 148, at, "#7e88b5", "#2b3767")
    c.oval(312, 282, 150, 12, "#3a3f4a")
    hut(c, 236, 280, "#6a4530", "#3a2a2a", mix("#ffc95c", "#ffe39b", 0.5 + wave(at, 2.3, 0.4)))


def lakes(c: Canvas, at: float) -> None:
    c.fill("#8ecbe8", "#e9f5ea")
    peaks(c, 30, 170, 130, "#9db0bd", True)
    c.box(0, 168, 640, 192, "#86b37c")
    trees(c, 100, 178, "#4d7d5b")
    colours = ("#3f9fc4", "#58bfae", "#2f7fa6", "#79c7c2", "#4a8fd0", "#3aa58c", "#66b4dd")
    places = ((90, 204), (250, 196), (430, 202), (570, 222), (170, 246), (350, 240), (500, 268))
    for number, ((x, y), colour) in enumerate(zip(places, colours, strict=True)):
        grown = ease(at * 0.8 - number * 0.6)
        wide = (52 + (y - 190) * 0.4) * grown
        c.oval(x, y, wide + 4 * grown, wide * 0.26 + 3 * grown, "#d8d2b0")
        c.oval(x, y, wide, wide * 0.26, colour)
        c.oval(
            x - wide * 0.2,
            y - 2,
            wide * 0.4,
            1.6,
            mix(colour, WHITE, 0.55 + wave(at + number, 3, 0.2)),
        )
        if grown > 0.9:
            c.text(x, y + 1, str(number + 1), 14, WHITE)


def calendar(c: Canvas, at: float) -> None:
    """August as a page whose beds fill up."""
    c.fill("#fdeedd", "#f5d3b0")
    c.box(150, 46, 340, 236, WHITE, 14)
    c.box(150, 46, 340, 50, "#e2583e", 14)
    c.box(150, 80, 340, 18, "#e2583e")
    c.text(320, 72, "August", 25, WHITE)
    for day in range(31):
        column, row = (day + 6) % 7, (day + 6) // 7
        x, y = 174 + column * 43, 106 + row * 28
        taken = at * 3.4 > (day * 11 % 31) and day not in (3, 24)
        c.box(x, y, 36, 24, "#f3b9a8" if taken else "#cfe8d2", 5)
        c.text(x + 18, y + 12, str(day + 1), 13, INK)


def cloud(c: Canvas, x: float, y: float, size: float, colour: str) -> None:
    for side, up, round_ in ((-34, 4, 22), (-8, -10, 30), (24, -2, 25), (48, 8, 16)):
        c.dot(x + side * size, y + up * size, round_ * size, colour)
    c.box(x - 50 * size, y + 4 * size, 108 * size, 21 * size, colour, 10 * size)


def storm(c: Canvas, at: float) -> None:
    dark = ease((at - 1) / 5)
    flash = dark > 0.9 and at % 3.2 < 0.18
    c.fill(mix("#82c4e6", "#4b5670", dark), mix("#f7ecd2", "#8f96a3", dark))
    peaks(c, 60, 270, 180, mix("#93a9ba", "#5d6b7d", dark), True)
    c.box(0, 262, 640, 98, mix("#6da06b", "#47644f", dark))
    for number in range(5):
        x = number * 150 + 20 - 260 * (1 - dark)
        cloud(c, x + wave(at, 9, 8), 70 + number % 2 * 22, 1.5, mix("#ffffff", "#59627a", dark))
    if dark > 0.7:
        for drop in range(60):
            x, y = drop * 397 % 660, (drop * drop * 37 + at * 420) % 250 + 90
            c.line([(x, y), (x - 4, y + 13)], "#a9c4dc", 1.5)
    if flash:
        c.shape(
            [(418, 100), (380, 172), (406, 172), (386, 240), (446, 156), (418, 156), (446, 100)],
            "#ffe680",
        )
    hut(c, 110, 284, "#7b5238", "#46302c", "#ffd36b")


def ridge(c: Canvas, at: float) -> None:
    c.fill("#6fb4de", "#e8f2f5")
    peaks(c, at * 3, 330, 180, "#b4c6d3", True)
    edge: list[Point] = [
        (0, 250),
        (70, 214),
        (130, 226),
        (210, 168),
        (280, 182),
        (370, 122),
        (450, 140),
        (540, 92),
        (640, 116),
    ]
    c.shape([*edge, (640, 360), (0, 360)], "#7c8794")
    c.shape([(210, 168), (280, 182), (300, 360), (150, 360)], "#6b7682")
    c.shape([(370, 122), (450, 140), (480, 360), (350, 360)], "#6b7682")
    for start, end in pairwise(edge):
        c.line([(start[0], start[1] - 26), (end[0], end[1] - 26)], "#3b4754", 2)
        c.line([(start[0], start[1] - 26), start], "#3b4754", 4)
    x = 40 + at * 24 % 560
    for start, end in pairwise(edge):
        if start[0] <= x < end[0]:
            y = start[1] + (end[1] - start[1]) * (x - start[0]) / (end[0] - start[0])
            walker(c, x, y, at, "#e2583e")
            c.arc(x + 1, y - 68, 10, 180, 360, "#f6c026", 8)


def summit(c: Canvas, at: float) -> None:
    c.fill("#4f9fd6", "#fbe8c9")
    c.box(0, 196, 640, 164, "#7fc0da")
    peaks(c, 200, 270, 90, "#a8bccb", True)
    c.shape([(120, 360), (330, 138), (540, 360)], "#75808d")
    c.shape([(330, 138), (540, 360), (380, 360)], "#646f7c")
    c.box(327, 66, 5, 76, INK)
    flag = [(332 + n * 7, 68 + wave(at * 1.4 - n / 5, 1.6, n * 0.7)) for n in range(11)]
    c.shape([*flag, *((x, y + 34) for x, y in reversed(flag))], "#e2583e")
    walker(c, 296, 176, 0.225, "#f6c026")
    for number in range(4):
        x = 720 - at * 22 - number * 170
        cloud(c, x % 900 - 130, 236 + number % 2 * 34, 1.2, "#f3f6f8")


def river(c: Canvas, at: float) -> None:
    c.fill("#9bd3ec", "#e7f4e6")
    peaks(c, 90, 170, 130, "#9fb4c0", True)
    c.box(0, 164, 640, 196, "#79ab70")
    trees(c, 60, 176, "#477a55")
    c.shape(
        [(290, 168), (340, 168), (470, 230), (640, 320), (640, 360), (90, 360), (230, 240)],
        "#e5dfc9",
    )
    c.shape(
        [(300, 168), (332, 168), (440, 236), (590, 330), (610, 360), (130, 360), (256, 240)],
        "#2fb59b",
    )
    for gleam in range(16):
        share = (at * 0.16 + gleam / 16) % 1
        y = 172 + 188 * share * share
        middle = 316 + 40 * share + wave(gleam * 2.3, 5, 120 * share)
        c.box(middle, y, 6 + 46 * share, 1 + 2.5 * share, "#9be6d3", 1)
    for x, y, size in ((240, 300, 20), (500, 316, 24), (284, 232, 10), (412, 250, 12)):
        c.oval(x, y, size * 1.4, size * 0.8, "#f1f1ea")


def marker(c: Canvas, at: float) -> None:
    c.fill("#a7cfe0", "#f6e7cf")
    peaks(c, at * 5 + 70, 230, 80, "#8fa3ad", True)
    c.box(0, 224, 640, 136, "#9aa97c")
    for tuft in range(14):
        x = (tuft * 53 - at * 12) % 742 - 50
        c.oval(x, 250 + tuft * 17 % 90, 18, 5, "#86966a")
    c.shape([(230, 296), (250, 170), (300, 112), (366, 124), (404, 200), (418, 296)], "#7f8990")
    c.shape([(366, 124), (404, 200), (418, 296), (360, 296), (340, 190)], "#6d777f")
    drawn = ease(at / 2)
    c.box(276, 168, 88 * drawn, 18, "#d3372b", 3)
    if at > 1.4:
        c.box(311, 168, 18, 84 * ease((at - 1.4) / 1.4), "#d3372b", 3)
    walker(c, 90 + at * 8, 302, at, "#3f7dc0")


def hut_red(c: Canvas, at: float) -> None:
    c.fill("#b7d8e6", "#fbe9d0")
    peaks(c, 10, 240, 120, "#93a7b3", True)
    c.box(0, 232, 640, 128, "#8ea273")
    smoke(c, 353, 138, at, "#ffffff", "#b5cbd6")
    hut(c, 230, 276, "#b5382c", "#3d4a52", "#ffe7a8")
    c.box(236, 206, 138, 3, WHITE)
    c.ring(476, 208, 15, "#e0a93b", 7)
    sway = wave(at, 3, 6)
    end = turned(476, 222, 62, 180 + sway)
    c.line([(476, 222), end], "#e0a93b", 7)
    c.line([end, (end[0] + 14, end[1])], "#e0a93b", 6)


def fjord(c: Canvas, at: float) -> None:
    c.fill("#86bdd9", "#e3eff0")
    c.box(0, 200, 640, 160, "#3d7f9e")
    for side in (0, 1):
        for layer, colour in enumerate(("#8fabb5", "#648a7c", "#446b5c")):
            x = 250.0 - layer * 70
            points: list[Point] = [
                (0, 40 + layer * 34),
                (x * 0.5, 66 + layer * 34),
                (x, 206 + layer * 18),
                (0, 206 + layer * 18),
            ]
            c.shape([(640 - px if side else px, py) for px, py in points], colour)
    c.box(91, 100, 6, 110, "#eaf6fb")
    for drop in range(5):
        c.box(91, 100 + (at * 70 + drop * 22) % 106, 6, 7, "#b9dcea")
    for gleam in range(14):
        x = 210 + gleam * 83 % 250 + wave(at + gleam, 4, 8)
        c.box(x, 214 + gleam * 9, 24 + gleam * 2, 2, "#79b2cb", 1)
    x = 230 + at * 9 % 200
    y = 238 + wave(at, 2.2, 1.5)
    c.shape([(x, y), (x + 64, y), (x + 52, y + 15), (x + 10, y + 15)], "#b5382c")
    c.shape([(x + 30, y - 46), (x + 30, y - 4), (x + 60, y - 4)], WHITE)
    c.box(x + 27, y - 50, 3, 50, INK)


SCENES = {
    "map_one": map_one,
    "map_three": map_three,
    "backpack": backpack,
    "climb": climb,
    "hut_night": hut_night,
    "lakes": lakes,
    "calendar": calendar,
    "storm": storm,
    "ridge": ridge,
    "summit": summit,
    "river": river,
    "marker": marker,
    "hut_red": hut_red,
    "fjord": fjord,
}
