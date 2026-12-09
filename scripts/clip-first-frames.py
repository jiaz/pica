#!/usr/bin/env python3
"""Times, from a recording of TestClipPlaybackOnMac (./scripts/clip-evidence.sh),
how soon each clip's first frame shows after the step to it shows on screen.

A step shows as the position text in the navigation pill changing ("3 / 12"
to "4 / 12"); the stage then changes from the photo before to the clip's
first frame. A step to a photo already decoded changes both in the same
frame, and is left out, as is a change the stage doesn't then hold (a clip
playing), and a step taken while the HUD is hidden doesn't show. The
recording keeps a frame only when the window changed, at up to
60 a second, each with its time, so a time here is good to a frame (17 ms).

Usage: scripts/clip-first-frames.py RECORDING.mov   (needs ffmpeg)
"""

import re
import subprocess
import sys


def frames(src, crop, w, h):
    """Each frame's time and its crop, shrunk to w x h RGB."""
    cmd = ["ffmpeg", "-hide_banner", "-i", src, "-vf", f"{crop},scale={w}:{h}:flags=area,showinfo",
           "-fps_mode", "passthrough", "-f", "rawvideo", "-pix_fmt", "rgb24", "-"]
    p = subprocess.run(cmd, capture_output=True, check=True)
    times = [float(t) for t in re.findall(r"pts_time:([0-9.]+)", p.stderr.decode())]
    n = w * h * 3
    return [(times[i], p.stdout[i * n:(i + 1) * n]) for i in range(len(p.stdout) // n)]


def diff(a, b):
    return sum(abs(x - y) for x, y in zip(a, b)) / len(a)


def main():
    src = sys.argv[1]
    # The recording is at 2x: the position text in the pill at the top left,
    # and the middle of the stage, clear of the HUD.
    nav = frames(src, "crop=90:40:520:30", 18, 8)
    stage = frames(src, "crop=640:400:960:600", 8, 5)
    if len(nav) != len(stage):
        sys.exit(f"frames differ: {len(nav)} and {len(stage)}")
    steps = []
    moving = False
    for i in range(1, len(nav)):
        changed = diff(nav[i][1], nav[i - 1][1]) > 6
        if changed and not moving:
            steps.append(i)
        moving = changed
    arrivals = []
    for k, i in enumerate(steps):
        end = steps[k + 1] if k + 1 < len(steps) else len(stage)
        for j in range(i, end):
            if diff(stage[j][1], stage[i - 1][1]) > 10:
                # A clip arrived at stops on its first frame: the stage then
                # stays as it is. One playing moves on.
                still = all(diff(stage[m][1], stage[j][1]) < 3
                            for m in range(j, end) if stage[m][0] - stage[j][0] < 0.3)
                if j > i and still and stage[j][0] - nav[i][0] < 2:
                    arrivals.append((nav[i][0], stage[j][0] - nav[i][0]))
                break
    for at, after in arrivals:
        print(f"{at:7.2f} s: the step showed, and the clip's first frame {after * 1000:4.0f} ms later")


if __name__ == "__main__":
    main()
