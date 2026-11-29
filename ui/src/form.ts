// The settings form, as plain logic: what the host holds becomes a form, a form
// becomes what the host is sent, and the rules the module holds the settings to
// are written here again so a mistake is found on the page and not as a refused
// start. Tests hold the defaults and the tags to module.yaml and template.go, so
// the two halves cannot drift apart unnoticed.

/** What the host returns for a credential it holds, and takes to mean "keep it". */
export const MARKER = 'xxxxx';

export const KINDS = [
  'started',
  'finished',
  'failed',
  'cancelled',
  'attention',
  'lost',
] as const;
export type Kind = (typeof KINDS)[number];
export type Image = 'none' | 'thumbnail' | 'camera';
export const IMAGES: readonly Image[] = ['none', 'thumbnail', 'camera'];

export interface Rule {
  on: boolean;
  /** ntfy's priority: 1 (min) to 5 (max), 3 is the default. */
  priority: number;
  /** ntfy tags, separated by commas. An emoji short code shows as an emoji. */
  tags: string;
  title: string;
  body: string;
  image: Image;
}

export const MIN_PRIORITY = 1;
export const MAX_PRIORITY = 5;
export const MAX_TITLE = 250;
export const MAX_BODY = 1024;
export const MAX_TAGS = 8;

/** The public ntfy server, which is the one used when none is written. */
export const DEFAULT_SERVER = 'https://ntfy.sh';

const rule = (
  on: boolean,
  priority: number,
  tags: string,
  title: string,
  body: string,
): Rule => ({ on, priority, tags, title, body, image: 'none' });

/** What each message says before anyone changes it: the module's own defaults. */
export const DEFAULT_RULES: Readonly<Record<Kind, Rule>> = {
  started: rule(true, 2, 'arrow_forward', '{printer}: print started', '{file}'),
  finished: rule(
    true,
    3,
    'white_check_mark',
    '{printer}: print finished',
    '{file}\nPrinted for {time_printed}\n{filament} of filament',
  ),
  failed: rule(
    true,
    4,
    'x',
    '{printer}: print {outcome}',
    '{file}\nStopped at {progress}',
  ),
  cancelled: rule(
    false,
    3,
    'no_entry_sign',
    '{printer}: print {outcome}',
    '{file}\nStopped at {progress}',
  ),
  attention: rule(
    true,
    4,
    'warning',
    '{printer} needs you: {dialog_title}',
    '{dialog_text}\n{file}',
  ),
  lost: rule(
    true,
    4,
    'rotating_light',
    '{printer} went offline during a print',
    '{file}\nLast seen at {progress}',
  ),
};

/** The tags each message type has a value for. */
export const TAGS_FOR: Readonly<Record<Kind, readonly string[]>> = {
  started: ['printer', 'file', 'started'],
  finished: [
    'printer',
    'file',
    'outcome',
    'time_printed',
    'filament',
    'started',
    'ended',
  ],
  failed: [
    'printer',
    'file',
    'outcome',
    'progress',
    'time_printed',
    'filament',
    'started',
    'ended',
  ],
  cancelled: [
    'printer',
    'file',
    'outcome',
    'progress',
    'time_printed',
    'filament',
    'started',
    'ended',
  ],
  attention: ['printer', 'file', 'progress', 'dialog_title', 'dialog_text'],
  lost: ['printer', 'file', 'progress'],
};

/** What credentials the host already holds, so an untouched field is kept. */
export interface Saved {
  hasToken: boolean;
  hasConnectToken: boolean;
}

export interface Form {
  /** The ntfy server, without a topic. Empty is the public one. */
  server: string;
  /** Typed this time. Empty keeps what is stored. */
  /** The topic is no secret: it is shown and kept as written. */
  topic: string;
  token: string;
  connectToken: string;
  /**
   * A stored secret the person asked to remove, which is deleted on save. The
   * host holds a secret it was sent, even an empty one, as set, so a secret
   * is removed by leaving its key out and not by writing nothing into it.
   */
  clear: { token: boolean; connectToken: boolean };
  connectUrl: string;
  /** The zone {started} and {ended} are written in. Empty is the server's. */
  timezone: string;
  rules: Record<Kind, Rule>;
  /** Serials of printers nobody is told about. */
  muted: string[];
  /** The camera chosen for a printer, by serial. */
  cameras: Record<string, string>;
  saved: Saved;
}

const word = (
  config: Readonly<Record<string, unknown>>,
  key: string,
): string => {
  const value = config[key];

  // The host returns a setting in the type the manifest declares for it, or as
  // whatever an operator wrote by hand: a bool or a number is its text.
  if (typeof value === 'string') return value.trim();
  if (typeof value === 'boolean' || typeof value === 'number')
    return String(value);

  return '';
};

/** "true" or "false" as a boolean, and anything else as the fallback. */
const flag = (text: string, fallback: boolean): boolean => {
  if (text === 'true') return true;
  if (text === 'false') return false;

  return fallback;
};

const isImage = (value: string): value is Image =>
  (IMAGES as readonly string[]).includes(value);

/**
 * The camera of each printer from the cameras setting, a JSON object of serial
 * to camera name. Text that is not that is no cameras, so a page opened on a
 * setting written some other way still opens.
 */
const camerasOf = (text: string): Record<string, string> => {
  const out: Record<string, string> = {};
  if (text === '') return out;

  try {
    const parsed: unknown = JSON.parse(text);
    if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed))
      return out;
    for (const [serial, name] of Object.entries(parsed))
      if (typeof name === 'string' && serial !== '' && name !== '')
        out[serial] = name;
  } catch {
    // Not JSON: no cameras.
  }

  return out;
};

/**
 * The tags of a message. An empty setting is no tags, and a missing one is the
 * default, which the host merges in so both only differ for a hand-written file.
 */
const tagsOf = (
  config: Readonly<Record<string, unknown>>,
  kind: Kind,
  fallback: Rule,
): string =>
  `tags_${kind}` in config ? word(config, `tags_${kind}`) : fallback.tags;

/** What the host holds, as a form. A key it cannot read stays at its default. */
export const fromConfig = (config: Readonly<Record<string, unknown>>): Form => {
  const rules = {} as Record<Kind, Rule>;

  for (const kind of KINDS) {
    const fallback = DEFAULT_RULES[kind];
    const notify = word(config, `notify_${kind}`);
    const priority = word(config, `priority_${kind}`);
    const image = word(config, `image_${kind}`);
    const title = word(config, `title_${kind}`);
    const body = word(config, `body_${kind}`);
    const level = Number(priority);

    rules[kind] = {
      on: flag(notify, fallback.on),
      priority:
        /^\d+$/.test(priority) && level >= MIN_PRIORITY && level <= MAX_PRIORITY
          ? level
          : fallback.priority,
      tags: tagsOf(config, kind, fallback),
      title: title === '' ? fallback.title : title,
      body: body === '' ? fallback.body : body,
      image: isImage(image) ? image : fallback.image,
    };
  }

  const cameras = camerasOf(word(config, 'cameras'));

  return {
    server: word(config, 'ntfy_url') || DEFAULT_SERVER,
    topic: word(config, 'ntfy_topic'),
    token: '',
    connectToken: '',
    clear: { token: false, connectToken: false },
    connectUrl: word(config, 'connect_url'),
    timezone: word(config, 'timezone'),
    rules,
    muted: word(config, 'muted_printers')
      .split(',')
      .map((s) => s.trim())
      .filter((s) => s !== ''),
    cameras,
    saved: {
      hasToken: word(config, 'ntfy_token') !== '',
      hasConnectToken: word(config, 'connect_token') !== '',
    },
  };
};

/**
 * The value to write for a credential, or undefined to write nothing: a value
 * typed this time, the marker when one is already stored, and no key at all
 * otherwise. An empty string written for a credential is stored as one, and the
 * host then reads it back as the marker, which would make "none" look "saved".
 */
const keep = (
  typed: string,
  stored: boolean,
  cleared = false,
): string | undefined => {
  if (typed.trim() !== '') return typed.trim();

  return stored && !cleared ? MARKER : undefined;
};

/**
 * What the host is sent. Every key is written, so one that was cleared is
 * cleared, except a credential that has no value (see keep). A credential that
 * was not touched goes back as the marker, which the host takes to mean "keep
 * what is stored", and is left out when none is stored, because the host
 * refuses the marker for a credential it does not hold.
 */
export const toSettings = (
  form: Form,
  saved: Saved,
): Record<string, string> => {
  const out: Record<string, string> = {
    ntfy_url: form.server.trim().replace(/\/+$/, '') || DEFAULT_SERVER,
    connect_url: form.connectUrl.trim().replace(/\/+$/, ''),
    timezone: canonicalZone(form.timezone),
    muted_printers: [...form.muted].join(','),
  };

  const credentials: [string, string | undefined][] = [
    ['ntfy_topic', form.topic.trim()],
    ['ntfy_token', keep(form.token, saved.hasToken, form.clear.token)],
    [
      'connect_token',
      keep(form.connectToken, saved.hasConnectToken, form.clear.connectToken),
    ],
  ];
  for (const [key, value] of credentials) {
    if (value !== undefined) out[key] = value;
  }

  for (const kind of KINDS) {
    const r = form.rules[kind];
    out[`notify_${kind}`] = String(r.on);
    out[`priority_${kind}`] = String(r.priority);
    out[`tags_${kind}`] = r.tags.trim();
    out[`title_${kind}`] = r.title;
    out[`body_${kind}`] = r.body;
    out[`image_${kind}`] = r.image;
  }

  // One setting holds every printer's camera, in serial order so the same
  // choice is always the same text.
  const serials = Object.keys(form.cameras).sort();
  out.cameras =
    serials.length === 0
      ? ''
      : JSON.stringify(
          Object.fromEntries(serials.map((s) => [s, form.cameras[s] ?? ''])),
        );

  return out;
};

/**
 * Settings an earlier version of this extension had and this one has not: a
 * user name and a password for ntfy. A config that still holds them is refused
 * for naming a setting the manifest does not have, so a save takes them out.
 */
export const LEGACY_KEYS: readonly string[] = ['ntfy_user', 'ntfy_password'];

/**
 * The keys to take out of the config before it is saved: the secrets the person
 * asked to remove and did not type a new value for. The page writes over what
 * the host returned, which still holds the marker for them.
 */
export const removedKeys = (form: Form, saved: Saved): string[] => {
  const out: string[] = [];
  if (form.clear.token && saved.hasToken && form.token.trim() === '')
    out.push('ntfy_token');
  if (
    form.clear.connectToken &&
    saved.hasConnectToken &&
    form.connectToken.trim() === ''
  )
    out.push('connect_token');

  return out;
};

/** The ports the manifest lets the module connect to for each address. */
export const CONNECT_PORTS: readonly number[] = [80, 443, 8080, 8443];
export const NTFY_PORTS: readonly number[] = [80, 443, 2586, 8080, 8443];

const zoneName = (zone: string): string | undefined => {
  try {
    return new Intl.DateTimeFormat('en', {
      timeZone: zone.trim(),
    }).resolvedOptions().timeZone;
  } catch {
    return undefined;
  }
};

/**
 * A zone as the module reads it. The browser accepts a name in any case and the
 * module does not, so a name that is valid is written the way the browser spells
 * it. A name that is not valid is written as typed, and problems() says so.
 */
const canonicalZone = (zone: string): string =>
  zone.trim() === '' ? '' : (zoneName(zone) ?? zone.trim());

/**
 * What the host holds as a form, and the same again as the original to compare
 * against. Until a time zone is saved, the form shows the browser's. The
 * original keeps what is saved (nothing), so the page counts it as a change and
 * Save turns on: otherwise a person set up before this setting existed sees a
 * zone the module is not using and cannot save it.
 */
export const readForm = (
  config: Readonly<Record<string, unknown>>,
  zone: string,
): { form: Form; original: Form } => {
  const original = fromConfig(config);
  const form = structuredClone(original);
  if (form.timezone === '') form.timezone = zone;

  return { form, original };
};

/** The time zone the browser is in, which a person's own messages should use. */
export const browserZone = (): string => zoneName('') ?? '';

const TAG = /\{[a-z_]+\}/g;

/** What is wrong with a template for a message type, or undefined. */
export const templateProblem = (
  kind: Kind,
  text: string,
  field?: 'title' | 'body',
): string | undefined => {
  if (field === 'title' && text.trim() === '')
    return 'The title cannot be empty.';
  if (field === 'title' && Array.from(text).length > MAX_TITLE)
    return `Up to ${String(MAX_TITLE)} characters.`;
  if (field === 'body' && Array.from(text).length > MAX_BODY)
    return `Up to ${String(MAX_BODY)} characters.`;

  const allowed = TAGS_FOR[kind];
  for (const tag of text.match(TAG) ?? []) {
    const name = tag.slice(1, -1);
    if (!allowed.includes(name))
      return `${tag} is not a tag of this message. Use the tags listed below.`;
  }

  if (/[{}]/.test(text.replace(TAG, '')))
    return 'A { or } is not part of a tag. A tag is a lowercase name in braces, such as {file}.';

  return undefined;
};

/** A template filled in. A line with a tag that has no value is left out. */
export const fill = (
  text: string,
  values: Readonly<Record<string, string | undefined>>,
): string => {
  const lines: string[] = [];

  for (const line of text.replace(/\r\n/g, '\n').split('\n')) {
    const missing: string[] = [];
    const filled = line
      .replace(TAG, (tag) => {
        const value = values[tag.slice(1, -1)];
        if (value === undefined || value === '') {
          missing.push(tag);

          return '';
        }

        return value;
      })
      .trim();
    if (filled !== '' && missing.length === 0) lines.push(filled);
  }

  return lines.join('\n');
};

const SAMPLE: Readonly<Record<string, string>> = {
  printer: 'Core One',
  file: 'benchy.bgcode',
  progress: '63%',
  time_printed: '1h 23m',
  filament: '4.2 m',
  started: '10:02',
  ended: '11:25',
  dialog_title: 'Filament runout',
  dialog_text: 'Load filament and press Continue.',
};

/**
 * The emoji ntfy shows for the tags this module starts with, and for a few
 * others people reach for. ntfy knows many more; a tag that is not here is
 * shown in the preview as text, which is also what ntfy does for a tag that
 * is not an emoji short code.
 */
const EMOJI: Readonly<Record<string, string>> = {
  arrow_forward: '▶️',
  white_check_mark: '✅',
  heavy_check_mark: '✔️',
  x: '❌',
  no_entry_sign: '🚫',
  no_entry: '⛔',
  warning: '⚠️',
  rotating_light: '🚨',
  tada: '🎉',
  printer: '🖨️',
  hourglass: '⌛',
  stop_button: '⏹️',
  bell: '🔔',
  fire: '🔥',
  skull: '💀',
  electric_plug: '🔌',
  thumbsup: '👍',
  loudspeaker: '📢',
  sos: '🆘',
};

/** The tags of a message as ntfy shows them: emoji before the title, the rest as words. */
export const previewTags = (
  text: string,
): { emoji: string; words: string[] } => {
  const emoji: string[] = [];
  const words: string[] = [];
  for (const tag of tagList(text).tags) {
    const known = EMOJI[tag];
    if (known === undefined) words.push(tag);
    else emoji.push(known);
  }

  return { emoji: emoji.join(' '), words };
};

const OUTCOME: Readonly<Record<Kind, string>> = {
  started: '',
  finished: 'finished',
  failed: 'failed',
  cancelled: 'cancelled',
  attention: '',
  lost: '',
};

/** What a message would look like, with made-up values. */
export const preview = (
  kind: Kind,
  r: Rule,
): { title: string; body: string } => {
  const values: Record<string, string> = { ...SAMPLE, outcome: OUTCOME[kind] };

  return { title: fill(r.title, values), body: fill(r.body, values) };
};

const TOPIC = /^[-_A-Za-z0-9]{1,64}$/;

/** Whether a text has a space or a control character, which no token has. */
const hasBlankOrControl = (text: string): boolean =>
  Array.from(text).some((ch) => {
    const code = ch.codePointAt(0) ?? 0;

    return code <= 0x20 || code === 0x7f || /\s/.test(ch);
  });
const TAG_WORD = /^[A-Za-z0-9_+-]{1,32}$/;

/**
 * What is wrong with an address, or undefined. A path is allowed only for a
 * server that may sit under one, and the port must be one the manifest lets the
 * module connect to.
 */
const addressProblem = (
  text: string,
  ports: readonly number[],
  example: string,
  pathAllowed: boolean,
): string | undefined => {
  if (text.trim() === '') return undefined;
  try {
    const url = new URL(text.trim());
    const bad =
      (url.protocol !== 'http:' && url.protocol !== 'https:') ||
      url.hostname === '' ||
      url.username !== '' ||
      url.password !== '' ||
      url.search !== '' ||
      url.hash !== '' ||
      /\s/.test(text.trim()) ||
      (!pathAllowed && url.pathname !== '/' && url.pathname !== '');
    if (!bad) {
      const port = Number(url.port || (url.protocol === 'https:' ? 443 : 80));
      if (ports.includes(port)) return undefined;

      return `This extension may only connect to port ${ports.join(', ')}.`;
    }
  } catch {
    // A text that is not an address at all is the same answer.
  }

  return `An address such as ${example}, with no password or query.`;
};

/** The tags of a message as a list, or the reason they are not one. */
export const tagList = (text: string): { tags: string[]; problem?: string } => {
  const tags = text
    .split(',')
    .map((tag) => tag.trim())
    .filter((tag) => tag !== '');
  if (tags.some((tag) => !TAG_WORD.test(tag)))
    return {
      tags,
      problem:
        'A tag is letters, digits, _, + or -, up to 32 characters, such as white_check_mark.',
    };
  if (tags.length > MAX_TAGS)
    return { tags, problem: `At most ${String(MAX_TAGS)} tags.` };

  return { tags };
};

/** Every problem in the form, by field. Empty means it can be saved. */
export const problems = (form: Form, saved: Saved): Record<string, string> => {
  const found: Record<string, string> = {};

  const server = addressProblem(
    form.server,
    NTFY_PORTS,
    'https://ntfy.sh or http://ntfy.lan:2586',
    true,
  );
  if (server) found.server = server;
  if (form.topic.trim() !== '' && !TOPIC.test(form.topic.trim()))
    found.topic = 'Letters, digits, - and _, up to 64. No spaces or slashes.';
  if (hasBlankOrControl(form.token.trim()))
    found.token = 'No spaces in a token. Paste only the tk_… value.';

  const url = addressProblem(
    form.connectUrl,
    CONNECT_PORTS,
    'http://127.0.0.1:8080',
    false,
  );
  if (url) found.connectUrl = url;
  if (form.timezone.trim() !== '' && zoneName(form.timezone) === undefined)
    found.timezone =
      'A time zone name such as Europe/Berlin or America/New_York.';
  if (/\s/.test(form.connectToken.trim()))
    found.connectToken = 'No spaces in a token.';

  const wantsPicture = KINDS.some(
    (k) => form.rules[k].on && form.rules[k].image !== 'none',
  );
  const hasConnectToken =
    (saved.hasConnectToken && !form.clear.connectToken) ||
    form.connectToken.trim() !== '';
  if (wantsPicture && (form.connectUrl.trim() === '' || !hasConnectToken))
    found.connect =
      'A picture needs the address of Prusa Connect and a read-only API token.';

  for (const kind of KINDS) {
    const tags = tagList(form.rules[kind].tags).problem;
    if (tags) found[`tags.${kind}`] = tags;
    const title = templateProblem(kind, form.rules[kind].title, 'title');
    if (title) found[`title.${kind}`] = title;
    const body = templateProblem(kind, form.rules[kind].body, 'body');
    if (body) found[`body.${kind}`] = body;
  }

  return found;
};

const normal = (form: Form): string =>
  JSON.stringify({
    server: form.server.trim().replace(/\/+$/, '') || DEFAULT_SERVER,
    topic: form.topic.trim(),
    token: form.token,
    clear: form.clear,
    connectToken: form.connectToken,
    connectUrl: form.connectUrl.trim(),
    timezone: canonicalZone(form.timezone),
    rules: KINDS.map((k) => ({
      ...form.rules[k],
      tags: form.rules[k].tags.trim(),
    })),
    muted: [...form.muted].sort(),
    cameras: Object.keys(form.cameras)
      .sort()
      .map((s) => [s, form.cameras[s]]),
  });

/** Whether the form differs from the one it was read as. */
export const dirty = (form: Form, original: Form): boolean =>
  normal(form) !== normal(original);

/**
 * Whether the account part of the form differs from what is saved. The test
 * message is sent with what is saved, so it waits for these to be saved.
 */
export const accountDirty = (form: Form, original: Form): boolean =>
  form.topic.trim() !== original.topic.trim() ||
  form.token !== '' ||
  form.clear.token ||
  (form.server.trim().replace(/\/+$/, '') || DEFAULT_SERVER) !==
    (original.server.trim().replace(/\/+$/, '') || DEFAULT_SERVER);

/** What a message type's test did, as the module answers it. */
export interface KindTestAnswer {
  printer: string;
  picture: string;
  picture_problem: string;
}

export type KindTestOutcome =
  | { what: 'no_picture'; reason: string }
  | { what: 'picture'; printer: string; picture: string }
  | { what: 'picture_but'; printer: string; picture: string; reason: string }
  | { what: 'plain'; printer: string };

/**
 * What to tell the person about a test. A picture that was asked for and not
 * got comes first: the text went out, and the reason is the point. A picture
 * that went while another camera failed is both: the person needs to hear about
 * the camera that is down.
 */
export const kindTestOutcome = (answer: KindTestAnswer): KindTestOutcome => {
  if (answer.picture !== 'none' && answer.picture_problem !== '')
    return {
      what: 'picture_but',
      printer: answer.printer,
      picture: answer.picture,
      reason: answer.picture_problem,
    };
  if (answer.picture_problem !== '')
    return { what: 'no_picture', reason: answer.picture_problem };
  if (answer.picture !== 'none')
    return {
      what: 'picture',
      printer: answer.printer,
      picture: answer.picture,
    };

  return { what: 'plain', printer: answer.printer };
};
