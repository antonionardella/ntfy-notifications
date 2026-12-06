import { describe, expect, it } from 'vitest';

import {
  STATUS_KEYS,
  decisionLine,
  eventLine,
  eventsLine,
  healthOf,
  lacksGrant,
  messageLine,
  needsGrantHint,
  readableTime,
  tiles,
  type Status,
} from './status';

const status = (over: Partial<Status> = {}): Status => ({
  version: '0.1.1',
  started_at: '2026-11-29T11:00:00Z',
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

const label = (kind: string): string => `<${kind}>`;
const DECISIONS = [
  'queued',
  'no_topic',
  'muted',
  'switched_off',
  'empty',
  'duplicate',
  'queue_full',
  'unreadable',
] as const;
const decidedStatus = (
  decision: (typeof DECISIONS)[number],
  over: Partial<Status> = {},
): Status =>
  status({
    last_event: {
      event: 'device.job.started',
      kind: 'started',
      printer: 'Core One',
      decision,
      at: '2026-11-29T12:00:00Z',
    },
    ...over,
  });
const message = (ok: boolean): Status['last_message'] => ({
  title: 't',
  at: '2026-11-29T12:00:00Z',
  ok,
  reason: ok ? '' : 'r',
});

describe('how the extension is doing as a whole', () => {
  it('is working only when a subscription is open and nothing is wrong', () => {
    expect(healthOf(status({ listening: true }))).toEqual({
      tone: 'ok',
      key: 'ntfy.status.pill.ok',
    });
  });

  it('is not working while Connect refuses the events, whatever else is true', () => {
    expect(healthOf(status({ last_error: REFUSAL })).key).toBe(
      'ntfy.status.pill.bad',
    );
    // Even with no topic yet: the refusal is what stops everything next.
    expect(
      healthOf(status({ configured: false, last_error: REFUSAL })).tone,
    ).toBe('bad');
  });

  it('says it is not set up before anything else that is only a wait', () => {
    expect(healthOf(status({ configured: false, listening: true })).key).toBe(
      'ntfy.status.pill.unset',
    );
  });

  it('is not working when the last notification failed', () => {
    expect(
      healthOf(status({ listening: true, last_message: message(false) })),
    ).toEqual({ tone: 'bad', key: 'ntfy.status.pill.failed' });
    expect(
      healthOf(status({ listening: true, last_message: message(true) })).tone,
    ).toBe('ok');
  });

  it('is only connecting before a subscription is open', () => {
    expect(healthOf(status())).toEqual({
      tone: 'wait',
      key: 'ntfy.status.pill.starting',
    });
  });
});

describe('the three tiles', () => {
  it('are always the same three, in the same order', () => {
    expect(tiles(status(), time, label).map((t) => t.labelKey)).toEqual([
      'ntfy.status.tile.events',
      'ntfy.status.tile.decision',
      'ntfy.status.tile.message',
    ]);
  });

  it('say nothing has happened before anything has', () => {
    const [events, decision, last] = tiles(status(), time, label);
    expect(events?.valueKey).toBe('ntfy.status.value.connecting');
    expect(decision).toMatchObject({
      tone: 'wait',
      valueKey: 'ntfy.status.value.none',
      detail: null,
    });
    expect(last).toMatchObject({
      tone: 'wait',
      valueKey: 'ntfy.status.value.none',
      detail: null,
    });
  });

  it('say events are arriving, with the count behind it', () => {
    const [events] = tiles(
      status({
        listening: true,
        events: 3,
        last_event_at: '2026-11-29T12:00:00Z',
      }),
      time,
      label,
    );
    expect(events).toMatchObject({
      tone: 'ok',
      valueKey: 'ntfy.status.value.receiving',
    });
    expect(events?.detail?.params.count).toBe('3');
  });

  it('put the host’s error behind a refused subscription', () => {
    const [events] = tiles(status({ last_error: REFUSAL }), time, label);
    expect(events).toMatchObject({
      tone: 'bad',
      valueKey: 'ntfy.status.value.not_receiving',
    });
    expect(events?.detail?.params.reason).toBe(REFUSAL);
  });

  it('say a notification went, or did not and why', () => {
    const sent = tiles(status({ last_message: message(true) }), time, label)[2];
    expect(sent).toMatchObject({
      tone: 'ok',
      valueKey: 'ntfy.status.value.sent',
    });

    const failed = tiles(
      status({ last_message: message(false) }),
      time,
      label,
    )[2];
    expect(failed).toMatchObject({
      tone: 'bad',
      valueKey: 'ntfy.status.value.not_sent',
    });
    expect(failed?.detail?.params.reason).toBe('r');
  });

  it('give every decision a short word of its own', () => {
    for (const code of DECISIONS) {
      const tile = tiles(decidedStatus(code), time, label)[1];
      expect(tile?.valueKey).toBe(`ntfy.status.value.decision.${code}`);
      expect(STATUS_KEYS).toContain(tile?.valueKey);
    }
  });
});

describe('every text the status can show', () => {
  it('is exactly the keys this file lists: none is missing and none is dead', () => {
    const produced = new Set<string>();
    const note = (line: { key: string } | null): void => {
      if (line) produced.add(line.key);
    };

    const states: Status[] = [
      status(),
      status({ configured: false }),
      status({ listening: true, events: 1, last_event_at: 'x' }),
      status({ last_error: REFUSAL }),
      status({ listening: true, last_message: message(true) }),
      status({ listening: true, last_message: message(false) }),
      ...DECISIONS.map((d) => decidedStatus(d)),
    ];

    for (const s of states) {
      note(eventsLine(s));
      note(eventLine(s, time));
      note(decisionLine(s, time, label));
      note(messageLine(s, time));
      note(healthOf(s));

      for (const tile of tiles(s, time, label)) {
        produced.add(tile.labelKey);
        produced.add(tile.valueKey);
        note(tile.detail);
      }
    }

    expect([...produced].sort()).toEqual([...STATUS_KEYS].sort());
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
