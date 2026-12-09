"""A quiet made-up tune: soft chords with single notes above, the same for the same name."""

from zlib import crc32

import numpy as np
from numpy.typing import NDArray

RATE = 48_000
BEAT_S = 0.75
#: Four chords each, as steps in half tones above the lowest note.
CHORDS = (
    ((0, 4, 7), (9, 12, 16), (5, 9, 12), (7, 11, 14)),
    ((0, 3, 7), (8, 12, 15), (3, 7, 10), (10, 14, 17)),
    ((0, 4, 7), (5, 9, 12), (2, 5, 9), (7, 11, 14)),
)
#: Which note of the chord sounds on each beat of two bars; None is a rest.
TUNES = (
    (0, 1, 2, 1, 0, 2, 1, None),
    (0, 2, None, 1, 2, 1, 0, None),
    (2, None, 1, 0, None, 1, 2, 0),
)

Sound = NDArray[np.float64]


def tone(step: int, seconds: float, attack: float, fall: float) -> Sound:
    """One soft note, this many half tones above the A of 110 hertz."""
    at = np.arange(int(seconds * RATE)) / RATE
    pitch = 110 * 2 ** (step / 12)
    layers = ((1, 1.0), (2, 0.28), (3, 0.07))
    body = sum(part * np.sin(2 * np.pi * pitch * n * at) for n, part in layers)
    shape = np.minimum(at / attack, 1) * np.exp(-at / fall) * np.minimum((seconds - at) / 0.05, 1)
    return np.asarray(body * shape, dtype=np.float64)


def tune(name: str, seconds: int) -> bytes:
    """The whole tune as 16-bit samples, one channel."""
    number = crc32(name.encode())
    chords, notes, low = CHORDS[number % 3], TUNES[number // 3 % 3], number // 9 % 8 - 2
    mixed = np.zeros((seconds + 8) * RATE)
    for beat in range(int(seconds / BEAT_S)):
        start = int(beat * BEAT_S * RATE)
        chord = chords[beat // 4 % 4]
        sounds = [(tone(low + step, 3.4, 0.5, 2.2), 0.10) for step in chord if beat % 4 == 0]
        note = notes[beat % 8]
        if note is not None:
            sounds.append((tone(low + 12 + chord[note], 2.2, 0.012, 0.6), 0.16))
        for sound, loud in sounds:
            mixed[start : start + len(sound)] += sound * loud
    at = np.arange(seconds * RATE) / RATE
    faded = mixed[: seconds * RATE] * np.clip(np.minimum(at, (seconds - at) / 3), 0, 1)
    samples: NDArray[np.int16] = (faded * 22_000).astype("<i2")
    return samples.tobytes()
