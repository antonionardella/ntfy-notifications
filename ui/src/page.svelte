<script lang="ts">
  import {
    Alert,
    AlertDescription,
    Button,
    Card,
    CardContent,
    Input,
    Label,
    PageHeader,
    Switch,
  } from '@prusa/connect-ui/primitives';
  import { bind } from 'ntfy-notifications-client';

  import { hideApplying, showApplying } from './applying';
  import { isRefused } from './refused';
  import {
    STATUS_EVERY,
    decisionLine,
    eventLine,
    eventsLine,
    messageLine,
    needsGrantHint,
    readableTime,
    type Line,
    type Status,
  } from './status';
  import Choice from './choice.svelte';
  import {
    KINDS,
    browserZone,
    dirty,
    accountDirty,
    kindTestOutcome,
    readForm,
    problems,
    LEGACY_KEYS,
    removedKeys,
    toSettings,
    type Form,
    type Kind,
  } from './form';
  import { heldHost } from './host';
  import MessageRow from './message-row.svelte';

  const host = heldHost();
  const t = host.t;

  // The namespace Connect derives for this module, which is how its instance is
  // found among the server's resources whatever the operator named it.
  const NAMESPACE = 'com.github.aux.antonionardella.ntfy-notifications';
  const KIND = 'sink';
  // How long the extension needs to restart and take new settings.
  const RESTART_MS = 4000;

  type Resource = Awaited<ReturnType<typeof host.client.getResource>>;
  interface Camera {
    readonly name: string;
    readonly printer: string;
  }

  let loading = $state(true);
  let saving = $state(false);
  let failure = $state<string | undefined>();
  let resource = $state<Resource | undefined>();
  let form = $state<Form | undefined>();
  let original = $state<Form | undefined>();
  let cameras = $state<Camera[]>([]);
  let test = $state<'idle' | 'busy' | 'ok' | 'bad'>('idle');
  let testReason = $state('');
  // Connect refused a save because of the signed-in person's role.
  let readOnly = $state(false);
  // Connect refused a test message because of the signed-in person's role.
  let testRefused = $state(false);

  const messageOf = (error: unknown): string =>
    error instanceof Error ? error.message : String(error);

  const typed = (event: Event): string =>
    event.target instanceof HTMLInputElement ? event.target.value : '';

  const load = async (): Promise<void> => {
    try {
      const listed = await host.client.listResources({}, host.signal);
      const items = listed.items ?? [];
      const found = items.find(
        (r) => r.namespace === NAMESPACE && r.kind === KIND,
      );
      if (!found) throw new Error(t('ntfy.error.not_found'));

      const spec = await host.client.getResource(
        { path: { kind: KIND, name: found.name } },
        host.signal,
      );
      const { form: read, original: stored } = readForm(
        spec.config,
        browserZone(),
      );

      try {
        const settings = await host.client.listCameraSettings({}, host.signal);
        cameras = (settings.items ?? []).map((c) => ({
          name: c.name,
          printer: typeof c.config.printer === 'string' ? c.config.printer : '',
        }));
      } catch {
        // The cameras are a convenience: without them every printer has none.
        cameras = [];
      }

      resource = spec;
      form = read;
      original = stored;
      failure = undefined;
      // The page was read, so the extension is up. After a save Connect drops
      // this page and puts a new one up when the extension is back, and the
      // old page's timer died with it, so the notice is taken away here and
      // not left to its 30 second limit.
      hideApplying();
    } catch (error) {
      if (!host.signal.aborted)
        failure = t('ntfy.error.load', { reason: messageOf(error) });
    } finally {
      loading = false;
    }
  };

  void load();

  // What the extension says of itself: whether print events reach it, and what
  // became of the last message. It is asked again every few seconds for as long
  // as the page is open, because the state it shows is the one a person comes
  // to this page to find out.
  let status = $state<Status | undefined>();
  let statusProblem = $state('');

  const loadStatus = async (): Promise<void> => {
    try {
      status = await bind(host.client).getStatus({}, host.signal);
      statusProblem = '';
    } catch (error) {
      if (host.signal.aborted) return;
      statusProblem = isRefused(error)
        ? t('ntfy.error.status_refused')
        : messageOf(error);
    }
  };

  void loadStatus();
  const statusTimer = setInterval(() => void loadStatus(), STATUS_EVERY);
  host.signal.addEventListener('abort', () => clearInterval(statusTimer), {
    once: true,
  });

  const statusLines = $derived<Line[]>(
    status === undefined
      ? []
      : [
          eventsLine(status),
          eventLine(status, readableTime),
          decisionLine(status, readableTime, (kind) => t(`ntfy.kind.${kind}`)),
          messageLine(status, readableTime),
        ].filter((line): line is Line => line !== null),
  );
  const TONE_CLASS: Record<Line['tone'], string> = {
    ok: '',
    bad: 'text-destructive-text',
    wait: 'text-muted-foreground',
  };
  const TONE_MARK: Record<Line['tone'], string> = {
    ok: '✓',
    bad: '✕',
    wait: '…',
  };

  const found = $derived(form ? problems(form, form.saved) : {});
  const valid = $derived(Object.keys(found).length === 0);
  const changed = $derived(
    form !== undefined && original !== undefined && dirty(form, original),
  );
  // The test sends with what is saved, so it waits for the changes to be saved.
  const unsavedAccount = $derived(
    form !== undefined &&
      original !== undefined &&
      accountDirty(form, original),
  );
  const configured = $derived(
    original !== undefined && original.topic.trim() !== '',
  );

  const printers = $derived(
    host.fleet.devices
      .filter((d) => d.serial !== '')
      .map((d) => ({ id: d.id, serial: d.serial, name: d.name })),
  );
  // Printers that are muted or have a camera but that Connect no longer lists.
  const gone = $derived(
    form ? form.muted.filter((s) => !printers.some((p) => p.serial === s)) : [],
  );

  const cameraOptions = (printerId: string) => [
    { value: '', label: t('ntfy.printers.no_camera') },
    ...[...cameras]
      .sort(
        (a, b) =>
          Number(b.printer === printerId) - Number(a.printer === printerId) ||
          a.name.localeCompare(b.name),
      )
      .map((c) => ({
        value: c.name,
        label:
          c.printer === printerId
            ? t('ntfy.printers.camera_here', { name: c.name })
            : c.name,
      })),
  ];

  /** Sets one of the text fields of the form. */
  const edit = (
    field:
      'server' | 'topic' | 'token' | 'connectUrl' | 'connectToken' | 'timezone',
    value: string,
  ): void => {
    if (form) form[field] = value;
  };

  /** Marks a stored secret to be removed on save, or takes the mark back. */
  const setCleared = (
    field: 'token' | 'connectToken',
    cleared: boolean,
  ): void => {
    if (form) form.clear[field] = cleared;
  };

  const setMuted = (serial: string, notified: boolean): void => {
    if (!form) return;
    form.muted = notified
      ? form.muted.filter((s) => s !== serial)
      : [...form.muted, serial];
  };

  const setCamera = (serial: string, name: string): void => {
    if (!form) return;
    form.cameras =
      name === ''
        ? Object.fromEntries(
            Object.entries(form.cameras).filter(([key]) => key !== serial),
          )
        : { ...form.cameras, [serial]: name };
  };

  const discard = (): void => {
    if (!original) return;
    form = structuredClone($state.snapshot(original));
    test = 'idle';
  };

  // One message type's test, written from its saved rule. The text says what
  // went out, and why a picture the rule asks for did not.
  const kindTestBlocked = $derived.by(() => {
    if (testRefused) return t('ntfy.error.test_refused');
    if (!configured) return t('ntfy.kind_test.save_first');
    if (changed) return t('ntfy.kind_test.unsaved');

    return undefined;
  });

  const sendKindTest = async (
    kind: Kind,
  ): Promise<{ ok: boolean; text: string }> => {
    try {
      const result = await bind(host.client).sendTest(
        { body: { kind } },
        host.signal,
      );
      const outcome = kindTestOutcome(result);
      switch (outcome.what) {
        case 'no_picture':
          return {
            ok: true,
            text: t('ntfy.kind_test.no_picture', {
              reason: outcome.reason,
            }),
          };
        case 'picture_but':
          return {
            ok: true,
            text: t('ntfy.kind_test.ok_picture_but', {
              printer: outcome.printer,
              picture: t(`ntfy.image.sample.${outcome.picture}`),
              reason: outcome.reason,
            }),
          };
        case 'picture':
          return {
            ok: true,
            text: t('ntfy.kind_test.ok_picture', {
              printer: outcome.printer,
              picture: t(`ntfy.image.sample.${outcome.picture}`),
            }),
          };
        default:
          return {
            ok: true,
            text: t('ntfy.kind_test.ok', { printer: outcome.printer }),
          };
      }
    } catch (error) {
      if (isRefused(error)) testRefused = true;

      return {
        ok: false,
        text: isRefused(error)
          ? t('ntfy.error.test_refused')
          : messageOf(error),
      };
    }
  };

  const sendTest = async (): Promise<void> => {
    test = 'busy';
    try {
      await bind(host.client).sendTest({}, host.signal);
      test = 'ok';
    } catch (error) {
      if (host.signal.aborted) return;
      test = 'bad';
      if (isRefused(error)) testRefused = true;
      testReason = isRefused(error)
        ? t('ntfy.error.test_refused')
        : messageOf(error);
    }
  };

  const save = async (): Promise<void> => {
    if (!resource || !form || !valid || saving) return;
    saving = true;
    failure = undefined;

    try {
      await host.client.putResource(
        {
          path: { kind: KIND, name: resource.name },
          // The write is refused without the version it was read at, so two
          // people editing the same instance cannot overwrite each other.
          header: { 'If-Match': `"${resource.version}"` },
          body: {
            type: resource.type,
            enabled: resource.enabled,
            required: resource.required,
            config: withoutRemoved(
              { ...resource.config, ...toSettings(form, form.saved) },
              [...removedKeys(form, form.saved), ...LEGACY_KEYS],
            ),
          },
        },
        host.signal,
      );
      // The extension restarts to take the new settings, and Connect takes its
      // page down meanwhile. Cover the app with a notice, then read it again.
      showApplying(t('ntfy.applying.title'), t('ntfy.applying.detail'));
      const timer = setTimeout(() => {
        hideApplying();
        test = 'idle';
        void load();
      }, RESTART_MS);
      host.signal.addEventListener('abort', () => clearTimeout(timer), {
        once: true,
      });
    } catch (error) {
      if (isRefused(error)) {
        readOnly = true;
        failure = t('ntfy.error.save_refused');
      } else if (!host.signal.aborted)
        failure = t('ntfy.error.save', { reason: messageOf(error) });
    } finally {
      saving = false;
    }
  };

  const noop = (): void => undefined;

  // The secrets the person asked to remove are left out of what is saved. The
  // host keeps a secret it is sent, and so is told to drop one by not being
  // sent it.
  const withoutRemoved = (
    config: Record<string, unknown>,
    keys: readonly string[],
  ): Record<string, unknown> =>
    Object.fromEntries(
      Object.entries(config).filter(([k]) => !keys.includes(k)),
    );
</script>

{#snippet stored(field: 'token' | 'connectToken', cleared: boolean)}
  <p class="text-xs text-muted-foreground">
    {cleared ? t('ntfy.secret.removing') : t('ntfy.secret.saved')}
    <Button
      variant="link"
      size="sm"
      class="h-auto p-0 text-xs"
      onclick={() => setCleared(field, !cleared)}
    >
      {cleared ? t('ntfy.secret.keep') : t('ntfy.secret.remove')}
    </Button>
  </p>
{/snippet}

<div class="flex flex-col gap-4">
  <PageHeader title={t('ntfy.page.title')} />

  {#if loading}
    <p class="text-sm text-muted-foreground">{t('ntfy.loading')}</p>
  {/if}

  {#if failure}
    <Alert variant="destructive">
      <AlertDescription>{failure}</AlertDescription>
    </Alert>
  {/if}

  {#if status !== undefined || statusProblem !== ''}
    <Card>
      <CardContent class="flex flex-col gap-2">
        <div class="flex flex-col gap-1">
          <h2 class="text-base font-medium">{t('ntfy.status.title')}</h2>
          <p class="text-sm text-muted-foreground">
            {t('ntfy.status.description')}
          </p>
        </div>
        {#if statusProblem}
          <p class="text-sm text-destructive-text">
            {t('ntfy.status.unavailable', { reason: statusProblem })}
          </p>
        {/if}
        {#each statusLines as line (line.key)}
          <p class={['text-sm', TONE_CLASS[line.tone]]}>
            <span aria-hidden="true">{TONE_MARK[line.tone]}</span>
            {t(line.key, line.params)}
          </p>
        {/each}
        {#if status && needsGrantHint(status)}
          <p class="text-sm">{t('ntfy.status.grant.hint')}</p>
          <code class="rounded bg-muted px-2 py-1 text-xs break-all">
            {t('ntfy.status.grant.command')}
          </code>
        {/if}
      </CardContent>
    </Card>
  {/if}

  {#if form && resource}
    {#if !configured && !unsavedAccount}
      <p class="text-sm text-muted-foreground">
        {t('ntfy.status.not_set_up')}
      </p>
    {/if}

    <Card>
      <CardContent class="flex flex-col gap-4">
        <div class="flex flex-col gap-1">
          <h2 class="text-base font-medium">{t('ntfy.account.title')}</h2>
          <p class="text-sm text-muted-foreground">
            {t('ntfy.account.description')}
          </p>
        </div>

        <div class="grid gap-3 md:grid-cols-2">
          <div class="flex flex-col gap-1">
            <Label for="ntfy-server">{t('ntfy.account.server')}</Label>
            <Input
              id="ntfy-server"
              autocomplete="off"
              spellcheck={false}
              value={form.server}
              placeholder={t('ntfy.account.server.placeholder')}
              oninput={(event: Event) => edit('server', typed(event))}
              aria-invalid={found.server !== undefined}
            />
            <p class="text-xs text-muted-foreground">
              {t('ntfy.account.server.hint')}
            </p>
            {#if found.server}
              <p class="text-xs text-destructive-text">{found.server}</p>
            {/if}
          </div>
          <div class="flex flex-col gap-1">
            <Label for="ntfy-topic">{t('ntfy.account.topic')}</Label>
            <Input
              id="ntfy-topic"
              autocomplete="off"
              spellcheck={false}
              value={form.topic}
              placeholder={t('ntfy.account.topic.placeholder')}
              oninput={(event: Event) => edit('topic', typed(event))}
              aria-invalid={found.topic !== undefined}
            />
            <p class="text-xs text-muted-foreground">
              {t('ntfy.account.topic.hint')}
            </p>
            {#if found.topic}
              <p class="text-xs text-destructive-text">{found.topic}</p>
            {/if}
          </div>
        </div>

        <div class="flex flex-col gap-1">
          <h3 class="text-sm font-medium">{t('ntfy.login.title')}</h3>
          <p class="text-xs text-muted-foreground">
            {t('ntfy.login.description')}
          </p>
        </div>

        <div class="flex flex-col gap-1 md:max-w-md">
          <Label for="ntfy-token">{t('ntfy.login.token')}</Label>
          <Input
            id="ntfy-token"
            type="password"
            autocomplete="off"
            spellcheck={false}
            value={form.token}
            placeholder={form.saved.hasToken && !form.clear.token
              ? '••••••••••••'
              : t('ntfy.login.token.placeholder')}
            oninput={(event: Event) => edit('token', typed(event))}
            aria-invalid={found.token !== undefined}
          />
          {#if form.saved.hasToken && form.token === ''}
            {@render stored('token', form.clear.token)}
          {/if}
          {#if found.token}
            <p class="text-xs text-destructive-text">{found.token}</p>
          {/if}
        </div>

        <div class="flex flex-wrap items-center gap-3">
          <Button
            variant="secondary"
            size="sm"
            pending={test === 'busy'}
            disabled={!configured ||
              unsavedAccount ||
              testRefused ||
              test === 'busy'}
            onclick={() => void sendTest()}
          >
            {t('ntfy.test.send')}
          </Button>
          <span
            class={[
              'text-xs',
              test === 'bad'
                ? 'text-destructive-text'
                : 'text-muted-foreground',
            ]}
          >
            {#if !configured}
              {t('ntfy.test.save_first')}
            {:else if unsavedAccount}
              {t('ntfy.test.unsaved')}
            {:else if test === 'ok'}
              {t('ntfy.test.ok')}
            {:else if test === 'bad'}
              {testReason}
            {:else}
              {t('ntfy.test.hint')}
            {/if}
          </span>
        </div>
      </CardContent>
    </Card>

    <Card>
      <CardContent class="flex flex-col gap-2">
        <div class="flex flex-col gap-1">
          <h2 class="text-base font-medium">{t('ntfy.messages.title')}</h2>
          <p class="text-sm text-muted-foreground">
            {t('ntfy.messages.description')}
          </p>
        </div>

        <div class="flex max-w-xs flex-col gap-1 pt-1">
          <Label for="ntfy-timezone">{t('ntfy.messages.timezone')}</Label>
          <Input
            id="ntfy-timezone"
            value={form.timezone}
            placeholder={t('ntfy.messages.timezone.placeholder')}
            oninput={(event: Event) => edit('timezone', typed(event))}
            aria-invalid={found.timezone !== undefined}
          />
          <p class="text-xs text-muted-foreground">
            {t('ntfy.messages.timezone.hint')}
          </p>
          {#if found.timezone}
            <p class="text-xs text-destructive-text">{found.timezone}</p>
          {/if}
        </div>

        <div
          class="hidden gap-3 text-xs text-muted-foreground md:grid md:grid-cols-12"
        >
          <span class="md:col-span-6">{t('ntfy.messages.tell_me')}</span>
          <span class="md:col-span-2">{t('ntfy.priority')}</span>
          <span class="md:col-span-4">{t('ntfy.tags')}</span>
        </div>

        {#each ['prints', 'problems'] as group (group)}
          <h3
            class="pt-3 text-xs font-semibold tracking-wide text-muted-foreground uppercase"
          >
            {t(`ntfy.group.${group}`)}
          </h3>
          {#each KINDS.filter((k) => (group === 'prints') === ['started', 'finished', 'failed', 'cancelled'].includes(k)) as kind (kind)}
            <MessageRow
              {kind}
              bind:rule={form.rules[kind]}
              testBlocked={kindTestBlocked}
              unsaved={changed}
              ontest={sendKindTest}
              titleProblem={found[`title.${kind}`]}
              bodyProblem={found[`body.${kind}`]}
              tagsProblem={found[`tags.${kind}`]}
              onchange={noop}
            />
          {/each}
        {/each}
      </CardContent>
    </Card>

    <Card>
      <CardContent class="flex flex-col gap-3">
        <div class="flex flex-col gap-1">
          <h2 class="text-base font-medium">{t('ntfy.printers.title')}</h2>
          <p class="text-sm text-muted-foreground">
            {t('ntfy.printers.description')}
          </p>
        </div>

        {#if printers.length === 0 && gone.length === 0}
          <p class="text-sm text-muted-foreground">
            {t('ntfy.printers.none')}
          </p>
        {/if}

        {#each printers as printer (printer.serial)}
          <div
            class="grid gap-2 border-t py-2 first:border-t-0 md:grid-cols-12 md:items-center"
          >
            <div class="flex items-center gap-3 md:col-span-7">
              <Switch
                checked={!form.muted.includes(printer.serial)}
                aria-label={t('ntfy.printers.messages_about', {
                  name: printer.name,
                })}
                onCheckedChange={(on: boolean) => setMuted(printer.serial, on)}
              />
              <div class="flex min-w-0 flex-col">
                <span class="text-sm font-medium">{printer.name}</span>
                <span class="text-xs text-muted-foreground"
                  >{printer.serial}</span
                >
              </div>
            </div>
            <div class="md:col-span-5">
              <Choice
                value={form.cameras[printer.serial] ?? ''}
                options={cameraOptions(printer.id)}
                label={t('ntfy.printers.camera_for', {
                  name: printer.name,
                })}
                onchange={(name: string) => setCamera(printer.serial, name)}
              />
            </div>
          </div>
        {/each}

        {#each gone as serial (serial)}
          <div class="flex items-center gap-3 border-t py-2">
            <Switch
              checked={false}
              aria-label={t('ntfy.printers.messages_about', {
                name: serial,
              })}
              onCheckedChange={(on: boolean) => setMuted(serial, on)}
            />
            <div class="flex flex-col">
              <span class="text-sm font-medium">
                {serial}
                <span class="text-xs text-muted-foreground"
                  >· {t('ntfy.printers.gone')}</span
                >
              </span>
              <span class="text-xs text-muted-foreground"
                >{t('ntfy.printers.gone_note')}</span
              >
            </div>
          </div>
        {/each}
      </CardContent>
    </Card>

    <Card>
      <CardContent class="flex flex-col gap-3">
        <div class="flex flex-col gap-1">
          <h2 class="text-base font-medium">{t('ntfy.connect.title')}</h2>
          <p class="text-sm text-muted-foreground">
            {t('ntfy.connect.description')}
          </p>
        </div>
        <div class="grid gap-3 md:grid-cols-2">
          <div class="flex flex-col gap-1">
            <Label for="ntfy-connect-url">{t('ntfy.connect.url')}</Label>
            <Input
              id="ntfy-connect-url"
              value={form.connectUrl}
              placeholder={t('ntfy.connect.url.placeholder')}
              oninput={(event: Event) => edit('connectUrl', typed(event))}
              aria-invalid={found.connectUrl !== undefined}
            />
            {#if found.connectUrl}
              <p class="text-xs text-destructive-text">{found.connectUrl}</p>
            {/if}
          </div>
          <div class="flex flex-col gap-1">
            <Label for="ntfy-connect-token">{t('ntfy.connect.token')}</Label>
            <Input
              id="ntfy-connect-token"
              type="password"
              autocomplete="off"
              spellcheck={false}
              value={form.connectToken}
              placeholder={form.saved.hasConnectToken &&
              !form.clear.connectToken
                ? '••••••••••••'
                : ''}
              oninput={(event: Event) => edit('connectToken', typed(event))}
              aria-invalid={found.connectToken !== undefined}
            />
            {#if form.saved.hasConnectToken && form.connectToken === ''}
              {@render stored('connectToken', form.clear.connectToken)}
            {/if}
            {#if found.connectToken}
              <p class="text-xs text-destructive-text">
                {found.connectToken}
              </p>
            {/if}
          </div>
        </div>
        {#if found.connect}
          <p class="text-xs text-destructive-text">{found.connect}</p>
        {/if}
        <p class="text-xs text-muted-foreground">{t('ntfy.connect.how')}</p>
      </CardContent>
    </Card>

    <div
      class="sticky bottom-0 flex flex-wrap items-center justify-between gap-3 border-t bg-background py-3"
    >
      <span class="text-xs text-muted-foreground">
        {changed ? t('ntfy.save.unsaved') : t('ntfy.save.restart')}
      </span>
      <div class="flex items-center gap-3">
        <Button variant="ghost" size="sm" disabled={!changed} onclick={discard}>
          {t('ntfy.save.discard')}
        </Button>
        <Button
          size="sm"
          pending={saving}
          disabled={saving || !changed || !valid || readOnly}
          onclick={() => void save()}
        >
          {t('ntfy.save.save')}
        </Button>
      </div>
    </div>
  {/if}
</div>
