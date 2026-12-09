"""Scenes of a pond through the year, and of a cat."""

from dataclasses import dataclass

from canvas import Canvas, Point, ease, mix, turned, wave

INK, WHITE = "#22333b", "#ffffff"


@dataclass(frozen=True)
class Season:
    top: str
    bottom: str
    bank: str
    water: str
    reed: str
    #: How much of the water is there, and how high the reeds are, from 0 to 1.
    full: float
    high: float


EARLY = Season("#b8c7cf", "#e9e6dc", "#9a9276", "#7c97a0", "#b39c68", 1, 0.45)
SPRING = Season("#93d2ec", "#eef7dc", "#86b865", "#5aa6ad", "#5f9e48", 1, 0.8)
SUMMER = Season("#6fc0e8", "#fdf1c9", "#7fae55", "#4d9a9c", "#4f8f40", 1, 1)
DRY = Season("#8fc5dc", "#fde3a7", "#c7ac62", "#6f9a8c", "#a99a4c", 0.55, 0.9)
RAIN = Season("#6f8798", "#b9c8c9", "#6f9a55", "#4f7f8c", "#4f8046", 0.85, 1)
AUTUMN = Season("#d8b48a", "#f9e3bd", "#b98a4a", "#6d8583", "#b07a36", 1, 0.8)
ICE = Season("#c3d6e6", "#f3e9ea", "#d5dbdc", "#b6d3e0", "#a79b82", 1, 0.6)


def pond(c: Canvas, at: float, season: Season) -> None:
    c.fill(season.top, season.bottom)
    far = mix(season.bank, season.bottom, 0.45)
    for hill in range(5):
        c.oval(hill * 170 - 20, 176, 130, 34 + hill * 13 % 24, far)
    c.box(0, 168, 640, 192, season.bank)
    c.oval(330, 250, 280, 64, mix(season.bank, "#6b5a3c", 0.45))
    c.oval(330, 250, 272 * (0.4 + 0.6 * season.full), 58 * season.full, season.water)
    light = mix(season.water, WHITE, 0.35)
    for gleam in range(9):
        x = 330 + (gleam * 89 % 300 - 150) * season.full + wave(at + gleam, 5, 8)
        c.box(x, 250 + (gleam * 31 % 70 - 35) * season.full, 34, 2, light, 1)


def reeds(c: Canvas, at: float, season: Season) -> None:
    for number in range(22):
        left = number < 11
        x = 20 + number * 11 if left else 500 + (number - 11) * 12
        high = (70 + number * 29 % 56) * season.high
        bend = wave(at + number * 0.21, 4, 5) * season.high
        foot = 292 + number * 17 % 22
        top = (x + bend, foot - high)
        c.line([(x, foot), (x + bend * 0.4, foot - high * 0.5), top], season.reed, 3.5)
        if number % 3 == 0 and season.high > 0.5:
            c.line([top, (top[0] + bend * 0.1, top[1] - 17)], "#6e4526", 7)


def lily(c: Canvas, x: float, y: float, flower: bool, water: str) -> None:
    c.oval(x, y, 27, 8, "#4c9350")
    c.shape([(x, y), (x + 30, y - 5), (x + 30, y + 4)], water)
    if flower:
        for petal in (-60, -30, 0, 30, 60):
            c.line([(x - 4, y - 3), turned(x - 4, y - 3, 15, petal)], "#f6bfd3", 6)
        c.dot(x - 4, y - 6, 4, "#f7cf4d")


def duck(c: Canvas, x: float, y: float, size: float) -> None:
    c.oval(x, y, 24 * size, 11 * size, "#8a6748")
    c.shape(
        [
            (x - 34 * size, y - 10 * size),
            (x - 14 * size, y - 6 * size),
            (x - 16 * size, y + 5 * size),
        ],
        "#6f5038",
    )
    c.line([(x + 17 * size, y - 3 * size), (x + 20 * size, y - 16 * size)], "#2f7a52", 8 * size)
    c.dot(x + 21 * size, y - 19 * size, 8 * size, "#2f7a52")
    c.box(x + 27 * size, y - 20 * size, 12 * size, 5 * size, "#e8a53a", 2)
    c.dot(x + 23 * size, y - 21 * size, 1.6 * size, WHITE)


def pond_early(c: Canvas, at: float) -> None:
    pond(c, at, EARLY)
    for tree in (150, 420, 560):
        c.line([(tree, 180), (tree, 90)], "#6d5f52", 7)
        for side in (-1, 1):
            for branch in range(3):
                start = (tree, 150 - branch * 22)
                c.line([start, (tree + side * (34 - branch * 7), 122 - branch * 24)], "#6d5f52", 3)
    reeds(c, at, EARLY)
    for bubble in range(4):
        size = (at * 0.4 + bubble / 4) % 1
        c.ring(
            260 + bubble * 46,
            252 + bubble % 2 * 16,
            3 + 15 * size,
            mix("#c4d4d9", "#7c97a0", size),
            2,
        )


def pond_spring(c: Canvas, at: float) -> None:
    pond(c, at, SPRING)
    c.dot(540, 62, 27, "#fff3b0")
    x = 200 + at * 14 % 220
    duck(c, x, 250 + wave(at, 2, 1.5), 1.2)
    for small in range(4):
        duck(c, x - 52 - small * 27, 254 + wave(at + small, 2, 1.5), 0.5)
    grown = Season(**{**vars(SPRING), "high": 0.4 + 0.6 * ease(at / 10)})
    reeds(c, at, grown)


def pond_dry(c: Canvas, at: float) -> None:
    less = 1 - 0.5 * ease(at / 9)
    pond(c, at, Season(**{**vars(DRY), "full": less}))
    c.dot(500, 66, 34 + wave(at, 3, 2), "#fff0a3")
    for crack in range(9):
        x = 110 + crack * 54
        c.line([(x, 300), (x + 12, 290 + crack % 3 * 4), (x + 26, 300)], "#8f7a48", 2)
    for x, y, flower in ((290, 246, True), (370, 256, False), (330, 236, False)):
        lily(c, x, y, flower, DRY.water)
    reeds(c, at, DRY)


def pond_rain(c: Canvas, at: float) -> None:
    pond(c, at, RAIN)
    for x in range(0, 700, 110):
        c.oval(x + wave(at + x, 9, 10), 24, 90, 34 + x % 3 * 6, "#566b7a")
    for ring in range(12):
        size = (at * 0.9 + ring * 0.29) % 1
        colour = mix("#bcd6db", RAIN.water, size)
        x, y = 170 + ring * 83 % 320, 226 + ring * 37 % 54
        c.arc(x, y, 3 + 12 * size, 0, 360, colour, 1.5)
    lily(c, 280, 254, True, RAIN.water)
    lily(c, 400, 244, False, RAIN.water)
    for drop in range(70):
        left, top = drop * 397 % 650, (drop * 211 + at * 380) % 300
        c.line([(left, top), (left - 3, top + 12)], "#d3e3e8", 1.4)
    reeds(c, at, RAIN)


def pond_autumn(c: Canvas, at: float) -> None:
    pond(c, at, AUTUMN)
    for tree, colour in ((130, "#d9822b"), (330, "#c7502c"), (520, "#e3a93a")):
        c.box(tree - 5, 120, 10, 62, "#6a4a34")
        for side, up, size in ((-26, 112, 30), (24, 110, 32), (0, 84, 34)):
            c.dot(tree + side, up, size, mix(colour, "#8a3b1f", size / 400))
    for leaf in range(22):
        fall = (at * 0.16 + leaf * 0.173) % 1
        x = 80 + leaf * 97 % 500 + wave(fall * 3 + leaf, 1, 14)
        colour = ("#e3a93a", "#c7502c", "#d9822b")[leaf % 3]
        c.oval(x, 90 + fall * 170, 6, 3.5 + wave(at + leaf, 1.2, 2), colour)
    for leaf in range(12):
        c.oval(170 + leaf * 71 % 320, 232 + leaf * 23 % 44, 7, 3, ("#e3a93a", "#c7502c")[leaf % 2])
    reeds(c, at, AUTUMN)


def pond_ice(c: Canvas, at: float) -> None:
    pond(c, at, ICE)
    grown = ease(at / 7)
    for line in range(9):
        x, y = 150 + line * 43, 236 + line * 29 % 36
        end = (x + (50 - line % 3 * 12) * grown, y - 14 * grown + line % 4 * 6)
        c.line([(x, y), ((x + end[0]) / 2, y + 4), end], WHITE, 1.8)
    reeds(c, at, ICE)
    for flake in range(34):
        top = (flake * 53 + at * 16) % 330
        c.dot(flake * 79 % 640 + wave(at + flake, 5, 9), top, 2 + flake % 3 * 0.6, WHITE)


def frog(c: Canvas, at: float) -> None:
    pond(c, at, SPRING)
    c.oval(330, 252, 120, 22, "#4c9350")
    c.shape([(330, 252), (460, 240), (460, 262)], SPRING.water)
    puff = max(wave(at, 2.2), 0)
    green, pale = "#6cbb45", "#d7ecb0"
    for side in (-1, 1):
        c.oval(330 + side * 62, 232, 30, 16, "#57a035")
        c.oval(330 + side * 76, 247, 20, 5, "#57a035")
    c.oval(330, 208, 66, 44, green)
    c.oval(330, 226, 46, 24 + 10 * puff, pale)
    for side in (-1, 1):
        c.dot(330 + side * 34, 166, 19, green)
        c.dot(330 + side * 34, 164, 12, "#fdf6d8")
        if at % 4 > 0.15:
            c.oval(330 + side * 34, 164, 8, 5, INK)
    c.arc(330, 178, 34, 35, 145, "#3f7a28", 3)
    for egg in range(26):
        x, y = 110 + egg * 37 % 96, 244 + egg * 23 % 34
        c.dot(x, y + wave(at + egg, 4, 1), 7, "#a9d3d3")
        c.dot(x, y + wave(at + egg, 4, 1), 2.5, INK)


def dragonfly(c: Canvas, at: float) -> None:
    pond(c, at, SUMMER)
    lily(c, 250, 250, True, SUMMER.water)
    lily(c, 420, 262, False, SUMMER.water)
    reeds(c, at, SUMMER)
    x, y = 330 + wave(at, 7, 110), 130 + wave(at, 3.1, 26)
    beat = wave(at, 0.17, 7)
    for wing, up in ((-12, -44), (14, -40)):
        tip: Point = (x + wing * 2.4, y + up + beat)
        c.line([(x, y), tip], "#d9eff5", 13)
        c.line([(x, y), tip], "#8fb9c6", 1.5)
        c.line([(x, y), (tip[0], y + 34 - beat)], "#e8f6fa", 11)
    for piece in range(7):
        c.dot(
            x - 14 - piece * 11,
            y + piece * 1.6,
            5.4 - piece * 0.3,
            ("#2f7fc0", "#1f5a94")[piece % 2],
        )
    c.oval(x + 4, y, 15, 9, "#1f5a94")
    c.dot(x + 21, y - 1, 8, "#3fa07a")


def geese(c: Canvas, at: float) -> None:
    pond(c, at, AUTUMN)
    c.dot(130, 92, 30, "#fff0c2")
    for number in range(9):
        side = (number + 1) // 2 * (1 if number % 2 else -1)
        x = 150 + at * 26 - abs(side) * 34
        y = 92 + side * 17
        beat = wave(at + number * 0.13, 0.9, 13)
        c.shape([(x - 7, y), (x + 7, y), (x - 8, y - 5 - beat)], "#8a7b67")
        c.oval(x, y, 13, 4.5, "#5d5244")
        c.line([(x + 10, y - 1), (x + 24, y - 4)], "#3b342b", 3.5)
        c.dot(x + 25, y - 4, 3, "#3b342b")
        c.shape([(x - 4, y), (x + 8, y), (x - 4, y - beat * 1.5)], "#74675a")
    reeds(c, at, AUTUMN)


FUR, STRIPE, NOSE = "#e39a4f", "#b86f2c", "#e0778a"


def head(c: Canvas, x: float, y: float, eyes: float) -> None:
    """A cat's head; `eyes` is how far they are open, from 0 to 1."""
    for side in (-1, 1):
        c.shape([(x + side * 70, y - 24), (x + side * 62, y - 104), (x + side * 12, y - 62)], FUR)
        c.shape(
            [(x + side * 60, y - 42), (x + side * 56, y - 84), (x + side * 28, y - 60)], "#f3c3a0"
        )
    c.oval(x, y, 82, 70, FUR)
    for stripe in (-18, 0, 18):
        c.line([(x + stripe, y - 64 + abs(stripe) * 0.2), (x + stripe * 0.8, y - 42)], STRIPE, 7)
    c.oval(x, y + 30, 36, 24, "#fbe7cf")
    for side in (-1, 1):
        if eyes > 0.1:
            c.oval(x + side * 34, y - 6, 15, 15 * eyes, "#dff0a6")
            c.oval(x + side * 34, y - 6, 5, 13 * eyes, INK)
        else:
            c.arc(x + side * 34, y - 12, 13, 20, 160, INK, 4)
        for whisker in (-8, 2, 12):
            c.line(
                [(x + side * 40, y + 26 + whisker / 2), (x + side * 98, y + 20 + whisker * 1.6)],
                WHITE,
                1.8,
            )
    c.shape([(x - 8, y + 14), (x + 8, y + 14), (x, y + 24)], NOSE)
    c.arc(x - 9, y + 26, 9, 10, 150, INK, 2.5)
    c.arc(x + 9, y + 26, 9, 30, 170, INK, 2.5)


def room(c: Canvas) -> None:
    c.fill("#e3f0ea", "#bfdccf")
    c.box(0, 262, 640, 98, "#d1a679")
    c.box(0, 262, 640, 6, "#e3be95")


def bottle(c: Canvas, x: float, y: float) -> None:
    """Eye drops, upside down, with the tip at this point."""
    c.shape([(x - 4, y - 14), (x + 4, y - 14), (x + 1.5, y), (x - 1.5, y)], "#dbe7ee")
    c.box(x - 12, y - 24, 24, 11, "#3f7dc0", 3)
    c.box(x - 17, y - 76, 34, 54, WHITE, 8)
    c.box(x - 17, y - 60, 34, 20, "#8dbbe6")


def cat(c: Canvas, at: float) -> None:
    room(c)
    c.box(150, 240, 340, 40, "#7fb2d6", 14)
    c.box(150, 252, 340, 6, "#b5d5ea")
    c.oval(320, 236, 92, 44, FUR)
    tail = [(410 + n * 9, 250 - n * 8 + wave(at + n / 6, 3, 5)) for n in range(8)]
    c.line(tail, FUR, 17)
    head(c, 320, 150, 0 if at % 3.7 < 0.15 else 1)
    c.oval(110, 278, 34, 10, WHITE)
    for treat in (-14, 0, 14):
        c.dot(110 + treat, 272 - (treat == 0) * 6, 8, "#a5673f")
    c.box(543, 224, 34, 52, WHITE, 8)
    c.box(543, 238, 34, 20, "#8dbbe6")
    c.box(549, 206, 22, 20, "#3f7dc0", 4)


def cat_drop(c: Canvas, at: float) -> None:
    room(c)
    c.oval(320, 290, 120, 50, FUR)
    share = at % 4.5
    falling = 1.6 < share < 2.2
    head(c, 320, 188, 0 if 2.2 <= share < 2.9 else 1)
    y = 118 + wave(at, 4.5, 4)
    bottle(c, 354, y)
    if falling:
        fall = (share - 1.6) / 0.6
        c.drop(354, y + 8 + fall * fall * (174 - y), 5, "#4aa3df")


def eight_hours(c: Canvas, at: float) -> None:
    c.fill("#e8e4f4", "#cdc3e6")
    c.dot(320, 162, 116, "#4d4378")
    c.dot(320, 162, 106, WHITE)
    for hour in range(24):
        ends = [turned(320, 162, size, hour * 15) for size in (94, 102)]
        c.line(ends, "#b3a9d4", 2)
    times = (("6", 6), ("14", 14), ("22", 22))
    now = at * 1.9 % 24
    c.line([(320, 162), turned(320, 162, 60, now * 15)], "#4d4378", 7)
    c.dot(320, 162, 9, "#4d4378")
    for name, hour in times:
        x, y = turned(320, 162, 78, hour * 15)
        near = min(abs(now - hour), 24 - abs(now - hour)) < 1
        c.drop(x, y + 2, 17 if near else 13, "#4aa3df")
        c.text(x, y + 2, name, 14, WHITE)


def cat_happy(c: Canvas, at: float) -> None:
    room(c)
    c.oval(320, 282, 110, 48, FUR)
    head(c, 320, 180 + wave(at, 3, 3), 0)
    for number in range(5):
        rise = (at * 0.3 + number / 5) % 1
        x = 190 + number * 65 + wave(rise + number, 1, 10)
        y, size = 130 - rise * 90, 9 * (1 - rise * 0.5)
        colour = mix("#e0607a", "#d9ebe3", rise)
        c.dot(x - size * 0.5, y, size * 0.62, colour)
        c.dot(x + size * 0.5, y, size * 0.62, colour)
        c.shape(
            [
                (x - size * 1.05, y + size * 0.2),
                (x + size * 1.05, y + size * 0.2),
                (x, y + size * 1.5),
            ],
            colour,
        )


SCENES = {
    "pond_early": pond_early,
    "pond_spring": pond_spring,
    "pond_dry": pond_dry,
    "pond_rain": pond_rain,
    "pond_autumn": pond_autumn,
    "pond_ice": pond_ice,
    "frog": frog,
    "dragonfly": dragonfly,
    "geese": geese,
    "cat": cat,
    "cat_drop": cat_drop,
    "eight_hours": eight_hours,
    "cat_happy": cat_happy,
}
