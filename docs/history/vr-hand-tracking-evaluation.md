# Evaluation: hand tracking in bingle-3d's headset, and what FrameTop offers it

Status: **for the maintainer to decide on**. Written 2026-11-28 for #410. Nothing is built. It answers the
issue's three asks: what the fork named in the issue and the FrameTop project it came from are, and what of them
bingle-3d could use; what native hand tracking in bingle-3d would need; and how viable each way is, with the
steps to build the one recommended.

## In short

The scale: **good**, the way is known and only work stands between; **fair**, it works if one named
uncertainty comes out right; **poor**, it needs several things outside the project's control to come out right;
**no**, it cannot be done as asked.

| Way | Rating | Why |
|---|---|---|
| (a) Use FrameTop's code, as the issue hopes | **Poor** | Its hands exist only on the Steam Frame, as files on the headset, in OpenVR's head frame. A client running on a PC and streamed to the Frame cannot see them. What it does make is a SteamVR driver for the dashboard, with no bindings for games. The upstream itself says its pinches "aren't reliable enough for everyday use yet". The MIT licence does let bingle-3d port its gesture rules and use its measurements, and that part is worth having |
| (b) Native, through OpenXR's hand extensions | **Fair**, good once step 1 answers | bingle-3d's OpenXR plugin already locates the 26 joints of each hand once one extension is asked for. `XR_EXT_hand_interaction` gives an aim pose and a pinch value that bind like a trigger, so the existing ray pointer works with a new row of bindings. The open question is whether the maintainer's headset and runtime report a bare hand at all. For the Steam Frame, nothing from Valve says they do |
| (c) A reader of FrameHands' files, in the Frame's own build only, behind (b)'s seam | **Poor** | Only worth doing if step 1 finds that the Frame gives OpenXR apps no bare hands and the maintainer wants hands there before Valve ships them. It depends on a separately installed tool that needs `setcap`, reads another process's camera buffers, has two diverged file formats, and is paused in VR games upstream |

**Recommendation:** build (b), starting with a probe (step 1) that logs what the runtime reports. Port FrameHands'
pinch and grip rules into it with credit, rather than its code. Leave (c) as a later option, decided by what the
probe finds on the Frame.

## How this was found

Read on 2026-11-28. Nothing from the outside repositories was built, run or installed.

- **The fork named in the issue**: `https://github.com/AlistairBishop06/frametop-hands-only`, `main` at
  8e46e14 (2026-11-24) and `dev` at 6c0f427 (2026-11-27), cloned read-only. GitHub's API gives its `parent` as
  `Frametop/frametop`.
- **The upstream**: `https://github.com/Frametop/frametop`, `main` at 7c48c103 (2026-11-25) and `experimental` at
  39d01a53 (2026-11-27). The upstream develops on `experimental`, which is 913 commits ahead of `main`. Its issues
  and releases were read through GitHub's public API.
- **bingle-3d** at 4aded0e (2026-11-28): `docs/plan.md` ("VR: usable"), `CLAUDE.md`, `Cargo.toml`, `src/vr.rs`,
  `src/ray_pointer.rs`, `src/drag.rs`, `src/hand.rs`, `src/vr_panels.rs`.
- **The OpenXR plugin bingle-3d pins** (bevy_oxr's fork at ce6799d, the `rev` in `Cargo.toml`), and the `openxr`
  0.22.0 and `openxr-sys` 0.14.0 crates in `Cargo.lock`.
- **The runtimes**:
  - the Khronos registry (OpenXR SDK 1.1.65, 2026-10-16) and the OpenXR Inventory (data of 2026-10-08);
  - SteamVR's release notes through 2.19.5 beta (2026-11-25), and Valve's Steamworks pages for the Steam Frame;
  - Monado's source (55a136fc, 2026-11-27), WiVRn's source (b0c05813, 2026-11-28) and Virtual Desktop's OpenXR
    runtime's source (last commit 2026-10-02);
  - Meta's Link documentation (updated 2026-04-21).

**Instructions found in what was read**, none followed:

- Both FrameTop repositories have an `AGENTS.md` written for coding agents that work on them.
- The fork has a `README_FRAMEHANDS_PATCH.md`. It reads as an AI assistant's hand-over: "GitHub repository writes
  were not authorised by the connected GitHub integration", and "a real ARM64 release build and headset
  interaction test have **not** been performed".
- One of Meta's documentation pages carries a block of guidance for agents that asks them to install and run
  Meta's command-line tool.

None of this was acted on. The patch note is a reason to read the fork's own claims of headset testing with care.

## 1. The two projects, and what bingle-3d could use

### The licence first

| What | Licence | Where it says so | What bingle-3d may do |
|---|---|---|---|
| The fork's and the upstream's own code | MIT | `LICENSE` in each; GitHub's API | Use, port or copy, keeping the notice. bingle-3d is MIT too (its `LICENSE`) |
| The camera broker's origin (`hands/camd`) | MIT, a third party's | `hands/camd/LICENSE.FrameEyeCameraFeed` | As above; nothing bingle-3d would want |
| The stock hand models (`hands/models/ncnn`) | Apache-2.0: Google's MediaPipe palm and landmark models, by way of OpenCV Zoo | `hands/models/NOTICE` | Usable, but they are a vision model for camera images, not something an OpenXR app needs |
| The fine-tuned models the tracker uses by default | **CC BY-NC 4.0** (non-commercial) | `hands/models/NOTICE`; `hands/models.pin`, fetched by `hands/models.sh` from a Hugging Face repository the upstream keeps | Not something to ship. bingle-3d would never carry them anyway: they stay inside FrameHands |
| Hand meshes (`renderer/assets/hands`) | MIT (WebXR Input Profiles' `generic-hand`, the default), CC BY 4.0 (Babylon.js), BSD-3-Clause (MRTK3), MIT (MRTK2), CC0 (Godot XR Tools) | each folder's `README.md` and `LICENSE` | Any of them, with its notice. They come from the projects named, not from FrameTop |
| The dashboard's font and text renderer | SIL OFL 1.1 (Inter), stb's licence (`stb_truetype.h`) | `dashboard/assets/` | Not wanted |

So the licence does not stand in the way. The code may be used, ported or learned from. What limits its use is
what the code is, below.

### What FrameTop is

FrameTop (the upstream) is "a desktop for the Steam Frame that runs on the headset itself, with no PC" (its
`README.md`, first line). It provides KDE Plasma screens in the room, floating windows, a mouse pointer for all of
SteamVR, gaze pointing, voice and remote displays. It says it is "an independent project, not made by or
affiliated with Valve".

- **Language and build.** C and C++ for the native parts (the camera broker, the tracker, the pointer helper, the
  SteamVR driver, the renderer) and Python for its tools and settings apps. It is built inside a Fedora distrobox
  container on the headset, for ARM64 SteamOS.
- **Hand tracking** is one experimental part of it ("Your hands (experimental)", `README.md`). Its own words:
  "It uses a lot of the headset's CPU", and it "parks while Frametop is paused for a VR game" (`README.md` on
  `experimental`, "Hand tracking"). Under "Known issues" (`hands/README.md`): "**Pinches aren't reliable enough for
  everyday use yet.** That's why hand tracking is off by default (`HANDS_MODE=off`) … and `POINTER_HANDS` is 0 by
  default." That line is still on `experimental` today.
- **How alive.** It was created 2026-09-26. It has 2,212 commits on `experimental`, 932 of them since
  2026-11-01, nearly all by one author. There are 14 releases, the newest `v0.3.0-exp.31` on 2026-11-28, 431
  stars and 32 open issues. It is young and changes daily, as bingle-3d's plan already noted ("It is young and
  changing; look at it again then").

### What the fork ("FrameHands") is

Its `README.md`: "FrameHands brings camera-based hand tracking to the Steam Frame. It tracks both hands using the
headset's cameras and shows them in SteamVR. It is a standalone fork of Frametop and does not replace the normal
SteamVR dashboard."

- **Divergence.** It was forked 2026-11-13 from upstream `main` at edd7e61 (2026-11-04). It has 42 commits of
  its own on `main` and 3 more on `dev`, all by one author. It has 30 releases, the stable one `v1.0.0` on
  2026-11-24, and `v1.1.0-dev.3` on 2026-11-27. It has no issues.
- **What "hands-only" changed.** Against the fork point, 1,268 files changed, with 258,850 lines removed and
  10,356 added. Removed: the desktop, screens, gaze, voice, the keyboard, the tour, the recorder app and the
  testbench. Kept and renamed: the camera broker and the tracker (`hands/`), the hand renderer (`screens/` became
  `renderer/`) and the pointer driver (`ft_pointer` became `fh_pointer`). Added: a dashboard panel for SteamVR
  (`dashboard/`), systemd units (`services/`), an updater and a game monitor.
- **Its own changes to tracking**, from its commit log:
  - stabilisation and a "speed" commit for hand recognition (2026-11-16, 2026-11-18);
  - damped wrist jitter and steadier grabs of floating windows (2026-11-24);
  - on `dev`, a guided calibration, "interaction modes" and a two-fist menu gesture (2026-11-27);
  - a pinch threshold of 25 mm by default instead of 20 (`config/default.conf`, `hands/track/pinch.h:17`).
- **The fork is behind the upstream on the file format.** Upstream `experimental` has written specs for the
  shared files (`hands/include/fh_hands.md`, `fh_gestures.md`, upstream PR #77, merged 2026-11-15). Its hands
  file is at version 3, with a producer name and a slot for the head pose. The fork's is version 2
  (`hands/include/fh_hands.h:22`), at a different place: `/run/user/UID/framehands/` against the upstream's
  `/run/user/UID/frametop-hands/`.

### Where its hand data comes from

Neither project uses OpenXR, a SteamVR hand API or a vendor SDK for hands. Both read the Steam Frame's own
tracking cameras and run a vision model on the headset:

- `fh-camd` (`hands/camd/`) attaches to SteamVR's XRService, which owns the cameras. It reads their DMA-BUFs
  through a V4L2 tracepoint and `pidfd_getfd` "without taking ownership of the cameras" (`hands/README.md`, fork).
  That needs `CAP_SYS_PTRACE`, `CAP_PERFMON` and `CAP_DAC_READ_SEARCH`, which the installer sets with
  `sudo setcap` (`install.sh:147`). The broker "drops them all once it has set up" (upstream `hands/README.md`,
  "Privileges").
- `fh-hands` (`hands/track/`) reads the four mono IR cameras. It runs MediaPipe's palm and landmark models through
  ncnn on the CPU (and, on upstream `experimental`, optionally on the NPU), triangulates 21 landmarks per hand,
  fits a skeleton with the user's bone lengths and filters it (upstream `hands/tracking.md`, "Skeleton").
- **Headsets and runtimes:** the Steam Frame only, on ARM64 SteamOS, with SteamVR's XRService running. It depends
  on undocumented internals: camera device numbering, `/persist/xrservice.json` for calibration and SteamVR's
  camera modes. Its `scripts/update-check.py` exists to catch SteamOS updates that move them.
- **Installed:** its own release (binaries, models, systemd user units, a SteamVR driver and an overlay
  registration), and the `sudo` password once for `setcap`.

### How it recognises pinch and grab

All of this is in `hands/track/pinch.h` (fork), and the upstream's `hands/tracking.md` measures it. These are
thresholds with hysteresis and per-hand state, not a classifier:

- **Pinch.** It begins when the thumb and index tips come within `begin_m` (25 mm in the fork, 20 mm upstream).
  It ends when they open past `end_m` (45 mm) for 2 processed frames in a row (`pinch.h:17-22`).
  - A pinch held 0.3 s or longer becomes a drag. It then ends only past 65 mm, or 0.2 s after first opening past
    `end_m` unless the tips close again within 30 mm (`pinch.h:25-33`). The reason given: thumbs hidden for a
    frame "dropped what was dragged".
  - A fist guard stops a pinch from beginning when the index and middle fingers are both curled
    (`fist_curl` 1.2, `pinch.h:69-80`). An optional "dip" rule catches quick taps (off by default).
  - The pinch point is between the index and middle knuckles, "which hold still while the fingers open and
    close": the tips' midpoint moved 1-2 cm and "dragged every release off its press" (upstream
    `hands/tracking.md`, "Pinch").
- **Grip.** It begins when every finger's tip is nearer the wrist than 1.2 times its knuckle, and ends when their
  mean opens past 1.45 (`pinch.h:161-183`). It only begins on a hand seen open within the last second, with the
  palm no more than 35° below ahead and at least 15 cm in front of the eyes. A grip takes over a pinch only within
  0.1 s of the pinch's start.
- **Tracking loss.** A hand lost for `grace_s` (0.25 s) ends its pinch or grip, flagged as lost
  (`FH_PINCH_LOST`), and the pointer does not click on a lost pinch (upstream `hands/tracking.md`, "Pinches and
  grips in the pointer"). The tracker first holds a lost hand for 0.3-0.6 s and searches where it was heading. In
  replays, a lost hand came back after a median 0.05 s (upstream `hands/README.md`, "Re-acquiring a lost hand").
- **Jitter.** The pose is filtered with One Euro filters, and the ray separately at about 100 Hz. Its measured
  results are below.

### What it outputs, and to whom

- **Two shared-memory files** on the headset, `hands` and `gestures`, under a sequence lock
  (`hands/include/fh_hands.h`, `fh_gestures.h`). Positions are "metres in the head frame at capture time, OpenVR's
  HMD frame". A reader must look up the head's pose at `capture_ns` itself, because the tracker has none. The
  joint frames follow OpenXR's hand-joint axes but use MediaPipe's 21 landmarks, not OpenXR's 26 joints.
- **A SteamVR driver**, `fh_pointer`. It adds one virtual controller whose default bindings are only for SteamVR's
  compositor (the dashboard) and the Steam client
  (`pointer/driver/fh_pointer/resources/input/fh_pointer_profile.json`). The helper that drives it says: "no game
  input is synthesized" (`pointer/helper/fh-input.cpp:2`). The fork's `CONTROLLER_EMULATION` setting
  (`config/default.conf:16`) is read by nothing in its code.
- **An overlay that draws the hands** in SteamVR (`renderer/`).
- **Nothing through OpenXR.** It is no OpenXR API layer and does not implement `XR_EXT_hand_tracking`, so an OpenXR
  game, bingle-3d included, gets no hands from it. Whether a binding a user makes by hand in SteamVR's binding
  screen could route an OpenXR game's actions to `fh_pointer` was not established.
- **In games:** the fork's `PAUSE_IN_GAMES` is 0 by default (`config/default.conf:11`), so it can keep tracking
  while a game runs. Its README says "detection of PC-streamed games is not yet reliable". The upstream parks hand
  tracking while a VR game runs.

### Its measured latency and accuracy

All of these are the upstream's own figures, from recordings and replays on its developer's headset, not checked
here:

- **Rate.** SteamVR runs the tracking cameras at 60 Hz with every other frame dark, so the tracker gets 30 bright
  sets a second. It processes 30 a second while a hand moves fast or a pinch is closing, 15 otherwise and 5 with
  no hand in view: "at 15 Hz a poke's press would come up to 67 ms later" (upstream `hands/README.md`).
- **A 60 fps mode** (upstream `experimental`) gives 57.8 tracked sets a second and "11.6 ms latency" from camera
  dequeue to publication. That figure excludes exposure and display. It costs "the controllers don't track while
  it's on", and switching it restarts XRService, with head tracking lost for about 15 s.
- **The ray** lagged "110 ms behind the capture" on a replay (upstream `hands/tracking.md`, "The ray's smoothing").
- **Jitter**, with the hand still: the index tip 2.8-4.5 mm median, with a 90th percentile of 10-24 mm; the palm
  1.8-1.9 mm median. Depth is the noisy direction: "3-7 mm against 1-2 mm" sideways (upstream
  `hands/tracking.md`, `hands/README.md`, "3D").
- **Landmark error** against the project's own auto-labels was 7-12 mm. The labels are themselves "not ground
  truth".
- **Pinches:** the dip rule caught 25 of 30 quick taps, against 10 without it, at the cost of more false clicks.
  Typing on a real keyboard began pinches "2 a minute" in one recording.

### What bingle-3d could use

- **Not its code as a component.** Every part of it lives on the headset and reads SteamVR's internals. bingle-3d
  in the maintainer's setup runs on a PC, through SteamVR on Windows (plan, "VR: usable", step 1). The files
  FrameHands writes are not on that PC.
- **On the Frame itself, only through (c).** bingle-3d does build for the Frame (step 6 of "VR: usable"), and
  there a reader could map the fork's `hands` file. Even then it would have to:
  - convert OpenVR's head frame at `capture_ns` (a `CLOCK_MONOTONIC` time) into OpenXR's space. That needs
    `XR_KHR_convert_timespec_time`, which `openxr` 0.22 lists as an extension but wraps in no safe function;
  - follow two diverged file formats;
  - share a CPU that bingle-3d already finds "far too slow to play for now" (plan, step 6) with a tracker that
    "uses a lot of the headset's CPU".

  Whether the client, started on the Frame inside Valve's Steam Runtime, can see `/run/user/UID/` at all was not
  established.
- **Its gesture rules, ported.** The pinch hysteresis, the drag hold, the fist guard, the grip rules, the
  knuckle pinch point and the grace for a lost hand are a few hundred lines of plain logic (`pinch.h`, about 650
  lines with `pinch.cpp`). They were tuned on real recordings, and each threshold carries its reason. MIT lets
  them be rewritten in Rust with a line of credit. They apply to OpenXR's joints as well as to FrameHands'
  landmarks.
- **Its findings** about where pinches fail: typing, fists, thumbs hidden mid-drag and fast taps. They are worth
  reading before tuning any pinch.

## 2. What native hand tracking in bingle-3d would need

### Where the poses come from

OpenXR gives an application hands two ways. Both reach bingle-3d through what it already depends on.

- **Joints** (`XR_EXT_hand_tracking`): 26 joints per hand, each a pose, a radius and flags, with velocities if
  asked. `XR_EXT_hand_tracking_data_source` says whether they come from an unobstructed hand (optical, gloves)
  or from a controller's finger sensing. That is how to tell a bare hand from fingers wrapped round a controller.
- **An interaction profile** (`XR_EXT_hand_interaction`, ratified, rev 2 of 2025-08-20):
  `/interaction_profiles/ext/hand_interaction_ext` on `/user/hand/left` and `/right`. It has `aim`, `grip`,
  `pinch_ext` and `poke_ext` poses, and a `value` and `ready_ext` for `pinch_ext`, `aim_activate_ext` and
  `grasp_ext`. The runtime does the recognising; the application binds the actions as it does a trigger. The
  older `XR_MSFT_hand_interaction` (select, squeeze) and Meta's `XR_FB_hand_tracking_aim` (an aim pose and pinch
  strengths per finger) do the same job. OpenXR 1.1 promoted none of them.

What the plugin and the crate already offer:

- `bevy_mod_openxr` at the pinned revision adds a `HandTrackingPlugin` in `add_xr_plugins`
  (`crates/bevy_openxr/src/openxr/mod.rs:63`). When the extension is enabled, it spawns 26 bone entities per hand
  on session start, as children of the tracking root that bingle-3d moves to seat the player, and fills their
  `Transform`, `XrHandBoneRadius` and `XrSpaceLocationFlags` every frame (`features/handtracking.rs`). The
  extension is off by default (`exts.rs:101`). Turning it on is one call, `OxrExtensions::enable_hand_tracking`,
  in `vr::with_headset`. An extension the runtime lacks is dropped with a warning (`init.rs:279`), the same way
  bingle-3d already treats `XR_VALVE_frame_controller_interaction`.
- The plugin has nothing for `XR_EXT_hand_interaction` or `XR_FB_hand_tracking_aim`. It needs nothing for the
  former: it is a profile name and paths, suggested through `OxrSuggestActionBinding` like bingle-3d's `BINDINGS`.
- `openxr` 0.22 has extension flags for `ext_hand_tracking`, `ext_hand_interaction`,
  `ext_hand_tracking_data_source`, `ext_hand_joints_motion_range`, `fb_hand_tracking_aim` and
  `msft_hand_interaction`. It has safe `create_hand_tracker` and `locate_hand_joints`. The data source state and
  the FB aim state are structs to chain into the locate call, which the safe wrapper leaves null
  (`space.rs:130`). Reading them means one `unsafe` call through the raw function pointer. No new crate is needed.

What each runtime exposes, as far as primary sources say on 2026-11-28:

| Runtime and headset | Joints | `hand_interaction_ext` | Where a bare hand comes from |
|---|---|---|---|
| SteamVR on Windows or Linux, any headset | Yes, since 2021 (SteamVR 1.16.8 and 1.17 notes); data source since 2.7 (2024-07-30) | Listed in the Khronos inventory since its SteamVR 2.14.4 entry; in no SteamVR release note | **Controllers' finger sensing** ("with motion controller" poses, 1.17). Quest headsets over Steam Link forward optical hands as joints (SteamVR 2.8, 2024-10-25). No Valve statement of optical tracking from a SteamVR headset's own cameras |
| SteamVR on the Steam Frame | The inventory's "SteamVR (Steam Frame)" entry (SteamVR 2.19.0, 2026-10-08) lists joints, hand interaction, data source and motion range | Listed there | **Not confirmed.** Valve's store page: the four cameras "provide controller and headset tracking", and "hand tracking" appears nowhere on it. The Steamworks input page offers the controllers' "capacitive finger tracking" through skeletal input, and nothing about optical hands. The likeliest reading is that the Frame's joints come from its controllers, but no primary source says so. Press reports disagree with each other |
| Monado (Linux) | Yes (`oxr_extension_support.py`) | Yes in its source, on by default. The inventory (2025-10-20) predates it | Optical through its Mercury tracker on Valve Index cameras (behind `LH_HANDTRACKING`), WMR and Rift S. Index controllers give "conforming" joints. Which driver feeds `hand_interaction_ext` was not traced |
| WiVRn (Linux, Quest and Pico streamed) | Yes, forwarded from the headset's own `XR_EXT_hand_tracking` (`client/xr/hand_tracker.cpp`) | Yes, its `pinch_ext`, `aim_activate_ext`, `grasp_ext`, `poke_ext` mapped through (`server/driver/wivrn_controller.cpp`) | The standalone headset's optical tracking |
| Meta Link (Windows) | Only in Developer Mode, in the inventory (2026-07-21). A Meta forum answer from 2022 says registered developers only | Developer Mode only | Quest optical, for developers |
| Virtual Desktop's runtime (Windows) | Its source advertises joints, data source and `XR_FB_hand_tracking_aim` | No | Quest optical. Not confirmed that the shipped build matches the source |

Two things follow:

- On the platforms bingle-3d supports, the extensions are there almost everywhere. Whether a *bare hand* is behind
  them depends on the headset: yes for a Quest or Pico through Steam Link, WiVRn or Virtual Desktop, and yes for
  Monado's camera tracker. For the Steam Frame, unknown.
- That unknown is the one that matters, because the Frame is the maintainer's headset (`src/vr.rs:242`, plan step
  6). It is exactly why FrameHands exists. Step 1 settles it in an afternoon.

### Pinch and grab become the gestures the client already has

Nothing past `ray_pointer.rs` needs to know a hand from a controller:

- A `RayPointer` (`src/ray_pointer.rs`) is a transform, a `tracked` flag and `squeeze(value)`. Its trigger, with
  hysteresis (`PRESS_AT` 0.6, `RELEASE_AT` 0.35), is the primary button of one of Bevy's pointers.
- A press and release that never leaves the space is the click `play::click_at` makes. A click picks a piece up,
  and it hovers over its source, bobbing (`hand.rs`). A press that leaves the space is a drag that carries it
  (`drag.rs`, `Drag`, `Turn::grabs`). A release over a space it goes to is the click there; anywhere else, the turn
  is as it was (plan, 2026-11-27, #97 and #98).
- So a pinch is the trigger. Pinch and let go on a piece: it hovers. Pinch, move and let go: it is carried and
  placed. The rules and the server see clicks, as from the mouse.

A hand pointer needs:

- **An aim**: `hand_interaction_ext`'s `aim` pose where the runtime offers it. Otherwise one made from the joints,
  as FrameHands and Meta do: from a shoulder estimated from the head, through the knuckles. FrameHands' measurement
  favours that over the hand's own direction (`fh_ray.h`, cited in upstream `hands/tracking.md`).
- **A pinch value**: `pinch_ext/value` (or `aim_activate_ext/value`, which is meant for "select what the aim
  points at") where offered. Otherwise the thumb-index distance with FrameHands' thresholds, mapped onto
  `squeeze`.
- **Grab** (`grasp_ext`, or the grip rules) is not needed to carry a piece: a held pinch already drags. It could be
  a second way to carry, for players who close the hand on a piece. It should do what the pinch does, not
  something new, or the two would have to be taught.

### Pointing at a piece or a square at table distance

The player sits with the eye 0.45 m over the table and 0.85 m from its centre (`vr.rs`, `EYE_HEIGHT`,
`SEAT_DISTANCE`). The near half of a board is within a seated reach; the far half is not.

- **A ray from the pinch** works over the whole board and over the panels. It is what the controllers already
  use, so it comes first.
- **Direct touch**, pinching the piece where it stands, would feel more natural within reach. It needs a short
  pick at the pinch point (a sphere or a short ray down from it, against what is `Pickable`), and a choice of
  which pointer wins when a hand is both near a piece and aiming past it. That is a later step, and an optional
  one.
- Hand rays shake more than a controller's. FrameHands measured an index-tip jitter tail of 10-24 mm. At the far
  edge of a board with small cells (Go, Hex), that can be a cell, so the ray needs the same kind of filter
  (One Euro, slower while pinched). FrameHands also uses a dead zone: a pinch's first 0.3 s takes 6° of turn
  before it drags, "so a quick tap whose hand swung stays a click" (`POINTER_RAY_TAP`). `drag.rs` already treats a
  press that never leaves the space as a click, which helps.

### Feedback without haptics

There is no rumble on a bare hand. What the client already draws carries most of it:

- the piece under the pointer and the see-through copy where a click would put it;
- the lifted piece bobbing;
- the lit targets.

Three small additions:

- the beam shown only while a hand is raised and aiming, and coming up as the thumb nears the index, as FrameHands
  does (`POINTER_RAY_READY`);
- a small ring at the pinch point that closes as the fingers do;
- the existing sound cues (`sounds::Cue`) on a press and a release.

### The hands drawn, or not

Without hands drawn, a player sees a beam come from nowhere. Two ways:

- **Joints as small capsules** from `XrHandBoneRadius`: no asset, a few dozen lines.
- **A skinned mesh**: WebXR's `generic-hand` (MIT, about 94 KB a hand as glTF, the mesh FrameHands draws by
  default) or Godot XR Tools' (CC0, 26 joints with OpenXR's names). It needs each bone mapped to a joint.

Capsules come first. Whether SteamVR draws hands itself over an OpenXR scene app was not established; step 1 can
look.

### Menus, the keyboard and the escape gesture without controllers

- **Already reachable.** Everything on a panel is pressed with the beam and works with a pinch-ray unchanged: the
  menu, the game's panel (play the move, go back, sit again: `vr_panels.rs`, `on_item`), the screens and the
  keyboard (`vr_keyboard.rs`).
- **What needs a replacement.** These are now buttons and sticks, in `vr.rs`'s `Input` and `read_hands`:
  - *Menu* and *Escape*: a gesture to open them. The common one is a palm turned up toward the face, then a pinch
    on a button that appears over it. Meta's system gesture and FrameTop's Steam-menu gesture both work this way
    (upstream `README.md`, "Hand tracking"). The fork's `dev` uses two fists instead. A palm-up button is easy to
    find and hard to trigger by accident.
  - *Confirm* and *Back*: panel buttons already do it.
  - *Shift* and *Turn* (the sticks): there is no stick on a hand. *Sit at the table again* on the menu covers the
    common case. Walking about the table with hands only is an open question (below).
- **On the Frame**, its own menu button and SteamVR's system gestures, if any, belong to the runtime, not the
  client.

### Switching between controllers and hands

- **With `hand_interaction_ext`**, the runtime reports which profile is current (`xrGetCurrentInteractionProfile`
  after `XrEventDataInteractionProfileChanged`, which the plugin's `add_oxr_event_handler` can receive). The
  bindings that apply follow it, so the same `Actions` work for both with no switch in the client.
- **With joints alone**, the client decides per hand. A hand points with its controller while the controller's aim
  is tracked and it is in use. It points with the joints when the controller is not tracked (put down) and the
  data source says *unobstructed*. FrameHands' rule is the same: a hand holding a controller, or whose controller
  was used in the last seconds, has no ray and no gestures (`handoff.h`, cited in upstream `hands/tracking.md`).
  There stays one `RayPointer` per hand, whose source is chosen each frame, so Bevy's picking sees one pointer per
  hand, not two.

### When tracking drops mid-carry

- **Today**, a pointer that loses tracking lets go one frame later, over nothing. `drag.rs` then restores the turn
  as it was before the press (`ray_pointer.rs`, `feed`, "letting go over what it pointed at would be a click").
  That is right for a controller, which is rarely lost. Hands are lost often, for a frame or several. FrameHands
  re-acquires a lost hand after a median 0.05 s, and drags dropped when a thumb hid for a frame.
- **For a hand:** keep the last aim and keep the press for a grace period (FrameHands uses 0.25 s). If the hand
  comes back, the carry goes on. If not, let go over nothing as today, so the turn is as it was and nothing is
  played by accident.
- A piece **lifted by a click** is not carried and does not depend on the hand, so it stays hovering through any
  loss.
- These rules are pure, and testable without a headset.

### Testing without a headset

CI has no headset and does not build the `vr` feature (plan, "VR: usable"). So:

- **The gesture logic in a module of its own, with no Bevy systems** (as `seat_root` is: compiled under
  `cfg(any(feature = "vr", test))`). It takes joint positions and times in, and gives aim, pinch value and
  tracked out. It is tested on short recorded sequences.
- **Recordings** of joints from the maintainer's headset, written by the probe (step 1) as plain JSON, a few
  seconds each: a tap, a held pinch, a drag with a thumb hidden mid-way, a fist, typing-like curls, a lost hand.
  They go into `tests/fixtures/hands/`. FrameHands' replay tool is the model (`ft-handreplay` upstream).
- **A simulated source** that plays a recording into the same `RayPointer`, so a `--frames N --screenshot` run
  shows a piece picked up and carried by a recorded hand, in the window, without OpenXR.

### Cost in dependencies and binary size

- **No new crate.** `bevy_mod_openxr`, `bevy_mod_xr` and `openxr` are already the `vr` feature's dependencies, and
  the hand-tracking code is already compiled into the plugin.
- **The client's own code:** a gesture module of a few hundred lines, a few dozen in `vr.rs` and `ray_pointer.rs`,
  and a bindings row.
- **Binary size:** a few kilobytes of code. Nothing for capsule hands, or about 190 KB for a skinned mesh of both
  hands.
- **At run time:** locating 52 joints a frame is one runtime call per hand. On the Frame, any on-device optical
  tracking costs the runtime's CPU, not the client's.

### What would change in bingle-3d

| File | Change |
|---|---|
| `src/vr.rs` | `with_headset` asks for `ext_hand_tracking`, `ext_hand_tracking_data_source` and `ext_hand_interaction` (optional, as `FRAME_EXTENSION` is). `BINDINGS` gets a row for `/interaction_profiles/ext/hand_interaction_ext`, suggested only where the extension was taken (as the Frame's profile is, in `suggest_bindings`). `give_hands` and `read_hands` choose each hand's source (controller aim, the profile's aim, or joints). `Input::Menu` and `Input::Escape` get a gesture. The probe's logging lives here |
| A new `src/hand_gesture.rs` | Pinch, grip and aim from joints, with FrameHands' rules ported and credited; the lost-hand grace; no Bevy systems, tested on recordings |
| `src/ray_pointer.rs` | `RayPointer` keeps its press through a short loss (a grace, per pointer kind); the beam shows only while a hand aims. Optionally a near pick at the pinch point for direct touch |
| `src/vr_panels.rs` | The palm-up menu button; perhaps a *walk* control if hands-only walking is wanted |
| `src/scene.rs` or a new `src/hands_drawn.rs` | Hands drawn as capsules from the joints |
| `docs/plan.md`, `CLAUDE.md` | Step 8 of "VR: usable" filled in; the module list |
| `tests/fixtures/hands/` | Recorded joint sequences |

`drag.rs`, `hand.rs`, `play.rs` and `arcs.rs` do not change: they see Bevy's pointers.

## 3. Viability, and the steps

### (a) Using FrameTop's code as the issue hopes: poor

- **Risks:**
  - it gives an OpenXR app nothing, and the PC client cannot see its files;
  - its makers call pinches not yet reliable;
  - it depends on SteamOS internals that change with updates, and on capabilities set with `sudo`;
  - the fork is one person's two-week project, already behind the upstream's file format.
- **What would change the rating:** FrameTop, or another project, publishing its hands through an OpenXR API
  layer that implements `XR_EXT_hand_tracking` and `XR_EXT_hand_interaction` for any app. bingle-3d would then get
  them through (b) with no code of its own. Nothing in either repository's issue titles or branch names points to one (read
  2026-11-28). It would be the upstream's to build, not bingle-3d's.

### (b) Native through OpenXR's hand extensions: fair, good once step 1 answers

- **Risks:**
  - the Steam Frame may report only controller-driven joints, so the maintainer's own headset would give no bare
    hands until Valve ships optical tracking, which Valve has not announced;
  - a runtime's `hand_interaction_ext` may be driven only by controllers (not confirmed for SteamVR);
  - hand jitter at the far side of a board;
  - accidental pinches.
- **What settles them:** step 1, on the maintainer's headset, and a Quest through Steam Link or WiVRn if one is to
  hand. The rest is tuning, against recordings.

### (c) FrameHands' files as a source in the Frame's build: poor

- **Risks:**
  - everything in (a)'s risks, on the one platform where it can work;
  - the time conversion, and whether the client sees the files from inside the Steam Runtime;
  - CPU on a device that is already too slow for the client;
  - the fork's default fine-tuned models are non-commercial. bingle-3d would not ship them, but a player who
    installs FrameHands runs them.
- **What settles them:** step 1 on the Frame, then a reader spike behind (b)'s seam, only if the maintainer wants
  hands on the Frame before Valve offers them.

### The steps

Each is a pull request in bingle-3d unless it says otherwise. *In the headset* marks the steps that need the
maintainer wearing it, since an agent cannot see into one.

1. **A probe: what the runtime reports.** This retires the biggest uncertainty for the least work.
   - **Delivers:** behind `--vr`, ask for the three extensions (optional) and log which the runtime took and
     whether the system supports hand tracking (`XrSystemHandTrackingPropertiesEXT`). Then log, once a second per
     hand: active or not, the data source (controller or unobstructed), how many joints are tracked, the
     thumb-index distance, the current interaction profile, and `pinch_ext`'s value and `ready_ext` where bound.
     Add `--record-hands FILE` to write the joints as JSON for the fixtures.
   - **Verified:** clippy with the feature; the recording's format by a unit test. *In the headset*, the
     maintainer runs it on SteamVR on Windows with the Frame streamed, then on the Frame itself, each with the
     controllers held and then put down, and a Quest if one is to hand. They send the logs and two or three short
     recordings.
   - **Depends on:** nothing. Model: Sonnet, effort medium.
2. **Pinch-ray through `XR_EXT_hand_interaction`**, if step 1 shows a bare hand driving it.
   - **Delivers:** a `BINDINGS` row (`aim/pose`; `pinch_ext/value` or `aim_activate_ext/value` for *Select*),
     suggested only where the extension was taken, and the beam shown only while the hand aims. Pinch and let go
     on a piece: it hovers. Pinch and move: it is carried.
   - **Verified:** the bindings test that already covers `BINDINGS`; *in the headset*, a game of Hex and one of
     Draughts with hands alone.
   - **Depends on:** 1. Model: Sonnet, effort low.
3. **Gestures from joints** (`hand_gesture.rs`), for runtimes with joints but no usable profile, and to own the
   tuning.
   - **Delivers:** aim (shoulder through knuckles, filtered), pinch with FrameHands' hysteresis, drag hold and fist
     guard (ported and credited, MIT), the pinch point at the knuckles, and the choice per hand between controller
     and joints by data source.
   - **Verified:** unit tests on step 1's recordings (a tap is one click, a drag with a hidden thumb stays one
     drag, a fist is no pinch). *In the headset*, a tuning pass.
   - **Depends on:** 1, and is needed only if 2 cannot be used or is not good enough. Model: Opus, effort high.
4. **A lost hand mid-carry.**
   - **Delivers:** `RayPointer` keeps its press and last aim through a grace (0.25 s to start), then lets go over
     nothing. A lifted piece is untouched.
   - **Verified:** unit tests in `ray_pointer.rs` (back within the grace carries on; past it the turn is
     restored), and a recording with a loss. *In the headset*, briefly.
   - **Depends on:** 2 or 3. Model: Sonnet, effort medium.
5. **Hands drawn, and feedback.**
   - **Delivers:** capsules from the joints (hidden while a controller is held), the pinch ring, and sound cues on
     press and release.
   - **Verified:** a `--frames` screenshot with a recorded hand (step 7's source, or a fixed pose). *In the
     headset*, a look.
   - **Depends on:** 1. Model: Sonnet, effort medium.
6. **Menus without buttons.**
   - **Delivers:** a palm-up button for the menu and one for the escape menu. Confirm and back stay on the panels.
     Whatever the maintainer decides about walking.
   - **Verified:** a unit test of the palm-up rule on recordings. *In the headset*.
   - **Depends on:** 2 or 3. Model: Sonnet, effort medium.
7. **A simulated hand source for CI.**
   - **Delivers:** `--hands-from FILE` plays a recording into the pointer without OpenXR. A scripted run picks a
     piece up and carries it, checked by screenshot like the other `--frames` runs.
   - **Verified:** the run itself, in CI.
   - **Depends on:** 3 (or 2 with a recorded aim and pinch). Model: Sonnet, effort medium.
8. **Direct touch** (optional).
   - **Delivers:** a near pick at the pinch point within reach, which wins over the ray when a piece is close.
   - **Verified:** unit tests on the choice; *in the headset*.
   - **Depends on:** 3, and the maintainer wanting it. Model: Opus, effort medium.
9. **FrameHands as a source on the Frame** (option c, optional).
   - **Delivers:** a spike reading the fork's `hands` file in the Frame build behind step 3's seam, with the time
     conversion.
   - **Verified:** *in the headset*, on the Frame, with FrameHands installed by the maintainer.
   - **Depends on:** 1 showing no bare hands on the Frame, and 3. Model: Opus, effort high.

Steps 2 and 3 are alternatives for the first working pinch. Step 1's logs say which, and both can end up built.
Steps 1, 2, 3, 4, 5, 6, 8 and 9 need the maintainer in the headset.

## Open questions for the maintainer

1. Which headsets must hand tracking work on: the Steam Frame only, or also a Quest or Pico through Steam Link or
   WiVRn, an Index on Monado, others? Which of these do you have to test on?
2. If step 1 shows that the Steam Frame gives OpenXR apps only controller-driven joints, is hand tracking on the
   Frame to wait for Valve, or is a camera-based route through FrameHands (option c) acceptable? That route means
   a separately installed tool with `sudo setcap`, non-commercial models by default, and its CPU cost beside the
   client's.
3. Is a ray from the pinch enough, or is direct touch (pinching a piece where it stands) wanted too?
4. Should a closed hand (grab) also carry a piece, as a second way to do what a held pinch does, or should
   pinching be the only gesture?
5. With hands alone there are no sticks. Is *Sit at the table again* on the menu enough, or should a player be able
   to move about the table with hands?
6. Should the hands be drawn always, only when no controller is held, or never?
