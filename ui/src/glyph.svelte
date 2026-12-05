<!--
  A small icon, drawn here and not imported: the module needs a handful, and
  they come out the same weight as the library's 24px outline icons without
  adding a dependency. They are decoration, so they are hidden from a screen
  reader, and every one sits beside text that says the same.
-->
<script lang="ts">
  import type { ClassValue } from 'svelte/elements';

  import type { GlyphName } from './glyph-name';

  interface Props {
    name: GlyphName;
    class?: ClassValue;
  }

  let { name, class: className = 'size-5' }: Props = $props();
</script>

<svg
  viewBox="0 0 24 24"
  fill="none"
  stroke="currentColor"
  stroke-width="1.75"
  stroke-linecap="round"
  stroke-linejoin="round"
  class={className}
  aria-hidden="true"
  focusable="false"
>
  {#if name === 'bell'}
    <path d="M12 3a6 6 0 0 0-6 6v3.5L4 16h16l-2-3.5V9a6 6 0 0 0-6-6Z" />
    <path d="M10 19.5a2 2 0 0 0 4 0" />
  {:else if name === 'server'}
    <rect x="3" y="4" width="18" height="7" rx="2" />
    <rect x="3" y="13" width="18" height="7" rx="2" />
    <path d="M7 7.5h.01M7 16.5h.01" />
  {:else if name === 'message'}
    <path
      d="M5 5h14a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-8l-5 4v-4H5a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2Z"
    />
    <path d="M8 10h8M8 13h5" />
  {:else if name === 'printer'}
    <path d="M7 9V4h10v5" />
    <rect x="3.5" y="9" width="17" height="8" rx="2" />
    <path d="M7 14h10v6H7z" />
  {:else if name === 'camera'}
    <path
      d="M4 7h3l1.5-2h7L17 7h3a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V8a1 1 0 0 1 1-1Z"
    />
    <circle cx="12" cy="13" r="3.5" />
  {:else}
    <path d="m9 6 6 6-6 6" />
  {/if}
</svg>
