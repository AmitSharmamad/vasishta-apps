"""Scenes of repairs at home."""

from canvas import MEDIUM, Canvas, ease, mix, turned, wave

INK, WHITE, WATER, STEEL = "#2c3e50", "#ffffff", "#4aa3df", "#9fb1bd"
DARK_STEEL, BRASS, RED = "#71838f", "#e0a93b", "#e2583e"


def wall(c: Canvas) -> None:
    c.fill("#fdf0dc", "#f7dfc0")
    c.box(0, 285, 640, 75, "#c98f5f")
    c.box(0, 281, 640, 6, "#fff8ec")


def radiator(c: Canvas, at: float, cold: float) -> None:
    """Ribs from warm below to cold above; `cold` is how far down the cold comes, 0 to 1."""
    wall(c)
    c.box(60, 50, 120, 100, "#ffffff", 6)
    c.box(68, 58, 104, 84, "#a9d6ee", 3)
    c.box(117, 58, 6, 84, WHITE)
    for rib in range(9):
        x = 230 + rib * 34
        for step in range(15):
            share = (step / 14 - cold + 0.5 + wave(at + rib * 0.2, 4, 0.04)) * 1.6
            colour = mix("#7db7de", "#ee7752", share - 0.3)
            c.box(x, 106 + step * 10, 28, 12, colour, 5 if step in (0, 14) else 0)
    for y in (122, 238):
        c.box(222, y, 318, 8, "#d8dde0", 4)
    c.box(540, 232, 30, 12, STEEL, 3)
    c.box(566, 214, 26, 46, WHITE, 8)
    c.box(204, 112, 20, 10, BRASS, 3)
    for row in range(3):
        x = 300 + row * 75
        rise = (at * 22 + row * 17) % 50
        if cold < 0.3:
            points = [(x + wave(y, 26, 5), 98 - rise * 0.4 - y) for y in range(0, 34, 3)]
            c.line(points, "#f2a27e", 4)


def radiator_cold(c: Canvas, at: float) -> None:
    radiator(c, at, 0.95)
    for bubble in range(7):
        x = 244 + bubble * 43
        y = 190 - (at * 18 + bubble * 23) % 70
        c.ring(x, y, 6 + bubble % 3 * 2, WHITE, 2)


def radiator_warm(c: Canvas, at: float) -> None:
    radiator(c, at, 0.95 - 0.85 * ease(at / 4))


def valve(c: Canvas, at: float, degrees: float, flow: float) -> None:
    """The corner of the radiator from near by, with the key on its valve."""
    c.fill("#fdf0dc", "#f3d3ab")
    c.box(330, 60, 360, 320, "#f5f7f8", 26)
    c.box(352, 84, 338, 300, "#e2e8eb", 18)
    c.box(236, 128, 110, 60, STEEL, 10)
    c.box(220, 116, 34, 84, DARK_STEEL, 10)
    c.dot(236, 158, 22, BRASS)
    for side in (degrees, degrees + 180):
        c.line([(236, 158), turned(236, 158, 64, side)], "#c2452f", 17)
        c.dot(*turned(236, 158, 64, side), 15, "#c2452f")
    c.dot(236, 158, 13, "#8e2f20")
    c.box(90, 258, 66, 36, WHITE, 8)
    c.ring(158, 274, 12, WHITE, 5)
    c.line([(222, 196), (186, 206)], DARK_STEEL, 10)
    if 0 < flow < 1:
        for puff in range(6):
            far = (at * 60 + puff * 18) % 108
            c.ring(178 - far, 206 + wave(puff * 1.7 + at, 5, 14), 4 + far / 9, "#d9b78c", 2)
    elif flow >= 1:
        for piece in range(3):
            fall = (at * 0.9 + piece / 3) % 1
            c.drop(170 - 34 * fall, 208 + 50 * fall * fall, 5, WATER)


def valve_still(c: Canvas, at: float) -> None:
    valve(c, at, 90 + wave(at, 6, 3), 0)
    c.dot(236, 158, 34 + wave(at, 2, 4), "#f7d774")
    c.dot(236, 158, 24, BRASS)
    c.box(226, 148, 20, 20, "#8a6414", 2)


def valve_turn(c: Canvas, at: float) -> None:
    valve(c, at, 90 - 90 * ease((at - 2) / 3), 0 if at < 4 else min((at - 4) / 5, 1))


def valve_half(c: Canvas, at: float) -> None:
    valve(c, at, 90 - 180 * ease((at - 2) / 3), 0 if at < 4 else min((at - 4) / 5, 1))


def gauge(c: Canvas, at: float) -> None:
    dial(c, at, 1.5)


def gauge_low(c: Canvas, at: float) -> None:
    dial(c, at, 1.0)


def dial(c: Canvas, at: float, full: float) -> None:
    """A pressure gauge that goes up to `full` bar."""
    c.fill("#dfe9ee", "#b9cbd5")
    c.dot(320, 168, 122, INK)
    c.dot(320, 168, 112, WHITE)
    c.arc(320, 168, 98, 135, 405, "#dde3e6", 14)
    c.arc(320, 168, 98, 110 + full * 90, 160 + full * 90, "#68b984", 14)
    for step in range(7):
        c.text(*turned(320, 168, 68, -135 + step * 45), f"{step / 2:g}", 15, INK)
        c.line(
            [turned(320, 168, 90, -135 + step * 45), turned(320, 168, 104, -135 + step * 45)],
            INK,
            3,
        )
    c.text(320, 222, "bar", 15, DARK_STEEL, MEDIUM)
    bar = 0.4 + (full - 0.4) * ease((at - 1) / 5) + wave(at, 1.4, 0.015)
    c.line([turned(320, 168, -18, -135 + bar * 90), turned(320, 168, 52, -135 + bar * 90)], RED, 6)
    c.dot(320, 168, 10, INK)


def basin(c: Canvas) -> None:
    c.fill("#d5eef0", "#a9d8dc")
    for x in range(0, 640, 64):
        for y in range(0, 230, 46):
            c.box(x + 2, y + 2, 60, 42, "#e6f6f7", 3)
    c.box(0, 246, 640, 24, WHITE)
    c.box(0, 268, 640, 92, "#86bcc2")
    c.box(190, 246, 270, 46, "#f4f8f9", 22)
    c.oval(325, 250, 124, 10, "#cfdfe3")
    c.box(388, 120, 30, 128, STEEL, 6)
    c.arc(361, 124, 42, 180, 360, STEEL, 24)
    c.box(319, 122, 24, 26, STEEL, 4)
    c.box(384, 106, 38, 18, DARK_STEEL, 5)


def tap(c: Canvas, at: float) -> None:
    basin(c)
    c.box(394, 88, 70, 13, RED, 6)
    share = at % 1
    if share < 0.45:
        c.drop(331, 152 + share * 6, 3 + share * 8, WATER)
    else:
        fall = (share - 0.45) / 0.55
        c.drop(331, 156 + fall * fall * 92, 7, WATER)
    if share < 0.3:
        c.arc(331, 248, 10 + share * 90, 190, 350, WATER, 2)
    c.text(120, 130, f"{int(at) + 1}", 64, "#5b9aa2")
    c.text(120, 178, "drops", 18, "#5b9aa2", MEDIUM)


def tap_dry(c: Canvas, at: float) -> None:
    basin(c)
    c.box(394, 88, 70, 13, RED, 6)
    if at < 3.5:
        c.box(322, 148, 18, 102, WATER, 4)
        c.box(327, 148, 4, 102, "#9bd0f1")
    size = ease((at - 4) / 1)
    if size > 0:
        c.dot(120, 140, 50 * size, "#68b984")
        c.line([(98, 142), (114, 158), (144, 124)][: 2 + (size >= 1)], WHITE, 9 * size)


def stop_valve(c: Canvas, at: float) -> None:
    c.fill("#e9dfd2", "#cdbca7")
    c.box(0, 196, 640, 44, STEEL)
    c.box(0, 202, 640, 8, "#c7d3da")
    for joint in (206, 392):
        c.box(joint, 184, 40, 68, DARK_STEEL, 6)
    c.box(246, 190, 146, 56, "#c99a3d", 10)
    closed = ease((at - 1.5) / 5)
    for piece in range(16):
        x = (piece * 46 + min(at, 6) * 60) % 736 - 40
        if x < 182 or (x > 432 and closed < 0.9):
            c.box(x, 218, 24, 6, WATER, 3)
    c.box(310, 150, 18, 44, DARK_STEEL, 4)
    c.oval(319, 136, 84, 30, RED)
    c.oval(319, 134, 66, 20, "#e9dfd2")
    for spoke in (0, 60, 120):
        x, y = turned(0, 0, 70, closed * 270 + spoke)
        c.line([(319 - x, 135 - y * 0.33), (319 + x, 135 + y * 0.33)], RED, 9)
    c.oval(319, 135, 16, 8, "#a93b26")
    arrow = [turned(319, 170, 112, degrees) for degrees in range(-40, 36, 5)]
    c.line(arrow, INK, 5)
    c.shape([turned(319, 170, 99, 34), turned(319, 170, 125, 34), turned(319, 170, 112, 46)], INK)


def washer(c: Canvas, at: float) -> None:
    """The parts of a tap, one above the other, which come apart."""
    c.fill("#e6eef2", "#c2d3dc")
    apart = ease(at / 4)
    parts = (
        (-118, 96, 34, RED, "handle"),
        (-62, 60, 40, STEEL, "screw part"),
        (0, 42, 30, BRASS, "stem"),
        (54, 34, 14, "#333d44", "washer"),
    )
    for up, wide, high, colour, name in parts:
        y = 172 + up * (0.35 + 0.65 * apart)
        glow = name == "washer" and at > 4
        if glow:
            c.oval(320, y, wide + 20 + wave(at, 1.6, 4), 26, "#f7d774")
        c.box(320 - wide, y - high / 2, wide * 2, high, colour, 9)
        c.box(320 - wide + 8, y - high / 2 + 4, wide * 2 - 16, 4, mix(colour, WHITE, 0.45), 2)
        if apart > 0.8:
            c.line([(326 + wide, y), (446, y)], DARK_STEEL, 2)
            c.text(456, y, name, 17, INK, anchor="lm")


def cupboard(c: Canvas) -> None:
    c.fill("#b98a62", "#a1744e")
    c.box(40, 0, 560, 296, "#e3c9a8")
    c.box(40, 0, 560, 20, "#cdb08b")
    c.box(0, 296, 640, 64, "#8a6343")
    c.box(262, 0, 26, 92, "#f1f4f5")


def bend(c: Canvas, drop: float) -> None:
    """The trap: the bent pipe below the basin."""
    c.box(254, 78, 42, 22, "#d5dde1", 6)
    c.arc(319, 110 + drop, 57, 0, 180, "#f1f4f5", 26)
    c.box(262, 98, 26, 14 + drop, "#f1f4f5")
    c.box(350, 84, 26, 28 + drop, "#f1f4f5")
    c.box(342, 84, 42, 22, "#d5dde1", 6)
    c.box(362, 62, 238, 26, "#f1f4f5", 10)


def puddle(c: Canvas, at: float) -> None:
    cupboard(c)
    bend(c, 0)
    grown = ease(at / 6)
    c.oval(319, 290, 150 + 60 * grown, 13, WATER)
    c.oval(290, 287, 60, 4, "#8cc8ee")
    slide = 200 * (1 - ease((at - 2) / 2))
    c.shape([(270 - slide, 214), (368 - slide, 214), (356 - slide, 288), (282 - slide, 288)], RED)
    c.oval(319 - slide, 214, 49, 9, "#a93b26")
    fall = at * 1.1 % 1
    c.drop(319, 172 + fall * fall * (48 if at > 3.6 else 112), 6, WATER)


def trap(c: Canvas, at: float) -> None:
    cupboard(c)
    bend(c, 0)
    c.arc(319, 110, 50, 12, 168, "#8cc8ee", 12)
    turn = at * 40 % 24
    for line in range(3):
        x = 258 + (line * 12 + turn) % 36
        c.box(x, 80, 3, 18, "#a9b6bd")
        c.box(x + 88, 86, 3, 18, "#a9b6bd")
    beat = at % 2
    c.arc(275, 89, 34 + beat * 7, 100, 260, RED, 4)
    if at > 4:
        fall = (at - 4) * 0.6 % 1
        c.drop(272, 112 + fall * fall * 170, 5, WATER)


def phone(c: Canvas, at: float) -> None:
    c.fill("#dcebdc", "#b5d3b8")
    c.box(246, 34, 148, 250, INK, 22)
    c.box(256, 50, 128, 218, "#f7faf7", 10)
    c.dot(320, 104, 28, "#f0b27a")
    c.shape([(288, 100), (352, 100), (346, 78), (320, 66), (294, 78)], "#3f6c8f")
    c.text(320, 150, "Caretaker", 17, INK)
    c.text(320, 172, f"00:{int(at):02}", 14, DARK_STEEL, MEDIUM)
    c.dot(320, 224, 24, "#68b984")
    c.arc(320, 224, 12, 20, 160, WHITE, 6)
    for ring in range(3):
        size = 100 + (at * 30 + ring * 30) % 90
        colour = mix("#79b07f", "#c9dfca", (size - 100) / 90)
        c.arc(320, 160, size + 20, -35, 35, colour, 5)
        c.arc(320, 160, size + 20, 145, 215, colour, 5)


SCENES = {
    "radiator_cold": radiator_cold,
    "radiator_warm": radiator_warm,
    "valve_still": valve_still,
    "valve_turn": valve_turn,
    "valve_half": valve_half,
    "gauge": gauge,
    "gauge_low": gauge_low,
    "tap": tap,
    "tap_dry": tap_dry,
    "stop_valve": stop_valve,
    "washer": washer,
    "puddle": puddle,
    "trap": trap,
    "phone": phone,
}
