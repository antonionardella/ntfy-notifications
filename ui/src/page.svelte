<script lang="ts">
  import {
    Alert,
    AlertDescription,
    Badge,
    Button,
    Card,
    CopyField,
    Input,
    Label,
    PageHeader,
    Switch,
    type BadgeVariant,
  } from '@prusa/connect-ui/primitives';
  import { bind } from 'ntfy-notifications-client';

  import { hideApplying, showApplying } from './applying';
  import { isRefused } from './refused';
  import {
    STATUS_EVERY,
    healthOf,
    needsGrantHint,
    readableTime,
    tiles,
    type Status,
    type Tone,
  } from './status';
  import Section from './section.svelte';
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

  // The three facts at the top, and the word for how it is all going.
  const tileList = $derived(
    status === undefined
      ? []
      : tiles(status, readableTime, (kind) => t(`ntfy.kind.${kind}`)),
  );
  const health = $derived(status === undefined ? undefined : healthOf(status));
  const HEALTH_BADGE: Record<Tone, BadgeVariant> = {
    ok: 'success',
    bad: 'destructive',
    wait: 'secondary',
  };
  const DOT: Record<Tone, string> = {
    ok: 'bg-success',
    bad: 'bg-destructive',
    wait: 'bg-muted-foreground/40',
  };
  const DETAIL: Record<Tone, string> = {
    ok: 'text-muted-foreground',
    bad: 'text-destructive-text',
    wait: 'text-muted-foreground',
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

{#snippet hint(text: string)}
  <p class="text-xs leading-5 text-muted-foreground">{text}</p>
{/snippet}

{#snippet problem(text: string | undefined)}
  {#if text}
    <p class="text-xs font-medium text-destructive-text">{text}</p>
  {/if}
{/snippet}

<div class="flex flex-col gap-5">
  <div class="flex flex-col gap-2">
    <PageHeader title={t('ntfy.page.title')}>
      {#snippet actions()}
        {#if health}
          <Badge variant={HEALTH_BADGE[health.tone]} size="lg">
            <span
              class={[
                'size-2 rounded-full bg-current',
                health.tone === 'wait' && 'animate-pulse',
              ]}
              aria-hidden="true"
            ></span>
            {t(health.key)}
          </Badge>
        {/if}
      {/snippet}
    </PageHeader>
    <p class="max-w-2xl text-sm text-muted-foreground">
      {t('ntfy.page.tagline')}
    </p>
  </div>

  {#if loading}
    <p class="text-sm text-muted-foreground">{t('ntfy.loading')}</p>
  {/if}

  {#if failure}
    <Alert variant="destructive">
      <AlertDescription>{failure}</AlertDescription>
    </Alert>
  {/if}

  {#if status !== undefined || statusProblem !== ''}
    <Card
      class="overflow-hidden p-0"
      tone={health?.tone === 'bad' ? 'critical' : 'default'}
    >
      {#if statusProblem}
        <p
          class="border-b border-border px-5 py-3 text-sm text-destructive-text"
        >
          {t('ntfy.status.unavailable', { reason: statusProblem })}
        </p>
      {/if}
      <div
        class="grid divide-y divide-border md:grid-cols-3 md:divide-x md:divide-y-0"
        aria-label={t('ntfy.status.title')}
      >
        {#each tileList as tile (tile.labelKey)}
          <div class="flex min-w-0 flex-col gap-2 p-5">
            <span
              class="text-xs font-medium tracking-wide text-muted-foreground uppercase"
            >
              {t(tile.labelKey)}
            </span>
            <div class="flex items-center gap-2.5">
              <span
                class={[
                  'size-2.5 shrink-0 rounded-full',
                  DOT[tile.tone],
                  tile.tone === 'wait' && 'animate-pulse',
                ]}
                aria-hidden="true"
              ></span>
              <span class="text-lg leading-6 font-semibold">
                {t(tile.valueKey)}
              </span>
            </div>
            {#if tile.detail}
              <p
                class={[
                  'text-sm leading-5 break-words',
                  DETAIL[tile.detail.tone],
                ]}
              >
                {t(tile.detail.key, tile.detail.params)}
              </p>
            {/if}
          </div>
        {/each}
      </div>
      {#if status && status.version !== ''}
        <p
          class="border-t border-border px-5 py-2 text-xs text-muted-foreground"
        >
          {t('ntfy.status.running', {
            version: status.version,
            time: readableTime(status.started_at),
          })}
        </p>
      {/if}
      {#if status && needsGrantHint(status)}
        <div
          class="flex flex-col gap-3 border-t border-warning bg-warning-surface px-5 py-4 text-sm text-warning-text"
        >
          <p>{t('ntfy.status.grant.hint')}</p>
          <CopyField
            label={t('ntfy.status.grant.copy')}
            value={t('ntfy.status.grant.command')}
          />
        </div>
      {/if}
    </Card>
  {/if}

  {#if form && resource}
    <Section
      icon="server"
      title={t('ntfy.account.title')}
      description={t('ntfy.account.description')}
    >
      {#if !configured && !unsavedAccount}
        <p
          class="rounded-lg border border-warning bg-warning-surface px-3 py-2 text-sm text-warning-text"
        >
          {t('ntfy.status.not_set_up')}
        </p>
      {/if}

      <div class="grid gap-5 md:grid-cols-2">
        <div class="flex flex-col gap-1.5">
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
          {@render hint(t('ntfy.account.server.hint'))}
          {@render problem(found.server)}
        </div>
        <div class="flex flex-col gap-1.5">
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
          {@render hint(t('ntfy.account.topic.hint'))}
          {@render problem(found.topic)}
        </div>
      </div>

      <div
        class="rounded-lg flex flex-col gap-3 border border-dashed border-border p-4"
      >
        <div class="flex flex-col gap-1">
          <div class="flex items-center gap-2">
            <h3 class="text-sm font-semibold">{t('ntfy.login.title')}</h3>
            <Badge variant="secondary" size="sm">
              {t('ntfy.account.optional')}
            </Badge>
          </div>
          {@render hint(t('ntfy.login.description'))}
        </div>
        <div class="flex max-w-md flex-col gap-1.5">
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
          {@render problem(found.token)}
        </div>
      </div>

      <div class="flex flex-col gap-3 border-t border-border pt-4">
        <div class="flex flex-wrap items-center gap-3">
          <Button
            variant="secondary"
            pending={test === 'busy'}
            disabled={!configured ||
              unsavedAccount ||
              testRefused ||
              test === 'busy'}
            onclick={() => void sendTest()}
          >
            {t('ntfy.test.send')}
          </Button>
          {#if !configured}
            {@render hint(t('ntfy.test.save_first'))}
          {:else if unsavedAccount}
            {@render hint(t('ntfy.test.unsaved'))}
          {:else if test === 'ok'}
            <Badge variant="success" size="md">✓ {t('ntfy.test.ok')}</Badge>
          {:else if test === 'bad'}
            <Badge variant="destructive" size="md">
              ✕ {t('ntfy.status.value.not_sent')}
            </Badge>
          {:else}
            {@render hint(t('ntfy.test.hint'))}
          {/if}
        </div>
        {#if test === 'bad' && configured && !unsavedAccount}
          <p
            class="rounded-lg border border-destructive bg-destructive-surface px-3 py-2 text-sm break-words text-destructive-text"
          >
            {testReason}
          </p>
        {/if}
      </div>
    </Section>

    <Section
      icon="message"
      title={t('ntfy.messages.title')}
      description={t('ntfy.messages.description')}
    >
      <div class="flex max-w-xs flex-col gap-1.5">
        <Label for="ntfy-timezone">{t('ntfy.messages.timezone')}</Label>
        <Input
          id="ntfy-timezone"
          value={form.timezone}
          placeholder={t('ntfy.messages.timezone.placeholder')}
          oninput={(event: Event) => edit('timezone', typed(event))}
          aria-invalid={found.timezone !== undefined}
        />
        {@render hint(t('ntfy.messages.timezone.hint'))}
        {@render problem(found.timezone)}
      </div>

      <div class="rounded-lg overflow-hidden border border-border">
        <div
          class="hidden gap-3 bg-muted/60 px-4 py-2 text-xs font-medium text-muted-foreground md:grid md:grid-cols-12"
        >
          <span class="md:col-span-6">{t('ntfy.messages.tell_me')}</span>
          <span class="md:col-span-2">{t('ntfy.priority')}</span>
          <span class="md:col-span-4">{t('ntfy.tags')}</span>
        </div>

        {#each ['prints', 'problems'] as group (group)}
          <h3
            class="border-t border-border bg-muted/30 px-4 py-1.5 text-xs font-semibold tracking-wide text-muted-foreground uppercase first:border-t-0 md:border-t"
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
      </div>
    </Section>

    <Section
      icon="printer"
      title={t('ntfy.printers.title')}
      description={t('ntfy.printers.description')}
    >
      {#if printers.length === 0 && gone.length === 0}
        <p class="text-sm text-muted-foreground">
          {t('ntfy.printers.none')}
        </p>
      {/if}

      <div class="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
        {#each printers as printer (printer.serial)}
          {@const muted = form.muted.includes(printer.serial)}
          <div
            class={[
              'rounded-lg flex flex-col gap-3 border border-border p-4 transition-colors',
              muted && 'bg-muted/50',
            ]}
          >
            <div class="flex items-start justify-between gap-3">
              <div class="flex min-w-0 flex-col gap-0.5">
                <div class="flex items-center gap-2">
                  <span
                    class={[
                      'truncate text-sm font-semibold',
                      muted && 'text-muted-foreground',
                    ]}>{printer.name}</span
                  >
                  {#if muted}
                    <Badge variant="secondary" size="sm">
                      {t('ntfy.printers.muted')}
                    </Badge>
                  {/if}
                </div>
                <span class="font-mono text-xs text-muted-foreground"
                  >{printer.serial}</span
                >
              </div>
              <Switch
                checked={!muted}
                aria-label={t('ntfy.printers.messages_about', {
                  name: printer.name,
                })}
                onCheckedChange={(on: boolean) => setMuted(printer.serial, on)}
              />
            </div>
            <Choice
              value={form.cameras[printer.serial] ?? ''}
              options={cameraOptions(printer.id)}
              label={t('ntfy.printers.camera_for', { name: printer.name })}
              onchange={(name: string) => setCamera(printer.serial, name)}
            />
          </div>
        {/each}

        {#each gone as serial (serial)}
          <div
            class="rounded-lg flex items-start justify-between gap-3 border border-dashed border-border bg-muted/40 p-4"
          >
            <div class="flex min-w-0 flex-col gap-0.5">
              <span class="font-mono text-sm font-medium">{serial}</span>
              <span class="text-xs text-muted-foreground"
                >{t('ntfy.printers.gone')} · {t(
                  'ntfy.printers.gone_note',
                )}</span
              >
            </div>
            <Switch
              checked={false}
              aria-label={t('ntfy.printers.messages_about', { name: serial })}
              onCheckedChange={(on: boolean) => setMuted(serial, on)}
            />
          </div>
        {/each}
      </div>
    </Section>

    <Section
      icon="camera"
      title={t('ntfy.connect.title')}
      description={t('ntfy.connect.description')}
    >
      <div class="grid gap-5 md:grid-cols-2">
        <div class="flex flex-col gap-1.5">
          <Label for="ntfy-connect-url">{t('ntfy.connect.url')}</Label>
          <Input
            id="ntfy-connect-url"
            value={form.connectUrl}
            placeholder={t('ntfy.connect.url.placeholder')}
            oninput={(event: Event) => edit('connectUrl', typed(event))}
            aria-invalid={found.connectUrl !== undefined}
          />
          {@render problem(found.connectUrl)}
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="ntfy-connect-token">{t('ntfy.connect.token')}</Label>
          <Input
            id="ntfy-connect-token"
            type="password"
            autocomplete="off"
            spellcheck={false}
            value={form.connectToken}
            placeholder={form.saved.hasConnectToken && !form.clear.connectToken
              ? '••••••••••••'
              : ''}
            oninput={(event: Event) => edit('connectToken', typed(event))}
            aria-invalid={found.connectToken !== undefined}
          />
          {#if form.saved.hasConnectToken && form.connectToken === ''}
            {@render stored('connectToken', form.clear.connectToken)}
          {/if}
          {@render problem(found.connectToken)}
        </div>
      </div>
      {@render problem(found.connect)}
      <p
        class="rounded-lg bg-muted/60 px-3 py-2 text-xs leading-5 text-muted-foreground"
      >
        {t('ntfy.connect.how')}
      </p>
    </Section>

    <div
      class="rounded-xl sticky bottom-4 z-10 flex flex-wrap items-center justify-between gap-3 border border-border bg-card/95 px-4 py-3 shadow-lg backdrop-blur"
    >
      <span class="flex items-center gap-2 text-sm text-muted-foreground">
        {#if changed}
          <span class="size-2 rounded-full bg-warning" aria-hidden="true"
          ></span>
        {/if}
        {changed ? t('ntfy.save.unsaved') : t('ntfy.save.restart')}
      </span>
      <div class="flex items-center gap-2">
        <Button variant="ghost" disabled={!changed} onclick={discard}>
          {t('ntfy.save.discard')}
        </Button>
        <Button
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
