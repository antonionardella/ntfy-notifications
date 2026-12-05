<!--
  A card of the page: an icon, a title and what it is for, then its content.
  Every section of the page is one, so that they read as parts of one thing and
  the eye can tell where one ends.
-->
<script lang="ts">
  import { Card } from '@prusa/connect-ui/primitives';
  import type { Snippet } from 'svelte';

  import type { GlyphName } from './glyph-name';
  import Glyph from './glyph.svelte';

  interface Props {
    icon: GlyphName;
    title: string;
    description?: string | undefined;
    children: Snippet;
  }

  let { icon, title, description, children }: Props = $props();
</script>

<Card class="overflow-hidden p-0">
  <header
    class="flex items-start gap-3.5 border-b border-border bg-muted/50 px-5 py-4"
  >
    <span
      class="rounded-lg flex size-9 shrink-0 items-center justify-center bg-primary/10 text-primary"
    >
      <Glyph name={icon} />
    </span>
    <div class="flex min-w-0 flex-col gap-0.5">
      <h2 class="text-base leading-6 font-semibold">{title}</h2>
      {#if description}
        <p class="text-sm text-muted-foreground">{description}</p>
      {/if}
    </div>
  </header>
  <div class="flex flex-col gap-5 p-5">
    {@render children()}
  </div>
</Card>
