/**
 * What the extension reports of itself (GET /status), and what the page says
 * about it. Kept apart from the page so that what each state says is tested.
 */

/** What became of one notification. */
export interface Outcome {
  title: string;
  /** RFC 3339, UTC. */
  at: string;
  ok: boolean;
  reason: string;
}

/** What the extension decided about one print event. */
export interface Decision {
  /** The type of the event, as Prusa Connect names it. */
  event: string;
  /** The type of message it called for, when that was worked out. */
  kind: string;
  /** The printer's name, or empty when it was not known. */
  printer: string;
  decision:
    | 'queued'
    | 'no_topic'
    | 'muted'
    | 'switched_off'
    | 'empty'
    | 'duplicate'
    | 'queue_full'
    | 'unreadable';
  /** RFC 3339, UTC. */
  at: string;
}

/** What the extension reports. Times are RFC 3339 in UTC, or empty. */
export interface Status {
  /** The release of the running extension. */
  version: string;
  /** When its process began, RFC 3339 in UTC. It changes when it restarts. */
  started_at: string;
  configured: boolean;
  listening: boolean;
  last_error: string;
  last_error_at: string;
  events: number;
  last_event_at: string;
  last_message: Outcome | null;
  last_event: Decision | null;
}

export type Tone = 'ok' | 'bad' | 'wait';

/** One line of the status: how it reads, and the text to write, by key. */
export interface Line {
  tone: Tone;
  key: string;
  params: Record<string, string>;
}

/** Every text key this file produces, so a test can hold them to the locale. */
export const STATUS_KEYS: readonly string[] = [
  'ntfy.status.events.ok',
  'ntfy.status.events.failing',
  'ntfy.status.events.starting',
  'ntfy.status.event.none',
  'ntfy.status.event.last',
  'ntfy.status.message.none',
  'ntfy.status.message.sent',
  'ntfy.status.message.failed',
  'ntfy.status.decision.queued',
  'ntfy.status.decision.no_topic',
  'ntfy.status.decision.muted',
  'ntfy.status.decision.switched_off',
  'ntfy.status.decision.empty',
  'ntfy.status.decision.duplicate',
  'ntfy.status.decision.queue_full',
  'ntfy.status.decision.unreadable',
  'ntfy.status.pill.ok',
  'ntfy.status.pill.bad',
  'ntfy.status.pill.failed',
  'ntfy.status.pill.unset',
  'ntfy.status.pill.starting',
  'ntfy.status.tile.events',
  'ntfy.status.tile.decision',
  'ntfy.status.tile.message',
  'ntfy.status.value.receiving',
  'ntfy.status.value.not_receiving',
  'ntfy.status.value.connecting',
  'ntfy.status.value.none',
  'ntfy.status.value.sent',
  'ntfy.status.value.not_sent',
  'ntfy.status.value.decision.queued',
  'ntfy.status.value.decision.no_topic',
  'ntfy.status.value.decision.muted',
  'ntfy.status.value.decision.switched_off',
  'ntfy.status.value.decision.empty',
  'ntfy.status.value.decision.duplicate',
  'ntfy.status.value.decision.queue_full',
  'ntfy.status.value.decision.unreadable',
];

/**
 * Whether Connect refused the subscription because this extension was not
 * granted permission to read events: installed without approval. It is read off
 * Connect's wording, so it is only a hint, and the error itself is always shown
 * as well.
 */
export const lacksGrant = (error: string): boolean =>
  /takes observe|may not subscribe|declares no such permission|ACCESS_DENIED/i.test(
    error,
  );

/** Whether to tell the person how to give the extension the permission. */
export const needsGrantHint = (s: Status): boolean =>
  !s.listening && s.last_error !== '' && lacksGrant(s.last_error);

/** Whether print events reach the extension. */
export const eventsLine = (s: Status): Line => {
  if (s.listening)
    return { tone: 'ok', key: 'ntfy.status.events.ok', params: {} };
  if (s.last_error !== '')
    return {
      tone: 'bad',
      key: 'ntfy.status.events.failing',
      params: { reason: s.last_error },
    };

  return { tone: 'wait', key: 'ntfy.status.events.starting', params: {} };
};

/** When a print event last arrived. `time` writes an RFC 3339 time for a person. */
export const eventLine = (s: Status, time: (iso: string) => string): Line => {
  if (s.events === 0 || s.last_event_at === '')
    return { tone: 'wait', key: 'ntfy.status.event.none', params: {} };

  return {
    tone: 'ok',
    key: 'ntfy.status.event.last',
    params: { count: String(s.events), time: time(s.last_event_at) },
  };
};

/**
 * How a decision reads. A message that went is fine, a print passed over because
 * the person said to (a muted printer, a message that is switched off, a
 * duplicate) is a note, and one passed over for a reason they would want to fix
 * (no topic, a full queue, an event that could not be read) is a problem.
 */
const DECISION_TONE: Readonly<Record<Decision['decision'], Tone>> = {
  queued: 'ok',
  no_topic: 'bad',
  muted: 'wait',
  switched_off: 'wait',
  empty: 'bad',
  duplicate: 'wait',
  queue_full: 'bad',
  unreadable: 'bad',
};

/**
 * What the extension did about the last print event it follows, and why, or
 * nothing when none has come. This is the line that tells a print that was
 * passed over for a reason from one that was never heard of.
 */
export const decisionLine = (
  s: Status,
  time: (iso: string) => string,
  kindLabel: (kind: string) => string,
): Line | null => {
  const d = s.last_event;
  if (d === null) return null;

  return {
    tone: DECISION_TONE[d.decision],
    key: `ntfy.status.decision.${d.decision}`,
    params: {
      printer: d.printer === '' ? '?' : d.printer,
      kind: d.kind === '' ? '' : kindLabel(d.kind),
      time: time(d.at),
    },
  };
};

/** What became of the last notification. */
export const messageLine = (s: Status, time: (iso: string) => string): Line => {
  const m = s.last_message;
  if (m === null)
    return { tone: 'wait', key: 'ntfy.status.message.none', params: {} };
  if (m.ok)
    return {
      tone: 'ok',
      key: 'ntfy.status.message.sent',
      params: { title: m.title, time: time(m.at) },
    };

  return {
    tone: 'bad',
    key: 'ntfy.status.message.failed',
    params: { title: m.title, time: time(m.at), reason: m.reason },
  };
};

/** A time as a person reads it, in their own zone. An unreadable one is shown as it is. */
export const readableTime = (iso: string): string => {
  const date = new Date(iso);

  return Number.isNaN(date.getTime()) ? iso : date.toLocaleString();
};

/** How the extension is doing as a whole, in one word for the top of the page. */
export interface Health {
  tone: Tone;
  key: string;
}

/**
 * The state of the extension in a word. A refused subscription outranks
 * everything, because nothing else can work until it is fixed; a topic that is
 * not set comes next, then a notification that failed, and only a subscription
 * that is open with nothing wrong is called working.
 */
export const healthOf = (s: Status): Health => {
  if (!s.listening && s.last_error !== '')
    return { tone: 'bad', key: 'ntfy.status.pill.bad' };
  if (!s.configured) return { tone: 'wait', key: 'ntfy.status.pill.unset' };
  if (s.listening && s.last_message !== null && !s.last_message.ok)
    return { tone: 'bad', key: 'ntfy.status.pill.failed' };
  if (s.listening) return { tone: 'ok', key: 'ntfy.status.pill.ok' };

  return { tone: 'wait', key: 'ntfy.status.pill.starting' };
};

/** One of the three facts the top of the page shows: a label, a value, and what lies behind it. */
export interface Tile {
  labelKey: string;
  tone: Tone;
  valueKey: string;
  /** The sentence that explains the value, when there is one. */
  detail: Line | null;
}

const NONE = 'ntfy.status.value.none';

/** The short word for whether print events arrive, by how it reads. */
const EVENTS_VALUE: Readonly<Record<Tone, string>> = {
  ok: 'ntfy.status.value.receiving',
  bad: 'ntfy.status.value.not_receiving',
  wait: 'ntfy.status.value.connecting',
};

/** The short word for what became of the last notification. */
const MESSAGE_VALUE: Readonly<Record<'ok' | 'bad', string>> = {
  ok: 'ntfy.status.value.sent',
  bad: 'ntfy.status.value.not_sent',
};

/**
 * The three tiles: whether print events arrive, what was decided about the last
 * one, and what became of the last notification. Each has a short value for a
 * glance and the full sentence behind it.
 */
export const tiles = (
  s: Status,
  time: (iso: string) => string,
  kindLabel: (kind: string) => string,
): Tile[] => {
  const events = eventsLine(s);
  const decision = decisionLine(s, time, kindLabel);
  const message = messageLine(s, time);
  const d = s.last_event;
  const m = s.last_message;

  return [
    {
      labelKey: 'ntfy.status.tile.events',
      tone: events.tone,
      valueKey: EVENTS_VALUE[events.tone],
      detail: events.tone === 'bad' ? events : eventLine(s, time),
    },
    {
      labelKey: 'ntfy.status.tile.decision',
      tone: decision?.tone ?? 'wait',
      valueKey: d === null ? NONE : `ntfy.status.value.decision.${d.decision}`,
      detail: decision,
    },
    {
      labelKey: 'ntfy.status.tile.message',
      tone: message.tone,
      valueKey: m === null ? NONE : MESSAGE_VALUE[m.ok ? 'ok' : 'bad'],
      detail: m === null ? null : message,
    },
  ];
};

/** How often the page asks again, in milliseconds. */
export const STATUS_EVERY = 5000;
