# Design notes

This extension keeps the shape of its model, pushover-notifications: a follower
turns the host's print events into messages, an outbox with bounded retries
sends them, and the settings page is a Svelte bundle over a typed client. What
differs is the sender, and what that changes.

## Sending

- **Text is JSON, posted to the server root.** `POST <server>/` with
  `{"topic","title","message","priority","tags"}`. ntfy takes titles from HTTP
  headers too, but a non-ASCII header needs RFC 2047 encoding and a body needs
  none, so accents, emoji and new lines arrive as written.
- **A picture is a `PUT` to the topic.** The body of that request is the file, so
  the text goes in the query string (`title`, `message`, `priority`, `tags`,
  `filename`). A server that has attachments off, or a file it finds too large,
  answers 400, 413 or 507; the message is then sent again without the picture.
  A 401, 403, 404, 429 or 5xx is not about the picture, so it is not retried
  without it.
- **No redirects are followed.** The token is in the request.
- **The answer decides the retry.** 429 and 5xx and a network error are temporary
  and go back to the outbox; everything else is permanent, and the reason shown
  to the person never contains the token. It says which host it tried, and it
  reaches the page in the message of the refusal, not only in a field next to it.

## Settings

- The **topic is a plain setting**, shown on the page as written. On a public
  server it is the access control, but the person who sets it has to be able to
  read it back, and subscribe to it.
- **Signing in is by access token only** (`Bearer`). ntfy also takes a user name
  and password, which this extension does not offer: one way is less to get
  wrong, and a token can be made for any account (`ntfy token add`). The token
  is a secret, which the host masks.
- **A stored secret can be removed.** The host keeps a secret it is sent, even an
  empty one, so the page removes one by leaving its key out of the saved config.
- **Ports are a list the operator's server must be on** (80, 443, 2586, 8080,
  8443). `module.yaml`, `settings.go` and `ui/src/form.ts` carry the same list,
  and tests hold the three together. To allow another, change all three.
- **Priority 1 to 5, and tags in place of a sound.** ntfy has no sound to choose;
  a tag that is an emoji short code is shown as that emoji, anything else as a
  label.

## Left out on purpose

- The Tasmota Plugs integration (`{energy}`, `{cost}`) of the Pushover module. It
  is a call into another author's extension; this one has no dependency on one.
- ntfy's `click`, `actions`, `icon`, `delay` and `email`. Nothing a print needs.
