<script>
  import Badge from './Badge.svelte'
  import Icon from './Icon.svelte'
  import { STATUS_BAR, BAR_ORDER } from './api.js'

  // compact: satu baris per kanal (ikon · bar mini · badge) untuk tabel; default: bentuk lega untuk kartu
  let { counts = {}, compact = false } = $props()
  const META = { wa: ['chat', 'WhatsApp'], email: ['mail', 'Email'] }
  const total = (by) => Object.values(by).reduce((a, b) => a + b, 0)
</script>

{#if compact}
  <div class="space-y-0.5">
    {#each Object.entries(counts) as [ch, by]}
      <div class="flex items-center gap-2">
        <span class="flex w-4 shrink-0 text-ink-3" title="{META[ch]?.[1] ?? ch} · {total(by)}">
          <Icon name={META[ch]?.[0] ?? 'send'} size={13} />
        </span>
        <span class="w-7 shrink-0 text-right text-xs text-ink-3 tabular-nums">{total(by)}</span>
        <div class="flex h-1.5 w-16 shrink-0 overflow-hidden rounded-full bg-surface-2">
          {#each BAR_ORDER.filter((s) => by[s]) as s}
            <div class={STATUS_BAR[s]} style="width:{(by[s] / total(by)) * 100}%" title="{s}: {by[s]}"></div>
          {/each}
        </div>
        <div class="flex flex-wrap gap-1">
          {#each BAR_ORDER.filter((s) => by[s]) as s}<Badge status={s} n={by[s]} />{/each}
        </div>
      </div>
    {/each}
  </div>
{:else}
  <div class="space-y-1.5">
    {#each Object.entries(counts) as [ch, by]}
      <div>
        <div class="mb-0.5 flex items-center gap-1.5 text-xs font-medium text-ink-2">
          <Icon name={META[ch]?.[0] ?? 'send'} size={13} />{META[ch]?.[1] ?? ch}
          <span class="font-normal text-ink-3 tabular-nums">· {total(by)}</span>
        </div>
        <div class="flex h-1.5 overflow-hidden rounded-full bg-surface-2">
          {#each BAR_ORDER.filter((s) => by[s]) as s}
            <div
              class="{STATUS_BAR[s]} transition-all"
              style="width:{(by[s] / total(by)) * 100}%"
              title="{s}: {by[s]}"
            ></div>
          {/each}
        </div>
        <div class="mt-1 flex flex-wrap gap-1">
          {#each BAR_ORDER.filter((s) => by[s]) as s}<Badge status={s} n={by[s]} />{/each}
        </div>
      </div>
    {/each}
  </div>
{/if}
