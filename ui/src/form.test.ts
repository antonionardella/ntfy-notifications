import { readFileSync } from 'node:fs';

import { describe, expect, it } from 'vitest';

import {
  DEFAULT_RULES,
  CONNECT_PORTS,
  DEFAULT_SERVER,
  KINDS,
  LEGACY_KEYS,
  MARKER,
  NTFY_PORTS,
  TAGS_FOR,
  accountDirty,
  dirty,
  fill,
  fromConfig,
  preview,
  previewTags,
  problems,
  readForm,
  kindTestOutcome,
  removedKeys,
  tagList,
  templateProblem,
  toSettings,
  type Form,
  type Saved,
} from './form';

const repo = (name: string): string =>
  readFileSync(new URL(`../../${name}`, import.meta.url), 'utf8');

// The defaults the manifest declares, read the way the host reads them.
const manifestDefaults = (): Map<string, string> => {
  const found = new Map<string, string>();
  const pattern =
    /- key: (\S+)\n {4}type: \S+\n {4}default: ("(?:[^"\\]|\\.)*")/g;
  for (const match of repo('module.yaml').matchAll(pattern)) {
    found.set(match[1] ?? '', JSON.parse(match[2] ?? '""') as string);
  }

  return found;
};

// Everything that could be stored, so a test starts from a form that writes
// every key. A test that wants one missing says so.
const saved = (over: Partial<Saved> = {}): Saved => ({
  hasToken: false,
  hasConnectToken: false,
  ...over,
});

const nothing = (): Saved => saved();

const base = (): Form => fromConfig({});

describe('the defaults', () => {
  it('are the defaults the manifest declares', () => {
    const declared = manifestDefaults();
    for (const kind of KINDS) {
      const rule = DEFAULT_RULES[kind];
      expect(declared.get(`notify_${kind}`), kind).toBe(String(rule.on));
      expect(declared.get(`priority_${kind}`), kind).toBe(
        String(rule.priority),
      );
      expect(declared.get(`title_${kind}`), kind).toBe(rule.title);
      expect(declared.get(`body_${kind}`), kind).toBe(rule.body);
      expect(declared.get(`image_${kind}`), kind).toBe(rule.image);
      expect(declared.get(`tags_${kind}`), kind).toBe(rule.tags);
    }
  });

  it('are the server the manifest declares', () => {
    expect(manifestDefaults().get('ntfy_url')).toBe(DEFAULT_SERVER);
  });

  it('offer, for each message type, the tags the module accepts', () => {
    const source = repo('template.go');
    const block =
      /var tagsFor = map\[string\]\[\]string\{([\s\S]*?)\n\}/.exec(
        source,
      )?.[1] ?? '';
    const inGo = new Map<string, string[]>();
    for (const line of block.matchAll(/"(\w+)":\s+\{([^}]*)\}/g)) {
      inGo.set(
        line[1] ?? '',
        [...(line[2] ?? '').matchAll(/"(\w+)"/g)].map((m) => m[1] ?? ''),
      );
    }

    expect(inGo.size).toBe(KINDS.length);
    for (const kind of KINDS) {
      expect([...TAGS_FOR[kind]], kind).toEqual(inGo.get(kind));
    }
  });
});

describe('reading what the host holds', () => {
  it('falls back to the defaults for a key that is not there', () => {
    const form = base();
    expect(form.rules.finished).toEqual(DEFAULT_RULES.finished);
    expect(form.muted).toEqual([]);
    expect(form.cameras).toEqual({});
  });

  it('reads the keys the host sends', () => {
    const form = fromConfig({
      notify_started: 'false',
      priority_failed: '5',
      tags_finished: 'tada,printer',
      ntfy_url: 'https://ntfy.example.com:8443',
      title_attention: 'T {printer}',
      body_lost: 'B',
      image_finished: 'camera',
      muted_printers: ' A , B ,,',
      connect_url: 'http://127.0.0.1:8080',
      cameras: JSON.stringify({ 'SER-A': 'bench-top', 'SER-B': 'mk4s' }),
    });

    expect(form.rules.started.on).toBe(false);
    expect(form.rules.failed.priority).toBe(5);
    expect(form.rules.finished.tags).toBe('tada,printer');
    expect(form.rules.finished.image).toBe('camera');
    expect(form.server).toBe('https://ntfy.example.com:8443');
    expect(form.rules.attention.title).toBe('T {printer}');
    expect(form.rules.lost.body).toBe('B');
    expect(form.muted).toEqual(['A', 'B']);
    expect(form.connectUrl).toBe('http://127.0.0.1:8080');
    expect(form.cameras).toEqual({ 'SER-A': 'bench-top', 'SER-B': 'mk4s' });
  });

  it('keeps a value it cannot read at its default instead of failing', () => {
    const form = fromConfig({ priority_failed: 'high', image_started: 'gif' });
    expect(fromConfig({ priority_failed: '0' }).rules.failed.priority).toBe(
      DEFAULT_RULES.failed.priority,
    );
    expect(fromConfig({ priority_failed: '6' }).rules.failed.priority).toBe(
      DEFAULT_RULES.failed.priority,
    );
    expect(fromConfig({ priority_failed: '-1' }).rules.failed.priority).toBe(
      DEFAULT_RULES.failed.priority,
    );
    expect(form.rules.failed.priority).toBe(DEFAULT_RULES.failed.priority);
    expect(form.rules.started.image).toBe('none');
  });

  it('knows which credentials are stored, by the marker the host returns', () => {
    const config = { ntfy_token: MARKER, connect_token: '' };
    expect(fromConfig(config).saved).toEqual({
      hasToken: true,
      hasConnectToken: false,
    });
  });

  it('shows the topic as it is stored, because a topic is no secret', () => {
    expect(fromConfig({ ntfy_topic: 'my-alerts_1' }).topic).toBe('my-alerts_1');
    expect(fromConfig({}).topic).toBe('');
  });
});

describe('writing what the host should hold', () => {
  it('writes every key, so a key that was cleared is cleared', () => {
    const out = toSettings(
      base(),
      saved({ hasToken: true, hasConnectToken: true }),
    );
    for (const key of manifestDefaults().keys()) {
      expect(out, key).toHaveProperty(key);
    }
  });

  it('sends the marker for a credential that was not touched, and the value for one that was', () => {
    const stored = saved({ hasToken: true });
    const untouched = toSettings(base(), stored);
    expect(untouched.ntfy_token).toBe(MARKER);

    const typed = { ...base(), topic: 'my_topic', token: 'tk_abc123' };
    const out = toSettings(typed, stored);
    expect(out.ntfy_topic).toBe('my_topic');
    expect(out.ntfy_token).toBe('tk_abc123');
  });

  it('writes the topic as it is, never as the marker, and trimmed', () => {
    expect(
      toSettings({ ...base(), topic: ' my_topic ' }, saved()).ntfy_topic,
    ).toBe('my_topic');
    expect(toSettings(base(), nothing()).ntfy_topic).toBe('');
    expect(Object.values(toSettings(base(), nothing()))).not.toContain(MARKER);
  });

  it('writes no key at all for a secret that has no value', () => {
    // An empty string is stored as a credential and reads back as the marker,
    // and the marker is refused for one that has nothing to keep.
    const out = toSettings(base(), nothing());
    expect(out).not.toHaveProperty('ntfy_token');
    expect(out).not.toHaveProperty('connect_token');
  });

  it('writes no setting this extension does not have', () => {
    const out = toSettings(base(), saved({ hasToken: true }));
    expect(out).not.toHaveProperty('ntfy_user');
    expect(out).not.toHaveProperty('ntfy_password');
    for (const key of Object.keys(out)) {
      expect(manifestDefaults().has(key), key).toBe(true);
    }
  });

  it('writes the default server when none is written, and no trailing slash', () => {
    expect(toSettings({ ...base(), server: '  ' }, saved()).ntfy_url).toBe(
      DEFAULT_SERVER,
    );
    expect(
      toSettings({ ...base(), server: 'http://ntfy.lan:2586//' }, saved())
        .ntfy_url,
    ).toBe('http://ntfy.lan:2586');
  });

  it('trims a token', () => {
    const out = toSettings({ ...base(), token: ' tk_1 ' }, nothing());
    expect(out.ntfy_token).toBe('tk_1');
  });

  it('names the settings of an earlier version, so a save can take them out', () => {
    expect([...LEGACY_KEYS].sort()).toEqual(['ntfy_password', 'ntfy_user']);
    for (const key of LEGACY_KEYS) {
      expect(manifestDefaults().has(key), key).toBe(false);
    }
  });

  it('writes booleans and numbers as text, and every camera into one setting in serial order', () => {
    const form = base();
    form.rules.started.on = false;
    form.rules.failed.priority = 5;
    form.cameras = { 'SER-B': 'cam b', 'SER-A': 'cam a' };

    const out = toSettings(form, saved());
    expect(out.notify_started).toBe('false');
    expect(out.priority_failed).toBe('5');
    expect(out.cameras).toBe('{"SER-A":"cam a","SER-B":"cam b"}');
    expect(Object.keys(out).filter((k) => k.startsWith('camera'))).toEqual([
      'cameras',
    ]);
  });

  it('writes no cameras as an empty setting', () => {
    expect(toSettings(base(), saved()).cameras).toBe('');
  });

  it('writes the muted serials as one list', () => {
    const form = base();
    form.muted = ['A', 'B'];
    expect(toSettings(form, saved()).muted_printers).toBe('A,B');
  });

  it('round-trips through what the host would send back', () => {
    const form = base();
    form.rules.finished.title = 'Done {file}';
    form.rules.finished.image = 'thumbnail';
    form.rules.failed.tags = 'x,rotating_light';
    form.rules.started.tags = '';
    form.server = 'http://ntfy.lan:2586';
    form.muted = ['X'];
    form.cameras = { 'SER-A': 'bench-top' };
    form.connectUrl = 'http://127.0.0.1:8080';

    const back = fromConfig(toSettings(form, saved()));
    expect(back.rules).toEqual(form.rules);
    expect(back.server).toBe(form.server);
    expect(back.muted).toEqual(form.muted);
    expect(back.cameras).toEqual(form.cameras);
    expect(back.connectUrl).toBe(form.connectUrl);
  });

  it('has no limit on the printers that have a camera', () => {
    const form = base();
    form.cameras = Object.fromEntries(
      Array.from({ length: 40 }, (_, i) => [`S${String(i)}`, `c${String(i)}`]),
    );
    expect(problems(form, saved()).cameras).toBeUndefined();
    expect(
      Object.keys(fromConfig(toSettings(form, saved())).cameras),
    ).toHaveLength(40);
  });

  it('opens on a cameras setting that is not what the page writes', () => {
    for (const text of [
      'SER-A=cam',
      '[1]',
      '{"A":5}',
      '{"":"x"}',
      'null',
      '',
    ]) {
      expect(fromConfig({ cameras: text }).cameras).toEqual({});
    }
  });
});

describe('a template', () => {
  it('accepts the tags of its message type', () => {
    expect(templateProblem('finished', '{file} {ended}')).toBeUndefined();
    expect(templateProblem('attention', '{dialog_text}')).toBeUndefined();
  });

  it('refuses a tag of another type, a stray brace and an empty title', () => {
    expect(templateProblem('started', '{energy}')).toContain('{energy}');
    expect(templateProblem('lost', '{dialog_text}')).toContain('{dialog_text}');
    expect(templateProblem('started', '{file} {')).toBeDefined();
    expect(templateProblem('started', '{File}')).toBeDefined();
  });

  // The power tags belonged to another extension's integration, which this one
  // does not have, so they are tags of no message.
  it('refuses a power tag, which this extension has no value for', () => {
    expect(templateProblem('finished', '{energy}')).toContain('{energy}');
    expect(templateProblem('failed', 'x {cost}')).toContain('{cost}');
    expect(
      templateProblem('finished', DEFAULT_RULES.finished.body, 'body'),
    ).toBeUndefined();
  });

  it('is held to the lengths the module holds it to', () => {
    expect(
      templateProblem('started', 'a'.repeat(250), 'title'),
    ).toBeUndefined();
    expect(templateProblem('started', 'a'.repeat(251), 'title')).toBeDefined();
    expect(
      templateProblem('started', 'a'.repeat(1024), 'body'),
    ).toBeUndefined();
    expect(templateProblem('started', 'a'.repeat(1025), 'body')).toBeDefined();
    expect(templateProblem('started', '  ', 'title')).toBeDefined();
  });
});

describe('the preview', () => {
  it('fills the tags with sample values', () => {
    const view = preview('finished', DEFAULT_RULES.finished);
    expect(view.title).toBe('Core One: print finished');
    expect(view.body).toBe(
      'benchy.bgcode\nPrinted for 1h 23m\n4.2 m of filament',
    );
  });

  it('leaves a line out when a tag has no value, as the module does', () => {
    expect(
      fill('{file}\n{nope} x\n\n  {printer}  ', { file: 'a', printer: 'B' }),
    ).toBe('a\nB');
  });

  it('shows the tags as ntfy does: emoji first, anything else as words', () => {
    expect(previewTags('white_check_mark,printer')).toEqual({
      emoji: '✅ 🖨️',
      words: [],
    });
    expect(previewTags(' tada , my-label ,, ')).toEqual({
      emoji: '🎉',
      words: ['my-label'],
    });
    expect(previewTags('')).toEqual({ emoji: '', words: [] });
  });
});

describe('what is wrong with the form', () => {
  const ok = (form: Form = base(), s: Saved = saved()) => problems(form, s);

  it('is nothing for the defaults', () => {
    expect(ok()).toEqual({});
  });

  it('wants the topic to be a topic name, and a topic is not required', () => {
    expect(
      ok({ ...base(), topic: 'printer_alerts-7f3a' }).topic,
    ).toBeUndefined();
    expect(ok({ ...base(), topic: ' padded ' }).topic).toBeUndefined();
    expect(ok(base()).topic).toBeUndefined();
    for (const topic of ['my topic', 'a/b', 'a'.repeat(65), 'ü', 'a?b']) {
      expect(ok({ ...base(), topic }).topic, topic).toBeDefined();
    }
  });

  it('refuses a token with a space in it, as when "Bearer " was pasted along', () => {
    expect(ok({ ...base(), token: 'Bearer tk_abc' }).token).toBeDefined();
    expect(ok({ ...base(), token: 'tk_abc' }).token).toBeUndefined();
  });

  it('has no sign-in rule but the token being one word', () => {
    expect(ok({ ...base(), token: 'tk_abc' }, nothing()).token).toBeUndefined();
    expect(Object.keys(ok({ ...base(), token: 'tk_abc' }, nothing()))).toEqual(
      [],
    );
  });

  it('refuses a tag that is not one, and too many', () => {
    for (const tags of [
      'white check',
      'x!',
      'a'.repeat(33),
      'a,b,c,d,e,f,g,h,i',
    ]) {
      const form = base();
      form.rules.failed.tags = tags;
      expect(ok(form)['tags.failed'], tags).toBeDefined();
    }
    const form = base();
    form.rules.failed.tags = '';
    expect(ok(form)['tags.failed']).toBeUndefined();
  });

  it('wants a picture to have an address and a token for Connect', () => {
    const form = base();
    form.rules.finished.image = 'camera';
    expect(ok(form).connect).toBeDefined();

    form.connectUrl = 'http://127.0.0.1:8080';
    expect(ok(form).connect).toBeDefined();

    expect(ok(form, saved({ hasConnectToken: true })).connect).toBeUndefined();
    expect(ok({ ...form, connectToken: 'tok' }).connect).toBeUndefined();
  });

  it('needs no address for a picture on a message that is switched off', () => {
    const form = base();
    form.rules.cancelled.image = 'camera';
    expect(ok(form).connect).toBeUndefined();
  });

  it('refuses an address that is not one', () => {
    for (const url of [
      'ftp://x',
      'http://',
      'http://u:p@h',
      'http://h/?q=1',
      'h',
    ]) {
      expect(ok({ ...base(), connectUrl: url }).connectUrl, url).toBeDefined();
    }
    expect(
      ok({ ...base(), connectUrl: 'https://connect.lan:8443/' }).connectUrl,
    ).toBeUndefined();
  });

  it('reports each template problem under its message type', () => {
    const form = base();
    form.rules.started.title = '{dialog_text}';
    form.rules.failed.body = '{';
    const found = ok(form);
    expect(found['title.started']).toBeDefined();
    expect(found['body.failed']).toBeDefined();
    expect(found['title.finished']).toBeUndefined();
  });
});

describe('unsaved changes', () => {
  it('are noticed in any part of the form', () => {
    const start = base();
    expect(dirty(start, structuredClone(start))).toBe(false);

    const edits: ((f: Form) => void)[] = [
      (f) => (f.server = 'http://ntfy.lan'),
      (f) => (f.topic = 'x'),
      (f) => (f.token = 'x'),
      (f) => (f.clear.token = true),
      (f) => (f.rules.started.tags = 'x'),
      (f) => (f.rules.started.priority = 5),
      (f) => (f.connectToken = 'x'),
      (f) => (f.connectUrl = 'http://h'),
      (f) => (f.rules.started.on = false),
      (f) => (f.rules.started.title = 'x'),
      (f) => (f.muted = ['A']),
      (f) => (f.cameras = { A: 'c' }),
    ];
    for (const edit of edits) {
      const changed = structuredClone(start);
      edit(changed);
      expect(dirty(changed, start)).toBe(true);
    }
  });

  it('do not count the order muted printers were ticked in', () => {
    const a = { ...base(), muted: ['A', 'B'] };
    const b = { ...base(), muted: ['B', 'A'] };
    expect(dirty(a, b)).toBe(false);
  });
});

describe('values the host returns typed', () => {
  it('are read as the text they stand for, so a hand-written config is not shown as defaults', () => {
    const form = fromConfig({
      notify_started: false,
      notify_cancelled: true,
      priority_failed: 5,
      priority_started: 1,
      cameras: JSON.stringify({ A: 'bench-top' }),
    });

    expect(form.rules.started.on).toBe(false);
    expect(form.rules.cancelled.on).toBe(true);
    expect(form.rules.failed.priority).toBe(5);
    expect(form.rules.started.priority).toBe(1);
    expect(form.cameras).toEqual({ A: 'bench-top' });
  });

  it('leave an object or a list at the default', () => {
    expect(fromConfig({ notify_started: [true] }).rules.started.on).toBe(
      DEFAULT_RULES.started.on,
    );
  });
});

describe('the time zone', () => {
  it('is read, written and compared', () => {
    const form = fromConfig({ timezone: 'Asia/Tokyo' });
    expect(form.timezone).toBe('Asia/Tokyo');
    expect(toSettings(form, saved()).timezone).toBe('Asia/Tokyo');
    expect(toSettings(base(), saved()).timezone).toBe('');
    expect(
      toSettings({ ...base(), timezone: 'america/new_york' }, saved()).timezone,
    ).toBe('America/New_York');
    expect(dirty({ ...form, timezone: 'Europe/Berlin' }, form)).toBe(true);
  });

  it('must be a zone the module can load', () => {
    const ok = (timezone: string) =>
      problems({ ...base(), timezone }, saved()).timezone;

    expect(ok('')).toBeUndefined();
    expect(ok('America/New_York')).toBeUndefined();
    expect(ok('UTC')).toBeUndefined();
    expect(ok('Mars/Base')).toBeDefined();
    expect(ok('new york')).toBeDefined();
  });
});

describe('the addresses and the ports the manifest allows', () => {
  const listed = (option: string): number[] => {
    const match = new RegExp(
      `- option: ${option}\\n\\s+ports: \\[([^\\]]*)\\]`,
    ).exec(repo('module.yaml'));

    return (match?.[1] ?? '').split(',').map((p) => Number(p.trim()));
  };

  it('use the ports module.yaml lists for connect_url and for ntfy_url', () => {
    expect([...CONNECT_PORTS]).toEqual(listed('connect_url'));
    expect([...NTFY_PORTS]).toEqual(listed('ntfy_url'));
  });

  it('use the ports the Go settings accept', () => {
    const go = repo('settings.go');
    const inGo = (name: string): number[] =>
      new RegExp(`${name}\\s+= \\[\\]int\\{([^}]*)\\}`)
        .exec(go)?.[1]
        ?.split(',')
        .map((p) => Number(p.trim())) ?? [];

    expect([...CONNECT_PORTS]).toEqual(inGo('connectPorts'));
    expect([...NTFY_PORTS]).toEqual(inGo('ntfyPorts'));
  });

  it('refuse a port the module may not connect to, and take the default of the scheme', () => {
    const ok = (connectUrl: string) =>
      problems({ ...base(), connectUrl }, saved()).connectUrl;

    expect(ok('http://127.0.0.1:8080')).toBeUndefined();
    expect(ok('https://connect.lan:8443/')).toBeUndefined();
    expect(ok('http://127.0.0.1')).toBeUndefined();
    expect(ok('https://connect.lan')).toBeUndefined();
    expect(ok('http://127.0.0.1:18080')).toBeDefined();
    expect(ok('https://connect.lan:22')).toBeDefined();
    // The Connect address has no path, the ntfy server may.
    expect(ok('http://127.0.0.1:8080/sub')).toBeDefined();
  });

  it('take the ntfy server on its own ports, with or without a path', () => {
    const ok = (server: string) =>
      problems({ ...base(), server }, saved()).server;

    for (const good of [
      'https://ntfy.sh',
      'https://ntfy.sh/',
      'http://ntfy.lan:2586',
      'https://ntfy.lan:8443',
      'http://10.0.0.5:8080',
      'https://example.com/ntfy',
      '',
    ]) {
      expect(ok(good), good).toBeUndefined();
    }

    for (const bad of [
      'ntfy.sh',
      'ftp://ntfy.sh',
      'https://',
      'https://u:p@ntfy.sh',
      'https://ntfy.sh/?a=b',
      'https://ntfy.sh/#x',
      'http://ntfy.lan:9000',
      'https://ntfy.lan:22',
      'https://ntfy .sh',
    ]) {
      expect(ok(bad), bad).toBeDefined();
    }
  });
});

describe('secrets that are removed', () => {
  it('are left out of what is saved, and only when there is one to remove and nothing new typed', () => {
    const stored = saved({ hasToken: true, hasConnectToken: true });
    const form = base();
    form.topic = 'my_topic';
    form.clear = { token: true, connectToken: true };

    expect(removedKeys(form, stored).sort()).toEqual([
      'connect_token',
      'ntfy_token',
    ]);

    const out = toSettings(form, stored);
    expect(out).not.toHaveProperty('ntfy_token');
    expect(out).not.toHaveProperty('connect_token');
    // The topic is no secret, so it is written as it is.
    expect(out.ntfy_topic).toBe('my_topic');

    // Nothing stored: nothing to remove.
    expect(removedKeys(form, nothing())).toEqual([]);

    // A new value typed replaces it, and is written, not removed.
    const typed = { ...form, token: 'tk_new', connectToken: 'c' };
    expect(removedKeys(typed, stored)).toEqual([]);
    expect(toSettings(typed, stored).ntfy_token).toBe('tk_new');
  });

  it('count as a change, and as a change to the account the test depends on', () => {
    const start = base();
    const changed = structuredClone(start);
    changed.clear.token = true;
    expect(dirty(changed, start)).toBe(true);
    expect(accountDirty(changed, start)).toBe(true);
  });
});

describe('the account part of the form', () => {
  it('is unchanged until something the test sends with is', () => {
    const start = fromConfig({ ntfy_topic: 'saved_topic' });
    expect(accountDirty(start, structuredClone(start))).toBe(false);

    const edits: ((f: Form) => void)[] = [
      (f) => (f.server = 'http://ntfy.lan'),
      (f) => (f.topic = 'other_topic'),
      (f) => (f.token = 'x'),
    ];
    for (const edit of edits) {
      const changed = structuredClone(start);
      edit(changed);
      expect(accountDirty(changed, start)).toBe(true);
    }

    // Message text, a trailing slash on the server and a space around the topic
    // are not the account.
    const text = structuredClone(start);
    text.rules.started.title = 'x';
    text.server = `${DEFAULT_SERVER}/`;
    text.topic = ' saved_topic ';
    expect(accountDirty(text, start)).toBe(false);
  });
});

describe('the tags of a message', () => {
  it('are a list without blanks', () => {
    expect(tagList(' tada , ,printer,warning ').tags).toEqual([
      'tada',
      'printer',
      'warning',
    ]);
    expect(tagList('').tags).toEqual([]);
    expect(tagList('a,b').problem).toBeUndefined();
  });

  it('say what is wrong with one that is not one', () => {
    expect(tagList('a b').problem).toBeDefined();
    expect(tagList('a,b,c,d,e,f,g,h,i').problem).toBeDefined();
  });

  it('are written as they are typed, trimmed, and read back', () => {
    const form = base();
    form.rules.finished.tags = ' tada, printer ';
    const out = toSettings(form, saved());
    expect(out.tags_finished).toBe('tada, printer');
    expect(fromConfig(out).rules.finished.tags).toBe('tada, printer');
  });

  it('can be emptied, and an empty setting is not the default again', () => {
    expect(fromConfig({ tags_failed: '' }).rules.failed.tags).toBe('');
    expect(fromConfig({}).rules.failed.tags).toBe(DEFAULT_RULES.failed.tags);
  });
});

describe('the time zone the page starts with', () => {
  it('shows the browser zone but keeps what is saved as the original, so Save turns on', () => {
    const { form, original } = readForm({}, 'Europe/Berlin');
    expect(form.timezone).toBe('Europe/Berlin');
    expect(original.timezone).toBe('');
    expect(dirty(form, original)).toBe(true);
  });

  it('leaves a zone that is saved alone, and is not changed', () => {
    const { form, original } = readForm(
      { timezone: 'Asia/Tokyo' },
      'Europe/Berlin',
    );
    expect(form.timezone).toBe('Asia/Tokyo');
    expect(dirty(form, original)).toBe(false);
  });

  it('makes two forms that do not share anything', () => {
    const { form, original } = readForm({}, 'UTC');
    form.rules.started.on = false;
    expect(original.rules.started.on).toBe(DEFAULT_RULES.started.on);
  });
});

describe('what a message type test tells the person', () => {
  it('names the printer when no picture was asked for', () => {
    expect(
      kindTestOutcome({
        printer: 'MK4S',
        picture: 'none',
        picture_problem: '',
      }),
    ).toEqual({ what: 'plain', printer: 'MK4S' });
  });

  it('names the picture that went with the message', () => {
    expect(
      kindTestOutcome({
        printer: 'MK4S',
        picture: 'camera',
        picture_problem: '',
      }),
    ).toEqual({ what: 'picture', printer: 'MK4S', picture: 'camera' });
  });

  it('gives the reason first when a picture was asked for and not got', () => {
    expect(
      kindTestOutcome({
        printer: 'MK4S',
        picture: 'none',
        picture_problem: 'Prusa Connect answered 401',
      }),
    ).toEqual({ what: 'no_picture', reason: 'Prusa Connect answered 401' });

    // A picture that went while another camera failed says both.
    expect(
      kindTestOutcome({
        printer: 'Core One',
        picture: 'camera',
        picture_problem: 'the camera x of MK4S: down',
      }),
    ).toEqual({
      what: 'picture_but',
      printer: 'Core One',
      picture: 'camera',
      reason: 'the camera x of MK4S: down',
    });
  });
});
