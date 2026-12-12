<script>
  // Dropdown filter status (bisa pilih lebih dari satu) dengan jumlah per status.
  import Icon from './Icon.svelte'

  let { options = [], value = [], counts = {}, total = 0, onchange } = $props()

  const DOT = {
    processing: 'bg-cyan-400',
    scheduled: 'bg-indigo-400',
    completed: 'bg-emerald-400',
    partial: 'bg-amber-400',
    cancelled: 'bg-white/30',
  }

  let root
  let open = $state(false)

  const label = $derived.by(() => {
    if (!value.length) return 'Semua status'
    const names = options.filter(([k]) => value.includes(k)).map(([, l]) => l)
    return names.length <= 2 ? names.join(', ') : `${names.length} status`
  })

  const toggle = (k) => onchange?.(value.includes(k) ? value.filter((s) => s !== k) : [...value, k])

  function onWindowDown(e) {
    if (open && root && !root.contains(e.target)) open = false
  }
  function onKey(e) {
    if (open && e.key === 'Escape') open = false
  }
</script>

<svelte:window onpointerdown={onWindowDown} onkeydown={onKey} />

<div class="relative" bind:this={root}>
  <button
    type="button"
    onclick={() => (open = !open)}
    aria-haspopup="listbox"
    aria-expanded={open}
    class="inline-flex min-h-9 min-w-44 items-center gap-2 rounded-md border border-line-2 bg-transparent px-3 text-sm transition hover:bg-surface-2 {open
      ? 'bg-surface-2'
      : ''}"
  >
    {#if value.length}
      <span class="flex -space-x-0.5">
        {#each value as k}<span class="size-2 rounded-full ring-2 ring-surface {DOT[k]}"></span>{/each}
      </span>
    {/if}
    <span class="{value.length ? 'text-ink' : 'text-ink-3'} flex-1 text-left">{label}</span>
    <span class="text-ink-3"><Icon name="updown" size={14} /></span>
  </button>

  {#if open}
    <div
      role="listbox"
      aria-multiselectable="true"
      aria-label="Status"
      class="absolute top-full left-0 z-30 mt-2 w-64 max-w-[calc(100vw-2rem)] overflow-hidden rounded-xl border border-line-2 bg-surface-2 p-1.5 shadow-[0_4px_32px_rgb(8_9_10/0.6)]"
    >
      <button
        type="button"
        role="option"
        aria-selected={!value.length}
        onclick={() => {
          onchange?.([])
          open = false
        }}
        class="flex min-h-10 w-full items-center gap-2.5 rounded-md px-2.5 text-sm transition hover:bg-surface-3 {!value.length
          ? 'font-medium text-ink'
          : 'text-ink-2'}"
      >
        <span class="grid size-4 place-items-center text-ink">
          {#if !value.length}<Icon name="check" size={14} />{/if}
        </span>
        <span class="flex-1 text-left">Semua status</span>
        <span class="text-xs text-ink-3 tabular-nums">{total}</span>
      </button>
      <div class="my-1 border-t border-line-2"></div>
      {#each options as [k, text]}
        {@const on = value.includes(k)}
        <button
          type="button"
          role="option"
          aria-selected={on}
          onclick={() => toggle(k)}
          class="flex min-h-10 w-full items-center gap-2.5 rounded-md px-2.5 text-sm transition hover:bg-surface-3 {on
            ? 'font-medium text-ink'
            : 'text-ink-2'}"
        >
          <span
            class="grid size-4 place-items-center rounded border transition {on
              ? 'border-ink bg-ink text-canvas'
              : 'border-line-2'}"
          >
            {#if on}<Icon name="check" size={11} />{/if}
          </span>
          <span class="size-2 rounded-full {DOT[k]}"></span>
          <span class="flex-1 text-left">{text}</span>
          <span class="text-xs text-ink-3 tabular-nums">{counts[k] ?? 0}</span>
        </button>
      {/each}
    </div>
  {/if}
</div>
