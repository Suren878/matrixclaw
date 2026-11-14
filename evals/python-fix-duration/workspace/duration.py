"""Parse durations such as 1h30m or 45s into seconds."""

import re

_UNITS = {"h": 3600, "m": 60 * 60, "s": 1}
_PART = re.compile(r"(\d+)([hms])")


def parse_duration(text):
    """Return the number of seconds text names, e.g. "1h30m" -> 5400."""
    text = text.strip()
    if not text or _PART.sub("", text):
        raise ValueError(f"bad duration: {text!r}")
    return sum(int(n) * _UNITS[unit] for n, unit in _PART.findall(text))
