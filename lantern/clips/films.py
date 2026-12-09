"""Which scene is drawn for each chapter of each film, and the look of its title card."""

from collections.abc import Callable

import home
import kitchen
import mountains
import nature
import piano
import travel
from canvas import Canvas

Scene = Callable[[Canvas, float], None]
SCENES: dict[str, Scene] = {
    **home.SCENES,
    **travel.SCENES,
    **mountains.SCENES,
    **kitchen.SCENES,
    **piano.SCENES,
    **nature.SCENES,
}
#: By the name of the file, one scene for each chapter.
FILMS = {
    "radiator": ("radiator_cold", "valve_still", "valve_turn", "gauge"),
    "radiator-2019": ("radiator_cold", "valve_half", "gauge_low"),
    "heizkoerper": ("radiator_cold", "valve_half", "radiator_warm"),
    "tap": ("tap", "stop_valve", "washer", "tap_dry"),
    "sink": ("stop_valve", "puddle", "trap", "phone"),
    "sink-2018": ("puddle", "trap"),
    "trap": ("trap", "puddle", "tap_dry"),
    "lisbon-tram": ("tram", "clock_early", "lisbon_route", "ticket"),
    "lisbon-foot": ("stairs", "tiles", "viewpoint"),
    "hut-1": ("map_one", "backpack", "climb", "hut_night"),
    "hut-2": ("lakes", "calendar", "storm", "hut_night"),
    "hut-3": ("ridge", "map_three", "summit", "climb"),
    "hut-4": ("river", "bus", "coins"),
    "hut-norway": ("marker", "hut_red", "fjord"),
    "pasteis": ("whisk", "pastry", "oven", "tarts"),
    "caldo-verde": ("cutting", "pot", "pot_green"),
    "piano-1": ("bench", "scale", "metronome"),
    "piano-2": ("left_hand", "chords", "scale"),
    "piano-3": ("staff", "metronome", "bench"),
    "cat-drops": ("cat", "cat_drop", "eight_hours", "cat_happy"),
    "pond-1": ("pond_early", "frog", "pond_spring"),
    "pond-2": ("dragonfly", "pond_dry", "pond_rain"),
    "pond-3": ("geese", "pond_autumn", "pond_ice"),
}
#: The two colours of a channel's title cards.
CHANNELS = {
    "Fix It at Home": ("#2f6f8f", "#1d4a63"),
    "Zuhause Repariert": ("#b5502f", "#7c331d"),
    "Slow Miles": ("#d99a1c", "#a8660f"),
    "High Paths": ("#3f7d68", "#22503f"),
    "Northern Walks": ("#a63a35", "#6d2127"),
    "Small Kitchen": ("#c8632f", "#8a3b1b"),
    "Quiet Keys": ("#5d4a8a", "#382b5c"),
    "Paws at Home": ("#4d8f7a", "#2d604f"),
    "Still Water": ("#3d8391", "#205460"),
}
