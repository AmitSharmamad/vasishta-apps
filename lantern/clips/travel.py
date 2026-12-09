"""Scenes of cities: trams, streets and tickets."""

from canvas import MEDIUM, Canvas, ease, mix, turned, wave

INK, WHITE, YELLOW, RIVER = "#2b3a55", "#ffffff", "#f6c026", "#5aa7c7"
HOUSES = ("#f3d9c4", "#f2b8a0", "#f7e6b5", "#cfe3e8", "#eec9d2", "#ffffff")


def houses(c: Canvas, shift: float, ground: float, scale: float, faded: float) -> None:
    """A row of houses that passes by; `faded` takes colour away for those far off."""
    wide = 74 * scale
    for place in range(-1, int(640 / wide) + 2):
        number = place + int(shift // wide)
        x = place * wide - shift % wide
        high = (96 + number * 37 % 60) * scale
        colour = mix(HOUSES[number * 5 % 6], "#f5d9bd", faded)
        c.box(x, ground - high, wide - 1, high + 60, colour)
        roof = mix("#d0673f", "#f0cfae", faded)
        edge = [(x - 2, ground - high), (x + wide / 2, ground - high - 22 * scale)]
        c.shape([*edge, (x + wide + 1, ground - high)], roof)
        for row in range(int(high // (34 * scale))):
            for side in (0.2, 0.6):
                y = ground - high + (12 + row * 34) * scale
                glass = mix("#5c7f99", colour, faded)
                c.box(x + wide * side, y, 14 * scale, 20 * scale, glass, 2)


def car(c: Canvas, x: float, y: float, colour: str, sign: str) -> None:
    """A tram with its left end at `x`, standing on `y`."""
    c.box(x, y - 104, 220, 92, colour, 12)
    c.box(x, y - 104, 220, 18, WHITE, 8)
    for window in range(5):
        c.box(x + 14 + window * 40, y - 78, 32, 32, "#bfe1ee", 4)
        c.dot(x + 30 + window * 40, y - 56, 8, ("#a5673f", "#e3b48d")[window % 2])
        c.box(x + 14 + window * 40, y - 49, 32, 5, colour)
    c.box(x + 8, y - 34, 204, 5, WHITE)
    c.box(x + 82, y - 120, 56, 20, INK, 4)
    c.text(x + 110, y - 110, sign, 14, YELLOW)
    for wheel in (50, 170):
        c.dot(x + wheel, y - 10, 14, INK)
        c.dot(x + wheel, y - 10, 5, "#9aa8bd")


def tram(c: Canvas, at: float) -> None:
    c.fill("#8fd0e8", "#fde6c4")
    c.dot(530, 70, 30, "#fff2b8")
    houses(c, at * 14 + 900, 190, 0.7, 0.6)
    houses(c, at * 42, 236, 1, 0)
    c.box(0, 236, 640, 124, "#b9aca0")
    for stone in range(12):
        c.box((stone * 64 - at * 80) % 768 - 64, 284, 36, 5, "#9b8d81", 2)
    c.box(0, 270, 640, 4, "#6f665f")
    c.line([(0, 102), (640, 102)], INK, 1.5)
    jolt = wave(at, 0.7, 0.8)
    c.line([(320, 150 + jolt), (340, 103)], INK, 3)
    car(c, 210, 272 + jolt, YELLOW, "28")


def clock_early(c: Canvas, at: float) -> None:
    light = ease(at / 8)
    c.fill("#35507e", "#f3a978")
    c.dot(110, 300 - 130 * light, 34, "#ffd98a")
    houses(c, 500, 300, 0.8, 0.25)
    c.dot(400, 140, 92, INK)
    c.dot(400, 140, 83, WHITE)
    for hour in range(12):
        ends = [turned(400, 140, size, hour * 30) for size in (70, 78)]
        c.line(ends, INK, 5 if hour % 3 == 0 else 2)
    time = 6.5 + 1.5 * light
    c.line([(400, 140), turned(400, 140, 42, time * 30)], INK, 7)
    c.line([(400, 140), turned(400, 140, 64, time * 360)], "#e2583e", 4)
    c.dot(400, 140, 7, INK)


def lisbon_route(c: Canvas, at: float) -> None:
    c.fill("#f5ead6", "#eedfc2")
    c.shape([(0, 250), (180, 262), (360, 240), (520, 270), (640, 256), (640, 360), (0, 360)], RIVER)
    for street in range(9):
        c.line([(street * 84 - 60, 20), (street * 84 + 40, 246)], "#fffaf0", 7)
        c.line([(0, 30 + street * 26), (640, 14 + street * 27)], "#fffaf0", 5)
    c.shape([(0, 262), (180, 274), (360, 252), (520, 282), (640, 268), (640, 360), (0, 360)], RIVER)
    stops = [(540, 60), (500, 130), (420, 196), (280, 170), (120, 120)]
    c.line(stops, "#d8a400", 9)
    gone = min(at / 2.4, 3.999)
    start, end = stops[int(gone)], stops[int(gone) + 1]
    share = ease(gone % 1)
    names = ("Martim Moniz", "Graça", "Portas do Sol", "Estrela", "Campo de Ourique")
    aside = ((0, -22), (34, 4), (64, 20), (0, -22), (0, -22))
    for number, ((x, y), name) in enumerate(zip(stops, names, strict=True)):
        c.dot(x, y, 10, INK)
        c.dot(x, y, 6, YELLOW if number <= gone + 0.1 else WHITE)
        c.text(x + aside[number][0], y + aside[number][1], name, 15, INK)
    left, top = (a + (b - a) * share for a, b in zip(start, end, strict=True))
    c.box(left - 17, top - 11, 34, 22, YELLOW, 6)
    c.text(left, top, "28", 13, INK)


def ticket(c: Canvas, at: float) -> None:
    c.fill("#cfe8ef", "#a3cfdd")
    c.box(390, 60, 130, 214, INK, 16)
    near = ease((at % 5 - 1) / 1.2)
    good = near >= 1
    c.box(406, 78, 98, 70, "#68b984" if good else "#4b5d80", 8)
    if good:
        c.line([(436, 113), (450, 127), (476, 98)], WHITE, 8)
    else:
        c.ring(455, 113, 20, WHITE, 4)
    for size in (20, 34):
        c.arc(455, 214, size, 200, 340, YELLOW, 5)
    x = 60 + 170 * near
    c.box(x, 130, 160, 96, WHITE, 10)
    c.box(x, 148, 160, 18, YELLOW)
    c.text(x + 80, 190, "24 h", 26, INK)
    c.text(x + 80, 212, "tram · metro · lift", 11, INK, MEDIUM)


def stairs(c: Canvas, at: float) -> None:
    c.fill("#9ad4ea", "#fdeccf")
    houses(c, 120, 150, 0.9, 0.35)
    for step in range(12):
        x = step * 54
        c.box(x, 290 - step * 17, 640, 200, mix("#d6c7b4", "#b5a28c", step % 2))
    c.box(0, 60, 96, 180, HOUSES[1])
    c.box(26, 110, 40, 60, "#5c7f99", 4)
    c.line([(70, 70), (640, 30)], INK, 1.5)
    for cloth in range(7):
        x = 130 + cloth * 68
        sway = wave(at + cloth * 0.4, 3, 4)
        y = 66 - (x - 70) * 40 / 570
        colour = ("#e2583e", WHITE, "#5aa7c7", YELLOW)[cloth % 4]
        c.shape([(x, y), (x + 30, y - 2), (x + 30 + sway, y + 38), (x + sway, y + 40)], colour)
    climbed = at * 0.9 % 11
    walker(c, 26 + climbed * 54, 290 - int(climbed) * 17, at, "#e2583e")


def walker(c: Canvas, x: float, y: float, at: float, coat: str) -> None:
    """Somebody with a bag, who stands on `y` and walks to the right."""
    swing = wave(at, 0.9, 9)
    c.line([(x, y - 24), (x + swing, y - 2)], INK, 6)
    c.line([(x, y - 24), (x - swing, y - 2)], "#1f2b40", 6)
    c.box(x - 19, y - 54, 13, 28, "#3f7d58", 5)
    c.box(x - 9, y - 56, 18, 36, coat, 8)
    c.dot(x + 1, y - 66, 9, "#e8b48c")
    c.arc(x + 1, y - 67, 9, 170, 350, "#54372a", 5)


def tiles(c: Canvas, at: float) -> None:
    """A wall of tiles that is laid one by one."""
    c.fill("#e8dcc8", "#e8dcc8")
    blue, pale = "#2d5fa8", "#8db4e0"
    for number in range(10 * 6):
        x, y = number % 10 * 64, number // 10 * 64
        grown = ease(at * 1.4 - (number * 7 % 60) / 10)
        if grown <= 0:
            continue
        half = 31 * grown
        middle_x, middle_y = x + 32, y + 32
        c.box(middle_x - half, middle_y - half, half * 2, half * 2, "#f7fafd", 2)
        for side in (0, 90, 180, 270):
            petal = turned(middle_x, middle_y, 13 * grown, side)
            c.dot(*petal, 8 * grown, blue)
            c.dot(*petal, 3.5 * grown, "#f7fafd")
            corner = turned(middle_x, middle_y, 37 * grown, side + 45)
            c.dot(*corner, 8 * grown, pale)
        c.dot(middle_x, middle_y, 5 * grown, YELLOW)


def viewpoint(c: Canvas, at: float) -> None:
    low = ease(at / 14)
    c.fill(mix("#7fb9de", "#59518c", low), mix("#fde2b8", "#f58f5f", low))
    c.dot(450, 90 + 90 * low, 34, "#ffe7a3")
    c.box(0, 186, 640, 90, mix(RIVER, "#8c6f96", low))
    for gleam in range(8):
        c.box(420 + wave(at + gleam, 3, 10), 194 + gleam * 9, 60 - gleam * 4, 2.5, "#ffdf9e", 1)
    red = "#b5402e"
    c.box(0, 168, 640, 5, red)
    for tower in (150, 330):
        c.box(tower, 96, 7, 96, red)
        c.box(tower + 18, 96, 7, 96, red)
        for side in (-1, 1):
            rope = [
                (tower + 12 + side * 9 * n, 98 + 68 * (1 - (1 - n / 10) ** 2)) for n in range(11)
            ]
            c.line(rope, red, 2)
    houses(c, 260, 296, 0.75, 0.1)
    c.box(0, 292, 640, 70, "#6d5a52")
    c.box(0, 276, 640, 7, INK)
    for post in range(17):
        c.box(post * 40, 276, 4, 30, INK)
    walker(c, 90, 300, 0.225, "#e2583e")


def bus(c: Canvas, at: float) -> None:
    c.fill("#8fcdea", "#e6f3d8")
    for far, colour in ((10, "#a9c5cf"), (26, "#7fae8c")):
        for hill in range(6):
            x = (hill * 190 - at * far) % 1140 - 250
            c.shape([(x, 236), (x + 130, 70 + far * 2 + hill % 3 * 22), (x + 260, 236)], colour)
    c.box(0, 232, 640, 130, "#6aa36f")
    c.box(0, 252, 640, 44, "#59606b")
    for stripe in range(9):
        c.box((stripe * 86 - at * 120) % 774 - 70, 272, 40, 4, WHITE)
    y = wave(at, 0.6, 1)
    c.box(200, 152 + y, 250, 106, "#e2583e", 14)
    c.box(200, 214 + y, 250, 9, WHITE)
    for window in range(5):
        c.box(214 + window * 46, 168 + y, 38, 34, "#cbe8f2", 5)
    c.text(326, 239 + y, "Trenta", 16, WHITE)
    for wheel in (252, 400):
        c.dot(wheel, 258, 19, INK)
        c.dot(wheel, 258, 8, "#b4bfcc")


def coins(c: Canvas, at: float) -> None:
    c.fill("#e8f0dc", "#c3d7a9")
    heaps = ((150, 6, "huts"), (320, 4, "food"), (490, 1, "bus"))
    c.box(60, 262, 520, 8, "#8ba56d", 4)
    for number, (x, count, name) in enumerate(heaps):
        for coin in range(count):
            fall = ease((at - number * 1.6 - coin * 0.35) * 2)
            if fall > 0:
                y = 252 - coin * 22 - 120 * (1 - fall)
                c.oval(x, y + 7, 46, 13, "#b98518")
                c.oval(x, y, 46, 13, YELLOW)
                c.oval(x, y, 34, 8, "#fbd75f")
        c.text(x, 286, name, 17, INK)


SCENES = {
    "tram": tram,
    "clock_early": clock_early,
    "lisbon_route": lisbon_route,
    "ticket": ticket,
    "stairs": stairs,
    "tiles": tiles,
    "viewpoint": viewpoint,
    "bus": bus,
    "coins": coins,
}
