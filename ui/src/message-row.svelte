<script lang="ts">
  import { tick } from 'svelte';

  import {
    Button,
    Chip,
    Input,
    Label,
    Switch,
    Textarea,
  } from '@prusa/connect-ui/primitives';

  import Choice from './choice.svelte';
  import Glyph from './glyph.svelte';
  import { heldHost } from './host';
  import {
    DEFAULT_RULES,
    MAX_PRIORITY,
    MIN_PRIORITY,
    TAGS_FOR,
    preview,
    previewTags,
    type Image,
    type Kind,
    type Rule,
  } from './form';

  interface Props {
    kind: Kind;
    rule: Rule;
    // Why the test cannot be sent now, or undefined when it can.
    testBlocked?: string | undefined;
    // The page has changes that are not saved.
    unsaved?: boolean;
    ontest: (kind: Kind) => Promise<{ ok: boolean; text: string }>;
    titleProblem?: string | undefined;
    bodyProblem?: string | undefined;
    tagsProblem?: string | undefined;
    onchange: () => void;
  }

  let {
    kind,
    rule = $bindable(),
    testBlocked,
    unsaved = false,
    ontest,
    titleProblem,
    bodyProblem,
    tagsProblem,
    onchange,
  }: Props = $props();

  const t = heldHost().t;

  let open = $state(false);
  let testing = $state(false);
  let outcome = $state<{ ok: boolean; text: string } | undefined>();

  // The result describes the rule as it was saved. Once the page has changes
  // the line no longer does, so it goes.
  $effect(() => {
    if (unsaved) outcome = undefined;
  });

  const runTest = async (): Promise<void> => {
    testing = true;
    outcome = undefined;
    try {
      outcome = await ontest(kind);
    } finally {
      testing = false;
    }
  };
  // Which of the two boxes a tag button writes into: the one used last.
  let lastBox = $state<'title' | 'body'>('body');

  const id = (part: string): string => `ntfy-${kind}-${part}`;

  const priorities = Array.from(
    { length: MAX_PRIORITY - MIN_PRIORITY + 1 },
    (_, i) => {
      const level = MIN_PRIORITY + i;

      return {
        value: String(level),
        label: t(`ntfy.priority.${String(level)}`),
      };
    },
  );
  const images = $derived(
    (['none', 'thumbnail', 'camera'] as const).map((value) => ({
      value,
      label: t(`ntfy.image.${value}`),
    })),
  );

  const view = $derived(preview(kind, rule));
  const shownTags = $derived(previewTags(rule.tags));
  // The first emoji the tags show, or a dot when they show none.
  const badge = $derived(
    shownTags.emoji === '' ? '•' : (shownTags.emoji.split(' ')[0] ?? '•'),
  );
  const changed = $derived(
    rule.title !== DEFAULT_RULES[kind].title ||
      rule.body !== DEFAULT_RULES[kind].body,
  );

  const typed = (event: Event): string =>
    event.target instanceof HTMLInputElement ||
    event.target instanceof HTMLTextAreaElement
      ? event.target.value
      : '';

  /** Puts a tag in the box last used, where the cursor is. */
  const insert = async (tag: string): Promise<void> => {
    const box = document.getElementById(id(lastBox));
    const text = `{${tag}}`;

    if (box instanceof HTMLInputElement || box instanceof HTMLTextAreaElement) {
      const from = box.selectionStart ?? box.value.length;
      const to = box.selectionEnd ?? from;
      const next = box.value.slice(0, from) + text + box.value.slice(to);
      if (lastBox === 'title') rule.title = next;
      else rule.body = next;
      onchange();
      // Svelte writes the new value into the box on its next update. The caret
      // is set after that, or the write would move it to the end.
      await tick();
      box.focus();
      box.setSelectionRange(from + text.length, from + text.length);

      return;
    }

    rule.body += text;
    onchange();
  };

  const restore = (): void => {
    rule.title = DEFAULT_RULES[kind].title;
    rule.body = DEFAULT_RULES[kind].body;
    onchange();
  };

  const tagsTyped = (event: Event): void => {
    rule.tags = typed(event);
    onchange();
  };
</script>

<div
  class="grid gap-3 border-t border-border px-4 py-3 transition-colors hover:bg-muted/30 md:grid-cols-12 md:items-start"
  data-off={!rule.on}
>
  <div class="flex items-start gap-3 md:col-span-6">
    <Switch
      class="mt-1.5"
      checked={rule.on}
      aria-label={t(`ntfy.kind.${kind}.switch`)}
      onCheckedChange={(on: boolean) => {
        rule.on = on;
        onchange();
      }}
    />
    <span
      class={[
        'rounded-lg flex size-9 shrink-0 items-center justify-center bg-muted text-lg leading-none',
        !rule.on && 'opacity-40 grayscale',
      ]}
      aria-hidden="true"
      title={shownTags.words.join(', ')}
    >
      {badge}
    </span>
    <div class="flex min-w-0 flex-col gap-1">
      <span
        class={[
          'text-sm leading-9 font-medium md:leading-5',
          !rule.on && 'text-muted-foreground',
        ]}>{t(`ntfy.kind.${kind}`)}</span
      >
      <div class="-ml-2 flex flex-wrap items-center gap-x-1">
        <Button
          variant="ghost"
          size="sm"
          class="h-7 gap-1 px-2 text-xs"
          aria-expanded={open}
          onclick={() => (open = !open)}
        >
          <Glyph
            name="chevron"
            class={['size-3.5 transition-transform', open && 'rotate-90']}
          />
          {open ? t('ntfy.text.hide') : t('ntfy.text.customize')}
          {#if titleProblem !== undefined || bodyProblem !== undefined}
            <span class="text-destructive-text"
              >· {t('ntfy.text.needs_fix')}</span
            >
          {:else if changed && !open}
            <span class="text-primary">· {t('ntfy.text.changed')}</span>
          {/if}
        </Button>
        <Button
          variant="ghost"
          size="sm"
          class="h-7 px-2 text-xs"
          title={testBlocked}
          disabled={testBlocked !== undefined || testing}
          onclick={() => void runTest()}
        >
          {testing ? t('ntfy.kind_test.sending') : t('ntfy.kind_test.send')}
        </Button>
      </div>
      {#if outcome}
        <p
          class={[
            'text-xs',
            outcome.ok ? 'text-success-text' : 'text-destructive-text',
          ]}
        >
          {outcome.text}
        </p>
      {/if}
    </div>
  </div>

  <div class="flex flex-col gap-1 md:col-span-2">
    <span class="text-xs text-muted-foreground md:hidden">
      {t('ntfy.priority')}
    </span>
    <Choice
      value={String(rule.priority)}
      options={priorities}
      label={t('ntfy.priority.for', { kind: t(`ntfy.kind.${kind}`) })}
      disabled={!rule.on}
      onchange={(value: string) => {
        rule.priority = Number(value);
        onchange();
      }}
    />
  </div>

  <div class="flex flex-col gap-1 md:col-span-4">
    <span class="text-xs text-muted-foreground md:hidden">
      {t('ntfy.tags')}
    </span>
    <Input
      id={id('tags')}
      value={rule.tags}
      placeholder={t('ntfy.tags.placeholder')}
      aria-label={t('ntfy.tags.for', { kind: t(`ntfy.kind.${kind}`) })}
      autocomplete="off"
      spellcheck={false}
      disabled={!rule.on}
      oninput={tagsTyped}
      aria-invalid={tagsProblem !== undefined}
    />
    {#if tagsProblem}
      <p class="text-xs text-destructive-text">{tagsProblem}</p>
    {/if}
  </div>

  {#if open}
    <div
      class="rounded-lg grid gap-5 border border-border bg-muted/40 p-4 md:col-span-12 lg:grid-cols-3"
    >
      <div class="flex min-w-0 flex-col gap-4 lg:col-span-2">
        <div class="flex flex-col gap-1">
          <Label for={id('title')}>{t('ntfy.text.title')}</Label>
          <Input
            id={id('title')}
            value={rule.title}
            onfocus={() => (lastBox = 'title')}
            oninput={(event: Event) => {
              rule.title = typed(event);
              onchange();
            }}
            aria-invalid={titleProblem !== undefined}
          />
          {#if titleProblem}
            <p class="text-xs text-destructive-text">{titleProblem}</p>
          {/if}
        </div>

        <div class="flex flex-col gap-1">
          <Label for={id('body')}>{t('ntfy.text.body')}</Label>
          <Textarea
            id={id('body')}
            value={rule.body}
            rows={4}
            onfocus={() => (lastBox = 'body')}
            oninput={(event: Event) => {
              rule.body = typed(event);
              onchange();
            }}
            aria-invalid={bodyProblem !== undefined}
          />
          {#if bodyProblem}
            <p class="text-xs text-destructive-text">{bodyProblem}</p>
          {/if}
        </div>

        <div class="flex flex-col gap-1">
          <span class="text-sm font-medium">{t('ntfy.text.tags')}</span>
          <div class="flex flex-wrap gap-1">
            {#each TAGS_FOR[kind] as tag (tag)}
              <Chip
                class="font-mono"
                label={t(`ntfy.tag.${tag}`)}
                onclick={() => void insert(tag)}>{`{${tag}}`}</Chip
              >
            {/each}
          </div>
          <p class="text-xs text-muted-foreground">
            {t('ntfy.text.line_rule')}
          </p>
        </div>

        {#if kind !== 'lost'}
          <div class="flex max-w-xs flex-col gap-1">
            <Label>{t('ntfy.image')}</Label>
            <Choice
              value={rule.image}
              options={images}
              label={t('ntfy.image')}
              onchange={(value: string) => {
                rule.image = value as Image;
                onchange();
              }}
            />
            <p class="text-xs text-muted-foreground">
              {t('ntfy.image.hint')}
            </p>
          </div>
        {/if}
      </div>

      <div class="flex min-w-0 flex-col gap-3 self-start lg:sticky lg:top-4">
        <div class="flex flex-col gap-1.5">
          <span class="text-sm font-medium">{t('ntfy.text.preview')}</span>
          <div
            class="rounded-xl flex flex-col gap-0.5 border border-border bg-background px-3 py-2.5 shadow-sm"
          >
            <span class="text-xs tracking-wide text-muted-foreground uppercase">
              {t('ntfy.text.preview.app')}
            </span>
            <span class="text-sm font-semibold"
              >{shownTags.emoji ? `${shownTags.emoji} ` : ''}{view.title}</span
            >
            <span class="text-sm whitespace-pre-line">{view.body}</span>
            {#if shownTags.words.length > 0}
              <span class="text-xs text-muted-foreground"
                >{shownTags.words.join(', ')}</span
              >
            {/if}
            {#if rule.image !== 'none'}
              <div
                class="rounded-lg mt-1 flex h-20 items-center justify-center bg-muted text-xs text-muted-foreground"
              >
                {t(`ntfy.image.sample.${rule.image}`)}
              </div>
            {/if}
          </div>
        </div>

        <div>
          <Button
            variant="ghost"
            size="sm"
            disabled={!changed}
            onclick={restore}
          >
            {t('ntfy.text.restore')}
          </Button>
        </div>
      </div>
    </div>
  {/if}
</div>
