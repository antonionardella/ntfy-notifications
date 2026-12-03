import { describe, expect, it } from 'vitest';

import {
  STATUS_KEYS,
  decisionLine,
  eventLine,
  eventsLine,
  lacksGrant,
  messageLine,
  needsGrantHint,
  readableTime,
  type Status,
} from './status';

const status = (over: Partial<Status> = {}): Status => ({
  configured: true,
  listening: false,
  last_error: '',
  last_error_at: '',
  events: 0,
  last_event_at: '',
  last_message: null,
  last_event: null,
  ...over,
});

const time = (iso: string): string => `@${iso}`;

// The refusal Prusa Connect gives an extension that was installed without
// approval, as its documentation shows it.
const REFUSAL =
  'bus.subscribe: busapi: the instance may not subscribe as that: sink:ntfy-notifications takes observe, and the instance declares no such permission for its own work';

describe('whether print events reach the extension', () => {
  it('is fine while a subscription is open', () => {
    expect(eventsLine(status({ listening: true }))).toEqual({
      tone: 'ok',
      key: 'ntfy.status.events.ok',
      params: {},
    });
  });

  it('says why when Connect refused the subscription', () => {
    const line = eventsLine(status({ last_error: REFUSAL }));
    expect(line.tone).toBe('bad');
    expect(line.key).toBe('ntfy.status.events.failing');
    expect(line.params.reason).toBe(REFUSAL);
  });

  it('is not an alarm while it is still connecting', () => {
    expect(eventsLine(status()).tone).toBe('wait');
  });

  it('is fine again once it listens, whatever failed before', () => {
    expect(
      eventsLine(status({ listening: true, last_error: REFUSAL })).tone,
    ).toBe('ok');
  });
});

describe('the hint about the permission', () => {
  it('recognises the refusal of an extension that was not approved', () => {
    expect(lacksGrant(REFUSAL)).toBe(true);
    expect(lacksGrant('core.auth/ACCESS_DENIED')).toBe(true);
    expect(lacksGrant('the connection was reset')).toBe(false);
    expect(lacksGrant('')).toBe(false);
  });

  it('is shown for that refusal and for nothing else', () => {
    expect(needsGrantHint(status({ last_error: REFUSAL }))).toBe(true);
    expect(needsGrantHint(status({ last_error: 'connection reset' }))).toBe(
      false,
    );
    expect(needsGrantHint(status())).toBe(false);
  });

  it('goes away once the extension listens', () => {
    expect(
      needsGrantHint(status({ listening: true, last_error: REFUSAL })),
    ).toBe(false);
  });
});

describe('the last print event', () => {
  it('says none has arrived, which is normal before a print', () => {
    expect(eventLine(status(), time)).toEqual({
      tone: 'wait',
      key: 'ntfy.status.event.none',
      params: {},
    });
  });

  it('says how many arrived and when the last did', () => {
    const line = eventLine(
      status({ events: 7, last_event_at: '2026-11-29T12:00:00Z' }),
      time,
    );
    expect(line.tone).toBe('ok');
    expect(line.params).toEqual({ count: '7', time: '@2026-11-29T12:00:00Z' });
  });
});

describe('the last notification', () => {
  it('says none was sent yet', () => {
    expect(messageLine(status(), time).key).toBe('ntfy.status.message.none');
  });

  it('says one was sent, and when', () => {
    const line = messageLine(
      status({
        last_message: {
          title: 'Core One: print finished',
          at: '2026-11-29T12:00:00Z',
          ok: true,
          reason: '',
        },
      }),
      time,
    );
    expect(line.tone).toBe('ok');
    expect(line.params.title).toBe('Core One: print finished');
  });

  it('says one was not, and why ntfy did not take it', () => {
    const line = messageLine(
      status({
        last_message: {
          title: 'Core One: print failed',
          at: '2026-11-29T12:00:00Z',
          ok: false,
          reason: 'ntfy does not accept the access token (HTTP 401)',
        },
      }),
      time,
    );
    expect(line.tone).toBe('bad');
    expect(line.key).toBe('ntfy.status.message.failed');
    expect(line.params.reason).toContain('HTTP 401');
  });
});

describe('what was decided about the last print event', () => {
  const label = (kind: string): string => `<${kind}>`;
  const decided = (
    decision: NonNullable<Status['last_event']>['decision'],
    over: Partial<NonNullable<Status['last_event']>> = {},
  ): Status =>
    status({
      last_event: {
        event: 'device.job.started',
        kind: 'started',
        printer: 'Core One',
        decision,
        at: '2026-11-29T12:00:00Z',
        ...over,
      },
    });

  it('is nothing before a print event has come', () => {
    expect(decisionLine(status(), time, label)).toBeNull();
  });

  it('says a message was made, naming the printer and the kind of message', () => {
    const line = decisionLine(decided('queued'), time, label);
    expect(line).toEqual({
      tone: 'ok',
      key: 'ntfy.status.decision.queued',
      params: {
        printer: 'Core One',
        kind: '<started>',
        time: '@2026-11-29T12:00:00Z',
      },
    });
  });

  it('tells a print passed over on purpose from one passed over by a fault', () => {
    for (const on_purpose of ['muted', 'switched_off', 'duplicate'] as const)
      expect(decisionLine(decided(on_purpose), time, label)?.tone).toBe('wait');
    for (const fault of [
      'no_topic',
      'empty',
      'queue_full',
      'unreadable',
    ] as const)
      expect(decisionLine(decided(fault), time, label)?.tone).toBe('bad');
  });

  it('does not invent a kind or a printer it was not told', () => {
    const line = decisionLine(
      decided('no_topic', { kind: '', printer: '' }),
      time,
      label,
    );
    expect(line?.params.kind).toBe('');
    expect(line?.params.printer).toBe('?');
  });

  it('has a text for every decision the extension can make', () => {
    for (const code of [
      'queued',
      'no_topic',
      'muted',
      'switched_off',
      'empty',
      'duplicate',
      'queue_full',
      'unreadable',
    ] as const)
      expect(STATUS_KEYS).toContain(
        decisionLine(decided(code), time, label)?.key,
      );
  });
});

describe('every text the status can show', () => {
  it('is a key this file lists, so the locale can be held to it', () => {
    const lines = [
      eventsLine(status({ listening: true })),
      eventsLine(status({ last_error: 'x' })),
      eventsLine(status()),
      eventLine(status(), time),
      eventLine(status({ events: 1, last_event_at: 'x' }), time),
      messageLine(status(), time),
      messageLine(
        status({ last_message: { title: 't', at: 'a', ok: true, reason: '' } }),
        time,
      ),
      messageLine(
        status({
          last_message: { title: 't', at: 'a', ok: false, reason: 'r' },
        }),
        time,
      ),
    ];
    for (const line of lines) expect(STATUS_KEYS, line.key).toContain(line.key);
    // The decisions have their own test: these are the lines of the other three.
    expect(new Set(lines.map((l) => l.key)).size).toBe(
      STATUS_KEYS.filter((k) => !k.startsWith('ntfy.status.decision.')).length,
    );
  });
});

describe('a time for a person', () => {
  it('is written in their own zone, and an unreadable one is left as it is', () => {
    expect(readableTime('2026-11-29T12:00:00Z')).not.toBe(
      '2026-11-29T12:00:00Z',
    );
    expect(readableTime('not a time')).toBe('not a time');
  });
});
