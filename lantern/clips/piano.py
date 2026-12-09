"""Scenes of piano playing."""

from canvas import Canvas, ease, mix, turned, wave

INK, WHITE, GOLD, WOOD = "#231f33", "#ffffff", "#f3b84b", "#6d3f2c"
#: The white keys that have a black one to their right, in each group of seven.
BLACK = (0, 1, 3, 4, 5)


def keys(c: Canvas, down: dict[int, str]) -> None:
    """Fourteen white keys; those named are pressed, in their colour."""
    c.box(0, 96, 640, 24, "#141220")
    for key in range(14):
        x = 5 + key * 45
        pressed = key in down
        c.box(x + 1, 118, 43, 168 + 5 * pressed, down.get(key, "#fbfaf6"), 6)
        c.box(x + 1, 118, 43, 8, mix(down.get(key, "#fbfaf6"), INK, 0.2))
    for key in range(13):
        if key % 7 in BLACK:
            c.box(5 + key * 45 + 31, 118, 28, 104, INK, 5)
            c.box(5 + key * 45 + 35, 118, 20, 94, "#3b3650", 4)


def scale(c: Canvas, at: float) -> None:
    c.fill("#3d3560", "#7a5f8f")
    steps = [*range(8), *range(6, 0, -1)]
    now = steps[int(at * 1.5) % len(steps)]
    keys(c, {now: GOLD})
    fingers = (1, 2, 3, 1, 2, 3, 4, 5)
    for key in range(8):
        x = 27 + key * 45
        near = key == now
        c.dot(x, 62 - 8 * near, 15, GOLD if near else "#6f6394")
        c.text(x, 62 - 8 * near, str(fingers[key]), 16, INK if near else WHITE)
        c.text(x, 268, "CDEFGABC"[key], 15, INK)


def left_hand(c: Canvas, at: float) -> None:
    c.fill("#2f4a5f", "#5f8f97")
    now = (0, 2, 4, 2)[int(at * 1.4) % 4]
    keys(c, {now: "#8fd3c4"})
    c.text(118, 60, "left", 30, WHITE)
    c.text(480, 60, "right: rest", 30, "#7fa6ae")
    c.box(320, 34, 2, 52, "#7fa6ae")


def chords(c: Canvas, at: float) -> None:
    c.fill("#2f4a5f", "#5f8f97")
    root = (0, 3, 4, 0)[int(at / 2.4) % 4]
    turn = int(at / 0.6) % 4
    now = root + (0, 2, 4, 2)[turn]
    keys(c, {root: "#4f9f93", root + 2: "#4f9f93", root + 4: "#4f9f93", now: "#c3f0e4"})
    line = [(x, 56 + wave(x / 160 - at / 2.4, 1, 22)) for x in range(0, 641, 8)]
    c.line(line, "#c3f0e4", 4)


def metronome(c: Canvas, at: float) -> None:
    c.fill("#f6e3cf", "#e5bf9a")
    c.box(0, 268, 640, 92, WOOD)
    c.shape([(276, 46), (364, 46), (424, 272), (216, 272)], "#8c5237")
    c.shape([(288, 60), (352, 60), (398, 232), (242, 232)], "#f3dcb7")
    for mark in range(7):
        c.box(312, 78 + mark * 20, 16, 2, WOOD)
    lean = wave(at, 2, 24)
    top = turned(320, 224, 176, lean)
    c.line([(320, 224), top], INK, 5)
    weight = turned(320, 224, 112, lean)
    c.box(weight[0] - 14, weight[1] - 11, 28, 22, GOLD, 5)
    c.box(222, 228, 196, 44, "#6d3f2c", 4)
    c.text(320, 250, "60", 22, "#f3dcb7")
    for side, degrees in ((-1, 150), (1, -30)):
        if side * lean > 14:
            for size in (40, 58):
                c.arc(320 + side * 90, 92, size, degrees, degrees + 60, "#c98f63", 4)


def bench(c: Canvas, at: float) -> None:
    """Somebody at the piano, from the side, with the elbow as high as the keys."""
    c.fill("#e6e0f2", "#c3b6dd")
    c.box(0, 280, 640, 80, "#a98a70")
    c.box(404, 104, 92, 178, "#54301f", 4)
    c.box(394, 96, 110, 12, WOOD, 4)
    c.box(416, 204, 68, 62, WOOD, 4)
    c.box(336, 178, 72, 18, "#54301f", 4)
    c.box(332, 171, 72, 8, WHITE, 2)
    c.box(344, 196, 11, 86, "#54301f")
    c.line([(390, 164), (401, 114)], WHITE, 5)
    c.line([(386, 166), (404, 166)], WOOD, 4)
    c.box(170, 222, 96, 13, WOOD, 5)
    for leg in (180, 246):
        c.box(leg, 234, 9, 48, WOOD)
    breath = wave(at, 4, 2)
    c.line([(222, 212), (300, 214), (306, 272)], "#34507a", 22)
    c.box(292, 266, 40, 14, INK, 6)
    c.box(198, 112 - breath, 46, 108 + breath, "#d2603f", 20)
    c.dot(226, 82 - breath, 24, "#e8b48c")
    c.arc(224, 79 - breath, 24, 150, 340, "#54372a", 12)
    press = abs(wave(at, 1.2, 4))
    c.line([(222, 132 - breath), (248, 174), (330, 166 + press)], "#b84f31", 13)
    c.dot(336, 166 + press, 8, "#e8b48c")
    if int(at * 1.5) % 4 != 3:
        for dash in range(22):
            c.box(80 + dash * 14, 174, 7, 2.5, "#7d5fb8", 1)


def note(c: Canvas, x: float, y: float, colour: str) -> None:
    c.oval(x, y, 10, 7.5, colour)
    c.line([(x + 8.5, y - 1), (x + 8.5, y - 46)], colour, 3)


def staff(c: Canvas, at: float) -> None:
    c.fill("#fbf5e6", "#f0e2c2")
    for line in range(5):
        c.box(40, 120 + line * 20, 560, 2, INK)
    for bar in range(5):
        c.box(40 + bar * 140 - (bar == 4) * 2, 120, 3, 82, INK)
    now = int(at / 2.4) % 3
    heights = (200, 180, 160, 170, 150, 160, 140, 130, 160, 180, 190, 170, 150, 170, 180, 200)
    c.box(46 + (now + 1) * 140, 92, 130, 136, "#fbdc93", 10)
    for line in range(5):
        c.box(46 + (now + 1) * 140, 120 + line * 20, 130, 2, INK)
    for number, y in enumerate(heights):
        note(c, 62 + number * 35 - number % 4 * 2, y, INK)
    slide = ease((at % 2.4) * 2)
    x = 46 + (now - 1 + slide) * 140 if now else 46
    c.box(x, 84, 130, 152, "#7a5f8f", 10)
    c.text(x + 65, 160, "now", 22, WHITE)
    c.text(111 + (now + 1) * 140, 250, "look here", 18, "#a8741a")


SCENES = {
    "scale": scale,
    "left_hand": left_hand,
    "chords": chords,
    "metronome": metronome,
    "bench": bench,
    "staff": staff,
}
