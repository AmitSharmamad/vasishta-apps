"""Makes every file in media/ from the starting data: the pictures, the tune, and ffmpeg.

    uv run python clips/make.py [name ...]      all files, or those named, such as tap
    uv run python clips/make.py --look FOLDER   one picture of each chapter, to look at

The lengths, chapters and names come from data/lantern.json; run it again when they change.
It needs ffmpeg and, for the words in the pictures, a Mac's own font.
"""

import json
import subprocess
import sys
from collections.abc import Iterator
from concurrent.futures import ProcessPoolExecutor
from pathlib import Path
from tempfile import TemporaryDirectory
from typing import Any

from canvas import HEIGHT, MEDIUM, WIDTH, Canvas, ease, font, mix, wave
from films import CHANNELS, FILMS, SCENES
from PIL import Image
from tune import RATE, tune

HERE = Path(__file__).parent.parent
MEDIA = HERE / "media"
FRAMES = 24
CARD_S = 3.0
FADE_S = 0.4
NAME_S = 4.0
EXACT = (
    *("-map_metadata", "-1", "-fflags", "+bitexact"),
    *("-flags:v", "+bitexact", "-flags:a", "+bitexact"),
)
SOUND = ("-c:a", "aac", "-b:a", "40k", "-movflags", "+faststart")
#: The colours are marked as what they are, or each player would guess.
COLOURS = (
    *("-vf", "scale=out_color_matrix=bt709:out_range=tv", "-colorspace", "bt709"),
    *("-color_primaries", "bt709", "-color_trc", "bt709", "-color_range", "tv"),
)
PICTURE = (
    *("-c:v", "libx264", "-preset", "veryslow", "-tune", "animation"),
    *("-crf", "28", "-g", "48", "-pix_fmt", "yuv420p", *COLOURS),
)

Title = dict[str, Any]


def lines(words: str, size: int, wide: int) -> list[str]:
    """The words in as many lines as they need."""
    found = [""]
    for word in words.split():
        longer = f"{found[-1]} {word}".strip()
        if found[-1] and font(size, 0).getlength(longer) > wide * 2:
            found.append(word)
        else:
            found[-1] = longer
    return found


def card(title: Title, at: float) -> Image.Image:
    """The title card: the name, the channel, and the part in a series."""
    top, bottom = CHANNELS[title["channel"]]
    c = Canvas(top, bottom)
    for ring in range(5):
        size = 70 + ring * 46 + wave(at + ring * 0.4, 5, 6)
        c.ring(560, 60, size, mix(top, "#ffffff", 0.16 - ring * 0.025), 10)
    rows = lines(title["title"], 38, 520)
    y = 168 - len(rows) * 23
    c.box(48, y - 22, 70 * ease(at / 0.8), 6, "#ffd978", 3)
    for number, row in enumerate(rows):
        c.text(48, y + 24 + number * 46, row, 38, "#ffffff", anchor="lm")
    y += 24 + len(rows) * 46
    part = f"  ·  Part {title['part']}" if "part" in title else ""
    c.text(48, y, title["channel"] + part, 20, "#ffe9b0", MEDIUM, "lm")
    return c.finished()


def scene(title: Title, number: int, at: float) -> Image.Image:
    """A chapter's picture, with its name in the corner at first."""
    c = Canvas("#000000", "#000000")
    SCENES[FILMS[Path(title["file"]).stem][number]](c, at)
    shown = min(ease(at / 0.5), ease((NAME_S - at) / 0.5))
    if shown > 0:
        name = title["chapters"][number]["name"]
        wide = font(18, 0).getlength(name) / 2 + 32
        x = -wide + (wide + 18) * shown
        c.box(x, 16, wide, 34, "#1d2733", 17)
        c.text(x + 16, 33, name, 18, "#ffffff", anchor="lm")
    return c.finished()


def picture(title: Title, at: float) -> Image.Image:
    """The film at this second; one scene fades into the next."""
    starts = [CARD_S if one["start"] == 0 else one["start"] for one in title["chapters"]]
    number = sum(start <= at for start in starts) - 1
    if number < 0:
        return card(title, at)
    now = scene(title, number, at - starts[number])
    share = (at - starts[number]) / FADE_S
    if share < 1:
        before = scene(title, number - 1, at - starts[number - 1]) if number else card(title, at)
        now = Image.blend(before, now, share)
    left = title["seconds"] - at
    return now if left > 1 else Image.blend(Image.new("RGB", now.size), now, left)


def pictures(title: Title) -> Iterator[bytes]:
    for frame in range(title["seconds"] * FRAMES):
        yield picture(title, frame / FRAMES).tobytes()


def make(title: Title) -> str:
    """The title's file, put in place only when it is whole."""
    with TemporaryDirectory() as folder:
        sound, made = Path(folder) / "tune.raw", Path(folder) / title["file"]
        sound.write_bytes(tune(title["file"], title["seconds"]))
        heard = ("-f", "s16le", "-ar", str(RATE), "-ac", "1", "-i", str(sound))
        start = ("ffmpeg", "-v", "error", "-y")
        if title["kind"] == "sound":
            subprocess.run([*start, *heard, *EXACT, *SOUND, str(made)], check=True)
        else:
            seen = (
                "-f",
                "rawvideo",
                "-pix_fmt",
                "rgb24",
                "-s",
                f"{WIDTH}x{HEIGHT}",
                "-r",
                str(FRAMES),
                "-i",
                "-",
            )
            order = [*start, *seen, *heard, *EXACT, *PICTURE, *SOUND, str(made)]
            with subprocess.Popen(order, stdin=subprocess.PIPE) as run:
                assert run.stdin is not None
                for one in pictures(title):
                    run.stdin.write(one)
            if run.returncode:
                raise subprocess.CalledProcessError(run.returncode, order)
        (MEDIA / title["file"]).write_bytes(made.read_bytes())
    return f"{title['file']}: {(MEDIA / title['file']).stat().st_size // 1024} KB"


def look(titles: list[Title], folder: Path) -> None:
    for title in titles:
        if title["kind"] == "film":
            picture(title, 1.5).save(folder / f"{Path(title['file']).stem}-card.png")
            for number, chapter in enumerate(title["chapters"]):
                at = chapter["start"] + 7.5 - 3 * (number % 2)
                picture(title, at).save(folder / f"{Path(title['file']).stem}-{number}.png")


def main() -> None:
    titles: list[Title] = json.loads((HERE / "data/lantern.json").read_bytes())["titles"]
    if sys.argv[1:2] == ["--look"]:
        look(titles, Path(sys.argv[2]))
        return
    wanted = [one for one in titles if not sys.argv[1:] or Path(one["file"]).stem in sys.argv[1:]]
    with ProcessPoolExecutor() as pool:
        for line in pool.map(make, wanted):
            print(line, flush=True)


if __name__ == "__main__":
    main()
