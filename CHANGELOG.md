# Changelog
## 0.1.3
New UI and icon

## 0.1.2
Fixing release issues

## 0.1.1

First version offered to the marketplace (0.1.0 was rejected in review and never published). It changes what the review asked for, and what the first run on a real server showed was missing.

- A test message, and the printers and prints it reads, run as the person who pressed the button, so a printer they cannot observe is never in the message or the answer. The events the extension follows are still its own.
- The egress declaration says everything a message can carry: the topic, priority and tags, and the title and text made from the printer name, file name, outcome, progress, time printed, filament used, start and end times, and a printer dialog's title and text, optionally with a picture. The Prusa Connect entry says what a picture request carries. A test holds both to what the extension can send.
- No file that connects out names a host. A test holds that.
- The page says what the extension decided about the last print event and why (a notification was made; the printer is muted; that message type is switched off; no topic is set; the same event twice), and every such decision is in the server log.
- A redesigned settings page: a health badge and three status tiles at the top (print events, the last print event, the last notification) that turn red when something is wrong, sections with icons, message types with the emoji ntfy will show and a live preview beside the text fields, printers as cards, and a save bar that stays in view. It works on a phone and in the dark theme.
- The page has its own sidebar icon (a printer) instead of the default puzzle piece.
- An end-to-end test runs the extension as a process, with the test playing Prusa Connect over the real wire protocol, and checks a print that starts and finishes is told about on ntfy.

## 0.1.0 (not published)

- Notifications to ntfy.sh or a self-hosted server: print started, finished, failed, cancelled, printer needs you, printer went offline.
- A settings page: server, topic, access token, a test message, per-message switch, priority (1 to 5), tags, title, text and picture, muted printers, a camera per printer, the time zone.
- Pictures (a thumbnail of the print file, or a camera snapshot) as ntfy attachments, dropped when the server will not take them.
- A Status card on the page: whether Prusa Connect delivers print events to the extension (and its error if not), when the last event arrived, and what became of the last notification. A refused test message now says why.
