"""Scenes of cooking."""

from canvas import Canvas, ease, mix, turned, wave

INK, WHITE, STEEL = "#4a3428", "#ffffff", "#a9b7bf"
DOUGH, CUSTARD, BURNT = "#eec58a", "#f9d24c", "#8a4b1f"


def table(c: Canvas) -> None:
    c.fill("#fff1d9", "#fbe0b5")
    for x in range(0, 640, 80):
        c.box(x, 0, 40, 230, "#fdebcb")
    c.box(0, 226, 640, 134, "#c88f5c")
    c.box(0, 226, 640, 6, "#dba774")


def whisk(c: Canvas, at: float) -> None:
    table(c)
    c.oval(320, 280, 130, 12, "#a9754a")
    c.shape([(190, 160), (450, 160), (408, 276), (232, 276)], "#5aa7c7")
    c.oval(320, 160, 130, 26, "#83c1da")
    c.oval(320, 163, 116, 20, mix("#fff7e0", CUSTARD, ease((at - 4) / 4)))
    x, y = 320 + wave(at, 1.1, 46), 163 + wave(at + 0.27, 1.1, 8)
    for ripple in (14, 24):
        c.arc(x, y + 4, ripple, 20, 160, "#e7b93b", 2)
    for wire in (-13, -5, 5, 13):
        c.line([(x, y + 4), (x + wire, y - 26), (x + 14, y - 60)], STEEL, 2)
    c.line([(x + 14, y - 60), (x + 34, y - 120)], INK, 10)
    for egg in range(3):
        c.oval(520 + egg * 34, 262 + egg % 2 * 10, 15, 20, "#f6dcc0")
    c.line([(80, 262), (150, 246)], "#9a5a2c", 11)
    c.line([(82, 260), (148, 244)], "#c47f48", 3)


def pastry(c: Canvas, at: float) -> None:
    table(c)
    rolled = ease(at / 3.5)
    wide = 380 - 180 * rolled
    if rolled < 1:
        c.box(130 + 190 * rolled, 170, wide, 106, DOUGH, 8)
        c.box(112 + 190 * rolled, 164, 34 + 16 * rolled, 118, "#dba964", 16)
        return
    for piece in range(6):
        apart = ease((at - 3.5) / 2)
        x = 320 + (piece - 2.5) * (40 + 36 * apart)
        c.dot(x, 222, 30, "#dba964")
        for ring in (23, 15, 7):
            c.ring(x, 222, ring, "#f6dfb4", 3)


def oven(c: Canvas, at: float) -> None:
    c.fill("#e9eef0", "#c7d1d6")
    c.box(130, 24, 380, 262, "#43505a", 16)
    c.box(130, 24, 380, 50, "#5a6973", 14)
    heat = round(120 + 130 * ease(at / 4))
    c.text(320, 50, f"{heat} °C", 24, "#ffb15c")
    for knob in (170, 470):
        c.dot(knob, 50, 13, WHITE)
        c.line([(knob, 50), turned(knob, 50, 10, heat)], INK, 3)
    glow = 0.5 + wave(at, 2.6, 0.2)
    c.box(156, 92, 328, 170, mix("#7c2f16", "#c4561f", glow), 10)
    for bar in (104, 250):
        c.box(168, bar, 304, 5, mix("#ff8a3c", "#ffd08a", glow), 2)
    c.box(162, 206, 316, 6, STEEL)
    dark = ease((at - 4) / 7)
    for tart in range(5):
        x = 202 + tart * 59
        c.shape([(x - 25, 178), (x + 25, 178), (x + 18, 206), (x - 18, 206)], "#d99b52")
        c.oval(x, 178 - 3 * dark, 24, 6 + 4 * dark, CUSTARD)
        for spot in (-11, 3, 12):
            c.oval(x + spot, 176 - 3 * dark, 5 * dark, 3 * dark, BURNT)


def tarts(c: Canvas, at: float) -> None:
    table(c)
    c.oval(320, 250, 220, 44, "#e8edf0")
    c.oval(320, 246, 200, 36, WHITE)
    for tart, (x, y) in enumerate(((220, 216), (320, 200), (420, 216), (270, 248), (372, 248))):
        c.shape([(x - 44, y - 12), (x + 44, y - 12), (x + 32, y + 22), (x - 32, y + 22)], "#c98a44")
        for fold in range(-3, 4):
            c.line([(x + fold * 12, y - 10), (x + fold * 9, y + 20)], "#e2ae68", 2)
        c.oval(x, y - 12, 44, 14, DOUGH)
        c.oval(x, y - 12, 36, 10, CUSTARD)
        for spot in range(4):
            c.oval(x - 20 + spot * 13, y - 13 + (spot + tart) % 2 * 4, 6, 3, BURNT)
        for puff in range(3):
            rise = (at * 0.35 + puff / 3 + tart * 0.13) % 1
            c.dot(
                x + wave(rise + tart, 1, 6), y - 30 - rise * 70, 5, mix("#ffffff", "#fdebcb", rise)
            )
    if at > 4:
        for grain in range(26):
            fall = (at * 0.8 + grain * 0.137) % 1
            c.dot(220 + grain * 47 % 204, 90 + fall * 130, 1.8, "#9a5a2c")


def cutting(c: Canvas, at: float) -> None:
    table(c)
    c.box(90, 196, 460, 84, "#e6bd87", 16)
    c.box(90, 196, 460, 8, "#f2d2a4", 6)
    done = min(at / 9, 1) * 190
    x = 410 - done
    c.box(180, 148, max(x - 180, 0), 68, "#5da653", 24)
    c.box(190, 160, max(x - 206, 0), 8, "#8cc97f", 4)
    for shred in range(int(done / 8)):
        c.line(
            [
                (420 + shred * 37 % 100, 214 - shred % 5 * 5),
                (440 + shred * 37 % 100, 206 - shred % 5 * 4),
            ],
            ("#5da653", "#7fc274")[shred % 2],
            3,
        )
    up = abs(wave(at, 1, 34))
    c.shape([(x, 116 - up), (x + 10, 104 - up), (x + 10, 218 - up), (x, 218 - up)], "#dfe7eb")
    c.shape([(x, 218 - up), (x + 10, 218 - up), (x + 10, 124 - up)], "#b8c5cc")
    c.box(x - 2, 56 - up, 14, 56, INK, 6)
    for potato, colour in ((500, "#d8ab63"), (560, "#cfa057")):
        c.oval(potato, 270, 32, 21, colour)
    c.dot(80, 266, 24, "#c7703e")
    c.arc(80, 266, 17, 120, 240, "#e09a6b", 3)


def stove(c: Canvas, at: float, soup: str) -> None:
    table(c)
    for flame in range(11):
        x = 222 + flame * 20
        high = 16 + wave(at + flame * 0.37, 0.6, 5)
        c.shape([(x - 8, 286), (x, 286 - high), (x + 8, 286)], "#4a9de0")
    c.box(190, 138, 260, 132, "#d2503a", 20)
    c.box(190, 138, 260, 30, "#d2503a")
    c.box(206, 150, 10, 96, "#e8806d", 5)
    for side in (164, 446):
        c.box(side, 164, 30, 16, INK, 8)
    c.oval(320, 138, 130, 24, "#a93b28")
    c.oval(320, 141, 118, 18, soup)
    for puff in range(5):
        rise = (at * 0.3 + puff / 5) % 1
        left = 260 + puff * 30 + wave(rise + puff, 1, 9)
        c.dot(left, 112 - rise * 88, 7 + rise * 10, mix("#ffffff", "#fdebcb", rise))


def pot(c: Canvas, at: float) -> None:
    stove(c, at, "#f0dca6")
    for bubble in range(8):
        size = (at * 1.3 + bubble * 0.31) % 1
        c.ring(236 + bubble * 24, 140 + bubble * 5 % 11 - 4, size * 7 + 1, "#fff6d9", 1.5)
    for potato in range(4):
        c.oval(250 + potato * 46, 140 + wave(at + potato, 2.4, 2), 15, 7, "#f7e8b8")


def pot_green(c: Canvas, at: float) -> None:
    stove(c, at, mix("#f0dca6", "#a5cf78", ease((at - 1) / 5)))
    for shred in range(34):
        fall = ease(at * 0.8 - shred * 0.09)
        x = 222 + shred * 59 % 196
        y = 40 + fall * (96 + shred * 7 % 14)
        if fall > 0:
            c.line(
                [(x - 9, y), (x, y + wave(shred, 5, 3)), (x + 9, y + 1)],
                ("#3f8f3c", "#6db85c")[shred % 2],
                3,
            )


SCENES = {
    "whisk": whisk,
    "pastry": pastry,
    "oven": oven,
    "tarts": tarts,
    "cutting": cutting,
    "pot": pot,
    "pot_green": pot_green,
}
