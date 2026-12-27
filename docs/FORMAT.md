# Teswell DVR SD card format

Worked out from cards recorded by a Teswell MDVR (RSD4FH series), and confirmed against the vendor's DvrPlayer
V2.37.25.07.29: its web player (`webVideo/server.js` and `index.html`) and, for the
recording types, log, and G-sensor below, the tables and reads in `DVR_Player.exe`
itself. All sector numbers are 512-byte sectors from the start of the card. Values marked
*observed* were seen on the card but not confirmed in the vendor's code.

## Card layout

| Area | Contents |
|---|---|
| Partition 1 (FAT32, ~8 GB, "NO NAME") | Empty folders (`video`, `audio`, `picture`, `alarm_*`). No recordings here. |
| Unpartitioned space after it | All recordings, in the vendor's own format. macOS shows it as "free space". |

## Master header: sector 20480000

Where the header is: every card seen so far has it at sector 20480000 (about 10.5 GB in).
Where it goes on a card smaller than that isn't known.
DvrPlayer looks in four places, in this order, and uses the first sector whose bytes 0-7
are `Teswell ` (with a trailing space): sectors **0, 204800 (100 MiB in), 20480000 and
512000000 (about 262 GB in)**. DVR Viewer tries the same places in the same order. The other
three are read from DvrPlayer's code and not yet seen on a card or disk; which recorders or
disk sizes use them isn't known. The sector numbers in the header are absolute (from the
start of the disk) wherever the header is; DVR Viewer also assumes the recordings come
after the header.

| Bytes | Meaning |
|---|---|
| 0-6 | `Teswell` (DvrPlayer checks bytes 0-7, `Teswell `) |
| 511 | Storage mode |

- Mode 1: recording-list sector = u32 LE at byte 36, recording count = u16 LE at byte 44
- Mode 2: recording-list sector = u32 LE at byte 64, recording count = u16 LE at byte 80

Other mode-1 fields (u32 LE sector numbers, *observed*):

| Byte | Points to |
|---|---|
| 8 | Start of the recording data |
| 16 | End of the recording data |
| 28 | Day index (below) |
| 60 | Log area (below) |
| 72 | Queued tracking reports (below) |

## More than one disk (from DvrPlayer's code, not seen on a card)

The SD4FH recorders have two card slots ("SD1" and "SD2"); the manual says only "2xSD
card ... auto overwritten and cycle storage". What DvrPlayer V2.37 does with several disks:

- **Open HDD** scans the computer's physical drives, starting at `\\.\PhysicalDrive1`
  (setting `HDD_StartID` in its configuration file, 1 or 2, so the system disk 0 is skipped)
  and going up to drive 8, and keeps up to **four** disks that have a Teswell header.
- Each disk gets its own slot: its own drive handle, header position, storage mode and copy
  of the header, and its recordings are read from that disk alone.
- The file list shows each disk as its own branch, "Mobile DVR_1" to "Mobile DVR_4", each
  with its own "UnLockFile" and "LockFile" folders and days under them. The list is cleared
  once when the scan starts; the disks' recordings are never merged into one list.
- Nothing in it compares recordings across disks (no matching of times or sequence
  numbers) and there is no "mirror" wording. So DvrPlayer shows two cards side by side as
  two separate sets of recordings, whether the recorder mirrors them or fills one after the
  other; which it does is not known. DVR Viewer opens one card at a time, which matches
  one branch of DvrPlayer's list.

The recorder's "Mirror_Rec" setting (sub-stream or main stream) is a different thing: a
second, smaller copy of the video. Where it is stored isn't known.

## Locked recordings (from DvrPlayer's code, not seen on a card)

A recorder with "Lock" on didn't write any of this for a real alarm recording (see type 6
under "Recording list"); others may.

In storage mode 1, DvrPlayer reads a u32 LE from bytes 81-84 of the master header (as its
code reads it; byte 80 may be a flag). If the sector it points to starts `Teswell `, that
sector is a second header with the same layout (recording list at its byte 36 and so on),
and DvrPlayer lists its recordings in a "LockFile" folder, apart from the main list's
"UnLockFile". These are the recordings the recorder keeps from being recorded over: its
manual's alarm settings have a "Lock" option ("Won't cover this alarm video"). On the card
seen so far bytes 80-87 are 0, so it has none. DVR Viewer lists them with the other
recordings (ones in both lists once), marked as locked.

## Recording list: 32 bytes per recording

| Bytes | Meaning |
|---|---|
| 0-1 | Sequence number |
| 2 | Recording type (below) |
| 3 | 1 = encrypted; the vendor player skips these |
| 4-5 | Camera bitmask (byte 4 bit n = camera n, byte 5 bit n = camera 8+n) |
| 6-11 | Start time: year-1900, month, day, hour, minute, second (recorder's clock) |
| 12-15 | Start sector (u32 LE) |
| 16-19 | End sector (u32 LE); 0 while recording (card removed mid-recording) |
| 20-27 | Vehicle / plate label |

Recording types (byte 2), as DvrPlayer labels them:

| Value | Meaning |
|---|---|
| 0, 1 | Real-time (normal) recording |
| 2 | Alarm recording: G-sensor, speed limit or motion |
| 3 | Power failure: the recording cut short when power was lost |
| 4, 5 | "Record" |
| 6 | Real-time alarm: an alarm while recording all the time. DvrPlayer labels it as real-time |
| 7 | Timed: "Record mode" isn't real-time and the hour is a "Timer" one in "Schedule" (*observed*; the settings are inferred) |

DvrPlayer's file list adds a letter to each recording's name from the low 4 bits of byte 2
(read from its code; the manual lists `_P`, `_E` and `_S`):

| Low 4 bits | Suffix |
|---|---|
| 0 | `_M` |
| 1 | none |
| 2 | `_S` |
| 3 | `_P` |
| 7 | `_T` |
| any other | `_E` |

It also adds `_Fire` when bit 4 (0x10) of byte 2 is set, and `_P` to the newest recording
(sequence number + 1 = the header's count), which a card removed while recording ends with.

*Observed* with an alarm input ("Alarm > Sensor", with "linkage", "Lock" and "Alarm" on):
when the alarm starts, the log has "Input alarm" (6) and "Start record" with category 6, the
recording in progress ends and a type-6 one begins; when the alarm ends, another "Start
record" with category 1 and a normal recording. Other than that recording and its counters
nothing in the master header changed: no second (locked) header, bytes 80-95 still 0. The
recording list's entry has nothing else in it either, and neither do its packets, compared
with the recordings before and after, except byte 45 (below), which followed the input in this test: the
alarm recording goes on for about 30 s after the input goes off ("Event REC time"). The
recorder's own Playback list names it `_E`, with no sign of a lock. So this recorder
(firmware C:V3.3) either doesn't lock the video, or decides from the type when it comes
round to recording over it; which isn't known. The same with "Lock" on and "Alarm" and
"Linkage" off, and in a timed recording (type 7), where an alarm's recording is type 6 too.
Not tried: alarm hours in "Schedule", and a card that has filled up.

When the power goes off during a type-6 recording, the recorder makes it type 3 at its next
start, and nothing in the list says it was an alarm's. Its "Start record" log entry still
does (category 6, the same time as the recording's start, give or take a second), which is
how DVR Viewer labels it. A recording that starts with the alarm already on has only that
entry, no "Input alarm".

On the first card seen, 1 and 3 were the only values: every drive (98 of 98) ends with a type-3
recording, and no type-1 recording is followed by a gap. Normal recordings are 4:48 long.

The card is a loop. The header's count covers the current pass; entries from the previous
pass follow in the same table and stay playable until their sectors are recorded over.
Observed: the previous pass's entries can outnumber the current pass's.

## Recording data: 64 KiB packets (128 sectors)

| Bytes | Meaning |
|---|---|
| 0-1 | Sequence number |
| 2-7 | Time (same encoding as above) |
| 8 | Camera index (0-based) |
| 10-11 | Audio byte count (u16 LE) |
| 35 | Frame rate |
| 64 to 65536-audio | Video: H.264 or H.265 (Annex B) elementary stream for that camera (see below) |
| last `audio` bytes | Audio: 324-byte blocks = 4-byte header + 320 bytes G.711 A-law, 8 kHz mono (40 ms) |

Packets from all cameras are interleaved. Every packet header also carries the GPS fix
(same in all cameras' packets):

| Bytes | Meaning |
|---|---|
| 12-20 | Latitude `DDMM.MMMM` (ASCII), byte 21 `N`/`S` |
| 22-31 | Longitude `DDDMM.MMMM` (ASCII), byte 32 `E`/`W` |
| 34 | Speed, km/h (checked against distance travelled between fixes) |
| 51 | Heading / 2, degrees clockwise from north |
| 52, 53, 54 | G-sensor, signed bytes (int8) |
| 36-43 | Vehicle label (as in the recording list) |
| 45 | *Observed*: 1 while alarm input 1 was on in one test, 0 in later alarms from the same input, so it depends on a setting too (perhaps the sensor's "Alarm", on only in the first) |
| 48 | *Observed*: usually 0, now and then 100; meaning unknown |

G-sensor: DvrPlayer reads bytes 52-54 as signed values and plots them as three series in
its G-sensor graph. *Observed*: byte 54 sits around +11 (gravity, so roughly 0.1 g per
step), byte 52 rises when braking and falls when accelerating (forward/back), and byte 53
rises in turns (sideways). The units are not stated where the vendor code reads them.

*Checked against the GPS* (test recordings): byte 52 follows the GPS's
forward acceleration at about 11.1 steps per g (gravity on byte 54: 11.4 steps), positive
when slowing, about 2 s ahead of the GPS speed (which lags); when it showed 0.3 g for 2 s
the GPS speed fell within a few seconds 88% of the time. Byte 53 reads far lower than the
GPS's sideways estimate (about 0.16 g where the GPS says 0.4 g or more) but is steady on
straight roads (sd 0.02 g), and reads negative in right turns. The offsets depend on how
the recorder is mounted and the road's slope: take the median while driving as zero.

*Checked again over a whole card* (about 36 hours of driving, 4-second windows against the
DVR's speed, byte 34): byte 52 reads about 1.4 times the speed's deceleration when slowing
and about half its acceleration when speeding up. Where it shows braking of 0.35-0.45 g for
2 seconds, the speed usually falls at only 0.1-0.25 g (median 0.16 g). But the DVR's speed
lags and smooths (see below), which flattens short, sharp braking, so this doesn't show
which of the two is right; the G-sensor also varies by several steps from one packet to the
next at highway speed (vibration). Both show when braking happens; how hard is uncertain.

GPS without a fix (*observed*): the DVR keeps writing the last position, unchanged, with a
speed of 0 (for minutes after starting, sometimes) and marks it valid; nothing in the header
tells it apart. With no GPS antenna connected, every packet had one fixed position (the
maker's, in China) with a speed of 0, and every tracking report had no fix.
After stopping or losing the fix it can also repeat the last speed for a
few seconds while the position stays put, then write 0. See `dvr/nofix.go`.

The speed (byte 34) lags the position badly around stops (*observed*): at brief stops at
lights it kept reading 40-63 km/h, falling by about 1 km/h a second, for 12-15 s while the
position moved under 1 m a second (the GPS had a fix, 13 satellites in the location log),
and it read low again as the vehicle pulled away. The positions are the better guide there.
 Observed streams: 1920x1080 or 1280x720 per camera, at the frame rate set
on the recorder. Sound rides in the packets of the camera whose connection it came in
through (the recorder has an independent audio input per camera, usually a camera's own
microphone); each 324-byte block's header (`00 01 a0 00`) names no channel. Observed:
sound only in camera 1's packets.

To play one camera: walk the packets from the start sector, keep those whose byte 8
matches, and start output at the first SPS (`00 00 00 01 67`).

## Export

Exports rebuild each camera's frames from the packets (splitting NAL units on start codes,
starting each recording at its first SPS and dropping the possibly cut-off last NAL unit)
and write them unchanged into a QuickTime file (`mov.go`), with the A-law audio decoded to
16-bit PCM. Each camera's file takes its own camera's sound, or, for a camera without sound
and for combined videos, the chosen camera's (`dvr/sound.go`).

## Day index: sector at header byte 28 (*observed*)

32 bytes per day with recordings: sequence number (u16 LE), date (year-1900, month, day),
the first recording's sequence number (u16 LE, byte 6), its start sector (u32 LE, byte 8)
and the vehicle label (bytes 15-30).
DvrPlayer reads the first 96 entries (3 KiB) for its list of days.

## Log: area at header byte 60

The first sector is a header (*observed*: u16 1, u16 1, u16 next write position, u16
capacity 4800, u32 first log sector, u32 last log sector); the log follows, 32 bytes per
entry, used as a loop.

| Bytes | Meaning |
|---|---|
| 0-1 | Sequence number |
| 2-7 | Time (same encoding as the recording list) |
| 8-9 | Channel (u16 LE), shown as a number by DvrPlayer |
| 10 | Message (below) |
| 11 | Category: the recording type in force (0 manual, 1 real-time, 2 alarm, 3 power failure, 4 video stream error, 5 bad block, 6 real-time alarm, 7 timed, 9 one-key alarm, 16 overspeed alarm) |
| 12-31 | Extra data; meaning unknown |

Messages (byte 10), from DvrPlayer's log view:

| # | Message | # | Message |
|---|---|---|---|
| 1 | Open device | 25 | User query |
| 2 | Start record | 26 | User info modify |
| 3 | Stop record | 27 | Recording search |
| 4 | Video loss | 28 | Playback channel |
| 5 | Intruder alarm | 29 | Clear log |
| 6 | Input alarm | 30 | Backup recording channel |
| 7 | HDD fail | 31 | Manual alarm on |
| 8 | Network module fails to run | 32 | Manual alarm off |
| 9 | System error | 33-35 | Main app upgrade starts / failed / successful |
| 10 | System reset | 36-38 | MCU upgrade starts / failed / successful |
| 11 | TAX485 OK | 39-41 | Line files upgrade starts / failed / successful |
| 12 | USB plug | 42 | ACC off |
| 13 | USB unplug | 43 | 4G power off |
| 14 | TAX485 fail | 44 | 4G start OK |
| 15 | TAX485 set time | 45 | SIM card detected |
| 16 | Video input OK | 46 | No SIM card detected |
| 17 | GPS position OK | 47 | GPS power (with text) |
| 18 | Network connect OK | | |
| 19 | Network connect fail | | |
| 20 | HDD bad reboot | | |
| 21-24 | Web login in / out, web parameters set / get | | |

*Observed* on the card: each start-up logs video loss (for any camera input with nothing connected), open
device and start record; while driving, 4G power off / 4G start OK / SIM card detected
repeat every 203 s. No stop-record entries: power is simply cut.

## H.264 and H.265 video

"Code Fmt" in the recorder's Codec menu: one setting for the whole recorder, though it is on
the same screen as the settings that are separate for each camera (resolution, frame rate,
quality, audio). A card can hold both formats, from before and after a change. The packets
are the same for both; only the video in them differs. *Observed* for H.265: Main profile, high tier, level
4.1, no B-frames; each keyframe comes after its own VPS, SPS and PPS; the SPS describes
three temporal layers, so 16 bits of layer flags follow the profile and level (a reader
that skips that gets the picture size wrong: JMuxer reads 1920x1080 as 63x16, see
`fixH265Size` in `app.js`). Keyframes are "I Interval" frames apart (50 by default), which
is as near as playback can start to a chosen moment: under 2 s at 30 fps, 10 s at 5 fps.

Byte 35 (frame rate) can differ from camera to camera: an input with no camera connected is
recorded as a blank picture at 25 while the cameras run at 30. Whether a camera's sound is
recorded is also a setting for each camera ("Audio" in the same menu), so recordings on one
card can have sound on different cameras, whatever their video format; with it on, an input
with no camera gives only faint noise.

## Queued tracking reports: area at header byte 72 (*observed*)

The DVR keeps JT/T 808 location reports for a tracking server here, whether or not it can
send them (without a SIM card they are never sent). After a header sector and one empty sector, each
512-byte sector holds one report: a u16 big-endian length, then a JT/T 808 "location
information" body (all big-endian):

| Bytes | Meaning |
|---|---|
| 0-3 | Alarm flags (JT/T 808 bits, e.g. 0x2 overspeed, 0x20 GPS antenna not connected, 0x80 power under-voltage, 0x800 camera fault) |
| 4-7 | Status flags (bit 0 ACC, bit 1 located, bit 2 south, bit 3 west) |
| 8-11 | Latitude, millionths of a degree |
| 12-15 | Longitude, millionths of a degree |
| 16-17 | Altitude, m |
| 18-19 | Speed, 0.1 km/h |
| 20-21 | Heading, degrees |
| 22-27 | Time, BCD YYMMDDhhmmss (recorder's clock) |
| 28- | Extra items: id (1 byte), length (1 byte), value |

Extra items seen: 0x01 mileage, 0x14 video alarm flags, 0x15 video signal lost (camera
bitmask), 0x16 video blocked (camera bitmask), 0x17 storage fault (bitmask), 0x25 vehicle
signals, 0x2A IO status, 0x30 mobile signal, 0x31 satellites in use.

*Observed*: every report without the located flag has 0 satellites in use, and every
located one has 3 or more, so the count shows when a fix was lost; it climbs from about 5
over the first minute or two after a fix. Reports come every few seconds to every 30 s, and
each is stored several times (same time, same content). The video packets carry no
satellite count; the viewer shows the latest report's next to the speed (`/api/sats`).

The positions match the GPS in the recordings at the same moment. They outlast the video:
on the card, about 420,000 reports covered 7.5 months while the recordings covered under 2.
