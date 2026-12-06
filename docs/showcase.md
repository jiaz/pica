# Showcase recording

`./scripts/showcase.sh` plays a scripted tour of Pica in a real window and records it, for
videos. `TestShowcaseOnMac` (`showcase_darwin_test.go`) drives the window; `scripts/record-window.swift`
records it with ScreenCaptureKit.

## Scenes

| Scene | What the window does |
| --- | --- |
| `open` | The photo it opened on; the toolbar fades in and out. |
| `grid` | Shows the folder as a grid while its thumbnails load; the selection moves. |
| `grid_fling` | Glides to the bottom of the grid as its thumbnails load, then flings back to the top. |
| `filmstrip` | Opens a photo from the grid and steps through it with the filmstrip. |
| `sweep` | Speeds through 150 photos and slows to land; photos passed too fast to open show their thumbnails. |
| `jumps` | Jumps to the last photo, the first, the middle and back, each once the one before shows, then steps back and forth. |
| `reflow` | Opens another folder as a grid while the window shrinks, grows and returns. |
| `raw` | Opens camera RAW files, each shown at once and developed after. |
| `zoom` | Zooms into a RAW's actual pixels, waits there for its full-resolution development, pans across it and zooms out. |
| `inspector` | Shows the inspector and steps through RAWs as it follows. |
| `end` | One more photo to rest on. |

The photos are read into the system cache before the window opens, and thumbnails and RAW
developments start from empty caches: every grid and RAW loads as it does the first time a folder
is opened from a disk.

## Photos

A manifest names three folders, whose names show in the window
(`~/.pica-showcase/showcase.json` by default):

```json
{"photos": "/path/Landscapes", "hero": "IMG_0042.JPG", "reflow": "/path/Canyons", "raw": "/path/RAW"}
```

`photos` needs 200 photos or more (the sweep crosses 150), `reflow` 60 or more and `raw` 10 camera RAW files or more.
Folders of links to photos elsewhere work. For a public video, pick photos without people:
`swift scripts/showcase-people.swift <paths-file> <out.jsonl>` looks for faces, bodies and
people-like scene labels with the Vision framework, on each picture and on tiles of it, and marks
every photo where it finds any. Look over the photos it passes too: people far away, behind glass
or in vehicles can pass.

## Recording

```sh
./scripts/showcase.sh                 # ~/Movies/Pica Showcase/<timestamp>/showcase.{mov,mp4}
./scripts/showcase.sh --compare       # play without and with the recorder, frame pacing per scene
./scripts/showcase.sh --no-record     # frame pacing alone
```

The recorder captures the window alone, centered in a 1760 × 990 point region of the main
display, over a plain background: other windows, notifications and the pointer stay out of the
video. `showcase.mov` is HEVC at the display's pixels and 60 fps; `showcase.mp4` is H.264,
1920 pixels wide. Screen Recording permission for the terminal that runs the script is needed
once. Keep the Mac idle while the window plays: it comes to the front for about a minute.

`scenes.json` has each scene's start and end in seconds of the video and how evenly the window
drew its frames (the same summary as the smoothness benchmark's), and for `jumps`, how long each
jump took to show its photo (`jump_waits_ms`); `recorder.json` has how many frames with new
content the recorder received.
