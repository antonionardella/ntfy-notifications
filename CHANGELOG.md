# Changelog

## 0.1.4

The status and the camera test only show what the person asking may see.

- The status on the page names a printer, and says what it did, only to a person who may observe that printer, which Prusa Connect confirms for that person. For anyone else the last print event and the last notification are left out. Whether the extension is working, and how many events arrived, stay, because they name no printer.
- The camera test tries only the cameras of the printers Prusa Connect lists for the person who ran it. A printer they cannot observe is not photographed and not named in the answer.
- The Status card says which version of the extension is running and since when. That shows whether a reinstall has taken effect (a running Prusa Connect reads an install only when it starts) and whether the extension keeps restarting.
- More tests: the extension is run as a process against a simulated Prusa Connect, over the real protocol, for two people at once; and it is fed thousands of malformed events to check that none can stop it.

## 0.1.3

New UI and icon.

- The settings page is redesigned. At the top a badge says how the extension is doing, and three tiles show whether print events arrive, what was decided about the last one, and what became of the last notification; they turn red when something is wrong. Each section has an icon, the message types show the emoji ntfy will display, and the preview of a message sits beside its text fields. Printers are cards, and a save bar stays in view. It works on a phone and in the dark theme.
- The page has its own sidebar icon, a printer, instead of the default puzzle piece.

## 0.1.2

Fixing release issues.

- A release now fails early, with a plain message, when its tag, `module.yaml`, `main.go` and this changelog do not all give the same version. The marketplace reads the version from the commit the tag points at, so a release made before the version bump was pushed published the old one again.
- `scripts/release.sh` creates the release from the commit that has the version bump. It refuses when the version differs between `module.yaml` and `main.go`, the changelog has no section for it, changes are uncommitted or unpushed, or the tag already exists.
- The README says how to find out which commit a tag is on, and how to redo a release whose tag is on the wrong one.

## 0.1.1

The first version on the marketplace. (0.1.0 was rejected in review and never published.)

- Notifications to ntfy.sh or a server of your own when a print starts, finishes, fails or is cancelled, when a printer needs you, and when a printer goes offline during a print. Cancelled is off by default.
- A settings page: server address, topic and access token; a test message; a switch, priority (1 to 5), tags, title and text for each type of message, with a live preview; muted printers; the time zone.
- Pictures with a message, a thumbnail of the print file or a camera snapshot, sent to ntfy as attachments. A server that will not take attachments still gets the message, without the picture.
- A Status card that says whether Prusa Connect delivers print events to the extension, and the error if not; what the extension decided about the last event and why (a message was made, the printer is muted, that type of message is off, no topic is set); and what became of the last notification. A refused test message says why, and the same decisions are written to the server log.
- Changes asked for in review: a test message, and the printers and prints it reads, run as the person who pressed the button; the declaration of what is sent over the network lists everything a message can carry; no file that makes a connection names a host; the release workflow checks that the module belongs to the account publishing it.
